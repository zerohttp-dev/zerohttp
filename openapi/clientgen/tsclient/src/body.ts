/** Reads at most limit bytes from a response body. */
export async function readLimited(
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
