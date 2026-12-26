/** A JSON value. */
export type JsonValue =
  | string
  | number
  | boolean
  | null
  | JsonValue[]
  | { [key: string]: JsonValue }

/** RFC 9457 Problem Details. */
export interface ProblemDetails {
  type?: string
  title?: string
  status?: number
  detail?: string
  instance?: string
  errors?:
    | Array<{
        detail?: string
        field?: string
        pointer?: string
      } | null>
    | Record<string, string[]>
  [key: string]: unknown
}

/** A scalar value accepted in a query string. */
export type QueryScalar = string | number | boolean

/** A query parameter value. Arrays are repeated. */
export type QueryValue =
  | QueryScalar
  | null
  | undefined
  | readonly QueryScalar[]

/** Query parameters keyed by wire name. */
export type QueryValues = Record<string, QueryValue>

/** One response after its body has been read. */
export interface ResponseData {
  status: number
  headers: Headers
  body: Uint8Array
}

/** Decodes one complete response into a typed value. */
export type ResponseDecoder<T> = (response: ResponseData) => T

/** Decodes a non-2xx response into a typed error. */
export interface ErrorDecoder {
  decode(status: number, headers: Headers, body: Uint8Array): Error
}

/** Per-call options shared by generated methods. */
export interface CallOptions {
  /** Aborts the request when the signal fires. */
  signal?: AbortSignal | undefined
  /** Extra request headers for this call. */
  headers?: HeadersInit
}

/** One security scheme in a request requirement. */
export interface SecurityScheme {
  /** Scheme name from the OpenAPI document. */
  name: string
  /** OAuth2 or OpenID Connect scopes required by the operation. */
  scopes?: readonly string[]
}

/** A request built by generated code. */
export interface RequestOptions {
  method: string
  path: string
  query?: QueryValues
  /** Raw query text appended without re-encoding. */
  rawQuery?: string
  /** Cookie name=value pairs sent in the Cookie header. */
  cookies?: readonly string[]
  headers?: HeadersInit
  body?: BodyInit | Uint8Array | null
  signal?: AbortSignal | undefined
  allowNotModified?: boolean
  errorDecoder?: ErrorDecoder
  /** Overrides the client base URL for this request. */
  baseUrl?: string
  /**
   * Alternative security requirements. Each entry is an AND group; the first
   * group whose schemes are all configured is applied. An empty array marks
   * the operation as explicitly unauthenticated.
   */
  security?: ReadonlyArray<readonly SecurityScheme[]>
}

/** A response whose body has not been read yet. */
export interface StreamResponse {
  status: number
  headers: Headers
  body: ReadableStream<Uint8Array>
}

/** Context passed to request interceptors and auth providers. */
export interface RequestContext {
  url: URL
  init: RequestInit
}

/** Mutates an outgoing request before it is sent. */
export type RequestInterceptor = (
  context: RequestContext,
) => void | Promise<void>

/** Inspects a response before it is decoded. */
export type ResponseInterceptor = (
  response: Response,
) => void | Promise<void>

/** Supplies credentials for a request. */
export interface AuthProvider {
  apply(context: RequestContext): void | Promise<void>
}

/** Supplies credentials for one named OpenAPI security scheme. */
export interface SecurityProvider {
  apply(
    context: RequestContext,
    scopes: readonly string[],
  ): void | Promise<void>
}
