import { decodeBase64, formatValue } from "./encoding.js"

/**
 * Encodes an object as application/x-www-form-urlencoded data. Slices repeat
 * the member, null and undefined members are omitted, and nested objects are
 * rejected.
 */
export function formBody(value: object): string {
  const record = value as Record<string, unknown>
  const params = new URLSearchParams()
  for (const name of Object.keys(record).sort()) {
    const field = record[name]
    if (field === undefined || field === null) {
      continue
    }
    if (Array.isArray(field)) {
      for (const item of field) {
        if (item === undefined || item === null) {
          continue
        }
        params.append(name, formScalar(name, item))
      }
      continue
    }
    params.append(name, formScalar(name, field))
  }
  return params.toString()
}

/** A multipart file member. A string name writes raw bytes; an object with
 * base64 true writes string values as OpenAPI byte data.
 */
export type MultipartFile = string | { name: string; base64?: boolean }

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
): FormData {
  const record = value as Record<string, unknown>
  const fileFields = new Map<string, boolean>()
  for (const file of files) {
    if (typeof file === "string") {
      fileFields.set(file, false)
    } else {
      fileFields.set(file.name, file.base64 === true)
    }
  }
  const form = new FormData()
  for (const name of Object.keys(record).sort()) {
    const field = record[name]
    if (field === undefined || field === null) {
      continue
    }
    if (fileFields.has(name)) {
      appendFiles(form, name, field, fileFields.get(name) === true)
      continue
    }
    if (Array.isArray(field)) {
      for (const item of field) {
        if (item === undefined || item === null) {
          continue
        }
        form.append(name, formScalar(name, item))
      }
      continue
    }
    form.append(name, formScalar(name, field))
  }
  return form
}

function appendFiles(
  form: FormData,
  name: string,
  value: unknown,
  base64: boolean,
): void {
  const values: readonly unknown[] = Array.isArray(value) ? value : [value]
  for (const item of values) {
    if (item === undefined || item === null) {
      continue
    }
    form.append(name, filePart(name, item, base64), name)
  }
}

function filePart(name: string, value: unknown, base64: boolean): Blob {
  if (value instanceof Blob) {
    return value
  }
  if (value instanceof Uint8Array) {
    return new Blob([bytesPart(value)], { type: "application/octet-stream" })
  }
  if (typeof value === "string") {
    const bytes = base64
      ? decodeBase64(value)
      : new TextEncoder().encode(value)
    return new Blob([bytesPart(bytes)], { type: "application/octet-stream" })
  }
  throw new Error(`client: multipart file ${JSON.stringify(name)} must be bytes`)
}

// Blob copies the bytes, so views backed by a SharedArrayBuffer are safe even
// though the DOM types are narrower than the runtime contract.
function bytesPart(value: Uint8Array): BlobPart {
  return value as BlobPart
}

function formScalar(name: string, value: unknown): string {
  if (typeof value === "object" && !(value instanceof Date) && !(value instanceof Uint8Array)) {
    throw new Error(`client: nested form object ${JSON.stringify(name)} is not supported`)
  }
  return formatValue(value)
}
