import { formatValue } from "./encoding.js"
import type { QueryScalar, QueryValues } from "./types.js"

/**
 * Appends query values to url. Names are written in sorted order and arrays
 * are repeated under the same name, matching Go's url.Values encoding.
 */
export function appendQuery(url: URL, query?: QueryValues): void {
  if (!query) {
    return
  }
  const names = Object.keys(query).sort()
  for (const name of names) {
    const value = query[name]
    if (value === undefined || value === null) {
      continue
    }
    if (Array.isArray(value)) {
      for (const item of value) {
        url.searchParams.append(name, formatValue(item))
      }
      continue
    }
    url.searchParams.append(name, formatValue(value))
  }
}

/**
 * Adds one query value, keeping values already stored under the same name so
 * object members and scalar parameters can share a wire name like Go.
 */
export function addQueryValue(
  values: QueryValues,
  name: string,
  value: QueryScalar | readonly QueryScalar[],
): void {
  const existing = values[name]
  if (existing === undefined || existing === null) {
    values[name] = value
    return
  }
  const previous = Array.isArray(existing) ? existing : [existing as QueryScalar]
  const added = Array.isArray(value) ? value : [value]
  values[name] = [...previous, ...added]
}

/** Appends raw query text using URL serialization. */
export function appendRawQuery(url: URL, rawQuery?: string): void {
  if (rawQuery === undefined || rawQuery === "") {
    return
  }
  const raw = rawQuery.startsWith("&") ? rawQuery.slice(1) : rawQuery
  if (raw === "") {
    return
  }
  const existing = url.search.startsWith("?") ? url.search.slice(1) : url.search
  url.search = existing === "" ? raw : `${existing}&${raw}`
}

/**
 * Returns the URL text with raw query text appended verbatim. Unlike setting
 * URL.search, this preserves characters such as apostrophes that
 * URLSearchParams would re-encode.
 */
export function rawQueryURL(url: URL, rawQuery?: string): string {
  if (rawQuery === undefined || rawQuery === "") {
    return url.toString()
  }
  const raw = rawQuery.startsWith("&") ? rawQuery.slice(1) : rawQuery
  if (raw === "") {
    return url.toString()
  }
  const hash = url.hash
  let base = url.toString()
  if (hash !== "") {
    base = base.slice(0, -hash.length)
  }
  const separator = url.search === "" ? "?" : "&"
  return `${base}${separator}${raw}${hash}`
}

/**
 * Percent-encodes a query value while leaving reserved characters that are
 * safe in a query string unescaped. Ampersand and hash stay escaped.
 */
export function encodeQueryValueReserved(value: unknown): string {
  const encoded = encodeURIComponent(formatValue(value))
  return encoded.replace(/%[0-9A-F]{2}/g, (escape) => {
    switch (escape) {
      case "%20":
        return "+"
      case "%3A":
        return ":"
      case "%2F":
        return "/"
      case "%3F":
        return "?"
      case "%5B":
        return "["
      case "%5D":
        return "]"
      case "%40":
        return "@"
      case "%24":
        return "$"
      case "%2C":
        return ","
      case "%3D":
        return "="
      default:
        return escape
    }
  })
}
