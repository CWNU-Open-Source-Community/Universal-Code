import type { ReactElement } from "react";
import { LocaleProvider, useLocale } from "../../lib/locale";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render as renderComponent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { APIClient } from "../../api/client";
import { chatPreferencesKey, saveChatPreferences } from "../chat-preferences";
import { V2ModelRouteControl, type V2ModelRouteCatalog, type V2ThreadModelRoute } from "./model-route-control";

const routeStyles = readFileSync("src/v2/styles.css", "utf8");

afterEach(() => localStorage.removeItem(chatPreferencesKey));

const catalog: V2ModelRouteCatalog = {
  protocol_version: "model_route_catalog.v1",
  generation: 7,
  routes: [
    { provider_id: "official-deepseek", provider_name: "DeepSeek", model: "deepseek-v4-flash",
	  definition_revision: 1,
      enabled: true, credential_status: "configured", qualification_status: "verified",
      harness_ready: true, selectable: true, unavailable_reason: "", default_for_routes: ["code"], reasoning_discovery: true },
    { provider_id: "official-deepseek", provider_name: "DeepSeek", model: "deepseek-v4-pro",
	  definition_revision: 1,
      enabled: true, credential_status: "configured", qualification_status: "verified",
      harness_ready: true, selectable: true, unavailable_reason: "", default_for_routes: [], reasoning_discovery: true },
    { provider_id: "official-openai", provider_name: "OpenAI", model: "gpt-5.6-terra",
	  definition_revision: 1,
      enabled: true, credential_status: "not_configured", qualification_status: "qualification_required",
      harness_ready: false, selectable: false, unavailable_reason: "credential_not_configured",
      default_for_routes: [] },
  ],
};

const current: V2ThreadModelRoute = {
  protocol_version: "thread_model_route.v1",
  thread_id: "thread-1",
  provider: "official-deepseek",
  model: "deepseek-v4-flash",
  source: "thread_preference",
  applies_to: "next_run",
  active_run_unchanged: true,
  replayed: false,
};

const flash = { ...catalog.routes[0], provider_id: "deepseek", model: "deepseek-flash",
  reasoning_efforts: ["none", "low", "high", "max"] };
const effortCatalog = { ...catalog, routes: [
  { ...flash, provider_id: "gateway", provider_name: "Gateway", default_for_routes: [], reasoning_efforts: ["medium"] },
  flash, { ...catalog.routes[1], reasoning_efforts: ["high"] }, catalog.routes[2],
] };

type TestRouteClient = APIClient & {
  availableModelRoutes: ReturnType<typeof vi.fn>;
  threadModelRoute: ReturnType<typeof vi.fn>;
  selectThreadModelRoute: ReturnType<typeof vi.fn>;
};

function routeClient(overrides: Record<string, unknown> = {}): TestRouteClient {
  return {
    hasModelControl: true,
    availableModelRoutes: vi.fn().mockResolvedValue(catalog),
    threadModelRoute: vi.fn().mockResolvedValue(current),
    selectThreadModelRoute: vi.fn().mockImplementation(async (_threadID: string, body: {
      action: "select" | "reset"; provider?: string; model?: string; reasoning_effort?: string;
    }) => ({ ...current, provider: body.provider ?? "official-deepseek",
      model: body.model ?? "deepseek-v4-flash", source: body.action === "reset" ? "default" : "thread_preference",
      reasoning_effort: body.reasoning_effort,
      active_run_unchanged: true })),
    ...overrides,
  } as unknown as TestRouteClient;
}

function effortClient(effort?: string) {
  return routeClient({
    availableModelRoutes: vi.fn().mockResolvedValue(effortCatalog),
    threadModelRoute: vi.fn().mockResolvedValue({ ...current, provider: flash.provider_id,
      model: flash.model, reasoning_effort: effort }),
  });
}

function renderControl(client: TestRouteClient = routeClient(), options: {
  runActive?: boolean; onManageModels?: () => void;
} = {}) {
  const queryClient = new QueryClient({ defaultOptions: {
    queries: { retry: false }, mutations: { retry: false },
  } });
  const onManageModels = options.onManageModels ?? vi.fn();
  const { container } = render(<QueryClientProvider client={queryClient}>
    <V2ModelRouteControl client={client} onManageModels={onManageModels}
      runActive={options.runActive} threadID="thread-1" />
  </QueryClientProvider>);
  return { client, container, onManageModels };
}

describe("V2ModelRouteControl", () => {
  async function openEffort(client: TestRouteClient) {
    const user = userEvent.setup();
    renderControl(client);
    const trigger = await screen.findByRole("button", { name: /deepseek-v4-flash/u });
    await user.click(trigger);
    const row = screen.getByRole("menuitem", { name: /推理强度/u });
    await waitFor(() => expect(row).toBeEnabled());
    await user.click(row);
    return { trigger, user, check: screen.getByRole("menuitem", { name: "检测可用档位" }) };
  }

  const checkRequest = { version: "provider_model_discovery.v1", provider_id: current.provider,
    reasoning_model: current.model, confirm_discovery: true };
  const checkedCatalog = { ...catalog, routes: [
    { ...catalog.routes[0], reasoning_efforts: ["low", "high"] }, ...catalog.routes.slice(1),
  ] };

  it.each([
    { provider: "chatgpt", provider_name: "ChatGPT", levels: ["high"] },
    { provider: "ollama", provider_name: "Ollama", levels: undefined },
  ])("keeps $provider choices independent of the ability to discover more levels", async ({ provider, provider_name, levels }) => {
    const user = userEvent.setup();
    const route = { ...catalog.routes[0], provider_id: provider, provider_name,
      model: "test-model", reasoning_efforts: levels, reasoning_discovery: undefined };
    const discoverProviderModels = vi.fn();
    const client = routeClient({ hasProviderDefinitions: true, discoverProviderModels,
      availableModelRoutes: vi.fn().mockResolvedValue({ ...catalog, routes: [route] }),
      threadModelRoute: vi.fn().mockResolvedValue({ ...current, provider, model: route.model }) });
    renderControl(client);
    await user.click(await screen.findByRole("button", { name: /test-model/u }));
    await screen.findByText(`${provider_name}（${provider}）`);
    const row = screen.getByRole("menuitem", { name: /推理强度/u });
    if (levels) {
      await user.click(row);
      expect(screen.queryByRole("menuitem", { name: "检测可用档位" })).not.toBeInTheDocument();
      await user.click(screen.getByRole("menuitemradio", { name: "高" }));
      await waitFor(() => expect(client.selectThreadModelRoute).toHaveBeenCalledWith("thread-1",
        expect.objectContaining({ provider, model: route.model, reasoning_effort: "high" })));
    } else {
      expect(row).toBeDisabled();
    }
    expect(discoverProviderModels).not.toHaveBeenCalled();
  });

  it("checks a configured model on demand and presents only the refreshed route's supported choices", async () => {
    const discoverProviderModels = vi.fn().mockResolvedValue({ reasoning_source: "catalog",
      models: [{ id: current.model, reasoning_efforts: ["low", "high", "max"] }] });
    const client = routeClient({ hasProviderDefinitions: true, discoverProviderModels,
      availableModelRoutes: vi.fn().mockResolvedValueOnce(catalog).mockResolvedValue(checkedCatalog) });
    const { user, check } = await openEffort(client);
    expect(discoverProviderModels).not.toHaveBeenCalled();
    expect(screen.getAllByRole("menuitemradio")).toHaveLength(1);
    await user.click(check);
    await screen.findByText("已更新可用档位。");
    expect(discoverProviderModels).toHaveBeenCalledExactlyOnceWith(checkRequest);
    expect(client.availableModelRoutes).toHaveBeenCalledTimes(2);
    expect(screen.getAllByRole("menuitemradio").map((item) => item.textContent)).toEqual(["随模型", "低", "高"]);
    expect(screen.queryByRole("menuitem", { name: "测试兼容性" })).not.toBeInTheDocument();
    expect(client.selectThreadModelRoute).not.toHaveBeenCalled();
    await user.click(screen.getByRole("menuitemradio", { name: "高" }));
    await waitFor(() => expect(client.selectThreadModelRoute).toHaveBeenCalledWith("thread-1",
      expect.objectContaining({ provider: current.provider, model: current.model, reasoning_effort: "high" })));
  });

  it("only probes after a separate click with the billing notice and ignores repeated clicks while pending", async () => {
    let finish!: (value: unknown) => void;
    const pending = new Promise((resolve) => { finish = resolve; });
    const discoverProviderModels = vi.fn().mockResolvedValueOnce({ reasoning_source: "unknown" }).mockReturnValue(pending);
    const client = routeClient({ hasProviderDefinitions: true, discoverProviderModels,
      availableModelRoutes: vi.fn().mockResolvedValueOnce(catalog).mockResolvedValueOnce(catalog).mockResolvedValue(checkedCatalog) });
    const { user, check } = await openEffort(client);
    await user.click(check);
    const probe = await screen.findByRole("menuitem", { name: "测试兼容性" });
    expect(probe).toHaveAccessibleDescription("最多发送 1 次简短请求，可能计费。");
    expect(discoverProviderModels).toHaveBeenCalledExactlyOnceWith(checkRequest);
    await user.dblClick(probe);
    expect(discoverProviderModels).toHaveBeenCalledTimes(2);
    expect(discoverProviderModels).toHaveBeenLastCalledWith({ ...checkRequest, confirm_effort_probe: true });
    expect(check).toHaveAttribute("aria-disabled", "true");
    await act(async () => { finish({ reasoning_source: "probe" }); await pending; });
    await screen.findByText("已更新可用档位。");
    expect(check).toHaveFocus();
    expect(screen.queryByRole("menuitem", { name: "测试兼容性" })).not.toBeInTheDocument();
    expect(client.selectThreadModelRoute).not.toHaveBeenCalled();
  });

  it("offers a retry after discovery fails and does not probe an unsupported model", async () => {
    const discoverProviderModels = vi.fn().mockRejectedValueOnce(new Error("private upstream response"))
      .mockResolvedValueOnce({ reasoning_source: "unsupported" });
    const client = routeClient({ hasProviderDefinitions: true, discoverProviderModels });
    const { user, check } = await openEffort(client);
    await user.click(check);
    expect(await screen.findByRole("alert")).toHaveTextContent("检测失败，请重试。");
    await user.click(check);
    await screen.findByText("当前连接不支持调节推理强度。");
    expect(screen.queryByRole("menuitem", { name: "测试兼容性" })).not.toBeInTheDocument();
    expect(discoverProviderModels.mock.calls).toEqual([[checkRequest], [checkRequest]]);
    expect(client.selectThreadModelRoute).not.toHaveBeenCalled();
  });

  it("does not reissue an inconclusive compatibility test when the operator refreshes the catalog", async () => {
    const discoverProviderModels = vi.fn().mockResolvedValue({ reasoning_source: "unknown" });
    const client = routeClient({ hasProviderDefinitions: true, discoverProviderModels });
    const { user, check } = await openEffort(client);
    await user.click(check);
    await user.click(await screen.findByRole("menuitem", { name: "测试兼容性" }));
    await screen.findByText("未能确认可用档位。");
    expect(screen.queryByRole("menuitem", { name: "测试兼容性" })).not.toBeInTheDocument();
    await user.click(check);
    await screen.findByRole("menuitem", { name: "测试兼容性" });
    expect(discoverProviderModels.mock.calls).toEqual([
      [checkRequest], [{ ...checkRequest, confirm_effort_probe: true }], [checkRequest],
    ]);
  });

  it("does not carry a pending model's compatibility prompt across a model switch", async () => {
    let finish!: (value: unknown) => void;
    const pending = new Promise((resolve) => { finish = resolve; });
    const discoverProviderModels = vi.fn().mockReturnValue(pending);
    const client = routeClient({ hasProviderDefinitions: true, discoverProviderModels });
    const { user, trigger, check } = await openEffort(client);
    await user.click(check);
    await user.click(screen.getByRole("menuitem", { name: "返回模型设置" }));
    await user.click(screen.getByRole("menuitem", { name: /^模型/u }));
    await user.click(screen.getByRole("menuitemradio", { name: "deepseek-v4-pro" }));
    await waitFor(() => expect(trigger).toHaveTextContent("DeepSeek V4 Pro"));
    await user.click(trigger);
    await user.click(screen.getByRole("menuitem", { name: /推理强度/u }));
    await act(async () => { finish({ reasoning_source: "unknown" }); await pending; });
    await waitFor(() => expect(client.availableModelRoutes).toHaveBeenCalledTimes(2));
    expect(screen.getByRole("menuitem", { name: "检测可用档位" })).toHaveAttribute("aria-disabled", "false");
    expect(screen.queryByRole("menuitem", { name: "测试兼容性" })).not.toBeInTheDocument();
    expect(discoverProviderModels).toHaveBeenCalledExactlyOnceWith(checkRequest);
  });

  it("opens the exact provider's effort choices by keyboard and applies a selection to the next turn", async () => {
    const client = effortClient("low");
    const user = userEvent.setup();
    renderControl(client, { runActive: true });
    const trigger = await screen.findByRole("button", { name: /deepseek-flash；推理强度：低/u });
    await user.click(trigger);
    const row = screen.getByRole("menuitem", { name: /推理强度/u });
    await waitFor(() => expect(row).toBeEnabled());
    await user.keyboard("{ArrowDown}");
    expect(row).toHaveFocus();
    await user.keyboard("{ArrowRight}");
    const choices = within(screen.getByRole("menu", { name: "推理强度" })).getAllByRole("menuitemradio");
    expect(choices.map((choice) => choice.textContent)).toEqual(["随模型", "关闭", "低", "高", "最高"]);
    expect(choices[2]).toHaveAttribute("aria-checked", "true");
    expect(choices[2]).toHaveFocus();
    await user.keyboard("{ArrowLeft}");
    expect(screen.getByRole("menuitem", { name: /推理强度/u })).toHaveFocus();
    expect(client.selectThreadModelRoute).not.toHaveBeenCalled();
    await user.keyboard("{ArrowRight}{ArrowDown}{Enter}");
    await waitFor(() => expect(trigger).toHaveAccessibleName(/deepseek-flash；推理强度：高/u));
    expect(trigger).toHaveFocus();
    expect(trigger).toHaveTextContent("DeepSeek Flash下一轮");
    expect(client.selectThreadModelRoute).toHaveBeenCalledExactlyOnceWith("thread-1", {
      version: "thread_model_route_control.v1", action: "select", provider: "deepseek",
      model: "deepseek-flash", reasoning_effort: "high", operation_key: expect.any(String), requested_by: "desktop-ui",
    });
    await user.click(trigger);
    expect(screen.getByRole("menuitem", { name: /速度/u })).toBeDisabled();
    expect(screen.getByText("新设置将在下一轮生效。")).toBeVisible();
    await user.click(screen.getByRole("menuitem", { name: /推理强度/u }));
    expect(screen.getByRole("menuitemradio", { name: "高" })).toHaveAttribute("aria-checked", "true");
    await user.click(screen.getByRole("menuitemradio", { name: "随模型" }));
    await waitFor(() => expect(trigger).toHaveAccessibleName(/deepseek-flash；推理强度：随模型/u));
    const body = client.selectThreadModelRoute.mock.calls[1][1];
    expect(body).toMatchObject({ action: "select", provider: "deepseek", model: "deepseek-flash" });
    expect(body).not.toHaveProperty("reasoning_effort");
  });

  it.each(["high", "max"])("carries %s across model changes only when the new route lists it", async (effort) => {
    const client = effortClient(effort);
    const user = userEvent.setup();
    renderControl(client);
    const trigger = await screen.findByRole("button", { name: /deepseek-flash/u });
    await user.click(trigger);
    await user.click(screen.getByRole("menuitem", { name: /^模型/u }));
    await user.click(await screen.findByRole("menuitemradio", { name: "deepseek-v4-pro" }));
    await waitFor(() => expect(trigger).toHaveTextContent("DeepSeek V4 Pro"));
    const body = client.selectThreadModelRoute.mock.calls[0][1];
    expect(body).toMatchObject({ provider: "official-deepseek", model: "deepseek-v4-pro" });
    if (effort === "high") expect(body.reasoning_effort).toBe("high");
    else expect(body).not.toHaveProperty("reasoning_effort");
    expect(trigger).toHaveAccessibleName(expect.stringContaining(effort === "high" ? "推理强度：高" : "推理强度：随模型"));
  });

  it("stages effort on the default route for a new draft and can reset both without writing a Thread", async () => {
    const client = effortClient();
    const onPendingRouteChange = vi.fn();
    const user = userEvent.setup();
    const queries = new QueryClient();
    const view = (pendingRoute?: { provider: string; model: string; reasoning_effort: string }) =>
      <QueryClientProvider client={queries}>
        <V2ModelRouteControl client={client} threadID="" pendingRoute={pendingRoute}
          onManageModels={vi.fn()} onPendingRouteChange={onPendingRouteChange} />
      </QueryClientProvider>;
    const { rerender } = render(view());
    const trigger = await screen.findByRole("button", { name: /deepseek-flash/u });
    await user.click(trigger);
    await user.click(screen.getByRole("menuitem", { name: /推理强度/u }));
    await user.click(screen.getByRole("menuitemradio", { name: "关闭" }));
    const selection = { provider: "deepseek", model: "deepseek-flash", reasoning_effort: "none" };
    expect(onPendingRouteChange).toHaveBeenCalledExactlyOnceWith(selection);
    rerender(view(selection));
    expect(trigger).toHaveAccessibleName(/推理强度：关闭/u);
    await user.click(trigger);
    await user.click(screen.getByRole("menuitem", { name: "重置为默认设置" }));
    expect(onPendingRouteChange).toHaveBeenLastCalledWith(null);
    expect(client.threadModelRoute).not.toHaveBeenCalled();
    expect(client.selectThreadModelRoute).not.toHaveBeenCalled();
  });

  it("keeps an unavailable route's effort disabled even when another provider supports that model", async () => {
    const client = effortClient();
    client.availableModelRoutes.mockResolvedValue({ ...effortCatalog, routes: [
      effortCatalog.routes[0], { ...flash, selectable: false, unavailable_reason: "provider_disabled" },
    ] });
    const user = userEvent.setup();
    renderControl(client);
    await user.click(await screen.findByRole("button", { name: /deepseek-flash/u }));
    await screen.findByText("DeepSeek（deepseek）");
    expect(screen.getByRole("menuitem", { name: /推理强度/u })).toBeDisabled();
  });

  it("keeps the saved selection checked and restores keyboard focus when an effort change fails", async () => {
    const client = effortClient("high");
    let reject!: (error: Error) => void;
    const pending = new Promise<V2ThreadModelRoute>((_, fail) => { reject = fail; });
    client.selectThreadModelRoute.mockReturnValue(pending);
    const user = userEvent.setup();
    renderControl(client);
    const trigger = await screen.findByRole("button", { name: /deepseek-flash/u });
    await user.click(trigger);
    const row = screen.getByRole("menuitem", { name: /推理强度/u });
    await waitFor(() => expect(row).toBeEnabled());
    await user.click(row);
    const low = screen.getByRole("menuitemradio", { name: "低" });
    await user.click(low);
    await waitFor(() => expect(low).toBeDisabled());
    document.body.tabIndex = -1;
    document.body.focus();
    document.body.removeAttribute("tabindex");
    reject(new Error("推理强度不可用"));
    expect(await screen.findByRole("alert")).toHaveTextContent("推理强度不可用");
    expect(low).toHaveFocus();
    expect(screen.getByRole("menuitemradio", { name: "高" })).toHaveAttribute("aria-checked", "true");
    expect(trigger).toHaveAccessibleName(/推理强度：高/u);
  });

  it("previews the selectable code default on a fresh conversation without writing a route", async () => {
    const client = routeClient({ availableModelRoutes: vi.fn().mockResolvedValue({
      ...catalog, routes: [catalog.routes[2], catalog.routes[1], catalog.routes[0]],
    }) });
    const onPendingRouteChange = vi.fn();
    render(<QueryClientProvider client={new QueryClient()}>
      <V2ModelRouteControl client={client} threadID="" onManageModels={vi.fn()}
        onPendingRouteChange={onPendingRouteChange} />
    </QueryClientProvider>);
    const trigger = await screen.findByRole("button", { name: /当前 DeepSeek · deepseek-v4-flash/ });
    expect(trigger).toHaveTextContent("DeepSeek V4 Flash");
    expect(client.availableModelRoutes).toHaveBeenCalledTimes(1);
    expect(onPendingRouteChange).not.toHaveBeenCalled();
    expect(client.selectThreadModelRoute).not.toHaveBeenCalled();
  });

  it.each(["ctrlKey", "metaKey"])("opens the model list with %s without selecting a route or changing the draft", async (modifier) => {
    const client = routeClient();
    const onManageModels = vi.fn();
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2ModelRouteControl client={client} threadID="thread-1" onManageModels={onManageModels} />
      <textarea aria-label="下一条消息" defaultValue="保留这份草稿" />
    </QueryClientProvider>);
    const composer = screen.getByRole("textbox", { name: "下一条消息" });
    act(() => composer.focus());
    const event = new KeyboardEvent("keydown", { key: "M", code: "KeyM", [modifier]: true,
      shiftKey: true, bubbles: true, cancelable: true });
    fireEvent(composer, event);
    expect(event.defaultPrevented).toBe(true);
    const models = screen.getByRole("menu", { name: "选择模型路由" });
    expect(screen.queryByRole("menu", { name: "模型与响应设置" })).not.toBeInTheDocument();
    expect(within(models).getByRole("menuitem", { name: "返回模型设置" })).toHaveFocus();
    expect(await within(models).findByRole("menuitemradio", { name: "deepseek-v4-flash" })).toHaveAttribute("aria-checked", "true");
    expect(within(models).getByRole("menuitemradio", { name: /^gpt-5\.6-terra/u })).toBeDisabled();
    expect(client.selectThreadModelRoute).not.toHaveBeenCalled();
    expect(onManageModels).not.toHaveBeenCalled();
    expect(composer).toHaveValue("保留这份草稿");
    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /模型路由/u })).toHaveFocus();
  });

  it("uses a remapped model shortcut immediately and leaves an unassigned shortcut available", () => {
    renderControl();
    const key = { key: "m", code: "KeyM", ctrlKey: true, shiftKey: true, cancelable: true };
    act(() => saveChatPreferences({ shortcuts: { modelPicker: "Mod+Shift+J" } }));
    fireEvent.keyDown(window, key);
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    fireEvent.keyDown(window, { ...key, key: "j", code: "KeyJ" });
    expect(screen.getByRole("menu", { name: "选择模型路由" })).toBeInTheDocument();
    fireEvent.keyDown(window, { key: "Escape" });
    act(() => saveChatPreferences({ shortcuts: { modelPicker: "" } }));
    const event = new KeyboardEvent("keydown", key);
    fireEvent(window, event);
    expect(event.defaultPrevented).toBe(false);
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
  });

  it("ignores the model shortcut in an inert surface or when another control owns the keyboard", () => {
    const { client, container } = renderControl();
    const key = { key: "m", code: "KeyM", ctrlKey: true, shiftKey: true };
    container.setAttribute("inert", "");
    const sidebarShortcut = new KeyboardEvent("keydown", { ...key, cancelable: true });
    fireEvent(window, sidebarShortcut);
    expect(sidebarShortcut.defaultPrevented).toBe(false);
    container.removeAttribute("inert");
    for (const className of ["monaco-editor", "xterm"]) {
      const editor = document.createElement("input"); editor.className = className; document.body.append(editor);
      fireEvent.keyDown(editor, key);
      editor.remove();
    }
    for (const role of ["dialog", "menu", "listbox"]) {
      const popup = document.createElement("div"); popup.setAttribute("role", role); document.body.append(popup);
      fireEvent.keyDown(window, key);
      popup.remove();
    }
    const recorder = document.createElement("button"); recorder.dataset.shortcutRecorder = "true"; document.body.append(recorder);
    fireEvent.keyDown(recorder, key);
    recorder.remove();
    const projectMenu = document.createElement("details");
    projectMenu.className = "v2-project-section-menu"; projectMenu.open = true; document.body.append(projectMenu);
    fireEvent.keyDown(window, key);
    projectMenu.remove();
    fireEvent.keyDown(window, { ...key, isComposing: true });
    fireEvent.keyDown(window, { ...key, keyCode: 229 });
    fireEvent.keyDown(window, { ...key, repeat: true });
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    expect(client.availableModelRoutes).not.toHaveBeenCalled();
    expect(client.selectThreadModelRoute).not.toHaveBeenCalled();
  });

  it("leaves the shortcut untouched when model control is unavailable", () => {
    const { client } = renderControl(routeClient({ hasModelControl: false }));
    const event = new KeyboardEvent("keydown", { key: "m", code: "KeyM", ctrlKey: true,
      shiftKey: true, cancelable: true });
    fireEvent(window, event);
    expect(event.defaultPrevented).toBe(false);
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    expect(client.availableModelRoutes).not.toHaveBeenCalled();
    expect(client.selectThreadModelRoute).not.toHaveBeenCalled();
  });

  it("keeps only the model basename on the toolbar while retaining the full route and reasoning detail", async () => {
    const user = userEvent.setup();
    const client = routeClient({ threadModelRoute: vi.fn().mockResolvedValue({ ...current,
      provider: "custom-provider", model: "organization/model-release-2026" }) });
    renderControl(client);
    const trigger = await screen.findByRole("button", {
      name: "模型路由，当前 custom-provider · organization/model-release-2026；推理强度：随模型",
    });
    expect(trigger).toHaveTextContent(/^model-release-2026$/u);
    expect(trigger.querySelector(".lucide-zap")).toBeNull();
    expect(trigger).toHaveAttribute("title", "custom-provider · organization/model-release-2026；推理强度：随模型");
    expect(client.availableModelRoutes).not.toHaveBeenCalled();
    await user.click(trigger);
    const identity = screen.getByLabelText("当前模型完整路由");
    expect(within(identity).getByText("供应商")).toBeVisible();
    expect(within(identity).getByText("custom-provider")).toBeVisible();
    expect(within(identity).getByText("模型 ID")).toBeVisible();
    expect(within(identity).getByText("organization/model-release-2026")).toBeVisible();
    expect(screen.getByRole("menuitem", { name: /^模型/u })).toHaveTextContent("model-release-2026");
    expect(screen.getByRole("menuitem", { name: /^推理强度/u })).toBeDisabled();
    expect(client.selectThreadModelRoute).not.toHaveBeenCalled();
  });

  it.each([
    ["deepseek-flash", "DeepSeek Flash"],
    ["deepseek-v4-flash", "DeepSeek V4 Flash"],
    ["claude-sonnet-4-5-20250929", "Claude Sonnet 4.5"],
    ["claude-fable-5-2", "Claude Fable 5.2"],
    ["gpt-5.6-terra", "GPT-5.6 Terra"],
    ["claude-sonnet-4-5-20250929-thinking", "Claude Sonnet 4.5 Thinking"],
    ["deepseek-v4-coder-thinking", "DeepSeek V4 Coder Thinking"],
    ["claude-sonnet-4-5-20250230-thinking", "Claude Sonnet 4.5 20250230 Thinking"],
  ])("shows a readable %s while keeping the exact full route visible and unchanged", async (model, friendly) => {
    const rawModel = `team/${model}`;
    const client = routeClient({ threadModelRoute: vi.fn().mockResolvedValue({ ...current,
      provider: "custom-provider", model: rawModel }) });
    renderControl(client); const user = userEvent.setup();
    const description = `custom-provider · ${rawModel}；推理强度：随模型`;
    const trigger = await screen.findByRole("button", { name: `模型路由，当前 ${description}` });
    expect(trigger).toHaveTextContent(friendly);
    expect(trigger).toHaveAttribute("title", description);
    await user.click(trigger);
    expect(within(screen.getByLabelText("当前模型完整路由")).getByText(rawModel)).toBeVisible();
    expect(screen.getByRole("menuitem", { name: /^模型/u })).toHaveTextContent(friendly);
    expect(client.selectThreadModelRoute).not.toHaveBeenCalled();
  });

  it("does not steal focus from typing after a pending model selection closes its menu", async () => {
    const frames = new Map<number, FrameRequestCallback>();
    let nextFrame = 0;
    vi.spyOn(globalThis, "requestAnimationFrame").mockImplementation((callback) => {
      frames.set(++nextFrame, callback);
      return nextFrame;
    });
    vi.spyOn(globalThis, "cancelAnimationFrame").mockImplementation((id) => { frames.delete(id); });
    const flushFrames = () => {
      const pending = [...frames.values()];
      frames.clear();
      for (const callback of pending) callback(performance.now());
    };
    const client = routeClient();
    const onPendingRouteChange = vi.fn();
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const user = userEvent.setup();
    render(<QueryClientProvider client={queryClient}>
      <V2ModelRouteControl client={client} threadID="" onManageModels={vi.fn()}
        onPendingRouteChange={onPendingRouteChange} />
      <textarea aria-label="首条消息" />
    </QueryClientProvider>);
    await user.click(screen.getByRole("button", { name: /模型路由/ }));
    act(flushFrames);
    await user.click(screen.getByRole("menuitem", { name: /^模型/ }));
    act(flushFrames);
    await user.click(await screen.findByRole("menuitemradio", { name: /deepseek-v4-pro/ }));
    expect(onPendingRouteChange).toHaveBeenCalledWith({ provider: "official-deepseek", model: "deepseek-v4-pro" });
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    const composer = screen.getByRole("textbox", { name: "首条消息" });
    await user.click(composer);
    act(flushFrames);
    await user.keyboard("first message");
    expect(composer).toHaveFocus();
    expect(composer).toHaveValue("first message");
    expect(client.selectThreadModelRoute).not.toHaveBeenCalled();
  });

  it("keeps a newer composer focus when an in-flight model change finishes", async () => {
    let resolve!: (value: V2ThreadModelRoute) => void;
    const pending = new Promise<V2ThreadModelRoute>((done) => { resolve = done; });
    const client = routeClient({ selectThreadModelRoute: vi.fn(() => pending) });
    const frames = new Map<number, FrameRequestCallback>();
    let nextFrame = 0;
    vi.spyOn(globalThis, "requestAnimationFrame").mockImplementation((callback) => {
      frames.set(++nextFrame, callback);
      return nextFrame;
    });
    vi.spyOn(globalThis, "cancelAnimationFrame").mockImplementation((id) => { frames.delete(id); });
    const flushFrames = () => {
      const callbacks = [...frames.values()];
      frames.clear();
      for (const callback of callbacks) callback(performance.now());
    };
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const user = userEvent.setup();
    render(<QueryClientProvider client={queryClient}>
      <V2ModelRouteControl client={client} threadID="thread-1" onManageModels={vi.fn()} />
      <textarea aria-label="下一条消息" />
    </QueryClientProvider>);
    await user.click(await screen.findByRole("button", { name: /模型路由/ }));
    act(flushFrames);
    await user.click(screen.getByRole("menuitem", { name: /^模型/ }));
    act(flushFrames);
    await user.click(await screen.findByRole("menuitemradio", { name: /deepseek-v4-pro/ }));
    const composer = screen.getByRole("textbox", { name: "下一条消息" });
    await user.click(composer);
    await act(async () => { resolve({ ...current, model: "deepseek-v4-pro" }); await pending; });
    await waitFor(() => expect(screen.getByRole("button", { name: /模型路由/ })).toHaveTextContent("DeepSeek V4 Pro"));
    act(flushFrames);
    await user.keyboard("keep this draft");
    expect(composer).toHaveFocus();
    expect(composer).toHaveValue("keep this draft");
    expect(client.selectThreadModelRoute).toHaveBeenCalledTimes(1);
  });

  it.each([false, true])("returns focus after the pending menu item loses focus (re-enabled before completion: %s)", async (reenabled) => {
    let resolve!: (value: V2ThreadModelRoute) => void;
    const pending = new Promise<V2ThreadModelRoute>((done) => { resolve = done; });
    const client = routeClient({ selectThreadModelRoute: vi.fn(() => pending) });
    const user = userEvent.setup();
    renderControl(client);
    const trigger = await screen.findByRole("button", { name: /模型路由/ });
    await user.click(trigger);
    await user.click(screen.getByRole("menuitem", { name: /^模型/ }));
    const selected = await screen.findByRole("menuitemradio", { name: /deepseek-v4-pro/ });
    await user.click(selected);
    await waitFor(() => expect(selected).toBeDisabled());
    // Browsers may blur a focused button when it becomes disabled. Keep the
    // real pending mutation and emulate that focus event, without a timer.
    // jsdom keeps disabled controls focused even after blur(), so explicitly
    // reproduce the browser's body-focus state while the button stays disabled.
    document.body.tabIndex = -1;
    document.body.focus();
    document.body.removeAttribute("tabindex");
    expect(document.body).toHaveFocus();
    // Success/cache notification may enable the item before closeMenu runs.
    // Restoration must depend on the original focus owner, not this DOM flag.
    if (reenabled) selected.removeAttribute("disabled");
    await act(async () => { resolve({ ...current, model: "deepseek-v4-pro" }); await pending; });
    await waitFor(() => expect(trigger).toHaveFocus());
    expect(trigger).toHaveTextContent("DeepSeek V4 Pro");
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    expect(client.selectThreadModelRoute).toHaveBeenCalledTimes(1);
  });

  it("does not let a queued menu-opening frame reclaim focus already moved to the composer", async () => {
    const frames: FrameRequestCallback[] = [];
    vi.spyOn(globalThis, "requestAnimationFrame").mockImplementation((callback) => { frames.push(callback); return frames.length; });
    vi.spyOn(globalThis, "cancelAnimationFrame").mockImplementation(() => undefined);
    const user = userEvent.setup(); const client = routeClient();
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={queryClient}>
      <V2ModelRouteControl client={client} threadID="thread-1" onManageModels={vi.fn()} />
      <textarea aria-label="下一条消息" />
    </QueryClientProvider>);
    await user.click(await screen.findByRole("button", { name: /模型路由/ }));
    const composer = screen.getByRole("textbox", { name: "下一条消息" });
    act(() => composer.focus());
    act(() => { for (const frame of frames.splice(0)) frame(performance.now()); });
    expect(composer).toHaveFocus();
    await user.keyboard("keep this draft");
    expect(composer).toHaveValue("keep this draft");
    expect(client.selectThreadModelRoute).not.toHaveBeenCalled();
  });

  it("retires a pending menu focus owner when keyboard or programmatic focus leaves for the composer", async () => {
    let resolve!: (value: V2ThreadModelRoute) => void;
    const pending = new Promise<V2ThreadModelRoute>((done) => { resolve = done; });
    const client = routeClient({ selectThreadModelRoute: vi.fn(() => pending) });
    const user = userEvent.setup();
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2ModelRouteControl client={client} threadID="thread-1" onManageModels={vi.fn()} />
      <textarea aria-label="下一条消息" />
    </QueryClientProvider>);
    const trigger = await screen.findByRole("button", { name: /模型路由/ });
    await user.click(trigger);
    await user.click(screen.getByRole("menuitem", { name: /^模型/ }));
    await user.click(await screen.findByRole("menuitemradio", { name: /deepseek-v4-pro/ }));
    const composer = screen.getByRole("textbox", { name: "下一条消息" });
    // Move without mousedown, then blur. Body focus must not revive the old
    // menu owner after the operator has already moved outside the control.
    act(() => { composer.focus(); composer.blur(); });
    expect(document.body).toHaveFocus();
    await act(async () => { resolve({ ...current, model: "deepseek-v4-pro" }); await pending; });
    await waitFor(() => expect(screen.queryByRole("menu")).not.toBeInTheDocument());
    expect(document.body).toHaveFocus();
    expect(trigger).not.toHaveFocus();
    expect(trigger).toHaveTextContent("DeepSeek V4 Pro");
  });

  it("opens an anchored two-level menu and groups selectable and unavailable routes", async () => {
    const user = userEvent.setup();
    const controls = renderControl();
    const trigger = await screen.findByRole("button", {
      name: "模型路由，当前 DeepSeek · deepseek-v4-flash；推理强度：随模型",
    });

    expect(controls.client.availableModelRoutes).not.toHaveBeenCalled();
    await user.click(trigger);
    const settings = screen.getByRole("menu", { name: "模型与响应设置" });
    expect(within(screen.getByLabelText("当前模型完整路由")).getByText("DeepSeek（official-deepseek）")).toBeVisible();
    expect(within(settings).getByRole("menuitem", { name: /推理强度/ })).toBeDisabled();
    expect(within(settings).getByRole("menuitem", { name: /速度/ })).toBeDisabled();

    const modelRow = within(settings).getByRole("menuitem", { name: /^模型/ });
    modelRow.focus();
    await user.keyboard("{ArrowRight}");
    const routes = await screen.findByRole("menu", { name: "选择模型路由" });
    expect(controls.client.availableModelRoutes).toHaveBeenCalledTimes(1);
    expect(within(routes).getByRole("region", { name: "DeepSeek" })).toBeInTheDocument();
    const unavailable = within(routes).getByRole("menuitemradio", { name: /gpt-5.6-terra/ });
    expect(unavailable).toBeDisabled();
    expect(unavailable).toHaveAttribute("title", "API Key 尚未配置");
    expect(within(routes).getByRole("menuitemradio", { name: /deepseek-v4-flash/ }))
      .toHaveAttribute("aria-checked", "true");
  });

  it("selects a provider plus model for the next Run without mutating the active Run", async () => {
    const user = userEvent.setup();
    const controls = renderControl(routeClient(), { runActive: true });
    const trigger = await screen.findByRole("button", { name: /模型路由/ });
    await user.click(trigger);
    await user.click(screen.getByRole("menuitem", { name: /^模型/ }));
    await user.click(await screen.findByRole("menuitemradio", { name: /deepseek-v4-pro/ }));

    await waitFor(() => expect(controls.client.selectThreadModelRoute).toHaveBeenCalledWith(
      "thread-1", expect.objectContaining({
        version: "thread_model_route_control.v1",
        action: "select",
        provider: "official-deepseek",
        model: "deepseek-v4-pro",
        requested_by: "desktop-ui",
      }),
    ));
    await waitFor(() => expect(trigger).toHaveFocus());
    expect(trigger).toHaveTextContent("DeepSeek V4 Pro下一轮");
    expect(trigger).not.toHaveTextContent("DeepSeek ·");
    expect(trigger).toHaveAttribute("title", "DeepSeek · deepseek-v4-pro；推理强度：随模型");
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
  });

  it("resets the thread override through the explicit reset action", async () => {
    const user = userEvent.setup();
    const controls = renderControl(effortClient("high"));
    await user.click(await screen.findByRole("button", { name: /推理强度：高/u }));
    await user.click(screen.getByRole("menuitem", { name: "重置为默认设置" }));

    await waitFor(() => expect(controls.client.selectThreadModelRoute).toHaveBeenCalledWith(
      "thread-1", expect.objectContaining({ action: "reset", requested_by: "desktop-ui" }),
    ));
    const body = vi.mocked(controls.client.selectThreadModelRoute).mock.calls[0]?.[1] as Record<string, unknown>;
    expect(body).not.toHaveProperty("provider");
    expect(body).not.toHaveProperty("model");
    expect(body).not.toHaveProperty("reasoning_effort");
  });

  it("shows the backend's safe selection error instead of hiding the cause", async () => {
    const user = userEvent.setup();
    const client = routeClient({
      selectThreadModelRoute: vi.fn().mockRejectedValue(
        new Error("Harness 尚未完成该模型的能力验证"),
      ),
    });
    renderControl(client);
    await user.click(await screen.findByRole("button", { name: /模型路由/ }));
    await user.click(screen.getByRole("menuitem", { name: /^模型/ }));
    await user.click(await screen.findByRole("menuitemradio", { name: /deepseek-v4-pro/ }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Harness 尚未完成该模型的能力验证");
  });

  it("closes on Escape, restores focus, and keeps management in the model settings module", async () => {
    const user = userEvent.setup();
    const onManageModels = vi.fn();
    renderControl(routeClient(), { onManageModels });
    const trigger = await screen.findByRole("button", { name: /模型路由/ });

    await user.click(trigger);
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    await waitFor(() => expect(trigger).toHaveFocus());

    await user.click(trigger);
    await user.click(screen.getByRole("menuitem", { name: /^模型/ }));
    await user.click(await screen.findByRole("menuitem", { name: "管理模型供应商…" }));
    expect(onManageModels).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
  });

  it("dismisses on an outside pointer and supports arrow-key traversal", async () => {
    const user = userEvent.setup();
    renderControl();
    const trigger = await screen.findByRole("button", { name: /模型路由/ });
    await user.click(trigger);
    const first = screen.getByRole("menuitem", { name: /^模型/ });
    await waitFor(() => expect(first).toHaveFocus());
    await user.keyboard("{ArrowDown}");
    expect(screen.getByRole("menuitem", { name: "重置为默认设置" })).toHaveFocus();

    fireEvent.mouseDown(document.body);
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
  });

  it("keeps the anchored material legible under reduced transparency and contrast modes", () => {
    expect(routeStyles).toContain(".v2-model-route-popover");
    expect(routeStyles).toContain("@media (prefers-reduced-transparency: reduce)");
    expect(routeStyles).toContain("@media (prefers-contrast: more)");
    expect(routeStyles).toContain("@media (forced-colors: active)");
    expect(routeStyles).toContain("backdrop-filter: none");
    expect(routeStyles).toContain("background: Canvas");
  });
});
/// <reference types="node" />

import { readFileSync } from "node:fs";

it("switches the open model menus while retaining route identities and requiring an explicit selection", async () => {
  const client = routeClient({
    hasProviderDefinitions: true, discoverProviderModels: vi.fn().mockResolvedValue({ reasoning_source: "unknown" }),
    availableModelRoutes: vi.fn().mockResolvedValue({ ...catalog, routes: [
      { ...catalog.routes[0], reasoning_efforts: ["none", "low", "high", "max"] }, ...catalog.routes.slice(1),
    ] }),
    threadModelRoute: vi.fn().mockResolvedValue({ ...current, reasoning_effort: "high" }),
  });
  const onManageModels = vi.fn();
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  function LanguageControl() {
    const { locale, setLocale } = useLocale();
    return <select aria-label="Test language" value={locale}
      onChange={(event) => setLocale(event.target.value as "zh-CN" | "en-US")}>
      <option value="zh-CN">中文</option><option value="en-US">English</option>
    </select>;
  }
  render(<QueryClientProvider client={queries}><LanguageControl />
    <V2ModelRouteControl client={client} onManageModels={onManageModels} threadID="thread-1" />
  </QueryClientProvider>);
  const user = userEvent.setup();
  const trigger = await screen.findByRole("button", { name: /模型路由.*deepseek-v4-flash/u });
  await user.click(trigger);
  fireEvent.change(screen.getByRole("combobox", { name: "Test language" }), { target: { value: "en-US" } });
  expect(screen.getByRole("button", { name: /Model route, current.*deepseek-v4-flash/u })).toBe(trigger);
  expect(trigger).toHaveTextContent(/^DeepSeek V4 Flash$/u);
  expect(screen.getByRole("menu", { name: "Model and response settings" })).toBeInTheDocument();
  const identity = screen.getByLabelText("Full current model route");
  expect(within(identity).getByText("Model ID")).toBeInTheDocument();
  expect(within(identity).getByText("deepseek-v4-flash")).toBeInTheDocument();
  expect(within(identity).getByText("official-deepseek", { exact: false })).toBeInTheDocument();
  expect(screen.getByRole("menuitem", { name: "Reset to defaults" })).toBeInTheDocument();
  const effort = screen.getByRole("menuitem", { name: /Reasoning effort/u });
  await waitFor(() => expect(effort).toBeEnabled());
  await user.click(effort);
  const effortMenu = screen.getByRole("menu", { name: "Reasoning effort" });
  expect(within(effortMenu).getAllByRole("menuitemradio").map((item) => item.textContent))
    .toEqual(["Model default", "Off", "Low", "High", "Max"]);
  const high = within(effortMenu).getByRole("menuitemradio", { name: "High" });
  expect(high).toHaveAttribute("aria-checked", "true");
  fireEvent.change(screen.getByRole("combobox", { name: "Test language" }), { target: { value: "zh-CN" } });
  expect(screen.getByRole("menu", { name: "推理强度" })).toBe(effortMenu);
  expect(high).toHaveAccessibleName("高");
  expect(high).toHaveFocus();
  expect(trigger).toHaveAccessibleName(/推理强度：高/u);
  fireEvent.change(screen.getByRole("combobox", { name: "Test language" }), { target: { value: "en-US" } });
  await user.click(screen.getByRole("menuitem", { name: "Check available levels" }));
  const probe = await screen.findByRole("menuitem", { name: "Test compatibility" });
  expect(probe).toHaveAccessibleDescription("Sends up to one short request. Charges may apply.");
  expect(effortMenu.textContent).not.toMatch(/[\u3400-\u9fff]/u);
  await user.click(screen.getByRole("menuitem", { name: "Back to model settings" }));
  expect(screen.getByRole("menuitem", { name: /Reasoning effort/u })).toHaveFocus();
  await user.click(screen.getByRole("menuitem", { name: "ModelDeepSeek V4 Flash" }));
  const models = screen.getByRole("menu", { name: "Select model route" });
  const selected = await within(models).findByRole("menuitemradio", { name: "deepseek-v4-flash" });
  expect(selected).toHaveAttribute("aria-checked", "true");
  const unavailable = within(models).getByRole("menuitemradio", { name: /^gpt-5\.6-terra/u });
  expect(unavailable).toBeDisabled();
  expect(within(unavailable).getByText("API key not configured")).toBeInTheDocument();
  expect(models.textContent).not.toMatch(/[\u3400-\u9fff]/u);
  expect(client.selectThreadModelRoute).not.toHaveBeenCalled();
  expect(onManageModels).not.toHaveBeenCalled();

  fireEvent.change(screen.getByRole("combobox", { name: "Test language" }), { target: { value: "zh-CN" } });
  expect(screen.getByRole("menu", { name: "选择模型路由" })).toBe(models);
  expect(unavailable).toBeDisabled();
  expect(within(unavailable).getByText("API Key 尚未配置")).toBeInTheDocument();
  expect(selected).toHaveAttribute("aria-checked", "true");
  expect(client.selectThreadModelRoute).not.toHaveBeenCalled();

  fireEvent.change(screen.getByRole("combobox", { name: "Test language" }), { target: { value: "en-US" } });
  await user.click(screen.getByRole("menuitemradio", { name: "deepseek-v4-pro" }));
  await waitFor(() => expect(client.selectThreadModelRoute).toHaveBeenCalledWith("thread-1",
    expect.objectContaining({ action: "select", provider: "official-deepseek", model: "deepseek-v4-pro" })));
  queries.clear();
});

function render(ui: ReactElement) {
  window.localStorage.setItem("universal-code.locale.v1", "zh-CN");
  return renderComponent(ui, { wrapper: LocaleProvider });
}
