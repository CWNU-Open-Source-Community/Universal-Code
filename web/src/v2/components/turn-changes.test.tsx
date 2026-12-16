import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { APIClient } from "../../api/client";
import type { ThreadChangeSummary } from "../../api/thread-changes";
import type { NarrativeEntry } from "../projection/narrative";
import { V2Narrative } from "./narrative";
import { V2TurnChanges } from "./turn-changes";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function changes(overrides: Partial<ThreadChangeSummary> = {}): ThreadChangeSummary {
  return { version: "thread_change_summary.v1", thread_id: "thread-1", run_id: "run-1", source_event_id: "first-reply",
    change_scope: "recorded_file_edits", file_count: 5, additions: 5, deletions: 5, counts_available: true, partial: false, reasons: [],
    files: ["web/src/chat.tsx", "web/src/theme.css", "README.md", "long/path/with-many-directories/messages.ts", "tests/chat.test.ts"].map((path, index) => ({
      workspace_id: "workspace-1", path, operation: "replace", additions: 1, deletions: 1, counts_available: true,
      diff: `--- a/${path}\n+++ b/${path}\n@@ -1 +1 @@\n-old ${index}\n+new ${index}\n`, diff_truncated: false, edit_ids: [`edit-${index}`],
    })), ...overrides };
}

function show(get: ReturnType<typeof vi.fn<(...args: unknown[]) => unknown>>, files: string[][] = [], onOpenFile = vi.fn()) {
  const client = new APIClient("read-token");
  vi.stubGlobal("fetch", vi.fn(async (input: string, init: RequestInit) => {
    const url = new URL(input, window.location.origin);
    const data = await get(url.pathname.replace(/^\/api\/v1/u, ""),
      Object.fromEntries(url.searchParams), init.signal);
    return new Response(JSON.stringify({ version: "api.v1", request_id: "turn-changes", data }),
      { headers: { "Content-Type": "application/json" } });
  }));
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const task = { id: "input-1", inputMessageID: "input-1", runId: "run-1", state: "completed" as const,
    finalMessageID: "first-reply", changeSourceEventID: "first-reply" };
  const receipts: NarrativeEntry[] = files.map((paths, index) => ({
    id: `receipt-${index}`, kind: "files", task, files: paths, runId: "run-1", createdAt: "",
  }));
  return render(<QueryClientProvider client={queryClient}>
    <V2Narrative client={client} threadID="thread-1" onOpenFile={onOpenFile} entries={[...receipts,
      { id: "first-reply", branchSourceID: "last-reply", changeSourceID: "first-reply",
        kind: "assistant", runId: "run-1", text: "Implemented the changes.", createdAt: "", provisional: false, task }]} />
  </QueryClientProvider>);
}

it("shows three files, expands the rest and opens the selected net diff with keyboard focus restored", async () => {
  const user = userEvent.setup();
  const get = vi.fn().mockResolvedValue(changes());
  show(get);
  const summary = await screen.findByRole("region", { name: "Changes in this turn" });
  expect(get).toHaveBeenCalledWith("/threads/thread-1/changes", { source_event_id: "first-reply" }, expect.any(AbortSignal));
  expect(within(summary).getAllByRole("listitem")).toHaveLength(3);
  expect(within(summary).getByText("5 files edited")).toBeInTheDocument();
  await user.click(within(summary).getByRole("button", { name: "Show 2 more files" }));
  expect(within(summary).getAllByRole("listitem")).toHaveLength(5);
  const file = within(summary).getByRole("button", { name: /tests\/chat.test.ts/u });
  await user.click(file);
  const dialog = screen.getByRole("dialog", { name: "Changes in this turn" });
  expect(within(dialog).getByText("+new 4")).toBeInTheDocument();
  expect(within(dialog).queryByText("+new 0")).not.toBeInTheDocument();
  await user.click(within(dialog).getByRole("button", { name: /web\/src\/chat.tsx/u }));
  expect(within(dialog).getByText("+new 0")).toBeInTheDocument();
  await user.keyboard("{Escape}");
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(file).toHaveFocus();
  await user.click(within(summary).getByRole("button", { name: "Show fewer files" }));
  expect(within(summary).getAllByRole("listitem")).toHaveLength(3);
});

it("hides the card for a reply with no recorded net changes", async () => {
  const get = vi.fn().mockResolvedValue(changes({ files: [], file_count: 0, additions: 0, deletions: 0 }));
  const view = show(get);
  await waitFor(() => expect(view.container.querySelector(".v2-turn-changes-slot")).toBeNull());
  expect(screen.queryByRole("region", { name: "Changes in this turn" })).not.toBeInTheDocument();
  expect(get).toHaveBeenCalledOnce();
});

it("keeps unavailable counts distinct from zero and explains hidden sensitive diffs", async () => {
  const user = userEvent.setup();
  const summary = changes();
  summary.files[0] = { ...summary.files[0], counts_available: false, diff: "", reason: "secrets_redacted" };
  summary.counts_available = false;
  summary.partial = true;
  show(vi.fn().mockResolvedValue(summary));
  const card = await screen.findByRole("region", { name: "Changes in this turn" });
  expect(within(card).queryByText("Counts unavailable")).toBeNull();
  expect(within(card).queryByText("+0")).toBeNull();
  expect(within(card).getByText("Some change details are unavailable")).toBeInTheDocument();
  await user.click(within(card).getByRole("button", { name: "View changes" }));
  expect(within(screen.getByRole("dialog")).getByText("Counts unavailable")).toBeInTheDocument();
  expect(screen.getByText("This file contains sensitive content. Its diff and line counts are hidden.")).toBeInTheDocument();
  expect(screen.queryByLabelText("Code diff")).not.toBeInTheDocument();
});

it("rejects another reply's summary and retries without replacing the source identity", async () => {
  const user = userEvent.setup();
  const get = vi.fn().mockResolvedValueOnce(changes({ run_id: "another-run" })).mockResolvedValue(changes());
  show(get);
  await screen.findByText("Could not load this turn’s changes");
  expect(screen.queryByText("5 files edited")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Retry" }));
  await screen.findByText("5 files edited");
  expect(get.mock.calls[1][1]).toEqual({ source_event_id: "first-reply" });
});

it.each([true, false])("offers one result after the answer with preview, source and diff, has receipts = %s", async (presented) => {
  const user = userEvent.setup();
  const onOpenFile = vi.fn();
  const summary = changes();
  const file = { ...summary.files[0], path: "index.html" };
  show(vi.fn().mockResolvedValue({ ...summary, files: [file], file_count: 1, additions: 1, deletions: 1 }),
    presented ? [[file.path], [file.path]] : [], onOpenFile);
  const review = await screen.findByRole("button", { name: "View changes" });
  const link = screen.getByRole("link", { name: file.path });
  expect(screen.getAllByText(file.path)).toHaveLength(1);
  expect(screen.queryByText("1 file edited")).toBeNull();
  expect(link).toHaveAccessibleDescription("Preview");
  expect(link.closest("li")).toContainElement(review);
  expect(review).toHaveTextContent("+1−1");
  expect(screen.queryByRole("button", { name: "Preview" })).toBeNull();
  expect(screen.getByText("Implemented the changes.").compareDocumentPosition(link) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  await user.click(link);
  expect(onOpenFile).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ path: file.path, runID: "run-1", view: "preview", triggerElement: link }));
  const source = screen.getByRole("button", { name: "View source" });
  await user.click(source);
  expect(onOpenFile).toHaveBeenLastCalledWith(expect.objectContaining({ path: file.path, runID: "run-1", view: "source", triggerElement: source }));
  await user.click(review);
  expect(within(screen.getByRole("dialog")).getByText("+new 0")).toBeVisible();
  await user.keyboard("{Escape}");
  expect(review).toHaveFocus();
});

it.each([true, false])("keeps redacted changes reviewable without promoting them to preview, has receipt = %s", async (presented) => {
  const summary = changes();
  const file = { ...summary.files[0], path: "private.html", diff: "", counts_available: false, reason: "secrets_redacted" };
  show(vi.fn().mockResolvedValue({ ...summary, files: [file], file_count: 1, counts_available: false, partial: true }), presented ? [[file.path]] : []);
  expect(await screen.findByRole("button", { name: "View changes" })).toBeVisible();
  expect(screen.queryByText("Preview")).toBeNull();
  expect(screen.queryByRole("link", { name: file.path })).toBeNull();
});

it("merges same-named files by full destination path and opens their original diffs in receipt order", async () => {
  const user = userEvent.setup();
  const summary = changes();
  const deepPath = "examples/reports/very-long-parent-directory-with-a-shared-name/index.html";
  const files = [{ ...summary.files[0], path: "other/index.html" },
    { ...summary.files[1], path: "old.html", operation: "move", destination_path: deepPath },
    { ...summary.files[2], path: "notes.txt" }];
  const open = vi.fn();
  show(vi.fn().mockResolvedValue({ ...summary, files, file_count: files.length }),
    [[deepPath, deepPath], ["other/index.html", "notes.txt"]], open);
  const card = await screen.findByRole("region", { name: "Changes in this turn" });
  const rows = within(card).getAllByRole("listitem");
  expect(rows).toHaveLength(3);
  expect(rows[0]).toHaveAttribute("data-conv-entry-key", "receipt-0");
  expect(rows[1]).toHaveAttribute("data-conv-entry-key", "receipt-1");
  expect(within(rows[0]).getByText("index.html")).toBeVisible();
  expect(within(rows[0]).getByText(deepPath.slice(0, deepPath.lastIndexOf("/")))).toBeVisible();
  await user.click(within(rows[0]).getByRole("link", { name: deepPath }));
  expect(open).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ path: deepPath, view: "preview" }));
  await user.click(within(rows[0]).getByRole("button", { name: /View changes old.html → examples/u }));
  expect(within(screen.getByRole("dialog")).getByText("+new 1")).toBeVisible();
  await user.keyboard("{Escape}");
  expect(within(rows[2]).queryByText("Preview")).toBeNull();
  expect(within(rows[2]).queryByRole("button", { name: "View source" })).toBeNull();
  expect(within(rows[2]).getByRole("link", { name: "notes.txt" })).toBeVisible();
});

it("keeps the original receipt and source trigger mounted when a failed summary is retried", async () => {
  const user = userEvent.setup();
  const summary = changes();
  const file = { ...summary.files[0], path: "app.svg", counts_available: false };
  const get = vi.fn().mockRejectedValueOnce(new Error("offline")).mockResolvedValue({
    ...summary, files: [file], file_count: 1, counts_available: false,
  });
  show(get, [[file.path]]);
  const link = screen.getByRole("link", { name: file.path });
  const source = screen.getByRole("button", { name: "View source" });
  await user.click(await screen.findByRole("button", { name: "Retry" }));
  const review = await screen.findByRole("button", { name: "View changes" });
  expect(screen.getByRole("link", { name: file.path })).toBe(link);
  expect(screen.getByRole("button", { name: "View source" })).toBe(source);
  expect(review).toHaveTextContent(/^Changes$/u);
});

it("keeps recorded files available with no net changes", async () => {
  const get = vi.fn().mockResolvedValue(changes({ files: [], file_count: 0 }));
  show(get, [["index.html"]]);
  await waitFor(() => expect(get).toHaveBeenCalledOnce());
  expect(screen.getByRole("link", { name: "index.html" })).toBeVisible();
  expect(screen.queryByRole("button", { name: "View changes" })).toBeNull();
});

it.each([
  { files: ["index.html", "plot.svg"] },
  { files: ["a.txt", "b.txt", "c.txt", "index.html"] },
  { files: ["a.txt", "b.txt", "c.txt", "d.txt", "index.html"] },
])("shows one changed file once and keeps its review and undo visible among deliveries $files", async ({ files }) => {
    const user = userEvent.setup();
    const summary = changes({ file_count: 1, files: [{ ...changes().files[0], path: "index.html" }] });
    const client = { threadChanges: async () => summary, hasWorkspaceCheckpointControl: true, undoThreadChanges: vi.fn() } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient()}>
      <V2TurnChanges client={client} threadID="thread-1" runID="run-1" sourceEventID="first-reply"
        deliveries={[{ id: "files", files }]} onOpenFile={vi.fn()} />
    </QueryClientProvider>);
    const review = await screen.findByRole("button", { name: "View changes" });
    const changed = screen.getByRole("link", { name: "index.html" }).closest("li")!;
    expect(screen.queryByText("1 file edited")).toBeNull();
    expect(changed).toContainElement(review);
    expect(changed).toContainElement(screen.getByRole("button", { name: "Undo this turn’s changes" }));
    if (files.length > 4) {
      expect(screen.getAllByRole("listitem")).toHaveLength(4);
      await user.click(screen.getByRole("button", { name: "Show 1 more file" }));
      expect(screen.getAllByRole("listitem")).toHaveLength(5);
      expect(screen.getByRole("link", { name: "c.txt" })).toBeVisible();
      expect(screen.getByRole("button", { name: "View changes" })).toBe(review);
    } else {
      expect(screen.getAllByRole("listitem")).toHaveLength(files.length);
      expect(screen.queryByRole("button", { name: /^Show .* more files?$/u })).toBeNull();
    }
  },
);

it.each(["preview", "source", "elsewhere"])("keeps keyboard focus when a late summary redacts a file, focus on %s", async (view) => {
  let resolve!: (response: ThreadChangeSummary) => void;
  const pending = new Promise<ThreadChangeSummary>((finish) => { resolve = finish; });
  const path = "site/index.html";
  const open = vi.fn();
  show(vi.fn().mockReturnValue(pending), [[path, "notes.txt"]], open);
  const link = screen.getByRole("link", { name: path });
  const source = screen.getByRole("button", { name: "View source" });
  const other = screen.getByRole("link", { name: "notes.txt" });
  (view === "source" ? source : link).focus();
  if (view === "elsewhere") other.focus();

  const file = { ...changes().files[0], path, counts_available: false, diff: "", reason: "secrets_redacted" };
  resolve(changes({ files: [file], file_count: 1, counts_available: false, partial: true }));
  const review = await screen.findByRole("button", { name: "View changes" });
  expect(link).not.toBeInTheDocument();
  expect(source).not.toBeInTheDocument();
  expect(view === "elsewhere" ? other : review).toHaveFocus();
  expect(open).not.toHaveBeenCalled();
});

it.each(["preview", "source"])("keeps the third receipt's %s trigger focused when a later file gains review", async (view) => {
  const user = userEvent.setup();
  const open = vi.fn();
  let resolve!: (response: ThreadChangeSummary) => void;
  const pending = new Promise<ThreadChangeSummary>((finish) => { resolve = finish; });
  const path = "site/plot.svg";
  show(vi.fn().mockReturnValue(pending), [["a.txt", "b.txt", path, "other/index.html", "index.html"]], open);
  const link = screen.getByRole("link", { name: path });
  const source = screen.getByRole("button", { name: "View source" });
  const trigger = view === "source" ? source : link;
  trigger.focus();
  await user.keyboard("{Enter}");
  expect(open).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ path, view, triggerElement: trigger }));
  resolve(changes({ file_count: 1, files: [{ ...changes().files[0], path: "index.html" }] }));
  await screen.findByRole("button", { name: "View changes" });
  expect(trigger).toHaveFocus();
  expect(screen.getByRole("link", { name: path })).toBe(link);
  expect(within(link.closest("li")!).getByRole("button", { name: "View source" })).toBe(source);
  expect(screen.getByRole("link", { name: "index.html" })).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Show 1 more file" }));
  expect(screen.getByRole("link", { name: "other/index.html" })).toBeVisible();
  expect(trigger).toBeInTheDocument();
});

it.each(["index.html", "notes-with-a-very-long-name-that-needs-line-breaks-or-ellipsis.txt"])(
  "keeps review and undo grouped and restores focus after undoing %s", async (path) => {
    const user = userEvent.setup();
    const queryClient = new QueryClient();
    const summary = changes({ file_count: 1, files: [{ ...changes().files[0], path, additions: 731, deletions: 34 }] });
    const client = {
      hasWorkspaceCheckpointControl: true, threadChanges: async () => summary,
      undoThreadChanges: async (_thread: string, _run: string, _event: string, confirm: boolean) => ({
        state: confirm ? "completed" : "available", restored_paths: [], remaining_paths: [], conflicts: [],
      }),
    } as unknown as APIClient;
    render(<QueryClientProvider client={queryClient}>
      <V2TurnChanges client={client} threadID="thread-1" runID="run-1" sourceEventID="first-reply"
        deliveries={[]} onOpenFile={vi.fn()} />
    </QueryClientProvider>);
    const review = await screen.findByRole("button", { name: "View changes" });
    const undo = screen.getByRole("button", { name: "Undo this turn’s changes" });
    expect(review.parentElement).toBe(undo.parentElement);
    await user.click(undo);
    await user.click(await screen.findByRole("button", { name: "Confirm undo" }));
    await screen.findByRole("heading", { name: "This turn’s changes were undone" });
    await user.keyboard("{Escape}");
    expect(undo).toHaveFocus();
    expect(undo).toHaveAttribute("aria-disabled", "true");
    expect(screen.queryByRole("link", { name: path })).toBeNull();
    await user.click(screen.getByText(path));
    expect(await screen.findByRole("dialog", { name: "Changes in this turn" })).toBeVisible();
  },
);
