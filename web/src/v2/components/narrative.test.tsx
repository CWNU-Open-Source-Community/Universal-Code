import { act, cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import type { APIClient } from "../../api/client";
import { projectThreadNarrative, type NarrativeEntry, type ThreadTranscriptActivityItem } from "../projection/narrative";
import { V2Narrative } from "./narrative";
import { ReplyMemoryProvider } from "../reply-memory";

const markdown = vi.hoisted(() => vi.fn(({ children }: { children: string }) => <p>{children}</p>));
vi.mock("react-markdown", () => ({ default: markdown }));
afterEach(() => { cleanup(); markdown.mockClear(); });
function taskReply(entry: NarrativeEntry): NarrativeEntry {
  return entry.kind === "assistant" ? { ...entry, task: { id: `task:${entry.id}`, inputMessageID: `input:${entry.id}`,
    runId: entry.runId ?? "run-1", state: entry.provisional ? "running" : "completed",
    finalMessageID: entry.provisional ? undefined : entry.id, finishedAt: entry.createdAt } } : entry;
}


it("shows stored message times with a full local date and timezone, without replacing missing timestamps", () => {
  const createdAt = "2026-10-21T09:16:43Z";
  const entries: NarrativeEntry[] = [
    { id: "user", kind: "user", text: "Request", createdAt, provisional: false },
    { id: "reply", kind: "assistant", text: "Reply", createdAt, provisional: false },
    { id: "missing", kind: "assistant", text: "Older reply", createdAt: "", provisional: false },
    { id: "invalid", kind: "assistant", text: "Invalid time", createdAt: "invalid", provisional: false },
    { id: "live", kind: "assistant", text: "Streaming", createdAt, provisional: true },
  ];
  const { container } = render(<V2Narrative client={{} as APIClient} entries={entries.map(taskReply)} threadID="thread" />);
  const times = container.querySelectorAll("time");
  expect(times).toHaveLength(2);
  for (const time of times) {
    expect(time).toHaveAttribute("datetime", "2026-10-21T09:16:43.000Z");
    expect(time.textContent).toMatch(/^\d{2}:\d{2}$/u);
    expect(time.title).toContain("2026");
    expect(time.title).toContain("43");
    expect(time).toHaveAccessibleName("Message time: " + time.title);
  }
});

it("copies and reuses processed user text, quotes only the selection, and branches from that input", async () => {
  const user = userEvent.setup();
  const writeText = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
  const onCompose = vi.fn(); const onBranch = vi.fn().mockResolvedValue(undefined);
  const entry: NarrativeEntry = { kind: "user", id: "queued-event", branchSourceID: "queued-event", status: "committed",
    text: "Keep the first part and quote this.", createdAt: "", provisional: false };
  const get = vi.fn().mockResolvedValue({ message_id: entry.id, content: entry.text });
  render(<V2Narrative client={{ get } as unknown as APIClient} entries={[taskReply(entry)]} threadID="thread" onCompose={onCompose} onBranch={onBranch} />);
  await user.click(screen.getByRole("button", { name: "Copy message" }));
  expect(writeText).toHaveBeenCalledWith(entry.text);
  await user.click(screen.getByRole("button", { name: "Reuse text in composer" }));
  expect(onCompose).toHaveBeenLastCalledWith(entry.text);
  const node = screen.getByText(entry.text).firstChild!;
  const range = document.createRange(); range.setStart(node, 24); range.setEnd(node, 34);
  window.getSelection()!.removeAllRanges(); window.getSelection()!.addRange(range);
  await user.click(screen.getByRole("button", { name: "Quote message" }));
  expect(onCompose).toHaveBeenLastCalledWith("> quote this\n\n");
  await user.click(screen.getByRole("button", { name: "Branch into new chat" }));
  expect(onBranch).toHaveBeenCalledWith("queued-event", expect.any(String));
  expect(screen.getByText(entry.text)).toBeInTheDocument();
});

it("renders only changing output while reusing a thousand historical Markdown rows", () => {
  const client = {} as APIClient;
  const history: NarrativeEntry[] = Array.from({ length: 1_000 }, (_, index) => ({
    id: `history-${index}`, kind: "assistant", text: `Historical ${index}`, createdAt: "", provisional: false,
  }));
  const live = (text: string): NarrativeEntry => ({ id: "live", kind: "assistant", text, createdAt: "", provisional: true });
  const view = render(<V2Narrative client={client} entries={[...history, live("First token")]} threadID="thread-1" />);
  expect(markdown).toHaveBeenCalledTimes(1_001);
  for (let revision = 1; revision <= 20; revision++) {
    view.rerender(<V2Narrative client={client} entries={[...history, live(`Token ${revision}`)]} threadID="thread-1" />);
  }
  expect(markdown).toHaveBeenCalledTimes(1_021);
  expect(screen.getByText("Token 20")).toBeInTheDocument();
  // A refetch can rebuild equal projection objects; Markdown still stays cached.
  view.rerender(<V2Narrative client={client} entries={history.map((entry) => ({ ...entry }))} threadID="thread-1" />);
  expect(markdown).toHaveBeenCalledTimes(1_021);
  const revised = history.map((entry, index) => index === 500 ? { ...entry, text: "Corrected durable answer" } : entry);
  view.rerender(<V2Narrative client={client} entries={revised} threadID="thread-1" />);
  expect(markdown).toHaveBeenCalledTimes(1_022);
  expect(screen.getByText("Corrected durable answer")).toBeInTheDocument();
});

it("loads the full stored user message for copy and reuse, and does not replace a failed load with its preview", async () => {
  const user = userEvent.setup();
  const writeText = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
  const full = "Original text ".repeat(1000) + "FINAL_REQUIREMENT";
  const get = vi.fn().mockResolvedValue({ message_id: "input", content: full });
  const onCompose = vi.fn();
  render(<V2Narrative client={{ get } as unknown as APIClient} entries={[{ id: "input", kind: "user", text: "Original text…",
    createdAt: "", provisional: false, status: "committed" }]} threadID="thread" onCompose={onCompose} />);
  expect(get).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "Copy message" }));
  expect(writeText).toHaveBeenCalledWith(full);
  await user.click(screen.getByRole("button", { name: "Reuse text in composer" }));
  expect(onCompose).toHaveBeenCalledExactlyOnceWith(full);
  get.mockRejectedValueOnce(new Error("Offline"));
  await user.click(screen.getByRole("button", { name: "Reuse text in composer" }));
  expect(screen.getByRole("alert")).toHaveTextContent("Offline");
  expect(onCompose).toHaveBeenCalledOnce();
});

const preview = "e\u0301👩‍💻" + "字".repeat(4090) + "…";
function reply(id: string, sequence: number, detail: string, patch: Partial<ThreadTranscriptActivityItem> = {}): ThreadTranscriptActivityItem {
  return { id, sequence, detail, title: "Answer", run_id: "run-1", run_ordinal: 1, created_at: "2026-10-22T00:00:00Z",
    source: "model", kind: "model_update", activity_type: "message", stage: "result", durable: true, provisional: false,
    version: "thread_transcript.v1", canonical_id: id, verifiable: false, instruction_authorized: false,
    task: { id: "task", input_message_id: "input", state: "completed", final_message_id: "final" }, ...patch };
}

it("reads only the saved final reply for whole-message actions and quotes selections locally", async () => {
  const user = userEvent.setup();
  const writeText = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
  const full = preview.slice(0, -1) + "完成\n最后一行";
  const get = vi.fn().mockResolvedValue({ message_id: "final", content: full });
  const onCompose = vi.fn();
  const entries = projectThreadNarrative([reply("progress", 1, preview), reply("final", 2, preview)]);
  const view = render(<V2Narrative client={{ get } as unknown as APIClient} entries={entries} threadID="thread" onCompose={onCompose} />);
  const node = within(view.container.querySelector<HTMLElement>(".v2-task-final")!).getByText(preview).firstChild!;
  const range = document.createRange(); range.setStart(node, 0); range.setEnd(node, "e\u0301👩‍💻".length);
  window.getSelection()!.removeAllRanges(); window.getSelection()!.addRange(range);
  await user.click(screen.getByRole("button", { name: "Quote message" }));
  expect(onCompose).toHaveBeenCalledExactlyOnceWith("> e\u0301👩‍💻\n\n");
  expect(get).not.toHaveBeenCalled();
  window.getSelection()!.removeAllRanges();
  await user.click(screen.getByRole("button", { name: "Copy response" }));
  expect(writeText).toHaveBeenCalledExactlyOnceWith(full);
  await user.click(screen.getByRole("button", { name: "Quote message" }));
  expect(onCompose).toHaveBeenLastCalledWith(`> ${full.replace("\n", "\n> ")}\n\n`);
  expect(get.mock.calls.map(([path]) => path)).toEqual(Array(2).fill("/threads/thread/messages/final"));
});

it("can load a saved reply on WebView2 without AbortSignal.throwIfAborted", async () => {
  const user = userEvent.setup();
  const writeText = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
  const get = vi.fn().mockResolvedValue({ message_id: "final", content: "Full reply" });
  const entries = projectThreadNarrative([reply("final", 1, preview)]);
  vi.stubGlobal("AbortController", class extends AbortController {
    constructor() {
      super();
      Object.defineProperties(this.signal, { throwIfAborted: { value: undefined }, reason: { value: undefined } });
    }
  });
  try {
    render(<V2Narrative client={{ get } as unknown as APIClient} entries={entries} threadID="thread" />);
    await user.click(screen.getByRole("button", { name: "Copy response" }));
    expect(writeText).toHaveBeenCalledExactlyOnceWith("Full reply");
  } finally {
    vi.unstubAllGlobals();
  }
});

it("restores an explicitly opened full reply on return without reading another chat's message", async () => {
  const user = userEvent.setup();
  const get = vi.fn().mockResolvedValue({ message_id: "final", content: preview.slice(0, -1) + "last paragraph" });
  const client = { get } as unknown as APIClient;
  const show = (thread: string, original = preview, connection = client) =>
    <ReplyMemoryProvider client={connection}>
      <V2Narrative key={thread} client={connection} threadID={thread}
        entries={projectThreadNarrative([reply("final", 1, original)])} />
    </ReplyMemoryProvider>;
  const view = render(show("first"));
  const open = () => screen.getByRole("button", { name: "View full reply" });
  await user.click(open());
  expect(await screen.findByText(/last paragraph/)).toBeInTheDocument();
  view.rerender(show("second"));
  expect(open()).toBeEnabled();
  view.rerender(show("first"));
  expect(screen.getByText(/last paragraph/)).toBeInTheDocument();
  view.rerender(show("first", preview.replace("字", "文")));
  expect(open()).toBeEnabled();
  view.rerender(show("first"));
  expect(screen.getByText(/last paragraph/)).toBeInTheDocument();
  view.rerender(show("first", preview, { get } as unknown as APIClient));
  expect(open()).toBeEnabled();
  expect(get).toHaveBeenCalledTimes(1);
});

it("does not remember a failed or abandoned expansion", async () => {
  const user = userEvent.setup();
  let finish!: (v: { message_id: string; content: string }) => void;
  const get = vi.fn().mockRejectedValueOnce(new Error("offline"))
    .mockImplementationOnce(() => new Promise((resolve) => { finish = resolve; }))
    .mockResolvedValue({ message_id: "final", content: "confirmed" });
  const client = { get } as unknown as APIClient;
  const show = (visible: boolean) => <ReplyMemoryProvider client={client}>
    {visible && <V2Narrative client={client} threadID="first" entries={projectThreadNarrative([reply("final", 1, preview)])} />}
  </ReplyMemoryProvider>;
  const view = render(show(true));
  const open = () => screen.getByRole("button", { name: "View full reply" });
  await user.click(open());
  expect(await screen.findByRole("alert")).toHaveTextContent("Could not load");
  view.rerender(show(false));
  view.rerender(show(true));
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  await user.click(open());
  view.rerender(show(false));
  expect(get.mock.calls[1][2].aborted).toBe(true);
  await act(async () => finish({ message_id: "final", content: "late answer" }));
  view.rerender(show(true));
  await user.click(open());
  expect(await screen.findByText("confirmed")).toBeInTheDocument();
  expect(get).toHaveBeenCalledTimes(3);
});

it("evicts old full replies without truncating the open message or exceeding the retention budget", async () => {
  const user = userEvent.setup();
  const large = "a".repeat(510_000);
  const get = vi.fn().mockResolvedValue({ message_id: "final", content: large });
  const client = { get } as unknown as APIClient;
  const show = (threadID: string) => <ReplyMemoryProvider client={client}>
    <V2Narrative client={client} threadID={threadID} entries={projectThreadNarrative([reply("final", 1, preview)])} />
  </ReplyMemoryProvider>;
  const view = render(show("first"));
  const open = () => screen.getByRole("button", { name: "View full reply" });
  await user.click(open());
  view.rerender(show("second"));
  await user.click(open());
  view.rerender(show("first"));
  expect(open()).toBeEnabled();
  view.rerender(show("second"));
  expect(view.container.textContent).toContain(large);
  view.rerender(show("third"));
  get.mockResolvedValueOnce({ message_id: "final", content: large + large });
  await user.click(open());
  expect(view.container.textContent).toContain(large + large);
  view.rerender(show("second"));
  expect(view.container.textContent).toContain(large);
  view.rerender(show("third"));
  expect(open()).toBeEnabled();
  expect(get).toHaveBeenCalledTimes(3);
});

it("does not resolve receipt, temporary or untruncated text as a saved preview", () => {
  for (const row of [
    reply("receipt", 1, preview, { activity_type: "delivery", kind: "plan", source: "harness" }),
    reply("delivery", 1, preview, { activity_type: "delivery" }),
    reply("stream", 1, preview, { provisional: true }),
    reply("local", 1, preview, { durable: false }),
    reply("fits", 1, "字".repeat(4096)),
    reply("short", 1, "A pause…"),
  ]) {
    const [entry] = projectThreadNarrative([row]);
    expect(entry.kind).toBe("assistant");
    expect(entry).not.toHaveProperty("previewParts");
  }
});

it("restores only truncated saved contributors in an interrupted reply, preserving order and duplicate suppression", async () => {
  const user = userEvent.setup();
  const writeText = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
  const task = { id: "task", input_message_id: "input", state: "interrupted" as const };
  const short = "👩‍💻".repeat(900) + "…"; // Over 4096 UTF-16 units, under 4096 code points.
  const prefix = preview.slice(0, -1);
  const first = prefix + "第一条";
  const different = prefix + "不同的结尾";
  const bodies: Record<string, string> = { first, duplicate: "\n" + first + "  ", different,
    ending: first + "\n\n" + different, last: prefix + "末段" };
  const entries = projectThreadNarrative([
    reply("first", 1, preview, { task }), reply("first", 2, preview, { task }),
    reply("duplicate", 3, preview, { task }), reply("different", 4, preview, { task }),
    reply("ending", 5, preview, { task }), reply("middle", 6, short, { task }),
    reply("last", 7, preview, { task }), reply("end", 8, "End.", { task }),
  ]);
  expect(entries[0]).toMatchObject({ text: [preview, short, preview, "End."].join("\n\n"),
    messageIDs: ["first", "first", "duplicate", "different", "ending", "middle", "last", "end"] });
  const get = vi.fn(async (path: string) => {
    const message_id = path.split("/").at(-1)!;
    return { message_id, content: bodies[message_id] };
  });
  render(<V2Narrative client={{ get } as unknown as APIClient} entries={entries} threadID="thread" />);
  expect(get).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "Copy response" }));
  expect(writeText).toHaveBeenCalledExactlyOnceWith([first, different, short, bodies.last, "End."].join("\n\n"));
  expect(get.mock.calls.map(([path]) => path.split("/").at(-1))).toEqual(["first", "duplicate", "different", "ending", "last"]);
});

it("never copies a failed preview or inserts a previous thread's late quote", async () => {
  const user = userEvent.setup();
  const writeText = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
  const onCompose = vi.fn();
  let finish!: () => void;
  const pending = new Promise((resolve) => { finish = () => resolve({ message_id: "final", content: "From first" }); });
  const get = vi.fn().mockResolvedValueOnce({ message_id: "other", content: "Wrong" })
    .mockRejectedValueOnce(new Error("Offline")).mockReturnValueOnce(pending);
  const client = { get } as unknown as APIClient;
  const entries = projectThreadNarrative([reply("final", 1, preview)]);
  const tree = (threadID: string) => <V2Narrative client={client} entries={entries} threadID={threadID} onCompose={onCompose} />;
  const view = render(tree("first"));
  await user.click(screen.getByRole("button", { name: "Copy response" }));
  expect(writeText).not.toHaveBeenCalled();
  expect(screen.getByRole("alert")).toHaveTextContent("identity did not match");
  await user.click(screen.getByRole("button", { name: "Quote message" }));
  expect(screen.getByRole("alert")).toHaveTextContent("Offline");
  await user.click(screen.getByRole("button", { name: "Quote message" }));
  view.rerender(tree("second"));
  expect(get.mock.calls[2][2].aborted).toBe(true);
  await act(async () => finish());
  expect(onCompose).not.toHaveBeenCalled();
});

it("copies the full reply and branches from its final durable event with icon actions", async () => {
  const user = userEvent.setup();
  const writeText = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
  let finish!: () => void;
  const onBranch = vi.fn(() => new Promise<void>((resolve) => { finish = resolve; }));
  const entry: NarrativeEntry = { id: "first-event", branchSourceID: "last-event", kind: "assistant",
    text: "**Full answer**\n\nSecond part", createdAt: "", provisional: false };
  render(<V2Narrative client={{} as APIClient} entries={[taskReply(entry)]} threadID="thread-1" onBranch={onBranch} />);

  const copy = screen.getByRole("button", { name: "Copy response" });
  const branch = screen.getByRole("button", { name: "Branch into new chat" });
  expect(copy.querySelector("svg")).not.toBeNull();
  expect(branch.querySelector("svg")).not.toBeNull();
  await user.click(copy);
  expect(writeText).toHaveBeenCalledWith(entry.text);
  expect(screen.getByRole("button", { name: "Response copied" })).toBeInTheDocument();
  await user.dblClick(branch);
  expect(onBranch).toHaveBeenCalledExactlyOnceWith("last-event", expect.stringMatching(/^thread-branch-/u));
  expect(screen.getByRole("button", { name: "Creating new chat…" })).toBeDisabled();
  await act(async () => finish());
  expect(screen.getByRole("button", { name: "Branch into new chat" })).toBeEnabled();
});

it("retains the same branch request when retrying a failed response", async () => {
  const user = userEvent.setup();
  const onBranch = vi.fn().mockRejectedValueOnce(new Error("Connection lost")).mockResolvedValue(undefined);
  render(<V2Narrative client={{} as APIClient} entries={[taskReply({ id: "reply", branchSourceID: "source-event", kind: "assistant",
    text: "Answer", createdAt: "", provisional: false })]} threadID="thread-1" onBranch={onBranch} />);
  await user.click(screen.getByRole("button", { name: "Branch into new chat" }));
  expect(screen.getByRole("alert")).toHaveTextContent("Connection lost");
  await user.click(screen.getByRole("button", { name: "Branch into new chat" }));
  expect(onBranch.mock.calls[1]).toEqual(onBranch.mock.calls[0]);
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
});

it("waits for a saved reply before exposing branch actions", () => {
  const client = {} as APIClient;
  const onBranch = vi.fn();
  const entry: NarrativeEntry = { id: "reply", kind: "assistant", text: "Streaming", createdAt: "", provisional: true };
  const view = render(<V2Narrative client={client} entries={[taskReply(entry)]} threadID="thread-1" onBranch={onBranch} />);
  expect(screen.queryByRole("button")).not.toBeInTheDocument();
  view.rerender(<V2Narrative client={client} entries={[taskReply({ ...entry, provisional: false })]} threadID="thread-1" onBranch={onBranch} />);
  expect(screen.getByRole("button", { name: "Branch into new chat" })).toBeDisabled();
});

it("keeps model identities out of message footers", () => {
  const entries: NarrativeEntry[] = [
    { id: "reply", kind: "assistant", text: "Attributed reply", model: "anthropic / test-model",
      createdAt: "2026-10-28T00:00:00Z", provisional: false },
    { id: "bare", kind: "assistant", text: "Unattributed reply", createdAt: "2026-10-28T00:00:00Z", provisional: false },
  ];
  const { container } = render(<V2Narrative client={{} as APIClient} entries={entries} threadID="thread" />);
  const badges = container.querySelectorAll(".v2-assistant-model");
  expect(badges).toHaveLength(0);
  expect(screen.queryByText("anthropic / test-model")).not.toBeInTheDocument();
  const streaming: NarrativeEntry[] = [
    { id: "live", kind: "assistant", text: "Streaming", model: "anthropic / test-model",
      createdAt: "2026-10-28T00:00:00Z", provisional: true },
  ];
  cleanup();
  const live = render(<V2Narrative client={{} as APIClient} entries={streaming} threadID="thread" />);
  expect(live.container.querySelectorAll(".v2-assistant-model")).toHaveLength(0);
});
