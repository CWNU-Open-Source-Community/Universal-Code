import { StreamProtocolError } from "./client/protocol";

export interface SSEMessage {
  data: string;
  event: string;
  id: string;
}

const defaultMaxEventBytes = 2 * 1024 * 1024;
const nonASCII = /[^\x00-\x7f]/;

export async function consumeSSE(
  stream: ReadableStream<Uint8Array>,
  onMessage: (message: SSEMessage) => void,
  maxEventBytes = defaultMaxEventBytes,
): Promise<void> {
  const reader = stream.getReader();
  const decoder = new TextDecoder("utf-8", { fatal: true });
  const encoder = new TextEncoder();
  // Short ASCII protocol fields need no temporary byte array. For long
  // fields let the native encoder count directly instead of scanning twice.
  const byteLength = (text: string) => text.length <= 256 && !nonASCII.test(text)
    ? text.length : encoder.encode(text).byteLength;
  const partial: string[] = [];
  let partialBytes = 0;
  let dataLines: string[] = [];
  let event = "message";
  let id = "";
  let eventBytes = 0;

  const dispatch = () => {
    if (dataLines.length > 0) {
      onMessage({ data: dataLines.join("\n"), event, id });
    }
    dataLines = [];
    event = "message";
    eventBytes = 0;
  };

  const processLine = (suffix: string) => {
    let rawLine = suffix;
    const prefixBytes = partialBytes;
    if (partial.length) {
      if (partial.length === 1) {
        rawLine = partial[0]! + suffix;
      } else {
        partial.push(suffix);
        rawLine = partial.join("");
      }
      partial.length = 0;
      partialBytes = 0;
    }
    const trailingCR = rawLine.endsWith("\r");
    const line = trailingCR ? rawLine.slice(0, -1) : rawLine;
    if (line === "") {
      dispatch();
      return;
    }
    if (line.startsWith(":")) {
      return;
    }

    const separator = line.indexOf(":");
    const field = separator < 0 ? line : line.slice(0, separator);
    let value = separator < 0 ? "" : line.slice(separator + 1);
    if (value.startsWith(" ")) {
      value = value.slice(1);
    }

    // The decoder only returns complete code points. Count each piece once;
    // a CR belongs to the line limit, but not to the complete event field.
    eventBytes += prefixBytes + byteLength(suffix) - (trailingCR ? 1 : 0);
    if (eventBytes > maxEventBytes) {
      throw new StreamProtocolError("SSE event exceeded the configured client limit");
    }
    if (field === "data") {
      dataLines.push(value);
    } else if (field === "event") {
      event = value || "message";
    } else if (field === "id" && !value.includes("\0")) {
      id = value;
    }
  };

  try {
    while (true) {
      const { done, value } = await reader.read();
      if (done) {
        break;
      }
      // Search only newly decoded text. A long line may span many network
      // reads: rescanning/re-encoding its growing prefix costs O(n²).
      const chunk = decoder.decode(value, { stream: true });
      let start = 0;
      for (let newline = chunk.indexOf("\n"); newline >= 0; newline = chunk.indexOf("\n", start)) {
        processLine(chunk.slice(start, newline));
        start = newline + 1;
      }
      if (start < chunk.length) {
        const tail = chunk.slice(start);
        partial.push(tail);
        partialBytes += byteLength(tail);
      }
      if (partialBytes > maxEventBytes) {
        throw new StreamProtocolError("SSE line exceeded the configured client limit");
      }
    }
    const tail = decoder.decode();
    if (partial.length || tail !== "") {
      processLine(tail);
    }
  } catch (error) {
    try {
      await reader.cancel(error);
    } catch {
      // Preserve the parser or transport error that caused cancellation.
    }
    throw error;
  } finally {
    reader.releaseLock();
  }
}
