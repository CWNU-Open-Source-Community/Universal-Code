import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useState } from "react";
import { beforeEach, afterEach, describe, expect, it, vi } from "vitest";
import { LocaleProvider } from "../../lib/locale";
import type { SharedBrowserState, SharedBrowserSurface } from "../../lib/desktop-shared-browser";
import { V2SharedBrowser } from "./shared-browser";
import { V2DraftBrowserWorkspace } from "./draft-browser-workspace";
import * as desktopBridge from "../../lib/desktop-bridge";
import { V2WorkspaceDock } from "./workspace-dock";
import { defaultWorkspaceWidth, focusWorkspaceSingletonTab, getThreadWorkspaceState, setWorkspaceWidth, useThreadWorkspaceState, useWorkspaceLayout } from "../workspace-tabs";
import type { APIClient } from "../../api/client";
import type { ThreadDetailView } from "../../api/types";
import { useConnectionStore } from "../../state/connection";
import { bindDraftSharedBrowser, draftSharedBrowserAdoption } from "../shared-browser-session";

const rpc = vi.hoisted(() => ({ open: vi.fn(), get: vi.fn(), command: vi.fn(), surface: vi.fn() }));
vi.mock("../../lib/desktop-shared-browser", async (original) => ({ ...await original<typeof import("../../lib/desktop-shared-browser")>(),
  openSharedBrowser: rpc.open, getSharedBrowser: rpc.get, commandSharedBrowser: rpc.command, setSharedBrowserSurface: rpc.surface }));
const initial: SharedBrowserState = { protocol_version: "desktop_shared_browser.v1", workspace_id: "workspace-ui", session_id: "session-ui",
  revision: 1, state: "ready", control_owner: "agent", fullscreen: false, active_tab_id: "tab-ui",
  tabs: [{ tab_id: "tab-ui", title: "Example", url: "https://example.com/", loading: false, can_go_back: true, can_go_forward: false }] };
const rect = { x: 400, y: 150, left: 400, top: 150, right: 900, bottom: 750, width: 500, height: 600, toJSON() {} };
const mount = (props: { workspaceID: string; threadID?: string; runID?: string } = { workspaceID: "workspace-ui" }) =>
  render(<LocaleProvider><V2SharedBrowser {...props} /></LocaleProvider>);

beforeEach(() => {
  rpc.open.mockReset().mockResolvedValue(initial);
  rpc.get.mockReset().mockResolvedValue(initial);
  rpc.command.mockReset().mockImplementation(async () => ({ ...initial, revision: 2 }));
  rpc.surface.mockReset().mockImplementation(async (request: SharedBrowserSurface) => ({ ...request }));
  vi.stubGlobal("ResizeObserver", class { observe() {} disconnect() {} unobserve() {} });
  vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1280);
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue(rect);
  vi.spyOn(HTMLElement.prototype, "getClientRects").mockReturnValue([rect] as unknown as DOMRectList);
});
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

describe("native shared-browser controls", () => {
  it("keeps arrow-key focus during a delayed tab selection without issuing another command", async () => {
    const tabs = [...initial.tabs, { ...initial.tabs[0], tab_id: "tab-two", title: "Second" }];
    const pages = { ...initial, tabs };
    rpc.open.mockResolvedValue(pages);
    rpc.get.mockResolvedValue(pages);
    let resolve!: (state: SharedBrowserState) => void;
    rpc.command.mockReturnValueOnce(new Promise<SharedBrowserState>((done) => { resolve = done; }))
      .mockResolvedValueOnce({ ...pages, revision: 3 });
    mount();
    const first = await screen.findByRole("tab", { name: "Example" });
    const second = screen.getByRole("tab", { name: "Second" });
    first.focus();
    fireEvent.keyDown(first, { key: "ArrowRight" });
    expect(second).toHaveFocus();
    expect(second).toBeEnabled();
    expect(second).toHaveAttribute("aria-disabled", "true");
    fireEvent.click(first);
    fireEvent.keyDown(second, { key: "ArrowLeft" });
    expect(second).toHaveFocus();
    expect(rpc.command).toHaveBeenCalledExactlyOnceWith(initial.session_id, "select_tab", { tab_id: "tab-two" });
    await act(async () => { resolve({ ...pages, revision: 2, active_tab_id: "tab-two" }); });
    expect(second).toHaveFocus();
    expect(second).toHaveAttribute("aria-selected", "true");
    expect(second).not.toHaveAttribute("aria-disabled");
    fireEvent.keyDown(second, { key: "ArrowLeft" });
    await waitFor(() => expect(first).toHaveAttribute("aria-selected", "true"));
    expect(first).toHaveFocus();
    expect(rpc.command).toHaveBeenCalledTimes(2);
  });

  it("leaves focus where the user moved it before a blank tab becomes active", async () => {
    const tabs = [...initial.tabs, { ...initial.tabs[0], tab_id: "blank", url: "about:blank" }];
    const pages = { ...initial, tabs };
    rpc.open.mockResolvedValue(pages);
    rpc.get.mockResolvedValue(pages);
    let resolve!: (state: SharedBrowserState) => void;
    rpc.command.mockReturnValueOnce(new Promise<SharedBrowserState>((done) => { resolve = done; }));
    render(<LocaleProvider><button type="button">Other control</button><V2SharedBrowser workspaceID="workspace-ui" /></LocaleProvider>);
    const first = await screen.findByRole("tab", { name: "Example" });
    fireEvent.keyDown(first, { key: "ArrowRight" });
    const outside = screen.getByRole("button", { name: "Other control" });
    outside.focus();
    await act(async () => { resolve({ ...pages, revision: 2, active_tab_id: "blank" }); });
    expect(screen.getByRole("tab", { name: "新标签页" })).toHaveAttribute("aria-selected", "true");
    expect(outside).toHaveFocus();
  });

  it("navigates an explicitly selected local preview once even if the host rejects it", async () => {
    const request = { url: "http://127.0.0.1:3200/app" };
    const consumed = vi.fn();
    rpc.command.mockRejectedValueOnce(new Error("navigation rejected"));
    const preview = (active: boolean) => <LocaleProvider><V2SharedBrowser workspaceID="workspace-ui"
      previewNavigation={request} active={active} onPreviewConsumed={consumed} /></LocaleProvider>;
    const view = render(preview(false));
    await screen.findByText("Example");
    expect(rpc.command).not.toHaveBeenCalled();
    view.rerender(preview(true));
    expect(await screen.findByRole("alert")).toHaveTextContent("navigation rejected");
    expect(consumed).toHaveBeenCalledOnce();
    expect(rpc.command).toHaveBeenCalledExactlyOnceWith(initial.session_id, "navigate", { tab_id: initial.active_tab_id, url: request.url });
    view.rerender(preview(false));
    view.rerender(preview(true));
    await waitFor(() => expect(rpc.get).toHaveBeenCalled());
    expect(rpc.command).toHaveBeenCalledOnce();
  });

  it("rejects an external URL passed through the local preview entry", async () => {
    render(<LocaleProvider><V2SharedBrowser workspaceID="workspace-ui" previewNavigation={{ url: "https://example.com/" }} /></LocaleProvider>);
    expect(await screen.findByRole("alert")).toHaveTextContent("预览地址必须是本机");
    expect(rpc.command).not.toHaveBeenCalled();
  });

  it("hands off the displayed tab only when explicitly requested", async () => {
    const tabs = [...initial.tabs, { ...initial.tabs[0], tab_id: "tab-two", title: "Second" }];
    const shared = { ...initial, tabs, run_id: "run-ui", agent_tab_id: initial.active_tab_id, active_tab_id: "tab-two" };
    rpc.open.mockResolvedValue(shared);
    rpc.get.mockResolvedValue(shared);
    rpc.command.mockResolvedValue({ ...shared, revision: 2, agent_tab_id: "tab-two" });
    mount();
    expect(await screen.findByRole("tab", { name: "Example" })).toHaveAccessibleDescription("Agent 正在使用");
    expect(rpc.command).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "将当前标签页交给 Agent" }));
    expect(rpc.command).toHaveBeenCalledWith(initial.session_id, "release_control", { tab_id: "tab-two" });
    await waitFor(() => expect(screen.getByRole("tab", { name: "Second" })).toHaveAccessibleDescription("Agent 正在使用"));
  });
  it("resends the same geometry after a failed native update", async () => {
    rpc.surface.mockRejectedValueOnce(new Error("surface unavailable"));
    mount();
    await waitFor(() => expect(rpc.surface).toHaveBeenCalled());
    fireEvent(window, new Event("resize"));
    await waitFor(() => expect(rpc.surface.mock.calls.filter(([request]) => request.visible).length).toBeGreaterThan(1));
    expect(rpc.surface.mock.calls[1][0].bounds).toEqual(rpc.surface.mock.calls[0][0].bounds);
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
  });
  it("clears a polling failure when the next refresh succeeds", async () => {
    rpc.get.mockRejectedValueOnce(new Error("poll unavailable"));
    mount();
    expect(await screen.findByRole("alert")).toHaveTextContent("poll unavailable");
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
  });
  it("opens without a Run, uses native commands, and does not gate user controls on Agent ownership", async () => {
    const view = mount();
    const address = await screen.findByRole("textbox", { name: "浏览器地址" });
    await waitFor(() => expect(address).toBeEnabled());
    expect(rpc.open).toHaveBeenCalledWith({ workspace_id: "workspace-ui", adopt_session_id: undefined });
    expect(view.container.querySelector("canvas, iframe")).toBeNull();
    expect(screen.queryByRole("button", { name: /接管|交还/ })).not.toBeInTheDocument();
    fireEvent.change(address, { target: { value: "https://example.org/login" } });
    fireEvent.submit(address.closest("form")!);
    await waitFor(() => expect(rpc.command).toHaveBeenCalledWith("session-ui", "navigate", { tab_id: "tab-ui", url: "https://example.org/login" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "后退" })).toBeEnabled());
    fireEvent.click(screen.getByRole("button", { name: "后退" }));
    await waitFor(() => expect(rpc.command).toHaveBeenCalledWith("session-ui", "back", { tab_id: "tab-ui" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "新建浏览器标签页" })).toBeEnabled());
    fireEvent.click(screen.getByRole("button", { name: "新建浏览器标签页" }));
    await waitFor(() => expect(rpc.command).toHaveBeenCalledWith("session-ui", "new_tab", { url: "about:blank" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "全屏浏览器" })).toBeEnabled());
    fireEvent.click(screen.getByRole("button", { name: "全屏浏览器" }));
    await waitFor(() => expect(rpc.command).toHaveBeenCalledWith("session-ui", "enter_fullscreen", {}));
  });
  it("rejects non-web navigation and preserves an address draft while the host redirects", async () => {
    rpc.get.mockResolvedValue({ ...initial, revision: 3, tabs: [{ ...initial.tabs[0], url: "https://example.com/redirected" }] });
    mount();
    const address = await screen.findByRole("textbox", { name: "浏览器地址" });
    await waitFor(() => expect(address).toHaveValue("https://example.com/"));
    act(() => address.focus());
    fireEvent.change(address, { target: { value: "javascript:alert(1)" } });
    fireEvent.submit(address.closest("form")!);
    expect(await screen.findByRole("alert")).toHaveTextContent("http://");
    expect(rpc.command).not.toHaveBeenCalled();
    await waitFor(() => expect(rpc.get).toHaveBeenCalled());
    expect(address).toHaveValue("javascript:alert(1)");
    fireEvent.keyDown(address, { key: "Escape" });
    expect(address).toHaveValue("https://example.com/redirected");
  });
  it("sends CSS viewport geometry and DPI, hides for menus and on unmount without closing the session", async () => {
    const view = mount();
    await waitFor(() => expect(rpc.surface).toHaveBeenCalledWith(expect.objectContaining({ session_id: "session-ui", visible: true,
      device_scale_factor: window.devicePixelRatio, bounds: { x: 400, y: 150, width: 500, height: 600 } })));
    const menu = document.createElement("div"); menu.setAttribute("role", "menu");
    act(() => document.body.append(menu));
    await waitFor(() => expect(rpc.surface.mock.lastCall?.[0].visible).toBe(false));
    act(() => menu.remove());
    await waitFor(() => expect(rpc.surface.mock.lastCall?.[0].visible).toBe(true));
    const lastVisibleRevision = rpc.surface.mock.lastCall![0].layout_revision;
    view.unmount();
    expect(rpc.surface.mock.lastCall?.[0]).toMatchObject({ visible: false, bounds: { width: 0, height: 0 } });
    expect(rpc.surface.mock.lastCall![0].layout_revision).toBeGreaterThan(lastVisibleRevision);
    expect(rpc.command).not.toHaveBeenCalled();
  });
  it("hides a late Open result after leaving its workspace", async () => {
    let resolve!: (state: SharedBrowserState) => void;
    rpc.open.mockReturnValue(new Promise<SharedBrowserState>((done) => { resolve = done; }));
    const view = mount(); view.unmount();
    await act(async () => resolve(initial));
    expect(rpc.surface).toHaveBeenCalledWith(expect.objectContaining({ session_id: "session-ui", visible: false }));
  });
  it("does not adopt a draft Open response from an earlier connection", async () => {
    const connectionGeneration = useConnectionStore.getState().connectionGeneration;
    const workspaceID = "late-open-after-reconnect";
    let resolve!: (state: SharedBrowserState) => void;
    rpc.open.mockReturnValueOnce(new Promise<SharedBrowserState>((done) => { resolve = done; }));
    const view = mount({ workspaceID });
    try {
      act(() => useConnectionStore.setState({ connectionGeneration: connectionGeneration + 1 }));
      await act(async () => resolve({ ...initial, workspace_id: workspaceID, session_id: "old-connection-session" }));
      bindDraftSharedBrowser(workspaceID, "new-connection-thread");
      expect(draftSharedBrowserAdoption(workspaceID, "new-connection-thread")).toBeUndefined();
      expect(rpc.surface).toHaveBeenCalledWith(expect.objectContaining({ session_id: "old-connection-session", visible: false }));
      expect(screen.queryByRole("tab", { name: "Example" })).not.toBeInTheDocument();
    } finally {
      view.unmount();
      act(() => useConnectionStore.setState({ connectionGeneration }));
    }
  });
  it("shows actual tools and host history on the new-tab page while hiding the native surface", async () => {
    const tool = vi.fn();
    rpc.open.mockResolvedValue({ ...initial, tabs: [{ ...initial.tabs[0], title: "", url: "about:blank" }],
      history: [{ url: "https://example.com/actual-visit", title: "已访问报告", visited_at: "2026-11-12T05:00:00Z" }] });
    render(<LocaleProvider><V2SharedBrowser workspaceID="workspace-ui" tools={[{ id: "files", label: "文件", icon: null, onOpen: tool }]} /></LocaleProvider>);
    expect(await screen.findByRole("region", { name: "新标签页" })).toBeVisible();
    expect(screen.getByRole("textbox", { name: "浏览器地址" })).toHaveValue("");
    fireEvent.click(screen.getByRole("button", { name: "文件" }));
    expect(tool).toHaveBeenCalledOnce();
    await waitFor(() => expect(rpc.surface).toHaveBeenCalledWith(expect.objectContaining({ visible: false })));
    expect(rpc.surface.mock.calls.every(([request]) => request.visible === false)).toBe(true);
    fireEvent.click(screen.getByRole("button", { name: /已访问报告/ }));
    await waitFor(() => expect(rpc.command).toHaveBeenCalledWith("session-ui", "navigate", { tab_id: "tab-ui", url: "https://example.com/actual-visit" }));
    await waitFor(() => expect(rpc.surface.mock.lastCall?.[0].visible).toBe(true));
  });
  it("renders one draft workspace tab bar and restores split after OS fullscreen", async () => {
    vi.spyOn(desktopBridge, "desktopSharedBrowserEnabled").mockReturnValue(true);
    let revision = 1;
    rpc.command.mockImplementation(async (_session, name) => ({ ...initial, revision: ++revision, fullscreen: name === "enter_fullscreen" }));
    const view = render(<LocaleProvider><V2DraftBrowserWorkspace workspaceID="workspace-ui">{trigger => <section><header>{trigger}</header><p>草稿</p></section>}</V2DraftBrowserWorkspace></LocaleProvider>);
    fireEvent.click(screen.getByRole("button", { name: "浏览器" }));
    expect(await screen.findByRole("tab", { name: "Example" })).toBeVisible();
    expect(screen.getAllByRole("tablist")).toHaveLength(1);
    expect(screen.queryByRole("tab", { name: "浏览器" })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "全屏浏览器" }));
    await waitFor(() => expect(view.container.querySelector(".v2-conversation-stage")).toHaveClass("is-full-view"));
    fireEvent.click(screen.getByRole("button", { name: "退出全屏" }));
    await waitFor(() => expect(view.container.querySelector(".v2-conversation-stage")).not.toHaveClass("is-full-view"));
  });
  it.each(["draft", "conversation"])("keeps %s divider dragging outside page input and restores the native surface afterward", async (kind) => {
    vi.spyOn(desktopBridge, "desktopSharedBrowserEnabled").mockReturnValue(true);
    const workspaceID = `resize-${kind}`, scope = kind === "draft" ? `draft:${workspaceID}` : `resize-thread-${kind}`;
    rpc.open.mockResolvedValue({ ...initial, workspace_id: workspaceID });
    rpc.get.mockResolvedValue({ ...initial, workspace_id: workspaceID });
    focusWorkspaceSingletonTab(scope, "browser");
    function Dock() {
      const state = useThreadWorkspaceState(scope);
      const [liveWidth, setLiveWidth] = useState<number | null>(null);
      const layout = useWorkspaceLayout(state.width, liveWidth);
      return <div className="v2-conversation-stage" ref={layout.stageRef}><div className="v2-workbench-slot is-open" data-resizing={liveWidth !== null || undefined}>
        <V2WorkspaceDock client={{} as APIClient} threadID={scope} detail={{ thread: { workspace_id: workspaceID } } as ThreadDetailView}
          currentRunID="run-ui" workspaceName="工作区" working={false} docked panelVisible state={state} layout={layout}
          fullViewShortcutLabel="" onToggleFullView={() => {}} onCollapse={() => {}} returnFocusRef={{ current: null }}
          canQuote={false} onReturnToDraft={() => {}} onRequestChange={() => {}} canRequestPreviewStart={false} onRequestPreviewStart={() => {}}
          onLiveWidthChange={setLiveWidth} />
      </div></div>;
    }
    const view = render(<LocaleProvider>{kind === "draft"
      ? <V2DraftBrowserWorkspace workspaceID={workspaceID}>{trigger => <section>{trigger}</section>}</V2DraftBrowserWorkspace>
      : <Dock />}</LocaleProvider>);
    await waitFor(() => expect(rpc.surface.mock.lastCall?.[0].visible).toBe(true));
    const handle = screen.getByRole("separator");
    let captured = false;
    const release = vi.fn(() => { captured = false; });
    Object.assign(handle, { setPointerCapture: vi.fn(() => { captured = true; }), hasPointerCapture: () => captured, releasePointerCapture: release });
    const pointer = (type: string, x: number) => {
      const event = new MouseEvent(type, { bubbles: true, button: 0, clientX: x });
      Object.defineProperty(event, "pointerId", { value: 7 });
      fireEvent(handle, event);
    };
    pointer("pointerdown", 700);
    pointer("pointermove", 620);
    await waitFor(() => expect(rpc.surface.mock.lastCall?.[0].visible).toBe(false));
    expect(view.container.querySelector(".v2-workbench-slot")).toHaveAttribute("data-resizing", "true");
    expect(rpc.command).not.toHaveBeenCalled();
    expect(handle).toHaveAttribute("aria-valuenow", String(defaultWorkspaceWidth + 80));
    pointer("pointerup", 620);
    await waitFor(() => expect(handle).toHaveAttribute("aria-valuenow", String(defaultWorkspaceWidth + 80)));
    await waitFor(() => expect(rpc.surface.mock.lastCall?.[0].visible).toBe(true));
    expect(release).toHaveBeenCalledWith(7);
    expect(view.container.querySelector(".v2-workbench-slot")).not.toHaveAttribute("data-resizing");
  });
  it("keeps the draft browser preference when clipped and starts keyboard resizing at the visible edge", async () => {
    vi.spyOn(desktopBridge, "desktopSharedBrowserEnabled").mockReturnValue(true);
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(851);
    const scope = "draft:workspace-ui";
    focusWorkspaceSingletonTab(scope, "browser");
    setWorkspaceWidth(scope, 691);
    render(<LocaleProvider><V2DraftBrowserWorkspace workspaceID="workspace-ui">{trigger => <section>{trigger}</section>}</V2DraftBrowserWorkspace></LocaleProvider>);
    const handle = await screen.findByRole("separator", { name: "调整浏览器宽度" });
    expect(handle).toHaveAttribute("aria-valuemax", "511");
    expect(handle).toHaveAttribute("aria-valuenow", "511");
    Object.assign(handle, { setPointerCapture: vi.fn(), releasePointerCapture: vi.fn() });
    fireEvent.pointerDown(handle, { button: 0, pointerId: 1, clientX: 340 });
    fireEvent.pointerUp(handle, { pointerId: 1, clientX: 340 });
    expect(getThreadWorkspaceState(scope).width).toBe(691);
    fireEvent.keyDown(handle, { key: "ArrowRight" });
    expect(handle).toHaveAttribute("aria-valuenow", "495");
  });
  it("does not exit OS fullscreen for a modal but exits when the browser container unmounts", async () => {
    const changed = vi.fn();
    rpc.open.mockResolvedValue({ ...initial, fullscreen: true });
    const view = render(<LocaleProvider><V2SharedBrowser workspaceID="workspace-ui" onFullscreenChange={changed} /></LocaleProvider>);
    await waitFor(() => expect(changed).toHaveBeenCalledWith(true));
    const menu = document.createElement("div"); menu.setAttribute("role", "menu");
    act(() => document.body.append(menu));
    await waitFor(() => expect(rpc.surface.mock.lastCall?.[0].visible).toBe(false));
    expect(rpc.command).not.toHaveBeenCalled();
    act(() => menu.remove());
    view.unmount();
    expect(rpc.command).toHaveBeenCalledWith("session-ui", "exit_fullscreen");
    expect(changed).toHaveBeenLastCalledWith(false);
  });
  it("keeps native pages alongside other workspace tabs in the same dock tab list", async () => {
    vi.spyOn(desktopBridge, "desktopSharedBrowserEnabled").mockReturnValue(true);
    const pages = { ...initial, tabs: [...initial.tabs, { ...initial.tabs[0], tab_id: "tab-two", title: "Second" }] };
    rpc.open.mockResolvedValue(pages); rpc.get.mockResolvedValue(pages);
    let revision = 1;
    rpc.command.mockImplementation(async (_session, _command, options) => ({ ...pages, revision: ++revision, active_tab_id: options?.tab_id ?? pages.active_tab_id }));
    const threadID = "unified-dock-test";
    focusWorkspaceSingletonTab(threadID, "browser");
    focusWorkspaceSingletonTab(threadID, "records");
    focusWorkspaceSingletonTab(threadID, "browser");
    function Dock() {
      const state = useThreadWorkspaceState(threadID);
      return <V2WorkspaceDock client={{} as APIClient} threadID={threadID} detail={{ thread: { workspace_id: "workspace-ui" } } as ThreadDetailView}
        currentRunID="run-ui" workspaceName="工作区" working={false} docked panelVisible state={state} layout={{ width: state.width, maximum: 940 }}
        fullViewShortcutLabel="" onToggleFullView={() => {}} onCollapse={() => {}} returnFocusRef={{ current: null }}
        canQuote={false} onReturnToDraft={() => {}} onRequestChange={() => {}} canRequestPreviewStart={false} onRequestPreviewStart={() => {}}
        recordsContent={<p>真实记录面板</p>} />;
    }
    render(<LocaleProvider><Dock /></LocaleProvider>);
    const nativeTab = await screen.findByRole("tab", { name: "Example" });
    expect(screen.getAllByRole("tablist")).toHaveLength(1);
    expect(screen.queryByRole("tab", { name: "浏览器" })).not.toBeInTheDocument();
    const secondTab = screen.getByRole("tab", { name: "Second" });
    fireEvent.keyDown(nativeTab, { key: "ArrowRight" });
    await waitFor(() => expect(secondTab).toHaveAttribute("aria-selected", "true"));
    expect(secondTab).toHaveFocus();
    fireEvent.keyDown(secondTab, { key: "End" });
    expect(await screen.findByText("真实记录面板")).toBeVisible();
    const recordsTab = screen.getByRole("tab", { name: "执行记录" });
    expect(recordsTab).toHaveFocus();
    expect(nativeTab).toBeVisible();
    expect(nativeTab).toHaveAttribute("aria-selected", "false");
    await waitFor(() => expect(rpc.surface.mock.lastCall?.[0].visible).toBe(false));
    fireEvent.keyDown(recordsTab, { key: "ArrowLeft" });
    await waitFor(() => expect(rpc.surface.mock.lastCall?.[0].visible).toBe(true));
    expect(secondTab).toHaveFocus();
    fireEvent.keyDown(secondTab, { key: "Home" });
    await waitFor(() => expect(nativeTab).toHaveAttribute("aria-selected", "true"));
    expect(nativeTab).toHaveFocus();
    expect(nativeTab).toHaveAttribute("aria-selected", "true");
    expect(rpc.open).toHaveBeenCalledOnce();
    const addTab = screen.getByRole("button", { name: "新建或切换工作区标签" });
    fireEvent.keyDown(addTab, { key: "ArrowUp" });
    expect(screen.getAllByRole("menuitem").at(-1)).toHaveFocus();
    const firstItem = screen.getByRole("menuitem", { name: "新建文件标签" });
    fireEvent.keyDown(document.activeElement!, { key: "Home" });
    expect(firstItem).toHaveFocus();
    fireEvent.keyDown(firstItem, { key: "Escape" });
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    expect(addTab).toHaveFocus();
    fireEvent.click(addTab);
    fireEvent.click(screen.getByRole("menuitem", { name: "关闭浏览器面板" }));
    expect(screen.queryByRole("tab", { name: "Example" })).toBeNull();
    expect(await screen.findByText("真实记录面板")).toBeVisible();
  });
});
