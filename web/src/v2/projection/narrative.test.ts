import type { PublicModelStreamSnapshot, ThreadTranscriptItemView } from "../../api/types";
import { mergePendingNarrative, prepareThreadNarrative, projectLiveThreadNarrative, projectThreadNarrative, type NarrativeEntry, type ThreadTranscriptActivityItem } from "./narrative";
import { peerMessageFixture } from "../../test/thread-peer-message";
import { fullPermissionNotReadyMessage } from "../../lib/local-ui-message";

function item(overrides: Partial<ThreadTranscriptActivityItem>): ThreadTranscriptActivityItem {
  return {
    version: "thread_transcript.v1",
    id: "item-1",
    canonical_id: "canonical-1",
    run_id: "run-1",
    run_ordinal: 1,
    sequence: 1,
    activity_type: "message",
    stage: "result",
    kind: "model_update",
    source: "model",
    title: "更新",
    detail: "我会先检查相关实现。",
    verifiable: true,
    instruction_authorized: false,
    provisional: false,
    durable: true,
    created_at: "2026-08-29T00:00:00Z",
    ...overrides,
  };
}

it("keeps the fixed Full permission recovery notice localized in the actual narrative", () => {
  const transcript = [item({ source: "harness", kind: "harness_status", stage: "blocked", status: "failed", title: "Full 权限尚未就绪", detail: fullPermissionNotReadyMessage, source_ref: "full-input" })];
  expect(projectThreadNarrative(transcript).find((entry) => entry.kind === "notice")).toMatchObject({ text: fullPermissionNotReadyMessage });
  expect(projectThreadNarrative(transcript, undefined, (_zh, en) => en).find((entry) => entry.kind === "notice")).toMatchObject({ text: expect.stringContaining("Reconfirm Full in the chat permissions") });
});

it("projects a durable trusted turn limit exactly once and leaves ordinary waiting hidden", () => {
  const waiting = item({ id: "turn-limit", canonical_id: "turn-limit", source: "harness", kind: "harness_status",
    activity_type: "checkpoint", stage: "result", status: "turn_limit_reached", title: "Generic event title", detail: undefined });
  const ordinary = item({ ...waiting, id: "ordinary", status: "waiting", title: "达到轮数上限，等待继续" });
  const forged = item({ ...waiting, id: "forged", source: "model", verifiable: false });
  const unverified = item({ ...waiting, id: "unverified", durable: false, provisional: true });
  const rows = [waiting, waiting, ordinary, forged, unverified];
  const zh = projectThreadNarrative(rows).filter((entry) => entry.kind === "notice");
  expect(zh).toEqual([expect.objectContaining({ id: "turn-limit", tone: "neutral", text: "达到轮数上限，等待继续" })]);
  const en = projectThreadNarrative(rows, undefined, (_zh, en) => en).filter((entry) => entry.kind === "notice");
  expect(en).toEqual([expect.objectContaining({ text: "Turn limit reached; waiting to continue" })]);
});

function snapshot(overrides: Partial<PublicModelStreamSnapshot> = {}): PublicModelStreamSnapshot {
  return {
    version: "public_model_stream.v1",
    call: {
      attempt_id: "attempt-1", cancel_requested: false, max_attempts: 3,
      model: "model-1", model_attempt: 1, protocol_repair: 0, provider: "provider-1",
      run_id: "run-1", session_id: "session-1", started_at: "2026-08-29T00:00:01Z",
      stream_bytes: 12, stream_chunks: 2, tool_round: 0, transport_attempt: 1,
    },
    content_kind: "tool_commentary", event_sequence: 2, items: [],
    message_complete: false, provisional: true, revision: 2,
    text: "我先检查相关实现。", updated_at: "2026-08-29T00:00:02Z",
    ...overrides,
  };
}

it("keeps an existing stream before an input sent later as the same stream grows", () => {
  const transcript = [
    item({ id: "earlier", canonical_id: "earlier", detail: "Earlier task record", created_at: "2026-11-12T10:25:00Z" }),
    item({ id: "follow-up", canonical_id: "follow-up", source: "operator", kind: "operator_input",
      detail: "Next request", status: "committed", created_at: "2026-11-12T10:26:43.129Z", sequence: 2 }),
  ];
  const prepared = prepareThreadNarrative(transcript);
  for (const updatedAt of ["2026-11-12T10:26:42Z", "2026-11-12T10:27:19Z"]) {
    const current = snapshot({ text: "Work already in progress", updated_at: updatedAt });
    current.call.started_at = "2026-11-12T10:26:40Z";
    const entries = projectLiveThreadNarrative(prepared, { runId: "run-1", snapshot: current, status: "live" });
    expect(entries.map((entry) => entry.kind === "assistant" || entry.kind === "user" ? entry.text : entry.kind))
      .toEqual(["Earlier task record", "Work already in progress", "Next request"]);
  }
});

it("updates an earlier stream without rereading history or rejoining the replies it split", () => {
  const rows = [
    item({ id: "first", canonical_id: "first", detail: "Earlier reply" }),
    item({ id: "later", canonical_id: "later", detail: "Newer reply", sequence: 3, created_at: "2026-08-29T00:00:03Z" }),
  ];
  let reads = 0;
  Object.defineProperty(rows[0], "detail", { get: () => { reads++; return "Earlier reply"; } });
  const prepared = prepareThreadNarrative(rows);
  const live = (text: string) => ({ runId: "run-1", status: "live" as const, snapshot: snapshot({ text }) });
  expect(prepared.entries).toHaveLength(1);
  const initial = projectLiveThreadNarrative(prepared, live("First delta"));
  reads = 0;
  const updated = projectLiveThreadNarrative(prepared, live("  Second delta  "));
  expect(reads).toBe(0);
  expect(updated[0]).toBe(initial[0]);
  expect(updated[2]).toBe(initial[2]);
  expect(initial[1]).toMatchObject({ text: "First delta" });
  expect(updated).toEqual(projectThreadNarrative(rows, live("  Second delta  ")));
  for (const text of ["mock response", "Newer reply", "", "Reappearing reply"]) {
    expect(projectLiveThreadNarrative(prepared, live(text))).toEqual(projectThreadNarrative(rows, live(text)));
  }
  expect(prepared.entries).toEqual(projectThreadNarrative(rows));
});

it("keeps replays scoped to the history, language and exact call position", () => {
  const rows = [
    item({ id: "notice", source: "harness", kind: "harness_status", activity_type: "checkpoint",
      stage: "result", status: "turn_limit_reached", detail: undefined }),
    item({ id: "next", source: "operator", kind: "operator_input", sequence: 3, detail: "Follow-up",
      created_at: "2026-08-29T00:00:03Z" }),
  ];
  const live = { runId: "run-1", status: "live" as const, snapshot: snapshot() };
  const prepared = prepareThreadNarrative(rows);
  const initial = projectLiveThreadNarrative(prepared, live);
  prepared.t = (_zh, en) => en;
  const translated = projectLiveThreadNarrative(prepared, live);
  expect(translated).toEqual(projectThreadNarrative(rows, live, prepared.t));
  expect(translated[0]).not.toEqual(initial[0]);
  const earlier = { ...live, snapshot: snapshot({ call: { ...live.snapshot.call, started_at: "2026-08-28T23:59:59Z" } }) };
  expect(projectLiveThreadNarrative(prepared, earlier)).toEqual(projectThreadNarrative(rows, earlier, prepared.t));
  const changed = [rows[0], { ...rows[1], detail: "Edited follow-up" }];
  expect(projectLiveThreadNarrative(prepareThreadNarrative(changed), live)).toEqual(projectThreadNarrative(changed, live));
});

it("inserts pending inputs before same-time work while retaining saved row order and identities", () => {
  const createdAt = "2026-11-12T10:26:43.129Z";
  const saved = projectThreadNarrative([
    item({ id: "progress", canonical_id: "progress", detail: "New task progress", created_at: createdAt }),
    item({ id: "read", canonical_id: "read", source: "harness", kind: "tool_call", activity_type: "read",
      tool_name: "workspace_read", sequence: 2, created_at: createdAt }),
  ]);
  const pending: NarrativeEntry = { id: "pending-1", kind: "user", text: "Main input", createdAt, provisional: true };
  const merged = mergePendingNarrative(saved, [pending, { ...pending, id: "pending-2", text: "Next input" }]);
  expect(merged.map((entry) => entry.id)).toEqual(["pending-1", "pending-2", ...saved.map((entry) => entry.id)]);
  expect(merged[2]).toBe(saved[0]);
  expect(merged[3]).toBe(saved[1]);
  expect(mergePendingNarrative(saved, [])).toBe(saved);
});

it("groups saved and live workspace image observations as reads with a localized title", () => {
  const durable = projectThreadNarrative([item({ source: "harness", kind: "tool_call",
    activity_type: "read", tool_name: "workspace_view_image", title: "工具执行已完成" })]);
  expect(durable[0]).toMatchObject({ kind: "activity", activity: "read", items: [{ title: "查看图片" }] });

  const live = projectThreadNarrative([], { runId: "run-1", status: "live", snapshot: snapshot({
    text: "", items: [{ id: "image-live", response_id: "image-response", type: "tool_call",
      status: "receiving_arguments", tool_name: "workspace_view_image", provisional: true, durable: false }],
  }) });
  expect(live[0]).toMatchObject({ kind: "activity", activity: "read", items: [{ title: "查看图片", provisional: true }] });
});

it("branches only from saved, delivered user inputs", () => {
  for (const status of ["committed", "pending", "cancelled"]) {
    const entries = projectThreadNarrative([item({ id: "user-event", source: "operator", kind: "operator_input", status,
      detail: "User request", instruction_authorized: true })]);
    expect(entries[0]).toMatchObject({ kind: "user", branchSourceID: status === "committed" ? "user-event" : undefined });
  }
});

it("keeps imported replies branchable without requesting edits from their new run", () => {
  const entries = projectThreadNarrative([item({ id: "copied-reply", source_ref: "branch-assistant:original-reply" })]);
  expect(entries[0]).toMatchObject({ kind: "assistant", branchSourceID: "copied-reply", changeSourceID: undefined });
});

describe("projectThreadNarrative", () => {
  it("shows the assistant's question and failed requests without repeating a successful ask_user receipt", () => {
    const call = { kind: "tool_call", source: "harness", activity_type: "execute", tool_name: "ask_user" } as const;
    const transcript = [
      item({ ...call, id: "pending", stage: "arguments_ready", status: "pending" }),
      item({ ...call, id: "running", sequence: 2, stage: "running", status: "running" }),
      item({ ...call, sequence: 3, status: "completed" }),
      item({ id: "question", canonical_id: "question", sequence: 4, detail: "请选择交付格式。" }),
      item({ ...call, id: "failed", canonical_id: "failed", sequence: 5, stage: "blocked", status: "failed" }),
    ];
    const live = { runId: "run-1", status: "live" as const, snapshot: snapshot({ text: "", items: [{
      id: "next-question", response_id: "resp", type: "tool_call", status: "in_progress", tool_name: "ask_user",
      provisional: true, durable: false,
    }] }) };
    const expected = [
      expect.objectContaining({ kind: "assistant", text: "请选择交付格式。" }),
      expect.objectContaining({ kind: "activity", title: "发起提问", status: "failed" }),
    ];
    expect(projectThreadNarrative(transcript, live)).toEqual(expected);
    expect(projectLiveThreadNarrative(prepareThreadNarrative(transcript), live)).toEqual(expected);
  });

  it("preserves distinct tool names when no specialized title or command summary exists", () => {
    const projected = projectThreadNarrative(["thread_list", "thread_send_message"].map((name, index) => item({
      id: name, canonical_id: name, sequence: index + 1, tool_name: name,
      source: "harness", kind: "tool_call", activity_type: "execute",
      title: "工具执行已完成", detail: name, status: "completed", detail_available: false,
    })));
    expect(projected).toEqual([expect.objectContaining({ kind: "activity", count: 2, items: [
      expect.objectContaining({ title: "thread_list", detailAvailable: false }),
      expect.objectContaining({ title: "thread_send_message", detailAvailable: false }),
    ] })]);
  });

  it("keeps cross-chat messages separate from user input and assistant replies", () => {
    const message = peerMessageFixture();
    const entries = projectThreadNarrative([item({ source: "peer", kind: "peer_message", peer_message: message })]);
    expect(entries).toEqual([{ id: "item-1", kind: "peer", message, text: message.content,
      createdAt: "2026-08-29T00:00:00Z", provisional: false }]);
  });
  it("does not treat delivery receipts as branchable model replies", () => {
    const projected = projectThreadNarrative([item({ id: "delivery-receipt", source: "harness", kind: "plan",
      activity_type: "delivery", title: "切片交付检查点已记录", detail: "", status: "completed" })]);
    expect(projected).toEqual([expect.objectContaining({ kind: "assistant", branchSourceID: undefined })]);
  });

  it("keeps the first maximum on ties and the native ordering of malformed pages", () => {
    const row = (id: string, created_at: string, run_ordinal = 1, sequence = 1) =>
      item({ id, canonical_id: id, source: "operator", kind: "operator_input", created_at, run_ordinal, sequence });
    const time = "2026-08-29T00:00:01.123900Z";
    const first = row("first", time, 2, 2);
    const tied = row("tied", "2026-08-29T00:00:01.123100Z", 2, 2);
    const earlier = row("earlier", "2026-08-29T00:00:00Z", 3);
    const invalid = row("invalid", "unknown");
    const ordered = [earlier, row("run", time, 1, 9), row("seq", time, 2), first, tied];
    const input = [first, ordered[1], tied, ordered[2], earlier];
    Object.freeze(input);
    const page = prepareThreadNarrative(input);
    expect(page.entries.map((entry) => entry.id)).toEqual(ordered.map((entry) => entry.id));
    expect(page.latest).toBe(first);

    const mixed = [120, 10, 140, null, 160, 50, null, 70, 200, 90, null].map((ms, index) =>
      row(String(index), ms === null ? "?" : new Date(1_770_000_000_000 + ms).toISOString(), 1, index + 1));
    // Array.sort treats a NaN comparison as equality, but valid rows can
    // still move. Compare with the pre-optimization sort on the same engine.
    const compare = (a: ThreadTranscriptActivityItem, b: ThreadTranscriptActivityItem) => {
      const dt = Date.parse(a.created_at) - Date.parse(b.created_at);
      return dt === 0 ? a.run_ordinal - b.run_ordinal || a.sequence - b.sequence : dt;
    };
    for (const rows of [mixed, [invalid, first, earlier], [earlier, invalid, first, tied], [first, invalid, earlier]]) {
      Object.freeze(rows);
      const prepared = prepareThreadNarrative(rows);
      expect(prepared.entries.map((entry) => entry.id)).toEqual([...rows].sort(compare).map((entry) => entry.id));
      expect(prepared.latest).toBe(rows.reduce((latest, next) => compare(latest, next) < 0 ? next : latest));
    }
  });

  it("keeps full and incremental text in the same order when an invalid live date follows unsorted messages", () => {
    const row = (id: string, ms: number | null) => Object.freeze(item({ id, canonical_id: id, detail: id,
      source: "operator", kind: "operator_input", created_at: ms === null ? "not-a-date" : new Date(ms).toISOString() }));
    const later = row("later", 20), earlier = row("earlier", 10), tied = row("tied", 20), invalid = row("invalid", null);
    for (const { rows, startedAt, labels } of [
      { rows: [later, earlier], startedAt: "not-a-date", labels: ["earlier", "later", "live"] },
      { rows: [later, earlier, tied, invalid], startedAt: "not-a-date", labels: ["earlier", "later", "tied", "invalid", "live"] },
      { rows: [later, earlier, tied, invalid], startedAt: new Date(30).toISOString(), labels: ["earlier", "later", "tied", "invalid", "live"] },
      { rows: [later, earlier, tied], startedAt: new Date(15).toISOString(), labels: ["earlier", "live", "later", "tied"] },
    ]) {
      Object.freeze(rows);
      const prepared = prepareThreadNarrative(rows);
      expect(prepared.latest).toBe(later);
      for (const text of ["first update", "second update"]) {
        const current = snapshot({ text });
        current.call.started_at = startedAt;
        const live = { runId: "run-1", status: "live" as const, snapshot: current };
        const full = projectThreadNarrative(rows, live);
        expect(full.map((entry) => entry.kind === "assistant" ? entry.text : entry.id))
          .toEqual(labels.map((id) => id === "live" ? text : id));
        expect(projectLiveThreadNarrative(prepared, live)).toEqual(full);
      }
    }
  });

  it("parses each timestamp at most once on ordered, disordered and malformed pages", () => {
    const rows = Array.from({ length: 64 }, (_, i) => item({ id: String(i), sequence: i + 1,
      created_at: new Date(1_750_000_000_000 + i).toISOString(), source: "operator", kind: "operator_input" }));
    const parse = vi.spyOn(Date, "parse");
    try {
      for (const page of [rows, [...rows.slice(32), ...rows.slice(0, 32)]]) {
        parse.mockClear();
        const prepared = prepareThreadNarrative(page);
        expect(parse.mock.calls.length).toBeLessThanOrEqual(rows.length);
        expect(prepared.latest).toBe(rows.at(-1));
        expect(prepared.entries.map((entry) => entry.id)).toEqual(rows.map((entry) => entry.id));
      }
      const malformed = [...rows.slice(32), ...rows.slice(0, 32), item({ id: "invalid", created_at: "not-a-date" })];
      parse.mockClear();
      expect(prepareThreadNarrative(malformed).latest).toBe(rows.at(-1));
      expect(parse.mock.calls.length).toBeLessThanOrEqual(malformed.length);
    } finally {
      parse.mockRestore();
    }
  });

  it("projects live output without rereading or rebuilding a thousand durable rows", () => {
    let historicalReads = 0;
    const transcript = Array.from({ length: 1_000 }, (_, index) => item({
      id: `history-${index}`, canonical_id: `history-${index}`, sequence: index + 1,
      source: index % 2 ? "model" : "operator", kind: index % 2 ? "model_update" : "operator_input",
      get detail() { historicalReads++; return `Historical message ${index}`; },
    }));
    // Instrument the actual input, not just the fixture's object spread.
    transcript.forEach((entry, index) => Object.defineProperty(entry, "detail", {
      get() { historicalReads++; return `Historical message ${index}`; },
    }));
    const prepared = prepareThreadNarrative(transcript);
    historicalReads = 0;
    for (let revision = 1; revision <= 20; revision++) {
      const output = projectLiveThreadNarrative(prepared, { runId: "run-1", status: "live",
        snapshot: snapshot({ text: `Streaming ${revision}`, revision }) });
      expect(output).toHaveLength(1_001);
      expect(output.slice(0, -1).every((entry, index) => entry === prepared.entries[index])).toBe(true);
      expect(output.at(-1)).toMatchObject({ text: `Streaming ${revision}`, provisional: true });
    }
    expect(historicalReads).toBe(0);
  });

  it("extends only the current activity group and retains the durable source references", () => {
    const transcript = [item({ id: "user", source: "operator", kind: "operator_input" }),
      item({ id: "read", canonical_id: "read", activity_type: "read", kind: "tool_call",
        source: "harness", tool_name: "workspace_read", activity_detail_ref: "exact-source",
        detail_available: true, sequence: 2 })];
    const prepared = prepareThreadNarrative(transcript);
    const before = JSON.stringify(prepared.entries);
    const live = { runId: "run-1", status: "live" as const, snapshot: snapshot({ text: "", items: [{
      id: "next-read", response_id: "response", type: "tool_call", status: "receiving_arguments",
      tool_name: "workspace_read", durable: false, provisional: true,
    }] }) };
    const output = projectLiveThreadNarrative(prepared, live);
    expect(output).toEqual(projectThreadNarrative(transcript, live));
    expect(output[0]).toBe(prepared.entries[0]);
    expect(output[1]).toMatchObject({ count: 2, items: [
      expect.objectContaining({ detailRef: "exact-source", detailAvailable: true }),
      expect.objectContaining({ provisional: true }),
    ] });
    expect(JSON.stringify(prepared.entries)).toBe(before);
    if (output[1]?.kind === "activity" && prepared.entries[1]?.kind === "activity") {
      expect(output[1].items[0]).toBe(prepared.entries[1].items[0]);
    }
  });

  it("keeps browser failures distinct from skills and code in both live and saved timelines", () => {
    const transcript = ["skill_read", "skill_read", "browser_navigate"].map((name, index) =>
      item({ id: String(index), canonical_id: String(index), sequence: index + 1, kind: "tool_call",
        activity_type: "execute", source: "harness", tool_name: name, detail: name,
        status: index === 2 ? "failed" : "completed" }));
    const live = { runId: "run-1", status: "live" as const, snapshot: snapshot({ text: "", items: [{
      id: "code", response_id: "response", type: "tool_call", status: "receiving_arguments",
      tool_name: "run_code", durable: false, provisional: true,
    }] }) };
    const output = projectLiveThreadNarrative(prepareThreadNarrative(transcript), live);
    expect(output).toEqual(projectThreadNarrative(transcript, live));
    expect(output).toMatchObject([
      { title: "读取技能说明", count: 2, detail: "" },
      { title: "打开网页", count: 1, status: "failed", detail: "" },
      { title: "运行代码", count: 1, provisional: true },
    ]);
    const saved = projectThreadNarrative([...transcript, item({ id: "code", canonical_id: "code", sequence: 4,
      activity_type: "execute", source: "harness", tool_name: "run_code", detail: "run_code",
      kind: "tool_call", status: "completed" })]);
    expect(saved).toMatchObject([{ count: 2 }, { status: "failed" }, { title: "运行代码", detail: "" }]);
  });

  it("keeps replay ordering and removes live duplicates after durable persistence", () => {
    const transcript = [item({ id: "user", source: "operator", kind: "operator_input" }),
      item({ id: "failed", source: "harness", kind: "harness_status", activity_type: "checkpoint",
        stage: "blocked", status: "failed", source_ref: "failure-origin", title: "执行失败",
        created_at: "2026-08-29T00:00:03Z", sequence: 3 })];
    const live = { runId: "run-1", status: "finalizing" as const, snapshot: snapshot() };
    const replay = projectLiveThreadNarrative(prepareThreadNarrative(transcript), live);
    expect(replay).toEqual(projectThreadNarrative(transcript, live));
    expect(replay.at(-1)).toMatchObject({ failureOrigin: { runId: "run-1", sourceRef: "failure-origin", eventSequence: 3 } });
    const durable = [...transcript, item({ id: "committed", sequence: 2, attempt_id: "attempt-1",
      model_attempt: 1, tool_round: 1, detail: live.snapshot.text, created_at: live.snapshot.updated_at })];
    const prepared = prepareThreadNarrative(durable);
    expect(projectLiveThreadNarrative(prepared, live)).toBe(prepared.entries);
    expect(projectLiveThreadNarrative(prepared, { ...live, runId: "different-run" })).toBe(prepared.entries);
  });

  it("labels historical recall as search and read without implying a tool rerun", () => {
    const projected = projectThreadNarrative([
      item({ id: "search-history", canonical_id: "search-history", kind: "tool_call", source: "harness",
        activity_type: "search", tool_name: "history_search", status: "completed", title: "工具执行已完成" }),
      item({ id: "read-history", canonical_id: "read-history", kind: "tool_call", source: "harness", sequence: 2,
        activity_type: "read", tool_name: "history_read", status: "completed", title: "工具执行已完成" }),
    ]);
    const encoded = JSON.stringify(projected);
    expect(encoded).toContain("搜索对话历史");
    expect(encoded).toContain("读取历史原文");
    expect(encoded).not.toContain('"activity":"execute"');
  });

  it("groups the observed Plan tool lifecycle without turning audit text into an assistant answer", () => {
    // Exact identity pattern from the isolated first-Plan transcript: the
    // business result has its own event ID, unlike the four stream-bound rows.
    const plan = { kind: "tool_call" as const, source: "harness" as const,
      activity_type: "delivery" as const, tool_name: "plan_delivery_propose",
      canonical_id: "item_3b4dcc0d070a952d5350d607",
      durable_call_id: "toolu_82e499fbfbb029655496ec36" };
    const projected = projectThreadNarrative([
      item({ ...plan, id: "arguments", sequence: 27, stage: "arguments_ready", status: "pending", title: "工具参数已就绪", detail: undefined }),
      item({ ...plan, id: "started", sequence: 28, stage: "running", status: "running", title: "工具执行已开始", detail: "生成交付计划" }),
      item({ ...plan, id: "business-result", canonical_id: "business-result", durable_call_id: undefined,
        sequence: 32, stage: "result", status: "completed", title: "工具操作完成", detail: "生成交付计划" }),
      item({ ...plan, id: "completed", sequence: 33, stage: "result", status: "completed", title: "工具执行已完成", detail: "生成交付计划" }),
      item({ ...plan, id: "recorded", sequence: 34, stage: "result", status: "completed", title: "工具结果已记录", detail: "生成交付计划" }),
      item({ id: "answer", canonical_id: "answer", sequence: 40, detail: "已规划，等待你确认后执行。" }),
    ]);
    expect(projected).toEqual([
      expect.objectContaining({ kind: "activity", activity: "plan", count: 2, status: "completed",
        items: [expect.objectContaining({ title: "生成交付计划", status: "completed" }),
          expect.objectContaining({ title: "规划结果记录", status: "completed" })] }),
      expect.objectContaining({ kind: "assistant", text: "已规划，等待你确认后执行。" }),
    ]);
  });

  it("keeps Plan failures, real model text and separate Run identities", () => {
    const plan = { kind: "tool_call" as const, source: "harness" as const,
      activity_type: "delivery" as const, tool_name: "plan_delivery_propose", canonical_id: "same-call",
      durable_call_id: "durable-plan-call" };
    const projected = projectThreadNarrative([
      item({ ...plan, id: "started", sequence: 1, stage: "running", status: "running" }),
      item({ ...plan, id: "failed", sequence: 2, stage: "blocked", status: "failed", detail: "计划参数不符合当前接口" }),
      item({ id: "answer", canonical_id: "answer", sequence: 3, detail: "工具参数已就绪；生成交付计划是下一步。" }),
      item({ ...plan, id: "next-run", sequence: 4, run_id: "run-2", run_ordinal: 2, stage: "result", status: "completed" }),
    ]);
    expect(projected).toEqual([
      expect.objectContaining({ kind: "activity", activity: "plan", runId: "run-1", count: 1, status: "failed",
        items: [expect.objectContaining({ detail: "计划参数不符合当前接口", status: "failed" })] }),
      expect.objectContaining({ kind: "assistant", text: "工具参数已就绪；生成交付计划是下一步。" }),
      expect.objectContaining({ kind: "activity", activity: "plan", runId: "run-2", count: 1 }),
    ]);
    const live = projectThreadNarrative([], { runId: "run-1", status: "live", snapshot: snapshot({ text: "",
      items: [{ id: "live-plan", response_id: "response-1", type: "tool_call", status: "ready_for_validation",
        tool_name: "plan_delivery_propose", durable: false, provisional: true }] }) });
    expect(live).toEqual([expect.objectContaining({ kind: "activity", activity: "plan", provisional: true, title: "生成交付计划" })]);
  });

  it("projects a pure image without inventing user text from the queue status title", () => {
    const images = [{ id: "image-pure", workspace_id: "workspace-pure", sha256: "a".repeat(64),
      mime_type: "image/png" as const, byte_size: 120, width: 80, height: 80, name: "截图.png" }];
    const projected = projectThreadNarrative([item({ source: "operator", kind: "operator_input",
      title: "用户消息", detail: undefined, images })]);
    expect(projected).toEqual([expect.objectContaining({ kind: "user", text: "", images })]);
  });

  it("retains uploaded file metadata for pure and mixed messages without inventing queue text", () => {
    const attachment = { id: "file-original", workspace_id: "workspace-files", sha256: "b".repeat(64),
      mime_type: "application/pdf", byte_size: 300, name: "说明.pdf", readability: "stored_only" as const,
      text_bytes: 0, redacted: false, reason: "未解析此格式" };
    const image = { id: "image-original", workspace_id: "workspace-files", sha256: "c".repeat(64),
      mime_type: "image/png" as const, byte_size: 120, width: 80, height: 80, name: "截图.png" };
    const projected = projectThreadNarrative([
      item({ id: "pure-file", source: "operator", kind: "operator_input", title: "用户消息已排队",
        detail: "", attachments: [attachment] }),
      item({ id: "mixed", sequence: 2, source: "operator", kind: "operator_input", title: "用户消息",
        detail: "按附件要求检查", attachments: [attachment], images: [image] }),
    ]);
    expect(projected).toEqual([
      expect.objectContaining({ id: "pure-file", kind: "user", text: "", attachments: [attachment] }),
      expect.objectContaining({ id: "mixed", kind: "user", text: "按附件要求检查", attachments: [attachment], images: [image] }),
    ]);
    expect(projected[0]).not.toHaveProperty("instruction_authorized", true);
  });
  it("hides empty artifact-storage delivery placeholders while preserving tool facts and actual messages", () => {
    // Exact public shape captured from workspace_change's tool_output artifact.
    // The artifact.created audit record is not a project delivery assertion.
    const placeholder = item({ id: "evt-20260910072057-8803f1406cc2",
      canonical_id: "evt-20260910072057-8803f1406cc2", run_id: "run-20260910064350-a4f973a7ede3",
      run_ordinal: 2, sequence: 357, activity_type: "delivery", stage: "result", kind: "plan",
      source: "harness", title: "交付物已记录", status: "completed", detail: undefined,
      verifiable: true, instruction_authorized: false, provisional: false, durable: true,
      created_at: "2026-09-10T07:20:57.8759082Z" });
    const transcript = [
      item({ id: "list", canonical_id: "list", sequence: 1, source: "harness", kind: "tool_call", activity_type: "search",
        tool_name: "workspace_list", detail: "当前项目为空", status: "completed" }),
      { ...placeholder, id: "stored-list-output", sequence: 2 },
      item({ id: "failed", canonical_id: "failed", sequence: 3, source: "harness", kind: "tool_call", activity_type: "read",
        tool_name: "workspace_read", detail: "读取失败", status: "failed" }),
      { ...placeholder, id: "stored-failed-output", sequence: 4 },
      item({ id: "proposal", canonical_id: "proposal", sequence: 5, source: "harness", kind: "file_change", activity_type: "edit",
        status: "proposed", detail: "package.json，尚未应用" }),
      placeholder,
    ];
    const before = JSON.stringify(transcript);
    const projected = projectThreadNarrative(transcript);
    expect(projected).toHaveLength(3);
    expect(projected.every((entry) => entry.kind === "activity")).toBe(true);
    expect(projected).toEqual(expect.arrayContaining([
      expect.objectContaining({ detail: "读取失败", status: "failed" }),
      expect.objectContaining({ title: "已提出修改，等待审阅", status: "proposed" }),
    ]));
    expect(JSON.stringify(projected)).not.toContain("交付物已记录");
    expect(JSON.stringify(transcript)).toBe(before);

    const substantive = projectThreadNarrative([
      { ...placeholder, id: "model-answer", source: "model", kind: "model_update", sequence: 1 } as ThreadTranscriptActivityItem,
      { ...placeholder, id: "actual-detail", sequence: 2, detail: "具体交付记录可供审阅" },
      { ...placeholder, id: "checkpoint", sequence: 3, title: "切片交付检查点已记录" },
    ]);
    expect(JSON.stringify(substantive)).toContain("交付物已记录");
    expect(JSON.stringify(substantive)).toContain("具体交付记录可供审阅");
    expect(JSON.stringify(substantive)).toContain("切片交付检查点已记录");
  });

  it("preserves cancellation on a durable user message instead of displaying it as accepted", () => {
    const projected = projectThreadNarrative([item({ source: "operator", kind: "operator_input",
      status: "cancelled", detail: "Cancelled follow-up", instruction_authorized: false })]);
    expect(projected).toEqual([expect.objectContaining({ kind: "user", text: "Cancelled follow-up", status: "cancelled" })]);
  });

  it("hides Run boundaries and groups tool activity", () => {
    const projected = projectThreadNarrative([
      item({ id: "boundary", sequence: 0, source: "harness", kind: "harness_status",
        title: "Run boundary", detail: "successor" }),
      item({ id: "search-1", canonical_id: "search-call-1", sequence: 2,
        source: "harness", kind: "tool_call",
        activity_type: "search", title: "搜索 RunSupervisor", detail: "3 个结果",
        activity_detail_ref: "detail-search-1", detail_available: true }),
      item({ id: "search-2", canonical_id: "search-call-2", sequence: 3,
        source: "harness", kind: "tool_call",
        activity_type: "search", title: "搜索 execute", detail: "2 个结果" }),
    ]);
    expect(projected).toHaveLength(1);
    expect(projected[0]).toMatchObject({ kind: "activity", activity: "search", count: 2,
      items: [expect.objectContaining({ detailRef: "detail-search-1", detailAvailable: true }),
        expect.objectContaining({ detailAvailable: false })] });
  });

  it("keeps the user story while omitting benign Harness chatter", () => {
    const projected = projectThreadNarrative([
      item({ id: "user", source: "operator", kind: "operator_input",
        detail: "为什么阻塞了？" }),
      item({ id: "model", sequence: 2, detail: "问题出在执行循环。" }),
      item({ id: "checkpoint", sequence: 3, source: "harness", kind: "harness_status",
        activity_type: "checkpoint", status: "checkpointed", title: "检查点", detail: "已记录" }),
    ]);
    expect(projected.map((entry) => entry.kind)).toEqual(["user", "assistant"]);
  });

  it("collapses identical durable answers across a synthetic continuation", () => {
    const projected = projectThreadNarrative([
      item({ id: "user", source: "operator", kind: "operator_input",
        detail: "只回复：流式链路已连通" }),
      item({ id: "answer-1", sequence: 2, detail: "流式链路已连通" }),
      item({ id: "synthetic", sequence: 3, source: "operator", kind: "operator_input",
        detail: "Continue mission at turn 2 using only the structured tools offered by Go when needed: 只回复：流式链路已连通" }),
      item({ id: "answer-2", sequence: 4, detail: "流式链路已连通" }),
    ]);

    expect(projected).toEqual([
      expect.objectContaining({ kind: "user", text: "只回复：流式链路已连通" }),
      expect.objectContaining({ kind: "assistant", text: "流式链路已连通", branchSourceID: "answer-2" }),
    ]);
  });

  it("omits synthetic continuation and all internal turn state while keeping real input and blockers", () => {
    const projected = projectThreadNarrative([
      item({ id: "initial-user", sequence: 1, source: "operator", kind: "operator_input",
        title: "用户消息", detail: "请检查归档权限为什么被阻塞。",
        instruction_authorized: true }),
      item({ id: "model-call-complete", sequence: 2, source: "harness", kind: "model_call",
        activity_type: "checkpoint", status: "completed", title: "模型响应完成",
        detail: "mock / mock-code" }),
      item({ id: "model-call-failed", sequence: 3, source: "harness", kind: "model_call",
        activity_type: "checkpoint", stage: "blocked", status: "failed",
        title: "模型调用失败", detail: "provider internal failure" }),
      item({ id: "agent-turn-failed", sequence: 4, source: "harness", kind: "harness_status",
        activity_type: "checkpoint", stage: "blocked", status: "failed",
        title: "Agent 回合失败", detail: "internal protocol failure" }),
      item({ id: "mock-plan", sequence: 5, source: "model", kind: "model_update",
        title: "Universal-Code 更新",
        detail: "mock plan [mock-code]: inspect workspace context, keep actions scoped" }),
      item({ id: "synthetic-continuation", sequence: 6, source: "operator",
        kind: "operator_input", title: "用户消息",
        detail: "Continue mission at turn 2 using only the structured tools offered by Go when needed: audit archive flow" }),
      item({ id: "harness-checkpoint", sequence: 7, source: "harness", kind: "plan",
        activity_type: "checkpoint", status: "completed", title: "Supervisor 检查点已记录",
        detail: "checkpoint 2" }),
      item({ id: "assistant", sequence: 8, source: "model", kind: "model_update",
        title: "Universal-Code 更新", detail: "已确认阻塞来自权限门。" }),
      item({ id: "blocked", sequence: 9, source: "harness", kind: "dependency",
        activity_type: "checkpoint", stage: "blocked", status: "blocked",
        title: "检测到无进展循环", detail: "同一权限依赖未能取得进展" }),
    ]);

    expect(projected).toEqual([
      expect.objectContaining({ kind: "user", text: "请检查归档权限为什么被阻塞。" }),
      expect.objectContaining({ kind: "assistant", text: "已确认阻塞来自权限门。" }),
      expect.objectContaining({ kind: "notice", tone: "warning",
        text: "同一权限依赖未能取得进展" }),
    ]);
    expect(projected.map((entry) => "text" in entry ? entry.text : "").join("\n"))
      .not.toMatch(/mock plan|Continue mission|Agent 回合|模型响应|检查点/u);
  });

  it("projects safe live commentary and replaces it by stable durable turn identity", () => {
    const live = snapshot();
    const provisional = projectThreadNarrative([], {
      runId: "run-1", snapshot: live, status: "live",
    });
    expect(provisional).toEqual([
      expect.objectContaining({
        id: "live-message:attempt-1:1:1", kind: "assistant",
        text: "我先检查相关实现。", provisional: true,
      }),
    ]);

    const durable = item({
      id: "durable-commentary", attempt_id: "attempt-1", model_attempt: 1,
      tool_round: 1, detail: "我先检查相关实现。", created_at: "2026-08-29T00:00:03Z",
    });
    const replaced = projectThreadNarrative([durable], {
      runId: "run-1", snapshot: live, status: "finalizing",
    });
    expect(replaced).toHaveLength(1);
    expect(replaced[0]).toMatchObject({ id: "durable-commentary", provisional: false });
  });

  it("replaces the last partial root message as soon as the saved answer arrives", () => {
    const partial = snapshot({ content_kind: "root_message", text: "前一段内容" });
    const answer = item({ id: "answer", attempt_id: "attempt-1", model_attempt: 1,
      detail: "前一段内容\n\n最后一段。", created_at: "2026-08-29T00:00:03Z" });
    const prepared = prepareThreadNarrative([answer]);
    for (const status of ["live", "finalizing"] as const) {
      const live = { runId: "run-1", snapshot: partial, status };
      expect(projectThreadNarrative([answer], live)).toEqual(prepared.entries);
      expect(projectLiveThreadNarrative(prepared, live)).toBe(prepared.entries);
    }
  });

  it("keeps the new reply when another turn starts with the same words", () => {
    const partial = snapshot({ content_kind: "root_message", text: "前一段内容" });
    const live = { runId: "run-1", snapshot: partial, status: "live" as const };
    const answer = item({ id: "other", attempt_id: "attempt-1", model_attempt: 1,
      detail: "前一段内容还有下文。", created_at: "2026-08-29T00:00:03Z" });
    for (const changes of [
      { run_id: "run-2" }, { attempt_id: "attempt-2" }, { model_attempt: 2 }, { tool_round: 1 },
      { created_at: "2026-08-29T00:00:00Z" }, { created_at: "not-a-date" }, { detail: "另一个回答。" },
    ]) {
      const prepared = prepareThreadNarrative([{ ...answer, ...changes }]);
      expect(projectLiveThreadNarrative(prepared, live)).toContainEqual(
        expect.objectContaining({ kind: "assistant", provisional: true, text: partial.text }));
    }
  });

  it("matches a complete reply across fractional timestamp widths and duplicate saved text", () => {
    const reply = snapshot({ content_kind: "root_message", text: "Finished", message_complete: true });
    const live = { runId: "run-1", snapshot: reply, status: "finalizing" as const };
    const saved = (id: string, fraction: string) => item({ id, canonical_id: id, detail: reply.text,
      created_at: `2026-08-29T00:00:01${fraction}Z` });
    for (const [start, prior, latest] of [["", null, ".01"], [".1", null, ".15"], [".14", ".1", ".15"]] as const) {
      reply.call.started_at = `2026-08-29T00:00:01${start}Z`;
      const rows = [saved("new", latest)];
      if (prior) rows.push(saved("old", prior));
      const prepared = prepareThreadNarrative(rows);
      expect(projectLiveThreadNarrative(prepared, live)).toBe(prepared.entries);
      expect(projectThreadNarrative(rows, live)).toEqual(prepared.entries);
    }
  });

  function expectPreview(rows: ThreadTranscriptActivityItem[], reply: PublicModelStreamSnapshot,
    visible: boolean, prepared = prepareThreadNarrative(rows)) {
    const live = { runId: reply.call.run_id, status: "live" as const, snapshot: reply };
    const full = projectThreadNarrative(rows, live);
    const liveID = `live-message:${reply.call.attempt_id}:${reply.call.model_attempt}:${reply.call.tool_round + 1}`;
    expect(full.some((entry) => entry.id === liveID && entry.kind === "assistant" && entry.provisional && entry.text === reply.text)).toBe(visible);
    const incremental = projectLiveThreadNarrative(prepared, live);
    expect(incremental).toEqual(full);
    if (!visible) expect(incremental).toBe(prepared.entries);
  }

  it("uses any valid saved time for duplicate text, independently of row order", () => {
    const reply = snapshot({ content_kind: "root_message", text: "Same answer", message_complete: true });
    reply.call.started_at = "2026-08-29T00:00:01.1Z";
    const invalid = item({ id: "bad", canonical_id: "bad", attempt_id: "other", detail: reply.text, created_at: "not-a-date" });
    for (const [time, visible] of [[".15Z", false], [".100000000Z", false], [".099999999Z", true]] as const) {
      const dated = item({ id: "dated", canonical_id: "dated", attempt_id: "different", detail: reply.text,
        created_at: "2026-08-29T00:00:01" + time });
      for (const rows of [[invalid, dated], [dated, invalid]]) expectPreview(rows, reply, visible);
    }
    expectPreview([invalid], reply, true);
  });

  it("does not let unrelated saved progress confirm the root while its text grows", () => {
    const reply = snapshot({ content_kind: "root_message", text: "已整理" });
    reply.call.started_at = "2026-08-29T00:00:01.1Z";
    const saved = item({ id: "saved", canonical_id: "saved", detail: reply.text, verifiable: false,
      attempt_id: reply.call.attempt_id, model_attempt: reply.call.model_attempt, created_at: "2026-08-29T00:00:01.15Z" });
    const progress = { ...saved, id: "progress", canonical_id: "progress", tool_round: 1 };
    for (const wrong of [progress, { ...progress, tool_round: 2 }, { ...progress, attempt_id: "another" },
      { ...saved, source_ref: "branch-assistant:older" }, { ...saved, stage: "running" as const },
      { ...saved, durable: false, provisional: true }]) {
      const prepared = prepareThreadNarrative([wrong]);
      for (const text of ["已", "已整理", "已整理完成", "已整理"]) {
        expectPreview([wrong], { ...reply, text }, true, prepared);
      }
    }
    const old = { ...saved, created_at: "2026-08-29T00:00:01.099999999Z" };
    for (const rows of [[progress, old], [old, progress]]) expectPreview(rows, reply, true);
    for (const rows of [[progress, saved], [saved, progress]]) expectPreview(rows, reply, false);
    expectPreview([{ ...saved, attempt_id: undefined, model_attempt: undefined }], reply, false);
    expectPreview([progress], { ...reply, content_kind: "tool_commentary", text: "updated commentary" }, false);
  });

  it("requires a real calendar timestamp to confirm a root body or its prefix", () => {
    const reply = snapshot({ content_kind: "root_message", text: "New reply" });
    const saved = item({ id: "saved", canonical_id: "saved", detail: reply.text, verifiable: false,
      attempt_id: reply.call.attempt_id, model_attempt: reply.call.model_attempt });
    for (const [invalid, start] of [
      ["2026-02-30T12:00:00Z", "2026-03-01T12:00:00Z"],
      ["2026-11-31T00:00:00Z", "2026-12-01T00:00:00Z"],
      ["1900-02-29T01:00:00Z", "1900-03-01T00:00:00Z"],
      ["2024-03-01", "2024-02-29T00:00:00Z"], ["1", "0001-01-01T00:00:00Z"],
      ["2026-08-29T24:00:00Z", "2026-08-29T17:00:00Z"],
      ["2026-08-29T00:00:00.1234567891Z", "2026-08-29T00:00:00Z"],
    ]) {
      reply.call.started_at = start;
      for (const detail of [reply.text, reply.text + " continues"]) {
        const bad = { ...saved, detail, created_at: invalid };
        expectPreview([bad], reply, true);
        expectPreview([bad, { ...bad, id: "valid", canonical_id: "valid", created_at: start }], reply, false);
        reply.call.started_at = invalid;
        expectPreview([{ ...saved, detail, created_at: "9999-12-31T23:59:59Z" }], reply, true);
        reply.call.started_at = start;
      }
    }
    for (const [start, at] of [
      ["2000-02-29T00:00:00.100000000Z", "2000-02-29T01:00:00.100000001+01:00"],
      ["0001-01-01T00:00:00Z", "0001-01-01T00:00:00Z"],
      ["9999-12-31T23:59:59.999999999Z", "9999-12-31T23:59:59.999999999Z"],
    ]) {
      reply.call.started_at = start;
      expectPreview([{ ...saved, created_at: at }], reply, false);
    }
  });

  it("checks all matching-call bodies without borrowing a prefix from a different call or round", () => {
    const reply = snapshot({ content_kind: "root_message", text: "Opening" });
    reply.call.started_at = "2026-08-29T00:00:01.100000001Z";
    const matching = item({ id: "body", canonical_id: "body", attempt_id: reply.call.attempt_id,
      model_attempt: reply.call.model_attempt, detail: "Opening paragraph", created_at: "2026-08-29T00:00:01.100000002Z" });
    const other = { ...matching, id: "other-body", canonical_id: "other-body", detail: "Unrelated paragraph" };
    for (const [change, visible] of [
      [{}, false], [{ created_at: reply.call.started_at }, false], [{ created_at: "2026-08-29T00:00:01.1Z" }, true],
      [{ created_at: "not-a-date" }, true], [{ attempt_id: "other" }, true], [{ model_attempt: 2 }, true],
      [{ run_id: "other" }, true], [{ tool_round: 1 }, true], [{ stage: "running" }, true],
      [{ durable: false }, true], [{ provisional: true }, true],
    ] as const) {
      const row = { ...matching, ...change };
      for (const rows of [[row, other], [other, row]]) expectPreview(rows, reply, visible);
    }
  });

  it("matches a clipped root candidate only at the 4096-code-point ellipsis, in either candidate order", () => {
    for (const count of [4095, 4096, 4097]) {
      const prefix = "文".repeat(count - 2) + "🌙";
      const reply = snapshot({ content_kind: "root_message", text: prefix + " more", message_complete: true });
      const clipped = item({ id: "clipped", canonical_id: "clipped", attempt_id: reply.call.attempt_id,
        model_attempt: reply.call.model_attempt, detail: prefix + "…", created_at: reply.call.started_at });
      const other = { ...clipped, id: "other", canonical_id: "other", detail: "Another body" };
      for (const rows of [[clipped, other], [other, clipped]]) expectPreview(rows, reply, count !== 4096);
    }
  });

  it("keeps a nonmatching preview in native full-projection order across an invalid first row", () => {
    const rows = [
      item({ id: "bad", canonical_id: "bad", created_at: "not-a-date", detail: "First note" }),
      item({ id: "later", canonical_id: "later", created_at: "2026-08-29T00:00:01.15Z", detail: "Later note" }),
    ];
    const reply = snapshot({ content_kind: "root_message", text: "Earlier preview" });
    reply.call.started_at = "2026-08-29T00:00:01.1Z";
    for (const order of [rows, [...rows].reverse()]) {
      const prepared = prepareThreadNarrative(order);
      for (const text of [reply.text, reply.text + " grows"]) expectPreview(order, { ...reply, text }, true, prepared);
    }
  });

  it("keeps a new preview when an earlier reply shares its text or its first millisecond", () => {
    for (const [start, prior, complete] of [[".15", ".1", true], [".100000002", ".100000001", false]] as const) {
      const reply = snapshot({ content_kind: "root_message", text: "Same", message_complete: complete });
      reply.call.started_at = `2026-08-29T00:00:01${start}Z`;
      const answer = item({ id: "older", attempt_id: "attempt-1", model_attempt: 1, detail: complete ? "Same" : "Same prefix",
        created_at: `2026-08-29T00:00:01${prior}Z` });
      const live = { runId: "run-1", snapshot: reply, status: "live" as const };
      expect(projectLiveThreadNarrative(prepareThreadNarrative([answer]), live)).toContainEqual(
        expect.objectContaining({ kind: "assistant", provisional: true, text: "Same" }));
    }
  });

  it("recognizes the transcript's Unicode truncation boundary after a tool round", () => {
    const prefix = "文".repeat(4_094) + "🌙";
    const reply = snapshot({ content_kind: "root_message", text: prefix + "剩余正文", message_complete: true });
    reply.call.tool_round = 1;
    reply.call.model_attempt = 2;
    const live = { runId: "run-1", snapshot: reply, status: "finalizing" as const };
    const answer = item({ attempt_id: "attempt-1", model_attempt: 2,
      detail: prefix + "…", created_at: "2026-08-29T00:00:03Z" });
    const prepared = prepareThreadNarrative([answer]);
    expect(projectLiveThreadNarrative(prepared, live)).toBe(prepared.entries);
    const shorter = prepareThreadNarrative([{ ...answer, detail: "文…" }]);
    expect(projectLiveThreadNarrative(shorter, live)).toContainEqual(
      expect.objectContaining({ kind: "assistant", provisional: true, text: reply.text }));
  });

  it("uses safe tool labels and deduplicates a live tool by stream identity", () => {
    const live = snapshot({
      text: "",
      items: [{
        id: "stream-tool-1", response_id: "response-1", type: "tool_call",
        status: "ready_for_validation", tool_name: "workspace_read", argument_bytes: 128,
        durable: false, provisional: true,
      }],
    });
    const provisional = projectThreadNarrative([], {
      runId: "run-1", snapshot: live, status: "live",
    });
    expect(provisional).toEqual([
      expect.objectContaining({ kind: "activity", activity: "read", title: "读取文件",
        provisional: true }),
    ]);
    expect(JSON.stringify(provisional)).not.toContain("workspace_read");

    const durable = item({
      id: "durable-tool", canonical_id: "durable-tool", source: "harness", kind: "tool_call",
      activity_type: "read", title: "读取完成", detail: "已读取", stream_item_id: "stream-tool-1",
      tool_name: "workspace_read", created_at: "2026-08-29T00:00:03Z",
    });
    const replaced = projectThreadNarrative([durable], {
      runId: "run-1", snapshot: live, status: "finalizing",
    });
    expect(replaced).toHaveLength(1);
    expect(replaced[0]).toMatchObject({ kind: "activity", title: "读取文件",
      provisional: false, count: 1 });
  });

  it("presents source discovery as a safe search activity", () => {
    const live = snapshot({
      text: "",
      items: [{
        id: "stream-source-search", response_id: "response-1", type: "tool_call",
        status: "ready_for_validation", tool_name: "source_search", argument_bytes: 96,
        durable: false, provisional: true,
      }],
    });
    expect(projectThreadNarrative([], { runId: "run-1", snapshot: live, status: "live" }))
      .toEqual([expect.objectContaining({ kind: "activity", activity: "search",
        title: "搜索专业来源", provisional: true })]);
  });

  it("merges durable lifecycle stages by canonical tool-call identity", () => {
    const projected = projectThreadNarrative([
      item({ id: "tool-arguments", canonical_id: "call-workspace-list", sequence: 1,
        source: "harness", kind: "tool_call", activity_type: "search",
        stage: "arguments_ready", status: "arguments_ready", tool_name: "workspace_list",
        detail: "参数已就绪" }),
      item({ id: "tool-running", canonical_id: "call-workspace-list", sequence: 2,
        source: "harness", kind: "tool_call", activity_type: "search",
        stage: "running", status: "running", tool_name: "workspace_list",
        detail: "正在列出工作区" }),
      item({ id: "progress", canonical_id: "progress", sequence: 3,
        source: "model", kind: "model_update", activity_type: "message",
        detail: "我正在读取工作区。" }),
      item({ id: "tool-result", canonical_id: "call-workspace-list", sequence: 4,
        source: "harness", kind: "tool_call", activity_type: "search",
        stage: "result", status: "completed", tool_name: "workspace_list",
        detail: "列出了 4 个条目" }),
      item({ id: "second-result", canonical_id: "call-workspace-search", sequence: 5,
        source: "harness", kind: "tool_call", activity_type: "search",
        stage: "result", status: "completed", tool_name: "workspace_search",
        detail: "找到 2 个结果" }),
    ]);

    const activities = projected.filter((entry) => entry.kind === "activity");
    expect(activities).toHaveLength(2);
    expect(activities[0]).toMatchObject({ count: 1, detail: "列出了 4 个条目",
      status: "completed", items: [{ detail: "列出了 4 个条目", status: "completed" }] });
    expect(activities[1]).toMatchObject({ count: 1, detail: "找到 2 个结果" });
  });

  it("shows Web fetch security outcomes and hides generic batch completion", () => {
    const evidence = {
      version: "web_evidence_presentation.v1", source_id: "source-web",
      snapshot_id: "snapshot-web", url: "https://docs.example.com/report",
      title: "Report", fetched_at: "2026-08-29T00:00:00Z",
      stale_at: "2026-08-30T00:00:00Z", digest: "a".repeat(64),
      partial: false, stale: false, citeable: false, untrusted: true,
      instruction_authorized: false,
    } as const;
    const projected = projectThreadNarrative([
      item({ id: "blocked-fetch", canonical_id: "call-web", source: "harness",
        kind: "tool_call", activity_type: "read", tool_name: "web_fetch",
        title: "Robots 规则阻止抓取", detail: "已记录", status: "blocked",
        web_evidence: { ...evidence, state: "blocked" } }),
      item({ id: "batch-complete", canonical_id: "batch-complete", sequence: 2,
        source: "harness", kind: "tool_call", activity_type: "execute",
        title: "工具批次完成", detail: "", status: "completed" }),
      item({ id: "failed-fetch", canonical_id: "call-web-failed", sequence: 3,
        source: "harness", kind: "tool_call", activity_type: "read", tool_name: "web_fetch",
        title: "工具结果已记录", detail: "Web Fetch", status: "completed",
        web_evidence: { ...evidence, snapshot_id: "snapshot-failed", state: "failed" } }),
      item({ id: "unchecked-fetch", canonical_id: "call-web-unchecked", sequence: 4,
        source: "harness", kind: "tool_call", activity_type: "read", tool_name: "web_fetch",
        title: "网页已抓取（未检查 Robots）", detail: "已记录", status: "robots_ignored",
        web_evidence: { ...evidence, snapshot_id: "snapshot-unchecked", state: "fetched",
          citeable: true } }),
      item({ id: "robots-disallow", canonical_id: "call-web-robots-disallow", sequence: 5,
        source: "harness", kind: "tool_call", activity_type: "read", tool_name: "web_fetch",
        title: "Full Access 已忽略站点 Robots 限制", detail: "已记录", status: "robots_ignored",
        web_evidence: { ...evidence, snapshot_id: "snapshot-disallow", state: "fetched",
          citeable: true } }),
      item({ id: "robots-unknown", canonical_id: "call-web-robots-unknown", sequence: 6,
        source: "harness", kind: "tool_call", activity_type: "read", tool_name: "web_fetch",
        title: "Robots 无法验证，已按 Full Access 继续", detail: "已记录", status: "robots_ignored",
        web_evidence: { ...evidence, snapshot_id: "snapshot-unknown", state: "fetched",
          citeable: true } }),
    ]);

    expect(projected).toHaveLength(1);
	expect(projected[0]).toMatchObject({ kind: "activity", count: 5,
	  title: "Robots 无法验证，已按 Full Access 继续",
	  detail: "未能验证站点 Robots 规则；Full Access 仍继续创建了快照",
      status: "robots_ignored",
      items: [
        expect.objectContaining({ title: "Robots 规则阻止抓取", status: "blocked" }),
        expect.objectContaining({ title: "网页验证不可用",
          status: "verification_unavailable" }),
        expect.objectContaining({ title: "网页已抓取（未检查 Robots）",
          status: "robots_ignored" }),
		expect.objectContaining({ title: "Full Access 已忽略站点 Robots 限制",
		  status: "robots_ignored" }),
		expect.objectContaining({ title: "Robots 无法验证，已按 Full Access 继续",
		  status: "robots_ignored" }),
      ] });
    expect(JSON.stringify(projected)).not.toContain("工具批次完成");
    expect(JSON.stringify(projected)).not.toContain("工具结果已记录");
  });

  it("never carries a previous Run or Attempt projection into the current binding", () => {
    const staleRun = projectThreadNarrative([], {
      runId: "run-2", snapshot: snapshot(), status: "live",
    });
    expect(staleRun).toEqual([]);

    const nextAttempt = snapshot({
      call: { ...snapshot().call, attempt_id: "attempt-2", model_attempt: 2 },
      text: "我正在重试。", revision: 3,
    });
    const projected = projectThreadNarrative([], {
      runId: "run-1", snapshot: nextAttempt, status: "live",
    });
    expect(projected).toEqual([
      expect.objectContaining({ id: "live-message:attempt-2:2:1", text: "我正在重试。" }),
    ]);
    expect(JSON.stringify(projected)).not.toContain("attempt-1");
  });

  it("preserves assistant source runId and does not merge assistant answers across runs", () => {
    const projected = projectThreadNarrative([
      item({ id: "answer-run1", canonical_id: "canonical-a1", run_id: "run-1", detail: "这是第一次运行的回答。" }),
      item({ id: "answer-run2", canonical_id: "canonical-a2", run_id: "run-2", detail: "这是第二次运行的回答。" }),
    ]);
    expect(projected).toHaveLength(2);
    expect(projected[0]).toEqual(expect.objectContaining({
      kind: "assistant",
      runId: "run-1",
      text: "这是第一次运行的回答。",
    }));
    expect(projected[1]).toEqual(expect.objectContaining({
      kind: "assistant",
      runId: "run-2",
      text: "这是第二次运行的回答。",
    }));
  });

  it("merges adjacent durable assistant answers within the same run", () => {
    const projected = projectThreadNarrative([
      item({ id: "part-1", canonical_id: "canonical-p1", run_id: "run-1", detail: "第一部分内容。" }),
      item({ id: "part-2", canonical_id: "canonical-p2", run_id: "run-1", detail: "第二部分内容。" }),
    ]);
    expect(projected).toHaveLength(1);
    expect(projected[0]).toEqual(expect.objectContaining({
      kind: "assistant",
      runId: "run-1",
      text: "第一部分内容。\n\n第二部分内容。",
      messageIDs: ["part-1", "part-2"],
      branchSourceID: "part-2",
      changeSourceID: "part-1",
    }));
  });

  it("keeps normalized display text and replay identities while identifying the contributing bodies", () => {
    const projected = projectThreadNarrative([
      item({ id: "part-1", sequence: 1, detail: "    first();\n" }),
      item({ id: "part-2", sequence: 2, detail: "\n\tsecond();  \n" }),
      item({ id: "ending", sequence: 3, detail: "\nfirst();\n\nsecond();\n" }),
    ]);
    expect(projected).toHaveLength(1);
    expect(projected[0]).toMatchObject({
      kind: "assistant", text: "first();\n\nsecond();",
      messageIDs: ["part-1", "part-2", "ending"],
      textMessageIDs: ["part-1", "part-2"],
      branchSourceID: "ending", changeSourceID: "part-1",
    });
  });
});

it("localizes generated activity labels while preserving original messages, commands, and evidence", () => {
  const english = (_chinese: string, translated: string) => translated;
  const transcript = [item({ id: "read", canonical_id: "read", activity_type: "read", kind: "tool_call", tool_name: "workspace_read", detail: "原始工具输出" }),
    item({ id: "reply", canonical_id: "reply", sequence: 2, detail: "原始中文答复" })];
  const prepared = prepareThreadNarrative(transcript, english);
  expect(prepared.entries[0]).toMatchObject({ kind: "activity", title: "Read file", detail: "原始工具输出" });
  expect(prepared.entries[1]).toMatchObject({ kind: "assistant", text: "原始中文答复" });
  const live = projectLiveThreadNarrative(prepareThreadNarrative([], english), { runId: "run-1", status: "live",
    snapshot: snapshot({ text: "", items: [{ id: "tool-1", type: "tool_call", tool_name: "command_runtime", status: "running", argument_bytes: 12, durable: false, provisional: true, response_id: "response-1" }] }) });
  expect(live[0]).toMatchObject({ kind: "activity", title: "Run command", detail: "Preparing tool request · 12 bytes" });
});

it("attributes a durable assistant reply to the model recorded for its attempt", () => {
  const transcript: ThreadTranscriptActivityItem[] = [
    item({ id: "call-1", canonical_id: "call-1", sequence: 1, source: "harness", kind: "model_call",
      activity_type: "execute", attempt_id: "attempt-7", model: "anthropic / test-model",
      title: "模型调用开始", detail: "anthropic / test-model", status: "running" }),
    item({ id: "reply-1", canonical_id: "reply-1", sequence: 2, source: "model", kind: "model_update",
      activity_type: "message", attempt_id: "attempt-7", title: "更新", detail: "我会先检查相关实现。" }),
  ];
  const projected = projectThreadNarrative(transcript);
  expect(projected.filter((entry) => entry.kind === "assistant"))
    .toEqual([expect.objectContaining({ model: "anthropic / test-model" })]);

  // A reply from another attempt keeps its own attribution, including none.
  const mixed = projectThreadNarrative([...transcript, item({
    id: "reply-2", canonical_id: "reply-2", sequence: 3, source: "model", kind: "model_update",
    activity_type: "message", attempt_id: "attempt-9", title: "更新", detail: "第二条。", run_id: "run-2",
    run_ordinal: 2 })]);
  expect(mixed.at(-1)).toMatchObject({ kind: "assistant" });
  expect(mixed.at(-1)).not.toHaveProperty("model");
});

it("attributes to the actual producing model when multiple model attempts share one supervisor attempt", () => {
  const transcript: ThreadTranscriptActivityItem[] = [
    item({ id: "call-1", canonical_id: "call-1", sequence: 1, source: "harness", kind: "model_call",
      activity_type: "execute", attempt_id: "attempt-1", model_attempt: 1, model: "anthropic / claude",
      title: "模型调用开始", detail: "anthropic / claude", status: "failed" }),
    item({ id: "call-2", canonical_id: "call-2", sequence: 2, source: "harness", kind: "model_call",
      activity_type: "execute", attempt_id: "attempt-1", model_attempt: 2, model: "google / gemini",
      title: "模型响应", detail: "google / gemini", status: "completed" }),
    item({ id: "reply-1", canonical_id: "reply-1", sequence: 3, source: "model", kind: "model_update",
      activity_type: "message", attempt_id: "attempt-1", model_attempt: 2, model: "google / gemini",
      title: "答复", detail: "来自 Gemini 的回复" }),
  ];
  const projected = projectThreadNarrative(transcript);
  expect(projected.filter((entry) => entry.kind === "assistant"))
    .toEqual([expect.objectContaining({ model: "google / gemini" })]);

  // Fallback attribution without direct item.model picks the specific model_attempt
  const fallbackTranscript: ThreadTranscriptActivityItem[] = [
    item({ id: "call-1", canonical_id: "call-1", sequence: 1, source: "harness", kind: "model_call",
      activity_type: "execute", attempt_id: "attempt-1", model_attempt: 1, model: "anthropic / claude",
      title: "模型调用开始", detail: "anthropic / claude", status: "failed" }),
    item({ id: "call-2", canonical_id: "call-2", sequence: 2, source: "harness", kind: "model_call",
      activity_type: "execute", attempt_id: "attempt-1", model_attempt: 2, model: "google / gemini",
      title: "模型响应", detail: "google / gemini", status: "completed" }),
    item({ id: "reply-1", canonical_id: "reply-1", sequence: 3, source: "model", kind: "model_update",
      activity_type: "message", attempt_id: "attempt-1", model_attempt: 2,
      title: "答复", detail: "来自 Gemini 的回复" }),
  ];
  const fallbackProjected = projectThreadNarrative(fallbackTranscript);
  expect(fallbackProjected.filter((entry) => entry.kind === "assistant"))
    .toEqual([expect.objectContaining({ model: "google / gemini" })]);

  // Strict fallback boundary: if a reply lacks both item.model and model_attempt,
  // and the attempt contained multiple different models, do not guess; omit the badge.
  const ambiguousTranscript: ThreadTranscriptActivityItem[] = [
    item({ id: "call-1", canonical_id: "call-1", sequence: 1, source: "harness", kind: "model_call",
      activity_type: "execute", attempt_id: "attempt-1", model_attempt: 1, model: "anthropic / claude",
      title: "模型调用开始", detail: "anthropic / claude", status: "failed" }),
    item({ id: "call-2", canonical_id: "call-2", sequence: 2, source: "harness", kind: "model_call",
      activity_type: "execute", attempt_id: "attempt-1", model_attempt: 2, model: "google / gemini",
      title: "模型响应", detail: "google / gemini", status: "completed" }),
    item({ id: "reply-ambiguous", canonical_id: "reply-ambiguous", sequence: 3, source: "model", kind: "model_update",
      activity_type: "message", attempt_id: "attempt-1",
      title: "答复", detail: "无明确模型尝试标识的回复" }),
  ];
  const ambiguousProjected = projectThreadNarrative(ambiguousTranscript);
  expect(ambiguousProjected.find((entry) => entry.kind === "assistant" && entry.id === "reply-ambiguous"))
    .not.toHaveProperty("model");

  // Strict fallback boundary: if all model calls within the attempt used the same model,
  // the bare attempt_id fallback is uniquely provable and safely displays the model.
  const singleModelTranscript: ThreadTranscriptActivityItem[] = [
    item({ id: "call-1", canonical_id: "call-1", sequence: 1, source: "harness", kind: "model_call",
      activity_type: "execute", attempt_id: "attempt-1", model_attempt: 1, model: "google / gemini",
      title: "模型调用开始", detail: "google / gemini", status: "failed" }),
    item({ id: "call-2", canonical_id: "call-2", sequence: 2, source: "harness", kind: "model_call",
      activity_type: "execute", attempt_id: "attempt-1", model_attempt: 2, model: "google / gemini",
      title: "模型响应", detail: "google / gemini", status: "completed" }),
    item({ id: "reply-single", canonical_id: "reply-single", sequence: 3, source: "model", kind: "model_update",
      activity_type: "message", attempt_id: "attempt-1",
      title: "答复", detail: "唯一确定模型的回复" }),
  ];
  const singleModelProjected = projectThreadNarrative(singleModelTranscript);
  expect(singleModelProjected.find((entry) => entry.kind === "assistant" && entry.id === "reply-single"))
    .toMatchObject({ model: "google / gemini" });
});


describe("durable user-task boundaries", () => {
  const task = { id: "operator-input-1", input_message_id: "operator-input-1", state: "completed" as const,
    started_at: "2026-08-29T00:00:00Z", finished_at: "2026-08-29T00:30:29Z",
    final_message_id: "final-event", change_source_event_id: "final-event" };
  it("retains one task across internal attempts and separates the exact final reply from adjacent progress", () => {
    const entries = projectThreadNarrative([
      item({ id:"input-event", canonical_id:task.id, source_ref:task.id, source:"operator", kind:"operator_input", task, status:"committed" }),
      item({ id:"progress-1", task, attempt_id:"attempt-1", status:"completed", sequence:2, detail:"First progress" }),
      item({ id:"progress-2", task, attempt_id:"attempt-2", status:"completed", sequence:3, detail:"Second progress" }),
      item({ id:"final-event", task, attempt_id:"attempt-4", status:"completed", sequence:4, detail:"Final answer" }),
    ]);
    expect(entries).toHaveLength(3);
    expect(entries[0]).toMatchObject({kind:"user",task:{id:task.id,state:"completed"}});
    expect(entries[1]).toMatchObject({kind:"assistant",text:"First progress\n\nSecond progress",task:{id:task.id}});
    expect(entries[2]).toMatchObject({kind:"assistant",id:"final-event",text:"Final answer",task:{finalMessageID:"final-event"}});
  });
  it("does not merge different tasks merely because they use the same Run", () => {
    const second = {...task,id:"operator-input-2",input_message_id:"operator-input-2",final_message_id:"second-final"};
    const entries=projectThreadNarrative([item({id:"final-event",task,detail:"First answer"}),
      item({id:"second-final",task:second,sequence:2,detail:"Different input answer"})]);
    expect(entries).toHaveLength(2);
    expect(entries.map((entry)=>entry.task?.id)).toEqual([task.id,second.id]);
  });
  it("does not infer a task from model completion or the word final", () => {
    expect(projectThreadNarrative([item({status:"completed",detail:"This is the final answer"})])[0].task).toBeUndefined();
  });
  it("keeps an internal model completion running until a reliable task ending arrives", () => {
    const running={...task,state:"running" as const,finished_at:undefined,final_message_id:undefined,change_source_event_id:undefined};
    expect(projectThreadNarrative([item({task:running,status:"completed"})])[0].task?.state).toBe("running");
  });
  it("binds live output only to the same Run's single active task and rejects an old stream", () => {
    const running={...task,state:"running" as const,started_at:"2026-08-29T00:00:00Z",finished_at:undefined,final_message_id:undefined};
    const prepared=prepareThreadNarrative([item({id:"input",source:"operator",kind:"operator_input",task:running})]);
    const current=projectLiveThreadNarrative(prepared,{runId:"run-1",status:"live",snapshot:snapshot()});
    expect(current.at(-1)?.task?.id).toBe(task.id);
    const newer={...running,id:"operator-input-2",input_message_id:"operator-input-2",started_at:"2026-08-29T00:01:00Z"};
    const next=prepareThreadNarrative([item({id:"new-input",source:"operator",kind:"operator_input",task:newer})]);
    expect(projectLiveThreadNarrative(next,{runId:"run-1",status:"live",snapshot:snapshot()}).at(-1)?.task).toBeUndefined();
    const before = snapshot();
    before.call.started_at = "2026-08-29T00:00:59.999999999Z";
    const sameMillis = { ...newer, started_at: "2026-08-29T00:00:59.999999999Z" };
    const adjacent = prepareThreadNarrative([item({ id: "later", source: "operator", kind: "operator_input", task: sameMillis })]);
    expect(projectLiveThreadNarrative(adjacent, { runId: "run-1", status: "live", snapshot: before }).at(-1)?.task?.id).toBe(newer.id);
    before.call.started_at = "2026-08-29T00:00:59.999999998Z";
    expect(projectLiveThreadNarrative(adjacent, { runId: "run-1", status: "live", snapshot: before }).at(-1)?.task).toBeUndefined();
    const ambiguous=prepareThreadNarrative([item({id:"a",task:running}),item({id:"b",task:newer})]);
    expect(projectLiveThreadNarrative(ambiguous,{runId:"run-1",status:"live",snapshot:snapshot()}).at(-1)?.task).toBeUndefined();
  });
});

// Group membership must distinguish a run's exact final message ID, not its text.
// input, branch, export, history lookup all rely on the saved IDs (including repeats).
it("keeps final and nonfinal reply identity groups distinct across replayed final IDs", () => {
  const task = { id: "task-boundary", input_message_id: "origin", state: "completed" as const,
    final_message_id: "final" };
  const transcript = [
    ["p0", "duplicate"], ["p1", "duplicate"], ["p2", "new"],
    ["final", "done"], ["final", "done"], ["p3", "done"], ["p4", "different"],
  ].map(([id, detail], index) => Object.freeze(item({ id, detail, task, sequence: index + 1 })));
  const entries = prepareThreadNarrative(transcript).entries;
  expect(entries.map((entry) => entry.kind === "assistant" && {
    id: entry.id, messageIDs: entry.messageIDs, textMessageIDs: entry.textMessageIDs,
    text: entry.text, branch: entry.branchSourceID,
  })).toEqual([
    { id: "p0", messageIDs: ["p0", "p1", "p2"], textMessageIDs: ["p0", "p2"],
      text: "duplicate\n\nnew", branch: "p2" },
    { id: "final", messageIDs: ["final", "final"], textMessageIDs: ["final"],
      text: "done", branch: "final" },
    { id: "p3", messageIDs: ["p3", "p4"], textMessageIDs: ["p3", "p4"],
      text: "done\n\ndifferent", branch: "p4" },
  ]);
  const prefix = projectThreadNarrative(transcript.slice(0, 5));
  projectThreadNarrative(transcript);
  expect(prefix).toEqual(entries.slice(0, 2));
});

it("retains every ID and export contributor in a long consecutive assistant group", () => {
  const task = { id: "bulk", input_message_id: "origin", state: "completed" as const,
    final_message_id: "closing" };
  const ids = Array.from({ length: 1000 }, (_, n) => `p-${n}`);
  const transcript = ids.map((id, i) => item({ id, detail: i < 2 ? "repeat" : `Step ${i}`, task,
    sequence: i + 1 }));
  const closing = item({ id: "closing", detail: "Complete", task, sequence: ids.length + 1 });
  const [progress, final] = projectThreadNarrative([...transcript, closing]);
  expect(progress).toMatchObject({ kind: "assistant", id: ids[0], branchSourceID: ids.at(-1),
    messageIDs: ids, textMessageIDs: [ids[0], ...ids.slice(2)] });
  expect(final).toMatchObject({ kind: "assistant", id: "closing", messageIDs: ["closing"],
    textMessageIDs: ["closing"] });
});
