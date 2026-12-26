/** Rate limit state parsed from response headers. */
export interface RateLimitInfo {
  /** Policy name advertised by RateLimit or RateLimit-Policy. */
  policy?: string
  /** Request quota for the window when advertised. */
  limit?: number
  /** Remaining quota when advertised. */
  remaining?: number
  /** Quota window in seconds when advertised. */
  windowSeconds?: number
  /** Absolute reset time from the legacy headers. */
  reset?: Date
  /** Delay requested by a Retry-After header, in seconds. */
  retryAfterSeconds?: number
}

const headerPolicy = "RateLimit-Policy"
const headerRateLimit = "RateLimit"
const headerXLimit = "X-RateLimit-Limit"
const headerXRemaining = "X-RateLimit-Remaining"
const headerXReset = "X-RateLimit-Reset"
const headerXWindow = "X-RateLimit-Window"
const headerRetryAfter = "Retry-After"

/**
 * Parses IETF RateLimit and legacy X-RateLimit headers. Returns undefined when
 * no recognized rate limit header is present.
 */
export function rateLimitFromHeaders(
  headers: Headers,
): RateLimitInfo | undefined {
  const info: RateLimitInfo = {}
  let found = false

  const policy = headers.get(headerPolicy)
  if (policy !== null && policy !== "") {
    found = true
    const parsed = parseStructured(policy)
    if (parsed !== undefined) {
      info.policy = parsed.policy
      const limit = parsed.fields.get("q")
      if (limit !== undefined) {
        info.limit = limit
      }
      const window = parsed.fields.get("w")
      if (window !== undefined && window > 0) {
        info.windowSeconds = window
      }
    }
  }

  const rateLimit = headers.get(headerRateLimit)
  if (rateLimit !== null && rateLimit !== "") {
    found = true
    const parsed = parseStructured(rateLimit)
    if (parsed !== undefined) {
      info.policy ??= parsed.policy
      const remaining = parsed.fields.get("a")
      if (remaining !== undefined) {
        info.remaining = remaining
      }
      const window = parsed.fields.get("w")
      if (
        window !== undefined &&
        window >= 0 &&
        info.windowSeconds === undefined
      ) {
        info.windowSeconds = window
      }
    }
  }

  const limit = headers.get(headerXLimit)
  if (limit !== null && limit !== "") {
    found = true
    const value = parseInteger(limit)
    if (value !== undefined) {
      info.limit = value
    }
  }

  const remaining = headers.get(headerXRemaining)
  if (remaining !== null && remaining !== "") {
    found = true
    const value = parseInteger(remaining)
    if (value !== undefined) {
      info.remaining = value
    }
  }

  const reset = headers.get(headerXReset)
  if (reset !== null && reset !== "") {
    found = true
    const value = parseInteger(reset)
    if (value !== undefined) {
      const date = new Date(value * 1000)
      if (!Number.isNaN(date.getTime())) {
        info.reset = date
      }
    }
  }

  const window = headers.get(headerXWindow)
  if (window !== null && window !== "") {
    found = true
    const seconds = parseDurationSeconds(window)
    if (seconds !== undefined) {
      info.windowSeconds = seconds
    }
  }

  const retryAfter = headers.get(headerRetryAfter)
  if (retryAfter !== null && retryAfter !== "") {
    found = true
    const seconds = parseRetryAfter(retryAfter)
    if (seconds !== undefined) {
      info.retryAfterSeconds = seconds
    }
  }

  return found ? info : undefined
}

function parseStructured(
  value: string,
): { policy: string; fields: Map<string, number> } | undefined {
  const first = value.indexOf('"')
  if (first < 0) {
    return undefined
  }
  const second = value.indexOf('"', first + 1)
  if (second < 0) {
    return undefined
  }
  const policy = value.slice(first + 1, second)
  const fields = new Map<string, number>()
  for (const part of value.slice(second + 1).split(";")) {
    const equals = part.indexOf("=")
    if (equals < 0) {
      continue
    }
    const name = part.slice(0, equals).trim()
    const number = parseInteger(part.slice(equals + 1).trim())
    if (number !== undefined) {
      fields.set(name, number)
    }
  }
  return policy === "" ? undefined : { policy, fields }
}

function parseInteger(value: string): number | undefined {
  const trimmed = value.trim()
  if (!/^[+-]?\d+$/.test(trimmed)) {
    return undefined
  }
  const number = Number(trimmed)
  if (!Number.isSafeInteger(number)) {
    return undefined
  }
  return number
}

function parseRetryAfter(value: string): number | undefined {
  const seconds = parseInteger(value)
  if (seconds !== undefined) {
    return Math.max(0, seconds)
  }
  const when = Date.parse(value)
  if (Number.isNaN(when)) {
    return undefined
  }
  return Math.max(0, Math.ceil((when - Date.now()) / 1000))
}

/** Parses a Go duration string such as "30s" or "1m0s" into seconds. */
function parseDurationSeconds(value: string): number | undefined {
  const pattern = /(\d+(?:\.\d+)?)(ns|us|µs|ms|s|m|h)/g
  let total = 0
  let matched = false
  let end = 0
  for (const match of value.matchAll(pattern)) {
    if (match.index !== end) {
      return undefined
    }
    matched = true
    end = match.index + match[0].length
    const amount = Number.parseFloat(match[1] ?? "")
    const unit = match[2]
    const scale =
      unit === "h"
        ? 3600
        : unit === "m"
          ? 60
          : unit === "s"
            ? 1
            : unit === "ms"
              ? 0.001
              : unit === "us" || unit === "µs"
                ? 0.000001
                : 0.000000001
    total += amount * scale
  }
  if (!matched || end !== value.length) {
    return undefined
  }
  return total
}
