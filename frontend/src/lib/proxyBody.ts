/** Match Go monitor body limit; refuse to buffer larger requests. */
export const MAX_PROXY_BODY_BYTES = 64 * 1024;

export class ProxyBodyError extends Error {
  readonly status: number;
  constructor(message: string, status: number) {
    super(message);
    this.name = "ProxyBodyError";
    this.status = status;
  }
}

/**
 * Reads a request body with a hard byte cap. AbortSignal must already be live
 * so slow uploads cannot outlive the proxy deadline. Cancels the reader when
 * the signal aborts or the cap is exceeded.
 */
export async function readBoundedBody(
  body: ReadableStream<Uint8Array> | null,
  maxBytes: number,
  signal: AbortSignal,
  contentLength: string | null,
): Promise<ArrayBuffer> {
  if (signal.aborted) {
    throw new ProxyBodyError("request aborted", 499);
  }
  if (contentLength !== null) {
    const n = Number(contentLength);
    if (!Number.isFinite(n) || n < 0 || n > maxBytes) {
      throw new ProxyBodyError("request body too large", 413);
    }
  }
  if (!body) return new ArrayBuffer(0);

  const reader = body.getReader();
  const onAbort = () => {
    void reader.cancel("aborted").catch(() => undefined);
  };
  signal.addEventListener("abort", onAbort, { once: true });

  const chunks: Uint8Array[] = [];
  let total = 0;
  try {
    for (;;) {
      if (signal.aborted) {
        throw new ProxyBodyError("request aborted", 499);
      }
      const { done, value } = await reader.read();
      // cancel() makes read() resolve with done=true; still treat as abort.
      if (signal.aborted) {
        throw new ProxyBodyError("request aborted", 499);
      }
      if (done) break;
      if (!value) continue;
      total += value.byteLength;
      if (total > maxBytes) {
        await reader.cancel("too large").catch(() => undefined);
        throw new ProxyBodyError("request body too large", 413);
      }
      chunks.push(value);
    }
  } finally {
    signal.removeEventListener("abort", onAbort);
  }

  const out = new Uint8Array(total);
  let offset = 0;
  for (const c of chunks) {
    out.set(c, offset);
    offset += c.byteLength;
  }
  return out.buffer;
}
