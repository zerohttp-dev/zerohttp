import type { StreamResponse } from "./types.js"

const defaultRetryMs = 3000
const minRetryMs = 1
const maxRetryMs = 2_147_483_647
const maxEventBytes = 1 << 20
const dataLineOverhead = 16

/** One Server-Sent Event. Name is "message" when the server set no type. */
export interface SseEvent<T> {
  name: string
  id: string
  /** Reconnection delay most recently advertised by the server. */
  retryMs?: number | undefined
  data: T
}

/** Decodes one event data field. */
export type SseDecoder<T> = (data: Uint8Array) => T

/** Reports event data that did not match its declared schema. */
export class SseDecodeError extends Error {
  override readonly cause: unknown

  constructor(cause: unknown) {
    super("sse: decode event data")
    this.name = "SseDecodeError"
    this.cause = cause
  }
}

/** Reopens an event stream, resuming after lastEventID when it is not empty. */
export type SseReconnect = (
  lastEventID: string,
) => Promise<StreamResponse>

export interface SseStreamOptions<T> {
  decode: SseDecoder<T>
  reconnect?: SseReconnect | undefined
  /** Initial reconnection delay in milliseconds. Defaults to 3000. */
  retryMs?: number | undefined
  signal?: AbortSignal | undefined
}

const eof = Symbol("eof")

/**
 * Reads typed Server-Sent Events and reconnects when the connection ends. Use
 * events() for async iteration, or next() for manual reads. Call close() when
 * done; events() closes the stream automatically.
 */
export class SseStream<T> implements AsyncIterable<SseEvent<T>> {
  private current: StreamResponse
  private reader?: ReadableStreamDefaultReader<Uint8Array> | undefined
  private text = new TextDecoder()
  private buffer = ""
  private skipLF = false
  private started = false
  private done = false
  private closed = false
  private terminal?: Error
  private readError?: unknown
  private lastID = ""
  private pendingID = ""
  private name = ""
  private data: string[] = []
  private dataSize = 0
  private retryMs: number
  private hasRetry = false
  private readonly decode: SseDecoder<T>
  private readonly reconnect?: SseReconnect | undefined
  private readonly signal?: AbortSignal | undefined
  private readonly closeController = new AbortController()
  constructor(stream: StreamResponse, options: SseStreamOptions<T>) {
    this.current = stream
    this.decode = options.decode
    this.reconnect = options.reconnect
    this.signal = options.signal
    this.retryMs = normalizeInitialRetry(options.retryMs)
    if (stream.status === 204) {
      this.done = true
      return
    }
    const err = validateEventStream(stream)
    if (err !== undefined) {
      this.terminal = err
    }
  }

  /** The current HTTP stream. It changes after a reconnection. */
  get response(): StreamResponse {
    return this.current
  }

  /** The most recently committed event ID. */
  get lastEventId(): string {
    return this.lastID
  }

  /** Reads the next event, reconnecting when the connection ends. */
  async next(): Promise<SseEvent<T> | undefined> {
    if (this.closed) {
      throw new Error("sse: stream is closed")
    }
    if (this.terminal !== undefined) {
      throw this.terminal
    }
    if (this.done) {
      return undefined
    }
    for (;;) {
      const result = await this.readEvent()
      if (result !== eof) {
        if (this.hasRetry) {
          this.retryMs = normalizeRetry(this.retryMs, minRetryMs)
        }
        return result
      }
      if (this.closed) {
        return undefined
      }
      if (this.reconnect === undefined) {
        const error = this.readError
        this.readError = undefined
        if (error !== undefined) {
          throw error
        }
        return undefined
      }
      if (this.signal?.aborted === true) {
        throw abortReason(this.signal)
      }
      if (this.hasRetry) {
        this.retryMs = normalizeRetry(this.retryMs, minRetryMs)
      }
      await wait(this.retryMs, this.signal, this.closeController.signal)
      if (this.closed) {
        return undefined
      }
      const next = await this.reconnect(this.lastID)
      if (this.closed) {
        await cancelBody(next)
        return undefined
      }
      if (next.status === 204) {
        await this.cancelReader()
        this.current = next
        this.done = true
        return undefined
      }
      if (next.body === null) {
        throw new Error("sse: reconnect returned an empty stream")
      }
      const contentTypeError = validateEventStream(next)
      if (contentTypeError !== undefined) {
        await cancelBody(next)
        this.terminal = contentTypeError
        throw contentTypeError
      }
      await this.cancelReader()
      this.current = next
      this.reader = undefined
      this.readError = undefined
      this.text = new TextDecoder()
      this.buffer = ""
      this.skipLF = false
      this.started = false
      this.name = ""
      this.data = []
      this.dataSize = 0
      this.pendingID = this.lastID
      // The reconnection delay persists for the life of the stream, matching
      // EventSource and the Go runtime. The retry hint no longer belongs to
      // the new connection, so new events do not report it.
      this.hasRetry = false
    }
  }

  /** Iterates over events until the stream ends or an error occurs. */
  async *events(): AsyncGenerator<SseEvent<T>, void, void> {
    try {
      for (;;) {
        const event = await this.next()
        if (event === undefined) {
          return
        }
        yield event
      }
    } finally {
      await this.close()
    }
  }

  [Symbol.asyncIterator](): AsyncGenerator<SseEvent<T>, void, void> {
    return this.events()
  }

  /** Closes the current connection. Safe to call more than once. */
  async close(): Promise<void> {
    if (this.closed) {
      return
    }
    this.closed = true
    this.closeController.abort()
    if (this.reader !== undefined) {
      await this.cancelReader()
      return
    }
    await cancelBody(this.current)
  }

  private async readEvent(): Promise<SseEvent<T> | typeof eof> {
    for (;;) {
      const line = await this.readLine()
      if (line === null) {
        return eof
      }
      if (line === "") {        this.lastID = this.pendingID
        if (this.data.length === 0) {
          this.name = ""
          continue
        }
        const data = this.data.join("\n")
        const name = this.name === "" ? "message" : this.name
        this.data = []
        this.dataSize = 0
        this.name = ""
        let value: T
        try {
          value = this.decode(new TextEncoder().encode(data))
        } catch (error) {
          throw new SseDecodeError(error)
        }
        return {
          name,
          id: this.lastID,
          retryMs: this.hasRetry ? this.retryMs : undefined,
          data: value,
        }
      }
      if (line.startsWith(":")) {
        continue
      }
      const colon = line.indexOf(":")
      const field = colon < 0 ? line : line.slice(0, colon)
      let value = colon < 0 ? "" : line.slice(colon + 1)
      if (value.startsWith(" ")) {
        value = value.slice(1)
      }
      switch (field) {
        case "event":
          this.name = value
          break
        case "data":
          this.data.push(value)
          this.dataSize += utf8Length(value) + 1 + dataLineOverhead
          if (this.dataSize > maxEventBytes) {
            throw new SseDecodeError(new Error("event data is too large"))
          }
          break
        case "id":
          if (!value.includes("\u0000")) {
            this.pendingID = value
          }
          break
        case "retry":
          this.setRetry(value)
          break
      }
    }
  }

  private async readLine(): Promise<string | null> {
    for (;;) {
      if (this.skipLF) {
        if (this.buffer.startsWith("\n")) {
          this.buffer = this.buffer.slice(1)
          this.skipLF = false
        } else if (this.buffer.length > 0) {
          this.skipLF = false
        }
      }
      const next = this.takeLine()
      if (next !== undefined) {
        return next
      }
      if (this.buffer.length > maxEventBytes) {
        throw new SseDecodeError(new Error("event line is too large"))
      }
      const chunk = await this.readChunk()
      if (chunk === null) {
        return null
      }
      this.buffer += chunk
    }
  }

  private takeLine(): string | undefined {
    for (let i = 0; i < this.buffer.length; i++) {
      const char = this.buffer[i]
      if (char === "\n") {
        const line = this.buffer.slice(0, i)
        this.buffer = this.buffer.slice(i + 1)
        return this.firstLine(line)
      }
      if (char === "\r") {
        const line = this.buffer.slice(0, i)
        let rest = this.buffer.slice(i + 1)
        if (rest.startsWith("\n")) {
          rest = rest.slice(1)
        } else if (rest === "") {
          // A CR at the end of the buffer is a complete line ending; drop a
          // leading LF from the next chunk if it belongs to the same CRLF.
          this.skipLF = true
        }
        this.buffer = rest
        return this.firstLine(line)
      }
    }
    return undefined
  }

  private firstLine(line: string): string {
    if (this.started) {
      return line
    }
    this.started = true
    return line.startsWith("\uFEFF") ? line.slice(1) : line
  }

  private async readChunk(): Promise<string | null> {
    if (this.closed) {
      return null
    }
    if (this.reader === undefined) {
      if (this.current.body === null) {
        return null
      }
      this.reader = this.current.body.getReader()
    }
    let result: ReadableStreamReadResult<Uint8Array>
    try {
      result = await this.readWithAbort(this.reader)
    } catch (error) {
      if (this.signal?.aborted === true) {
        throw abortReason(this.signal)
      }
      this.readError = error
      this.reader = undefined
      return null
    }
    if (result.done) {
      this.reader = undefined
      return null
    }
    return this.text.decode(result.value, { stream: true })
  }

  private setRetry(value: string): void {
    if (!/^\d+$/.test(value)) {
      return
    }
    const milliseconds = Number(value)
    if (!Number.isSafeInteger(milliseconds)) {
      return
    }
    this.retryMs = Math.min(milliseconds, maxRetryMs)
    this.hasRetry = true
  }

  private readWithAbort(
    reader: ReadableStreamDefaultReader<Uint8Array>,
  ): Promise<ReadableStreamReadResult<Uint8Array>> {
    const signal = this.signal
    if (signal === undefined) {
      return reader.read()
    }
    if (signal.aborted) {
      void reader.cancel().catch(() => {})
      return Promise.reject(abortReason(signal))
    }
    return new Promise((resolve, reject) => {
      let settled = false
      const onAbort = (): void => {
        if (settled) {
          return
        }
        settled = true
        signal.removeEventListener("abort", onAbort)
        void reader.cancel().catch(() => {})
        reject(abortReason(signal))
      }
      signal.addEventListener("abort", onAbort, { once: true })
      reader.read().then(
        (result) => {
          if (settled) {
            return
          }
          settled = true
          signal.removeEventListener("abort", onAbort)
          resolve(result)
        },
        (error: unknown) => {
          if (settled) {
            return
          }
          settled = true
          signal.removeEventListener("abort", onAbort)
          reject(error)
        },
      )
    })
  }

  private async cancelReader(): Promise<void> {
    const reader = this.reader
    this.reader = undefined
    if (reader !== undefined) {
      try {
        await reader.cancel()
      } catch {
        // The stream may already be closed or errored.
      }
    }
  }
}

/** Decodes event data as a string. */
export function sseString(data: Uint8Array): string {
  return new TextDecoder().decode(data)
}

/** Decodes event data as UTF-8 bytes. */
export function sseBytes(data: Uint8Array): Uint8Array {
  return data
}

/** Decodes event data as JSON. */
export function sseJson<T>(data: Uint8Array): T {
  return JSON.parse(new TextDecoder().decode(data)) as T
}

function validateEventStream(stream: StreamResponse): Error | undefined {
  const contentType = stream.headers.get("Content-Type")
  if (contentType === null || contentType === "") {
    return undefined
  }
  const mediaType = contentType.split(";", 1)[0]?.trim().toLowerCase() ?? ""
  if (mediaType === "text/event-stream") {
    return undefined
  }
  return new Error(
    `sse: response content type ${JSON.stringify(contentType)} is not text/event-stream`,
  )
}

function normalizeInitialRetry(retryMs: number | undefined): number {
  if (retryMs === undefined) {
    return defaultRetryMs
  }
  return normalizeRetry(retryMs, defaultRetryMs)
}

function normalizeRetry(retryMs: number, fallback: number): number {
  if (!Number.isFinite(retryMs) || retryMs < minRetryMs) {
    return fallback
  }
  return Math.min(Math.trunc(retryMs), maxRetryMs)
}

function utf8Length(value: string): number {
  return new TextEncoder().encode(value).length
}

function abortReason(signal: AbortSignal): unknown {
  return signal.reason ?? new DOMException("The operation was aborted.", "AbortError")
}

function wait(
  milliseconds: number,
  signal?: AbortSignal,
  closed?: AbortSignal,
): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted === true) {
      reject(abortReason(signal))
      return
    }
    if (closed?.aborted === true) {
      resolve()
      return
    }
    let timer: ReturnType<typeof setTimeout> | undefined
    const cleanup = (): void => {
      if (timer !== undefined) {
        clearTimeout(timer)
      }
      signal?.removeEventListener("abort", onAbort)
      closed?.removeEventListener("abort", onClose)
    }
    const onAbort = (): void => {
      cleanup()
      reject(abortReason(signal as AbortSignal))
    }
    const onClose = (): void => {
      cleanup()
      resolve()
    }
    timer = setTimeout(() => {
      cleanup()
      resolve()
    }, milliseconds)
    signal?.addEventListener("abort", onAbort, { once: true })
    closed?.addEventListener("abort", onClose, { once: true })
  })
}

async function cancelBody(stream: StreamResponse): Promise<void> {
  if (stream.body === null) {
    return
  }
  try {
    await stream.body.cancel()
  } catch {
    // The body is already closed or locked by a reader.
  }
}
