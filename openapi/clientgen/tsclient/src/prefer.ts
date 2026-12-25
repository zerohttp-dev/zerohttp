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
  for (const rawItem of value.split(",")) {
    const item = rawItem.trim()
    if (item === "") {
      continue
    }
    const equals = item.indexOf("=")
    const name = (equals < 0 ? item : item.slice(0, equals)).trim().toLowerCase()
    const rawValue = equals < 0 ? "" : item.slice(equals + 1).trim().toLowerCase()
    switch (name) {
      case "respond-async":
        if (rawValue === "") {
          preferences.respondAsync = true
        }
        break
      case "wait": {
        const seconds = Number(rawValue)
        if (rawValue !== "" && Number.isInteger(seconds) && seconds >= 0) {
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
