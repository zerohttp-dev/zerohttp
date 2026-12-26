import assert from "node:assert/strict"
import test from "node:test"

import {
  CollectPagesError,
  HttpClient,
  PaginationError,
  SseDecodeError,
  SseStream,
  addQueryValue,
  appendQuery,
  appendRawQuery,
  apiKeyAuth,
  bearerAuth,
  collectPages,
  encodeQueryValueReserved,
  encodePathParam,
  formatCookieValue,
  formBody,
  jsonBody,
  multipartBody,
  newIdempotencyKey,
  paginationFromHeaders,
  parseHeaderDate,
  parseHeaderInteger,
  parsePrefer,
  preferHeader,
  rateLimitFromHeaders,
  securityApiKey,
  securityBearer,
  sseString,
} from "../dist/index.js"

const encoder = new TextEncoder()

function capture(responseFactory) {
  const calls = []
  const fetch = async (url, init) => {
    calls.push({ url: String(url), init })
    return responseFactory()
  }
  return { calls, fetch }
}

function json(body, status = 200, headers = {}) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json", ...headers },
  })
}

function streamResponse(chunks, options = {}) {
  const {
    status = 200,
    contentType = "text/event-stream",
  } = options
  const body = new ReadableStream({
    start(controller) {
      for (const chunk of chunks) {
        controller.enqueue(encoder.encode(chunk))
      }
      controller.close()
    },
  })
  return {
    status,
    headers: new Headers(
      contentType === null ? {} : { "Content-Type": contentType },
    ),
    body,
  }
}

test("query names are sorted and raw query is appended verbatim", () => {
  const url = new URL("https://api.example.com/items")
  appendQuery(url, { z: 1, a: ["2", "3"], skip: null, when: new Date("2020-01-02T03:04:05.120Z") })
  appendRawQuery(url, "&extra=a/b:c")
  assert.equal(
    url.search,
    "?a=2&a=3&when=2020-01-02T03%3A04%3A05.12Z&z=1&extra=a/b:c",
  )
})

test("reserved query values match Go escaping", () => {
  assert.equal(
    encodeQueryValueReserved("a/b:c?d=e&f#g h"),
    "a/b:c?d=e%26f%23g+h",
  )
})

test("path parameters match Go url.PathEscape", () => {
  assert.equal(
    encodePathParam("a/b:c?d=e&f@g$h+i'j(k)l*m!n,o;p q"),
    "a%2Fb:c%3Fd=e&f@g$h+i%27j%28k%29l%2Am%21n%2Co%3Bp%20q",
  )
})

test("path parameters reject dot segments that URL parsing collapses", () => {
  assert.throws(() => encodePathParam("."), /dot segment/)
  assert.throws(() => encodePathParam(".."), /dot segment/)
})

test("cookie values match Go net/http sanitizing", () => {
  assert.equal(formatCookieValue("f1,f2"), '"f1,f2"')
  assert.equal(formatCookieValue("plain"), "plain")
  assert.equal(formatCookieValue('a;b"c\\d é'), '"abcd "')
})

test("form bodies sort, repeat arrays, and omit nulls", () => {
  assert.equal(
    formBody({
      b: "two",
      a: ["x", "y"],
      skip: null,
      when: new Date("2020-01-02T03:04:05.000Z"),
    }),
    "a=x&a=y&b=two&when=2020-01-02T03%3A04%3A05Z",
  )
})

test("form bodies encode nested values and array separators", () => {
  const body = formBody(
    {
      metadata: { role: "admin" },
      items: [{ id: 1 }, { id: 2 }],
      tags: ["a", "b"],
    },
    { tags: { separator: "," } },
  )
  const params = new URLSearchParams(body)
  assert.equal(params.get("metadata"), '{"role":"admin"}')
  assert.deepEqual(params.getAll("items"), ['{"id":1}', '{"id":2}'])
  assert.deepEqual(params.getAll("tags"), ["a,b"])
  assert.equal(
    formBody({ bytes: new Uint8Array([65, 66]) }),
    "bytes=QUI%3D",
  )
})

test("multipart bodies write byte and binary file parts", async () => {
  const form = multipartBody(
    { name: "Ada", avatar: "aGVsbG8=" },
    [{ name: "avatar", base64: true }],
  )
  assert.equal(form.get("name"), "Ada")
  const file = form.get("avatar")
  assert.ok(file instanceof Blob)
  assert.equal(file.name, "avatar")
  assert.equal(await file.text(), "hello")

  const raw = multipartBody({ file: "hello" }, ["file"])
  const rawFile = raw.get("file")
  assert.ok(rawFile instanceof Blob)
  assert.equal(await rawFile.text(), "hello")

  const typed = multipartBody(
    { file: "hello" },
    [{ name: "file", contentType: "application/pdf" }],
  )
  const typedFile = typed.get("file")
  assert.ok(typedFile instanceof Blob)
  assert.equal(typedFile.type, "application/pdf")

  const bytes = multipartBody({ file: new Uint8Array([1, 2, 3]) }, ["file"])
  const bytesFile = bytes.get("file")
  assert.ok(bytesFile instanceof Blob)
  assert.deepEqual(
    new Uint8Array(await bytesFile.arrayBuffer()),
    new Uint8Array([1, 2, 3]),
  )

  const nested = multipartBody(
    { metadata: { role: "admin" }, tags: ["a", "b"] },
    [],
    { tags: { separator: "|" } },
  )
  assert.equal(nested.get("metadata"), '{"role":"admin"}')
  assert.equal(nested.get("tags"), "a|b")
})

test("named security selects a requirement and passes scopes", async () => {
  let seenScopes
  const { calls, fetch } = capture(() => json({ ok: true }))
  const client = new HttpClient({
    baseUrl: "https://api.example.com",
    fetch,
    auth: bearerAuth("global"),
    security: {
      bearer: securityBearer(async (scopes) => {
        seenScopes = scopes
        return "named"
      }),
      apiKey: securityApiKey("X-API-Key", "secret"),
    },
  })

  await client.requestJSON({
    method: "GET",
    path: "/secure",
    security: [
      [{ name: "missing" }],
      [{ name: "bearer", scopes: ["read"] }],
    ],
  })
  const headers = new Headers(calls[0].init.headers)
  assert.equal(headers.get("Authorization"), "Bearer named")
  assert.deepEqual(seenScopes, ["read"])
  assert.equal(headers.get("X-API-Key"), null)
})

test("empty security skips global auth and unsatisfied requirements fail", async () => {
  const { calls, fetch } = capture(() => json({ ok: true }))
  const client = new HttpClient({
    baseUrl: "https://api.example.com",
    fetch,
    auth: bearerAuth("global"),
    security: { bearer: securityBearer("named") },
  })

  await client.requestJSON({ method: "GET", path: "/open", security: [] })
  assert.equal(new Headers(calls[0].init.headers).get("Authorization"), null)

  await assert.rejects(
    client.requestJSON({
      method: "GET",
      path: "/secure",
      security: [[{ name: "other" }]],
    }),
    /no configured credentials/,
  )
})

test("versioning, default accept, and per-request base URL", async () => {
  const { calls, fetch } = capture(() => json({ ok: true }))
  const client = new HttpClient({
    baseUrl: "https://api.example.com",
    fetch,
    apiVersion: "v2",
    accept: "application/vnd.api+json",
  })
  await client.requestJSON({
    method: "GET",
    path: "/items",
    baseUrl: "https://other.example/root/",
  })
  const url = new URL(calls[0].url)
  assert.equal(url.origin, "https://other.example")
  assert.equal(url.pathname, "/root/items")
  const headers = new Headers(calls[0].init.headers)
  assert.equal(headers.get("API-Version"), "v2")
  assert.equal(headers.get("Accept"), "application/vnd.api+json")
})

test("pagination headers derive navigation and collect pages", async () => {
  const headers = new Headers({
    "X-Total": "100",
    "X-Total-Pages": "10",
    "X-Page": "2",
    "X-Per-Page": "10",
  })
  const info = paginationFromHeaders(headers)
  assert.equal(info.total, 100)
  assert.equal(info.prevPage, 1)
  assert.equal(info.next(), 3)
  assert.equal(info.hasNext, true)

  async function* pages() {
    yield [1, 2]
    yield [3]
  }
  assert.deepEqual(await collectPages(pages()), [1, 2, 3])

  assert.throws(
    () => paginationFromHeaders(new Headers()),
    (error) => error instanceof PaginationError,
  )
})

test("rate limit headers parse IETF and legacy forms", () => {
  const headers = new Headers({
    "RateLimit-Policy": '"default";q=100;w=60',
    RateLimit: '"default";a=42',
    "X-RateLimit-Window": "1m0s",
    "Retry-After": "5",
  })
  const info = rateLimitFromHeaders(headers)
  assert.equal(info.policy, "default")
  assert.equal(info.limit, 100)
  assert.equal(info.remaining, 42)
  assert.equal(info.windowSeconds, 60)
  assert.equal(info.retryAfterSeconds, 5)
  assert.equal(rateLimitFromHeaders(new Headers()), undefined)
})

test("prefer headers build and parse", () => {
  assert.equal(
    preferHeader({
      respondAsync: true,
      waitSeconds: 1.2,
      handling: "strict",
      return: "minimal",
    }),
    "respond-async, wait=2, handling=strict, return=minimal",
  )
  assert.deepEqual(parsePrefer("respond-async, wait=2, handling=lenient"), {
    respondAsync: true,
    waitSeconds: 2,
    handling: "lenient",
  })
})

test("form bodies escape like Go url.Values", () => {
  assert.equal(
    formBody({ value: "*~!'() +/" }),
    "value=%2A~%21%27%28%29+%2B%2F",
  )
})

test("JSON bodies reject numbers JSON cannot represent", () => {
  assert.equal(jsonBody({ value: 1.5 }), '{"value":1.5}')
  for (const value of [Number.NaN, Number.POSITIVE_INFINITY, Number.NEGATIVE_INFINITY]) {
    assert.throws(() => jsonBody({ value }), /non-finite/)
    assert.throws(() => formBody({ meta: { value } }), /non-finite/)
  }
})

test("query values append instead of replacing and keep __proto__", () => {
  const query = Object.create(null)
  addQueryValue(query, "tag", "a")
  addQueryValue(query, "tag", "b")
  addQueryValue(query, "__proto__", "safe")
  const url = new URL("https://api.example.com/items")
  appendQuery(url, query)
  assert.deepEqual(url.searchParams.getAll("tag"), ["a", "b"])
  assert.equal(url.searchParams.get("__proto__"), "safe")
})

test("error bodies stop at the cap when the stream stays open", async () => {
  const chunk = new Uint8Array(16)
  const stream = new ReadableStream({
    start(controller) {
      controller.enqueue(chunk)
    },
  })
  const { fetch } = capture(() => new Response(stream, { status: 500 }))
  const client = new HttpClient({
    baseUrl: "https://api.example.com",
    fetch,
    maxErrorBytes: 16,
  })
  const error = await Promise.race([
    client.requestJSON({ method: "GET", path: "/fail" }).then(
      () => undefined,
      (reason) => reason,
    ),
    new Promise((_, reject) =>
      setTimeout(() => reject(new Error("read hung at the byte cap")), 1000),
    ),
  ])
  assert.ok(error instanceof Error)
  assert.equal(error.body.byteLength, 16)
})

test("auth providers treat empty headers and query values as absent", async () => {
  const context = {
    url: new URL("https://api.example.com/items"),
    init: { headers: new Headers({ Authorization: "" }) },
  }
  await bearerAuth("token").apply(context)
  assert.equal(new Headers(context.init.headers).get("Authorization"), "Bearer token")

  const queryContext = {
    url: new URL("https://api.example.com/items?key="),
    init: {},
  }
  await apiKeyAuth("key", "value", "query").apply(queryContext)
  assert.equal(queryContext.url.searchParams.get("key"), "value")

  const headerContext = {
    url: new URL("https://api.example.com/items"),
    init: { headers: new Headers({ "X-API-Key": "" }) },
  }
  await apiKeyAuth("X-API-Key", "secret").apply(headerContext)
  assert.equal(new Headers(headerContext.init.headers).get("X-API-Key"), "secret")
})

function restoreGlobal(name, descriptor) {
  if (descriptor === undefined) {
    delete globalThis[name]
    return
  }
  Object.defineProperty(globalThis, name, descriptor)
}

test("browser requests refuse generated Cookie headers", async () => {
  const descriptor = Object.getOwnPropertyDescriptor(globalThis, "document")
  Object.defineProperty(globalThis, "document", {
    value: {},
    configurable: true,
  })
  try {
    const client = new HttpClient({ baseUrl: "https://api.example.com" })
    await assert.rejects(
      client.request({
        method: "GET",
        path: "/items",
        cookies: ["session=abc"],
      }),
      /browsers cannot set Cookie headers/,
    )
  } finally {
    restoreGlobal("document", descriptor)
  }
})

test("browser workers refuse generated Cookie headers", async () => {
  const descriptor = Object.getOwnPropertyDescriptor(
    globalThis,
    "WorkerGlobalScope",
  )
  Object.defineProperty(globalThis, "WorkerGlobalScope", {
    value: function WorkerGlobalScope() {},
    configurable: true,
  })
  try {
    const client = new HttpClient({ baseUrl: "https://api.example.com" })
    await assert.rejects(
      client.request({
        method: "GET",
        path: "/items",
        cookies: ["session=abc"],
      }),
      /browsers cannot set Cookie headers/,
    )
  } finally {
    restoreGlobal("WorkerGlobalScope", descriptor)
  }
})

test("integer and date headers are strict", () => {
  assert.equal(parseHeaderInteger("42"), 42)
  assert.throws(() => parseHeaderInteger("1.5"), /invalid integer/)
  assert.throws(() => parseHeaderInteger("1e3"), /invalid integer/)
  assert.throws(
    () => parseHeaderDate("2024-02-31T00:00:00Z"),
    /invalid date/,
  )
  assert.throws(
    () => parseHeaderDate("2024-01-01T00:00:00+99:99"),
    /invalid date/,
  )
  assert.throws(
    () => parseHeaderDate("2024-01-01T00:00:00+00:60"),
    /invalid date/,
  )
  assert.equal(
    parseHeaderDate("2024-02-29T01:02:03+02:00").toISOString(),
    "2024-02-28T23:02:03.000Z",
  )
})

test("pagination flags agree with next and collectPages keeps partial items", async () => {
  const info = paginationFromHeaders(
    new Headers({
      "X-Total": "10",
      "X-Total-Pages": "5",
      "X-Page": "5",
      "X-Per-Page": "2",
      "X-Next-Page": "5",
    }),
  )
  assert.equal(info.next(), undefined)
  assert.equal(info.hasNext, false)
  assert.equal(info.hasPrev, true)

  async function* failing() {
    yield [1, 2]
    throw new Error("boom")
  }
  const error = await collectPages(failing()).then(
    () => undefined,
    (reason) => reason,
  )
  assert.ok(error instanceof CollectPagesError)
  assert.deepEqual(error.items, [1, 2])
})

test("prefer parsing rejects non-decimal waits and accepts parameters", () => {
  assert.deepEqual(parsePrefer('wait="10", respond-async; foo="a,b"'), {
    waitSeconds: 10,
    respondAsync: true,
  })
  assert.deepEqual(parsePrefer("wait=0x10"), {})
  assert.deepEqual(parsePrefer("wait=1e3"), {})
})

test("rate limit parsing rejects malformed windows and resets", () => {
  const policy = rateLimitFromHeaders(
    new Headers({ "RateLimit-Policy": '"d";q=1;w=-5' }),
  )
  assert.equal(policy.windowSeconds, undefined)
  const rateLimit = rateLimitFromHeaders(
    new Headers({ RateLimit: '"d";a=1;w=-2' }),
  )
  assert.equal(rateLimit.windowSeconds, undefined)
  const trailing = rateLimitFromHeaders(
    new Headers({ "X-RateLimit-Reset": "100abc" }),
  )
  assert.equal(trailing.reset, undefined)
  const huge = rateLimitFromHeaders(
    new Headers({ "X-RateLimit-Reset": "99999999999999999999" }),
  )
  assert.equal(huge.reset, undefined)
})

test("idempotency keys are UUID v4", () => {
  assert.match(
    newIdempotencyKey(),
    /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/,
  )
})

test("SSE caps huge retry hints and clears event metadata after reconnecting", async () => {
  const huge = new SseStream(
    streamResponse(["retry: 999999999999\n\ndata: x\n\n"]),
    { decode: sseString },
  )
  const event = await huge.next()
  assert.equal(event.retryMs, 2_147_483_647)
  await huge.close()

  let reconnects = 0
  const reconnect = async () => {
    reconnects++
    return streamResponse(["data: next\n\n"])
  }
  const stream = new SseStream(
    streamResponse(["retry: 1\ndata: first\n\n"]),
    { decode: sseString, reconnect, retryMs: 1 },
  )
  const first = await stream.next()
  assert.equal(first.retryMs, 1)
  const second = await stream.next()
  assert.equal(second.retryMs, undefined)
  assert.equal(reconnects, 1)
  await stream.close()
})

test("SSE keeps the reconnection delay across reconnects", async () => {
  const delays = []
  const realSetTimeout = globalThis.setTimeout
  globalThis.setTimeout = (callback, milliseconds, ...args) => {
    delays.push(milliseconds)
    return realSetTimeout(callback, 0, ...args)
  }
  let reconnects = 0
  const reconnect = async () => {
    reconnects++
    if (reconnects > 1) {
      return { status: 204, headers: new Headers(), body: null }
    }
    return streamResponse([])
  }
  const stream = new SseStream(
    streamResponse(["retry: 60000\ndata: first\n\n"]),
    { decode: sseString, reconnect, retryMs: 1 },
  )
  try {
    const first = await stream.next()
    assert.equal(first.retryMs, 60000)
    assert.equal(await stream.next(), undefined)
    assert.deepEqual(delays.slice(0, 2), [60000, 60000])
  } finally {
    globalThis.setTimeout = realSetTimeout
    await stream.close()
  }
})

test("SSE parses comments, event names, ids, retries, and multiline data", async () => {
  const stream = new SseStream(
    streamResponse([
      "\uFEFF: comment\r\n",
      "event: greeting\r\n",
      "id: 7\r\n",
      "retry: 50\r\n",
      "data: line1\r\n",
      "data: line2\r\n",
      "\r\n",
    ]),
    { decode: sseString },
  )

  const event = await stream.next()
  assert.deepEqual(event, {
    name: "greeting",
    id: "7",
    retryMs: 50,
    data: "line1\nline2",
  })
  assert.equal(stream.lastEventId, "7")
  assert.equal(await stream.next(), undefined)
  await stream.close()
})

test("SSE reconnects with Last-Event-ID", async () => {
  const seen = []
  let calls = 0
  const reconnect = async (lastEventID) => {
    seen.push(lastEventID)
    calls++
    if (calls === 1) {
      return streamResponse(["id: 2\ndata: b\n\n"])
    }
    return { status: 204, headers: new Headers(), body: null }
  }
  const stream = new SseStream(
    streamResponse([
      "retry: 1\n",
      "id: 1\n",
      "data: a\n\n",
    ]),
    { decode: sseString, reconnect, retryMs: 1 },
  )

  const events = []
  for await (const event of stream.events()) {
    events.push(event.data)
  }
  assert.deepEqual(events, ["a", "b"])
  assert.deepEqual(seen, ["1", "2"])
  assert.equal(calls, 2)
})

test("SSE close interrupts reconnect backoff", async () => {
  let reconnects = 0
  const stream = new SseStream(streamResponse([]), {
    decode: sseString,
    retryMs: 60000,
    reconnect: async () => {
      reconnects++
      return { status: 204, headers: new Headers(), body: null }
    },
  })
  const pending = stream.next()
  await new Promise((resolve) => setTimeout(resolve, 10))
  await stream.close()
  const result = await Promise.race([
    pending,
    new Promise((resolve) => setTimeout(() => resolve("hung"), 250)),
  ])
  assert.equal(result, undefined)
  assert.equal(reconnects, 0)
})

test("SSE reports decode errors without reconnecting", async () => {
  let reconnects = 0
  const stream = new SseStream(
    streamResponse(["data: not-json\n\n"]),
    {
      decode: () => {
        throw new Error("bad")
      },
      reconnect: async () => {
        reconnects++
        return streamResponse([])
      },
    },
  )
  await assert.rejects(stream.next(), (error) => error instanceof SseDecodeError)
  assert.equal(reconnects, 0)
})

test("SSE 204 ends the stream and bad content types fail", async () => {
  const noContent = new SseStream(
    { status: 204, headers: new Headers(), body: null },
    { decode: sseString },
  )
  assert.equal(await noContent.next(), undefined)

  const wrongType = new SseStream(
    streamResponse(["data: x\n\n"], { contentType: "text/plain" }),
    { decode: sseString },
  )
  await assert.rejects(wrongType.next(), /not text\/event-stream/)
})

test("allowReserved raw query survives query authentication", async () => {
  const { calls, fetch } = capture(() => json({ ok: true }))
  const client = new HttpClient({
    baseUrl: "https://api.example.com",
    fetch,
    auth: apiKeyAuth("key", "secret", "query"),
  })

  await client.requestJSON({
    method: "GET",
    path: "/items",
    rawQuery: "raw=it's&path=a/b:c?d=e",
  })

  assert.equal(
    calls[0].url,
    "https://api.example.com/items?key=secret&raw=it's&path=a/b:c?d=e",
  )
})

test("SSE reconnects after a read error", async () => {
  let reconnects = 0
  let sent = false
  const body = new ReadableStream({
    pull(controller) {
      if (!sent) {
        sent = true
        controller.enqueue(encoder.encode("data: a\n\n"))
        return
      }
      controller.error(new TypeError("reset"))
    },
  })
  const stream = new SseStream(
    {
      status: 200,
      headers: new Headers({ "Content-Type": "text/event-stream" }),
      body,
    },
    {
      decode: sseString,
      retryMs: 1,
      reconnect: async () => {
        reconnects++
        if (reconnects === 1) {
          return streamResponse(["data: b\n\n"])
        }
        return { status: 204, headers: new Headers(), body: null }
      },
    },
  )

  const events = []
  for await (const event of stream.events()) {
    events.push(event.data)
  }
  assert.deepEqual(events, ["a", "b"])
  assert.equal(reconnects, 2)
})

test("SSE joins CRLF split across chunks", async () => {
  const stream = new SseStream(
    streamResponse(["data: a\r", "\ndata: b\r\n\r\n"]),
    { decode: sseString },
  )
  const event = await stream.next()
  assert.equal(event.data, "a\nb")
  assert.equal(await stream.next(), undefined)
  await stream.close()
})

test("SSE reports read errors when no reconnect is configured", async () => {
  const body = new ReadableStream({
    start(controller) {
      controller.error(new TypeError("reset"))
    },
  })
  const stream = new SseStream(
    {
      status: 200,
      headers: new Headers({ "Content-Type": "text/event-stream" }),
      body,
    },
    { decode: sseString },
  )
  await assert.rejects(stream.next(), /reset/)
})
