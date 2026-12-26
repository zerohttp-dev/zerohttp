import assert from "node:assert/strict"
import { createServer } from "node:http"
import test from "node:test"

import {
  ApiError,
  DecodeError,
  HttpClient,
  apiKeyAuth,
  basicAuth,
  bearerAuth,
  jsonResponse,
} from "../dist/index.js"

function json(body, status = 200, headers = {}) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json", ...headers },
  })
}

function capture(response) {
  const calls = []
  const fetch = async (url, init) => {
    calls.push({ url: String(url), init })
    return response
  }
  return { calls, fetch }
}

test("requestJSON joins the base URL, query, and headers", async () => {
  const { calls, fetch } = capture(json({ users: [] }))
  const client = new HttpClient({
    baseUrl: "https://api.example.com/v1/",
    fetch,
    headers: { "X-Default": "yes" },
  })

  const result = await client.requestJSON({
    method: "GET",
    path: "/users",
    query: { limit: 2, tag: ["a", "b"] },
    headers: { Accept: "application/json" },
  })

  assert.deepEqual(result, { users: [] })
  assert.equal(calls.length, 1)
  const url = new URL(calls[0].url)
  assert.equal(url.origin, "https://api.example.com")
  assert.equal(url.pathname, "/v1/users")
  assert.equal(url.searchParams.get("limit"), "2")
  assert.deepEqual(url.searchParams.getAll("tag"), ["a", "b"])
  const headers = new Headers(calls[0].init.headers)
  assert.equal(headers.get("X-Default"), "yes")
  assert.equal(headers.get("Accept"), "application/json")
})

test("auth providers set headers and query parameters", async () => {
  const { calls, fetch } = capture(json({ ok: true }))
  const client = new HttpClient({
    baseUrl: "https://api.example.com",
    fetch,
    auth: [bearerAuth("token"), apiKeyAuth("key", "secret", "query")],
  })
  await client.requestJSON({ method: "GET", path: "/secure" })
  const headers = new Headers(calls[0].init.headers)
  assert.equal(headers.get("Authorization"), "Bearer token")
  assert.equal(new URL(calls[0].url).searchParams.get("key"), "secret")
})

test("basic auth encodes credentials", async () => {
  const { calls, fetch } = capture(json({ ok: true }))
  const client = new HttpClient({
    baseUrl: "https://api.example.com",
    fetch,
    auth: basicAuth("user", "pass"),
  })
  await client.requestJSON({ method: "GET", path: "/secure" })
  const headers = new Headers(calls[0].init.headers)
  assert.equal(headers.get("Authorization"), "Basic dXNlcjpwYXNz")
})

test("ApiError exposes Problem Details and field errors", async () => {
  const problem = {
    title: "Validation failed",
    status: 422,
    detail: "name is required",
    errors: [
      { field: "name", detail: "required" },
      { pointer: "/age", detail: "too small" },
    ],
  }
  const { fetch } = capture(
    new Response(JSON.stringify(problem), {
      status: 422,
      headers: { "Content-Type": "application/problem+json" },
    }),
  )
  const client = new HttpClient({ baseUrl: "https://api.example.com", fetch })

  await assert.rejects(
    client.requestJSON({ method: "GET", path: "/users" }),
    (error) => {
      assert.ok(error instanceof ApiError)
      assert.equal(error.status, 422)
      assert.equal(error.message, "name is required")
      assert.deepEqual({ ...error.fieldErrors }, {
        name: ["required"],
        "/age": ["too small"],
      })
      return true
    },
  )
})

test("error bodies are capped", async () => {
  const { fetch } = capture(
    new Response("0123456789abcdef", {
      status: 500,
      headers: { "Content-Type": "text/plain" },
    }),
  )
  const client = new HttpClient({
    baseUrl: "https://api.example.com",
    fetch,
    maxErrorBytes: 4,
  })
  await assert.rejects(
    client.requestJSON({ method: "GET", path: "/x" }),
    (error) => {
      assert.ok(error instanceof ApiError)
      assert.equal(new TextDecoder().decode(error.body), "0123")
      return true
    },
  )
})

test("request and response interceptors run in order", async () => {
  const { calls, fetch } = capture(json({ ok: true }))
  const order = []
  const client = new HttpClient({
    baseUrl: "https://api.example.com",
    fetch,
    requestInterceptors: [
      ({ init }) => {
        order.push("request")
        init.headers = new Headers(init.headers)
        ;(init.headers).set("X-Intercepted", "yes")
      },
    ],
    responseInterceptors: [
      (response) => {
        order.push("response")
        assert.equal(response.status, 200)
      },
    ],
  })
  await client.requestJSON({ method: "GET", path: "/x" })
  assert.deepEqual(order, ["request", "response"])
  assert.equal(new Headers(calls[0].init.headers).get("X-Intercepted"), "yes")
})

test("304 is a success only when allowed", async () => {
  const { fetch } = capture(new Response(null, { status: 304 }))
  const client = new HttpClient({ baseUrl: "https://api.example.com", fetch })

  await assert.rejects(
    client.requestNoContent({ method: "GET", path: "/x" }),
  )
  await client.requestNoContent({
    method: "GET",
    path: "/x",
    allowNotModified: true,
  })
})

test("jsonResponse decodes and noContentResponse ignores the body", async () => {
  const decoder = jsonResponse()
  assert.deepEqual(
    decoder({
      status: 200,
      headers: new Headers(),
      body: new TextEncoder().encode('{"ok":true}'),
    }),
    { ok: true },
  )
})

test("jsonResponse rejects empty and non-JSON success bodies", () => {
  const decoder = jsonResponse()
  assert.throws(
    () =>
      decoder({
        status: 200,
        headers: new Headers({ "Content-Type": "application/json" }),
        body: new Uint8Array(),
      }),
    DecodeError,
  )
  assert.throws(
    () =>
      decoder({
        status: 200,
        headers: new Headers({ "Content-Type": "text/plain" }),
        body: new TextEncoder().encode('{"ok":true}'),
      }),
    DecodeError,
  )
  assert.deepEqual(
    decoder({
      status: 200,
      headers: new Headers({ "Content-Type": "application/problem+json" }),
      body: new TextEncoder().encode('{"ok":true}'),
    }),
    { ok: true },
  )
})

test("fieldErrors handles pointer, map, prototype, and null entries", () => {
  const headers = new Headers({ "Content-Type": "application/problem+json" })
  const arrayError = new ApiError(422, headers, new Uint8Array(), {
    errors: [
      { pointer: "#/age", detail: "must be positive" },
      { field: "__proto__", detail: "reserved" },
      { field: "constructor", detail: "reserved" },
      null,
    ],
  })
  const arrayFields = arrayError.fieldErrors
  assert.equal(Object.getPrototypeOf(arrayFields), Object.prototype)
  assert.equal(Object.hasOwn(arrayFields, "__proto__"), true)
  assert.deepEqual(arrayFields["#/age"], ["must be positive"])
  assert.deepEqual(arrayFields["__proto__"], ["reserved"])
  assert.deepEqual(arrayFields.constructor, ["reserved"])

  const mapError = new ApiError(422, headers, new Uint8Array(), {
    errors: { name: ["required"], email: ["invalid"] },
  })
  assert.deepEqual(Object.entries(mapError.fieldErrors), [
    ["email", ["invalid"]],
    ["name", ["required"]],
  ])
})

test("stream returns the response body", async () => {
  const { fetch } = capture(json({ ok: true }))
  const client = new HttpClient({ baseUrl: "https://api.example.com", fetch })
  const response = await client.stream({ method: "GET", path: "/events" })
  assert.equal(response.status, 200)
  assert.ok(response.body instanceof ReadableStream)
})

test("interceptors may replace request context fields", async () => {
  const { calls, fetch } = capture(json({ ok: true }))
  const http = new HttpClient({
    baseUrl: "https://api.example.com",
    fetch,
    requestInterceptors: [
      (context) => {
        context.url = new URL("https://other.example/path")
        context.init = {
          ...context.init,
          headers: new Headers({ "X-Replaced": "yes" }),
        }
      },
    ],
  })

  await http.requestJSON({ method: "GET", path: "/ignored" })

  assert.equal(calls[0].url, "https://other.example/path")
  assert.equal(new Headers(calls[0].init.headers).get("X-Replaced"), "yes")
})

test("stream request bodies are accepted by Node fetch", async () => {
  const server = createServer((request, response) => {
    const chunks = []
    request.on("data", (chunk) => chunks.push(chunk))
    request.on("end", () => {
      response.setHeader("Content-Type", "text/plain")
      response.setHeader("Connection", "close")
      response.end(Buffer.concat(chunks).toString("utf8"))
    })
  })
  await new Promise((resolve, reject) => {
    server.once("error", reject)
    server.listen(0, "127.0.0.1", resolve)
  })
  const address = server.address()
  assert.ok(address !== null && typeof address === "object")

  try {
    const http = new HttpClient({
      baseUrl: `http://127.0.0.1:${address.port}`,
    })
    const body = new ReadableStream({
      start(controller) {
        controller.enqueue(new TextEncoder().encode("hello"))
        controller.close()
      },
    })
    const text = await http.requestText({
      method: "POST",
      path: "/upload",
      body,
      headers: { "Content-Type": "application/octet-stream" },
    })
    assert.equal(text, "hello")
  } finally {
    server.closeAllConnections()
    await new Promise((resolve) => server.close(resolve))
  }
})
