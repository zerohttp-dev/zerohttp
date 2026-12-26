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

/** Parses an integer response header, rejecting fractions and exponents. */
export function parseHeaderInteger(value: string): number {
  const trimmed = value.trim()
  if (!/^[+-]?\d+$/.test(trimmed)) {
    throw new Error(`client: invalid integer header value ${JSON.stringify(value)}`)
  }
  const number = Number(trimmed)
  if (!Number.isFinite(number)) {
    throw new Error(`client: invalid integer header value ${JSON.stringify(value)}`)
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
  const match =
    /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.(\d+))?(Z|([+-])(\d{2}):(\d{2}))$/.exec(
      trimmed,
    )
  if (match === null) {
    throw new Error(`client: invalid date header value ${JSON.stringify(value)}`)
  }
  const year = Number(match[1])
  const month = Number(match[2])
  const day = Number(match[3])
  const hour = Number(match[4])
  const minute = Number(match[5])
  const second = Number(match[6])
  const millisecond = Number(`0.${match[7] ?? "0"}`) * 1000
  const check = new Date(0)
  check.setUTCFullYear(year, month - 1, day)
  check.setUTCHours(hour, minute, second, millisecond)
  if (
    check.getUTCFullYear() !== year ||
    check.getUTCMonth() !== month - 1 ||
    check.getUTCDate() !== day ||
    check.getUTCHours() !== hour ||
    check.getUTCMinutes() !== minute ||
    check.getUTCSeconds() !== second
  ) {
    throw new Error(`client: invalid date header value ${JSON.stringify(value)}`)
  }
  let offset = 0
  if (match[8] !== "Z") {
    const offsetHour = Number(match[10])
    const offsetMinute = Number(match[11])
    if (offsetHour > 24 || offsetMinute > 59) {
      throw new Error(`client: invalid date header value ${JSON.stringify(value)}`)
    }
    const sign = match[9] === "-" ? -1 : 1
    offset = sign * (offsetHour * 60 + offsetMinute) * 60_000
  }
  const date = new Date(check.getTime() - offset)
  if (Number.isNaN(date.getTime())) {
    throw new Error(`client: invalid date header value ${JSON.stringify(value)}`)
  }
  return date
}
