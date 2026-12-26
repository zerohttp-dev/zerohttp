/** Sets a Cookie request header. Browsers forbid scripted Cookie headers, so
 * the runtime refuses instead of silently dropping the value.
 */
export function setCookieHeader(headers: Headers, value: string): void {
  if (typeof document !== "undefined" || "WorkerGlobalScope" in globalThis) {
    throw new Error(
      "client: browsers cannot set Cookie headers; cookie parameters and cookie API keys are only available outside the browser",
    )
  }
  headers.set("Cookie", value)
}
