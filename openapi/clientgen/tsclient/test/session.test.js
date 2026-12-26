import assert from "node:assert/strict"
import test from "node:test"

import {
  ApiError,
  HttpClient,
  RedirectError,
  bearerAuth,
  browserRefreshCoordinator,
} from "../dist/index.js"

const baseUrl = "https://api.example.com"

function json(body, status = 200, headers = {}) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json", ...headers },
  })
}

function problem(body, status, headers = {}) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/problem+json", ...headers },
  })
}

function empty(status = 204, headers = {}) {
  return new Response(null, { status, headers })
}

function scripted(responses) {
  const calls = []
  const queue = [...responses]
  const fetch = async (url, init) => {
    calls.push({ url: String(url), init })
    const response = queue.shift()
    if (response === undefined) {
      throw new Error("unexpected fetch")
    }
    return response
  }
  return { calls, fetch }
}

function urlPath(url) {
  const parsed = new URL(String(url))
  return parsed.pathname + parsed.search
}

function header(init, name) {
  return new Headers(init?.headers).get(name)
}

function delay(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms))
}

function restoreProperty(name, descriptor) {
  if (descriptor === undefined) {
    delete globalThis[name]
    return
  }
  Object.defineProperty(globalThis, name, descriptor)
}

async function withFakeBrowser({ locks = false, storage = true } = {}, run) {
  const navigatorDescriptor = Object.getOwnPropertyDescriptor(
    globalThis,
    "navigator",
  )
  const storageDescriptor = Object.getOwnPropertyDescriptor(
    globalThis,
    "localStorage",
  )
  const store = new Map()
  const lockNames = []

  Object.defineProperty(globalThis, "navigator", {
    configurable: true,
    value: locks
      ? {
          locks: {
            async request(name, _options, callback) {
              lockNames.push(name)
              return callback()
            },
          },
        }
      : {},
  })
  Object.defineProperty(globalThis, "localStorage", {
    configurable: true,
    value: storage
      ? {
          getItem(key) {
            return store.get(key) ?? null
          },
          setItem(key, value) {
            store.set(key, String(value))
          },
        }
      : undefined,
  })

  try {
    return await run({ store, lockNames })
  } finally {
    restoreProperty("navigator", navigatorDescriptor)
    restoreProperty("localStorage", storageDescriptor)
  }
}

test("CSRF is fetched lazily and sent on unsafe requests", async () => {
  const { calls, fetch } = scripted([
    json({ token: "csrf-1" }, 200, { "X-CSRF-Token": "csrf-1" }),
    json({ ok: true }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  const result = await client.requestJSON({
    method: "POST",
    path: "/api/notes",
    body: "{}",
  })

  assert.deepEqual(result, { ok: true })
  assert.equal(calls.length, 2)
  assert.equal(urlPath(calls[0].url), "/api/csrf")
  assert.equal(calls[0].init.method, "GET")
  assert.equal(header(calls[1].init, "X-CSRF-Token"), "csrf-1")
})

test("safe methods do not fetch or send a CSRF token", async () => {
  const { calls, fetch } = scripted([json({ ok: true })])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  await client.requestJSON({ method: "GET", path: "/api/notes" })

  assert.equal(calls.length, 1)
  assert.equal(header(calls[0].init, "X-CSRF-Token"), null)
})

test("CSRF falls back to the token response body", async () => {
  const { calls, fetch } = scripted([
    json({ token: "body-token" }),
    json({ ok: true }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  await client.requestJSON({
    method: "POST",
    path: "/api/notes",
    body: "{}",
  })

  assert.equal(header(calls[1].init, "X-CSRF-Token"), "body-token")
})

test("CSRF and refresh use the request base URL", async () => {
  const requestBase = "https://request.example.com"
  const { calls, fetch } = scripted([
    json({ token: "request-token" }, 200, {
      "X-CSRF-Token": "request-token",
    }),
    problem({ title: "Unauthorized" }, 401),
    empty(204),
    json({ ok: true }),
  ])
  const client = new HttpClient({
    fetch,
    csrf: { tokenPath: "/api/csrf" },
    refresh: { path: "/api/auth/refresh" },
  })

  const result = await client.requestJSON({
    method: "POST",
    path: "/api/notes",
    baseUrl: requestBase,
    body: "{}",
  })

  assert.deepEqual(result, { ok: true })
  assert.deepEqual(
    calls.map(({ url }) => String(url)),
    [
      `${requestBase}/api/csrf`,
      `${requestBase}/api/notes`,
      `${requestBase}/api/auth/refresh`,
      `${requestBase}/api/notes`,
    ],
  )
})

test("per-request bases keep separate session state", async () => {
  const baseA = "https://a.example.com"
  const baseB = "https://b.example.com"
  const { calls, fetch } = scripted([
    json({ token: "a" }, 200, { "X-CSRF-Token": "a" }),
    problem({ title: "Unauthorized" }, 401),
    empty(204),
    json({ ok: "a" }),
    json({ token: "b" }, 200, { "X-CSRF-Token": "b" }),
    json({ ok: "b" }),
  ])
  const client = new HttpClient({
    fetch,
    csrf: { tokenPath: "/api/csrf" },
    refresh: { path: "/api/auth/refresh" },
  })

  const a = await client.requestJSON({
    method: "POST",
    path: "/api/notes",
    baseUrl: baseA,
    body: "{}",
  })
  const b = await client.requestJSON({
    method: "POST",
    path: "/api/notes",
    baseUrl: baseB,
    body: "{}",
  })

  assert.deepEqual(a, { ok: "a" })
  assert.deepEqual(b, { ok: "b" })
  assert.deepEqual(
    calls.map(({ url }) => String(url)),
    [
      `${baseA}/api/csrf`,
      `${baseA}/api/notes`,
      `${baseA}/api/auth/refresh`,
      `${baseA}/api/notes`,
      `${baseB}/api/csrf`,
      `${baseB}/api/notes`,
    ],
  )
  assert.equal(header(calls[5].init, "X-CSRF-Token"), "b")
})

test("an empty client base URL falls back to the request base", async () => {
  const requestBase = "https://request.example.com"
  const { calls, fetch } = scripted([
    json({ token: "request-token" }, 200, {
      "X-CSRF-Token": "request-token",
    }),
    json({ ok: true }),
  ])
  const client = new HttpClient({
    baseUrl: "",
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  await client.requestJSON({
    method: "POST",
    path: "/api/notes",
    baseUrl: requestBase,
    body: "{}",
  })

  assert.deepEqual(
    calls.map(({ url }) => String(url)),
    [`${requestBase}/api/csrf`, `${requestBase}/api/notes`],
  )
})

test("absolute paths ignore the request base URL for session helpers", async () => {
  const requestBase = "https://api.example.com"
  const { calls, fetch } = scripted([
    json({ token: "managed" }, 200, { "X-CSRF-Token": "managed" }),
    json({ ok: true }),
  ])
  const client = new HttpClient({
    baseUrl: requestBase,
    fetch,
    auth: bearerAuth("secret"),
    csrf: { tokenPath: "/api/csrf" },
  })

  await client.requestJSON({
    method: "POST",
    path: `${requestBase}/api/notes`,
    baseUrl: "https://evil.example",
    body: "{}",
  })

  assert.deepEqual(
    calls.map(({ url }) => String(url)),
    [`${requestBase}/api/csrf`, `${requestBase}/api/notes`],
  )
  assert.equal(
    new Headers(calls[0].init.headers).get("Authorization"),
    "Bearer secret",
  )
})

test("same-origin request bases scope session endpoints", async () => {
  const requestBase = `${baseUrl}/v2`
  const { calls, fetch } = scripted([
    json({ token: "managed" }, 200, { "X-CSRF-Token": "managed" }),
    problem({ title: "Unauthorized" }, 401),
    empty(204),
    json({ ok: true }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
    refresh: { path: "/api/auth/refresh" },
  })

  await client.requestJSON({
    method: "POST",
    path: "/api/notes",
    baseUrl: requestBase,
    body: "{}",
  })

  assert.deepEqual(
    calls.map(({ url }) => String(url)),
    [
      `${requestBase}/api/csrf`,
      `${requestBase}/api/notes`,
      `${requestBase}/api/auth/refresh`,
      `${requestBase}/api/notes`,
    ],
  )
})

test("CSRF captures rotated tokens from responses", async () => {
  const { calls, fetch } = scripted([
    json({ token: "csrf-1" }, 200, { "X-CSRF-Token": "csrf-1" }),
    json({ ok: true }, 200, { "X-CSRF-Token": "csrf-2" }),
    json({ ok: true }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  await client.requestJSON({
    method: "POST",
    path: "/api/notes",
    body: "{}",
  })
  await client.requestJSON({
    method: "POST",
    path: "/api/notes",
    body: "{}",
  })

  assert.equal(header(calls[1].init, "X-CSRF-Token"), "csrf-1")
  assert.equal(header(calls[2].init, "X-CSRF-Token"), "csrf-2")
})

test("CSRF rejection refetches the token and retries", async () => {
  const { calls, fetch } = scripted([
    json({ token: "old" }, 200, { "X-CSRF-Token": "old" }),
    problem({ title: "Forbidden", detail: "CSRF token is missing or invalid" }, 403),
    json({ token: "fresh" }, 200, { "X-CSRF-Token": "fresh" }),
    json({ ok: true }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  const result = await client.requestJSON({
    method: "POST",
    path: "/api/notes",
    body: "{}",
  })

  assert.deepEqual(result, { ok: true })
  assert.deepEqual(
    calls.map(({ url }) => urlPath(url)),
    ["/api/csrf", "/api/notes", "/api/csrf", "/api/notes"],
  )
  assert.equal(header(calls[3].init, "X-CSRF-Token"), "fresh")
})

test("CSRF bootstrap does not send the rejected token", async () => {
  const { calls, fetch } = scripted([
    json({ token: "old" }, 200, { "X-CSRF-Token": "old" }),
    problem({ title: "Forbidden", detail: "CSRF token is missing or invalid" }, 403),
    json({ token: "fresh" }, 200, { "X-CSRF-Token": "fresh" }),
    json({ ok: true }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: {
      tokenPath: "/api/csrf",
      safeMethods: ["HEAD", "OPTIONS", "TRACE"],
    },
  })

  await client.requestJSON({
    method: "POST",
    path: "/api/notes",
    body: "{}",
  })

  assert.equal(header(calls[2].init, "X-CSRF-Token"), null)
  assert.equal(header(calls[3].init, "X-CSRF-Token"), "fresh")
})

test("CSRF recovery recognizes a plain-text rejection", async () => {
  const { calls, fetch } = scripted([
    json({ token: "old" }, 200, { "X-CSRF-Token": "old" }),
    new Response("CSRF token is missing or invalid", {
      status: 403,
      headers: { "Content-Type": "text/plain" },
    }),
    json({ token: "fresh" }, 200, { "X-CSRF-Token": "fresh" }),
    json({ ok: true }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  const result = await client.requestJSON({
    method: "POST",
    path: "/api/notes",
    body: "{}",
  })

  assert.deepEqual(result, { ok: true })
  assert.equal(calls.length, 4)
  assert.equal(header(calls[3].init, "X-CSRF-Token"), "fresh")
})

test("a null problem body is not a CSRF rejection", async () => {
  const { calls, fetch } = scripted([
    json({ token: "csrf-1" }, 200, { "X-CSRF-Token": "csrf-1" }),
    new Response("null", {
      status: 403,
      headers: { "Content-Type": "application/problem+json" },
    }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  await assert.rejects(
    client.requestJSON({ method: "POST", path: "/api/notes", body: "{}" }),
    (error) => {
      assert.ok(error instanceof ApiError)
      assert.equal(error.status, 403)
      return true
    },
  )
  assert.equal(calls.length, 2)
})

test("a JSON field named csrf is not a CSRF rejection", async () => {
  const { calls, fetch } = scripted([
    json({ token: "csrf-1" }, 200, { "X-CSRF-Token": "csrf-1" }),
    json(
      {
        title: "Forbidden",
        errors: [{ field: "csrf", detail: "not allowed" }],
      },
      403,
    ),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  await assert.rejects(
    client.requestJSON({ method: "POST", path: "/api/notes", body: "{}" }),
    (error) => {
      assert.ok(error instanceof ApiError)
      assert.equal(error.status, 403)
      return true
    },
  )
  assert.equal(calls.length, 2)
})

test("a JSON message still triggers CSRF recovery", async () => {
  const { calls, fetch } = scripted([
    json({ token: "old" }, 200, { "X-CSRF-Token": "old" }),
    json({ message: "CSRF token is invalid" }, 403),
    json({ token: "fresh" }, 200, { "X-CSRF-Token": "fresh" }),
    json({ ok: true }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  const result = await client.requestJSON({
    method: "POST",
    path: "/api/notes",
    body: "{}",
  })

  assert.deepEqual(result, { ok: true })
  assert.equal(calls.length, 4)
  assert.equal(header(calls[3].init, "X-CSRF-Token"), "fresh")
})

test("fieldErrors reads map-shaped errors", async () => {
  const { fetch } = scripted([
    json({ errors: { email: ["is invalid"] } }, 422),
  ])
  const client = new HttpClient({ baseUrl, fetch })

  await assert.rejects(
    client.requestJSON({ method: "GET", path: "/api/me" }),
    (error) => {
      assert.ok(error instanceof ApiError)
      assert.deepEqual({ ...error.fieldErrors }, { email: ["is invalid"] })
      return true
    },
  )
})

test("CSRF-bearing requests do not follow redirects", async () => {
  const { calls, fetch } = scripted([
    json({ token: "managed" }, 200, { "X-CSRF-Token": "managed" }),
    json({ ok: true }),
    json({ ok: true }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  await client.requestJSON({
    method: "POST",
    path: "/api/notes",
    body: "{}",
  })
  await client.requestJSON({ method: "GET", path: "/api/notes" })

  assert.equal(calls[0].init.redirect, "manual")
  assert.equal(calls[1].init.redirect, "manual")
  assert.equal(calls[2].init.redirect, undefined)
})

test("a session redirect becomes a RedirectError", async () => {
  const { calls, fetch } = scripted([
    json({ token: "managed" }, 200, { "X-CSRF-Token": "managed" }),
    new Response(null, {
      status: 302,
      headers: { Location: "https://other.example.com/login" },
    }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  await assert.rejects(
    client.requestJSON({
      method: "POST",
      path: "/api/notes",
      body: "{}",
    }),
    (error) => {
      assert.ok(error instanceof RedirectError)
      return true
    },
  )
  assert.equal(calls.length, 2)
})

test("a same-origin session redirect is followed", async () => {
  const { calls, fetch } = scripted([
    json({ token: "managed" }, 200, { "X-CSRF-Token": "managed" }),
    new Response(null, {
      status: 302,
      headers: { Location: "/api/notes/" },
    }),
    json({ ok: true }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  const result = await client.requestJSON({
    method: "POST",
    path: "/api/notes",
    body: "{}",
  })
  assert.deepEqual(result, { ok: true })
  assert.equal(calls.length, 3)
  assert.equal(urlPath(calls[2].url), "/api/notes/")
  assert.equal(calls[2].init.method, "GET")
  assert.equal(calls[2].init.body, undefined)
  assert.equal(header(calls[2].init, "content-type"), null)
})

test("a same-origin 307 session redirect replays the body", async () => {
  const { calls, fetch } = scripted([
    json({ token: "managed" }, 200, { "X-CSRF-Token": "managed" }),
    new Response(null, {
      status: 307,
      headers: { Location: "/v2/api/notes" },
    }),
    json({ ok: true }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  await client.requestJSON({
    method: "POST",
    path: "/api/notes",
    body: "{}",
  })
  assert.equal(calls.length, 3)
  assert.equal(urlPath(calls[2].url), "/v2/api/notes")
  assert.equal(calls[2].init.method, "POST")
  assert.equal(calls[2].init.body, "{}")
})

test("a redirected refresh does not count as a refresh", async () => {
  const { calls, fetch } = scripted([
    problem({ title: "Unauthorized" }, 401),
    new Response(null, {
      status: 302,
      headers: { Location: "https://login.example.com" },
    }),
  ])
  let unauthorized = 0
  const client = new HttpClient({
    baseUrl,
    fetch,
    refresh: { path: "/api/auth/refresh" },
    onUnauthorized: () => {
      unauthorized++
    },
  })

  await assert.rejects(
    client.requestJSON({ method: "GET", path: "/api/me" }),
    (error) => {
      assert.ok(error instanceof ApiError)
      assert.equal(error.status, 401)
      return true
    },
  )
  assert.equal(calls.length, 2)
  assert.equal(calls[1].init.redirect, "manual")
  assert.equal(unauthorized, 0)
})

test("a foreign 401 response does not refresh", async () => {
  const response = problem({ title: "Unauthorized" }, 401)
  Object.defineProperty(response, "url", {
    value: "https://idp.example.com/login",
  })
  const { calls, fetch } = scripted([response])
  let unauthorized = 0
  const client = new HttpClient({
    baseUrl,
    fetch,
    refresh: { path: "/api/auth/refresh" },
    onUnauthorized: () => {
      unauthorized++
    },
  })

  await assert.rejects(
    client.requestJSON({ method: "GET", path: "/api/me" }),
    (error) => {
      assert.ok(error instanceof ApiError)
      assert.equal(error.status, 401)
      return true
    },
  )
  assert.equal(calls.length, 1)
  assert.equal(unauthorized, 0)
})

test("an already-aborted request does not fetch a CSRF token", async () => {
  const { calls, fetch } = scripted([])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })
  const controller = new AbortController()
  controller.abort()

  await assert.rejects(
    client.requestJSON({
      method: "POST",
      path: "/api/notes",
      body: "{}",
      signal: controller.signal,
    }),
    (error) => {
      assert.equal(error.name, "AbortError")
      return true
    },
  )
  assert.equal(calls.length, 0)
})

test("foreign response URLs do not rotate the token", async () => {
  const foreign = json({ ok: true }, 200, { "X-CSRF-Token": "foreign" })
  Object.defineProperty(foreign, "url", {
    value: "https://cdn.example.com/api/notes",
  })
  const { calls, fetch } = scripted([
    json({ token: "managed" }, 200, { "X-CSRF-Token": "managed" }),
    foreign,
    json({ ok: true }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  await client.fetchCSRFToken()
  await client.requestJSON({
    method: "POST",
    path: "/api/notes",
    body: "{}",
  })
  assert.equal(client.csrfToken(), "managed")

  await client.requestJSON({
    method: "POST",
    path: "/api/notes",
    body: "{}",
  })
  assert.equal(header(calls[2].init, "X-CSRF-Token"), "managed")
})

test("CSRF retries stop at the configured limit", async () => {
  const { calls, fetch } = scripted([
    json({ token: "old" }, 200, { "X-CSRF-Token": "old" }),
    problem({ title: "Forbidden", detail: "CSRF token is missing or invalid" }, 403),
    json({ token: "fresh" }, 200, { "X-CSRF-Token": "fresh" }),
    problem({ title: "Forbidden", detail: "CSRF token is missing or invalid" }, 403),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf", maxRetries: 1 },
  })

  await assert.rejects(
    client.requestJSON({
      method: "POST",
      path: "/api/notes",
      body: "{}",
    }),
    (error) => {
      assert.ok(error instanceof ApiError)
      assert.equal(error.status, 403)
      return true
    },
  )
  assert.equal(calls.length, 4)
})

test("zero CSRF retries uses the default", async () => {
  const { calls, fetch } = scripted([
    json({ token: "1" }, 200, { "X-CSRF-Token": "1" }),
    problem({ title: "Forbidden", detail: "CSRF token is missing or invalid" }, 403),
    json({ token: "2" }, 200, { "X-CSRF-Token": "2" }),
    problem({ title: "Forbidden", detail: "CSRF token is missing or invalid" }, 403),
    json({ token: "3" }, 200, { "X-CSRF-Token": "3" }),
    problem({ title: "Forbidden", detail: "CSRF token is missing or invalid" }, 403),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf", maxRetries: 0 },
  })

  await assert.rejects(
    client.requestJSON({
      method: "POST",
      path: "/api/notes",
      body: "{}",
    }),
    (error) => {
      assert.ok(error instanceof ApiError)
      assert.equal(error.status, 403)
      return true
    },
  )
  assert.equal(calls.length, 6)
})

test("concurrent requests share one CSRF fetch", async () => {
  let tokenFetches = 0
  const fetch = async (url) => {
    if (urlPath(url) === "/api/csrf") {
      tokenFetches++
      await delay(5)
      return json({ token: "shared" }, 200, {
        "X-CSRF-Token": "shared",
      })
    }
    return json({ ok: true })
  }
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  await Promise.all([
    client.requestJSON({ method: "POST", path: "/a", body: "{}" }),
    client.requestJSON({ method: "POST", path: "/b", body: "{}" }),
  ])

  assert.equal(tokenFetches, 1)
})

test("a CSRF token from another origin is refused", async () => {
  const fetch = async () => {
    const response = json({ token: "foreign" })
    Object.defineProperty(response, "url", {
      value: "https://evil.example/api/csrf",
    })
    return response
  }
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  await assert.rejects(
    client.requestJSON({
      method: "POST",
      path: "/api/notes",
      body: "{}",
    }),
    (error) => error instanceof RedirectError,
  )
  assert.equal(client.csrfToken(), "")
})

test("an abort during fetch settles even when fetch ignores the signal", async () => {
  const controller = new AbortController()
  let respond
  let started
  const startedFetch = new Promise((resolve) => {
    started = resolve
  })
  const fetch = () => {
    started()
    return new Promise((resolve) => {
      respond = resolve
    })
  }
  const client = new HttpClient({ baseUrl, fetch })
  const pending = client.requestJSON({
    method: "GET",
    path: "/items",
    signal: controller.signal,
  })
  await startedFetch
  controller.abort()
  respond(json({ ok: true }))

  await assert.rejects(pending, (error) => {
    assert.equal(error.name, "AbortError")
    return true
  })
})

test("aborting one request does not fail a shared CSRF fetch", async () => {
  let releaseToken
  let startedResolve = () => {}
  const started = new Promise((resolve) => {
    startedResolve = resolve
  })
  const gate = new Promise((resolve) => {
    releaseToken = resolve
  })
  let tokenCalls = 0
  const calls = []
  const fetch = async (url) => {
    const path = urlPath(url)
    calls.push(path)
    if (path === "/api/csrf") {
      tokenCalls++
      startedResolve()
      await gate
      return json({ token: "csrf" }, 200, { "X-CSRF-Token": "csrf" })
    }
    return json({ ok: path })
  }
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })
  const controller = new AbortController()
  const first = client.requestJSON({
    method: "POST",
    path: "/a",
    body: "{}",
    signal: controller.signal,
  })
  const second = client.requestJSON({
    method: "POST",
    path: "/b",
    body: "{}",
  })

  await started
  controller.abort()
  releaseToken()

  assert.deepEqual(await second, { ok: "/b" })
  await assert.rejects(first, (error) => {
    assert.equal(error.name, "AbortError")
    return true
  })
  assert.equal(tokenCalls, 1)
  assert.deepEqual(calls, ["/api/csrf", "/b"])
})

test("a forced fetch reuses an in-flight lazy token fetch", async () => {
  let releaseToken
  let startedResolve = () => {}
  const started = new Promise((resolve) => {
    startedResolve = resolve
  })
  const gate = new Promise((resolve) => {
    releaseToken = resolve
  })
  let tokenCalls = 0
  const fetch = async (url) => {
    const path = urlPath(url)
    if (path === "/api/csrf") {
      tokenCalls++
      startedResolve()
      await gate
      return json({ token: "csrf" }, 200, { "X-CSRF-Token": "csrf" })
    }
    if (path === "/api/notes") {
      return json({ ok: true })
    }
    throw new Error(`unexpected request ${path}`)
  }
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  const request = client.requestJSON({
    method: "POST",
    path: "/api/notes",
    body: "{}",
  })
  await started
  const forced = client.fetchCSRFToken()
  releaseToken()

  await Promise.all([request, forced])
  assert.equal(tokenCalls, 1)
})

test("refresh rotates the session and retries the original request", async () => {
  const { calls, fetch } = scripted([
    problem({ title: "Unauthorized" }, 401),
    empty(204),
    json({ name: "Ada" }),
  ])
  let unauthorized = 0
  const client = new HttpClient({
    baseUrl,
    fetch,
    refresh: {
      path: "/api/auth/refresh",
      authPaths: ["/api/auth/"],
    },
    onUnauthorized: () => {
      unauthorized++
    },
  })

  const result = await client.requestJSON({
    method: "GET",
    path: "/api/me",
  })

  assert.deepEqual(result, { name: "Ada" })
  assert.equal(unauthorized, 0)
  assert.deepEqual(
    calls.map(({ url }) => urlPath(url)),
    ["/api/me", "/api/auth/refresh", "/api/me"],
  )
  assert.equal(calls[1].init.method, "POST")
})

test("aborting a request during refresh settles the request", async () => {
  let releaseRefresh
  let startedResolve = () => {}
  const started = new Promise((resolve) => {
    startedResolve = resolve
  })
  const gate = new Promise((resolve) => {
    releaseRefresh = resolve
  })
  const calls = []
  const fetch = async (url) => {
    const path = urlPath(url)
    calls.push(path)
    if (path === "/api/me") {
      return problem({ title: "Unauthorized" }, 401)
    }
    if (path === "/api/auth/refresh") {
      startedResolve()
      await gate
      return empty(204)
    }
    throw new Error(`unexpected request ${path}`)
  }
  let unauthorized = 0
  const client = new HttpClient({
    baseUrl,
    fetch,
    refresh: { path: "/api/auth/refresh" },
    onUnauthorized: () => {
      unauthorized++
    },
  })
  const controller = new AbortController()
  const request = client.requestJSON({
    method: "GET",
    path: "/api/me",
    signal: controller.signal,
  })

  await started
  controller.abort()
  await assert.rejects(request, (error) => {
    assert.equal(error.name, "AbortError")
    return true
  })
  assert.equal(unauthorized, 0)

  releaseRefresh()
  await delay(0)
  assert.deepEqual(calls, ["/api/me", "/api/auth/refresh"])
})

test("refresh requests participate in CSRF rotation", async () => {
  const { calls, fetch } = scripted([
    problem({ title: "Unauthorized" }, 401),
    json({ token: "csrf-1" }, 200, { "X-CSRF-Token": "csrf-1" }),
    empty(204, { "X-CSRF-Token": "csrf-2" }),
    json({ name: "Ada" }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
    refresh: {
      path: "/api/auth/refresh",
      authPaths: ["/api/auth/"],
    },
  })

  const result = await client.requestJSON({
    method: "GET",
    path: "/api/me",
  })

  assert.deepEqual(result, { name: "Ada" })
  assert.equal(header(calls[2].init, "X-CSRF-Token"), "csrf-1")
})

test("auth paths do not trigger refresh", async () => {
  const { calls, fetch } = scripted([
    problem({ title: "Unauthorized" }, 401),
  ])
  let unauthorized = 0
  const client = new HttpClient({
    baseUrl,
    fetch,
    refresh: {
      path: "/api/auth/refresh",
      authPaths: ["/api/auth/"],
    },
    onUnauthorized: () => {
      unauthorized++
    },
  })

  await assert.rejects(
    client.requestJSON({
      method: "POST",
      path: "/api/auth/login",
      body: "{}",
    }),
    (error) => {
      assert.ok(error instanceof ApiError)
      assert.equal(error.status, 401)
      return true
    },
  )
  assert.equal(calls.length, 1)
  assert.equal(unauthorized, 0)
})

test("absolute auth paths do not trigger refresh", async () => {
  const { calls, fetch } = scripted([
    problem({ title: "Unauthorized" }, 401),
  ])
  let unauthorized = 0
  const client = new HttpClient({
    baseUrl,
    fetch,
    refresh: {
      path: "/api/auth/refresh",
      authPaths: ["/api/auth/"],
    },
    onUnauthorized: () => {
      unauthorized++
    },
  })

  await assert.rejects(
    client.requestJSON({
      method: "POST",
      path: `${baseUrl}/api/auth/login`,
      body: "{}",
    }),
    (error) => {
      assert.ok(error instanceof ApiError)
      assert.equal(error.status, 401)
      return true
    },
  )
  assert.equal(calls.length, 1)
  assert.equal(unauthorized, 0)
})

test("an invalid client base does not block absolute requests", async () => {
  const { calls, fetch } = scripted([json({ ok: true })])
  const client = new HttpClient({
    baseUrl: "/api",
    fetch,
  })

  const result = await client.requestJSON({
    method: "GET",
    path: "https://api.example.com/me",
  })

  assert.deepEqual(result, { ok: true })
  assert.equal(calls.length, 1)
})

test("foreign origins do not use CSRF, refresh, or unauthorized", async () => {
  const { calls, fetch } = scripted([
    problem({ title: "Unauthorized" }, 401),
    problem({ title: "Unauthorized" }, 401),
  ])
  let unauthorized = 0
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
    refresh: { path: "/api/auth/refresh" },
    onUnauthorized: () => {
      unauthorized++
    },
  })

  await assert.rejects(
    client.requestJSON({
      method: "POST",
      path: "https://cdn.example.com/notes",
      body: "{}",
    }),
    (error) => {
      assert.ok(error instanceof ApiError)
      assert.equal(error.status, 401)
      return true
    },
  )
  await assert.rejects(
    client.requestJSON({
      method: "GET",
      path: "/me",
      baseUrl: "https://cdn.example.com",
    }),
    (error) => {
      assert.ok(error instanceof ApiError)
      assert.equal(error.status, 401)
      return true
    },
  )

  assert.equal(calls.length, 2)
  assert.equal(header(calls[0].init, "X-CSRF-Token"), null)
  assert.equal(unauthorized, 0)
})

test("refresh rejection notifies the unauthorized handler", async () => {
  const { calls, fetch } = scripted([
    problem({ title: "Unauthorized" }, 401),
    problem({ title: "Unauthorized" }, 401),
  ])
  let unauthorized = 0
  const client = new HttpClient({
    baseUrl,
    fetch,
    refresh: { path: "/api/auth/refresh" },
    onUnauthorized: () => {
      unauthorized++
    },
  })

  await assert.rejects(client.requestJSON({ method: "GET", path: "/api/me" }), (error) => {
    assert.ok(error instanceof ApiError)
    assert.equal(error.status, 401)
    return true
  })
  assert.equal(calls.length, 2)
  assert.equal(unauthorized, 1)
})

test("async unauthorized handler failures are contained", async () => {
  const { fetch } = scripted([
    problem({ title: "Unauthorized" }, 401),
    problem({ title: "Unauthorized" }, 401),
  ])
  const unhandled = []
  const onUnhandled = (reason) => {
    unhandled.push(reason)
  }
  process.on("unhandledRejection", onUnhandled)
  try {
    const client = new HttpClient({
      baseUrl,
      fetch,
      refresh: { path: "/api/auth/refresh" },
      onUnauthorized: async () => {
        throw new Error("logout failed")
      },
    })

    await assert.rejects(
      client.requestJSON({ method: "GET", path: "/api/me" }),
      (error) => {
        assert.ok(error instanceof ApiError)
        assert.equal(error.status, 401)
        return true
      },
    )
    await delay(0)
    assert.deepEqual(unhandled, [])
  } finally {
    process.off("unhandledRejection", onUnhandled)
  }
})

test("refresh failures other than 401 keep the session", async () => {
  const { fetch } = scripted([
    problem({ title: "Unauthorized" }, 401),
    problem({ title: "Server Error" }, 500),
  ])
  let unauthorized = 0
  const client = new HttpClient({
    baseUrl,
    fetch,
    refresh: { path: "/api/auth/refresh" },
    onUnauthorized: () => {
      unauthorized++
    },
  })

  await assert.rejects(client.requestJSON({ method: "GET", path: "/api/me" }), (error) => {
    assert.ok(error instanceof ApiError)
    assert.equal(error.status, 401)
    return true
  })
  assert.equal(unauthorized, 0)
})

test("concurrent 401 responses share one refresh", async () => {
  let meCalls = 0
  let refreshCalls = 0
  let release
  const both401 = new Promise((resolve) => {
    release = resolve
  })
  const fetch = async (url) => {
    const path = urlPath(url)
    if (path === "/api/me") {
      meCalls++
      if (meCalls <= 2) {
        if (meCalls === 2) {
          release()
        }
        return problem({ title: "Unauthorized" }, 401)
      }
      return json({ ok: true })
    }
    if (path === "/api/auth/refresh") {
      refreshCalls++
      await both401
      return empty(204)
    }
    throw new Error(`unexpected request ${path}`)
  }
  const client = new HttpClient({
    baseUrl,
    fetch,
    refresh: { path: "/api/auth/refresh" },
  })

  const [first, second] = await Promise.all([
    client.requestJSON({ method: "GET", path: "/api/me" }),
    client.requestJSON({ method: "GET", path: "/api/me" }),
  ])

  assert.deepEqual(first, { ok: true })
  assert.deepEqual(second, { ok: true })
  assert.equal(refreshCalls, 1)
})

test("a refresh coordinator may skip the network call", async () => {
  const { calls, fetch } = scripted([
    problem({ title: "Unauthorized" }, 401),
    json({ ok: true }),
  ])
  let runs = 0
  const client = new HttpClient({
    baseUrl,
    fetch,
    refresh: {
      path: "/api/auth/refresh",
      coordinator: {
        async run() {
          runs++
        },
      },
    },
  })

  const result = await client.requestJSON({ method: "GET", path: "/api/me" })

  assert.deepEqual(result, { ok: true })
  assert.equal(runs, 1)
  assert.deepEqual(
    calls.map(({ url }) => urlPath(url)),
    ["/api/me", "/api/me"],
  )
})

test("a recent refresh in another tab recovers a consumed token", async () => {
  const { fetch } = scripted([
    problem({ title: "Unauthorized" }, 401),
    problem({ title: "Unauthorized" }, 401),
    json({ ok: true }),
  ])
  let unauthorized = 0
  const client = new HttpClient({
    baseUrl,
    fetch,
    refresh: {
      path: "/api/auth/refresh",
      coordinator: {
        async run(refresh) {
          await refresh()
        },
        recentlyRefreshed() {
          return true
        },
      },
    },
    onUnauthorized: () => {
      unauthorized++
    },
  })

  const result = await client.requestJSON({ method: "GET", path: "/api/me" })

  assert.deepEqual(result, { ok: true })
  assert.equal(unauthorized, 0)
})

test("a refresh completed after a request was sent skips a duplicate refresh", async () => {
  let meCalls = 0
  let refreshes = 0
  let marker = 0
  const calls = []
  const fetch = async (url) => {
    const path = urlPath(url)
    calls.push(path)
    if (path === "/api/me") {
      meCalls++
      if (meCalls === 1) {
        // Simulate another tab completing a refresh after this request left.
        await delay(20)
        marker = Date.now()
        return problem({ title: "Unauthorized" }, 401)
      }
      return json({ ok: true })
    }
    throw new Error(`unexpected request ${path}`)
  }
  const client = new HttpClient({
    baseUrl,
    fetch,
    refresh: {
      path: "/api/auth/refresh",
      coordinator: {
        async run(refresh, since) {
          if (since !== undefined && marker > since) {
            return
          }
          refreshes++
          await refresh()
        },
      },
    },
  })

  const result = await client.requestJSON({ method: "GET", path: "/api/me" })

  assert.deepEqual(result, { ok: true })
  assert.equal(refreshes, 0)
  assert.deepEqual(calls, ["/api/me", "/api/me"])
})

test("non-replayable bodies do not trigger refresh", async () => {
  const { calls, fetch } = scripted([
    problem({ title: "Unauthorized" }, 401),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    refresh: { path: "/api/auth/refresh" },
  })
  const body = new ReadableStream({
    start(controller) {
      controller.close()
    },
  })

  await assert.rejects(
    client.requestJSON({ method: "POST", path: "/api/protected", body }),
    (error) => {
      assert.ok(error instanceof ApiError)
      assert.equal(error.status, 401)
      return true
    },
  )
  assert.equal(calls.length, 1)
})

test("cross-realm streams are not replayed", async () => {
  const { calls, fetch } = scripted([
    problem({ title: "Unauthorized" }, 401),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    refresh: { path: "/api/auth/refresh" },
  })
  const body = {
    [Symbol.toStringTag]: "ReadableStream",
    getReader() {
      throw new Error("not read")
    },
  }

  await assert.rejects(
    client.requestJSON({ method: "POST", path: "/api/protected", body }),
    (error) => {
      assert.ok(error instanceof ApiError)
      assert.equal(error.status, 401)
      return true
    },
  )
  assert.equal(calls.length, 1)
})

test("CSRF and refresh expose eager methods", async () => {
  const csrf = scripted([
    json({ token: "eager" }, 200, { "X-CSRF-Token": "eager" }),
  ])
  const http = new HttpClient({
    baseUrl,
    fetch: csrf.fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  assert.equal(http.csrfToken(), "")
  await http.fetchCSRFToken()
  assert.equal(http.csrfToken(), "eager")

  const refresh = scripted([empty(204)])
  const session = new HttpClient({
    baseUrl,
    fetch: refresh.fetch,
    refresh: { path: "/api/auth/refresh" },
  })
  await session.refresh()
  assert.equal(urlPath(refresh.calls[0].url), "/api/auth/refresh")
})

test("eager session helpers accept a signal", async () => {
  const controller = new AbortController()
  controller.abort()
  const client = new HttpClient({
    baseUrl,
    fetch: scripted([]).fetch,
    csrf: { tokenPath: "/api/csrf" },
    refresh: { path: "/api/auth/refresh" },
  })

  await assert.rejects(client.fetchCSRFToken(controller.signal), (error) => {
    assert.equal(error.name, "AbortError")
    return true
  })
  await assert.rejects(client.refresh(controller.signal), (error) => {
    assert.equal(error.name, "AbortError")
    return true
  })
})

test("eager methods reject when their feature is not configured", async () => {
  const client = new HttpClient({ baseUrl, fetch: scripted([]).fetch })

  await assert.rejects(client.fetchCSRFToken(), /CSRF is not configured/)
  await assert.rejects(client.refresh(), /session refresh is not configured/)
})

test("null session options disable the feature", async () => {
  const { calls, fetch } = scripted([
    json({ ok: true }),
    problem({ title: "Bad Request" }, 400),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: null,
    refresh: null,
  })

  await client.requestJSON({ method: "GET", path: "/ok" })
  await assert.rejects(
    client.requestJSON({
      method: "GET",
      path: "/bad",
      errorDecoder: null,
    }),
    (error) => {
      assert.ok(error instanceof ApiError)
      assert.equal(error.status, 400)
      return true
    },
  )
  assert.equal(calls.length, 2)
})

test("CSRF configuration is validated", () => {
  assert.throws(
    () => new HttpClient({ csrf: { tokenPath: "" } }),
    /token path is required/,
  )
  assert.throws(
    () => new HttpClient({ csrf: { tokenPath: "relative" } }),
    /must start with/,
  )
  assert.throws(
    () => new HttpClient({ csrf: { tokenPath: "/c", header: "bad:header" } }),
    /invalid CSRF header/,
  )
  assert.throws(
    () => new HttpClient({ csrf: { tokenPath: "/c", header: "X@CSRF" } }),
    /invalid CSRF header/,
  )
  assert.throws(
    () => new HttpClient({ csrf: { tokenPath: "/c", maxRetries: -1 } }),
    /non-negative integer/,
  )
  for (const maxRetries of [Number.NaN, Number.POSITIVE_INFINITY, 1.5]) {
    assert.throws(
      () => new HttpClient({ csrf: { tokenPath: "/c", maxRetries } }),
      /non-negative integer/,
    )
  }
})

test("max error bytes must be positive", () => {
  assert.throws(
    () => new HttpClient({ maxErrorBytes: 0 }),
    /must be positive/,
  )
  assert.throws(
    () => new HttpClient({ maxErrorBytes: Number.NaN }),
    /must be positive/,
  )
})

test("refresh configuration is validated", () => {
  assert.throws(
    () => new HttpClient({ refresh: { path: "" } }),
    /refresh path is required/,
  )
  assert.throws(
    () => new HttpClient({ refresh: { path: "relative" } }),
    /must start with/,
  )
  assert.throws(
    () => new HttpClient({ refresh: { path: "/r", authPaths: ["relative"] } }),
    /must start with/,
  )
})

test("CSRF endpoint failures surface as API errors", async () => {
  const { fetch } = scripted([
    problem({ title: "Unavailable" }, 503),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  await assert.rejects(
    client.requestJSON({ method: "POST", path: "/api/notes", body: "{}" }),
    (error) => {
      assert.ok(error instanceof ApiError)
      assert.equal(error.status, 503)
      return true
    },
  )
})

test("CSRF endpoints without a token fail clearly", async () => {
  const { fetch } = scripted([json({})])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  await assert.rejects(
    client.requestJSON({ method: "POST", path: "/api/notes", body: "{}" }),
    /returned no token/,
  )
})

test("CSRF token bodies are not capped by maxErrorBytes", async () => {
  const { calls, fetch } = scripted([
    json({ token: "body-token" }),
    json({ ok: true }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    maxErrorBytes: 16,
    csrf: { tokenPath: "/api/csrf" },
  })

  await client.requestJSON({ method: "POST", path: "/api/notes", body: "{}" })

  assert.equal(header(calls[1].init, "X-CSRF-Token"), "body-token")
})

test("an empty CSRF header name uses the default", async () => {
  const { calls, fetch } = scripted([
    json({ token: "managed" }, 200, { "X-CSRF-Token": "managed" }),
    json({ ok: true }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf", header: "" },
  })

  await client.requestJSON({ method: "POST", path: "/api/notes", body: "{}" })

  assert.equal(header(calls[1].init, "X-CSRF-Token"), "managed")
})

test("an explicit CSRF header is not overwritten", async () => {
  const { calls, fetch } = scripted([
    json({ token: "managed" }, 200, { "X-CSRF-Token": "managed" }),
    json({ ok: true }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  await client.requestJSON({
    method: "POST",
    path: "/api/notes",
    body: "{}",
    headers: { "X-CSRF-Token": "explicit" },
  })

  assert.equal(header(calls[1].init, "X-CSRF-Token"), "explicit")
})

test("an empty explicit CSRF header uses the managed token", async () => {
  const { calls, fetch } = scripted([
    json({ token: "managed" }, 200, { "X-CSRF-Token": "managed" }),
    json({ ok: true }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    headers: { "X-CSRF-Token": "" },
    csrf: { tokenPath: "/api/csrf" },
  })

  await client.requestJSON({ method: "POST", path: "/api/notes", body: "{}" })

  assert.equal(header(calls[1].init, "X-CSRF-Token"), "managed")
})

test("error decoders still apply after retry decisions", async () => {
  const { fetch } = scripted([
    problem({ title: "Unauthorized" }, 401),
  ])
  class LoginError extends Error {}
  const client = new HttpClient({
    baseUrl,
    fetch,
    refresh: { path: "/api/auth/refresh", authPaths: ["/api/auth/"] },
  })

  await assert.rejects(
    client.requestJSON({
      method: "POST",
      path: "/api/auth/login",
      body: "{}",
      errorDecoder: {
        decode() {
          return new LoginError("login failed")
        },
      },
    }),
    LoginError,
  )
})

test("refresh coordinator scope includes the session origin", async () => {
  await withFakeBrowser({ locks: true }, async ({ store, lockNames }) => {
    const { fetch } = scripted([
      problem({ title: "Unauthorized" }, 401),
      empty(204),
      json({ ok: true }),
    ])
    const client = new HttpClient({
      baseUrl,
      fetch,
      refresh: {
        path: "/api/auth/refresh",
        coordinator: browserRefreshCoordinator(),
      },
    })

    await client.requestJSON({ method: "GET", path: "/api/me" })

    assert.deepEqual([...store.keys()], [
      `zerohttp:last-refresh:${baseUrl}/api/auth/refresh`,
    ])
    assert.equal(
      lockNames[0],
      `zerohttp:refresh:${baseUrl}/api/auth/refresh`,
    )
  })
})

test("refresh coordinator defaults span same-origin bases", async () => {
  await withFakeBrowser({ locks: true }, async ({ store, lockNames }) => {
    const { fetch } = scripted([
      problem({ title: "Unauthorized" }, 401),
      empty(204),
      json({ ok: true }),
    ])
    const client = new HttpClient({
      baseUrl,
      fetch,
      refresh: {
        path: "/api/auth/refresh",
        coordinator: browserRefreshCoordinator(),
      },
    })

    await client.requestJSON({
      method: "GET",
      path: "/api/me",
      baseUrl: `${baseUrl}/v2`,
    })

    assert.deepEqual([...store.keys()], [
      `zerohttp:last-refresh:${baseUrl}/api/auth/refresh`,
    ])
    assert.equal(
      lockNames[0],
      `zerohttp:refresh:${baseUrl}/api/auth/refresh`,
    )
  })
})

test("browserRefreshCoordinator uses Web Locks and localStorage", async () => {
  await withFakeBrowser({ locks: true }, async ({ store, lockNames }) => {
    const coordinator = browserRefreshCoordinator({
      lockName: "test-lock",
      storageKey: "test-marker",
      graceMs: 1_000,
    })
    let refreshes = 0

    await coordinator.run(async () => {
      refreshes++
    }, 0)
    assert.equal(refreshes, 1)
    assert.equal(lockNames.length, 1)
    assert.equal(coordinator.recentlyRefreshed(), true)

    const marker = Number(store.get("test-marker"))
    await coordinator.run(async () => {
      refreshes++
    }, marker - 1)
    assert.equal(refreshes, 1, "a newer refresh in another context should win")

    await coordinator.run(async () => {
      refreshes++
    })
    assert.equal(refreshes, 2, "an explicit refresh ignores the marker")
  })
})

test("browserRefreshCoordinator times out waiting for a Web Lock", async () => {
  const descriptor = Object.getOwnPropertyDescriptor(globalThis, "navigator")
  Object.defineProperty(globalThis, "navigator", {
    configurable: true,
    value: {
      locks: {
        request(_name, options) {
          return new Promise((_resolve, reject) => {
            options.signal.addEventListener(
              "abort",
              () => reject(options.signal.reason),
              { once: true },
            )
          })
        },
      },
    },
  })
  try {
    const coordinator = browserRefreshCoordinator({
      lockTimeoutMs: 5,
      storageKey: "test-lock-timeout",
    })
    await assert.rejects(
      coordinator.run(async () => {
        throw new Error("refresh must not run without the lock")
      }),
      /timed out waiting for the session refresh lock/,
    )
  } finally {
    restoreProperty("navigator", descriptor)
  }
})

test("browserRefreshCoordinator scopes defaults by refresh path", async () => {
  await withFakeBrowser({ locks: true }, async ({ store, lockNames }) => {
    const coordinator = browserRefreshCoordinator({ graceMs: 1_000 })
    let refreshes = 0

    await coordinator.run(async () => {
      refreshes++
    }, 0, "/api/auth/refresh")
    await coordinator.run(async () => {
      refreshes++
    }, 0, "/api/users/refresh")

    assert.equal(refreshes, 2)
    assert.deepEqual(lockNames, [
      "zerohttp:refresh:/api/auth/refresh",
      "zerohttp:refresh:/api/users/refresh",
    ])
    assert.deepEqual([...store.keys()].sort(), [
      "zerohttp:last-refresh:/api/auth/refresh",
      "zerohttp:last-refresh:/api/users/refresh",
    ])
    assert.equal(coordinator.recentlyRefreshed("/api/auth/refresh"), true)
    assert.equal(coordinator.recentlyRefreshed("/api/users/refresh"), true)
  })
})

test("browserRefreshCoordinator ignores future markers", async () => {
  await withFakeBrowser({}, async ({ store }) => {
    store.set("zerohttp:last-refresh", String(Date.now() + 120_000))
    const coordinator = browserRefreshCoordinator()
    let refreshes = 0

    assert.equal(coordinator.recentlyRefreshed(), false)
    await coordinator.run(async () => {
      refreshes++
    }, Date.now())

    assert.equal(refreshes, 1)
  })
})

test("browserRefreshCoordinator falls back without browser storage", async () => {
  await withFakeBrowser({ storage: false }, async () => {
    const coordinator = browserRefreshCoordinator()
    let refreshes = 0
    await coordinator.run(async () => {
      refreshes++
    }, 0)
    assert.equal(refreshes, 1)
    assert.equal(coordinator.recentlyRefreshed(), false)
  })
})

test("auth paths match the base-relative request path", async () => {
  const { calls, fetch } = scripted([problem({ title: "Unauthorized" }, 401)])
  let unauthorized = 0
  const client = new HttpClient({
    baseUrl: "https://api.example.com/v1",
    fetch,
    refresh: { path: "/auth/refresh", authPaths: ["/auth"] },
    onUnauthorized: () => {
      unauthorized++
    },
  })

  await assert.rejects(
    client.requestJSON({
      method: "POST",
      path: "/auth/login",
      body: "{}",
    }),
    (error) => {
      assert.equal(error.status, 401)
      return true
    },
  )
  assert.equal(calls.length, 1)
  assert.equal(unauthorized, 0)
})

test("a CSRF rejection reuses a rotated token", async () => {
  const { calls, fetch } = scripted([
    json({ token: "t1" }, 200, { "X-CSRF-Token": "t1" }),
    problem(
      { title: "Forbidden", detail: "CSRF token is invalid" },
      403,
      { "X-CSRF-Token": "t2" },
    ),
    empty(201),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
  })

  await client.requestNoContent({
    method: "POST",
    path: "/api/notes",
    body: "{}",
  })
  assert.equal(client.csrfToken(), "t2")
  assert.equal(calls.length, 3)
  assert.equal(header(calls[2].init, "X-CSRF-Token"), "t2")
})

test("refresh recovers when the CSRF endpoint returns 401", async () => {
  const { calls, fetch } = scripted([
    problem({ title: "Unauthorized" }, 401),
    problem({ title: "Unauthorized" }, 401),
    empty(204),
    json({ name: "Ada" }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
    refresh: { path: "/api/auth/refresh" },
  })

  const result = await client.requestJSON({
    method: "GET",
    path: "/api/me",
  })
  assert.deepEqual(result, { name: "Ada" })
  assert.equal(calls.length, 4)
  assert.equal(header(calls[2].init, "X-CSRF-Token"), null)
})

test("a followed redirect observes rotation and interceptors", async () => {
  const seen = []
  const { fetch } = scripted([
    json({ token: "t1" }, 200, { "X-CSRF-Token": "t1" }),
    new Response(null, {
      status: 307,
      headers: { Location: "/api/notes-2" },
    }),
    empty(201, { "X-CSRF-Token": "t2" }),
  ])
  const client = new HttpClient({
    baseUrl,
    fetch,
    csrf: { tokenPath: "/api/csrf" },
    responseInterceptors: [
      async (response) => {
        seen.push(response.status)
      },
    ],
  })

  await client.requestNoContent({
    method: "POST",
    path: "/api/notes",
    body: "{}",
  })
  assert.equal(client.csrfToken(), "t2")
  assert.deepEqual(seen, [200, 201])
})

test("a slow refresh is not reported as a lock timeout", async () => {
  await withFakeBrowser({ locks: true }, async () => {
    const coordinator = browserRefreshCoordinator({
      lockTimeoutMs: 5,
      storageKey: "test-slow-lock",
    })
    await assert.rejects(
      coordinator.run(async () => {
        await delay(25)
        throw new Error("refresh failed")
      }),
      /refresh failed/,
    )
  })
})
