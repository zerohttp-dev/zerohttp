import type { ProblemDetails } from "./types.js"

const problemMediaType = "application/problem+json"

/** An error response from the server. */
export class ApiError extends Error {
  readonly status: number
  readonly headers: Headers
  readonly body: Uint8Array
  readonly problem?: ProblemDetails | undefined

  constructor(
    status: number,
    headers: Headers,
    body: Uint8Array,
    problem?: ProblemDetails,
  ) {
    super(problem?.detail ?? problem?.title ?? `HTTP ${status}`)
    this.name = "ApiError"
    this.status = status
    this.headers = headers
    this.body = body
    this.problem = problem
  }

  /** Field-level validation messages from Problem Details. */
  get fieldErrors(): Record<string, string[]> {
    const errors = this.problem?.errors
    if (errors === undefined || errors === null) {
      return {}
    }
    const fields: Record<string, string[]> = {}
    const add = (key: string, detail: unknown) => {
      if (typeof detail !== "string") {
        return
      }
      const existing = Object.hasOwn(fields, key) ? fields[key] : undefined
      const values = existing ?? []
      values.push(detail)
      if (existing === undefined) {
        // defineProperty keeps names such as __proto__ from invoking the
        // inherited setter instead of creating an own field.
        Object.defineProperty(fields, key, {
          value: values,
          enumerable: true,
          configurable: true,
          writable: true,
        })
      }
    }
    if (Array.isArray(errors)) {
      for (const item of errors) {
        if (item === null || typeof item !== "object") {
          continue
        }
        add(item.field || item.pointer || "", item.detail)
      }
      return fields
    }
    if (typeof errors === "object") {
      for (const key of Object.keys(errors).sort()) {
        const details = errors[key]
        if (!Array.isArray(details)) {
          continue
        }
        for (const detail of details) {
          add(key, detail)
        }
      }
    }
    return fields
  }
}

/** Reports a redirect that a session request refused to follow. */
export class RedirectError extends Error {
  constructor(
    message = "client: session request refused to follow a redirect",
  ) {
    super(message)
    this.name = "RedirectError"
  }
}

/** Reports a response body that did not match its declared type. */
export class DecodeError extends Error {
  readonly status: number
  override readonly cause: unknown

  constructor(status: number, cause: unknown) {
    super(`decode response status ${status}`)
    this.name = "DecodeError"
    this.status = status
    this.cause = cause
  }
}

export function apiError(
  status: number,
  headers: Headers,
  body: Uint8Array,
): ApiError {
  const contentType = headers.get("Content-Type") ?? ""
  if (!isProblemContentType(contentType)) {
    return new ApiError(status, headers, body)
  }
  const text = new TextDecoder().decode(body)
  if (text === "") {
    return new ApiError(status, headers, body)
  }
  let problem: unknown
  try {
    problem = JSON.parse(text)
  } catch {
    return new ApiError(status, headers, body)
  }
  if (
    problem === null ||
    typeof problem !== "object" ||
    Array.isArray(problem)
  ) {
    return new ApiError(status, headers, body)
  }
  return new ApiError(status, headers, body, problem as ProblemDetails)
}

/** Decodes a JSON response body, reporting malformed data as DecodeError. */
export function decodeJson<T>(status: number, body: Uint8Array): T {
  try {
    return JSON.parse(new TextDecoder().decode(body)) as T
  } catch (error) {
    throw new DecodeError(status, error)
  }
}

/** Decodes a response body as UTF-8 text. */
export function decodeText(body: Uint8Array): string {
  return new TextDecoder().decode(body)
}

function isProblemContentType(contentType: string): boolean {
  const mediaType = contentType.split(";", 1)[0]?.trim().toLowerCase() ?? ""
  return (
    mediaType === problemMediaType ||
    mediaType === "application/json" ||
    mediaType.endsWith("+json")
  )
}
