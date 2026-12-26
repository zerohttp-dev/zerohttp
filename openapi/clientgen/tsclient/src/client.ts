import { readLimited } from "./body.js"
import { setCookieHeader } from "./cookies.js"
import {
  CSRFManager,
  isCSRFProblem,
  validateCSRFConfig,
  type CSRFConfig,
} from "./csrf.js"
import { ApiError, DecodeError, RedirectError, apiError } from "./errors.js"
import { appendQuery, rawQueryURL } from "./query.js"
import {
  RefreshManager,
  validateRefreshConfig,
  type RefreshConfig,
} from "./refresh.js"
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

// csrfBootstrapFailures marks token endpoint errors so the refresh path can
// retry without CSRF without changing the error type callers observe.
const csrfBootstrapFailures = new WeakSet<ApiError>()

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
  noRedirect?: boolean
  requireSameOrigin?: boolean
}

interface SessionScope {
  active: boolean
  base: string
  key: string
  origin: string
}

const inactiveSession: SessionScope = {
  active: false,
  base: "",
  key: "",
  origin: "",
}

/** A fetch-based HTTP client used by generated TypeScript clients. */
export class HttpClient {
  readonly baseUrl?: string | undefined
  private readonly fetchImpl: typeof fetch
  private readonly defaultHeaders?: HeadersInit | undefined
  private readonly credentials: RequestCredentials
  private readonly auth: readonly AuthProvider[]
  private readonly security: Readonly<Record<string, SecurityProvider>>
  private readonly requestInterceptors: readonly RequestInterceptor[]
  private readonly responseInterceptors: readonly ResponseInterceptor[]
  private readonly maxErrorBytes: number
  private readonly apiVersion?: string | undefined
  private readonly apiVersionHeader: string
  private readonly defaultAccept?: string | undefined
  private readonly csrfConfig?: CSRFConfig | undefined
  private readonly refreshConfig?: RefreshConfig | undefined
  private readonly csrfManagers = new Map<string, CSRFManager>()
  private readonly refreshManagers = new Map<string, RefreshManager>()
  private readonly onUnauthorized?: (() => void | Promise<void>) | undefined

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
    const apiVersionHeader = (options.apiVersionHeader ?? defaultAPIVersionHeader).trim()
    if (apiVersionHeader === "") {
      throw new Error("client: API version header cannot be empty")
    }
    if (!/^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/.test(apiVersionHeader)) {
      throw new Error("client: API version header is not a valid HTTP token")
    }
    this.apiVersionHeader = apiVersionHeader
    if (options.apiVersion !== undefined) {
      const apiVersion = options.apiVersion.trim()
      if (apiVersion === "") {
        throw new Error("client: API version cannot be empty")
      }
      this.apiVersion = apiVersion
    }
    this.defaultAccept = options.accept
    this.csrfConfig = options.csrf ?? undefined
    this.refreshConfig = options.refresh ?? undefined
    if (this.csrfConfig !== undefined) {
      validateCSRFConfig(this.csrfConfig)
    }
    if (this.refreshConfig !== undefined) {
      validateRefreshConfig(this.refreshConfig)
    }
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

  /** Returns the client CSRF token for the client base URL, if known. */
  csrfToken(): string {
    const manager = this.csrfFor(this.defaultSession())
    return manager?.tokenValue() ?? ""
  }

  /** Fetches a new CSRF token eagerly. */
  fetchCSRFToken(signal?: AbortSignal): Promise<void> {
    if (this.csrfConfig === undefined) {
      return Promise.reject(new Error("client: CSRF is not configured"))
    }
    const session = this.defaultSession()
    if (!session.active) {
      return Promise.reject(new Error("client: base URL is required for CSRF"))
    }
    const manager = this.csrfFor(session)
    if (manager === undefined) {
      return Promise.reject(new Error("client: CSRF is not configured"))
    }
    if (signal?.aborted === true) {
      return Promise.reject(abortReason(signal))
    }
    return abortable(() => manager.fetch(true, this.csrfSender(session)), signal)
  }

  /** Performs a session refresh eagerly. */
  refresh(signal?: AbortSignal): Promise<void> {
    if (this.refreshConfig === undefined) {
      return Promise.reject(new Error("client: session refresh is not configured"))
    }
    const session = this.defaultSession()
    if (!session.active) {
      return Promise.reject(
        new Error("client: base URL is required for session refresh"),
      )
    }
    const manager = this.refreshFor(session)
    if (manager === undefined) {
      return Promise.reject(new Error("client: session refresh is not configured"))
    }
    if (signal?.aborted === true) {
      return Promise.reject(abortReason(signal))
    }
    return abortable(
      () => manager.refresh(0, true, () => this.refreshRequest(session.base)),
      signal,
    )
  }

  private defaultSession(): SessionScope {
    if (this.baseUrl === undefined || this.baseUrl === "") {
      return inactiveSession
    }
    return this.sessionForBase(this.baseUrl)
  }

  private sessionForBase(base: string): SessionScope {
    try {
      const url = new URL(base)
      return { active: true, base, key: sessionKey(url), origin: url.origin }
    } catch {
      return inactiveSession
    }
  }

  private resolveSession(request: RequestOptions): {
    url: URL
    session: SessionScope
  } {
    const url = this.resolve(request.path, request.baseUrl)
    if (this.baseUrl !== undefined && this.baseUrl !== "") {
      const trusted = this.sessionForBase(this.baseUrl)
      if (!trusted.active || trusted.origin !== url.origin) {
        return { url, session: inactiveSession }
      }
      if (
        !isAbsoluteUrl(request.path) &&
        request.baseUrl !== undefined &&
        request.baseUrl !== ""
      ) {
        const effective = this.sessionForBase(request.baseUrl)
        if (effective.active && effective.origin === trusted.origin) {
          return { url, session: effective }
        }
      }
      return { url, session: trusted }
    }
    if (isAbsoluteUrl(request.path)) {
      return {
        url,
        session: {
          active: true,
          base: url.origin,
          key: url.origin,
          origin: url.origin,
        },
      }
    }
    if (request.baseUrl === undefined || request.baseUrl === "") {
      return { url, session: inactiveSession }
    }
    return { url, session: this.sessionForBase(request.baseUrl) }
  }

  private csrfFor(session: SessionScope): CSRFManager | undefined {
    if (!session.active || this.csrfConfig === undefined) {
      return undefined
    }
    let manager = this.csrfManagers.get(session.key)
    if (manager === undefined) {
      manager = new CSRFManager(this.csrfConfig, this.maxErrorBytes)
      this.csrfManagers.set(session.key, manager)
    }
    return manager
  }

  private refreshFor(session: SessionScope): RefreshManager | undefined {
    if (!session.active || this.refreshConfig === undefined) {
      return undefined
    }
    let manager = this.refreshManagers.get(session.key)
    if (manager === undefined) {
      manager = new RefreshManager(this.refreshConfig, session.origin)
      this.refreshManagers.set(session.key, manager)
    }
    return manager
  }

  private authPath(requestPath: string, url: URL): string {
    if (isAbsoluteUrl(requestPath)) {
      return url.pathname
    }
    // Auth paths are configured relative to the base URL, so compare the
    // request path rather than the resolved pathname, which includes the base
    // path prefix.
    const path = requestPath.split(/[?#]/, 1)[0] ?? ""
    if (path === "") {
      return "/"
    }
    return path.startsWith("/") ? path : `/${path}`
  }

  private isSessionResponse(
    response: Response,
    session: SessionScope,
  ): boolean {
    if (!session.active) {
      return false
    }
    if (response.url === "") {
      return true
    }
    try {
      return new URL(response.url).origin === session.origin
    } catch {
      return false
    }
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
    const { url, session } = this.resolveSession(request)
    const csrf = this.csrfFor(session)
    const refresh = this.refreshFor(session)
    const authPath = this.authPath(request.path, url)
    let csrfAttempts = 0
    let refreshed = false

    for (;;) {
      const revision = refresh?.revision() ?? 0
      const sentAt = Date.now()
      const csrfToken = csrf?.tokenValue() ?? ""
      const response = await this.sendOnce(request, policy)
      if (isAborted(signal)) {
        await cancelBody(response)
        throw abortReason(signal)
      }
      const responseSession = this.isSessionResponse(response, session)
      if (this.successful(response.status, request.allowNotModified)) {
        if (policy.requireSameOrigin === true && !responseSession) {
          throw new RedirectError()
        }
        return response
      }

      const body = await readLimited(response, this.maxErrorBytes)
      const apiErr = apiError(response.status, response.headers, body)

      if (
        replayable &&
        csrf !== undefined &&
        responseSession &&
        response.status === 403 &&
        csrfAttempts < csrf.maxRetries &&
        isCSRFProblem(apiErr.problem, body)
      ) {
        csrfAttempts++
        const rotated = response.headers.get(csrf.headerName) ?? ""
        if (rotated !== "" && rotated !== csrfToken) {
          // The rejected response supplied a usable token. Retry with it
          // instead of asking the token endpoint again.
          continue
        }
        await abortable(() => csrf.fetch(true, this.csrfSender(session)), signal)
        continue
      }

      if (
        replayable &&
        refresh !== undefined &&
        responseSession &&
        policy.allowRefresh !== false &&
        response.status === 401 &&
        !refresh.isAuthPath(authPath)
      ) {
        if (refreshed) {
          this.notifyUnauthorized()
          throw this.errorFrom(request, response, body)
        }

        try {
          await abortable(
            () =>
              refresh.refresh(
                revision,
                false,
                () => this.refreshRequest(session.base),
                sentAt,
              ),
            signal,
          )
        } catch (refreshErr) {
          if (signal?.aborted === true) {
            throw abortReason(signal)
          }
          if (refreshErr instanceof ApiError && refreshErr.status === 401) {
            if (refresh.recentlyRefreshed()) {
              refresh.markRefreshed()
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

  // csrfSender fetches a token through sendOnce and refuses a response from
  // another origin, which a custom fetch or service worker could synthesize.
  private csrfSender(
    session: SessionScope,
  ): (request: RequestOptions) => Promise<Response> {
    return async (request) => {
      const response = await this.sendOnce(
        { ...request, baseUrl: session.base },
        { skipCSRF: true },
      )
      if (!this.isSessionResponse(response, session)) {
        await cancelBody(response)
        throw new RedirectError()
      }
      return response
    }
  }

  private async sendOnce(
    request: RequestOptions,
    policy: RequestPolicy = {},
  ): Promise<Response> {
    if (isAborted(request.signal)) {
      throw abortReason(request.signal)
    }
    const method = request.method.toUpperCase()
    const { url, session } = this.resolveSession(request)
    const csrf = this.csrfFor(session)
    if (
      csrf !== undefined &&
      policy.skipCSRF !== true &&
      !csrf.isSafe(method)
    ) {
      try {
        await abortable(() => csrf.ensure(this.csrfSender(session)), request.signal)
      } catch (error) {
        if (error instanceof ApiError) {
          csrfBootstrapFailures.add(error)
        }
        throw error
      }
    }

    appendQuery(url, request.query)

    const headers = new Headers(this.defaultHeaders)
    new Headers(request.headers).forEach((value, name) => {
      headers.set(name, value)
    })
    if (this.apiVersion !== undefined && !headers.has(this.apiVersionHeader)) {
      headers.set(this.apiVersionHeader, this.apiVersion)
    }
    if (!headers.has("Accept")) {
      headers.set("Accept", this.defaultAccept ?? "application/json")
    }
    if (request.cookies !== undefined && request.cookies.length > 0) {
      const existing = headers.get("Cookie")
      const cookies = request.cookies.join("; ")
      setCookieHeader(
        headers,
        existing === null || existing === "" ? cookies : `${existing}; ${cookies}`,
      )
    }
    if (
      csrf !== undefined &&
      policy.skipCSRF !== true &&
      !csrf.isSafe(method)
    ) {
      const token = csrf.tokenValue()
      if (token !== "" && !headers.get(csrf.headerName)) {
        headers.set(csrf.headerName, token)
      }
    }

    const init: RequestInit = {
      method: request.method,
      headers,
      credentials: this.credentials,
    }
    if (request.signal !== undefined) {
      init.signal = request.signal
    }
    if (request.body !== undefined && request.body !== null) {
      init.body = request.body as BodyInit
    }
    const noRedirect =
      policy.noRedirect === true ||
      (csrf !== undefined &&
        (policy.skipCSRF === true ||
          (!csrf.isSafe(method) && headers.get(csrf.headerName) !== null)))
    if (noRedirect) {
      init.redirect = "manual"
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

    let response = await this.fetchImpl(finalURL, fetchInit)
    if (noRedirect && isRedirectResponse(response)) {
      response = await this.followSameOrigin(finalURL, fetchInit, response)
    }
    if (csrf !== undefined && this.isSessionResponse(response, session)) {
      csrf.observe(response.headers)
    }
    for (const interceptor of this.responseInterceptors) {
      await interceptor(response)
    }
    return response
  }

  // followSameOrigin follows a redirect for a sensitive request only when the
  // target has the same origin. Browsers expose manual redirects as an opaque
  // response without Location, so every redirect is refused there.
  private async followSameOrigin(
    url: string,
    init: RequestInit,
    response: Response,
  ): Promise<Response> {
    let currentURL: URL
    try {
      currentURL = new URL(url)
    } catch {
      await cancelBody(response)
      throw new RedirectError()
    }
    let currentInit = init
    for (let redirects = 0; ; redirects++) {
      if (redirects >= maxSessionRedirects) {
        await cancelBody(response)
        throw new RedirectError()
      }
      const location = response.headers.get("Location")
      if (location === null) {
        await cancelBody(response)
        throw new RedirectError()
      }
      let target: URL
      try {
        target = new URL(location, currentURL)
      } catch {
        await cancelBody(response)
        throw new RedirectError()
      }
      if (target.origin !== currentURL.origin) {
        await cancelBody(response)
        throw new RedirectError()
      }
      try {
        currentInit = redirectInit(response.status, currentInit)
      } catch (error) {
        await cancelBody(response)
        throw error
      }
      currentURL = target
      try {
        await response.body?.cancel()
      } catch {
        // The redirect response has no meaningful body to drain.
      }
      response = await this.fetchImpl(currentURL.toString(), currentInit)
      if (!isRedirectResponse(response)) {
        return response
      }
    }
  }

  private async refreshRequest(baseUrl: string): Promise<void> {
    if (this.refreshConfig === undefined) {
      throw new Error("client: session refresh is not configured")
    }
    const request: RequestOptions = {
      method: "POST",
      path: this.refreshConfig.path,
      baseUrl,
    }
    const policy: RequestPolicy = {
      allowRefresh: false,
      noRedirect: true,
      requireSameOrigin: true,
    }
    let response: Response
    try {
      response = await this.execute(request, policy)
    } catch (error) {
      // An expired session can also reject the CSRF bootstrap. Retry the
      // refresh once without a token so the two bootstrap paths cannot
      // deadlock, mirroring the Go runtime.
      if (
        !(error instanceof ApiError) ||
        error.status !== 401 ||
        !csrfBootstrapFailures.has(error)
      ) {
        throw error
      }
      response = await this.execute(request, { ...policy, skipCSRF: true })
    }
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
  return ({ status, headers, body }) => {
    if (body.byteLength === 0) {
      throw new DecodeError(status, new Error("empty response body"))
    }
    const contentType = headers.get("Content-Type")
    if (!isJSONContentType(contentType)) {
      throw new DecodeError(
        status,
        new Error(`unexpected content type ${JSON.stringify(contentType ?? "")}`),
      )
    }
    try {
      return JSON.parse(new TextDecoder().decode(body)) as T
    } catch (error) {
      throw new DecodeError(status, error)
    }
  }
}

function isJSONContentType(contentType: string | null): boolean {
  if (contentType === null || contentType.trim() === "") {
    return true
  }
  const mediaType = contentType.split(";", 1)[0]?.trim().toLowerCase() ?? ""
  return (
    mediaType === "application/json" ||
    mediaType === "application/problem+json" ||
    mediaType.endsWith("+json")
  )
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

function sessionKey(url: URL): string {
  const path = url.pathname === "/" ? "" : url.pathname.replace(/\/$/, "")
  return `${url.origin}${path}`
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

const redirectStatuses = new Set([301, 302, 303, 307, 308])
const maxSessionRedirects = 10

function isRedirectResponse(response: Response): boolean {
  return (
    response.status === 0 ||
    response.type === "opaqueredirect" ||
    redirectStatuses.has(response.status)
  )
}

// redirectInit applies the fetch method rules for one redirect hop.
function redirectInit(status: number, init: RequestInit): RequestInit {
  const method = (init.method ?? "GET").toUpperCase()
  let switchToGet = false
  if (status === 301 || status === 302) {
    switchToGet = method === "POST"
  } else if (status === 303) {
    switchToGet = method !== "GET" && method !== "HEAD"
  }
  if (!switchToGet) {
    if (isReadableStream(init.body)) {
      // A stream body cannot be replayed to the redirect target.
      throw new RedirectError()
    }
    return init
  }
  const headers = new Headers(init.headers)
  headers.delete("content-type")
  headers.delete("content-length")
  const next: RequestInit = { ...init, method: "GET", headers }
  delete next.body
  return next
}

async function cancelBody(response: Response): Promise<void> {
  try {
    await response.body?.cancel()
  } catch {
    // The body may already be consumed or locked.
  }
}

function abortable<T>(
  start: () => Promise<T>,
  signal?: AbortSignal,
): Promise<T> {
  if (signal === undefined) {
    return start()
  }
  if (signal.aborted) {
    return Promise.reject(abortReason(signal))
  }
  const promise = start()
  if (signal.aborted) {
    promise.catch(() => {})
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

function isAborted(signal: AbortSignal | undefined): boolean {
  return signal?.aborted === true
}

function abortReason(signal: AbortSignal | undefined): unknown {
  return (
    signal?.reason ?? new DOMException("The request was aborted.", "AbortError")
  )
}

function emptyStream(): ReadableStream<Uint8Array> {
  return new ReadableStream<Uint8Array>({
    start(controller) {
      controller.close()
    },
  })
}
