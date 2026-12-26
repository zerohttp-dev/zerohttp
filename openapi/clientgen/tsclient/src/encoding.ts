/** Formats a scalar as it appears on the wire. */
export function formatValue(value: unknown): string {
  if (value === null || value === undefined) {
    return ""
  }
  if (typeof value === "string") {
    return value
  }
  if (
    typeof value === "number" ||
    typeof value === "boolean" ||
    typeof value === "bigint"
  ) {
    return String(value)
  }
  if (value instanceof Date) {
    return formatDate(value)
  }
  if (value instanceof Uint8Array) {
    return encodeBase64(value)
  }
  return String(value)
}

/**
 * Formats a date as RFC 3339 with the fractional seconds trimmed the way Go's
 * RFC3339Nano layout formats them.
 */
export function formatDate(date: Date): string {
  const iso = date.toISOString()
  return iso.replace(/\.(\d{3})Z$/, (_match, fraction: string) => {
    const trimmed = fraction.replace(/0+$/, "")
    return trimmed === "" ? "Z" : `.${trimmed}Z`
  })
}

/** Encodes bytes as standard base64. */
export function encodeBase64(bytes: Uint8Array): string {
  let binary = ""
  const chunk = 0x8000
  for (let offset = 0; offset < bytes.length; offset += chunk) {
    binary += String.fromCharCode(...bytes.subarray(offset, offset + chunk))
  }
  return btoa(binary)
}

/** Formats a value as a cookie value, matching Go's net/http sanitizing. */
export function formatCookieValue(value: unknown): string {
  let out = ""
  for (const char of formatValue(value)) {
    const code = char.codePointAt(0) ?? 0
    if (code < 0x20 || code >= 0x7f) {
      continue
    }
    if (char === '"' || char === ";" || char === "\\") {
      continue
    }
    out += char
  }
  if (out !== "" && /[ ,]/.test(out)) {
    return `"${out}"`
  }
  return out
}

/** Decodes standard base64 into bytes. */
export function decodeBase64(value: string): Uint8Array {
  const binary = atob(value)
  const bytes = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i)
  }
  return bytes
}

/**
 * Escapes a path parameter the way Go's url.PathEscape does. Most sub-delims
 * stay readable while !'()* are escaped.
 */
export function encodePathParam(value: unknown): string {
  const text = formatValue(value)
  if (text === "." || text === "..") {
    throw new Error("client: path parameter must not be a dot segment")
  }
  return encodeURIComponent(text)
    .replace(/%24/g, "$")
    .replace(/%26/g, "&")
    .replace(/%2B/g, "+")
    .replace(/%3A/g, ":")
    .replace(/%3D/g, "=")
    .replace(/%40/g, "@")
    .replace(
      /[!'()*]/g,
      (char) => `%${char.charCodeAt(0).toString(16).toUpperCase()}`,
    )
}

/** Parses a numeric response header, rejecting non-decimal values. */
export function parseHeaderNumber(value: string): number {
  const trimmed = value.trim()
  if (!/^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$/.test(trimmed)) {
    throw new Error(`client: invalid numeric header value ${JSON.stringify(value)}`)
  }
  const number = Number(trimmed)
  if (!Number.isFinite(number)) {
    throw new Error(`client: invalid numeric header value ${JSON.stringify(value)}`)
  }
  return number
}

/** Parses a boolean response header using the Go strconv.ParseBool forms. */
export function parseHeaderBoolean(value: string): boolean {
  switch (value.trim()) {
    case "1":
    case "t":
    case "T":
    case "TRUE":
    case "true":
    case "True":
      return true
    case "0":
    case "f":
    case "F":
    case "FALSE":
    case "false":
    case "False":
      return false
    default:
      throw new Error(`client: invalid boolean header value ${JSON.stringify(value)}`)
  }
}

/** Parses an RFC 3339 response header into a Date. */
export function parseHeaderDate(value: string): Date {
  const trimmed = value.trim()
  if (
    !/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(
      trimmed,
    )
  ) {
    throw new Error(`client: invalid date header value ${JSON.stringify(value)}`)
  }
  const date = new Date(trimmed)
  if (Number.isNaN(date.getTime())) {
    throw new Error(`client: invalid date header value ${JSON.stringify(value)}`)
  }
  return date
}
