import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactElement } from "react";
import { act, cleanup, fireEvent, render as renderComponent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { APIRequestError, type APIClient } from "../api/client";
import type { ThreadView, WorkspaceView } from "../api/types";
import { useConnectionStore } from "../state/connection";
import { mcpServer } from "../test/extension-onboarding-fixtures";
import { LocaleProvider, useLocale } from "../lib/locale";
import { V2Workbench } from "./app";
import * as desktopBridge from "../lib/desktop-bridge";
import { v2FileReferenceKey } from "./components/file-context";
import { useFileEditLeaveEntry } from "../components/file-edit-drafts";
import * as desktopSharedBrowser from "../lib/desktop-shared-browser";
import { draftSharedBrowserAdoption, rememberDraftSharedBrowser } from "./shared-browser-session";

function render(ui: ReactElement) {
  return renderComponent(<LocaleProvider>{ui}</LocaleProvider>);
}

function LocaleSwitch() {
  const { locale, setLocale } = useLocale();
  return <button onClick={() => setLocale(locale === "zh-CN" ? "en-US" : "zh-CN")} type="button">Switch test language</button>;
}

const branchNavigation = vi.hoisted(() => ({
  complete: undefined as ((thread: ThreadView) => void) | undefined, dirtyFile: false,
  detail: "ready" as "ready" | "loading" | "error",
}));

vi.mock("./components/conversation", () => ({
  V2Conversation: ({ threadID, recordsRequested = false, draft, onDraftChange, reviewEntry, onBranchCreated }: {
    threadID: string;
    recordsRequested?: boolean;
    draft: string;
    onDraftChange: (value: string) => void;
    reviewEntry?: { threadID: string; runID: string };
    onBranchCreated?: (thread: ThreadView) => void;
  }) => {
    branchNavigation.complete = onBranchCreated;
    useFileEditLeaveEntry({ path: "README.md", dirty: branchNavigation.dirtyFile, busy: false, canSave: false,
      save: async () => undefined, keep: () => { branchNavigation.dirtyFile = false; }, discard: vi.fn() });
    if (branchNavigation.detail === "loading") return <div className="v2-main-loading">正在打开对话…</div>;
    if (branchNavigation.detail === "error") return <div className="v2-main-error">无法打开对话</div>;
    return (
    <section data-testid="v2-conversation" data-records-requested={recordsRequested}>{threadID}
      <div className="v2-composer">
        <textarea aria-label="任务草稿 fixture" value={draft} onChange={(event) => onDraftChange(event.target.value)} />
      </div>
      {reviewEntry && <output aria-label="Requested GitHub review">{`${reviewEntry.threadID}:${reviewEntry.runID}`}</output>}
    </section>
    );
  },
}));

const workspace: WorkspaceView = {
  id: "workspace-first-turn",
  name: "First turn workspace",
  created_at: "2026-08-29T00:00:00Z",
};

const createdThread: ThreadView = {
  id: "thread-created-from-first-turn",
  title: "First turn",
  workspace_id: workspace.id,
  mission_id: "mission-created-from-first-turn",
  active_run_id: "run-created-from-first-turn",
  last_run_id: "run-created-from-first-turn",
  protocol_version: "thread.v1",
  composer_state: "ready",
  status: "active",
  version: 1,
  created_at: "2026-08-29T00:00:00Z",
  updated_at: "2026-08-29T00:00:00Z",
};

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, reject, resolve };
}

const selectableModelCatalog = (provider = "fixture-provider", model = "fixture-model") => ({
  protocol_version: "model_route_catalog.v1",
  generation: 1,
  routes: [{ provider_id: provider, provider_name: provider, model,
	definition_revision: 1, enabled: true, credential_status: "configured",
	qualification_status: "available", harness_ready: true, selectable: true,
	unavailable_reason: "", default_for_routes: ["code"],
	vision_capability: { state: "unknown", source: "unknown" } }],
});

const readyModelCatalog = () => vi.fn().mockResolvedValue(selectableModelCatalog());

afterEach(() => {
  branchNavigation.complete = undefined;
  branchNavigation.dirtyFile = false;
  branchNavigation.detail = "ready";
  cleanup();
  useConnectionStore.getState().disconnect();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  window.history.replaceState({}, "", "/");
  window.localStorage.clear();
});

function navigationClient() {
  return { hasThreadControl: true,
    getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace] : [createdThread],
      page: { limit: 100 }, requestID: path })),
    get: vi.fn(() => new Promise(() => undefined)),
    createThread: vi.fn(), submitThreadTurn: vi.fn(), executeRun: vi.fn(), transitionThread: vi.fn(),
  } as unknown as APIClient;
}

function expectNoNavigationWrites(client: APIClient) {
  for (const call of [client.createThread, client.submitThreadTurn, client.executeRun, client.transitionThread]) {
    expect(call).not.toHaveBeenCalled();
  }
}

describe("V2Workbench adjacent chat navigation", () => {
  it.each([false, true])("preserves drafts, clears unread only after an accepted switch and stops at edges (unsaved file: %s)", async (dirtyFile) => {
    branchNavigation.dirtyFile = dirtyFile;
    const other = { ...createdThread, id: "thread-next", title: "Next conversation" };
    const scope = `ds1_${"7".repeat(64)}`;
    useConnectionStore.getState().setHealth({ status: "ok", api_version: "api.v1", app_version: "fixture", schema_version: 216, data_store_id: scope });
    const storageKey = `v2_recovery.v1:${encodeURIComponent(window.location.origin)}:${encodeURIComponent("/api/v1")}:${scope}:reply-read-state`;
    localStorage.setItem(storageKey, JSON.stringify({ version: "v2_recovery.v1", value: { cursor: "known-feed", threads: {
      [other.id]: { pending: [], seen: [], manualUnread: true },
    } } }));
    window.history.replaceState({}, "", `#/threads/${createdThread.id}`);
    const client = Object.assign(navigationClient(), { baseURL: "/api/v1" });
    vi.mocked(client.getPage).mockImplementation(async (path: string) => ({
      items: path === "/workspaces" ? [workspace] : [createdThread, other], page: { limit: 100 }, requestID: path,
    }) as never);
    vi.mocked(client.get).mockResolvedValue({ version: "thread_reply_updates.v1", data_store_id: scope, cursor: "known-feed", has_more: false, items: [] });
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2Workbench client={client} /></QueryClientProvider>);
    const nextRow = await screen.findByRole("button", { name: other.title });
    expect(nextRow).toHaveAccessibleDescription(expect.stringContaining("未读"));
    const press = (direction: "Left" | "Right") => {
      const event = new KeyboardEvent("keydown", { key: direction === "Left" ? "{" : "}", code: `Bracket${direction}`, ctrlKey: true, shiftKey: true, cancelable: true });
      fireEvent(window, event);
      expect(event.defaultPrevented).toBe(true);
    };
    const draft = () => screen.getByRole("textbox", { name: "任务草稿 fixture" });
    fireEvent.change(draft(), { target: { value: "Draft for the first chat" } });
    press("Left");
    expect(window.location.hash).toBe(`#/threads/${createdThread.id}`);
    press("Right");
    if (dirtyFile) {
      expect(window.location.hash).toBe(`#/threads/${createdThread.id}`);
      expect(nextRow).toHaveAccessibleDescription(expect.stringContaining("未读"));
      fireEvent.click(screen.getByRole("button", { name: "继续编辑" }));
      expect(window.location.hash).toBe(`#/threads/${createdThread.id}`);
      expect(nextRow).toHaveAccessibleDescription(expect.stringContaining("未读"));
      press("Right");
      await userEvent.click(screen.getByRole("button", { name: "保留草稿" }));
      await waitFor(() => expect(window.location.hash).toBe(`#/threads/${other.id}`));
    }
    expect(window.location.hash).toBe(`#/threads/${other.id}`);
    expect(nextRow).not.toHaveAccessibleDescription(expect.stringContaining("未读"));
    expect(draft()).toHaveValue("");
    fireEvent.change(draft(), { target: { value: "Draft for the next chat" } });
    press("Right");
    expect(window.location.hash).toBe(`#/threads/${other.id}`);
    press("Left");
    expect(draft()).toHaveValue("Draft for the first chat");
    press("Right");
    expect(draft()).toHaveValue("Draft for the next chat");
    expectNoNavigationWrites(client);
  });

  it("keeps search, settings, history and a new chat in place", async () => {
    await import("./components/settings");
    window.history.replaceState({}, "", `#/threads/${createdThread.id}`);
    const client = navigationClient();
    vi.mocked(client.getPage).mockImplementation(async (path: string) => ({
      items: path === "/workspaces" ? [workspace] : [createdThread, { ...createdThread, id: "thread-next", title: "Next conversation" }],
      page: { limit: 100 }, requestID: path,
    }) as never);
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2Workbench client={client} /></QueryClientProvider>);
    await screen.findByRole("button", { name: "Next conversation" });
    const stays = () => {
      const before = window.location.hash;
      const event = new KeyboardEvent("keydown", { key: "}", code: "BracketRight", ctrlKey: true, shiftKey: true, cancelable: true });
      fireEvent(window, event);
      expect(window.location.hash).toBe(before);
      expect(event.defaultPrevented).toBe(false);
    };
    fireEvent.keyDown(window, { key: "k", code: "KeyK", ctrlKey: true });
    expect(screen.getByRole("searchbox", { name: "搜索对话" })).toBeInTheDocument();
    stays();
    fireEvent.click(screen.getByRole("button", { name: "搜索" }));
    fireEvent.keyDown(window, { key: ",", code: "Comma", ctrlKey: true });
    await screen.findByRole("heading", { name: "常规", level: 1 });
    stays();
    fireEvent.click(screen.getByRole("button", { name: "返回应用" }));
    const history = await screen.findByRole("button", { name: "历史记录" });
    expect(window.location.hash).toBe(`#/threads/${createdThread.id}`);
    fireEvent.click(history);
    expect(window.location.hash).toBe("#/history");
    stays();
    fireEvent.keyDown(window, { key: "o", code: "KeyO", ctrlKey: true, shiftKey: true });
    expect(window.location.hash).toBe("#/new");
    stays();
    expectNoNavigationWrites(client);
  });
});

it("lets the move picker recover when the first project page never loaded", async () => {
  const user = userEvent.setup();
  const current = { ...createdThread, execution_state: "idle", project_workspace_id: workspace.id, project_assignment_version: 1 };
  let attempts = 0;
  const client = { ...navigationClient(), getPage: vi.fn(async (path: string) => {
    if (path !== "/workspaces") return { items: [current], page: { limit: 100 } };
    if (++attempts === 1) throw new Error("Page unavailable");
    return { items: [workspace], page: { limit: 100 } };
  }) } as unknown as APIClient;
  window.history.replaceState({}, "", `#/threads/${current.id}`);
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <V2Workbench client={client} /></QueryClientProvider>);
  await user.click(await screen.findByRole("button", { name: "移动 First turn 到项目" }));
  const dialog = within(screen.getByRole("dialog", { name: "移动到项目" }));
  expect(dialog.getByRole("combobox")).toHaveValue(workspace.id);
  await user.click(await dialog.findByRole("button", { name: "重试加载项目" }));
  expect(await dialog.findByRole("option", { name: workspace.name })).toHaveProperty("selected", true);
  expect(dialog.getByRole("button", { name: "移动" })).toBeDisabled();
  expect(attempts).toBe(2);
});

it("pages and retries move destinations inside the sidebar picker without changing the current project", async () => {
  const user = userEvent.setup();
  const current = { ...createdThread, execution_state: "idle", project_workspace_id: "project-101", project_assignment_version: 4 };
  const projects = Array.from({ length: 102 }, (_, i) => ({ ...workspace, id: `project-${i + 1}`, name: `Project ${i + 1}` }));
  const secondPage = deferred<void>();
  const cursors: string[] = [];
  const client = { ...navigationClient(), baseURL: "/api/v1",
    getPage: vi.fn(async (path: string, _params: unknown, cursor: string) => {
      if (path !== "/workspaces") return { items: [current], page: { limit: 100 } };
      cursors.push(cursor);
      if (!cursor) return { items: projects.slice(0, 100), page: { limit: 100, next_cursor: "more" } };
      if (cursors.length === 2) throw new Error("Page unavailable");
      await secondPage.promise;
      return { items: projects.slice(100), page: { limit: 100 } };
    }),
    moveThreadToProject: vi.fn(() => new Promise(() => undefined)),
  } as unknown as APIClient;
  window.history.replaceState({}, "", `#/threads/${current.id}`);
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <V2Workbench client={client} /></QueryClientProvider>);
  await user.click(await screen.findByRole("button", { name: "移动 First turn 到项目" }));
  const dialog = within(screen.getByRole("dialog", { name: "移动到项目" }));
  const picker = dialog.getByRole("combobox", { name: "目标项目" });
  const confirm = dialog.getByRole("button", { name: "移动" });
  expect(picker).toHaveValue(current.project_workspace_id);
  expect(dialog.getByRole("option", { name: /project-101/ })).toHaveProperty("selected", true);
  expect(confirm).toBeDisabled();
  expect(cursors).toEqual([""]);
  await user.click(dialog.getByRole("button", { name: "加载更多项目" }));
  await user.click(await dialog.findByRole("button", { name: "重试加载项目" }));
  expect(dialog.getByRole("button", { name: "正在加载项目" })).toBeDisabled();
  expect(picker).toHaveValue(current.project_workspace_id);
  await act(async () => secondPage.resolve());
  expect(await dialog.findByRole("option", { name: "Project 101" })).toHaveValue(current.project_workspace_id);
  expect(dialog.getAllByRole("option")).toHaveLength(103);
  expect(dialog.queryByRole("button", { name: "加载更多项目" })).not.toBeInTheDocument();
  expect(cursors).toEqual(["", "more", "more"]);
  expect(confirm).toBeDisabled();
  await user.selectOptions(picker, "project-102");
  expect(client.moveThreadToProject).not.toHaveBeenCalled();
  await user.click(confirm);
  await waitFor(() => expect(client.moveThreadToProject).toHaveBeenCalledWith(current.id, "project-102", 4, expect.any(String)));
});

it.each([false, true])("moves the text draft while retaining a late file reference: %s", async (lateUpload) => {
  const storeID = `ds1_${"d".repeat(64)}`;
  const prefix = `v2_recovery.v1:${encodeURIComponent(window.location.origin)}:${encodeURIComponent("/api/v1")}:${storeID}:`;
  const save = (key: string, value: unknown) => localStorage.setItem(prefix + encodeURIComponent(key),
    JSON.stringify({ version: "v2_recovery.v1", value }));
  let current = { ...createdThread, execution_state: "idle" as const, project_workspace_id: workspace.id, project_assignment_version: 1 };
  const destination = { ...workspace, id: "workspace-destination", name: "Destination" };
  save(`draft:thread:${current.id}`, "Keep this text");
  useConnectionStore.getState().setHealth({ status: "ok", api_version: "api.v1",
    app_version: "fixture", schema_version: 216, data_store_id: storeID });
  window.history.replaceState({}, "", `#/threads/${current.id}`);
  const move = deferred<Awaited<ReturnType<APIClient["moveThreadToProject"]>>>();
  const client = { baseURL: "/api/v1", hasThreadControl: true,
    getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace, destination] : [current],
      page: { limit: 100 }, requestID: path })),
    get: vi.fn(async () => ({ thread: current })), moveThreadToProject: vi.fn(() => move.promise),
  } as unknown as APIClient;
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <V2Workbench client={client} /></QueryClientProvider>);
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "移动 First turn 到项目" }));
  await user.selectOptions(screen.getByRole("combobox", { name: "目标项目" }), destination.id);
  await user.click(screen.getByRole("button", { name: "移动" }));
  await waitFor(() => expect(client.moveThreadToProject).toHaveBeenCalledTimes(1));
  const files = [{ id: "late-file", path: "notes.txt", digest: "a".repeat(64), partial: false, redacted: false }];
  if (lateUpload) {
    const scope = { key: `thread:${current.id}`, workspaceID: workspace.id };
    save(`draft-document:${JSON.stringify([scope.key, scope.workspaceID])}:upload-complete`, {
      version: "v2_draft_document.v1", scope, branchID: "upload-complete", ownerID: "upload-window", seq: 1,
      bases: {}, snapshot: { text: "Keep this text", files, images: [] },
    });
  }
  current = { ...current, workspace_id: destination.id, project_workspace_id: destination.id, project_assignment_version: 2 };
  await act(async () => { move.resolve({ thread: current, replayed: false }); });
  const drafts = Object.entries(localStorage).filter(([key]) => key.startsWith(prefix))
    .map(([, value]) => JSON.parse(value).value).filter((value) => value?.version === "v2_draft_document.v1");
  expect(drafts.find((value) => value.scope.workspaceID === destination.id)?.snapshot)
    .toMatchObject({ text: "Keep this text", files: [] });
  if (lateUpload) expect(drafts.some((value) => value.scope.workspaceID === workspace.id &&
    value.snapshot.text === "" && value.snapshot.files[0]?.id === "late-file")).toBe(true);
  expect(window.location.hash).toBe(`#/threads/${current.id}`);
});

describe("V2Workbench resource navigation", () => {
  it.each(["#/threads/thread-removed/inspector", "#/new/inspector/runs/run-removed", "#/new/settings/inspector"])(
    "ignores removed saved navigation %s and restores the ordinary selected task", async (saved) => {
      const scope = `ds1_${"8".repeat(64)}`;
      useConnectionStore.getState().setHealth({ status: "ok", api_version: "api.v1", app_version: "fixture", schema_version: 216, data_store_id: scope });
      useConnectionStore.getState().selectThread(createdThread.id);
      const key = `v2_recovery.v1:${encodeURIComponent(window.location.origin)}:${encodeURIComponent("/api/v1")}:${scope}:route`;
      localStorage.setItem(key, JSON.stringify({ version: "v2_recovery.v1", value: saved }));
      const client = Object.assign(navigationClient(), { baseURL: "/api/v1" });
      render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <V2Workbench client={client} /></QueryClientProvider>);
      expect(await screen.findByTestId("v2-conversation")).toHaveAttribute("data-records-requested", "false");
      expect(window.location.hash).toBe(`#/threads/${createdThread.id}`);
      expect(useConnectionStore.getState().selectedThreadID).toBe(createdThread.id);
      expectNoNavigationWrites(client);
    },
  );
  it.each([
    "#/new/inspector", "#/threads/thread-old/inspector/runs/run-old", "#/new/settings/inspector",
    "/legacy", "/legacy/runs/run-old", "/legacy/threads/thread-old#/threads/thread-current",
  ])("rejects the removed address %s without selecting its task or resource", async (url) => {
    useConnectionStore.getState().selectThread("stale-selected-thread");
    window.history.replaceState({}, "", url);
    const client = navigationClient();
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2Workbench client={client} /></QueryClientProvider>);
    expect(await screen.findByRole("alert")).toHaveTextContent("任务地址无法识别");
    expect(screen.queryByTestId("v2-conversation")).not.toBeInTheDocument();
    expect(useConnectionStore.getState().selectedThreadID).toBe("");
    expectNoNavigationWrites(client);
  });

  it.each([
    ["#/runs/run-history", "返回历史记录", "#/history"],
    ["#/sessions/session-history", "返回历史记录", "#/history"],
    [`#/threads/${createdThread.id}/runs/run-history`, "返回对话", `#/threads/${createdThread.id}/records`],
    [`#/threads/${createdThread.id}/sessions/session-history`, "返回对话", `#/threads/${createdThread.id}/records`],
  ])("returns %s to its explicit source", async (source, button, target) => {
    window.history.replaceState({ v2NavigationIndex: 9 }, "", source);
    const historyBack = vi.spyOn(window.history, "back");
    const client = navigationClient();
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2Workbench client={client} /></QueryClientProvider>);
    await userEvent.setup().click(await screen.findByRole("button", { name: button }, { timeout: 5_000 }));
    expect(window.location.hash).toBe(target);
    expect(historyBack).not.toHaveBeenCalled();
    if (target.endsWith("/records")) expect(await screen.findByTestId("v2-conversation")).toHaveAttribute("data-records-requested", "true");
    else expect(await screen.findByRole("heading", { name: "历史记录" })).toBeVisible();
    expectNoNavigationWrites(client);
  });

  it.each([["run", "运行记录"], ["session", "会话记录"]])("restores a %s search, scroll and row only on return to its history entry", async (kind, label) => {
    window.history.replaceState({}, "", "#/history");
    const user = userEvent.setup();
    const client = navigationClient();
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2Workbench client={client} /></QueryClientProvider>);
    await user.click(await screen.findByRole("button", { name: label }));
    const input = screen.getByRole("searchbox", { name: `搜索${label}` });
    const search = " FIRST turn ";
    await user.type(input, search);
    const record = { name: `打开${label} ${createdThread.id}` };
    const row = await screen.findByRole("button", record);
    row.closest("main")!.scrollTop = 172;
    row.focus();
    await user.keyboard("{Enter}");
    expect(window.location.hash).toBe(`#/${kind}s/${createdThread.id}`);
    expect(window.history.state).toEqual({ v2NavigationIndex: 1, v2PreviousHash: "#/history" });
    await user.click(await screen.findByRole("button", { name: "返回历史记录" }, { timeout: 5_000 }));
    const restored = await screen.findByRole("button", record);
    expect(window.location.hash).toBe("#/history");
    expect(restored).toHaveFocus();
    expect(restored.closest("main")!.scrollTop).toBe(172);
    expect(screen.getByRole("searchbox", { name: `搜索${label}` })).toHaveValue(search);
    await user.keyboard("{Enter}");
    await user.click(screen.getByRole("button", { name: "历史记录" }));
    await screen.findByRole("heading", { name: "历史记录" });
    expect(screen.queryByRole("searchbox", { name: `搜索${label}` })).not.toBeInTheDocument();
    expectNoNavigationWrites(client);
  });

  it.each([
    ["Run pause requires a quiescent Supervisor boundary", "FAILED_PRECONDITION", "还有未结束的操作"],
    ["Thread lifecycle requires terminal Sessions to stop", "FAILED_PRECONDITION", "先关闭这个对话中的终端"],
    ["Thread lifecycle requires command runtime Jobs to stop", "FAILED_PRECONDITION", "命令仍在运行"],
    ["Run lifecycle control requires no active execution lease", "CONFLICT", "任务仍在执行"],
    ["internal database failure", "INTERNAL", "暂时无法归档"],
  ])("explains an archive blocker inside the dialog and clears it on cancel (%s)", async (message, code, hint) => {
    window.history.replaceState({}, "", `#/threads/${createdThread.id}`);
    const client = navigationClient();
    vi.mocked(client.transitionThread).mockRejectedValueOnce(new APIRequestError(message, code, 409));
    const user = userEvent.setup();
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2Workbench client={client} /></QueryClientProvider>);
    async function openArchive() {
      await user.click(await screen.findByRole("button", { name: "First turn 聊天选项" }));
      await user.click(screen.getByRole("menuitem", { name: "归档 First turn" }));
      return within(screen.getByRole("dialog", { name: "归档这个对话？" }));
    }
    const dialog = await openArchive();
    await user.click(dialog.getByRole("button", { name: "归档" }));
    expect(await dialog.findByRole("alert")).toHaveTextContent(hint);
    expect(screen.queryByText(message)).not.toBeInTheDocument();
    expect(document.querySelector('.v2-toast[role="alert"]')).toBeNull();
    await user.click(dialog.getByRole("button", { name: "取消" }));
    expect((await openArchive()).queryByRole("alert")).not.toBeInTheDocument();
    expect(client.transitionThread).toHaveBeenCalledTimes(1);
  });

  it("refreshes a stale conversation and waits for confirmation before retrying archive", async () => {
    window.history.replaceState({}, "", `#/threads/${createdThread.id}`);
    const client = navigationClient();
    const user = userEvent.setup();
    const updated = { ...createdThread, version: 2 };
    vi.mocked(client.transitionThread)
      .mockRejectedValueOnce(new APIRequestError("Thread lifecycle version changed", "CONFLICT", 409))
      .mockResolvedValueOnce({ version: "thread_lifecycle.v1", capability_grant: false,
        thread: { ...updated, status: "archived", version: 3 } });
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2Workbench client={client} /></QueryClientProvider>);
    await user.click(await screen.findByRole("button", { name: "First turn 聊天选项" }));
    await user.click(screen.getByRole("menuitem", { name: "归档 First turn" }));
    const dialog = within(screen.getByRole("dialog", { name: "归档这个对话？" }));
    vi.mocked(client.getPage).mockImplementation(async (path: string) => ({
      items: path === "/workspaces" ? [workspace] : [updated], page: { limit: 100 }, requestID: path,
    }) as never);
    await user.click(dialog.getByRole("button", { name: "归档" }));
    expect(await dialog.findByRole("alert")).toHaveTextContent("对话状态已变化");
    expect(client.transitionThread).toHaveBeenCalledTimes(1);
    await user.click(dialog.getByRole("button", { name: "归档" }));
    expect(client.transitionThread).toHaveBeenLastCalledWith(createdThread.id, "archive",
      { version: "thread_lifecycle.v1", expected_version: 2 }, expect.any(String));
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "归档这个对话？" })).not.toBeInTheDocument());
  });

  it("keeps a restored manual unread marker until an explicit sidebar click, including the current chat", async () => {
    const scope = `ds1_${"9".repeat(64)}`;
    useConnectionStore.getState().setHealth({ status: "ok", api_version: "api.v1", app_version: "fixture", schema_version: 216, data_store_id: scope });
    const key = `v2_recovery.v1:${encodeURIComponent(window.location.origin)}:${encodeURIComponent("/api/v1")}:${scope}:reply-read-state`;
    localStorage.setItem(key, JSON.stringify({ version: "v2_recovery.v1", value: { cursor: "known-feed", threads: {
      [createdThread.id]: { pending: [], seen: [], manualUnread: true },
    } } }));
    window.history.replaceState({}, "", `#/threads/${createdThread.id}`);
    const client = Object.assign(navigationClient(), { baseURL: "/api/v1" });
    vi.mocked(client.get).mockResolvedValue({ version: "thread_reply_updates.v1", data_store_id: scope, cursor: "known-feed", has_more: false, items: [] });
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2Workbench client={client} /></QueryClientProvider>);
    const row = await screen.findByRole("button", { name: createdThread.title });
    await waitFor(() => expect(client.get).toHaveBeenCalledWith("/threads/reply-updates", { limit: 100, cursor: "known-feed" }, expect.any(AbortSignal)));
    expect(row).toHaveAccessibleDescription(expect.stringContaining("未读"));
    const user = userEvent.setup();
    await user.click(row);
    expect(row).not.toHaveAccessibleDescription(expect.stringContaining("未读"));
    expect(window.location.hash).toBe(`#/threads/${createdThread.id}`);
    await user.click(screen.getByRole("button", { name: "First turn 聊天选项" }));
    await user.click(screen.getByRole("menuitem", { name: "标为未读" }));
    expect(row).toHaveAccessibleDescription(expect.stringContaining("未读"));
    await user.click(row);
    expect(row).not.toHaveAccessibleDescription(expect.stringContaining("未读"));
    expectNoNavigationWrites(client);
  });

  it("offers the new branch without replacing a chat selected while branching", async () => {
    const otherThread = { ...createdThread, id: "thread-other", title: "Other conversation" };
    const branched = { ...createdThread, id: "thread-branch", title: "Branched conversation" };
    window.history.replaceState({}, "", `#/threads/${createdThread.id}`);
    const client = navigationClient();
    vi.mocked(client.getPage).mockImplementation(async (path: string) => ({
      items: path === "/workspaces" ? [workspace] : [createdThread, otherThread],
      page: { limit: 100 }, requestID: path,
    }) as never);
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2Workbench client={client} /></QueryClientProvider>);
    const user = userEvent.setup();
    await screen.findByTestId("v2-conversation");
    const completeSourceBranch = branchNavigation.complete!;
    await user.click(await screen.findByRole("button", { name: "Other conversation" }));
    await user.type(screen.getByRole("textbox", { name: "任务草稿 fixture" }), "Keep this draft");
    act(() => completeSourceBranch(branched));
    expect(window.location.hash).toBe(`#/threads/${otherThread.id}`);
    expect(screen.getByRole("textbox", { name: "任务草稿 fixture" })).toHaveValue("Keep this draft");
    await user.click(screen.getByRole("button", { name: "打开已创建的对话" }));
    expect(window.location.hash).toBe(`#/threads/${branched.id}`);
    expect(screen.getByRole("textbox", { name: "任务草稿 fixture" })).toHaveValue("");
    expectNoNavigationWrites(client);
  });

  it("opens the source task's GitHub delivery tool from connections while retaining the task draft", async () => {
    // Exercise navigation after the settings chunk is ready, independent of CI module-load time.
    await import("./components/settings");
    window.history.replaceState({}, "", `#/threads/${createdThread.id}`);
    const client = navigationClient();
    vi.mocked(client.get).mockResolvedValue({ thread: createdThread,
      active_run: { id: "run-current" }, last_run: { id: "run-current" },
      runs: [{ ordinal: 1, run: { id: "run-current" } }] });
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2Workbench client={client} /></QueryClientProvider>);
    const user = userEvent.setup();
    await user.type(await screen.findByRole("textbox", { name: "任务草稿 fixture" }), "等待连接设置后继续的草稿");
    await user.click(screen.getByRole("button", { name: "连接与环境" }));
    const githubEntry = await screen.findByRole("button", { name: /GitHub 连接与审阅/u });
    await waitFor(() => expect(githubEntry).toBeEnabled());
    await user.click(githubEntry);
    expect(await screen.findByLabelText("Requested GitHub review")).toHaveTextContent(`${createdThread.id}:run-current`);
    expect(window.location.hash).toBe(`#/threads/${createdThread.id}`);
    expect(screen.getByRole("textbox", { name: "任务草稿 fixture" })).toHaveValue("等待连接设置后继续的草稿");
    expectNoNavigationWrites(client);
  });
  it("closes the narrow navigation drawer after new-task and settings navigation while retaining the draft", async () => {
    vi.stubGlobal("matchMedia", vi.fn((query: string) => ({
      matches: query === "(max-width: 720px)", media: query,
      addEventListener: vi.fn(), removeEventListener: vi.fn(),
      addListener: vi.fn(), removeListener: vi.fn(), dispatchEvent: vi.fn(), onchange: null,
    })));
    window.history.replaceState({}, "", `#/threads/${createdThread.id}`);
    const client = { hasThreadControl: true, getPage: vi.fn(async (path: string) => ({
      items: path === "/workspaces" ? [workspace] : [createdThread],
      page: { limit: 100 }, requestID: path,
    })) } as unknown as APIClient;
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={queryClient}><V2Workbench client={client} /></QueryClientProvider>);
    const user = userEvent.setup();
    await screen.findByTestId("v2-conversation");
    const expectDrawerClosed = () => {
      expect(screen.queryByRole("button", { name: "关闭侧栏" })).not.toBeInTheDocument();
      expect(screen.getByRole("button", { name: "显示侧栏" })).toHaveAttribute("aria-pressed", "false");
    };
    const product = screen.getByTestId("v2-conversation").closest(".v2-product-surface");
    await user.click(screen.getByRole("textbox", { name: "任务草稿 fixture" }));
    await user.keyboard("{Control>}b{/Control}");
    expect(screen.getByRole("button", { name: "隐藏侧栏" })).toHaveFocus();
    expect(product).toHaveAttribute("inert");
    await user.keyboard("{Escape}");
    expectDrawerClosed();
    expect(product).not.toHaveAttribute("inert");
    expect(screen.getByRole("button", { name: "显示侧栏" })).toHaveFocus();
    await user.click(screen.getByRole("button", { name: "显示侧栏" }));
    await user.click(within(screen.getByRole("navigation", { name: "对话导航" })).getByRole("button", { name: "新对话" }));
    expectDrawerClosed();
    await user.click(screen.getByRole("button", { name: "接入项目" }));
    expect(screen.getByRole("dialog", { name: "创建项目" })).toBeInTheDocument();
    await user.keyboard("{Escape}");
    const editor = screen.getByRole("textbox", { name: "开始新对话" });
    await user.type(editor, "窄窗口中的项目需求");
    await user.click(screen.getByRole("button", { name: "显示侧栏" }));
    await user.keyboard("{Control>}{Shift>}i{/Shift}{/Control}");
    expectDrawerClosed();
    await waitFor(() => expect(editor).toHaveFocus());
    await user.click(screen.getByRole("button", { name: "显示侧栏" }));
    await user.click(screen.getByRole("button", { name: "接入模型" }));
    expect(await screen.findByRole("heading", { name: "模型" })).toBeInTheDocument();
    expectDrawerClosed();
    await user.click(screen.getByRole("button", { name: "显示侧栏" }));
    await user.click(screen.getByRole("button", { name: "常规" }));
    expect(screen.getByRole("heading", { name: "常规", level: 1 })).toBeInTheDocument();
    expectDrawerClosed();
    await user.click(screen.getByRole("button", { name: "显示侧栏" }));
    await user.click(screen.getByRole("button", { name: "返回应用" }));
    expect(await screen.findByRole("textbox", { name: "开始新对话" })).toHaveValue("窄窗口中的项目需求");
    expectDrawerClosed();
    await user.click(screen.getByRole("button", { name: "显示侧栏" }));
    await user.click(screen.getByRole("button", { name: "设置" }));
    expect(screen.getByRole("heading", { name: "常规", level: 1 })).toBeInTheDocument();
    expectDrawerClosed();
    await user.click(screen.getByRole("button", { name: "显示侧栏" }));
    await user.click(screen.getByRole("button", { name: "返回" }));
    expect(await screen.findByRole("textbox", { name: "开始新对话" })).toHaveValue("窄窗口中的项目需求");
    expectDrawerClosed();
  });

  it("automatically collapses the sidebar when squeezed to narrow width and restores it when widened", async () => {
    let narrowListener: ((event: MediaQueryListEvent) => void) | undefined;
    vi.stubGlobal("matchMedia", vi.fn((query: string) => ({
      matches: false, media: query,
      addEventListener: vi.fn((type: string, listener: (event: MediaQueryListEvent) => void) => {
        if (query === "(max-width: 720px)" && type === "change") narrowListener = listener;
      }),
      removeEventListener: vi.fn(),
      addListener: vi.fn(), removeListener: vi.fn(), dispatchEvent: vi.fn(), onchange: null,
    })));
    window.history.replaceState({}, "", `#/threads/${createdThread.id}`);
    const client = { hasThreadControl: true, getPage: vi.fn(async (path: string) => ({
      items: path === "/workspaces" ? [workspace] : [createdThread],
      page: { limit: 100 }, requestID: path,
    })) } as unknown as APIClient;
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={queryClient}><V2Workbench client={client} /></QueryClientProvider>);
    await screen.findByTestId("v2-conversation");
    expect(screen.getByRole("navigation", { name: "对话导航" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "隐藏侧栏" })).toHaveAttribute("aria-pressed", "true");

    const resizeHandle = screen.getByRole("separator", { name: "调整侧栏宽度" });
    resizeHandle.focus();
    fireEvent.keyDown(resizeHandle, { key: "ArrowRight" });
    expect(resizeHandle).toHaveAttribute("aria-valuenow", "311");
    act(() => { narrowListener?.({ matches: true } as MediaQueryListEvent); });
    expect(screen.queryByRole("navigation", { name: "对话导航" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "显示侧栏" })).toHaveAttribute("aria-pressed", "false");
    expect(screen.getByRole("button", { name: "显示侧栏" })).toHaveFocus();
    expect(screen.queryByRole("separator", { name: "调整侧栏宽度" })).not.toBeInTheDocument();

    act(() => { narrowListener?.({ matches: false } as MediaQueryListEvent); });
    expect(screen.getByRole("navigation", { name: "对话导航" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "隐藏侧栏" })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("separator", { name: "调整侧栏宽度" })).toHaveAttribute("aria-valuenow", "311");

    screen.getByRole("button", { name: "新对话" }).focus();
    act(() => { narrowListener?.({ matches: true } as MediaQueryListEvent); });
    expect(screen.getByRole("button", { name: "显示侧栏" })).toHaveFocus();
    const sidebar = document.querySelector(".v2-sidebar-slot");
    expect(sidebar).toHaveAttribute("inert");
    expect(sidebar).toHaveAttribute("aria-hidden", "true");
    act(() => { narrowListener?.({ matches: false } as MediaQueryListEvent); });
    fireEvent.click(screen.getByRole("button", { name: "隐藏侧栏" }));
    act(() => { narrowListener?.({ matches: true } as MediaQueryListEvent); });
    act(() => { narrowListener?.({ matches: false } as MediaQueryListEvent); });
    expect(screen.getByRole("button", { name: "显示侧栏" })).toHaveAttribute("aria-pressed", "false");
  });

  it("loads past 100 Threads and preserves an older URL selection through failed paging and refresh", async () => {
    const user = userEvent.setup();
    const first = Array.from({ length: 100 }, (_, index) => ({ ...createdThread,
      id: `history-${index}`, title: `History ${index}` }));
    const oldest = { ...createdThread, id: "history-oldest", title: "Oldest task" };
    let failNext = true;
    const getPage = vi.fn(async (path: string, _query: unknown, cursor: string) => {
      if (path === "/workspaces") return { items: [workspace], page: { limit: 100 }, requestID: path };
      if (cursor && failNext) { failNext = false; throw new Error("historical page unavailable"); }
      return { items: cursor ? [oldest] : first, page: { limit: 100, next_cursor: cursor ? "" : "older-cursor" }, requestID: path };
    });
    window.history.replaceState({}, "", "#/threads/history-oldest");
    const client = { getPage, get: vi.fn() } as unknown as APIClient;
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={queryClient}><V2Workbench client={client} /></QueryClientProvider>);
    expect(await screen.findByTestId("v2-conversation")).toHaveTextContent(oldest.id);
    await user.click(await screen.findByRole("button", { name: "加载更早对话" }));
    await screen.findByRole("button", { name: "重试加载对话" });
    expect(screen.getByTestId("v2-conversation")).toHaveTextContent(oldest.id);
    expect(screen.getByRole("button", { name: "History 0" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "重试加载对话" }));
    await user.click(await screen.findByRole("button", { name: "Oldest task" }));
    expect(getPage).toHaveBeenCalledWith("/threads", { limit: 100, status: "active" }, "older-cursor", expect.any(AbortSignal));
    await user.click(screen.getByRole("button", { name: "刷新对话列表" }));
    await waitFor(() => expect(queryClient.isFetching()).toBe(0));
    expect(screen.getByTestId("v2-conversation")).toHaveTextContent(oldest.id);
    expect(window.location.hash).toBe("#/threads/history-oldest");
    await user.click(screen.getByRole("button", { name: "History 0" }));
    expect(window.location.hash).toBe("#/threads/history-0");
    await act(async () => { window.history.back(); });
    await waitFor(() => expect(screen.getByTestId("v2-conversation")).toHaveTextContent(oldest.id));
  });
  it("opens global history consistently and restores the task draft and references when the task is selected", async () => {
    window.history.replaceState({}, "", `#/threads/${createdThread.id}`);
    const client = navigationClient();
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const files = [{ id: "view-file", path: "README.md", digest: "a".repeat(64), partial: false, redacted: false }];
    queryClient.setQueryData(v2FileReferenceKey(workspace.id, createdThread.id), files);
    render(<QueryClientProvider client={queryClient}><V2Workbench client={client} /></QueryClientProvider>);
    const user = userEvent.setup();
    await user.type(await screen.findByRole("textbox", { name: "任务草稿 fixture" }), "尚未发送的任务要求");
    await user.click(screen.getByRole("button", { name: "历史记录" }));
    expect(window.location.hash).toBe("#/history");
    expect(await screen.findByRole("heading", { name: "历史记录" })).toBeVisible();
    await user.click(screen.getByRole("button", { name: "历史记录" }));
    expect(window.location.hash).toBe("#/history");
    await user.click(screen.getByRole("button", { name: "设置" }));
    await user.click(await screen.findByRole("button", { name: "模型" }));
    expect(window.location.hash).toBe("#/history/settings/models");
    await user.click(screen.getByRole("button", { name: "返回应用" }));
    expect(await screen.findByRole("heading", { name: "历史记录" })).toBeVisible();
    await user.click(await screen.findByRole("button", { name: createdThread.title }));
    expect(await screen.findByTestId("v2-conversation")).toHaveAttribute("data-records-requested", "false");
    expect(screen.getByRole("textbox", { name: "任务草稿 fixture" })).toHaveValue("尚未发送的任务要求");
    expect(queryClient.getQueryData(v2FileReferenceKey(workspace.id, createdThread.id))).toEqual(files);
    expect(window.location.hash).toBe(`#/threads/${createdThread.id}`);
    expectNoNavigationWrites(client);
  });

  it.each([`#/threads/${createdThread.id}/records`, "#/history"])(
    "retains the explicit source after direct loading settings at %s", async (hash) => {
      window.history.replaceState({}, "", `${hash}/settings/appearance`);
      const historyBack = vi.spyOn(window.history, "back");
      const client = navigationClient();
      render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <V2Workbench client={client} /></QueryClientProvider>);
      const user = userEvent.setup();
      expect(await screen.findByRole("heading", { name: "外观", level: 1 })).toBeInTheDocument();
      await user.click(screen.getByRole("button", { name: "返回应用" }));
      expect(historyBack).not.toHaveBeenCalled();
      expect(window.location.hash).toBe(hash);
      if (hash.startsWith("#/threads/")) {
        expect(await screen.findByTestId("v2-conversation")).toHaveAttribute("data-records-requested", "true");
        expect(screen.getByRole("button", { name: "历史记录" })).toHaveAttribute("aria-pressed", "false");
      }
      await user.click(screen.getByRole("button", { name: "历史记录" }));
      expect(window.location.hash).toBe("#/history");
      expect(screen.getByRole("button", { name: "历史记录" })).toHaveAttribute("aria-pressed", "true");
      expectNoNavigationWrites(client);
    },
  );

  it("opens automations from its own sidebar entry without carrying a task into its scope", async () => {
    window.history.replaceState({}, "", `#/threads/${createdThread.id}`);
    const client = navigationClient();
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2Workbench client={client} /></QueryClientProvider>);
    const user = userEvent.setup();
    await screen.findByTestId("v2-conversation");
    await user.click(screen.getByRole("button", { name: "自动化" }));
    expect(window.location.hash).toBe("#/automations");
    expect(screen.getByRole("button", { name: "自动化" })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: "历史记录" })).toHaveAttribute("aria-pressed", "false");
    expect(await screen.findByRole("button", { name: "刷新自动化" }, { timeout: 5_000 })).toBeVisible();
    expectNoNavigationWrites(client);
  });

  it("retains project selection, new-task draft and references before a Thread exists", async () => {
    window.history.replaceState({}, "", "#/new");
    const client = navigationClient();
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const files = [{ id: "new-view-file", path: "README.md", digest: "b".repeat(64), partial: false, redacted: false }];
    queryClient.setQueryData(v2FileReferenceKey(workspace.id, ""), files);
    render(<QueryClientProvider client={queryClient}><V2Workbench client={client} /></QueryClientProvider>);
    const user = userEvent.setup();
    await user.type(await screen.findByRole("textbox", { name: "开始新对话" }), "没有创建任务前的需求");
    await waitFor(() => expect(screen.getByRole("combobox", { name: "选择工作区" })).toHaveValue(workspace.id));
    await user.click(screen.getByRole("button", { name: "历史记录" }));
    expect(window.location.hash).toBe("#/history");
    await user.click(screen.getByRole("button", { name: "设置" }));
    await user.click(screen.getByRole("button", { name: "返回应用" }));
    expect(window.location.hash).toBe("#/history");
    await user.click(screen.getByRole("button", { name: "新对话" }));
    expect(await screen.findByRole("textbox", { name: "开始新对话" })).toHaveValue("没有创建任务前的需求");
    expect(screen.getByRole("combobox", { name: "选择工作区" })).toHaveValue(workspace.id);
    expect(queryClient.getQueryData(v2FileReferenceKey(workspace.id, ""))).toEqual(files);
    expectNoNavigationWrites(client);
  });

  it.each([
    { threadID: "", source: "#/history", button: "新建任务" },
    { threadID: createdThread.id, source: `#/threads/${createdThread.id}/records`, button: "返回任务" },
    { threadID: createdThread.id, source: `#/threads/${createdThread.id}/runs/historical-run`, button: "返回任务" },
    { threadID: createdThread.id, source: `#/threads/${createdThread.id}/sessions/historical-session`, button: "返回任务" },
  ])("opens the composer from $source extension settings while retaining draft and identity ($threadID)",
    async ({ threadID, source, button }) => {
      const base = threadID ? `#/threads/${threadID}` : "#/new";
      window.history.replaceState({}, "", base);
      const client = Object.assign(navigationClient(), {
        get: vi.fn().mockResolvedValue({ thread: createdThread, active_run: { id: createdThread.active_run_id } }),
        extensionInventory: vi.fn().mockResolvedValue({ protocol_version: "extension-inventory.v1",
          workspace_id: workspace.id, run_id: threadID ? createdThread.active_run_id : "",
          mcp_servers: [{ ...mcpServer("enabled"), workspace_id: workspace.id }], mcp_calls: [], plugins: [] }),
        codeIntelInventory: vi.fn().mockResolvedValue({ protocol_version: "code-intel-lsp.v1",
          enabled: true, qualifications: [], servers: [], configurations: [] }),
      });
      const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const files = [{ id: "extension-return-file", path: "README.md", digest: "c".repeat(64), partial: false, redacted: false }];
      queryClient.setQueryData(v2FileReferenceKey(workspace.id, threadID), files);
      render(<QueryClientProvider client={queryClient}><V2Workbench client={client} /></QueryClientProvider>);
      const user = userEvent.setup();
      const inputName = threadID ? "任务草稿 fixture" : "开始新对话";
      await user.type(await screen.findByRole("textbox", { name: inputName }), "接入扩展前未发送的需求");
      await act(async () => {
        window.history.replaceState({}, "", `${source}/settings/extensions`);
        window.dispatchEvent(new PopStateEvent("popstate"));
      });
      if (!threadID) await user.selectOptions(await screen.findByRole("combobox", { name: "工作区" }), workspace.id);
      await user.click(await screen.findByRole("button", { name: "管理 " + mcpServer("enabled").name }));
      await user.click(await screen.findByRole("button", { name: button }));
      expect(window.location.hash).toBe(base);
      expect(await screen.findByRole("textbox", { name: inputName })).toHaveValue("接入扩展前未发送的需求");
      if (threadID) expect(screen.getByTestId("v2-conversation")).toHaveAttribute("data-records-requested", "false");
      else expect(screen.getByRole("combobox", { name: "选择工作区" })).toHaveValue(workspace.id);
      expect(queryClient.getQueryData(v2FileReferenceKey(workspace.id, threadID))).toEqual(files);
      expectNoNavigationWrites(client);
    });
});

describe("V2Workbench composer shortcut", () => {
  function settingsWithDelayedBack(source: string) {
    window.history.replaceState({ v2NavigationIndex: 1, v2PreviousHash: source }, "", `${source}/settings/general`);
    const back = vi.spyOn(window.history, "back").mockImplementation(() => {});
    const queryClient = new QueryClient();
    const client = navigationClient();
    const ui = () => <QueryClientProvider client={queryClient}><V2Workbench client={client} /></QueryClientProvider>;
    const { rerender } = render(ui());
    fireEvent.click(screen.getByRole("button", { name: "隐藏侧栏" }));
    return {
      arrive(destination = source) {
        expect(back).toHaveBeenCalledOnce();
        act(() => {
          window.history.replaceState({ v2NavigationIndex: 0 }, "", destination);
          window.dispatchEvent(new PopStateEvent("popstate"));
        });
      },
      showDetail(state: "ready" | "error") {
        branchNavigation.detail = state;
        rerender(<LocaleProvider>{ui()}</LocaleProvider>);
      },
    };
  }

  it.each([
    { source: "#/new", name: "开始新对话", modifier: "ctrlKey" },
    { source: `#/threads/${createdThread.id}`, name: "任务草稿 fixture", modifier: "metaKey" },
  ])("honors the composer shortcut when Back from settings to $source takes more than a frame", async ({ source, name, modifier }) => {
    const { arrive } = settingsWithDelayedBack(source);
    fireEvent.keyDown(window, { key: "I", code: "KeyI", shiftKey: true, [modifier]: true });
    // Deliver the browser's asynchronous popstate after the next paint.
    await act(async () => { await new Promise<number>(requestAnimationFrame); });
    arrive();
    const input = await screen.findByRole("textbox", { name });
    expect(input).toHaveFocus();
    await userEvent.setup().keyboard("x");
    expect(input).toHaveValue("x");
  });

  it.each(["typing", "focus moved", "pointer down", "Tab", "Escape", "other shortcut", "different chat", "load error", "ordinary Back"])(
    "scopes the composer shortcut to a loading chat and respects later actions (%s)", async (action) => {
      branchNavigation.detail = "loading";
      const { arrive, showDetail } = settingsWithDelayedBack(`#/threads/${createdThread.id}`);
      const back = screen.getByRole("button", { name: "返回" });
      if (action === "ordinary Back") fireEvent.click(back);
      else fireEvent.keyDown(window, { key: "I", shiftKey: true, ctrlKey: true });
      if (action === "focus moved") act(() => back.focus());
      arrive(action === "different chat" ? "#/threads/another" : undefined);
      expect(screen.getByText("正在打开对话…")).toBeInTheDocument();
      if (action === "pointer down") fireEvent.pointerDown(screen.getByRole("button", { name: /^(?:显示|隐藏)侧栏$/u }));
      if (action === "Tab" || action === "Escape") fireEvent.keyDown(window, { key: action });
      if (action === "other shortcut") fireEvent.keyDown(window, { key: "b", ctrlKey: true });
      if (action === "typing") fireEvent.keyDown(window, { key: "q" });
      if (action === "load error") {
        showDetail("error");
        await screen.findByText("无法打开对话");
      }
      showDetail("ready");
      const input = await screen.findByRole("textbox", { name: "任务草稿 fixture" });
      if (action === "typing") {
        expect(input).toHaveFocus();
        expect(input).toHaveValue("");
      } else expect(input).not.toHaveFocus();
    });
});

describe("V2Workbench model navigation", () => {
  it("opens the dedicated Models settings section from the conversation sidebar", async () => {
    const getPage = vi.fn(async (path: string) => ({
      items: path === "/workspaces" ? [workspace] : [createdThread],
      page: { limit: 100 },
      requestID: `${path}-request`,
    }));
    const client = {
      hasThreadControl: true,
      getPage,
      providerDefinitions: vi.fn().mockResolvedValue({ providers: [] }),
      providerCredentialStatuses: vi.fn().mockResolvedValue({ items: [] }),
    } as unknown as APIClient;
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    render(<QueryClientProvider client={queryClient}>
      <V2Workbench client={client} />
    </QueryClientProvider>);

    const user = userEvent.setup();
    await screen.findByRole("button", { name: "接入模型" });
    await user.click(screen.getByRole("button", { name: "接入模型" }));

    const models = screen.getByRole("button", { name: "模型" });
    expect(models).toHaveAttribute("aria-current", "page");
    expect(screen.getByRole("navigation", { name: "设置分类" })).toContainElement(models);
  });

  it("returns a qualified first model to the original draft and uses it for the first real turn", async () => {
    let savedDefinition: any;
    let qualified = false;
    const providerDefinitions = vi.fn(async () => ({
      version: "provider_definition_collection.v1", revision: savedDefinition ? 1 : 0,
      providers: savedDefinition ? [savedDefinition] : [],
    }));
    const upsertProviderDefinition = vi.fn(async (_id, body) => {
      savedDefinition = { ...body.definition, revision: 1 };
      return { protocol_version: "provider_definition_control.v1", registry_reloaded: true,
        registry_generation: 2, definition: savedDefinition,
        collection: { version: "provider_definition_collection.v1", revision: 1,
          providers: [savedDefinition] } };
    });
    const availableModelRoutes = vi.fn(async () => ({
      protocol_version: "model_route_catalog.v1", generation: 2,
      routes: qualified && savedDefinition ? [{ provider_id: savedDefinition.id,
        provider_name: savedDefinition.display_name, model: savedDefinition.default_model,
		definition_revision: savedDefinition.revision,
        enabled: true, credential_status: "configured", qualification_status: "available",
        harness_ready: true, selectable: true, unavailable_reason: "", default_for_routes: [],
		vision_capability: { state: "unknown", source: "unknown" } }] : [{
		provider_id: "official-openai", provider_name: "OpenAI", model: "gpt-5",
		definition_revision: 0, enabled: true, credential_status: "not_configured",
		qualification_status: "not_configured", harness_ready: false, selectable: false,
		unavailable_reason: "credential_not_configured", default_for_routes: [],
		vision_capability: { state: "unknown", source: "unknown" },
	  }],
    }));
    const qualifyModelHarness = vi.fn(async (body) => {
      qualified = true;
      return { protocol_version: "model_harness_qualification.v1", provider: body.provider,
        model: body.model, status: "qualified", outcome: "success", failure_reason: "none",
        retryable: false, network_request_attempted: true, model_calls: 2,
        synthetic_tool_calls: 1, tool_executed: false, response_content_returned: false,
        duration_ms: 20, qualification_status: "available",
        harness: { protocol_version: "model_harness.v1", model: body.model,
          transport_protocol: "openai_responses", tool_strategy: "native", json_strategy: "native",
          qualification_status: "verified", latest_qualification_status: "available",
          qualification_checked_at: "2026-09-20T00:00:00Z", qualification_source: "harness_qualification",
          tool_calls_qualified: true, tool_results_qualified: true, strict_json_qualified: true,
          streaming_qualified: true, root_eligible: true, structured_json_eligible: true,
          qualified_at: "2026-09-20T00:00:00Z", expires_at: "2026-09-27T00:00:00Z" } };
    });
    const createThread = vi.fn().mockResolvedValue({ thread: createdThread });
    const submitThreadTurn = vi.fn().mockResolvedValue({ accepted: true });
    const client = { hasThreadControl: true, hasModelControl: true,
      hasProviderDefinitions: true, hasProviderCredentials: true,
      getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace] : [],
        page: { limit: 100 }, requestID: path })), availableModelRoutes,
      providerDefinitions, providerCredentialStatuses: vi.fn().mockResolvedValue({
        protocol_version: "provider_credential.v1", items: [] }),
      upsertProviderDefinition, changeProviderCredential: vi.fn().mockResolvedValue({
        protocol_version: "provider_credential.v1", provider: "official-openai", configured: true,
        store_available: true, store_kind: "windows_credential_manager", plaintext_returned: false,
        restart_required: false, registry_reloaded: true, registry_generation: 2 }),
      qualifyModelHarness, createThread, submitThreadTurn,
    } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: {
      queries: { retry: false }, mutations: { retry: false },
    } })}><V2Workbench client={client} /></QueryClientProvider>);
    const user = userEvent.setup();
    const composer = await screen.findByRole("textbox", { name: "开始新对话" });
    await user.type(composer, "使用刚配置的真实模型处理这份草稿");
	await user.click(screen.getByRole("button", { name: "接入模型" }));
    await user.click(await screen.findByRole("button", { name: /OpenAI/u }));
    await user.type(screen.getByLabelText("API Key"), "first-model-key-123456");
    await user.click(screen.getByRole("button", { name: "保存并检查" }));

    const restored = await screen.findByRole("textbox", { name: "开始新对话" });
    expect(restored).toHaveValue("使用刚配置的真实模型处理这份草稿");
    await waitFor(() => expect(restored).toHaveFocus());
    expect(screen.getByRole("button", { name: /模型路由，当前/u })).toHaveAccessibleName(
      expect.stringContaining(savedDefinition.default_model),
    );
    expect(createThread).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    await waitFor(() => expect(createThread).toHaveBeenCalledTimes(1));
    expect(createThread.mock.calls[0][0]).toEqual(expect.objectContaining({
      provider: savedDefinition.id, model: savedDefinition.default_model,
    }));
    expect(qualifyModelHarness).toHaveBeenCalledTimes(1);
  });

  it("does not let a finished first-model check reclaim navigation after the user leaves", async () => {
    let savedDefinition: any;
    let qualified = false;
    const qualification = deferred<any>();
    const providerDefinitions = vi.fn(async () => ({
      version: "provider_definition_collection.v1", revision: savedDefinition ? 1 : 0,
      providers: savedDefinition ? [savedDefinition] : [],
    }));
    const upsertProviderDefinition = vi.fn(async (_id, body) => {
      savedDefinition = { ...body.definition, revision: 1 };
      return { protocol_version: "provider_definition_control.v1", registry_reloaded: true,
        registry_generation: 2, definition: savedDefinition,
        collection: { version: "provider_definition_collection.v1", revision: 1,
          providers: [savedDefinition] } };
    });
    const availableModelRoutes = vi.fn(async () => ({
      protocol_version: "model_route_catalog.v1", generation: 2,
      routes: qualified && savedDefinition ? [{ provider_id: savedDefinition.id,
        provider_name: savedDefinition.display_name, model: savedDefinition.default_model,
        definition_revision: savedDefinition.revision,
        enabled: true, credential_status: "configured", qualification_status: "available",
        harness_ready: true, selectable: true, unavailable_reason: "", default_for_routes: [],
        vision_capability: { state: "unknown", source: "unknown" } }] : [{
        provider_id: "official-openai", provider_name: "OpenAI", model: "gpt-5",
        definition_revision: 0, enabled: true, credential_status: "not_configured",
        qualification_status: "not_configured", harness_ready: false, selectable: false,
        unavailable_reason: "credential_not_configured", default_for_routes: [],
        vision_capability: { state: "unknown", source: "unknown" },
      }],
    }));
    const qualifyModelHarness = vi.fn(async () => {
      const result = await qualification.promise;
      qualified = true;
      return result;
    });
    const createThread = vi.fn().mockResolvedValue({ thread: createdThread });
    const client = { hasThreadControl: true, hasModelControl: true,
      hasProviderDefinitions: true, hasProviderCredentials: true,
      getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace] : [],
        page: { limit: 100 }, requestID: path })), availableModelRoutes,
      providerDefinitions, providerCredentialStatuses: vi.fn().mockResolvedValue({
        protocol_version: "provider_credential.v1", items: [] }),
      upsertProviderDefinition, changeProviderCredential: vi.fn().mockResolvedValue({
        protocol_version: "provider_credential.v1", provider: "official-openai", configured: true,
        store_available: true, store_kind: "windows_credential_manager", plaintext_returned: false,
        restart_required: false, registry_reloaded: true, registry_generation: 2 }),
      qualifyModelHarness, createThread,
    } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: {
      queries: { retry: false }, mutations: { retry: false },
    } })}><V2Workbench client={client} /></QueryClientProvider>);
    const user = userEvent.setup();
    const composer = await screen.findByRole("textbox", { name: "开始新对话" });
    await user.type(composer, "离开设置后继续保留的草稿");
    await user.click(screen.getByRole("button", { name: /模型路由，当前/u }));
    await user.click(within(screen.getByRole("menu", { name: "模型与响应设置" }))
      .getAllByRole("menuitem")[0]!);
    await user.click(await screen.findByRole("menuitem", { name: "添加模型供应商" }));
    await user.click(await screen.findByRole("button", { name: /OpenAI/u }));
    await user.type(screen.getByLabelText("API Key"), "first-model-key-123456");
    await user.click(screen.getByRole("button", { name: "保存并检查" }));
    await waitFor(() => expect(qualifyModelHarness).toHaveBeenCalledTimes(1));

    await user.click(screen.getByRole("button", { name: "返回应用" }));
    await user.click(screen.getByRole("button", { name: "新对话" }));
    const restored = await screen.findByRole("textbox", { name: "开始新对话" });
    expect(restored).toHaveValue("离开设置后继续保留的草稿");
    await act(async () => qualification.resolve({
      protocol_version: "model_harness_qualification.v1", provider: "official-openai",
      model: "gpt-5", status: "qualified", outcome: "success", failure_reason: "none",
      retryable: false, network_request_attempted: true, model_calls: 2,
      synthetic_tool_calls: 1, tool_executed: false, response_content_returned: false,
      duration_ms: 20, qualification_status: "available",
      harness: { protocol_version: "model_harness.v1", model: "gpt-5",
        transport_protocol: "openai_responses", tool_strategy: "native", json_strategy: "native",
        qualification_status: "verified", latest_qualification_status: "available",
        qualification_checked_at: "2026-09-20T00:00:00Z", qualification_source: "harness_qualification",
        tool_calls_qualified: true, tool_results_qualified: true, strict_json_qualified: true,
        streaming_qualified: true, root_eligible: true, structured_json_eligible: true,
        qualified_at: "2026-09-20T00:00:00Z", expires_at: "2026-09-27T00:00:00Z" },
    }));
    await waitFor(() => expect(screen.getByRole("textbox", { name: "开始新对话" }))
      .toHaveValue("离开设置后继续保留的草稿"));
    expect(screen.getByRole("button", { name: /模型路由，当前/u }))
      .not.toHaveAccessibleName(expect.stringContaining("gpt-5"));
    expect(createThread).not.toHaveBeenCalled();
  });
});

describe("V2Workbench first turn", () => {
  it.each([false, true])("keeps the restored off-page project visible and submits to that project (local chats=%s)", async (allowLocal) => {
    window.history.replaceState({}, "", "#/new");
    const scope = `ds1_${"a".repeat(64)}`;
    useConnectionStore.getState().setHealth({ status: "ok", api_version: "api.v1", app_version: "fixture", schema_version: 216, data_store_id: scope });
    const key = `v2_recovery.v1:${encodeURIComponent(window.location.origin)}:${encodeURIComponent("/api/v1")}:${scope}:workspace`;
    localStorage.setItem(key, JSON.stringify({ version: "v2_recovery.v1", value: workspace.id }));
    const first = Array.from({ length: 100 }, (_, i) => ({ ...workspace, id: `other-${i}`, name: `Other project ${i}` }));
    const createThread = vi.fn().mockResolvedValue({ thread: createdThread });
    const client = { baseURL: "/api/v1", hasThreadControl: true, hasProjectlessWorkspaces: allowLocal,
      getPage: vi.fn(async (path: string, _params: unknown, cursor: string) => ({
        items: path !== "/workspaces" ? [] : cursor ? [workspace] : first,
        page: { limit: 100, next_cursor: path === "/workspaces" && !cursor ? "page-two" : "" }, requestID: path })),
      availableModelRoutes: readyModelCatalog(), createThread, submitThreadTurn: vi.fn().mockResolvedValue({ accepted: true }),
      inspectThreadCreationRequest: vi.fn().mockResolvedValue({ kind: "creation", workspace_id: workspace.id, state: "not_received", settled: false }),
    } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
      <V2Workbench client={client} /></QueryClientProvider>);
    const picker = await screen.findByRole("combobox", { name: "选择工作区" });
    await screen.findByRole("option", { name: first[0].name });
    expect(picker).toHaveValue(workspace.id);
    expect((picker as HTMLSelectElement).selectedOptions[0].textContent).toContain(workspace.id);
    const input = await screen.findByRole("textbox", { name: "开始新对话" });
    fireEvent.change(input, { target: { value: "Use the restored project" } });
    if (!allowLocal) {
      await userEvent.click(screen.getByRole("button", { name: "加载更多项目" }));
      await screen.findByRole("option", { name: workspace.name });
      expect(picker).toHaveValue(workspace.id);
    }
    expect(input).toHaveValue("Use the restored project");
    await userEvent.click(screen.getByRole("button", { name: "发送消息" }));
    await waitFor(() => expect(createThread).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ workspace_id: workspace.id, goal: "Use the restored project" }), expect.any(String)));
  });

  it("refreshes an expired effort before sending the first message and keeps the draft", async () => {
    window.history.replaceState({}, "", "#/new");
    const catalog = selectableModelCatalog("deepseek", "deepseek-flash");
    const availableModelRoutes = vi.fn()
      .mockResolvedValueOnce({ ...catalog, routes: [{ ...catalog.routes[0], reasoning_efforts: ["low", "max"] }] })
      .mockResolvedValue({ ...catalog, generation: 2, routes: [{ ...catalog.routes[0], reasoning_efforts: ["low"] }] });
    const createThread = vi.fn().mockResolvedValue({ thread: createdThread });
    const submitThreadTurn = vi.fn().mockResolvedValue({ accepted: true });
    const client = { hasThreadControl: true, hasModelControl: true, availableModelRoutes, createThread, submitThreadTurn,
      getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace] : [],
        page: { limit: 100 }, requestID: path })),
    } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
      <V2Workbench client={client} /></QueryClientProvider>);
    const user = userEvent.setup();
    const composer = await screen.findByRole("textbox", { name: "开始新对话" });
    await user.type(composer, "保留原始内容");
    const trigger = await screen.findByRole("button", { name: /deepseek-flash/u });
    await user.click(trigger);
    await user.click(screen.getByRole("menuitem", { name: /推理强度/u }));
    await user.click(screen.getByRole("menuitemradio", { name: "最高" }));
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    const alert = await screen.findByText("所选推理强度已不可用，请重新选择。");
    expect(createThread).not.toHaveBeenCalled();
    expect(composer).toHaveValue("保留原始内容");

    await user.click(trigger);
    await user.click(screen.getByRole("menuitem", { name: /推理强度/u }));
    expect(screen.queryByRole("menuitemradio", { name: "最高" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("menuitemradio", { name: "低" }));
    expect(alert).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    await waitFor(() => expect(submitThreadTurn).toHaveBeenCalledTimes(1));
    expect(createThread).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
      provider: "deepseek", model: "deepseek-flash", reasoning_effort: "low", goal: "保留原始内容",
    }), expect.any(String));
  });

  it.each([false, true])("submits the first turn and reports browser adoption failure with recovery=%s", async (durable) => {
    window.history.replaceState({}, "", "#/new");
    if (durable) useConnectionStore.getState().setHealth({ status: "ok", api_version: "api.v1",
      app_version: "fixture", schema_version: 157, data_store_id: `ds1_${"d".repeat(64)}` });
    const openSharedBrowser = vi.spyOn(desktopSharedBrowser, "openSharedBrowser").mockRejectedValue(new Error("native adoption failed"));
    const client = { baseURL: "/api/v1", hasThreadControl: true,
      getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace] : [], page: { limit: 100 }, requestID: path })),
      availableModelRoutes: readyModelCatalog(), createThread: vi.fn().mockResolvedValue({ thread: createdThread }),
      submitThreadTurn: vi.fn().mockResolvedValue({ accepted: true }),
      inspectThreadCreationRequest: vi.fn().mockResolvedValue({ kind: "creation", workspace_id: workspace.id, state: "not_received", settled: false }),
    } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
      <V2Workbench client={client} /></QueryClientProvider>);
    const input = await screen.findByRole("textbox", { name: "开始新对话" });
    rememberDraftSharedBrowser({ workspace_id: workspace.id, session_id: `failed-draft-${durable}` } as desktopSharedBrowser.SharedBrowserState);
    const user = userEvent.setup();
    await user.type(input, "浏览器失败仍发送消息");
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    expect(await screen.findByTestId("v2-conversation")).toHaveTextContent(createdThread.id);
    expect(openSharedBrowser).toHaveBeenCalledOnce();
    expect(client.submitThreadTurn).toHaveBeenCalledOnce();
    expect(draftSharedBrowserAdoption(workspace.id, createdThread.id)).toBeUndefined();
    expect(screen.getByRole("alert")).toHaveTextContent("草稿浏览器未能附加到对话");
  });

  it("keeps the newer workspace's approval choice disabled until its creation request completes", async () => {
    window.history.replaceState({}, "", "#/new");
    const otherWorkspace = { ...workspace, id: "pending-approval-workspace", name: "Pending approval workspace" };
    const first = deferred<Awaited<ReturnType<APIClient["createThread"]>>>();
    const second = deferred<Awaited<ReturnType<APIClient["createThread"]>>>();
    const createThread = vi.fn().mockImplementationOnce(() => first.promise).mockImplementationOnce(() => second.promise);
    const client = { hasThreadControl: true, hasExecutionPermissionControl: true,
      getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace, otherWorkspace] : [], page: { limit: 100 }, requestID: path })),
      availableModelRoutes: readyModelCatalog(), createThread,
      changeThreadExecutionPermission: vi.fn().mockResolvedValue({ execution_permission: { approval_mode: "ask", full_activation: "inactive" } }),
      submitThreadTurn: vi.fn().mockResolvedValue({ accepted: true }),
    } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
      <V2Workbench client={client} /></QueryClientProvider>);
    const user = userEvent.setup();
    await user.type(await screen.findByRole("textbox", { name: "开始新对话" }), "workspace A");
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    await waitFor(() => expect(createThread).toHaveBeenCalledOnce());
    await user.selectOptions(screen.getByRole("combobox", { name: "选择工作区" }), otherWorkspace.id);
    expect(screen.getByRole("button", { name: "请求批准" })).toBeEnabled();
    await user.type(screen.getByRole("textbox", { name: "开始新对话" }), "workspace B");
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    await waitFor(() => expect(createThread).toHaveBeenCalledTimes(2));
    expect(screen.getByRole("button", { name: "请求批准" }).closest(".v2-permission-control")).toHaveAttribute("aria-busy", "true");
    await user.click(screen.getByRole("button", { name: "请求批准" }));
    expect(screen.getByRole("menuitemradio", { name: "帮我批准" })).toBeDisabled();
    await act(async () => first.resolve({ thread: createdThread } as Awaited<ReturnType<APIClient["createThread"]>>));
    expect(screen.getByRole("menuitemradio", { name: "帮我批准" })).toBeDisabled();
    fireEvent.keyDown(screen.getByRole("menuitemradio", { name: "帮我批准" }), { key: "Escape" });
    await act(async () => second.reject(new Error("B creation failed")));
    expect(screen.getByRole("button", { name: "请求批准" }).closest(".v2-permission-control")).toHaveAttribute("aria-busy", "false");
    expect(screen.getByRole("alert")).toHaveTextContent("B creation failed");
  });


  it.each([
    { outcome: "an empty catalog", result: { ...selectableModelCatalog(), routes: [] } },
    { outcome: "a selectable catalog", result: selectableModelCatalog("late-provider", "late-model") },
  ])("ignores $outcome returned for a different workspace", async ({ result }) => {
    window.history.replaceState({}, "", "#/new");
    const otherWorkspace = { ...workspace, id: "workspace-after-catalog", name: "Later workspace" };
    const catalog = deferred<any>();
    const createThread = vi.fn();
    const client = { hasThreadControl: true, hasWorkspaceImport: true,
      getPage: vi.fn(async (path: string) => ({
        items: path === "/workspaces" ? [workspace] : [],
        page: { limit: 100 }, requestID: path,
      })),
      importWorkspace: vi.fn().mockResolvedValue({ protocol_version: "workspace_import.v1",
        workspace: otherWorkspace, directory_content_modified: false, agent_authority_granted: false }),
      availableModelRoutes: vi.fn(() => catalog.promise), createThread,
    } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: {
      queries: { retry: false }, mutations: { retry: false },
    } })}><V2Workbench client={client} /></QueryClientProvider>);
    const user = userEvent.setup();
    await user.type(await screen.findByRole("textbox", { name: "开始新对话" }), "A项目等待目录的草稿");
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    await user.click(screen.getByRole("button", { name: "接入项目" }));
    const dialog = screen.getByRole("dialog", { name: "创建项目" });
    await user.click(within(dialog).getByRole("button", { name: "添加文件夹" }));
    await user.type(within(dialog).getByRole("textbox", { name: "项目文件夹路径" }), "D:\\later-workspace");
    await user.click(within(dialog).getByRole("button", { name: "添加" }));
    await user.click(within(dialog).getByRole("button", { name: "创建项目" }));
    await waitFor(() => expect(screen.getByRole("combobox", { name: "选择工作区" }))
      .toHaveValue(otherWorkspace.id));
    await act(async () => catalog.resolve(result));
    await waitFor(() => expect(window.location.hash).toBe("#/new"));
    expect(createThread).not.toHaveBeenCalled();
  });

  it("invalidates a pending catalog when returning through another workspace", async () => {
    window.history.replaceState({}, "", "#/new");
    const otherWorkspace = { ...workspace, id: "workspace-catalog-round-trip", name: "Round trip workspace" };
    const catalog = deferred<any>();
    const createThread = vi.fn().mockResolvedValue({ thread: createdThread });
    const client = { hasThreadControl: true, hasWorkspaceImport: true,
      getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace] : [],
        page: { limit: 100 }, requestID: path })),
      importWorkspace: vi.fn().mockResolvedValue({ protocol_version: "workspace_import.v1",
        workspace: otherWorkspace, directory_content_modified: false, agent_authority_granted: false }),
      availableModelRoutes: vi.fn(() => catalog.promise), createThread,
      submitThreadTurn: vi.fn().mockResolvedValue({ accepted: true }),
    } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: {
      queries: { retry: false }, mutations: { retry: false },
    } })}><V2Workbench client={client} /></QueryClientProvider>);
    const user = userEvent.setup();
    await user.type(await screen.findByRole("textbox", { name: "开始新对话" }), "A项目往返后仍未提交的草稿");
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    await user.click(screen.getByRole("button", { name: "接入项目" }));
    const dialog = screen.getByRole("dialog", { name: "创建项目" });
    await user.click(within(dialog).getByRole("button", { name: "添加文件夹" }));
    await user.type(within(dialog).getByRole("textbox", { name: "项目文件夹路径" }), "D:\\round-trip-workspace");
    await user.click(within(dialog).getByRole("button", { name: "添加" }));
    await user.click(within(dialog).getByRole("button", { name: "创建项目" }));
    await waitFor(() => expect(screen.getByRole("combobox", { name: "选择工作区" }))
      .toHaveValue(otherWorkspace.id));
    await user.selectOptions(screen.getByRole("combobox", { name: "选择工作区" }), workspace.id);
    expect(screen.getByRole("combobox", { name: "选择工作区" })).toHaveValue(workspace.id);
    await act(async () => catalog.resolve(selectableModelCatalog("late-provider", "late-model")));
    expect(window.location.hash).toBe("#/new");
    expect(createThread).not.toHaveBeenCalled();
  });

	it("opens model setup before creating when the fresh catalog has no selectable route", async () => {
	  window.history.replaceState({}, "", "#/new");
	  const createThread = vi.fn();
	  const availableModelRoutes = vi.fn().mockResolvedValue({
		protocol_version: "model_route_catalog.v1", generation: 3,
		routes: [{ ...selectableModelCatalog().routes[0], selectable: false,
		  credential_status: "not_configured", qualification_status: "not_configured",
		  harness_ready: false, unavailable_reason: "credential_not_configured" }],
	  });
	  const client = { hasThreadControl: true, hasModelControl: true,
		hasProviderDefinitions: true, hasProviderCredentials: true,
		getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace] : [],
		  page: { limit: 100 }, requestID: path })),
		availableModelRoutes, createThread,
		providerDefinitions: vi.fn().mockResolvedValue({ version: "provider_definition_collection.v1", revision: 0, providers: [] }),
		providerCredentialStatuses: vi.fn().mockResolvedValue({ protocol_version: "provider_credential.v1", items: [] }),
	  } as unknown as APIClient;
	  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
		<V2Workbench client={client} />
	  </QueryClientProvider>);
	  const user = userEvent.setup();
	  await user.type(await screen.findByRole("textbox", { name: "开始新对话" }), "先配置模型再发送这份草稿");
	  await user.click(screen.getByRole("button", { name: "发送消息" }));
	  await waitFor(() => expect(window.location.hash).toBe("#/new/settings/models"));
	  expect(createThread).not.toHaveBeenCalled();
	  await user.click(screen.getByRole("button", { name: "返回应用" }));
	  expect(await screen.findByRole("textbox", { name: "开始新对话" })).toHaveValue("先配置模型再发送这份草稿");
	});

  it("does not create or inspect a recovery request before model setup", async () => {
    window.history.replaceState({}, "", "#/new");
    const scope = `ds1_${"f".repeat(64)}`;
    const baseURL = "/api/v1";
    const storagePrefix = `v2_recovery.v1:${encodeURIComponent(window.location.origin)}:${encodeURIComponent(baseURL)}:${encodeURIComponent(scope)}:`;
    Object.keys(localStorage).filter((key) => key.startsWith(storagePrefix))
      .forEach((key) => localStorage.removeItem(key));
    act(() => useConnectionStore.getState().setHealth({ status: "ok", api_version: "api.v1",
      app_version: "fixture", schema_version: 166, data_store_id: scope }));
    const inspectThreadCreationRequest = vi.fn();
    const createThread = vi.fn();
    const submitThreadTurn = vi.fn();
    const client = { baseURL, hasThreadControl: true, hasModelControl: true,
      hasProviderDefinitions: true, hasProviderCredentials: true,
      getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace] : [],
        page: { limit: 100 }, requestID: path })),
      availableModelRoutes: vi.fn().mockResolvedValue({ ...selectableModelCatalog(), routes: [] }),
      inspectThreadCreationRequest, createThread, submitThreadTurn,
      providerDefinitions: vi.fn().mockResolvedValue({ version: "provider_definition_collection.v1", revision: 0, providers: [] }),
      providerCredentialStatuses: vi.fn().mockResolvedValue({ protocol_version: "provider_credential.v1", items: [] }),
    } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: {
      queries: { retry: false }, mutations: { retry: false },
    } })}><V2Workbench client={client} /></QueryClientProvider>);
    const user = userEvent.setup();
    await user.type(await screen.findByRole("textbox", { name: "开始新对话" }), "没有模型时不要写创建恢复记录");
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    await waitFor(() => expect(window.location.hash).toBe("#/new/settings/models"));
    expect(inspectThreadCreationRequest).not.toHaveBeenCalled();
    expect(createThread).not.toHaveBeenCalled();
    expect(submitThreadTurn).not.toHaveBeenCalled();
    const creationStoragePrefix = storagePrefix + encodeURIComponent("creation:");
    expect(Object.keys(localStorage).filter((key) => key.startsWith(creationStoragePrefix))).toEqual([]);
  });

	it("keeps the first draft visible when the fresh model catalog cannot be read", async () => {
	  window.history.replaceState({}, "", "#/new");
	  const createThread = vi.fn();
	  const availableModelRoutes = vi.fn().mockRejectedValue(new Error("catalog connection failed"));
	  const client = { hasThreadControl: true,
		getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace] : [],
		  page: { limit: 100 }, requestID: path })),
		availableModelRoutes, createThread,
	  } as unknown as APIClient;
	  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
		<V2Workbench client={client} />
	  </QueryClientProvider>);
	  const user = userEvent.setup();
	  const composer = await screen.findByRole("textbox", { name: "开始新对话" });
	  await user.type(composer, "目录读取失败也保留原任务");
	  await user.click(screen.getByRole("button", { name: "发送消息" }));
	  expect(await screen.findByRole("alert")).toHaveTextContent("无法检查可用模型，草稿已保留");
	  expect(screen.getByRole("textbox", { name: "开始新对话" })).toHaveValue("目录读取失败也保留原任务");
	  expect(window.location.hash).toBe("#/new");
	  expect(createThread).not.toHaveBeenCalled();
	});

	it("does not let a late model preflight reclaim navigation after leaving the new conversation", async () => {
	  window.history.replaceState({}, "", "#/new");
	  const catalog = deferred<any>();
	  const createThread = vi.fn();
	  const client = { hasThreadControl: true,
		getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace] : [],
		  page: { limit: 100 }, requestID: path })),
		availableModelRoutes: vi.fn(() => catalog.promise), createThread,
	  } as unknown as APIClient;
	  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
		<V2Workbench client={client} />
	  </QueryClientProvider>);
	  const user = userEvent.setup();
	  await user.type(await screen.findByRole("textbox", { name: "开始新对话" }), "离开后也保留的首条草稿");
	  await user.click(screen.getByRole("button", { name: "发送消息" }));
	  await user.click(screen.getByRole("button", { name: "历史记录" }));
	  expect(window.location.hash).toBe("#/history");
	  await act(async () => catalog.resolve({ ...selectableModelCatalog(), routes: [] }));
	  await waitFor(() => expect(window.location.hash).toBe("#/history"));
	  expect(createThread).not.toHaveBeenCalled();
	  await user.click(screen.getByRole("button", { name: "新对话" }));
	  expect(await screen.findByRole("textbox", { name: "开始新对话" })).toHaveValue("离开后也保留的首条草稿");
	});

	it("keeps the editor and requires explicit reselection when a selected model becomes unavailable", async () => {
	  window.history.replaceState({}, "", "#/new");
	  const stale = selectableModelCatalog("old-provider", "old-model");
	  const availableModelRoutes = vi.fn()
		.mockResolvedValueOnce(stale)
		.mockResolvedValue({ ...stale, generation: 2, routes: [
		  { ...stale.routes[0], selectable: false, enabled: false, harness_ready: false,
			unavailable_reason: "provider_disabled" },
		  ...selectableModelCatalog("new-provider", "new-model").routes,
		] });
	  const createThread = vi.fn().mockResolvedValue({ thread: createdThread });
	  const submitThreadTurn = vi.fn().mockResolvedValue({});
	  const client = { hasThreadControl: true, hasModelControl: true,
		hasProviderDefinitions: true, hasProviderCredentials: true,
		getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace] : [],
		  page: { limit: 100 }, requestID: path })), availableModelRoutes, createThread, submitThreadTurn,
		providerDefinitions: vi.fn().mockResolvedValue({ version: "provider_definition_collection.v1", revision: 0, providers: [] }),
		providerCredentialStatuses: vi.fn().mockResolvedValue({ protocol_version: "provider_credential.v1", items: [] }),
	  } as unknown as APIClient;
	  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
		<V2Workbench client={client} />
	  </QueryClientProvider>);
	  const user = userEvent.setup();
	  const composer = await screen.findByRole("textbox", { name: "开始新对话" });
	  await user.click(screen.getByRole("button", { name: /模型路由，当前/u }));
	  await user.click(screen.getByRole("menuitem", { name: /^模型/ }));
	  await user.click(await screen.findByRole("menuitemradio", { name: /old-model/ }));
	  await user.type(composer, "旧模型失效时保留的任务");
	  await user.click(screen.getByRole("button", { name: "发送消息" }));
	  expect(await screen.findByText(/所选模型已不可用/)).toBeVisible();
	  expect(window.location.hash).toBe("#/new");
	  expect(createThread).not.toHaveBeenCalled();
	  expect(submitThreadTurn).not.toHaveBeenCalled();
	  expect(composer).toHaveValue("旧模型失效时保留的任务");

	  await user.click(screen.getByRole("button", { name: /模型路由，当前/u }));
	  await user.click(screen.getByRole("menuitem", { name: /^模型/ }));
	  expect(screen.getByRole("menuitemradio", { name: /old-model/ })).toBeDisabled();
	  await user.click(screen.getByRole("menuitemradio", { name: /new-model/ }));
	  expect(screen.queryByText(/所选模型已不可用/)).not.toBeInTheDocument();
	  expect(createThread).not.toHaveBeenCalled();
	  await user.click(screen.getByRole("button", { name: "发送消息" }));
	  await waitFor(() => expect(createThread).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
	    provider: "new-provider", model: "new-model", goal: "旧模型失效时保留的任务",
	  }), expect.any(String)));
	});

  it("keeps the import receipt and current draft when a reimported project is outside the first page", async () => {
    const imported = { ...workspace, id: "workspace-older-import", name: "Older project" };
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const client = { hasThreadControl: true, hasWorkspaceImport: true,
      importWorkspace: vi.fn().mockResolvedValue({ protocol_version: "workspace_import.v1",
        workspace: imported, directory_content_modified: false, agent_authority_granted: false }),
      getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace] : [],
        page: { limit: 100 }, requestID: path })) } as unknown as APIClient;
    render(<QueryClientProvider client={queryClient}><V2Workbench client={client} /></QueryClientProvider>);
    const user = userEvent.setup();
    await user.type(await screen.findByRole("textbox", { name: "开始新对话" }), "在新项目中继续这份需求");
    await user.click(screen.getByRole("button", { name: "接入项目" }));
    const dialog = screen.getByRole("dialog", { name: "创建项目" });
    await user.click(within(dialog).getByRole("button", { name: "添加文件夹" }));
    await user.type(within(dialog).getByRole("textbox", { name: "项目文件夹路径" }), "D:\\older project");
    await user.click(within(dialog).getByRole("button", { name: "添加" }));
    await user.click(within(dialog).getByRole("button", { name: "创建项目" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    await waitFor(() => expect(queryClient.isFetching()).toBe(0));
    expect(screen.getByRole("combobox", { name: "选择工作区" })).toHaveValue(imported.id);
    expect(screen.getByRole("textbox", { name: "开始新对话" })).toHaveValue("在新项目中继续这份需求");
    expect(client.importWorkspace).toHaveBeenCalledWith("D:\\older project", undefined, "older project");
    expect(screen.getByRole("button", { name: "接入项目" })).toHaveFocus();
  });

  it("preserves a new-task draft across the model settings round trip", async () => {
    const client = { hasThreadControl: true, getPage: vi.fn(async (path: string) => ({
      items: path === "/workspaces" ? [workspace] : [], page: { limit: 100 }, requestID: path,
    })) } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2Workbench client={client} />
    </QueryClientProvider>);
    const user = userEvent.setup();
    await user.type(await screen.findByRole("textbox", { name: "开始新对话" }), "保留配置前的需求");
    await user.click(screen.getByRole("button", { name: "接入模型" }));
    await user.click(screen.getByRole("button", { name: "返回应用" }));
    expect(screen.getByRole("textbox", { name: "开始新对话" })).toHaveValue("保留配置前的需求");
  });

  it("imports through the native picker and preserves input when the picker is cancelled", async () => {
    let imported = false;
    vi.spyOn(desktopBridge, "desktopWorkspaceImportEnabled").mockReturnValue(true);
    const picker = vi.spyOn(desktopBridge, "selectDesktopWorkspaceDirectory")
      .mockResolvedValueOnce(null).mockResolvedValueOnce({ handle: "native-directory", name: workspace.name, directory_path: "D:\\project" });
    const create = vi.spyOn(desktopBridge, "createDesktopWorkspace")
      .mockImplementationOnce(async () => { imported = true; return workspace; });
    const client = { hasThreadControl: true, getPage: vi.fn(async (path: string) => ({
      items: path === "/workspaces" && imported ? [workspace] : [],
      page: { limit: 100 }, requestID: path,
    })) } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2Workbench client={client} />
    </QueryClientProvider>);
    const user = userEvent.setup();
    const composer = await screen.findByRole("textbox", { name: "开始新对话" });
    await user.type(composer, "在选择项目之前写下的需求");
    expect(screen.getByRole("button", { name: "发送消息" })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: "接入项目" }));
    await user.click(screen.getByRole("button", { name: "添加文件夹" }));
    await user.click(screen.getByRole("button", { name: "取消" }));
    expect(composer).toHaveValue("在选择项目之前写下的需求");
    expect(create).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "接入项目" }));
    await user.click(screen.getByRole("button", { name: "添加文件夹" }));
    await screen.findByText("D:\\project");
    await user.click(screen.getByRole("button", { name: "创建项目" }));
    await waitFor(() => expect(screen.getByRole("combobox", { name: "选择工作区" })).toHaveValue(workspace.id));
    expect(composer).toHaveValue("在选择项目之前写下的需求");
    expect(screen.getByRole("button", { name: "发送消息" })).toBeEnabled();
    expect(picker.mock.calls.every((args) => args.length === 0)).toBe(true);
    expect(create).toHaveBeenCalledExactlyOnceWith("native-directory", workspace.name);
  });

  it.each(["deliver", "plan"] as const)("opens the durable thread during the first %s turn with its selected phase", async (phase) => {
    const operationID = "00000000-0000-4000-8000-000000000042";
    const content = "请从这句首条消息直接开始执行。";
    let threads: ThreadView[] = [];
    const submission = deferred<Awaited<ReturnType<APIClient["submitThreadTurn"]>>>();

    vi.stubGlobal("crypto", {
      randomUUID: vi.fn(() => operationID),
    });

    const getPage = vi.fn(async (path: string) => {
      if (path === "/workspaces") {
        return {
          items: [workspace],
          page: { limit: 100 },
          requestID: "workspaces-request",
        };
      }
      if (path === "/threads") {
        return {
          items: threads,
          page: { limit: 100 },
          requestID: "threads-request",
        };
      }
      throw new Error(`Unexpected page request: ${path}`);
    });
    const createThread = vi.fn(async (
      _body: Parameters<APIClient["createThread"]>[0],
      _idempotencyKey: string,
    ): Promise<Awaited<ReturnType<APIClient["createThread"]>>> => {
      threads = [createdThread];
      return { thread: createdThread } as Awaited<ReturnType<APIClient["createThread"]>>;
    });
    const submitThreadTurn = vi.fn((
      _threadID: string,
      _body: Parameters<APIClient["submitThreadTurn"]>[1],
      _idempotencyKey: string,
    ) => submission.promise);
    const availableModelRoutes = vi.fn().mockResolvedValue({
      protocol_version: "model_route_catalog.v1",
      generation: 1,
      routes: [{ provider_id: "official-deepseek", provider_name: "DeepSeek",
        model: "deepseek-v4-flash", enabled: true, credential_status: "configured", reasoning_efforts: ["none", "low", "high", "max"],
        qualification_status: "verified", harness_ready: true, selectable: true,
        unavailable_reason: "", default_for_routes: ["code"] }],
    });
    const client = {
      hasThreadControl: true,
      hasModelControl: true,
      hasPlanDelivery: true,
      getPage,
      createThread,
      submitThreadTurn,
      availableModelRoutes,
    } as unknown as APIClient;
    const queryClient = new QueryClient({
      defaultOptions: {
        queries: { retry: false },
        mutations: { retry: false },
      },
    });

    render(
      <QueryClientProvider client={queryClient}>
        <V2Workbench client={client} />
      </QueryClientProvider>,
    );

    const composer = await screen.findByRole("textbox", { name: "开始新对话" });
    await waitFor(() => expect(composer).toBeEnabled());

    const user = userEvent.setup();
    expect(screen.getByRole("button", { name: "计划模式" })).toHaveAttribute("aria-pressed", "false");
    if (phase === "plan") await user.click(screen.getByRole("button", { name: "计划模式" }));
    expect(screen.getByRole("button", { name: "计划模式" })).toHaveAttribute("aria-pressed", String(phase === "plan"));
    expect(createThread).not.toHaveBeenCalled();
    expect(submitThreadTurn).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: /模型路由，当前/u }));
    await user.click(screen.getByRole("menuitem", { name: /^模型/ }));
    await user.click(await screen.findByRole("menuitemradio", { name: /deepseek-v4-flash/ }));
    if (phase === "plan") {
      await user.click(screen.getByRole("button", { name: /模型路由，当前/u }));
      await user.click(screen.getByRole("menuitem", { name: /推理强度/u }));
      await user.click(screen.getByRole("menuitemradio", { name: "高" }));
    }
    await user.type(composer, content);
    await waitFor(() => expect(screen.getByRole("button", { name: "发送消息" })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: "发送消息" }));

    await waitFor(() => expect(submitThreadTurn).toHaveBeenCalledTimes(1));
    expect(screen.queryByRole("textbox", { name: "开始新对话" })).not.toBeInTheDocument();
    expect(await screen.findByTestId("v2-conversation")).toHaveTextContent(createdThread.id);
    expect(createThread).toHaveBeenCalledTimes(1);
    expect(createThread.mock.invocationCallOrder[0]).toBeLessThan(
      submitThreadTurn.mock.invocationCallOrder[0],
    );

    const [createBody, createKey] = createThread.mock.calls[0]!;
    const [turnThreadID, turnBody, turnKey] = submitThreadTurn.mock.calls[0]!;

    expect(createBody).toMatchObject({
      phase,
      workspace_id: workspace.id,
      goal: content,
      network_mode: "disabled",
      provider: "official-deepseek",
      model: "deepseek-v4-flash",
    });
    if (phase === "plan") expect(createBody.reasoning_effort).toBe("high");
    else expect(createBody).not.toHaveProperty("reasoning_effort");
    expect(turnThreadID).toBe(createdThread.id);
    expect(turnBody).toEqual({
      version: "thread_message_submission.v1",
      content,
    });
    expect(turnBody.content).toBe(createBody.goal);

    expect(createKey).toBe(`v2-thread-create-${operationID}`);
    expect(turnKey).toBe(`v2-thread-create-turn-${operationID}`);
    expect(turnKey).not.toBe(createKey);
    expect(turnKey).toBe(createKey.replace("v2-thread-create-", "v2-thread-create-turn-"));

    await act(async () => {
      submission.resolve({ accepted: true } as unknown as Awaited<
        ReturnType<APIClient["submitThreadTurn"]>>);
      await submission.promise;
    });

    expect(await screen.findByTestId("v2-conversation")).toHaveTextContent(createdThread.id);
    expect(screen.queryByRole("textbox", { name: "开始新对话" })).not.toBeInTheDocument();
  });

  it("opens the already-created thread when its first turn fails", async () => {
    const operationID = "00000000-0000-4000-8000-000000000043";
    const content = "即使首轮执行失败，也继续留在这个对话。";
    const submission = deferred<Awaited<ReturnType<APIClient["submitThreadTurn"]>>>();
    let threads: ThreadView[] = [];

    vi.stubGlobal("crypto", { randomUUID: vi.fn(() => operationID) });
    const getPage = vi.fn(async (path: string) => ({
      items: path === "/workspaces" ? [workspace] : threads,
      page: { limit: 100 },
      requestID: `${path}-request`,
    }));
    const createThread = vi.fn(async () => {
      threads = [createdThread];
      return { thread: createdThread } as Awaited<ReturnType<APIClient["createThread"]>>;
    });
    const submitThreadTurn = vi.fn(() => submission.promise);
    const client = {
      hasThreadControl: true,
      hasEvidenceAttachment: true,
      getPage,
      createThread,
      submitThreadTurn,
	  availableModelRoutes: readyModelCatalog(),
    } as unknown as APIClient;
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const files = [{ id: "first-file", path: "README.md", digest: "a".repeat(64), partial: false, redacted: false }];
    queryClient.setQueryData(v2FileReferenceKey(workspace.id, ""), files);

    render(<QueryClientProvider client={queryClient}>
      <V2Workbench client={client} />
    </QueryClientProvider>);

    const composer = await screen.findByRole("textbox", { name: "开始新对话" });
    await waitFor(() => expect(composer).toBeEnabled());
    const user = userEvent.setup();
    await user.type(composer, content);
    await user.click(screen.getByRole("button", { name: "发送消息" }));

    await waitFor(() => expect(submitThreadTurn).toHaveBeenCalledTimes(1));
    expect(await screen.findByTestId("v2-conversation")).toHaveTextContent(createdThread.id);
    await act(async () => {
      submission.reject(new APIRequestError("first turn failed at its durable boundary", "UNAVAILABLE", 503,
        "failed-turn", undefined, undefined, true));
      await Promise.resolve();
    });

    expect(await screen.findByTestId("v2-conversation")).toHaveTextContent(createdThread.id);
    expect(createThread).toHaveBeenCalledTimes(1);
    expect(submitThreadTurn).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("textbox", { name: "开始新对话" })).not.toBeInTheDocument();
    // A known execution failure has already admitted this exact first input.
    // Its original payload remains in the turn record, not as an unsent draft.
    expect(screen.getByRole("textbox", { name: "任务草稿 fixture" })).toHaveValue("");
    expect(queryClient.getQueryData(v2FileReferenceKey(workspace.id, createdThread.id))).toEqual([]);
    expect(queryClient.getQueryData(v2FileReferenceKey(workspace.id, ""))).toEqual([]);
    expect(submitThreadTurn).toHaveBeenCalledWith(createdThread.id, {
      version: "thread_message_submission.v1", content,
      files: [{ source_kind: "workspace_file", path: "README.md", expected_sha256: files[0]!.digest }],
    }, `v2-thread-create-turn-${operationID}`);
  });

  it("hands off only the submitted draft and files when creation finishes after project navigation", async () => {
    const otherWorkspace = { ...workspace, id: "workspace-other", name: "Other project" };
    const creation = deferred<Awaited<ReturnType<APIClient["createThread"]>>>();
    const submission = deferred<Awaited<ReturnType<APIClient["submitThreadTurn"]>>>();
    const files = [{ id: "submitted-file", path: "README.md", digest: "a".repeat(64), partial: false, redacted: false }];
    const lateFile = { ...files[0]!, id: "late-file", path: "notes.md" };
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    queryClient.setQueryData(v2FileReferenceKey(workspace.id, ""), files);
    const client = { hasThreadControl: true, hasEvidenceAttachment: true,
      getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace, otherWorkspace] : [],
        page: { limit: 100 }, requestID: path })),
      createThread: vi.fn(() => creation.promise), submitThreadTurn: vi.fn(() => submission.promise),
	  availableModelRoutes: readyModelCatalog(),
    } as unknown as APIClient;
    render(<QueryClientProvider client={queryClient}><V2Workbench client={client} /></QueryClientProvider>);
    const user = userEvent.setup();
    const input = await screen.findByRole("textbox", { name: "开始新对话" });
    await user.type(input, "首条提交");
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    fireEvent.change(input, { target: { value: "创建期间的新草稿" } });
    act(() => queryClient.setQueryData(v2FileReferenceKey(workspace.id, ""), [...files, lateFile]));
    await user.click(screen.getByRole("button", { name: "接入模型" }));
    await user.click(screen.getByRole("button", { name: "返回应用" }));
    await user.selectOptions(screen.getByRole("combobox", { name: "选择工作区" }), otherWorkspace.id);
    await user.type(screen.getByRole("textbox", { name: "开始新对话" }), "另一项目的独立草稿");
    await act(async () => { creation.resolve({ thread: createdThread } as Awaited<ReturnType<APIClient["createThread"]>>); });
    expect(window.location.hash).toBe("#/new");
    expect(screen.getByRole("textbox", { name: "开始新对话" })).toHaveValue("另一项目的独立草稿");
    expect(screen.getByRole("button", { name: "发送消息" })).toBeEnabled();
    await user.click(await screen.findByRole("button", { name: "打开已创建的对话" }));
    expect(await screen.findByRole("textbox", { name: "任务草稿 fixture" })).toHaveValue("首条提交");
    expect(queryClient.getQueryData(v2FileReferenceKey(workspace.id, createdThread.id))).toEqual(files);
    expect(queryClient.getQueryData(v2FileReferenceKey(workspace.id, ""))).toEqual([lateFile]);
    fireEvent.change(screen.getByRole("textbox", { name: "任务草稿 fixture" }), { target: { value: "任务内追加的草稿" } });
    await user.click(screen.getByRole("button", { name: "新对话" }));
    await user.selectOptions(screen.getByRole("combobox", { name: "选择工作区" }), workspace.id);
    expect(screen.getByRole("textbox", { name: "开始新对话" })).toHaveValue("创建期间的新草稿");
    await user.selectOptions(screen.getByRole("combobox", { name: "选择工作区" }), otherWorkspace.id);
    expect(screen.getByRole("textbox", { name: "开始新对话" })).toHaveValue("另一项目的独立草稿");
    await act(async () => { submission.resolve({ accepted: true } as unknown as Awaited<ReturnType<APIClient["submitThreadTurn"]>>); });
    expect(screen.getByRole("textbox", { name: "开始新对话" })).toHaveValue("另一项目的独立草稿");
    expect(queryClient.getQueryData(v2FileReferenceKey(workspace.id, createdThread.id))).toEqual([]);
    act(() => { window.history.pushState({}, "", `#/threads/${createdThread.id}`); window.dispatchEvent(new PopStateEvent("popstate")); });
    expect(await screen.findByRole("textbox", { name: "任务草稿 fixture" })).toHaveValue("任务内追加的草稿");
    expect(client.createThread).toHaveBeenCalledTimes(1);
  });

  it("reuses the creation idempotency key when a creation response is retried", async () => {
    const operationID = "00000000-0000-4000-8000-000000000044";
    const content = "响应丢失后不要创建第二个 Thread。";
    let threads: ThreadView[] = [];

    const randomUUID = vi.fn(() => operationID);
    vi.stubGlobal("crypto", { randomUUID });
    const getPage = vi.fn(async (path: string) => ({
      items: path === "/workspaces" ? [workspace] : threads,
      page: { limit: 100 },
      requestID: `${path}-request`,
    }));
    const createThread = vi.fn()
      .mockRejectedValueOnce(new Error("creation response was lost"))
      .mockImplementationOnce(async () => {
        threads = [createdThread];
        return { thread: createdThread } as Awaited<ReturnType<APIClient["createThread"]>>;
      });
    const submitThreadTurn = vi.fn().mockResolvedValue(
      { accepted: true } as unknown as Awaited<ReturnType<APIClient["submitThreadTurn"]>>,
    );
    const client = {
      hasThreadControl: true,
      getPage,
      createThread,
      submitThreadTurn,
	  availableModelRoutes: readyModelCatalog(),
    } as unknown as APIClient;
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });

    render(<QueryClientProvider client={queryClient}>
      <V2Workbench client={client} />
    </QueryClientProvider>);

    const composer = await screen.findByRole("textbox", { name: "开始新对话" });
    await waitFor(() => expect(composer).toBeEnabled());
    const user = userEvent.setup();
    await user.type(composer, content);
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("creation response was lost");

    await user.click(screen.getByRole("button", { name: "发送消息" }));
    expect(await screen.findByTestId("v2-conversation")).toHaveTextContent(createdThread.id);

    expect(createThread).toHaveBeenCalledTimes(2);
    expect(createThread.mock.calls[0]?.[1]).toBe(`v2-thread-create-${operationID}`);
    expect(createThread.mock.calls[1]?.[1]).toBe(`v2-thread-create-${operationID}`);
    expect(randomUUID).toHaveBeenCalledTimes(1);
    expect(submitThreadTurn).toHaveBeenCalledTimes(1);
  });

  it("prevents selecting unavailable Full access before creating a conversation or sending a draft", async () => {
    window.history.replaceState({}, "", "#/new");
    const client = {
      hasThreadControl: true, hasExecutionPermissionControl: true, hasFullAccessControl: false,
      getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace] : [], page: { limit: 100 }, requestID: path })),
      availableModelRoutes: readyModelCatalog(),
      createThread: vi.fn(), changeThreadExecutionPermission: vi.fn(), submitThreadTurn: vi.fn(),
    } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient()}><V2Workbench client={client} /></QueryClientProvider>);
    const user = userEvent.setup();
    const draft = await screen.findByRole("textbox", { name: "开始新对话" });
    await user.type(draft, "保留草稿");
    await user.click(screen.getByRole("button", { name: "请求批准" }));
    const full = screen.getByRole("menuitemradio", { name: "完全访问权限" });
    expect(full).toBeDisabled();
    expect(full).toHaveAccessibleDescription(/当前连接未开启完全访问权限/u);
    await user.click(full);
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(draft).toHaveValue("保留草稿");
    expect(client.createThread).not.toHaveBeenCalled();
    expect(client.changeThreadExecutionPermission).not.toHaveBeenCalled();
    expect(client.submitThreadTurn).not.toHaveBeenCalled();
  });

  it.each(["auto", "full"] as const)("applies %s before submitting the first message from the new conversation composer", async (mode) => {
    window.history.replaceState({}, "", "#/new");
    const activation = deferred<any>();
    const changeThreadExecutionPermission = vi.fn(() => activation.promise);
    const client = {
      hasThreadControl: true, hasExecutionPermissionControl: true, hasFullAccessControl: true,
      getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace] : [], page: { limit: 100 }, requestID: path })),
      availableModelRoutes: readyModelCatalog(),
      createThread: vi.fn().mockResolvedValue({ thread: createdThread }),
      submitThreadTurn: vi.fn().mockResolvedValue({ accepted: true }),
      changeThreadExecutionPermission,
    } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
      <V2Workbench client={client} /></QueryClientProvider>);
    const user = userEvent.setup();
    await user.type(await screen.findByRole("textbox", { name: "开始新对话" }), "直接运行并预览页面");
    await user.click(screen.getByRole("button", { name: "请求批准" }));
    await user.click(screen.getByRole("menuitemradio", { name: mode === "full" ? "完全访问权限" : "帮我批准" }));
    if (mode === "full") {
      const dialog = screen.getByRole("dialog", { name: "确认完全访问权限？" });
      await user.click(within(dialog).getByRole("button", { name: "确认" }));
    }
    expect(changeThreadExecutionPermission).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    await waitFor(() => expect(changeThreadExecutionPermission).toHaveBeenCalledTimes(1));
    expect(changeThreadExecutionPermission).toHaveBeenCalledWith(createdThread.id, {
      mode, confirm_full: mode === "full", reason: "New conversation approval preference selection",
    }, expect.any(String));
    expect(client.submitThreadTurn).not.toHaveBeenCalled();
    await act(async () => activation.resolve({ execution_permission: { approval_mode: mode, full_activation: mode === "full" ? "active" : "inactive" } }));
    await waitFor(() => expect(client.submitThreadTurn).toHaveBeenCalledTimes(1));
  });

  it("keeps each project's unknown creation key when another project's response arrives late", async () => {
    const otherWorkspace = { ...workspace, id: "workspace-second-create", name: "Second project" };
    const otherThread = { ...createdThread, id: "thread-second-create", workspace_id: otherWorkspace.id };
    const firstCreation = deferred<Awaited<ReturnType<APIClient["createThread"]>>>();
    const secondCreation = deferred<Awaited<ReturnType<APIClient["createThread"]>>>();
    const createThread = vi.fn().mockImplementationOnce(() => firstCreation.promise)
      .mockImplementationOnce(() => secondCreation.promise).mockResolvedValueOnce({ thread: otherThread });
    const client = { hasThreadControl: true, createThread,
      getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace, otherWorkspace] : [],
        page: { limit: 100 }, requestID: path })),
      submitThreadTurn: vi.fn().mockResolvedValue({ accepted: true }),
	  availableModelRoutes: readyModelCatalog(),
    } as unknown as APIClient;
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    render(<QueryClientProvider client={queryClient}><V2Workbench client={client} /></QueryClientProvider>);
    const user = userEvent.setup();
    await user.type(await screen.findByRole("textbox", { name: "开始新对话" }), "A项目请求");
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    await user.click(screen.getByRole("button", { name: "接入模型" }));
    await user.click(screen.getByRole("button", { name: "返回应用" }));
    await user.selectOptions(screen.getByRole("combobox", { name: "选择工作区" }), otherWorkspace.id);
    await user.type(screen.getByRole("textbox", { name: "开始新对话" }), "B项目请求");
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    await waitFor(() => expect(createThread).toHaveBeenCalledTimes(2));
    await act(async () => { secondCreation.reject(new Error("B creation response lost")); });
    expect(await screen.findByRole("alert")).toHaveTextContent("B creation response lost");
    await act(async () => { firstCreation.resolve({ thread: createdThread } as Awaited<ReturnType<APIClient["createThread"]>>); });
    expect(window.location.hash).toBe("#/new");
    expect(screen.getByRole("alert")).toHaveTextContent("B creation response lost");
    expect(screen.getByRole("button", { name: "打开已创建的对话" })).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "开始新对话" })).toHaveValue("B项目请求");
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    expect(await screen.findByTestId("v2-conversation")).toHaveTextContent(otherThread.id);
    expect(createThread).toHaveBeenCalledTimes(3);
    expect(createThread.mock.calls[1]).toEqual(createThread.mock.calls[2]);
    expect(createThread.mock.calls[0]![1]).not.toBe(createThread.mock.calls[1]![1]);
    expect(client.submitThreadTurn).toHaveBeenCalledTimes(2);
  });

  it.each(["created", "creation failed", "turn failed"] as const)(
    "keeps task B and its draft when task A finishes in the background: %s", async (outcome) => {
      window.history.replaceState({}, "", "#/new");
      const otherThread = { ...createdThread, id: "thread-existing-b", title: "Existing B" };
      const creation = deferred<Awaited<ReturnType<APIClient["createThread"]>>>();
      const submitThreadTurn = vi.fn().mockImplementation(async (_threadID: string) => {
        if (outcome === "turn failed") throw new APIRequestError("CONFLICT", "A execution failed", 409,
          "failed-turn", undefined, undefined, true);
        return { accepted: true };
      });
      const client = { hasThreadControl: true,
        getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace] : [otherThread],
          page: { limit: 100 }, requestID: path })),
        createThread: vi.fn(() => creation.promise), submitThreadTurn,
        availableModelRoutes: readyModelCatalog(),
      } as unknown as APIClient;
      const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
      render(<QueryClientProvider client={queryClient}><V2Workbench client={client} /></QueryClientProvider>);
      const user = userEvent.setup();
      await user.type(await screen.findByRole("textbox", { name: "开始新对话" }), "A 的首条消息");
      await user.click(screen.getByRole("button", { name: "发送消息" }));
      await waitFor(() => expect(client.createThread).toHaveBeenCalledTimes(1));
      await user.click(screen.getByRole("button", { name: "Existing B" }));
      await user.type(screen.getByRole("textbox", { name: "任务草稿 fixture" }), "B 的独立草稿");
      await act(async () => {
        if (outcome === "creation failed") creation.reject(new Error("A creation response lost"));
        else creation.resolve({ thread: createdThread } as Awaited<ReturnType<APIClient["createThread"]>>);
      });
      await waitFor(() => expect(queryClient.isMutating()).toBe(0));
      expect(window.location.hash).toBe(`#/threads/${otherThread.id}`);
      expect(screen.getByTestId("v2-conversation")).toHaveTextContent(otherThread.id);
      expect(screen.getByRole("textbox", { name: "任务草稿 fixture" })).toHaveValue("B 的独立草稿");
      expect(screen.queryByRole("alert")).not.toBeInTheDocument();
      if (outcome === "creation failed") {
        expect(submitThreadTurn).not.toHaveBeenCalled();
        expect(screen.queryByRole("button", { name: "打开已创建的对话" })).not.toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "新对话" }));
        expect(screen.getByRole("textbox", { name: "开始新对话" })).toHaveValue("A 的首条消息");
      } else {
        expect(submitThreadTurn).toHaveBeenCalledTimes(1);
        expect(submitThreadTurn.mock.calls[0]?.[0]).toBe(createdThread.id);
        await user.click(screen.getByRole("button", { name: "打开已创建的对话" }));
        expect(window.location.hash).toBe(`#/threads/${createdThread.id}`);
        expect(screen.getByRole("textbox", { name: "任务草稿 fixture" })).toHaveValue("");
        expect(screen.queryByRole("button", { name: "打开已创建的对话" })).not.toBeInTheDocument();
        const mutations = queryClient.getMutationCache().findAll({ mutationKey: ["v2", "submit-turn"] });
        if (outcome === "turn failed") {
          expect(mutations).toHaveLength(1);
          expect(mutations[0]?.state).toMatchObject({ variables: { threadID: createdThread.id }, status: "error" });
        } else expect(mutations).toHaveLength(0);
      }
    });

  it("offers an explicit open after leaving and returning to the same new-task page", async () => {
    const creation = deferred<Awaited<ReturnType<APIClient["createThread"]>>>();
    const client = { hasThreadControl: true,
      getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace] : [],
        page: { limit: 100 }, requestID: path })),
      createThread: vi.fn(() => creation.promise), submitThreadTurn: vi.fn().mockResolvedValue({ accepted: true }),
      availableModelRoutes: readyModelCatalog(),
    } as unknown as APIClient;
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    render(<QueryClientProvider client={queryClient}><V2Workbench client={client} /></QueryClientProvider>);
    const user = userEvent.setup();
    await user.type(await screen.findByRole("textbox", { name: "开始新对话" }), "原创建请求");
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    await waitFor(() => expect(client.createThread).toHaveBeenCalledTimes(1));
    await user.click(screen.getByRole("button", { name: "接入模型" }));
    await user.click(screen.getByRole("button", { name: "返回应用" }));
    fireEvent.change(screen.getByRole("textbox", { name: "开始新对话" }), { target: { value: "返回后正在写的新需求" } });
    await act(async () => { creation.resolve({ thread: createdThread } as Awaited<ReturnType<APIClient["createThread"]>>); });
    expect(window.location.hash).toBe("#/new");
    expect(screen.getByRole("textbox", { name: "开始新对话" })).toHaveValue("返回后正在写的新需求");
    await user.click(screen.getByRole("button", { name: "打开已创建的对话" }));
    expect(screen.getByTestId("v2-conversation")).toHaveTextContent(createdThread.id);
  });

  it.each(["created", "response lost"] as const)(
    "retains the durable creation handoff after navigation: %s", async (outcome) => {
      window.history.replaceState({}, "", "#/new");
      useConnectionStore.getState().setHealth({ status: "ok", api_version: "api.v1",
        app_version: "fixture", schema_version: 157, data_store_id: `ds1_${"c".repeat(64)}` });
      const otherThread = { ...createdThread, id: "thread-durable-b", title: "Durable B" };
      const creation = deferred<Awaited<ReturnType<APIClient["createThread"]>>>();
      const submission = deferred<Awaited<ReturnType<APIClient["submitThreadTurn"]>>>();
      const inspectThreadCreationRequest = vi.fn().mockResolvedValue({ kind: "creation",
        workspace_id: workspace.id, state: "not_received", settled: false });
      const client = { baseURL: "/api/v1", hasThreadControl: true,
        getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace] : [otherThread],
          page: { limit: 100 }, requestID: path })),
        get: vi.fn().mockResolvedValue({ thread: createdThread }),
        createThread: vi.fn(() => creation.promise), submitThreadTurn: vi.fn(() => submission.promise),
        inspectThreadCreationRequest, availableModelRoutes: readyModelCatalog(),
      } as unknown as APIClient;
      render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <V2Workbench client={client} />
      </QueryClientProvider>);
      const savedValues = () => Object.entries(window.localStorage)
        .filter(([key]) => key.startsWith("v2_recovery.v1:"))
        .map(([, value]: [string, string]) => JSON.parse(value).value);
      const user = userEvent.setup();
      await user.type(await screen.findByRole("textbox", { name: "开始新对话" }), "持久保存的 A 请求");
      await user.click(screen.getByRole("button", { name: "发送消息" }));
      await waitFor(() => expect(client.createThread).toHaveBeenCalledTimes(1));
      const intent = savedValues().find((value) => value?.version === "v2_creation_recovery.v1");
      expect(intent).toMatchObject({ content: "持久保存的 A 请求", request: { workspace_id: workspace.id } });
      await user.click(screen.getByRole("button", { name: "Durable B" }));
      await user.type(screen.getByRole("textbox", { name: "任务草稿 fixture" }), "B 的当前草稿");
      await act(async () => {
        if (outcome === "response lost") creation.reject(new Error("creation response lost"));
        else creation.resolve({ thread: createdThread } as Awaited<ReturnType<APIClient["createThread"]>>);
      });
      expect(window.location.hash).toBe(`#/threads/${otherThread.id}`);
      expect(screen.getByRole("textbox", { name: "任务草稿 fixture" })).toHaveValue("B 的当前草稿");
      expect(screen.queryByRole("alert")).not.toBeInTheDocument();
      if (outcome === "created") {
        await waitFor(() => expect(client.submitThreadTurn).toHaveBeenCalledTimes(1));
        expect(savedValues().find((value) => value?.operationKey === `v2-thread-create-turn-${intent.operationID}`))
          .toMatchObject({ threadID: createdThread.id, workspaceID: workspace.id, content: intent.content });
        expect(savedValues().filter((value) => value?.version === "v2_creation_recovery.v1")).toEqual([]);
        await act(async () => { submission.resolve({ accepted: true } as unknown as Awaited<ReturnType<APIClient["submitThreadTurn"]>>); });
        await waitFor(() => expect(savedValues().find((value) => value?.operationKey === `v2-thread-create-turn-${intent.operationID}`)).toBeUndefined());
        expect(screen.getByRole("textbox", { name: "任务草稿 fixture" })).toHaveValue("B 的当前草稿");
        await user.click(screen.getByRole("button", { name: "打开已创建的对话" }));
      } else {
        expect(client.submitThreadTurn).not.toHaveBeenCalled();
        inspectThreadCreationRequest.mockResolvedValue({ kind: "creation", workspace_id: workspace.id,
          state: "completed", settled: true, thread_id: createdThread.id, run_id: createdThread.last_run_id,
          session_id: "session-created", request_fingerprint: "d".repeat(64) });
        await user.click(screen.getByRole("button", { name: "新对话" }));
        expect(screen.getByRole("textbox", { name: "开始新对话" })).toHaveValue("持久保存的 A 请求");
        await user.click(await screen.findByRole("button", { name: "打开原对话" }));
        expect(client.submitThreadTurn).not.toHaveBeenCalled();
      }
      expect(window.location.hash).toBe(`#/threads/${createdThread.id}`);
      expect(client.createThread).toHaveBeenCalledTimes(1);
    });

  it.each(["creation failed", "turn failed"] as const)(
    "preserves a newer creation error after switching projects and returning: %s", async (outcome) => {
      const otherWorkspace = { ...workspace, id: "workspace-round-trip", name: "Other project" };
      const creation = deferred<Awaited<ReturnType<APIClient["createThread"]>>>();
      const createThread = vi.fn().mockImplementationOnce(() => creation.promise)
        .mockRejectedValueOnce(new Error("new request failed"));
      const client = { hasThreadControl: true, createThread,
        getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [workspace, otherWorkspace] : [],
          page: { limit: 100 }, requestID: path })),
        submitThreadTurn: vi.fn().mockRejectedValue(new APIRequestError("old turn failed", "CONFLICT", 409,
          "failed-turn", undefined, undefined, true)), availableModelRoutes: readyModelCatalog(),
      } as unknown as APIClient;
      const queries = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
      render(<QueryClientProvider client={queries}><V2Workbench client={client} /></QueryClientProvider>);
      const user = userEvent.setup();
      await user.type(await screen.findByRole("textbox", { name: "开始新对话" }), "旧创建请求");
      await user.click(screen.getByRole("button", { name: "发送消息" }));
      await waitFor(() => expect(createThread).toHaveBeenCalledTimes(1));
      await user.selectOptions(screen.getByRole("combobox", { name: "选择工作区" }), otherWorkspace.id);
      await user.selectOptions(screen.getByRole("combobox", { name: "选择工作区" }), workspace.id);
      fireEvent.change(screen.getByRole("textbox", { name: "开始新对话" }), { target: { value: "新创建请求" } });
      await user.click(screen.getByRole("button", { name: "发送消息" }));
      expect(await screen.findByRole("alert")).toHaveTextContent("new request failed");
      await act(async () => {
        if (outcome === "creation failed") creation.reject(new Error("old creation failed"));
        else creation.resolve({ thread: createdThread } as Awaited<ReturnType<APIClient["createThread"]>>);
      });
      await waitFor(() => expect(queries.isMutating()).toBe(0));
      expect(screen.getByRole("alert")).toHaveTextContent("new request failed");
      expect(screen.getByRole("textbox", { name: "开始新对话" })).toHaveValue("新创建请求");
      expect(screen.getByRole("button", { name: "发送消息" })).toBeEnabled();
      expect(window.location.hash).toBe("#/new");
    });
});

it("switches the new conversation and shell language without changing user project names or thread titles", async () => {
  window.history.replaceState({}, "", "#/new");
  const project = { ...workspace, name: "我的新对话项目" };
  const thread = { ...createdThread, title: "新对话：排查连接" };
  const client = Object.assign(navigationClient(), {
    getPage: vi.fn(async (path: string) => ({ items: path === "/workspaces" ? [project] : [thread],
      page: { limit: 100 }, requestID: path })),
  });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <LocaleSwitch /><V2Workbench client={client} /></QueryClientProvider>);
  const user = userEvent.setup();
  await screen.findByRole("region", { name: "项目 我的新对话项目" });
  const input = screen.getByRole("textbox", { name: "开始新对话" });
  await user.type(input, "保持这段新对话需求");
  expect(screen.getByRole("heading", { name: "接下来要做什么？" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "隐藏侧栏" })).toBeInTheDocument();

  await user.click(screen.getByRole("button", { name: "Switch test language" }));
  expect(screen.getByRole("heading", { name: "What would you like to do next?" })).toBeInTheDocument();
  expect(screen.queryByRole("heading", { name: "接下来要做什么？" })).not.toBeInTheDocument();
  expect(screen.getByRole("navigation", { name: "Conversation navigation" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Hide sidebar" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Task configuration" })).toHaveTextContent("Task configuration");
  expect(screen.getByRole("button", { name: "Connect project" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Plan mode" })).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Rule-based search" })).not.toBeInTheDocument();
  expect(input).toHaveAttribute("placeholder", "Enter a task or question…");
  expect(input).toHaveValue("保持这段新对话需求");
  const group = screen.getByRole("region", { name: "Project 我的新对话项目" });
  expect(within(group).getByText("我的新对话项目")).toBeInTheDocument();
  expect(within(group).getByRole("button", { name: "新对话：排查连接" })).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "新对话：排查连接 chat options" }));
  expect(screen.getByRole("menuitem", { name: "Archive 新对话：排查连接" })).toBeInTheDocument();
  expect(window.localStorage.getItem("universal-code.locale.v1")).toBe("en-US");

  await user.click(screen.getByRole("button", { name: "Switch test language" }));
  expect(screen.getByRole("heading", { name: "接下来要做什么？" })).toBeInTheDocument();
  expect(screen.getByRole("navigation", { name: "对话导航" })).toBeInTheDocument();
  expect(input).toHaveAttribute("placeholder", "输入任务或问题…");
  expect(input).toHaveValue("保持这段新对话需求");
  expect(screen.getByRole("button", { name: "新对话：排查连接" })).toBeInTheDocument();
  expectNoNavigationWrites(client);
});

// Retain textarea coverage through the supported plain-text editing mode.
beforeEach(() => {
  localStorage.setItem("universal-code.locale.v1", "zh-CN");
  localStorage.setItem("universal-code.composer-plain-text", "true");
});
