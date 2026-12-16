import type { ReactElement } from "react";
import type { RenderOptions } from "@testing-library/react";
import { LocaleProvider } from "../../lib/locale";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render as renderComponent, screen, waitFor, within } from "@testing-library/react";
import { useState } from "react";
import { APIRequestError, type APIClient } from "../../api/client";
import type { ThreadDetailView, ThreadMessageControlView, ThreadTranscriptItemView, WorkspaceView } from "../../api/types";
import { v2QueryKeys } from "../query-keys";
import { resetWorkspaceTabsMemoryCache } from "../workspace-tabs";
import { APPLICATION_PREVIEW_START_REQUEST, applicationPreviewRequestKey, type ApplicationPreviewRequest } from "../application-preview-request";
import { V2Conversation } from "./conversation";

vi.mock("../../hooks/use-run-event-stream", () => ({ useRunEventStream: () => ({ error: null, frames: [] }) }));
vi.mock("../../hooks/use-public-model-stream", () => ({ usePublicModelStream: () => ({ error: null, snapshot: null, status: "waiting" }) }));
vi.mock("./permission-control", () => ({ V2PermissionControl: () => null }));
vi.mock("./run-network-authority-control", () => ({ V2RunNetworkAuthorityControl: () => null }));
vi.mock("./model-route-control", () => ({ V2ModelRouteControl: () => null }));

afterEach(() => { cleanup(); resetWorkspaceTabsMemoryCache(); vi.restoreAllMocks(); });

function detail(threadID: string): ThreadDetailView {
  return { thread: { id: threadID, title: `Conversation ${threadID}`, status: "active",
    workspace_id: "workspace-1", composer_state: "ready" },
    last_run: { id: `run-${threadID}`, status: "completed" }, runs: [], mission: {},
  } as unknown as ThreadDetailView;
}

function fixture(submitThreadTurn = vi.fn<APIClient["submitThreadTurn"]>().mockResolvedValue({
  run_id: "run-started", steering: { id: "startup-message" },
} as ThreadMessageControlView)) {
  const client = { hasThreadControl: true, submitThreadTurn,
    get: vi.fn((path: string) => Promise.resolve(detail(path.split("/").at(-1)!))),
    getPage: vi.fn().mockResolvedValue({ items: [], page: { limit: 100 }, requestID: "fixture" }),
  } as unknown as APIClient;
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity }, mutations: { retry: false } } });
  function Harness() {
    const [threadID, setThreadID] = useState("thread-a");
    const [drafts, setDrafts] = useState<Record<string, string>>({ "thread-a": "保留我的已有要求" });
    return <QueryClientProvider client={queries}>
      <button onClick={() => setThreadID((current) => current === "thread-a" ? "thread-b" : "thread-a")} type="button">切换任务</button>
      <V2Conversation client={client} threadID={threadID} workspaces={[{ id: "workspace-1", name: "Workspace" }] as WorkspaceView[]}
        onArchive={vi.fn()} onManageModels={vi.fn()}
        draft={drafts[threadID] ?? ""} onDraftChange={(next, expected) => setDrafts((current) =>
          expected === undefined || current[threadID] === expected ? { ...current, [threadID]: next } : current)} />
    </QueryClientProvider>;
  }
  render(<Harness />);
  return { client, queries, submitThreadTurn };
}

async function requestStart() {
  fireEvent.click(await screen.findByRole("button", { name: "应用预览" }));
  fireEvent.click(await screen.findByRole("button", { name: "把启动要求放回草稿" }));
  return screen.findByRole("textbox", { name: "继续对话" });
}

function delivery(id: string, paths: string[], overrides: Partial<ThreadTranscriptItemView> = {}): ThreadTranscriptItemView {
  return { version: "thread_transcript.v1", id, canonical_id: id, durable_call_id: id, kind: "tool_call", tool_name: "present",
    activity_type: "delivery", status: "completed", durable: true, provisional: false, instruction_authorized: false,
    run_id: "run-thread-a", run_ordinal: 1, sequence: 2, source: "harness", stage: "result", title: "Presented",
    verifiable: true, created_at: "2026-11-25T00:00:00Z", presented_files: paths, ...overrides };
}

async function previewFixture(width: number) {
  vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(width);
  const { queries, client, submitThreadTurn } = fixture();
  const workspaceExplore = vi.fn(async (_workspace: string, path: string) => ({
    workspace_id: "worktree", kind: "file", entries: [], path, content: "<h1>Page</h1>", redaction_count: 0,
    returned_bytes: 13, total_bytes: 13, truncated: false, provenance: { source_kind: "workspace_file", content_sha256: "a".repeat(64) },
  }));
  Object.assign(client, { workspaceExplore, fileEditChangeSet: vi.fn().mockResolvedValue({ workspace_id: "worktree" }),
    getFullCDPSession: vi.fn(), postControl: vi.fn(), hasFullCDPSessionControl: true });
  const input = await screen.findByRole("textbox", { name: "继续对话" });
  input.focus();
  const publish = (items: ThreadTranscriptItemView[]) => act(() => {
    queries.setQueryData(v2QueryKeys.transcript("thread-a"), {
      pages: [{ items, page: { limit: 100 }, requestID: "preview" }], pageParams: [""],
    });
  });
  return { input, publish, client, queries, workspaceExplore, submitThreadTurn };
}

it("previews the delivered HTML in its Run's worktree without stealing the composer or reopening a dismissed tab", async () => {
  const { input, publish, client, workspaceExplore, submitThreadTurn } = await previewFixture(1320);
  const receipt = delivery("present-1", ["diagram.svg", "demo.html"]);
  publish([receipt]);
  const first = await screen.findByTitle("预览 demo.html");
  expect(input).toHaveFocus();
  expect(input).toHaveValue("保留我的已有要求");
  expect(client.fileEditChangeSet).toHaveBeenCalledWith("run-thread-a", expect.any(AbortSignal));
  expect(workspaceExplore).toHaveBeenCalledExactlyOnceWith("worktree", "demo.html", expect.any(AbortSignal), "static");
  expect(client.getFullCDPSession).not.toHaveBeenCalled();
  expect(client.postControl).not.toHaveBeenCalled();
  expect(submitThreadTurn).not.toHaveBeenCalled();
  publish([delivery("present-2", ["demo.html"])]);
  await waitFor(() => expect(screen.getByTitle("预览 demo.html")).not.toBe(first));
  expect(workspaceExplore).toHaveBeenCalledTimes(2);
  expect(screen.getAllByRole("tab", { name: "demo.html" })).toHaveLength(1);
  fireEvent.click(screen.getByRole("button", { name: "关闭文件面板" }));
  expect(screen.queryByTitle("预览 demo.html")).toBeNull();
  publish([delivery("present-2", ["demo.html"], { sequence: 3 })]);
  await screen.findByRole("link", { name: "demo.html" });
  expect(screen.queryByTitle("预览 demo.html")).toBeNull();
  expect(workspaceExplore).toHaveBeenCalledTimes(2);
});

it("does not open historical, failed or provisional deliveries over the current task", async () => {
  const { publish, workspaceExplore } = await previewFixture(1200);
  publish([delivery("old", ["old.html"], { run_id: "other-run" }),
    delivery("failed", ["failed.html"], { status: "failed" }),
    delivery("pending", ["pending.svg"], { durable: false, provisional: true })]);
  await screen.findByRole("link", { name: "old.html" });
  expect(screen.queryByRole("link", { name: "pending.svg" })).toBeNull();
  expect(screen.queryByRole("link", { name: "failed.html" })).toBeNull();
  expect(screen.getByText("文件交付失败")).toBeVisible();
  expect(workspaceExplore).not.toHaveBeenCalled();
  expect(document.querySelector("iframe")).toBeNull();
});

it("keeps narrow conversations usable and lets App preview open a delivered SVG without a service or CDP", async () => {
  const { input, publish, client, workspaceExplore } = await previewFixture(480);
  publish([delivery("small", ["art.svg"])]);
  await screen.findByRole("link", { name: "art.svg" });
  expect(input).toHaveFocus();
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(workspaceExplore).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "应用预览" }));
  expect(await screen.findByTitle("预览 art.svg")).toBeVisible();
  expect(screen.queryByRole("region", { name: "文件预览" })).not.toBeInTheDocument();
  expect(workspaceExplore).toHaveBeenCalledOnce();
  expect(client.getFullCDPSession).not.toHaveBeenCalled();
  expect(client.postControl).not.toHaveBeenCalled();
});

it("matches the active toolbar button to the visible delivery and toggles the same file tab", async () => {
  const { publish } = await previewFixture(1320);
  publish([delivery("one", ["page.html"])]);
  await screen.findByTitle("预览 page.html");
  const preview = screen.getByRole("button", { name: "应用预览" });
  const files = screen.getByRole("button", { name: "工作区文件" });
  expect(preview).toHaveAttribute("aria-pressed", "true");
  expect(files).toHaveAttribute("aria-pressed", "false");
  fireEvent.click(files);
  await waitFor(() => expect(files).toHaveAttribute("aria-pressed", "true"));
  expect(screen.queryByTitle("预览 page.html")).toBeNull();
  const view = within(screen.getByRole("group", { name: "文件视图" }));
  fireEvent.click(view.getByRole("button", { name: "预览" }));
  expect(preview).toHaveAttribute("aria-pressed", "true");
  fireEvent.click(view.getByRole("button", { name: "源码" }));
  expect(preview).toHaveAttribute("aria-pressed", "false");
  fireEvent.click(preview);
  await screen.findByTitle("预览 page.html");
  expect(screen.getAllByRole("tab", { name: "page.html" })).toHaveLength(1);
  fireEvent.click(preview);
  expect(screen.queryByTitle("预览 page.html")).toBeNull();
  expect(screen.getByRole("button", { name: "对话" })).toHaveAttribute("aria-pressed", "true");
});

it("keeps a medium conversation full width and opens the requested view of the same delivery", async () => {
  const { input, publish, workspaceExplore } = await previewFixture(700);
  publish([delivery("small", ["page.html"])]);
  await screen.findByRole("link", { name: "page.html" });
  expect(workspaceExplore).not.toHaveBeenCalled();
  const source = screen.getByRole("button", { name: "查看源码" });
  source.focus();
  fireEvent.click(source);
  const view = await screen.findByRole("group", { name: "文件视图" });
  expect(within(view).getByRole("button", { name: "源码" })).toHaveAttribute("aria-pressed", "true");
  expect(screen.queryByTitle("预览 page.html")).toBeNull();
  fireEvent.keyDown(document.activeElement!, { key: "Escape" });
  await waitFor(() => expect(source).toHaveFocus());
  const preview = screen.getByRole("link", { name: "page.html" });
  expect(preview).toHaveAccessibleDescription("预览");
  fireEvent.click(preview);
  expect(await screen.findByTitle("预览 page.html")).toBeVisible();
  fireEvent.keyDown(document.activeElement!, { key: "Escape" });
  await waitFor(() => expect(preview).toHaveFocus());
  expect(input).toHaveValue("保留我的已有要求");
});

it("returns to the original preview trigger on the first Escape after choosing a file", async () => {
  const { publish } = await previewFixture(480);
  publish([delivery("multi", ["page.html", "diagram.svg"])]);
  await screen.findByRole("link", { name: "page.html" });
  const opener = screen.getByRole("button", { name: "应用预览" });
  opener.focus();
  fireEvent.click(opener);
  const picker = await screen.findByRole("region", { name: "文件预览" });
  const pick = within(picker).getByRole("button", { name: "diagram.svg" });
  pick.focus();
  fireEvent.click(pick);
  expect(await screen.findByTitle("预览 diagram.svg")).toBeVisible();
  expect(document.activeElement).not.toBe(document.body);
  fireEvent.keyDown(document.activeElement!, { key: "Escape" });
  await waitFor(() => expect(opener).toHaveFocus());
  expect(screen.queryByRole("dialog")).toBeNull();
});

it.each([true, false])("opens a wide preview only after approval, delivery first = %s", async (early) => {
  const { publish, queries, workspaceExplore } = await previewFixture(1320);
  const run = { id: "run-thread-a", status: "running" };
  const key = v2QueryKeys.approvals(run.id);
  const receipt = delivery("race", ["app.html"]);
  act(() => {
    queries.setQueryData(v2QueryKeys.thread("thread-a"), { ...detail("thread-a"), active_run: run });
    queries.setQueryData(key, { run_id: run.id, items: [{ id: "approval-1", status: "pending", allowed_actions: [] }] });
  });
  if (early) {
    publish([receipt]);
    await screen.findByRole("link", { name: "app.html" });
    expect(workspaceExplore).not.toHaveBeenCalled();
  }
  act(() => { queries.setQueryData(key, { run_id: run.id, items: [] }); });
  if (!early) publish([receipt]);
  expect(await screen.findByTitle("预览 app.html")).toBeVisible();
  expect(workspaceExplore).toHaveBeenCalledOnce();
});

it("keeps the selected surface and lists a completed task's edited page when present was not called", async () => {
  const { publish, client, workspaceExplore } = await previewFixture(1200);
  const threadChanges = vi.fn().mockResolvedValue({ run_id: "run-thread-a", source_event_id: "final",
    files: [{ path: "old.html", destination_path: "updated.html", operation: "move", edit_ids: ["1"] },
      { path: "removed.svg", operation: "delete", edit_ids: ["2"] }] });
  Object.assign(client, { threadChanges });
  fireEvent.click(screen.getByRole("button", { name: "应用预览" }));
  const files = await screen.findByRole("region", { name: "文件预览" });
  publish([delivery("final", [], { kind: "model_update", source: "model", tool_name: undefined, detail: "已完成。",
    task: { id: "task-1", input_message_id: "input", state: "completed", change_source_event_id: "final", final_message_id: "final" } })]);
  const updated = await within(files).findByRole("button", { name: "updated.html" });
  expect(threadChanges).toHaveBeenCalledExactlyOnceWith("thread-a", "run-thread-a", "final", expect.any(AbortSignal));
  expect(within(files).queryByText("removed.svg")).toBeNull();
  expect(workspaceExplore).not.toHaveBeenCalled();
  fireEvent.click(updated);
  expect(await screen.findByTitle("预览 updated.html")).toBeVisible();
});

it("keeps browser settings and status requests out of ordinary chatting", async () => {
  const { client } = fixture();
  await screen.findByRole("textbox", { name: "继续对话" });
  expect(screen.queryByRole("region", { name: "浏览器画面" })).not.toBeInTheDocument();
  expect(screen.queryByRole("switch", { name: "允许联网" })).not.toBeInTheDocument();
  expect(vi.mocked(client.get).mock.calls.some(([path]) => /agent-browser|browser-network/u.test(path))).toBe(false);
});

it("returns the complete startup requirement to the existing draft without submitting or claiming startup", async () => {
  const { submitThreadTurn, queries } = fixture();
  const input = await requestStart();
  expect(input).toHaveValue(`保留我的已有要求\n\n${APPLICATION_PREVIEW_START_REQUEST}`);
  expect(submitThreadTurn).not.toHaveBeenCalled();
  expect(screen.getByText("启动要求已放回草稿，请确认后发送。")).toBeInTheDocument();
  expect(queries.getQueryData<ApplicationPreviewRequest>(applicationPreviewRequestKey("thread-a"))?.phase).toBe("draft");
  fireEvent.click(screen.getByRole("button", { name: "查看应用服务" }));
  fireEvent.click(await screen.findByRole("button", { name: "把启动要求放回草稿" }));
  expect(input).toHaveValue(`保留我的已有要求\n\n${APPLICATION_PREVIEW_START_REQUEST}`);
  expect(submitThreadTurn).not.toHaveBeenCalled();
});

it("waits only after the user sends and retains the exact accepted source across Thread changes", async () => {
  let resolve!: (result: ThreadMessageControlView) => void;
  const pending = new Promise<ThreadMessageControlView>((finish) => { resolve = finish; });
  const submit = vi.fn<APIClient["submitThreadTurn"]>(() => pending);
  const { queries } = fixture(submit);
  await requestStart();
  fireEvent.click(screen.getByRole("button", { name: "发送消息" }));
  await screen.findByText("正在提交启动要求，尚未确认服务是否启动。");
  expect(submit).toHaveBeenCalledWith("thread-a", {
    version: "thread_message_submission.v1", content: `保留我的已有要求\n\n${APPLICATION_PREVIEW_START_REQUEST}`,
  }, expect.any(String));
  fireEvent.click(screen.getByRole("button", { name: "切换任务" }));
  await screen.findByText("Conversation thread-b");
  await act(async () => { resolve({ run_id: "run-started", steering: { id: "startup-message" } } as ThreadMessageControlView); await pending; });
  await waitFor(() => expect(queries.getQueryData<ApplicationPreviewRequest>(applicationPreviewRequestKey("thread-a"))).toEqual(
    expect.objectContaining({ phase: "accepted", runID: "run-started", messageID: "startup-message" })));
  expect(screen.queryByText("启动要求已受理，正在等待受管理的后台服务记录。")).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "切换任务" }));
  await screen.findByText("启动要求已受理，正在等待受管理的后台服务记录。");
  fireEvent.click(screen.getByRole("button", { name: "查看应用服务" }));
  const panel = await screen.findByRole("dialog", { name: "应用预览" });
  expect(within(panel).getByText("尚未发现本次启动要求关联的后台服务，可回对话查看批准或执行结果。")).toBeInTheDocument();
});

it("keeps a rejected startup requirement in the draft and reports that it was not queued", async () => {
  const submit = vi.fn<APIClient["submitThreadTurn"]>().mockRejectedValue(new APIRequestError("当前执行不接受消息", "CONFLICT", 409, "rejected", false));
  fixture(submit);
  const input = await requestStart();
  fireEvent.click(screen.getByRole("button", { name: "发送消息" }));
  await screen.findByText("启动要求未入队，草稿已保留。");
  expect(input).toHaveValue(`保留我的已有要求\n\n${APPLICATION_PREVIEW_START_REQUEST}`);
  expect(submit).toHaveBeenCalledTimes(1);
});

it("keeps an unknown submission unconfirmed with its original key and draft", async () => {
  const submit = vi.fn<APIClient["submitThreadTurn"]>().mockRejectedValue(new Error("响应中断"));
  const { queries } = fixture(submit);
  const input = await requestStart();
  fireEvent.click(screen.getByRole("button", { name: "发送消息" }));
  await screen.findByText("启动要求的提交结果尚未确认，请核对原提交。");
  expect(input).toHaveValue(`保留我的已有要求\n\n${APPLICATION_PREVIEW_START_REQUEST}`);
  const request = queries.getQueryData<ApplicationPreviewRequest>(applicationPreviewRequestKey("thread-a"));
  expect(request).toEqual(expect.objectContaining({ phase: "unconfirmed" }));
  expect(request?.runID).toBeUndefined();
  expect(request?.messageID).toBeUndefined();
  expect(new Set(submit.mock.calls.map(([, , key]) => key))).toEqual(new Set([request?.operationKey]));
  fireEvent.click(screen.getByRole("button", { name: "查看应用服务" }));
  expect(await screen.findByRole("button", { name: "把启动要求放回草稿" })).toBeDisabled();
});

// Retain textarea coverage through the supported plain-text editing mode.
beforeEach(() => localStorage.setItem("universal-code.composer-plain-text", "true"));

function render(ui: ReactElement, options?: RenderOptions) {
  window.localStorage.setItem("universal-code.locale.v1", "zh-CN");
  return renderComponent(ui, { wrapper: LocaleProvider, ...options });
}
