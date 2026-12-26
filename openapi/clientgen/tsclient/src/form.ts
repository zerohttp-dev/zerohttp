import { jsonBody } from "./body.js"
import { decodeBase64, encodeBase64, formatValue } from "./encoding.js"

/** FormEncoding overrides how a form member serializes an array.
 * An empty or absent separator repeats the member.
 */
export interface FormEncoding {
  separator?: string
}

export type FormEncodings = Record<string, FormEncoding>

/**
 * Encodes an object as application/x-www-form-urlencoded data. Slices repeat
 * the member, nested objects and arrays become JSON text values, and null or
 * undefined members are omitted.
 */
export function formBody(value: object, encodings: FormEncodings = {}): string {
  const record = value as Record<string, unknown>
  const parts: string[] = []
  const append = (name: string, field: string): void => {
    parts.push(`${formEncode(name)}=${formEncode(field)}`)
  }
  for (const name of Object.keys(record).sort()) {
    const field = record[name]
    if (field === undefined || field === null) {
      continue
    }
    if (Array.isArray(field)) {
      appendArray(field, encodings[name]?.separator, (value) => append(name, value))
      continue
    }
    append(name, formValue(field))
  }
  return parts.join("&")
}

// formEncode matches Go's url.QueryEscape: spaces use "+" and !'()* are
// escaped, while -_.~ stay literal.
function formEncode(value: string): string {
  return encodeURIComponent(value)
    .replace(/%20/g, "+")
    .replace(
      /[!'()*]/g,
      (char) => `%${char.charCodeAt(0).toString(16).toUpperCase()}`,
    )
}

/** A multipart file member. A string name writes raw bytes; an object with
 * base64 true writes string values as OpenAPI byte data.
 */
export type MultipartFile =
  | string
  | { name: string; base64?: boolean; contentType?: string | undefined }

/**
 * Encodes an object as multipart/form-data. Members named in files are
 * written as file parts; file values may be Uint8Array, Blob, or strings.
 * String values are base64-decoded when the file member sets base64. Other
 * members are written as fields. The returned FormData lets fetch set the
 * multipart boundary.
 */
export function multipartBody(
  value: object,
  files: readonly MultipartFile[] = [],
  encodings: FormEncodings = {},
): FormData {
  const record = value as Record<string, unknown>
  const fileFields = new Map<
    string,
    { base64: boolean; contentType?: string | undefined }
  >()
  for (const file of files) {
    if (typeof file === "string") {
      fileFields.set(file, { base64: false })
    } else {
      fileFields.set(file.name, {
        base64: file.base64 === true,
        contentType: file.contentType,
      })
    }
  }
  const form = new FormData()
  for (const name of Object.keys(record).sort()) {
    const field = record[name]
    if (field === undefined || field === null) {
      continue
    }
    const file = fileFields.get(name)
    if (file !== undefined) {
      appendFiles(form, name, field, file.base64, file.contentType)
      continue
    }
    if (Array.isArray(field)) {
      appendArray(field, encodings[name]?.separator, (value) => form.append(name, value))
      continue
    }
    form.append(name, formValue(field))
  }
  return form
}

function appendFiles(
  form: FormData,
  name: string,
  value: unknown,
  base64: boolean,
  contentType?: string,
): void {
  const values: readonly unknown[] = Array.isArray(value) ? value : [value]
  for (const item of values) {
    if (item === undefined || item === null) {
      continue
    }
    form.append(name, filePart(name, item, base64, contentType), name)
  }
}

function filePart(
  name: string,
  value: unknown,
  base64: boolean,
  contentType?: string,
): Blob {
  const type = contentType ?? "application/octet-stream"
  if (value instanceof Blob) {
    if (contentType === undefined || value.type === contentType) {
      return value
    }
    return new Blob([value], { type })
  }
  if (value instanceof Uint8Array) {
    return new Blob([bytesPart(value)], { type })
  }
  if (typeof value === "string") {
    const bytes = base64 ? decodeBase64(value) : new TextEncoder().encode(value)
    return new Blob([bytesPart(bytes)], { type })
  }
  throw new Error(`client: multipart file ${JSON.stringify(name)} must be bytes`)
}

// Blob copies the bytes, so views backed by a SharedArrayBuffer are safe even
// though the DOM types are narrower than the runtime contract.
function bytesPart(value: Uint8Array): BlobPart {
  return value as BlobPart
}

function formValue(value: unknown): string {
  if (value instanceof Uint8Array) {
    return encodeBase64(value)
  }
  if (value instanceof Blob) {
    throw new Error("client: Blob values are only supported in file members")
  }
  if (typeof value === "object" && !(value instanceof Date)) {
    return jsonBody(value)
  }
  return formatValue(value)
}

function appendArray(
  values: readonly unknown[],
  separator: string | undefined,
  append: (value: string) => void,
): void {
  if (separator !== undefined && separator !== "") {
    const parts = values
      .filter((item) => item !== undefined && item !== null)
      .map(formValue)
    append(parts.join(separator))
    return
  }
  for (const item of values) {
    if (item === undefined || item === null) {
      continue
    }
    append(formValue(item))
  }
}
