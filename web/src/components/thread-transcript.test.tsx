import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { PublicModelStreamSnapshot, ThreadTranscriptItemView } from "../api/types";
import { mergeThreadTranscriptItems, ThreadTranscript } from "./thread-transcript";

const createdAt = "2026-08-24T00:00:00Z";

it("distinguishes an open Run boundary and a saved executing stage from present activity", () => {
  render(<ThreadTranscript durableItems={[
    item({ id: "open-run", canonical_id: "open-run", sequence: 0, status: "running" }),
    item({ id: "old-running-tool", canonical_id: "old-running-tool", sequence: 2, stage: "running", status: "running", title: "Old tool start" }),
  ]} hasOlder={false} isFetchingOlder={false} onLoadOlder={() => undefined} />);
  expect(screen.getByLabelText("Run 1 boundary")).toHaveTextContent("Not ended");
  expect(screen.getByText("Executing when recorded")).toBeInTheDocument();
  expect(screen.queryByText("Running")).not.toBeInTheDocument();
});

function item(overrides: Partial<ThreadTranscriptItemView> = {}): ThreadTranscriptItemView {
  return {
    version: "thread_transcript.v1", id: "event-1", canonical_id: "event-1",
    run_id: "run-1", run_ordinal: 1, sequence: 1, activity_type: "checkpoint",
    stage: "result", kind: "harness_status", source: "harness", title: "Recorded fact",
    status: "completed", verifiable: true, instruction_authorized: false,
    provisional: false, durable: true, created_at: createdAt, ...overrides,
  };
}

function snapshot(toolName = "read_file"): PublicModelStreamSnapshot {
  return {
    version: "model_public_stream.v3",
    call: { run_id: "run-1", session_id: "session-1", attempt_id: "attempt-1",
      model_attempt: 1, transport_attempt: 1, max_attempts: 1, protocol_repair: 0,
      tool_round: 0, provider: "test", model: "test", started_at: createdAt,
      stream_chunks: 1, stream_bytes: 10, cancel_requested: false },
    revision: 2, response_id: "resp-1", event_sequence: 4,
    items: [{ response_id: "resp-1", id: "item-tool", type: "tool_call",
      status: "ready_for_validation", call_id: "call-tool", tool_name: toolName,
      argument_bytes: 128, provisional: true, durable: false }],
    content_kind: "tool_commentary", text: "", message_complete: false,
    provisional: true, updated_at: "2026-08-24T00:00:01Z",
  };
}

describe("ThreadTranscript", () => {
  it("deterministically replaces provisional tool and Composer items with durable identities", () => {
    const durable = item({ id: "durable-tool", canonical_id: "item-tool",
      stream_item_id: "item-tool", stream_call_id: "call-tool", kind: "tool_call",
      activity_type: "read", stage: "arguments_ready", title: "Arguments ready" });
    const pending = item({ id: "pending", canonical_id: "item-tool", source: "operator",
      kind: "operator_input", activity_type: "message", provisional: true, durable: false });
    const merged = mergeThreadTranscriptItems([durable], [pending], snapshot(), "live");
    expect(merged).toHaveLength(1);
    expect(merged[0]).toEqual(durable);
  });

  it("matches all five saved identities in the live Run without changing pending or earlier rows", () => {
    const live = snapshot();
    live.call.run_id = "run-2";
    live.text = "Checking files";
    const tool = live.items[0];
    live.items = [{ id: "message", type: "message", response_id: "resp-1", status: "completed",
      provisional: true, durable: false }, ...Array.from({ length: 6 }, (_, i) =>
      ({ ...tool, id: `tool-${i}`, call_id: `call-${i}` }))];
    const earlier = item({ id: "earlier", canonical_id: "tool-4", stream_call_id: "call-4" });
    const saved = [{ canonical_id: "message" }, { source_ref: "tool-0" }, { stream_item_id: "tool-1" },
      { stream_call_id: "call-2" }, { durable_call_id: "call-3" }].map((fields, i) =>
      item({ id: `saved-${i}`, canonical_id: `saved-${i}`, sequence: i + 1, run_id: "run-2", run_ordinal: 2, ...fields }));
    const duplicate = { ...saved[0], canonical_id: "tool-5" };
    const pending = item({ id: "pending", canonical_id: "call-2", run_id: "run-2", run_ordinal: 2, sequence: 6,
      source: "operator", kind: "operator_input", activity_type: "message", provisional: true, durable: false });
    const merged = mergeThreadTranscriptItems([...saved, duplicate, earlier],
      [pending, { ...pending, id: "confirmed", canonical_id: "tool-0" }], live, "live", true);
    expect(merged.slice(0, -1)).toEqual([earlier, ...saved, pending]);
    expect(merged.at(-1)).toMatchObject({ id: "live-tool:tool-4", position: 5, run_id: "run-2" });
  });

  it("keeps call IDs out of the legacy canonical match", () => {
    const saved = item({ stream_call_id: "item-tool" });
    expect(mergeThreadTranscriptItems([saved], [], snapshot(), "live").map((row) => row.id))
      .toEqual(["event-1", "live-tool:item-tool"]);
    expect(mergeThreadTranscriptItems([saved], [], snapshot(), "live", true)).toEqual([saved]);
  });

  it("assigns the next Run ordinal without passing a long history as function arguments", () => {
    const previous = item({ run_id: "earlier", run_ordinal: 7 });
    // Repeat a saved row to exceed argument limits without allocating a large DOM or sorting unique items.
    const saved = Array<ThreadTranscriptItemView>(160_000).fill(previous);
    saved[123] = item({ id: "highest", run_id: "latest", run_ordinal: 12 });
    const merged = mergeThreadTranscriptItems(saved, [], snapshot(), "live", true);
    expect(merged).toHaveLength(3);
    expect(merged.at(-1)).toMatchObject({ id: "live-tool:item-tool", run_id: "run-1", run_ordinal: 13 });
  });

  it("checks the saved Run identities in a bounded number of passes for a live tool batch", () => {
    let reads = 0;
    const saved = Array.from({ length: 48 }, (_, i) => ({
      ...item({ id: `saved-${i}`, canonical_id: `saved-${i}`, sequence: i + 1 }),
      get run_id() { reads++; return "run-1"; },
    }));
    const live = snapshot();
    live.items = Array.from({ length: 8 }, (_, i) => ({ ...live.items[0], id: `tool-${i}`, call_id: `call-${i}` }));
    const merged = mergeThreadTranscriptItems(saved, [], live, "live", true);
    expect(merged).toHaveLength(saved.length + live.items.length);
    expect(reads).toBeLessThanOrEqual(2 * saved.length);
  });

  it("classifies live tools by exact structured names instead of natural-language parsing", () => {
    const read = mergeThreadTranscriptItems([], [], snapshot("read_file"), "live");
    const image = mergeThreadTranscriptItems([], [], snapshot("workspace_view_image"), "live");
    const search = mergeThreadTranscriptItems([], [], snapshot("workspace_grep"), "live");
    const sourceSearch = mergeThreadTranscriptItems([], [], snapshot("source_search"), "live");
    const edit = mergeThreadTranscriptItems([], [], snapshot("workspace_apply"), "live");
    const verify = mergeThreadTranscriptItems([], [], snapshot("code_diagnostics"), "live");
    const checkpoint = mergeThreadTranscriptItems([], [], snapshot("work_item_create"), "live");
    const lookalike = mergeThreadTranscriptItems([], [], snapshot("please_read_everything"), "live");
    expect(read[0]).toMatchObject({ activity_type: "read", stage: "arguments_ready",
      canonical_id: "item-tool" });
    expect(search[0]).toMatchObject({ activity_type: "search" });
    expect(image[0]).toMatchObject({ activity_type: "read" });
    expect(sourceSearch[0]).toMatchObject({ activity_type: "search" });
    expect(edit[0]).toMatchObject({ activity_type: "edit" });
    expect(verify[0]).toMatchObject({ activity_type: "verify" });
    expect(checkpoint[0]).toMatchObject({ activity_type: "checkpoint" });
    expect(lookalike[0]).toMatchObject({ activity_type: "execute" });
  });

  it("keeps confirmed cross-Run order while appending provisional content at the tail", () => {
    const confirmed = [
      item({ id: "run-2-message", canonical_id: "run-2-message", run_id: "run-2",
        run_ordinal: 2, sequence: 3 }),
      item({ id: "run-1-message", canonical_id: "run-1-message", sequence: 9 }),
    ];
    const pending = item({ id: "pending", canonical_id: "pending", source: "operator",
      run_id: "run-2", run_ordinal: 2, kind: "operator_input", activity_type: "message",
      sequence: Number.MAX_SAFE_INTEGER,
      provisional: true, durable: false });
    expect(mergeThreadTranscriptItems(confirmed, [pending], null, "stopped")
      .map((entry) => entry.id)).toEqual(["run-1-message", "run-2-message", "pending"]);
  });

  it("keeps a live successor at the tail before that Run has a projected durable item", () => {
    const confirmed = [item({ id: "run-2-message", canonical_id: "run-2-message",
      run_id: "run-2", run_ordinal: 2, sequence: 4 })];
    const live = snapshot();
    live.call.run_id = "run-3";
    live.items = [];
    live.text = "successor update";
    const merged = mergeThreadTranscriptItems(confirmed, [], live, "live");
    expect(merged.map((entry) => entry.id)).toEqual([
      "run-2-message", "live-message:attempt-1:1:1",
    ]);
    expect(merged[1]).toMatchObject({ run_id: "run-3", run_ordinal: 3 });
  });

  it("does not replace a root preview with same-text commentary, branch history, or an invalid date", () => {
    const live = snapshot();
    live.items = [];
    live.content_kind = "root_message";
    live.text = "已整理";
    live.call.started_at = "2026-03-01T12:00:00.1Z";
    const body = item({ source: "model", kind: "model_update", activity_type: "message", stage: "result", verifiable: false,
      detail: live.text, attempt_id: live.call.attempt_id, model_attempt: live.call.model_attempt, created_at: "2026-03-01T12:00:00.15Z" });
    for (const wrong of [{ ...body, tool_round: 1 }, { ...body, tool_round: 2 },
      { ...body, source_ref: "branch-assistant:older" }, { ...body, created_at: "2026-02-30T12:00:00Z" }]) {
      for (const text of ["已", "已整理", "已整理完成", "已整理"]) {
        expect(mergeThreadTranscriptItems([wrong], [], { ...live, text }, "live").some((row) => row.provisional)).toBe(true);
      }
    }
    expect(mergeThreadTranscriptItems([{ ...body, attempt_id: undefined, model_attempt: undefined }], [], live, "live"))
      .toEqual([expect.objectContaining({ id: body.id, provisional: false })]);
    expect(mergeThreadTranscriptItems([{ ...body, tool_round: 1 }], [],
      { ...live, content_kind: "tool_commentary", text: "different" }, "live")).toHaveLength(1);
  });

  it("orders the text fallback by the actual time, including fractional seconds", () => {
    const live = snapshot();
    live.items = [];
    live.text = "Done";
    for (const [start, saved, confirmed] of [[".1", ".15", true], [".15", ".1", false],
      [".100000002", ".100000001", false], [".1001", ".100100000", true]] as const) {
      live.call.started_at = `2026-08-24T00:00:00${start}Z`;
      const row = item({ source: "model", detail: live.text, created_at: `2026-08-24T00:00:00${saved}Z` });
      expect(mergeThreadTranscriptItems([row], [], live, "live")).toHaveLength(confirmed ? 1 : 2);
    }
  });

  it("bounds the DOM for a 10,000-item fixture and exposes source labels without color alone", () => {
    const items = Array.from({ length: 10_000 }, (_, index) => item({
      id: `event-${index + 1}`, canonical_id: `event-${index + 1}`, sequence: index + 1,
      title: `Fact ${index + 1}`,
    }));
    const { container } = render(<ThreadTranscript durableItems={items} hasOlder={false}
      isFetchingOlder={false} onLoadOlder={() => undefined} />);
    expect(container.querySelectorAll("[data-transcript-id]").length).toBeLessThanOrEqual(80);
    expect(screen.getAllByText("Harness fact").length).toBeGreaterThan(0);
    expect(screen.getByTestId("thread-transcript-viewport")).toHaveAttribute("tabindex", "0");
  });

  it("collapses long public content into a native keyboard-focusable disclosure", async () => {
    const long = item({ id: "model-long", canonical_id: "model-long", source: "model",
      kind: "model_update", activity_type: "message", verifiable: false,
      detail: "公开结果 ".repeat(180) });
    const { container } = render(<ThreadTranscript durableItems={[long]} hasOlder={false}
      isFetchingOlder={false} onLoadOlder={() => undefined} />);
    const summary = screen.getByText("Expand full content");
    const disclosure = container.querySelector("details.thread-transcript-disclosure");
    expect(disclosure).not.toHaveAttribute("open");
    summary.focus();
    expect(summary).toHaveFocus();
    await userEvent.click(summary);
    expect(disclosure).toHaveAttribute("open");
    expect(screen.getByText("Public model content")).toBeInTheDocument();
  });

  it("renders one clickable non-authorizing Web evidence presentation", () => {
    const citation = item({ id: "citation", canonical_id: "citation", kind: "tool_call",
      activity_type: "read", tool_name: "web_citation", web_evidence: {
        version: "web_evidence_presentation.v1", source_id: "source-1",
        snapshot_id: "snapshot-1", citation_id: "citation-1",
        url: "https://docs.example.com/report", title: "Fetched report", state: "partial",
        fetched_at: "2026-08-24T00:00:00Z", stale_at: "2099-08-25T00:00:00Z",
        digest: "a".repeat(64), partial: true, stale: false, citeable: true,
        untrusted: true, instruction_authorized: false,
      } });
    render(<ThreadTranscript durableItems={[citation]} hasOlder={false}
      isFetchingOlder={false} onLoadOlder={() => undefined} />);
    const link = screen.getByRole("link", { name: /Fetched report/u });
    expect(link).toHaveAttribute("href", "https://docs.example.com/report");
    expect(link).toHaveAttribute("target", "_blank");
    expect(link).toHaveAttribute("rel", "noopener noreferrer");
    expect(screen.getByText("partial")).toBeInTheDocument();
    expect(screen.getByRole("complementary", { name: "Web evidence source" })).toBeInTheDocument();
  });

  it("does not relabel an expired non-citeable failure as stale evidence", () => {
    const blocked = item({ id: "blocked-fetch", canonical_id: "blocked-fetch",
      kind: "tool_call", activity_type: "read", tool_name: "web_fetch", web_evidence: {
        version: "web_evidence_presentation.v1", source_id: "source-blocked",
        snapshot_id: "snapshot-blocked", citation_id: "",
        url: "https://docs.example.com/blocked", title: "Blocked report", state: "blocked",
        fetched_at: "2020-08-24T00:00:00Z", stale_at: "2020-08-25T00:00:00Z",
        digest: "b".repeat(64), partial: false, stale: false, citeable: false,
        untrusted: true, instruction_authorized: false,
      } });
    render(<ThreadTranscript durableItems={[blocked]} hasOlder={false}
      isFetchingOlder={false} onLoadOlder={() => undefined} />);
    expect(screen.getByText("blocked")).toBeInTheDocument();
    expect(screen.queryByText("stale")).not.toBeInTheDocument();
  });
});
