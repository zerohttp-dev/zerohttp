import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

import {
  ApiError,
  bearerAuth,
  collectPages,
  securityApiKey,
  securityBearer,
} from "@zerohttp/client"

import {
  Client,
  CreateUserError,
  GetConditionalError,
  UpdateUserError,
} from "./dist/index.gen.js"

const wire = JSON.parse(
  readFileSync(new URL("./wire.json", import.meta.url), "utf8"),
)

const encoder = new TextEncoder()

function json(body, status = 200, headers = {}) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json", ...headers },
  })
}

function problemResponse(body, status, headers = {}) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/problem+json", ...headers },
  })
}

function empty(status = 204, headers = {}) {
  return new Response(null, { status, headers })
}

function text(body) {
  return new Response(body, {
    status: 200,
    headers: { "Content-Type": "text/plain" },
  })
}

function binary(body) {
  return new Response(body, {
    status: 200,
    headers: { "Content-Type": "application/octet-stream" },
  })
}

function sse(chunks) {
  return new Response(
    new ReadableStream({
      start(controller) {
        for (const chunk of chunks) {
          controller.enqueue(encoder.encode(chunk))
        }
        controller.close()
      },
    }),
    { status: 200, headers: { "Content-Type": "text/event-stream" } },
  )
}

function queue(responses) {
  const calls = []
  const pending = [...responses]
  const fetch = async (url, init) => {
    calls.push({ url: String(url), init })
    const next = pending.shift()
    if (next === undefined) {
      throw new Error(`unexpected request ${init.method} ${url}`)
    }
    return next
  }
  return { calls, fetch }
}

function headersOf(call) {
  return new Headers(call.init.headers)
}

function assertWire(call, expected) {
  const url = new URL(call.url)
  assert.equal(call.init.method, expected.method)
  assert.equal(url.pathname, expected.path)
  assert.equal(url.search.startsWith("?") ? url.search.slice(1) : "", expected.query)
  const headers = headersOf(call)
  for (const [name, value] of Object.entries(expected.headers)) {
    assert.equal(headers.get(name), value, `header ${name}`)
  }
  return headers
}

const user = { id: 1, name: "Ada" }

test("listUsers sends parameters, security, cookies, and decodes the result", async () => {
  const { calls, fetch } = queue([
    json([user], 200, {
      "X-Total": "42",
      "X-Total-Pages": "5",
      "X-Page": "2",
      "X-Per-Page": "10",
      "X-Next-Page": "3",
      ETag: 'W/"1"',
      "RateLimit-Policy": '"default";q=100;w=60',
      "X-RateLimit-Limit": "100",
    }),
  ])
  const client = new Client({
    fetch,
    baseUrl: "https://api.example.com",
    auth: bearerAuth("token"),
  })

  const result = await client.listUsers({
    page: 2,
    perPage: 10,
    filter: { role: "admin", active: true },
    tags: ["a", "b"],
    optionalTags: null,
    csv: ["x", "y"],
    raw: "a/b:c",
    session: "s",
    flags: ["f1", "f2"],
    xTrace: "trace",
    xFilter: { min: 1, max: 5 },
  })

  const headers = assertWire(calls[0], wire.listUsers)
  assert.equal(headers.get("Accept"), null)

  assert.equal(result.statusCode, 200)
  assert.equal(result.notModified, false)
  assert.equal(result.etag, 'W/"1"')
  assert.equal(result.xTotal, 42)
  assert.deepEqual(result.status200, [user])
  assert.equal(result.pagination().next(), 3)
  assert.equal(result.rateLimit().limit, 100)
})

test("listUsersPages follows the reported next page", async () => {
  const pageHeaders = (page, next) => ({
    "X-Total": "2",
    "X-Total-Pages": "2",
    "X-Page": String(page),
    "X-Per-Page": "1",
    ...(next === undefined ? {} : { "X-Next-Page": String(next) }),
  })
  const { calls, fetch } = queue([
    json([user], 200, pageHeaders(1, 2)),
    json([{ id: 2, name: "Grace" }], 200, pageHeaders(2, undefined)),
  ])
  const client = new Client({ fetch, auth: bearerAuth("token") })

  const items = await collectPages(client.listUsersPages({ perPage: 1 }))
  assert.deepEqual(items.map((item) => item.id), [1, 2])
  assert.equal(new URL(calls[0].url).searchParams.get("page"), null)
  assert.equal(new URL(calls[1].url).searchParams.get("page"), "2")
})

test("createUser sends a JSON body and named security scopes", async () => {
  let seenScopes
  const { calls, fetch } = queue([
    json(user, 201, {
      "X-Idempotency-Replay": "true",
      "Preference-Applied": "handling=strict",
      "X-RateLimit-Limit": "50",
    }),
    empty(202),
  ])
  const client = new Client({
    fetch,
    baseUrl: "https://api.example.com",
    auth: bearerAuth("global"),
    security: {
      oauth: securityBearer(async (scopes) => {
        seenScopes = scopes
        return "named"
      }),
    },
  })

  const created = await client.createUser(user, { idempotencyKey: "fixed" })
  assertWire(calls[0], wire.createUser)
  assert.deepEqual(JSON.parse(calls[0].init.body), wire.createUser.jsonBody)
  assert.deepEqual(seenScopes, ["write"])
  assert.equal(created.statusCode, 201)
  assert.deepEqual(created.status201, user)
  assert.equal(created.status202, undefined)
  assert.equal(created.xIdempotencyReplay, true)
  assert.equal(created.preferenceApplied, "handling=strict")
  assert.equal(created.rateLimit().limit, 50)

  const accepted = await client.createUser(user)
  assert.match(
    headersOf(calls[1]).get("Idempotency-Key"),
    /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/,
  )
  assert.equal(accepted.statusCode, 202)
  assert.equal(accepted.status201, undefined)
})

test("conditional requests decode errors and 304 responses", async () => {
  const problem = {
    title: "Missing",
    detail: "no such item",
    errors: [{ field: "id", detail: "not found" }],
  }
  const { calls, fetch } = queue([
    problemResponse(problem, 404),
    empty(304, {
      ETag: 'W/"2"',
      "Last-Modified": "2024-01-02T03:04:05Z",
    }),
  ])
  const client = new Client({
    fetch,
    baseUrl: "https://api.example.com",
    auth: bearerAuth("token"),
  })

  await assert.rejects(client.getConditional(9), (error) => {
    assert.ok(error instanceof GetConditionalError)
    assert.ok(error instanceof ApiError)
    assert.ok(error.base instanceof ApiError)
    assert.equal(error.status, 404)
    assert.equal(error.statusCode, 404)
    assert.equal(error.status404.title, "Missing")
    assert.equal(error.problem.detail, "no such item")
    assert.deepEqual(error.fieldErrors, { id: ["not found"] })
    return true
  })

  const result = await client.getConditional(9, { ifNoneMatch: 'W/"2"' })
  assertWire(calls[1], wire.getConditional)
  assert.equal(result.notModified, true)
  assert.equal(result.status200, undefined)
  assert.equal(result.etag, 'W/"2"')
  assert.equal(result.lastModified.toISOString(), "2024-01-02T03:04:05.000Z")
})

test("operation servers and OR security requirements apply", async () => {
  const problem = { title: "Precondition Failed" }
  const { calls, fetch } = queue([
    problemResponse(problem, 412),
    problemResponse(problem, 412),
  ])
  const client = new Client({
    fetch,
    security: {
      oauth: securityBearer("oauth-token"),
      apiKeyAuth: securityApiKey("X-API-Key", "key"),
    },
  })

  await assert.rejects(
    client.updateUser(7, user, { ifMatch: '"v1"' }),
    UpdateUserError,
  )
  assert.equal(calls[0].url, "https://alt.example.com/v2/users/7")
  assert.equal(headersOf(calls[0]).get("If-Match"), '"v1"')
  assert.equal(headersOf(calls[0]).get("Authorization"), "Bearer oauth-token")
  assert.equal(headersOf(calls[0]).get("X-API-Key"), null)

  const apiKeyOnly = new Client({
    fetch,
    security: { apiKeyAuth: securityApiKey("X-API-Key", "key") },
  })
  await assert.rejects(apiKeyOnly.updateUser(7, user), UpdateUserError)
  assert.equal(headersOf(calls[1]).get("Authorization"), null)
  assert.equal(headersOf(calls[1]).get("X-API-Key"), "key")
})

test("explicitly unauthenticated operations skip global auth", async () => {
  const { calls, fetch } = queue([empty(204)])
  const client = new Client({ fetch, auth: bearerAuth("global") })
  await client.getPublic()
  assert.equal(headersOf(calls[0]).get("Authorization"), null)
})

test("form, multipart, text, binary, and stream bodies use the right encoding", async () => {
  const { calls, fetch } = queue([
    empty(204),
    empty(204),
    empty(204),
    text("ok"),
    binary(
      new ReadableStream({
        start(controller) {
          controller.enqueue(new Uint8Array([7, 8]))
          controller.close()
        },
      }),
    ),
  ])
  const client = new Client({
    fetch,
    baseUrl: "https://api.example.com",
    auth: bearerAuth("token"),
  })

  await client.submitForm({ name: "Ada", tags: ["a", "b"] })
  assertWire(calls[0], wire.submitForm)
  assert.equal(calls[0].init.body, wire.submitForm.body)

  await client.upload({
    name: "Ada",
    avatar: "aGVsbG8=",
    attachments: ["d29ybGQ="],
  })
  assertWire(calls[1], wire.upload)
  const form = calls[1].init.body
  assert.ok(form instanceof FormData)
  assert.equal(form.get("name"), wire.upload.multipart.name)
  for (const [name, encoded] of Object.entries(wire.upload.multipart.files)) {
    const values = Array.isArray(encoded) ? encoded : [encoded]
    const parts = form.getAll(name)
    assert.equal(parts.length, values.length)
    for (let i = 0; i < values.length; i++) {
      assert.equal(
        Buffer.from(await parts[i].arrayBuffer()).toString("base64"),
        values[i],
      )
    }
  }

  await client.submitBlob(new Uint8Array([1, 2, 3]))
  assertWire(calls[2], wire.submitBlob)
  assert.equal(
    Buffer.from(calls[2].init.body).toString("base64"),
    wire.submitBlob.bodyBase64,
  )

  assert.equal(await client.submitText("hello"), "ok")
  assert.equal(headersOf(calls[3]).get("Content-Type"), "text/plain")
  assert.equal(headersOf(calls[3]).get("Accept"), "text/plain")
  assert.equal(calls[3].init.body, "hello")

  const stream = new ReadableStream({
    start(controller) {
      controller.enqueue(new Uint8Array([4, 5]))
      controller.close()
    },
  })
  const response = await client.submitBinary(stream)
  assert.equal(response.status, 200)
  assert.equal(
    headersOf(calls[4]).get("Content-Type"),
    "application/octet-stream",
  )
  assert.equal(calls[4].init.body, stream)
})

test("listEvents decodes typed server-sent events", async () => {
  const { calls, fetch } = queue([
    sse([
      "retry: 1\n",
      "id: 1\n",
      "event: greeting\n",
      'data: {"type":"greeting","data":"hi"}\n\n',
    ]),
  ])
  const client = new Client({ fetch, auth: bearerAuth("token") })

  const stream = await client.listEvents()
  const event = await stream.next()
  assert.equal(event.name, "greeting")
  assert.equal(event.id, "1")
  assert.deepEqual(event.data, { type: "greeting", data: "hi" })
  assert.equal(headersOf(calls[0]).get("Accept"), "text/event-stream")
  assert.equal(headersOf(calls[0]).get("Authorization"), "Bearer token")
  await stream.close()
})

test("listMessages decodes string server-sent events", async () => {
  const { fetch } = queue([sse(["data: hello\n\n"])])
  const client = new Client({
    fetch,
    baseUrl: "https://api.example.com",
    auth: bearerAuth("token"),
  })
  const stream = await client.listMessages()
  const event = await stream.next()
  assert.equal(event.data, "hello")
  await stream.close()
})

test("documented rate limit failures expose retry metadata", async () => {
  const problem = { title: "Slow down" }
  const { fetch } = queue([
    problemResponse(problem, 429, {
      "X-RateLimit-Limit": "5",
      "Retry-After": "2",
    }),
  ])
  const client = new Client({
    fetch,
    security: { oauth: securityBearer("token") },
  })

  await assert.rejects(client.createUser(user), (error) => {
    assert.ok(error instanceof CreateUserError)
    assert.ok(error instanceof ApiError)
    assert.equal(error.status, 429)
    assert.equal(error.headers.get("Retry-After"), "2")
    assert.equal(error.status429.title, "Slow down")
    const info = error.rateLimit()
    assert.equal(info.limit, 5)
    assert.equal(info.retryAfterSeconds, 2)
    return true
  })
})
