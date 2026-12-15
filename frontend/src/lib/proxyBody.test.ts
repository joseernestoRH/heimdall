import { afterEach, describe, expect, it, vi } from "vitest";
import { MAX_PROXY_BODY_BYTES, ProxyBodyError, readBoundedBody } from "./proxyBody";

function streamOf(chunks: Uint8Array[], delayMs = 0): ReadableStream<Uint8Array> {
  let i = 0;
  return new ReadableStream({
    async pull(controller) {
      if (delayMs > 0) await new Promise((r) => setTimeout(r, delayMs));
      if (i >= chunks.length) {
        controller.close();
        return;
      }
      const chunk = chunks[i++];
      if (chunk) controller.enqueue(chunk);
    },
  });
}

describe("readBoundedBody", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it("reads a small body", async () => {
    const data = new TextEncoder().encode("hello");
    const buf = await readBoundedBody(streamOf([data]), MAX_PROXY_BODY_BYTES, AbortSignal.timeout(1000), String(data.byteLength));
    expect(new TextDecoder().decode(buf)).toBe("hello");
  });

  it("rejects Content-Length over the cap before reading", async () => {
    await expect(
      readBoundedBody(streamOf([new Uint8Array(1)]), 10, AbortSignal.timeout(1000), "11"),
    ).rejects.toMatchObject({ status: 413 });
  });

  it("rejects bodies that exceed the cap while streaming", async () => {
    const chunks = [new Uint8Array(8), new Uint8Array(8)];
    await expect(readBoundedBody(streamOf(chunks), 10, AbortSignal.timeout(1000), null)).rejects.toMatchObject({
      status: 413,
    });
  });

  it("cancels a slow upload when the deadline aborts", async () => {
    const ac = new AbortController();
    const slow = new ReadableStream<Uint8Array>({
      async pull(controller) {
        await new Promise((r) => setTimeout(r, 50));
        if (!ac.signal.aborted) controller.enqueue(new Uint8Array([1]));
      },
      cancel() {
        /* reader cancelled */
      },
    });
    const pending = readBoundedBody(slow, MAX_PROXY_BODY_BYTES, ac.signal, null);
    setTimeout(() => ac.abort(), 20);
    await expect(pending).rejects.toBeInstanceOf(ProxyBodyError);
    await expect(pending).rejects.toMatchObject({ status: 499 });
  });

  it("fails immediately when the signal is already aborted", async () => {
    const ac = new AbortController();
    ac.abort();
    await expect(readBoundedBody(streamOf([new Uint8Array(1)]), 10, ac.signal, null)).rejects.toMatchObject({
      status: 499,
    });
  });
});
