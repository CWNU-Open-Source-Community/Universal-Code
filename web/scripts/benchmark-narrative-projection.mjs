#!/usr/bin/env node
// Compare the V2 durable and streaming projections in two local checkouts.
// Requires Node >=24. No dependency installation, Git commands, or network.
// Usage: node web/scripts/benchmark-narrative-projection.mjs <baseline-root> <candidate-root>
// Pass only trusted local repository checkouts. This imports their source.
import assert from "node:assert/strict";
import { realpathSync } from "node:fs";
import { registerHooks } from "node:module";
import { resolve } from "node:path";
import { performance } from "node:perf_hooks";
import { pathToFileURL } from "node:url";

const [baselineArg, candidateArg, ...extra] = process.argv.slice(2);
if (!baselineArg || !candidateArg || extra.length) {
  console.error("Usage: node web/scripts/benchmark-narrative-projection.mjs <baseline-root> <candidate-root>");
  process.exit(2);
}
const roots = [baselineArg, candidateArg].map((root) => realpathSync(root));
assert.notEqual(roots[0], roots[1], "Use two separate local checkouts");
const prefixes = roots.map((root) => pathToFileURL(resolve(root, "web/src") + "/").href);
const hook = registerHooks({
  resolve(specifier, context, nextResolve) {
    // Match Vite's extensionless relative TypeScript imports for these sources.
    const localSource = prefixes.some((prefix) => context.parentURL?.startsWith(prefix));
    return nextResolve(localSource && /^\.{1,2}\//.test(specifier) && !specifier.endsWith(".ts")
      ? specifier + ".ts" : specifier, context);
  },
});
let implementations;
try {
  implementations = await Promise.all(roots.map((root) =>
    import(pathToFileURL(resolve(root, "web/src/v2/projection/narrative.ts")).href)));
} finally {
  hook.deregister();
}

const createdAt = "2026-08-29T00:00:00.000Z";
function transcript(length, userEvery, final, repeatedText) {
  return Array.from({ length }, (_, i) => ({
    version: "thread_transcript.v1",
    id: `row-${i}`,
    canonical_id: `canonical-${i}`,
    run_id: "r",
    run_ordinal: 1,
    sequence: i + 1,
    activity_type: "message",
    stage: "result",
    kind: "model_update",
    source: "model",
    title: "Update",
    detail: repeatedText ? "Repeated supervisor closing" : `Step ${i}`,
    verifiable: true,
    instruction_authorized: false,
    provisional: false,
    durable: true,
    created_at: createdAt,
    ...(userEvery && i % userEvery === 0
      ? { kind: "operator_input", source: "operator", status: "committed" } : {}),
    task: final ? {
      id: "T", input_message_id: "ask0", state: "completed",
      final_message_id: `row-${length - 1}`,
    } : undefined,
  }));
}

const scenarios = [
  ["empty", 0, 0, 40],
  ["short", 8, 0, 40],
  ["one_page", 100, 0, 10],
  ["four_pages", 400, 0, 4],
  ["long", 2048, 0, 1],
  ["long_stress", 4096, 0, 1],
  ["mixed_3_assistant", 2048, 4, 1],
  ["alternating", 2048, 2, 1],
  ["no_task", 2048, 0, 1, false],
  ["repeat_text", 2048, 0, 1, true, true],
];
const median = (values) => [...values].sort((a, b) => a - b)[Math.floor(values.length / 2)];
let checksum = 0;
console.log(JSON.stringify({ node: process.version, batches: 11, units: "ms per projection" }));
for (const [label, count, userEvery, repeats, final = true, repeatedText = false] of scenarios) {
  const data = transcript(count, userEvery, final, repeatedText);
  const [before, after] = implementations.map((module) => module.prepareThreadNarrative(data));
  assert.deepStrictEqual(after.entries, before.entries, label);
  assert.deepStrictEqual(after.context, before.context, label);
  assert.equal(after.latest, before.latest, label);
  function run(index) {
    const start = performance.now();
    for (let n = 0; n < repeats; n++) {
      const result = implementations[index].prepareThreadNarrative(data);
      checksum += result.entries.length + result.context.identities.size +
        (result.entries[0]?.messageIDs?.length ?? 0);
    }
    return (performance.now() - start) / repeats;
  }
  compare({ label, count, userEvery, repeats }, run);
}

// Prepare once per stream, outside the timed loop. Each batch includes its
// first update, which must establish the ordering relative to the follow-up.
for (const [label, followUp, frames] of [
  ["stream_append", false, 16],
  ["stream_before_follow_up_once", true, 1],
  ["stream_before_follow_up", true, 16],
]) {
  const data = transcript(1000, 2, false, false);
  if (followUp) data.push({ ...data[0], id: "later", canonical_id: "later",
    sequence: 1001, detail: "Follow-up", created_at: "2026-08-29T00:00:02Z" });
  const updates = Array.from({ length: frames }, (_, i) => ({
    runId: "r", status: "live",
    snapshot: {
      call: { run_id: "r", attempt_id: "a", model_attempt: 1, tool_round: 0, started_at: "2026-08-29T00:00:01Z" },
      items: [], text: "Streaming " + "x".repeat(i + 1), message_complete: false,
    },
  }));
  const prepared = implementations.map((module) => module.prepareThreadNarrative(data));
  for (const update of updates) {
    const [before, after] = implementations.map((module, i) => module.projectLiveThreadNarrative(prepared[i], update));
    assert.deepStrictEqual(after, before, label);
    assert.equal(after.at(followUp ? -2 : -1).text, update.snapshot.text);
    if (followUp) assert.equal(after.at(-1).id, "later");
  }
  compare({ label, count: data.length, frames }, (index) => {
    const module = implementations[index];
    const history = module.prepareThreadNarrative(data);
    const start = performance.now();
    for (const update of updates) {
      const result = module.projectLiveThreadNarrative(history, update);
      checksum += result.length + result.at(followUp ? -2 : -1).text.length;
    }
    return (performance.now() - start) / frames;
  });
}

function compare(metadata, run) {
  const timings = [[], []];
  for (let warmup = 0; warmup < 3; warmup++) {
    run(1);
    run(0);
  }
  for (let batch = 0; batch < 11; batch++) {
    const first = batch % 2;
    timings[first].push(run(first));
    timings[1 - first].push(run(1 - first));
  }
  const [baseline, candidate] = timings;
  console.log(JSON.stringify({
    ...metadata,
    baseline_ms: median(baseline), candidate_ms: median(candidate),
    paired_ratio: median(candidate.map((time, i) => time / baseline[i])),
    wins: candidate.filter((time, i) => time < baseline[i]).length,
    baseline, candidate,
  }));
}
console.log(JSON.stringify({ checksum }));
