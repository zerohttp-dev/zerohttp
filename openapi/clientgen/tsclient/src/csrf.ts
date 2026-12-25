import { readLimited } from "./body.js"
import { apiError } from "./errors.js"
import type { ProblemDetails, RequestOptions } from "./types.js"

/** Configuration for double-submit cookie CSRF protection. */
export interface CSRFConfig {
  /** Endpoint that issues a CSRF token. */
  tokenPath: string
  /**
   * Request header used to send the token and response header inspected for
   * rotation. Default: `X-CSRF-Token`.
   */
  header?: string
  /** Methods that do not require a CSRF token. Default: GET, HEAD, OPTIONS, TRACE. */
  safeMethods?: readonly string[]
  /** Retries after refetching a rejected token. Default: 2; 0 uses the default. */
  maxRetries?: number
}

const defaultCSRFHeader = "X-CSRF-Token"
const defaultSafeMethods = ["GET", "HEAD", "OPTIONS", "TRACE"] as const
const maxTokenBytes = 1 << 16
const httpToken = /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/

type CSRFRequestSender = (request: RequestOptions) => Promise<Response>

interface CSRFRequest {
  promise: Promise<boolean>
  forced: boolean
}

/** Validates CSRF configuration. */
export function validateCSRFConfig(config: CSRFConfig): void {
  if (!config.tokenPath) {
    throw new Error("client: CSRF token path is required")
  }
  if (!config.tokenPath.startsWith("/")) {
    throw new Error(
      `client: CSRF token path ${JSON.stringify(config.tokenPath)} must start with /`,
    )
  }
  const header = config.header || defaultCSRFHeader
  if (!httpToken.test(header)) {
    throw new Error(`client: invalid CSRF header name ${JSON.stringify(header)}`)
  }
  normalizedMaxRetries(config.maxRetries)
}

function normalizedMaxRetries(value: number | undefined): number {
  const configured = value ?? 2
  if (!Number.isSafeInteger(configured) || configured < 0) {
    throw new Error("client: CSRF max retries must be a non-negative integer")
  }
  return configured === 0 ? 2 : configured
}

/** Tracks a CSRF token and retries requests rejected after rotation. */
export class CSRFManager {
  readonly headerName: string
  readonly maxRetries: number
  private readonly tokenPath: string
  private readonly safeMethods: ReadonlySet<string>
  private readonly maxErrorBytes: number
  private token = ""
  private fetching: CSRFRequest | null = null

  constructor(config: CSRFConfig, maxErrorBytes: number) {
    validateCSRFConfig(config)
    const methods =
      config.safeMethods && config.safeMethods.length > 0
        ? config.safeMethods
        : defaultSafeMethods

    this.tokenPath = config.tokenPath
    this.headerName = config.header || defaultCSRFHeader
    this.safeMethods = new Set(
      methods.map((method) => method.toUpperCase()),
    )
    this.maxRetries = normalizedMaxRetries(config.maxRetries)
    this.maxErrorBytes = maxErrorBytes
  }

  /** Reports whether method does not need a CSRF token. */
  isSafe(method: string): boolean {
    return this.safeMethods.has(method.toUpperCase())
  }

  /** Returns the current token, or an empty string before one is fetched. */
  tokenValue(): string {
    return this.token
  }

  /** Captures a rotated token from a response. */
  observe(headers: Headers): void {
    const token = headers.get(this.headerName)
    if (token !== null && token !== "") {
      this.token = token
    }
  }

  /** Ensures a token is available, fetching one when necessary. */
  ensure(sender: CSRFRequestSender): Promise<void> {
    if (this.token !== "") {
      return Promise.resolve()
    }
    return this.fetch(false, sender)
  }

  /** Fetches a token. A forced fetch always makes a request. */
  async fetch(force: boolean, sender: CSRFRequestSender): Promise<void> {
    await this.requestToken(force, sender)
  }

  private async requestToken(
    force: boolean,
    sender: CSRFRequestSender,
  ): Promise<boolean> {
    if (!force && this.token !== "") {
      return false
    }
    if (this.fetching !== null) {
      const current = this.fetching
      if (!force || current.forced) {
        return current.promise
      }
      if (await current.promise) {
        return true
      }
      return this.requestToken(true, sender)
    }

    const promise = this.fetchOnce(sender)
    this.fetching = { promise, forced: force }
    try {
      return await promise
    } finally {
      if (this.fetching?.promise === promise) {
        this.fetching = null
      }
    }
  }

  private async fetchOnce(sender: CSRFRequestSender): Promise<boolean> {
    const response = await sender({
      method: "GET",
      path: this.tokenPath,
      headers: { Accept: "application/json" },
    })

    if (response.status < 200 || response.status >= 300) {
      const body = await readLimited(response, this.maxErrorBytes)
      throw apiError(response.status, response.headers, body)
    }

    let token = response.headers.get(this.headerName) ?? ""
    if (token === "") {
      const body = await readLimited(response, maxTokenBytes)
      if (body.byteLength > 0) {
        try {
          const payload = JSON.parse(new TextDecoder().decode(body)) as {
            token?: unknown
          }
          if (typeof payload.token === "string") {
            token = payload.token
          }
        } catch {
          // The header is authoritative; a malformed body carries no token.
        }
      }
    } else {
      try {
        await response.body?.cancel()
      } catch {
        // A response interceptor may already have consumed the body.
      }
    }

    if (token === "") {
      throw new Error("client: CSRF token endpoint returned no token")
    }
    this.token = token
    return true
  }
}

/** Reports whether a Problem Details document describes a CSRF rejection. */
export function isCSRFProblem(
  problem: ProblemDetails | null | undefined,
  body?: Uint8Array,
): boolean {
  let text = ""
  if (
    problem !== null &&
    problem !== undefined &&
    typeof problem === "object"
  ) {
    text = `${problem.title ?? ""} ${problem.detail ?? ""}`
    if (text.trim() === "") {
      const record = problem as Record<string, unknown>
      const message = record.message ?? record.error
      if (typeof message === "string") {
        text = message
      }
    }
  } else if (body !== undefined) {
    text = new TextDecoder().decode(body)
  }
  return text.toLowerCase().includes("csrf")
}
