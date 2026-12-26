import { encodeBase64, formatCookieValue } from "./encoding.js"
import { setCookieHeader } from "./cookies.js"
import type {
  AuthProvider,
  RequestContext,
  SecurityProvider,
} from "./types.js"

/**
 * Supplies a bearer token, synchronously or asynchronously. A named security
 * provider receives the scopes required by the operation.
 */
export type TokenSource = (
  scopes?: readonly string[],
) => string | Promise<string>

/** Sends a bearer token in the Authorization header. */
export function bearerAuth(token: string | TokenSource): AuthProvider {
  return {
    async apply(context: RequestContext): Promise<void> {
      await applyBearer(context, token, [])
    },
  }
}

/** Sends HTTP basic authentication. */
export function basicAuth(username: string, password: string): AuthProvider {
  return {
    apply(context: RequestContext): void {
      applyBasic(context, username, password)
    },
  }
}

/** Sends an API key in a header, query parameter, or cookie. */
export function apiKeyAuth(
  name: string,
  value: string | TokenSource,
  location: "header" | "query" | "cookie" = "header",
): AuthProvider {
  return {
    async apply(context: RequestContext): Promise<void> {
      await applyAPIKey(context, name, value, location, [])
    },
  }
}

/**
 * Configures a named bearer security scheme. When the operation requires
 * OAuth2 or OpenID Connect scopes, they are passed to a function token source.
 */
export function securityBearer(
  token: string | TokenSource,
): SecurityProvider {
  return {
    async apply(
      context: RequestContext,
      scopes: readonly string[],
    ): Promise<void> {
      await applyBearer(context, token, scopes)
    },
  }
}

/** Configures a named HTTP basic security scheme. */
export function securityBasic(
  username: string,
  password: string,
): SecurityProvider {
  return {
    apply(context: RequestContext): void {
      applyBasic(context, username, password)
    },
  }
}

/** Configures a named API key security scheme. */
export function securityApiKey(
  name: string,
  value: string | TokenSource,
  location: "header" | "query" | "cookie" = "header",
): SecurityProvider {
  return {
    async apply(
      context: RequestContext,
      scopes: readonly string[],
    ): Promise<void> {
      await applyAPIKey(context, name, value, location, scopes)
    },
  }
}

async function applyBearer(
  context: RequestContext,
  token: string | TokenSource,
  scopes: readonly string[],
): Promise<void> {
  const headers = new Headers(context.init.headers)
  if (hasHeaderValue(headers, "Authorization")) {
    return
  }
  const value = typeof token === "function" ? await token(scopes) : token
  if (value !== "") {
    headers.set("Authorization", `Bearer ${value}`)
    context.init.headers = headers
  }
}

function applyBasic(
  context: RequestContext,
  username: string,
  password: string,
): void {
  const headers = new Headers(context.init.headers)
  if (hasHeaderValue(headers, "Authorization")) {
    return
  }
  const encoded = encodeBase64(
    new TextEncoder().encode(`${username}:${password}`),
  )
  headers.set("Authorization", `Basic ${encoded}`)
  context.init.headers = headers
}

async function applyAPIKey(
  context: RequestContext,
  name: string,
  value: string | TokenSource,
  location: "header" | "query" | "cookie",
  scopes: readonly string[],
): Promise<void> {
  const resolved = typeof value === "function" ? await value(scopes) : value
  if (resolved === "") {
    return
  }
  switch (location) {
    case "query":
      if (!hasQueryValue(context.url.searchParams, name)) {
        context.url.searchParams.set(name, resolved)
      }
      return
    case "cookie": {
      const headers = new Headers(context.init.headers)
      const existing = headers.get("Cookie")
      const cookie = `${name}=${formatCookieValue(resolved)}`
      setCookieHeader(
        headers,
        existing === null || existing === "" ? cookie : `${existing}; ${cookie}`,
      )
      context.init.headers = headers
      return
    }
    default: {
      const headers = new Headers(context.init.headers)
      if (!hasHeaderValue(headers, name)) {
        headers.set(name, resolved)
        context.init.headers = headers
      }
    }
  }
}

function hasHeaderValue(headers: Headers, name: string): boolean {
  const value = headers.get(name)
  return value !== null && value !== ""
}

function hasQueryValue(params: URLSearchParams, name: string): boolean {
  const value = params.get(name)
  return value !== null && value !== ""
}
