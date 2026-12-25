import { apiError, DecodeError } from "./errors.js"
import { appendQuery, rawQueryURL } from "./query.js"
import type {
  AuthProvider,
  ErrorDecoder,
  RequestInterceptor,
  RequestOptions,
  ResponseDecoder,
  ResponseInterceptor,
  SecurityProvider,
  SecurityScheme,
  StreamResponse,
} from "./types.js"

const defaultMaxErrorBytes = 1 << 20
const defaultAPIVersionHeader = "API-Version"

/** Options shared by every request from one client. */
export interface HttpClientOptions {
  /** Base URL for relative request paths. */
  baseUrl?: string
  /** Fetch implementation. Defaults to the global fetch. */
  fetch?: typeof fetch
  /** Headers sent with every request. */
  headers?: HeadersInit
  /** Fetch credentials mode. Defaults to "same-origin". */
  credentials?: RequestCredentials
  /** Credential providers applied to every request. */
  auth?: AuthProvider | readonly AuthProvider[]
  /** Named security schemes used by operations with security requirements. */
  security?: Readonly<Record<string, SecurityProvider>>
  /** Mutate outgoing requests before they are sent. */
  requestInterceptors?: readonly RequestInterceptor[]
  /** Inspect responses before decoding. */
  responseInterceptors?: readonly ResponseInterceptor[]
  /** Maximum bytes read from an error response. */
  maxErrorBytes?: number
  /** API version sent with every request. */
  apiVersion?: string
  /** Header carrying the API version. Defaults to "API-Version". */
  apiVersionHeader?: string
  /** Default Accept header for operations that select no representation. */
  accept?: string
}

/** A fetch-based HTTP client used by generated TypeScript clients. */
export class HttpClient {
  readonly baseUrl?: string
  private readonly fetchImpl: typeof fetch
  private readonly defaultHeaders?: HeadersInit
  private readonly credentials: RequestCredentials
  private readonly auth: readonly AuthProvider[]
  private readonly security: Readonly<Record<string, SecurityProvider>>
  private readonly requestInterceptors: readonly RequestInterceptor[]
  private readonly responseInterceptors: readonly ResponseInterceptor[]
  private readonly maxErrorBytes: number
  private readonly apiVersion?: string
  private readonly apiVersionHeader: string
  private readonly defaultAccept?: string

  constructor(options: HttpClientOptions = {}) {
    this.baseUrl = options.baseUrl
    this.fetchImpl = options.fetch ?? ((input, init) => fetch(input, init))
    this.defaultHeaders = options.headers
    this.credentials = options.credentials ?? "same-origin"
    this.auth = toArray(options.auth)
    this.security = options.security ?? {}
    this.requestInterceptors = options.requestInterceptors ?? []
    this.responseInterceptors = options.responseInterceptors ?? []
    this.maxErrorBytes = options.maxErrorBytes ?? defaultMaxErrorBytes
    this.apiVersion = options.apiVersion
    this.apiVersionHeader = options.apiVersionHeader ?? defaultAPIVersionHeader
    this.defaultAccept = options.accept
  }

  /** Sends a request and decodes its successful response. */
  async request<T>(
    request: RequestOptions,
    decode: ResponseDecoder<T>,
  ): Promise<T> {
    const response = await this.send(request)
    if (!this.successful(response.status, request.allowNotModified)) {
      throw await this.error(response, request.errorDecoder)
    }
    const body = new Uint8Array(await response.arrayBuffer())
    try {
      return decode({ status: response.status, headers: response.headers, body })
    } catch (error) {
      if (error instanceof DecodeError) {
        throw error
      }
      throw new DecodeError(response.status, error)
    }
  }

  /** Sends a request and parses a JSON response. */
  requestJSON<T>(request: RequestOptions): Promise<T> {
    return this.request(request, jsonResponse<T>())
  }

  /** Sends a request and returns a text response. */
  requestText(request: RequestOptions): Promise<string> {
    return this.request(request, textResponse())
  }

  /** Sends a request and returns the response bytes. */
  requestBytes(request: RequestOptions): Promise<Uint8Array> {
    return this.request(request, bytesResponse())
  }

  /** Sends a request that must not return a body. */
  requestNoContent(request: RequestOptions): Promise<void> {
    return this.request(request, noContentResponse())
  }

  /** Sends a request and returns the response body as a stream. */
  async stream(request: RequestOptions): Promise<StreamResponse> {
    const response = await this.send(request)
    if (!this.successful(response.status, request.allowNotModified)) {
      throw await this.error(response, request.errorDecoder)
    }
    return {
      status: response.status,
      headers: response.headers,
      body: response.body ?? emptyStream(),
    }
  }

  private successful(status: number, allowNotModified?: boolean): boolean {
    return (
      (status >= 200 && status < 300) ||
      (allowNotModified === true && status === 304)
    )
  }

  private async send(request: RequestOptions): Promise<Response> {
    const url = this.resolve(request.path, request.baseUrl)
    appendQuery(url, request.query)

    const headers = new Headers(this.defaultHeaders)
    new Headers(request.headers).forEach((value, name) => {
      headers.set(name, value)
    })
    if (this.apiVersion !== undefined && !headers.has(this.apiVersionHeader)) {
      headers.set(this.apiVersionHeader, this.apiVersion)
    }
    if (this.defaultAccept !== undefined && !headers.has("Accept")) {
      headers.set("Accept", this.defaultAccept)
    }
    if (request.cookies !== undefined && request.cookies.length > 0) {
      const existing = headers.get("Cookie")
      const cookies = request.cookies.join("; ")
      headers.set("Cookie", existing === null ? cookies : `${existing}; ${cookies}`)
    }

    const init: RequestInit = {
      method: request.method,
      headers,
      credentials: this.credentials,
      signal: request.signal,
    }
    if (request.body !== undefined && request.body !== null) {
      init.body = request.body as BodyInit
    }

    const context = { url, init }
    for (const interceptor of this.requestInterceptors) {
      await interceptor(context)
    }
    await this.applyAuth(context, request)

    // Raw query text is appended last so URLSearchParams mutations from auth
    // or interceptors cannot re-encode reserved characters. Serializing it
    // into the final URL string avoids URL.search re-encoding apostrophes.
    const finalURL = rawQueryURL(context.url, request.rawQuery)

    const fetchInit = context.init as RequestInit & { duplex?: "half" }
    if (
      typeof ReadableStream !== "undefined" &&
      fetchInit.body instanceof ReadableStream &&
      fetchInit.duplex === undefined
    ) {
      fetchInit.duplex = "half"
    }

    const response = await this.fetchImpl(finalURL, fetchInit)
    for (const interceptor of this.responseInterceptors) {
      await interceptor(response)
    }
    return response
  }

  private async applyAuth(
    context: { url: URL; init: RequestInit },
    request: RequestOptions,
  ): Promise<void> {
    if (request.security !== undefined) {
      if (request.security.length === 0) {
        return
      }
      if (Object.keys(this.security).length > 0) {
        const requirement = selectSecurity(request.security, this.security)
        if (requirement === undefined) {
          throw new Error(
            "client: no configured credentials satisfy the security requirements",
          )
        }
        for (const scheme of requirement) {
          const provider = this.security[scheme.name]
          if (provider !== undefined) {
            await provider.apply(context, scheme.scopes ?? [])
          }
        }
        return
      }
    }
    for (const provider of this.auth) {
      await provider.apply(context)
    }
  }

  private async error(
    response: Response,
    decoder?: ErrorDecoder,
  ): Promise<Error> {
    const body = await readLimited(response, this.maxErrorBytes)
    if (decoder) {
      return decoder.decode(response.status, response.headers, body)
    }
    return apiError(response.status, response.headers, body)
  }

  private resolve(path: string, baseUrl?: string): URL {
    if (isAbsoluteUrl(path)) {
      return new URL(path)
    }
    const base = baseUrl ?? this.baseUrl
    if (base === undefined || base === "") {
      throw new Error(
        "client: base URL is required for relative request paths",
      )
    }
    // Append the request path to the base path, matching the Go client. A
    // leading slash does not discard a path prefix such as /v1.
    const parsed = new URL(base)
    const baseQuery = parsed.search
    parsed.search = ""
    parsed.hash = ""
    const baseString = parsed.toString().replace(/\/$/, "")
    const requestPath = path.startsWith("/") ? path : `/${path}`
    const url = new URL(baseString + requestPath)
    if (baseQuery !== "") {
      new URLSearchParams(baseQuery).forEach((value, name) => {
        url.searchParams.append(name, value)
      })
    }
    return url
  }
}

/** Decodes a JSON response body into T. */
export function jsonResponse<T>(): ResponseDecoder<T> {
  return ({ status, body }) => {
    if (body.byteLength === 0) {
      return undefined as T
    }
    try {
      return JSON.parse(new TextDecoder().decode(body)) as T
    } catch (error) {
      throw new DecodeError(status, error)
    }
  }
}

/** Decodes a response body as UTF-8 text. */
export function textResponse(): ResponseDecoder<string> {
  return ({ body }) => new TextDecoder().decode(body)
}

/** Returns the response body bytes unchanged. */
export function bytesResponse(): ResponseDecoder<Uint8Array> {
  return ({ body }) => body
}

/** Decodes a response that carries no body. */
export function noContentResponse(): ResponseDecoder<void> {
  return () => undefined
}

function isAbsoluteUrl(path: string): boolean {
  return /^[a-zA-Z][a-zA-Z0-9+.-]*:/.test(path)
}

function toArray(
  value: AuthProvider | readonly AuthProvider[] | undefined,
): readonly AuthProvider[] {
  if (!value) {
    return []
  }
  return Array.isArray(value) ? value : [value as AuthProvider]
}

function selectSecurity(
  alternatives: ReadonlyArray<readonly SecurityScheme[]>,
  configured: Readonly<Record<string, SecurityProvider>>,
): readonly SecurityScheme[] | undefined {
  for (const requirement of alternatives) {
    if (requirement.every((scheme) => configured[scheme.name] !== undefined)) {
      return requirement
    }
  }
  return undefined
}

async function readLimited(
  response: Response,
  limit: number,
): Promise<Uint8Array> {
  if (!response.body) {
    return new Uint8Array()
  }
  const reader = response.body.getReader()
  const chunks: Uint8Array[] = []
  let size = 0
  for (;;) {
    const { done, value } = await reader.read()
    if (done) {
      break
    }
    const remaining = limit - size
    if (remaining <= 0) {
      await reader.cancel()
      break
    }
    const chunk =
      value.byteLength > remaining ? value.subarray(0, remaining) : value
    chunks.push(chunk)
    size += chunk.byteLength
    if (chunk.byteLength < value.byteLength) {
      await reader.cancel()
      break
    }
  }
  return concat(chunks, size)
}

function concat(chunks: readonly Uint8Array[], size: number): Uint8Array {
  if (chunks.length === 1) {
    return chunks[0] ?? new Uint8Array()
  }
  const out = new Uint8Array(size)
  let offset = 0
  for (const chunk of chunks) {
    out.set(chunk, offset)
    offset += chunk.byteLength
  }
  return out
}

function emptyStream(): ReadableStream<Uint8Array> {
  return new ReadableStream<Uint8Array>({
    start(controller) {
      controller.close()
    },
  })
}
