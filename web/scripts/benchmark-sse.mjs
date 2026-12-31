// Offline comparison against the pre-change parser at 26d6dd53.
// Node 24: node --experimental-transform-types --expose-gc scripts/benchmark-sse.mjs --bench
// Node 24: node --experimental-transform-types scripts/benchmark-sse.mjs --check
// No dependency installation, Git access, network, or credentials required.
import assert from "node:assert/strict";
import { registerHooks } from "node:module";
import { performance } from "node:perf_hooks";

const api = new URL("../src/api/", import.meta.url);
const candidateURL = new URL("sse.ts", api);
const protocolURL = new URL("client/protocol.ts", api);

// Limit extension resolution to the production parser's own imports. Node's
// experimental TypeScript transform handles the existing parameter properties.
registerHooks({
  resolve(specifier, context, next) {
    if (context.parentURL === candidateURL.href && specifier === "./client/protocol") {
      return next(protocolURL.href, context);
    }
    if (context.parentURL === protocolURL.href && specifier === "./validation") {
      return next(new URL("client/validation.ts", api).href, context);
    }
    return next(specifier, context);
  },
});
const { consumeSSE: candidate } = await import(candidateURL.href);
const { StreamProtocolError } = await import(protocolURL.href);
const encoder = new TextEncoder();

// Historical reference, with TypeScript annotations removed. Benchmark and
// differential oracle only; never imported by the app.
async function baseline(stream, onMessage, maxEventBytes = 2 * 1024 * 1024) {
  const reader = stream.getReader();
  const decoder = new TextDecoder("utf-8", { fatal: true });
  let buffer = "";
  let dataLines = [];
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

  const processLine = (rawLine) => {
    const line = rawLine.endsWith("\r") ? rawLine.slice(0, -1) : rawLine;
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

    eventBytes += new TextEncoder().encode(line).byteLength;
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
      buffer += decoder.decode(value, { stream: true });
      let newline = buffer.indexOf("\n");
      while (newline >= 0) {
        processLine(buffer.slice(0, newline));
        buffer = buffer.slice(newline + 1);
        newline = buffer.indexOf("\n");
      }
      if (new TextEncoder().encode(buffer).byteLength > maxEventBytes) {
        throw new StreamProtocolError("SSE line exceeded the configured client limit");
      }
    }
    buffer += decoder.decode();
    if (buffer !== "") {
      processLine(buffer);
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

function byteStream(chunks) {
  let i = 0;
  return new ReadableStream({
    pull(controller) {
      if (i < chunks.length) controller.enqueue(chunks[i++]);
      else controller.close();
    },
  }, { highWaterMark: 0 });
}
function split(bytes, size) {
  return Array.from({ length: Math.ceil(bytes.byteLength / size) }, (_, i) =>
    bytes.subarray(i * size, (i + 1) * size));
}

async function differential() {
  const err = (error) => error ? [error.constructor.name, error.message] : null;
  function describe(type, chunks, limit = 2 * 1024 * 1024, failRead = -1, failCall = -1) {
    return { type, chunks, limit, failRead, failCall };
  }
  async function execute({ chunks, limit, failRead, failCall }, fn) {
    const seen = [];
    let cancelled = null, caught = null, pulls = 0, callCount = 0, byReason = false;
    const callbackFailure = new Error("synthetic callback failure");
    const ioFailure = new Error("synthetic reader failure");
    const stream = new ReadableStream({
      pull(controller) {
        const i = pulls++;
        if (i === failRead) throw ioFailure;
        if (i < chunks.length) controller.enqueue(chunks[i]);
        else controller.close();
      },
      cancel(why) {
        cancelled = err(why);
        byReason = why === callbackFailure;
      },
    }, { highWaterMark: 0 });
    try {
      await fn(stream, (message) => {
        seen.push(message);
        if (callCount++ === failCall) throw callbackFailure;
      }, limit);
    } catch (error) {
      caught = err(error);
    }
    return { seen, cancelled, caught, pulls, byReason, locked: stream.locked };
  }

  let count = 0, fail = 0, withMessages = 0, cancels = 0;
  async function check(testCase) {
    const [old, now] = await Promise.all([
      execute(testCase, baseline), execute(testCase, candidate),
    ]);
    assert.deepEqual(now, old, testCase.type + ":" +
      JSON.stringify([testCase.limit, testCase.failRead, testCase.failCall]));
    assert.equal(now.locked, false);
    count++;
    if (now.caught) fail++;
    if (now.seen.length) withMessages++;
    if (now.cancelled) cancels++;
  }
  const rows = [
    "", "\n", "\r\n", "data: hi", "data: hi\n", "data: hi\n\n",
    ": ignored\r\n\r\n", "unknown: 🪶\n\n",
    "id: x\ndata: ✓\n\nid: y\0z\nevent:\ndata:\n\n",
    "\uFEFFid: x\nevent: hi\ndata: 星🌙\ndata: e\u0301\r\n\r\n",
    "data: x\r\n\r\n", "id: 1\ndata: first\n\n: large comment\r\ndata: other",
    "event\ndata:\n :foo\n\r\n\ndata\n\n", "data: 𐀀\nevent: other\r\n\r\n",
    "\uFEFF\uFEFFid: k\ndata: x\r\r\n\n",
    "data: ok\n\ndata: xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx\n\n",
    "data: ok\n\ndata: pending",
  ];
  for (const [index, source] of rows.entries()) {
    const bytes = encoder.encode(source);
    for (let i = 0; i <= bytes.length; i++) {
      const chunks = [bytes.subarray(0, i), new Uint8Array(0), bytes.subarray(i)];
      for (const limit of [-1, 0, 1, 7, 8, 16, 32, Infinity, NaN]) {
        await check(describe("every-split/" + index, chunks, limit));
      }
    }
  }
  const invalids = [[0x80], [0xc0, 0xaf], [0xf0, 0x9f], [0xe2, 0x28, 0xa1], [0xef, 0xbb]];
  for (const bad of invalids) {
    const normal = encoder.encode("data: good\n\ndata: pending ");
    const input = new Uint8Array([...normal, ...bad]);
    for (let i = 0; i <= input.length; i++) {
      await check(describe("malformed-byte", [input.subarray(0, i), input.subarray(i)], 200));
    }
  }

  let seed = 0x1C0FFEEE;
  const rand = (n) => (seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0) % n;
  const fields = ["data: ", "event:", "id:", ":", "junk:", "retry: ", "", "data", "data:\0"];
  const endings = ["\r\n", "\r", "\n", "\n\n", "\n\r\n", ""];
  const chars = ["a", " ", "星", "🌛", "e\u0301", "\uFEFF", "\r", "\0", ":", "\u0080", "\u07ff", "\u0800"];
  for (let i = 0; i < 6000; i++) {
    let text = rand(5) === 0 ? "\uFEFF" : "";
    for (let k = 1 + rand(13); k; k--) {
      text += fields[rand(fields.length)];
      for (let n = rand(13); n; n--) text += chars[rand(chars.length)];
      text += endings[rand(endings.length)];
    }
    const bytes = encoder.encode(text);
    if (bytes.length && rand(10) === 0) {
      bytes[rand(bytes.length)] = [0xff, 0x80, 0xf5][rand(3)];
    }
    const chunks = [];
    for (let at = 0; at < bytes.length;) {
      const len = 1 + rand(20);
      chunks.push(bytes.subarray(at, at + len));
      at += len;
      if (rand(9) === 0) chunks.push(new Uint8Array(0));
    }
    const cap = [0, 1, 2, 5, 8, 15, 17, 30, 64, 1000][rand(10)];
    const failRead = rand(20) === 0 ? rand(chunks.length + 1) : -1;
    const failCall = rand(20) === 0 ? rand(2) : -1;
    await check(describe("seeded/" + i, chunks, cap, failRead, failCall));
  }

  await Promise.all(Array.from({ length: 64 }, (_, i) => check(describe(
    "concurrent/" + i, split(encoder.encode("id: " + i + "\ndata: " + "漢🌠".repeat(256) + "\n\n"), 7 + i % 5),
    i % 3 ? 2048 : 64, i % 7 === 0 ? 5 : -1, i % 13 === 0 ? 0 : -1,
  ))));
  console.log(JSON.stringify({
    equivalentCases: count, expectedErrors: fail, casesDeliveringMessages: withMessages,
    casesSourceCancelWasCalled: cancels, concurrentCases: 64,
    compared: ["messages and order", "error constructor and message", "source pulls",
      "cancellation reason/identity", "reader lock release"],
    seed: "0x1C0FFEEE",
  }));
}

async function benchmark() {
  function frame(payload) {
    return "id: 1\nevent: agent_browser.frame\ndata: " +
      JSON.stringify({ frame_sequence: 1, data: payload }) + "\n\n";
  }
  function runFrames(n) {
    return Array.from({ length: n }, (_, i) => "id: cursor-" + i + "\nevent: run.event\ndata: " +
      JSON.stringify({ sequence: i, summary: "校验 done 🔎", progress: i % 100 }) + "\n\n").join("");
  }
  const long = "zA7/".repeat(65536), cjk = "雨🌌".repeat(16384), small = runFrames(512);
  const cases = [
    ["256k/ascii/256", frame(long), 256, 1],
    ["256k/ascii/1024", frame(long), 1024, 4],
    ["256k/ascii/4096", frame(long), 4096, 10],
    ["256k/ascii/16384", frame(long), 16384, 25],
    ["256k/ascii/one", frame(long), Infinity, 35],
    ["112k/cjk/256", frame(cjk), 256, 3],
    ["512short/4096", small, 4096, 12],
    ["512short/64", small, 64, 8],
  ];
  const scale = Number(process.env.BENCH_SCALE ?? 1);
  assert.ok(Number.isSafeInteger(scale) && scale > 0, "BENCH_SCALE must be a positive integer");
  const match = process.env.BENCH_MATCH ? new RegExp(process.env.BENCH_MATCH) : null;
  const median = (values) => values.slice().sort((a, b) => a - b)[values.length >> 1];
  for (const [label, source, chunkSize, baseRep] of cases) {
    if (match && !match.test(label)) continue;
    // No frame/transport is opened: both parsers receive the same bytes.
    const rep = baseRep * scale;
    const bytes = encoder.encode(source);
    const chunks = Number.isFinite(chunkSize) ? split(bytes, chunkSize) : [bytes];
    async function call(fn) {
      let count = 0, chars = 0;
      await fn(byteStream(chunks), (message) => {
        count++;
        chars += message.data.length;
      });
      return { count, chars };
    }
    const ref = await call(baseline);
    const results = {};
    const variants = { baseline, candidate };
    for (const [name, fn] of Object.entries(variants)) {
      // Count actual temporary encoded Uint8Arrays in an untimed pass. This
      // excludes fixture generation and is not a total heap/RSS measurement.
      const old = TextEncoder.prototype.encode;
      let encodedBytes = 0, encodeCalls = 0;
      TextEncoder.prototype.encode = function (...args) {
        const value = Reflect.apply(old, this, args);
        encodedBytes += value.byteLength;
        encodeCalls++;
        return value;
      };
      try {
        assert.deepEqual(await call(fn), ref);
      } finally {
        TextEncoder.prototype.encode = old;
      }
      results[name] = { encodedBytes, encodeCalls, cpu: [], elapsed: [] };
      for (let i = 0; i < 2; i++) await call(fn);
    }
    for (let round = 0; round < 7; round++) {
      for (const name of round % 2 ? ["candidate", "baseline"] : ["baseline", "candidate"]) {
        const fn = variants[name];
        global.gc?.();
        const start = performance.now(), cpu = process.cpuUsage();
        for (let j = 0; j < rep; j++) assert.deepEqual(await call(fn), ref);
        const used = process.cpuUsage(cpu);
        results[name].elapsed.push((performance.now() - start) / rep);
        results[name].cpu.push((used.user + used.system) / 1000 / rep);
      }
    }
    for (const result of Object.values(results)) {
      result.cpuMedianMs = median(result.cpu);
      result.elapsedMedianMs = median(result.elapsed);
    }
    console.log(JSON.stringify({ label, bytes: bytes.length, readChunks: chunks.length,
      rep, rounds: 7, ...ref, results }));
  }
}

const mode = process.argv[2];
if (mode === "--bench") await benchmark();
else if (mode === "--check") await differential();
else throw new Error("Specify --bench or --check");
