import { consumeSSE, type SSEMessage } from "./sse";

function streamBytes(chunks: Uint8Array[]): ReadableStream<Uint8Array> {
  return new ReadableStream({
    start(controller) {
      for (const chunk of chunks) {
        controller.enqueue(chunk);
      }
      controller.close();
    },
  });
}

function streamChunks(chunks: string[]): ReadableStream<Uint8Array> {
  const encoder = new TextEncoder();
  return streamBytes(chunks.map((chunk) => encoder.encode(chunk)));
}

describe("consumeSSE", () => {
  it("parses split CRLF frames, comments, and multiline data", async () => {
    const messages: SSEMessage[] = [];
    await consumeSSE(streamChunks([
      ": hello\r", "\nretry: 1000\r\n\r\n",
      "id: cursor-1\nevent: run.event\ndata: {\"part\":\ndata: true}\n", "\n",
    ]), (message) => messages.push(message));

    expect(messages).toEqual([{
      id: "cursor-1",
      event: "run.event",
      data: "{\"part\":\ntrue}",
    }]);
  });

  it("counts decoded UTF-8 field bytes exactly across byte boundaries", async () => {
    const encoder = new TextEncoder();
    const fields = ["id: 星", "event: 更新", "data: 🌙", "data: 雪"];
    // Split a BOM, multibyte code points, and CRLF across distinct reads.
    const bytes = encoder.encode("\uFEFF" + fields.join("\r\n") + "\r\n\r\n");
    const chunks = Array.from(bytes, (_, i) => bytes.subarray(i, i + 1));
    const limit = encoder.encode(fields.join("")).length;
    const messages: SSEMessage[] = [];
    await consumeSSE(streamBytes(chunks), (message) => messages.push(message), limit);
    expect(messages).toEqual([{ id: "星", event: "更新", data: "🌙\n雪" }]);
    await expect(consumeSSE(streamBytes(chunks), () => undefined, limit - 1))
      .rejects.toThrow("SSE event exceeded");
  });

  it("includes a trailing CR in the pending-line limit, not in a completed field", async () => {
    const messages: SSEMessage[] = [];
    await consumeSSE(streamChunks(["data: x\r\n\r\n"]), (m) => messages.push(m), 7);
    expect(messages.map((m) => m.data)).toEqual(["x"]);
    await expect(consumeSSE(streamChunks(["data: x\r", "\n\r\n"]), () => undefined, 7))
      .rejects.toThrow("SSE line exceeded");
  });

  it("parses a long fragmented line once without re-encoding its accumulated prefix", async () => {
    const encoder = new TextEncoder();
    const payload = "星🌙".repeat(4096);
    const bytes = encoder.encode("data: " + payload + "\n\n");
    const chunks = Array.from({ length: Math.ceil(bytes.length / 31) }, (_, i) =>
      bytes.subarray(i * 31, (i + 1) * 31));
    const encode = TextEncoder.prototype.encode;
    let encodedBytes = 0;
    const spy = vi.spyOn(TextEncoder.prototype, "encode")
      .mockImplementation(function (this: TextEncoder, input?: string) {
        const result = encode.call(this, input);
        encodedBytes += result.byteLength;
        return result;
      });
    const messages: SSEMessage[] = [];
    try {
      await consumeSSE(streamBytes(chunks), (message) => messages.push(message));
    } finally {
      spy.mockRestore();
    }
    expect(messages.map((m) => m.data)).toEqual([payload]);
    // A linear two-pass implementation is fine; repeatedly encoding the
    // growing prefix before each read is not. No timing threshold.
    expect(encodedBytes).toBeLessThanOrEqual(bytes.length * 2);
  });

  it("preserves completed messages when a later fragmented UTF-8 value is invalid", async () => {
    const encoder = new TextEncoder();
    const input = streamBytes([encoder.encode("data: done\n\ndata: not delivered"),
      Uint8Array.of(0xf0, 0x9f)]);
    const messages: SSEMessage[] = [];
    await expect(consumeSSE(input, (message) => messages.push(message))).rejects.toThrow();
    expect(messages.map((m) => m.data)).toEqual(["done"]);
    expect(input.locked).toBe(false);
  });

  it("retains the last event id and ignores ids containing NUL", async () => {
    const messages: SSEMessage[] = [];
    await consumeSSE(streamChunks([
      "id: cursor-1\ndata: one\n\nid: bad\0id\ndata: two\n\n",
    ]), (message) => messages.push(message));

    expect(messages.map((message) => message.id)).toEqual(["cursor-1", "cursor-1"]);
  });

  it("rejects an event above the configured byte limit", async () => {
    await expect(consumeSSE(streamChunks(["data: 123456\n\n"]), () => undefined, 8))
      .rejects.toThrow("configured client limit");
  });

  it("cancels the response body when frame validation fails", async () => {
    let cancelled = false;
    const encoder = new TextEncoder();
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(encoder.encode("event: run.event\ndata: invalid\n\n"));
      },
      cancel() {
        cancelled = true;
      },
    });

    await expect(consumeSSE(stream, () => {
      throw new Error("invalid frame");
    })).rejects.toThrow("invalid frame");
    expect(cancelled).toBe(true);
  });
});
