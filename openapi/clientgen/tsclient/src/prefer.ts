/** RFC 7240 Prefer header values. */
export interface Preferences {
  respondAsync?: boolean
  /** Requested wait time in seconds. Fractional seconds round up. */
  waitSeconds?: number
  handling?: "strict" | "lenient"
  return?: "minimal" | "representation"
}

/** Renders preferences as a Prefer header value. */
export function preferHeader(preferences: Preferences): string {
  const parts: string[] = []
  if (preferences.respondAsync === true) {
    parts.push("respond-async")
  }
  if (preferences.waitSeconds !== undefined) {
    if (preferences.waitSeconds < 0 || !Number.isFinite(preferences.waitSeconds)) {
      throw new Error("prefer: wait must not be negative")
    }
    parts.push(`wait=${Math.ceil(preferences.waitSeconds)}`)
  }
  if (preferences.handling !== undefined) {
    if (preferences.handling !== "strict" && preferences.handling !== "lenient") {
      throw new Error(`prefer: invalid handling ${JSON.stringify(preferences.handling)}`)
    }
    parts.push(`handling=${preferences.handling}`)
  }
  if (preferences.return !== undefined) {
    if (
      preferences.return !== "minimal" &&
      preferences.return !== "representation"
    ) {
      throw new Error(`prefer: invalid return ${JSON.stringify(preferences.return)}`)
    }
    parts.push(`return=${preferences.return}`)
  }
  return parts.join(", ")
}

/** Parses a Prefer or Preference-Applied header value. */
export function parsePrefer(value: string): Preferences {
  const preferences: Preferences = {}
  for (const rawItem of splitOutsideQuotes(value, ",")) {
    const item = (splitOutsideQuotes(rawItem, ";")[0] ?? "").trim()
    if (item === "") {
      continue
    }
    const equals = item.indexOf("=")
    const name = (equals < 0 ? item : item.slice(0, equals)).trim().toLowerCase()
    let rawValue = equals < 0 ? "" : item.slice(equals + 1).trim()
    rawValue = unquote(rawValue).trim().toLowerCase()
    switch (name) {
      case "respond-async":
        if (rawValue === "") {
          preferences.respondAsync = true
        }
        break
      case "wait": {
        if (!/^[+-]?\d+$/.test(rawValue)) {
          break
        }
        const seconds = Number(rawValue)
        if (Number.isSafeInteger(seconds) && seconds >= 0) {
          preferences.waitSeconds = seconds
        }
        break
      }
      case "handling":
        if (rawValue === "strict" || rawValue === "lenient") {
          preferences.handling = rawValue
        }
        break
      case "return":
        if (rawValue === "minimal" || rawValue === "representation") {
          preferences.return = rawValue
        }
        break
    }
  }
  return preferences
}

function splitOutsideQuotes(value: string, separator: string): string[] {
  const parts: string[] = []
  let start = 0
  let quoted = false
  let escaped = false
  for (let i = 0; i < value.length; i++) {
    const char = value[i]
    if (escaped) {
      escaped = false
      continue
    }
    if (quoted && char === "\\") {
      escaped = true
      continue
    }
    if (char === '"') {
      quoted = !quoted
      continue
    }
    if (char === separator && !quoted) {
      parts.push(value.slice(start, i))
      start = i + 1
    }
  }
  parts.push(value.slice(start))
  return parts
}

function unquote(value: string): string {
  if (value.length < 2 || !value.startsWith('"') || !value.endsWith('"')) {
    return value
  }
  try {
    return JSON.parse(value) as string
  } catch {
    return value.slice(1, -1)
  }
}
