import { readLimited } from "./body.js"
import { CSRFManager, isCSRFProblem, type CSRFConfig } from "./csrf.js"
import { ApiError, DecodeError, apiError } from "./errors.js"
import { appendQuery, rawQueryURL } from "./query.js"
import { RefreshManager, type RefreshConfig } from "./refresh.js"
import type {
  AuthProvider,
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
  /** CSRF token management for cookie sessions. */
  csrf?: CSRFConfig
  /** Transparent session refresh on 401. */
  refresh?: RefreshConfig
  /** Called when a session cannot be refreshed. */
  onUnauthorized?: () => void | Promise<void>
}

interface RequestPolicy {
  allowRefresh?: boolean
  skipCSRF?: boolean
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
  private readonly csrfManager?: CSRFManager
  private readonly refreshManager?: RefreshManager
  private readonly onUnauthorized?: () => void | Promise<void>

  constructor(options: HttpClientOptions = {}) {
    this.baseUrl = options.baseUrl
    this.fetchImpl = options.fetch ?? ((input, init) => fetch(input, init))
    this.defaultHeaders = options.headers
    this.credentials = options.credentials ?? "same-origin"
    this.auth = toArray(options.auth)
    this.security = options.security ?? {}
    this.requestInterceptors = options.requestInterceptors ?? []
    this.responseInterceptors = options.responseInterceptors ?? []
    const maxErrorBytes = options.maxErrorBytes ?? defaultMaxErrorBytes
    if (!Number.isFinite(maxErrorBytes) || maxErrorBytes <= 0) {
      throw new Error("client: max error bytes must be positive")
    }
    this.maxErrorBytes = maxErrorBytes
    this.apiVersion = options.apiVersion
    this.apiVersionHeader = options.apiVersionHeader ?? defaultAPIVersionHeader
    this.defaultAccept = options.accept
    this.csrfManager =
      options.csrf != null
        ? new CSRFManager(options.csrf, this.maxErrorBytes)
        : undefined
    this.refreshManager =
      options.refresh != null
        ? new RefreshManager(options.refresh)
        : undefined
    this.onUnauthorized = options.onUnauthorized
  }

  /** Sends a request and decodes its successful response. */
  async request<T>(
    request: RequestOptions,
    decode: ResponseDecoder<T>,
  ): Promise<T> {
    const response = await this.execute(request)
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
    const response = await this.execute(request)
    return {
      status: response.status,
      headers: response.headers,
      body: response.body ?? emptyStream(),
    }
  }

  /** Returns the current CSRF token, or an empty string when none is known. */
  csrfToken(): string {
    return this.csrfManager?.tokenValue() ?? ""
  }

  /** Fetches a new CSRF token eagerly. */
  fetchCSRFToken(signal?: AbortSignal): Promise<void> {
    if (this.csrfManager === undefined) {
      return Promise.reject(new Error("client: CSRF is not configured"))
    }
    if (signal?.aborted === true) {
      return Promise.reject(abortReason(signal))
    }
    return abortable(
      this.csrfManager.fetch(true, (request) =>
        this.sendOnce(request, { skipCSRF: true }),
      ),
      signal,
    )
  }

  /** Performs a session refresh eagerly. */
  refresh(signal?: AbortSignal): Promise<void> {
    if (this.refreshManager === undefined) {
      return Promise.reject(new Error("client: session refresh is not configured"))
    }
    if (signal?.aborted === true) {
      return Promise.reject(abortReason(signal))
    }
    return abortable(
      this.refreshManager.refresh(0, true, () => this.refreshRequest()),
      signal,
    )
  }

  private successful(status: number, allowNotModified?: boolean): boolean {
    return (
      (status >= 200 && status < 300) ||
      (allowNotModified === true && status === 304)
    )
  }

  private async execute(
    request: RequestOptions,
    policy: RequestPolicy = {},
  ): Promise<Response> {
    const signal = request.signal
    const replayable = isReplayableBody(request.body)
    const session = this.isSessionOrigin(
      this.resolve(request.path, request.baseUrl),
      request.baseUrl,
    )
    let csrfAttempts = 0
    let refreshed = false

    for (;;) {
      const revision = this.refreshManager?.revision() ?? 0
      const sentAt = Date.now()
      const response = await this.sendOnce(request, policy)
      if (this.successful(response.status, request.allowNotModified)) {
        return response
      }

      const body = await readLimited(response, this.maxErrorBytes)
      const apiErr = apiError(response.status, response.headers, body)

      if (
        replayable &&
        session &&
        this.csrfManager !== undefined &&
        response.status === 403 &&
        csrfAttempts < this.csrfManager.maxRetries &&
        isCSRFProblem(apiErr.problem, body)
      ) {
        csrfAttempts++
        await abortable(
          this.csrfManager.fetch(true, (csrfRequest) =>
            this.sendOnce(
              { ...csrfRequest, baseUrl: request.baseUrl },
              { skipCSRF: true },
            ),
          ),
          signal,
        )
        continue
      }

      if (
        replayable &&
        session &&
        policy.allowRefresh !== false &&
        this.refreshManager !== undefined &&
        response.status === 401 &&
        !this.refreshManager.isAuthPath(request.path)
      ) {
        if (refreshed) {
          this.notifyUnauthorized()
          throw this.errorFrom(request, response, body)
        }

        try {
          await abortable(
            this.refreshManager.refresh(
              revision,
              false,
              () => this.refreshRequest(request.baseUrl),
              sentAt,
            ),
            signal,
          )
        } catch (refreshErr) {
          if (signal?.aborted === true) {
            throw abortReason(signal)
          }
          if (refreshErr instanceof ApiError && refreshErr.status === 401) {
            if (this.refreshManager.recentlyRefreshed()) {
              this.refreshManager.markRefreshed()
              refreshed = true
              continue
            }
            this.notifyUnauthorized()
          }
          throw this.errorFrom(request, response, body)
        }

        refreshed = true
        continue
      }

      throw this.errorFrom(request, response, body)
    }
  }

  private async sendOnce(
    request: RequestOptions,
    policy: RequestPolicy = {},
  ): Promise<Response> {
    const method = request.method.toUpperCase()
    const url = this.resolve(request.path, request.baseUrl)
    const session = this.isSessionOrigin(url, request.baseUrl)
    if (
      this.csrfManager !== undefined &&
      session &&
      policy.skipCSRF !== true &&
      !this.csrfManager.isSafe(method)
    ) {
      await abortable(
        this.csrfManager.ensure((csrfRequest) =>
          this.sendOnce(
            { ...csrfRequest, baseUrl: request.baseUrl },
            { skipCSRF: true },
          ),
        ),
        request.signal,
      )
    }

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
    if (
      this.csrfManager !== undefined &&
      session &&
      !this.csrfManager.isSafe(method)
    ) {
      const token = this.csrfManager.tokenValue()
      if (token !== "" && !headers.get(this.csrfManager.headerName)) {
        headers.set(this.csrfManager.headerName, token)
      }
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
    if (isReadableStream(fetchInit.body) && fetchInit.duplex === undefined) {
      fetchInit.duplex = "half"
    }

    const response = await this.fetchImpl(finalURL, fetchInit)
    this.csrfManager?.observe(response.headers)
    for (const interceptor of this.responseInterceptors) {
      await interceptor(response)
    }
    return response
  }

  private async refreshRequest(baseUrl?: string): Promise<void> {
    if (this.refreshManager === undefined) {
      throw new Error("client: session refresh is not configured")
    }
    const response = await this.execute(
      { method: "POST", path: this.refreshManager.path, baseUrl },
      { allowRefresh: false },
    )
    try {
      await response.body?.cancel()
    } catch {
      // A response interceptor may already have consumed the body.
    }
  }

  private errorFrom(
    request: RequestOptions,
    response: Response,
    body: Uint8Array,
  ): Error {
    if (request.errorDecoder != null) {
      return request.errorDecoder.decode(
        response.status,
        response.headers,
        body,
      )
    }
    return apiError(response.status, response.headers, body)
  }

  private notifyUnauthorized(): void {
    try {
      void Promise.resolve(this.onUnauthorized?.()).catch(() => {})
    } catch {
      // A session handler must not replace the request's error.
    }
  }

  private isSessionOrigin(url: URL, requestBaseUrl?: string): boolean {
    // The client base URL is the trusted session origin. A per-request base
    // URL defines it only when the client has none.
    const base = this.baseUrl ?? requestBaseUrl
    if (base === undefined || base === "") {
      return false
    }
    return url.origin === new URL(base).origin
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

function isReplayableBody(body: RequestOptions["body"]): boolean {
  return !isReadableStream(body)
}

function isReadableStream(body: unknown): boolean {
  return Object.prototype.toString.call(body) === "[object ReadableStream]"
}

function abortable<T>(promise: Promise<T>, signal?: AbortSignal): Promise<T> {
  if (signal === undefined) {
    return promise
  }
  if (signal.aborted) {
    return Promise.reject(abortReason(signal))
  }
  return new Promise<T>((resolve, reject) => {
    const onAbort = (): void => reject(abortReason(signal))
    signal.addEventListener("abort", onAbort, { once: true })
    promise.then(
      (value) => {
        signal.removeEventListener("abort", onAbort)
        resolve(value)
      },
      (error) => {
        signal.removeEventListener("abort", onAbort)
        reject(error)
      },
    )
  })
}

function abortReason(signal: AbortSignal): unknown {
  return (
    signal.reason ?? new DOMException("The request was aborted.", "AbortError")
  )
}

function emptyStream(): ReadableStream<Uint8Array> {
  return new ReadableStream<Uint8Array>({
    start(controller) {
      controller.close()
    },
  })
}
