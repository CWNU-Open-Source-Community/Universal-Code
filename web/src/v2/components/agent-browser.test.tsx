import type { ReactElement } from "react";
import type { RenderOptions } from "@testing-library/react";
import { LocaleProvider } from "../../lib/locale";
import { act, cleanup, fireEvent, render as renderComponent, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { APIRequestError, type APIClient } from "../../api/client";
import { V2AgentBrowser } from "./agent-browser";
import { agentBrowserQueryKey } from "../../api/agent-browser";

const status = (runID = "run-browser", sessionID = "agent-browser-one") => ({
  version: "agent_browser_status.v1", run_id: runID, session_id: sessionID, generation: 1,
  state: "ready", available: true, can_start: true, product: "edge", headless: true,
  url: "https://example.com/report", title: `Report ${runID}`, document_epoch: 2,
  last_action: "browser_navigate", updated_at: "2026-09-22T10:00:00Z",
  screenshot: { locator: `agent-browser/${sessionID}/capture.png`, sha256: "a".repeat(64), byte_size: 3, mime_type: "image/png" },
  cleanup_pending: false, tree_reaped: false, profile_removed: false,
});

function draw(client: APIClient, runID = "run-browser", onClose?: () => void) {
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 }, mutations: { retry: false } } });
  const view = render(<QueryClientProvider client={queries}><V2AgentBrowser client={client} runID={runID} running={false} onClose={onClose} /></QueryClientProvider>);
  return { ...view, queries };
}

beforeEach(() => vi.stubGlobal("URL", Object.assign(URL, {
  createObjectURL: vi.fn(() => "blob:agent-browser"), revokeObjectURL: vi.fn(),
})));
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

it("uses a read-only GET and renders only a verified screenshot", async () => {
  const get = vi.fn(async () => status());
  const postControl = vi.fn();
  const downloadVerifiedImage = vi.fn(async () => new Blob(["png"], { type: "image/png" }));
  const client = { baseURL: "/api/v1", get, postControl, downloadVerifiedImage } as unknown as APIClient;
  draw(client);
  expect(await screen.findByText("Report run-browser")).toBeInTheDocument();
  await screen.findByRole("img", { name: "Agent 浏览器页面：Report run-browser" });
  expect(get).toHaveBeenCalledWith("/runs/run-browser/agent-browser", {}, expect.any(AbortSignal));
  expect(postControl).not.toHaveBeenCalled();
  expect(downloadVerifiedImage).toHaveBeenCalledWith(expect.stringContaining("session_id=agent-browser-one"),
    status().screenshot, expect.any(AbortSignal));
  expect(screen.queryByRole("switch", { name: "允许联网" })).not.toBeInTheDocument();
  expect(screen.queryByText(/浏览器在后台运行/)).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: /打开/ })).not.toBeInTheDocument();
});

async function decodeScreenshot() {
  const image = await screen.findByRole("img", { name: "Agent 浏览器页面：Report run-browser" });
  Object.defineProperties(image, { naturalWidth: { value: 1600 }, naturalHeight: { value: 900 } });
  fireEvent.load(image);
  return screen.getByRole("button", { name: "查看浏览器截图原图" });
}

it("opens the decoded screenshot at its original dimensions and reuses verified bytes for copy and download", async () => {
  const png = new Blob(["verified PNG"], { type: "image/png" });
  const items: Record<string, Blob | Promise<Blob>>[] = [];
  vi.stubGlobal("ClipboardItem", class { constructor(data: Record<string, Blob | Promise<Blob>>) { items.push(data); } });
  const write = vi.fn(async () => {});
  vi.stubGlobal("navigator", Object.create(navigator, { clipboard: { value: { write } } }));
  const client = { baseURL: "/api/v1", get: vi.fn(async () => status()), postControl: vi.fn(),
    downloadVerifiedImage: vi.fn(async () => png) } as unknown as APIClient;
  draw(client);
  expect(await screen.findByRole("button", { name: "查看浏览器截图原图" })).toBeDisabled();
  const trigger = await decodeScreenshot();
  trigger.focus();
  fireEvent.click(trigger);
  const dialog = screen.getByRole("dialog", { name: "图片预览 agent-browser-aaaaaaaaaaaa.png" });
  fireEvent.click(within(dialog).getByRole("button", { name: "100%" }));
  expect(within(dialog).getByRole("img")).toHaveStyle({ width: "1600px", height: "900px" });
  const download = within(dialog).getByRole("link", { name: "下载原图 agent-browser-aaaaaaaaaaaa.png" });
  expect(download).toHaveAttribute("href", "blob:agent-browser");
  expect(download).toHaveAttribute("download", "agent-browser-aaaaaaaaaaaa.png");
  expect(write).not.toHaveBeenCalled();
  fireEvent.click(within(dialog).getByRole("button", { name: "复制图片" }));
  expect(await screen.findByText("已复制图片")).toBeInTheDocument();
  expect(await items[0]["image/png"]).toBe(png);
  expect(client.downloadVerifiedImage).toHaveBeenCalledTimes(1);
  expect(client.postControl).not.toHaveBeenCalled();
  fireEvent.keyDown(dialog, { key: "Escape" });
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(trigger).toHaveFocus();
});

it.each(["screenshot", "session", "run"])("closes an original preview when the %s changes", async (change) => {
  const client = { baseURL: "/api/v1", get: vi.fn(async () => status()), postControl: vi.fn(),
    downloadVerifiedImage: vi.fn(async () => new Blob(["png"], { type: "image/png" })) } as unknown as APIClient;
  const view = draw(client);
  fireEvent.click(await decodeScreenshot());
  expect(screen.getByRole("dialog")).toBeInTheDocument();
  vi.mocked(client.downloadVerifiedImage).mockImplementationOnce(() => new Promise<Blob>(() => {}));
  if (change === "run") {
    vi.mocked(client.get).mockResolvedValue(status("run-new", "agent-browser-new"));
    view.rerender(<QueryClientProvider client={view.queries}><V2AgentBrowser client={client} runID="run-new" running={false} /></QueryClientProvider>);
  } else {
    const next = change === "session" ? status("run-browser", "agent-browser-new")
      : { ...status(), screenshot: { ...status().screenshot, sha256: "b".repeat(64) } };
    await act(async () => { view.queries.setQueryData(agentBrowserQueryKey(client.baseURL, "run-browser"), next); });
  }
  await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(screen.queryByRole("img", { name: /Agent 浏览器页面/ })).not.toBeInTheDocument();
  expect(URL.revokeObjectURL).toHaveBeenCalledWith("blob:agent-browser");
});

it("does not offer an original preview when screenshot verification fails", async () => {
  const client = { baseURL: "/api/v1", get: vi.fn(async () => status()), postControl: vi.fn(),
    downloadVerifiedImage: vi.fn(async () => { throw new Error("hash mismatch"); }) } as unknown as APIClient;
  draw(client);
  expect(await screen.findByRole("alert")).toHaveTextContent("无法验证当前页面截图");
  expect(screen.queryByRole("button", { name: "查看浏览器截图原图" })).not.toBeInTheDocument();
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});

it("can reload the same screenshot after a failed download without issuing browser actions", async () => {
  const download = vi.fn<APIClient["downloadVerifiedImage"]>()
    .mockRejectedValueOnce(new TypeError("Failed to fetch"))
    .mockResolvedValueOnce(new Blob(["verified PNG"], { type: "image/png" }));
  const client = { baseURL: "/api/v1", get: vi.fn(async () => status()), postControl: vi.fn(),
    downloadVerifiedImage: download } as unknown as APIClient;
  draw(client);
  expect(await screen.findByRole("alert")).toHaveTextContent("无法验证当前页面截图");
  fireEvent.click(screen.getByRole("button", { name: "重新读取截图" }));
  const trigger = await decodeScreenshot();
  expect(trigger).toBeEnabled();
  expect(download).toHaveBeenCalledTimes(2);
  expect(download.mock.calls[1].slice(0, 2)).toEqual(download.mock.calls[0].slice(0, 2));
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  fireEvent.click(trigger);
  expect(screen.getByRole("dialog")).toBeInTheDocument();
  expect(client.postControl).not.toHaveBeenCalled();
});

it("reports an undecodable screenshot without enabling its original preview", async () => {
  const client = { baseURL: "/api/v1", get: vi.fn(async () => status()), postControl: vi.fn(),
    downloadVerifiedImage: vi.fn(async () => new Blob(["broken PNG"], { type: "image/png" })) } as unknown as APIClient;
  draw(client);
  fireEvent.error(await screen.findByRole("img", { name: "Agent 浏览器页面：Report run-browser" }));
  expect(screen.getByRole("alert")).toHaveTextContent("无法显示当前页面截图");
  expect(screen.getByRole("button", { name: "查看浏览器截图原图" })).toBeDisabled();
});

it("closes the exact observed session once and distinguishes the Run", async () => {
  const get = vi.fn(async () => status());
  const closed = { ...status(), state: "closed", screenshot: undefined, tree_reaped: true, profile_removed: true };
  const postControl = vi.fn(async () => closed);
  const client = { baseURL: "/api/v1", get, postControl,
    downloadVerifiedImage: vi.fn(async () => new Blob(["png"])) } as unknown as APIClient;
  draw(client);
  fireEvent.click(await screen.findByRole("button", { name: "停止浏览器" }));
  await screen.findByText("浏览器已停止");
  expect(postControl).toHaveBeenCalledTimes(1);
  expect(postControl).toHaveBeenCalledWith("/runs/run-browser/agent-browser/close", {
    version: "agent_browser_close.v1", session_id: "agent-browser-one",
  }, "agent-browser-close-agent-browser-one");
  expect(screen.queryByRole("button", { name: "停止浏览器" })).not.toBeInTheDocument();
});

it("does not show a late status or image after switching Runs", async () => {
  let resolveOld!: (value: unknown) => void;
  const old = new Promise((resolve) => { resolveOld = resolve; });
  const get = vi.fn((path: string) => path.includes("run-old") ? old : Promise.resolve(status("run-new", "agent-browser-new")));
  const downloadVerifiedImage = vi.fn(async (_path: string, _metadata: unknown, _signal?: AbortSignal) => new Blob(["png"]));
  const client = { baseURL: "/api/v1", get, postControl: vi.fn(), downloadVerifiedImage } as unknown as APIClient;
  const page = draw(client, "run-old");
  page.rerender(<QueryClientProvider client={page.queries}><V2AgentBrowser client={client} runID="run-new" running={false} /></QueryClientProvider>);
  expect(await screen.findByText("Report run-new")).toBeInTheDocument();
  resolveOld(status("run-old", "agent-browser-old"));
  await Promise.resolve();
  expect(screen.queryByText("Report run-old")).not.toBeInTheDocument();
  expect(downloadVerifiedImage.mock.calls.every(([path]) => String(path).includes("agent-browser-new"))).toBe(true);
});

it("never retries a failed close and refreshes status with GET", async () => {
  const get = vi.fn(async () => status());
  const postControl = vi.fn(async () => { throw new Error("connection interrupted"); });
  const client = { baseURL: "/api/v1", get, postControl,
    downloadVerifiedImage: vi.fn(async () => new Blob(["png"])) } as unknown as APIClient;
  draw(client);
  fireEvent.click(await screen.findByRole("button", { name: "停止浏览器" }));
  await screen.findByRole("alert");
  await waitFor(() => expect(get.mock.calls.length).toBeGreaterThanOrEqual(2));
  expect(postControl).toHaveBeenCalledTimes(1);
  expect(screen.getByText(/请核对最新状态后再决定是否重试停止/)).toBeInTheDocument();
});

it("keeps a newer same-Run session when an old close finishes", async () => {
  let finish!: (value: unknown) => void;
  const postControl = vi.fn(() => new Promise((resolve) => { finish = resolve; }));
  const client = { baseURL: "/api/v1", get: vi.fn(async () => status()), postControl,
    downloadVerifiedImage: vi.fn(async () => new Blob(["png"])) } as unknown as APIClient;
  const page = draw(client);
  fireEvent.click(await screen.findByRole("button", { name: "停止浏览器" }));
  await waitFor(() => expect(postControl).toHaveBeenCalledTimes(1));
  await act(async () => { page.queries.setQueryData(agentBrowserQueryKey(client.baseURL, "run-browser"),
    { ...status("run-browser", "agent-browser-new"), title: "New document", state: "loading", screenshot: undefined }); });
  await screen.findByText("New document");
  expect(screen.queryByRole("img", { name: /Agent 浏览器页面/ })).not.toBeInTheDocument();
  await act(async () => { finish({ ...status(), state: "closed", screenshot: undefined }); });
  expect(screen.getByText("New document")).toBeInTheDocument();
  expect(screen.getByText("正在加载网页…")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "停止浏览器" })).toBeEnabled();
});

it("renders a failed browser with a stop control", async () => {
  const client = { baseURL: "/api/v1", get: vi.fn(async () => ({ ...status(), state: "failed", screenshot: undefined })),
    postControl: vi.fn(), downloadVerifiedImage: vi.fn() } as unknown as APIClient;
  draw(client);
  expect(await screen.findByText("浏览器操作未完成")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "停止浏览器" })).toBeEnabled();
});

it.each([
  ["platform_unsupported", /当前系统暂不支持浏览器/],
  ["full_access_required", /请检查任务权限/],
  ["runtime_unavailable", /浏览器暂不可用/],
])("shows the actual unavailable state: %s", async (code, message) => {
  const client = { baseURL: "/api/v1", get: vi.fn(async () => ({ ...status(), available: false, can_start: false,
    session_id: undefined, screenshot: undefined, state: "unavailable", unavailable_code: code })),
    postControl: vi.fn(), downloadVerifiedImage: vi.fn() } as unknown as APIClient;
  draw(client);
  expect(await screen.findByText(message)).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "停止浏览器" })).not.toBeInTheDocument();
  expect(client.postControl).not.toHaveBeenCalled();
});

it("shows the offline state without network controls", async () => {
  const client = { baseURL: "/api/v1", hasControl: true, get: vi.fn(async () => ({ ...status(),
    available: false, can_start: false, session_id: undefined, screenshot: undefined,
    state: "unavailable", unavailable_code: "browser_network_off" })),
    postControl: vi.fn(), downloadVerifiedImage: vi.fn() } as unknown as APIClient;
  draw(client);
  expect(await screen.findByText("浏览器联网已关闭")).toBeInTheDocument();
  expect(screen.queryByRole("switch", { name: "允许联网" })).not.toBeInTheDocument();
  expect(screen.queryByText(/完全访问|Full access|当前环境无法使用/u)).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "停止浏览器" })).not.toBeInTheDocument();
});

it("closes the view without sending a stop request", async () => {
  const get = vi.fn(async () => ({ ...status(), screenshot: undefined }));
  const client = { baseURL: "/api/v1", get, postControl: vi.fn(), downloadVerifiedImage: vi.fn() } as unknown as APIClient;
  const onClose = vi.fn();
  draw(client, "run-browser", onClose);
  fireEvent.click(await screen.findByRole("button", { name: "收起浏览器" }));
  expect(onClose).toHaveBeenCalledOnce();
  expect(client.postControl).not.toHaveBeenCalled();
});

it.each([
  [{ state: "waiting_user" }, "网页需要人工处理"],
  [{ state: "ready", failure_code: "action_failed" }, "最近一次页面操作失败，请让 Agent 重新读取页面后再试。"],
])("shows a changed browser state without stopping it: %o", async (attention, text) => {
  const client = { baseURL: "/api/v1", get: vi.fn(async () => ({ ...status(), screenshot: undefined })),
    postControl: vi.fn(), downloadVerifiedImage: vi.fn() } as unknown as APIClient;
  const view = draw(client);
  await screen.findByText("浏览器正在运行");
  await act(async () => { view.queries.setQueryData(agentBrowserQueryKey(client.baseURL, "run-browser"),
    { ...status(), state: "loading", screenshot: undefined }); });
  expect(await screen.findByText("正在加载网页…")).toBeInTheDocument();
  await act(async () => { view.queries.setQueryData(agentBrowserQueryKey(client.baseURL, "run-browser"),
    { ...status(), ...attention, screenshot: undefined }); });
  expect(await screen.findByText(text)).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "停止浏览器" })).toBeEnabled();
  expect(client.postControl).not.toHaveBeenCalled();
});

it("keeps a status error closable and reloadable", async () => {
  const client = { baseURL: "/api/v1", get: vi.fn(async () => { throw new Error("offline"); }),
    postControl: vi.fn(), downloadVerifiedImage: vi.fn() } as unknown as APIClient;
  const onClose = vi.fn();
  draw(client, "run-browser", onClose);
  expect(await screen.findByRole("alert")).toHaveTextContent("无法读取浏览器状态");
  expect(screen.getByRole("button", { name: "重新读取" })).toBeEnabled();
  fireEvent.click(screen.getByRole("button", { name: "收起浏览器" }));
  expect(onClose).toHaveBeenCalledOnce();
});

it("keeps an unsupported connection closable", async () => {
  const client = { baseURL: "/api/v1", get: vi.fn(async () => { throw new APIRequestError("missing", "NOT_FOUND", 404); }),
    postControl: vi.fn(), downloadVerifiedImage: vi.fn() } as unknown as APIClient;
  const onClose = vi.fn();
  draw(client, "run-browser", onClose);
  expect(await screen.findByRole("alert")).toHaveTextContent("当前连接不支持浏览器");
  fireEvent.click(screen.getByRole("button", { name: "收起浏览器" }));
  expect(onClose).toHaveBeenCalledOnce();
});

function render(ui: ReactElement, options?: RenderOptions) {
  localStorage.setItem("universal-code.locale.v1", "zh-CN");
  const Wrapper = options?.wrapper;
  return renderComponent(ui, {...options, wrapper: ({children}) => <LocaleProvider>{Wrapper ? <Wrapper>{children}</Wrapper> : children}</LocaleProvider>});
}

it("streams the live view for the active headless session", async () => {
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 1280, height: 900, close: vi.fn() })));
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
  const stream = vi.fn(async (_runID: string, options: { onOpen?: () => void; onFrame: (frame: unknown) => void }) => {
    options.onOpen?.();
    options.onFrame({ version: "agent_browser_screencast.v1", run_id: "run-browser", session_id: "agent-browser-one",
      generation: 1, media_type: "image/jpeg", width: 1280, height: 900, data: btoa("frame"),
      captured_at: "2026-10-28T00:00:00Z" });
  });
  const client = { baseURL: "/api/v1", get: vi.fn(async () => ({ ...status(), screenshot: undefined })),
    postControl: vi.fn(), downloadVerifiedImage: vi.fn(), streamAgentBrowserScreencast: stream } as unknown as APIClient;
  draw(client);
  const canvas = await screen.findByRole("img", { name: "Agent 浏览器实时画面" });
  expect(canvas).toBeInTheDocument();
  await waitFor(() => expect(screen.getByText("实时画面")).toBeInTheDocument());
  expect(stream).toHaveBeenCalledWith("run-browser", expect.objectContaining({ signal: expect.any(AbortSignal) }));
  expect(createImageBitmap).toHaveBeenCalled();
});

it("shows the verified screenshot until a frame is drawn, keeps its original available, and restores it on stream failure", async () => {
  let resolveBitmap!: (bitmap: ImageBitmap) => void;
  vi.stubGlobal("createImageBitmap", vi.fn(() => new Promise<ImageBitmap>((resolve) => { resolveBitmap = resolve; })));
  const drawImage = vi.fn();
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage } as unknown as CanvasRenderingContext2D);
  let onFrame!: Parameters<APIClient["streamAgentBrowserScreencast"]>[1]["onFrame"];
  let failStream!: (error: Error) => void;
  const stream = vi.fn<APIClient["streamAgentBrowserScreencast"]>((_runID, options) => {
    onFrame = options.onFrame;
    return new Promise<void>((_resolve, reject) => { failStream = reject; });
  });
  const client = { baseURL: "/api/v1", get: vi.fn(async () => status()), postControl: vi.fn(),
    downloadVerifiedImage: vi.fn(async () => new Blob(["png"], { type: "image/png" })),
    streamAgentBrowserScreencast: stream } as unknown as APIClient;
  const view = draw(client);
  const original = await decodeScreenshot();
  const screenshot = original.querySelector("img")!;
  const canvas = view.container.querySelector("canvas")!;
  expect(canvas).not.toBeVisible(); expect(screenshot).toBeVisible();
  expect(screen.getByText("正在连接实时画面…")).toBeInTheDocument();
  act(() => onFrame({ version: "agent_browser_screencast.v1", run_id: "run-browser", session_id: "agent-browser-one",
    generation: 1, media_type: "image/jpeg", width: 1280, height: 900, data: btoa("frame"), captured_at: "2026-10-28T00:00:00Z" }));
  expect(canvas).not.toBeVisible(); expect(screenshot).toBeVisible();
  const close = vi.fn();
  await act(async () => { resolveBitmap({ width: 1280, height: 900, close } as unknown as ImageBitmap); });
  expect(drawImage).toHaveBeenCalledOnce(); expect(close).toHaveBeenCalledOnce();
  expect(canvas).toBeVisible(); expect(screenshot).not.toBeVisible(); expect(original).toBeEnabled();
  fireEvent.click(original);
  expect(screen.getByRole("dialog", { name: "图片预览 agent-browser-aaaaaaaaaaaa.png" })).toBeInTheDocument();
  await act(async () => { failStream(new Error("stream interrupted")); });
  expect(canvas).not.toBeVisible(); expect(screenshot).toBeVisible();
  expect(screen.getByText("实时画面暂不可用，已回退到截图。")).toBeInTheDocument();
});

it("keeps the canvas hidden when a frame cannot be decoded", async () => {
  vi.stubGlobal("createImageBitmap", vi.fn(async () => { throw new Error("invalid image"); }));
  const stream = vi.fn<APIClient["streamAgentBrowserScreencast"]>(async (_runID, options) => {
    options.onFrame({ version: "agent_browser_screencast.v1", run_id: "run-browser", session_id: "agent-browser-one",
      generation: 1, media_type: "image/jpeg", width: 1280, height: 900, data: btoa("invalid"), captured_at: "2026-10-28T00:00:00Z" });
  });
  const client = { baseURL: "/api/v1", get: vi.fn(async () => ({ ...status(), screenshot: undefined })),
    postControl: vi.fn(), downloadVerifiedImage: vi.fn(), streamAgentBrowserScreencast: stream } as unknown as APIClient;
  const view = draw(client);
  await waitFor(() => expect(createImageBitmap).toHaveBeenCalledOnce());
  expect(view.container.querySelector("canvas")).not.toBeVisible();
  expect(screen.getByText("正在连接实时画面…")).toBeInTheDocument();
});

it("falls back to screenshots when the live stream is unavailable", async () => {
  const client = { baseURL: "/api/v1", get: vi.fn(async () => ({ ...status(), screenshot: undefined })),
    postControl: vi.fn(), downloadVerifiedImage: vi.fn(),
    streamAgentBrowserScreencast: vi.fn(async () => { throw new TypeError("stream down"); }) } as unknown as APIClient;
  draw(client);
  expect(await screen.findByText("实时画面暂不可用，已回退到截图。")).toBeInTheDocument();
  expect(screen.queryByRole("img", { name: "Agent 浏览器实时画面" })).not.toBeInTheDocument();
});

it("shows the operator-declared origins for a scoped session", async () => {
  const scoped = { ...status(), declared_origins: ["https://example.org:443", "http://localhost:3000"] };
  const get = vi.fn(async () => scoped);
  const client = { baseURL: "/api/v1", get, postControl: vi.fn(),
    downloadVerifiedImage: vi.fn(async () => new Blob(["png"], { type: "image/png" })) } as unknown as APIClient;
  draw(client);
  expect(await screen.findByText(/https:\/\/example\.org:443, http:\/\/localhost:3000/)).toBeInTheDocument();
  expect(screen.getByText(/^已声明的导航来源：/)).toBeInTheDocument();
});

it("hides the origins note for unscoped and unavailable sessions", async () => {
  const unscoped = status();
  delete (unscoped as Record<string, unknown>).declared_origins;
  const get = vi.fn(async () => unscoped);
  const client = { baseURL: "/api/v1", get, postControl: vi.fn(),
    downloadVerifiedImage: vi.fn(async () => new Blob(["png"], { type: "image/png" })) } as unknown as APIClient;
  const first = draw(client);
  await first.findByText("Report run-browser");
  expect(first.queryByText(/^已声明的导航来源：/)).not.toBeInTheDocument();
  first.unmount();

  const down = { ...status(), available: false, state: "closed", session_id: undefined, screenshot: undefined };
  const second = draw({ baseURL: "/api/v1", get: vi.fn(async () => down), postControl: vi.fn(),
    downloadVerifiedImage: vi.fn(async () => new Blob(["png"], { type: "image/png" })) } as unknown as APIClient);
  await second.findByText("当前环境没有可用的 Agent 浏览器运行时，请检查本机浏览器和执行权限配置。");
  expect(second.queryByText(/^已声明的导航来源：/)).not.toBeInTheDocument();
});
