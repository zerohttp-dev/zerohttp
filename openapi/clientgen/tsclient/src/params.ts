import { formatValue } from "./encoding.js"

/** Returns the scalar members of an object parameter as string pairs. */
export function objectValues(value: object): Array<[string, string]> {
  return entries(value).map(([name, member]) => [name, formatValue(member)])
}

/**
 * Renders object members using the simple or form style. When explode is true
 * each member is name=value; otherwise names and values alternate.
 */
export function joinObject(
  value: object,
  explode: boolean,
  separator: string,
): string {
  const parts: string[] = []
  for (const [name, member] of entries(value)) {
    const formatted = formatValue(member)
    if (explode) {
      parts.push(`${name}=${formatted}`)
    } else {
      parts.push(name, formatted)
    }
  }
  return parts.join(separator)
}

/** Renders object members using the deepObject query style. */
export function deepObject(
  name: string,
  value: object,
): Array<[string, string]> {
  return entries(value).map(([member, item]) => [
    `${name}[${member}]`,
    formatValue(item),
  ])
}

/** Formats each value and joins the results with separator. */
export function joinValues(
  values: readonly unknown[],
  separator: string,
): string {
  if (values.length === 0) {
    return ""
  }
  return values.map(formatValue).join(separator)
}

function entries(value: object): Array<[string, unknown]> {
  if (value === null || typeof value !== "object") {
    throw new Error("client: object parameter must be an object")
  }
  const entries: Array<[string, unknown]> = []
  for (const name of Object.keys(value).sort()) {
    const member = (value as Record<string, unknown>)[name]
    if (member === undefined || member === null) {
      continue
    }
    if (Array.isArray(member)) {
      throw new Error(
        `client: object parameter member ${JSON.stringify(name)} must be scalar`,
      )
    }
    if (
      typeof member === "object" &&
      !(member instanceof Date) &&
      !(member instanceof Uint8Array)
    ) {
      throw new Error(
        `client: object parameter member ${JSON.stringify(name)} must be scalar`,
      )
    }
    entries.push([name, member])
  }
  return entries
}
