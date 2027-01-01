import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render as renderComponent, screen, waitFor, within } from "@testing-library/react";
import { useLayoutEffect, type ReactNode } from "react";
import userEvent from "@testing-library/user-event";
import type { APIClient } from "../../api/client";
import type { ThreadView } from "../../api/types";
import { V2Settings } from "./settings";
import { applyUniversalCodeTheme, initializeUniversalCodeAppearance } from "../../lib/appearance";
import { LocaleProvider } from "../../lib/locale";
import { sandboxEnvironmentFixture } from "../../test/sandbox-environment";

const render = (ui: ReactNode) => renderComponent(ui, { wrapper: LocaleProvider });

afterEach(() => {
  vi.unstubAllGlobals();
  window.localStorage.removeItem("universal-code.locale.v1");
});

it("mounts real environment settings from the production settings section and reads all backends", async () => {
  const getSandboxEnvironment = vi.fn().mockResolvedValue(sandboxEnvironmentFixture());
  const saveSandboxEnvironment = vi.fn();
  render(<QueryClientProvider client={new QueryClient()}><V2Settings client={{ hasControl: true,
    getSandboxEnvironment, saveSandboxEnvironment,
  } as unknown as APIClient} section="environment" threadID="" workspaces={[]} onSelectSection={vi.fn()}
    onOpenHistory={vi.fn()} /></QueryClientProvider>);
  const panel = await screen.findByRole("region", { name: "执行环境设置" });
  const picker = await within(panel).findByRole("combobox", { name: "默认环境" });
  expect(within(picker).getAllByRole("option")).toHaveLength(3);
  expect(getSandboxEnvironment).toHaveBeenCalledOnce();
  expect(saveSandboxEnvironment).not.toHaveBeenCalled();
});

it("shows the effective default in the connections overview without testing providers", async () => {
  const availableModelRoutes = vi.fn().mockResolvedValue({ routes: [
    { model: "other", selectable: true, default_for_routes: [] },
    { model: "deepseek-v4-flash", selectable: true, default_for_routes: ["code"] },
  ] });
  const diagnoseProvider = vi.fn();
  render(<QueryClientProvider client={new QueryClient()}>
    <V2Settings client={{ hasModelControl: true, availableModelRoutes, diagnoseProvider } as unknown as APIClient}
      section="connections" threadID="" workspaces={[]} onSelectSection={vi.fn()} onOpenHistory={vi.fn()} />
  </QueryClientProvider>);
  expect(await screen.findByText("新对话 · DeepSeek V4 Flash")).toBeVisible();
  expect(diagnoseProvider).not.toHaveBeenCalled();
});

it("routes connection and environment tasks directly without inspecting or changing a resource", async () => {
  const onSelectSection = vi.fn();
  const onOpenTask = vi.fn();
  const get = vi.fn(); const postControl = vi.fn();
  const health = vi.fn().mockResolvedValue({ status: "ok", api_version: "api.v1", schema_version: 88 });
  const safeWebReadiness = vi.fn().mockResolvedValue({ ready: true });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <V2Settings client={{ get, postControl, health, safeWebReadiness } as unknown as APIClient} section="connections"
    threadID="" workspaces={[{ id: "p-2", name: "选中的项目", created_at: "2026-12-14" }]} draftWorkspaceID="p-2"
    defaultWebAccessMode="disabled" onSelectSection={onSelectSection} onOpenHistory={vi.fn()}
    onOpenTask={onOpenTask} /></QueryClientProvider>);
  const nav = screen.getByRole("navigation", { name: "连接与环境设置" });
  const user = userEvent.setup();
  for (const label of ["模型连接", "网页访问", "任务配置", "扩展", "执行环境"]) {
    await user.click(within(nav).getByRole("button", { name: new RegExp(label) }));
  }
  expect(within(nav).getByText("新对话 · 禁止搜索")).toBeVisible();
  expect(within(nav).getByText("选中的项目")).toBeVisible();
  expect(health).not.toHaveBeenCalled();
  expect(safeWebReadiness).not.toHaveBeenCalled();
  const check = screen.getByRole("button", { name: "检查连接" });
  await user.click(check);
  const diagnostics = await screen.findByRole("dialog", { name: "连接与网页诊断" });
  expect(await within(diagnostics).findByText("api.v1")).toBeVisible();
  expect(safeWebReadiness).toHaveBeenCalledOnce();
  await user.keyboard("{Escape}");
  expect(check).toHaveFocus();
  expect(onSelectSection.mock.calls).toEqual([["models"], ["configuration"], ["task-configuration"], ["extensions"], ["environment"]]);
  expect(within(nav).queryByRole("button", { name: "任务权限" })).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "开始任务" }));
  expect(onOpenTask).toHaveBeenCalledExactlyOnceWith();
  expect(get).not.toHaveBeenCalled(); expect(postControl).not.toHaveBeenCalled();
  expect(within(nav).queryByRole("button", { name: /GitHub 连接与审阅/ })).not.toBeInTheDocument();
});

it("opens GitHub tools for the explicit historical Run and never substitutes an unavailable Run", async () => {
  const get = vi.fn().mockResolvedValue({ thread: { id: "thread-current" },
    active_run: { id: "run-current" }, last_run: { id: "run-current" },
    runs: [{ run: { id: "run-history" } }, { run: { id: "run-current" } }] });
  const onOpenGithubReview = vi.fn();
  const client = { get } as unknown as APIClient;
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const draw = (sourceRunID: string) => <QueryClientProvider client={queries}><V2Settings client={client} section="connections"
    threadID="thread-current" sourceRunID={sourceRunID} workspaces={[]} onSelectSection={vi.fn()}
    onOpenHistory={vi.fn()} onOpenGithubReview={onOpenGithubReview} /></QueryClientProvider>;
  const view = render(draw("run-history"));
  const entry = await screen.findByRole("button", { name: /GitHub 连接与审阅/u });
  await waitFor(() => expect(entry).toBeEnabled());
  expect(screen.queryByText("run-history")).not.toBeInTheDocument();
  await userEvent.click(screen.getByText("查看任务和执行 ID"));
  expect(screen.getByText("run-history")).toBeVisible();
  await userEvent.keyboard("{Escape}");
  await userEvent.click(entry);
  expect(onOpenGithubReview).toHaveBeenCalledExactlyOnceWith("run-history");
  view.rerender(draw("run-missing"));
  expect(screen.queryByRole("button", { name: /GitHub 连接与审阅/ })).not.toBeInTheDocument();
  expect(screen.getByText(/找不到这次运行/)).toBeInTheDocument();
  expect(onOpenGithubReview).toHaveBeenCalledTimes(1);
});

function archivedThread(id: string, title: string, version: number): ThreadView {
  return {
    id, protocol_version: "thread.v1", workspace_id: `workspace-${id}`,
    mission_id: `mission-${id}`, title, status: "archived", last_run_id: `run-${id}`,
    version, composer_state: "unavailable", archived_at: "2026-08-29T02:00:00Z",
    created_at: "2026-08-29T00:00:00Z", updated_at: "2026-08-29T02:00:00Z",
  };
}

function renderArchived(threads: ThreadView[]) {
  const getPage = vi.fn().mockResolvedValue({ items: threads, page: { limit: 100 },
    requestID: "request-v2-archived" });
  const transitionThread = vi.fn().mockResolvedValue({});
  const client = { hasThreadControl: true, getPage,
    transitionThread } as unknown as APIClient;
  const queryClient = new QueryClient({ defaultOptions: {
    queries: { retry: false }, mutations: { retry: false },
  } });
  render(<QueryClientProvider client={queryClient}>
    <V2Settings client={client} onOpenHistory={vi.fn()} onSelectSection={vi.fn()}
      section="archived" threadID="thread-current" workspaces={[]} />
  </QueryClientProvider>);
  return { getPage, transitionThread };
}

function modelCredentials(configuredProviders: string[] = []) {
  return {
    protocol_version: "provider_credential.v1",
    items: ["official-anthropic", "official-openai"].map((provider) => ({
      protocol_version: "provider_credential.v1",
      provider,
      configured: configuredProviders.includes(provider),
      plaintext_returned: false,
      registry_generation: 1,
      registry_reloaded: false,
      restart_required: false,
      store_available: true,
      store_kind: "windows_credential_manager",
    })),
  };
}

function renderModels(configuredProviders: string[] = [], overrides: Partial<APIClient> = {}) {
  const providerDefinitions = vi.fn().mockResolvedValue({
    version: "provider_definition_collection.v1",
    revision: 0,
    providers: [],
  });
  const providerCredentialStatuses = vi.fn().mockResolvedValue(modelCredentials(configuredProviders));
  const client = {
    hasProviderDefinitions: true,
    hasProviderCredentials: true,
    providerDefinitions,
    providerCredentialStatuses,
    ...overrides,
  } as unknown as APIClient;
  const queryClient = new QueryClient({ defaultOptions: {
    queries: { retry: false }, mutations: { retry: false },
  } });
  render(<QueryClientProvider client={queryClient}>
    <V2Settings client={client} onOpenHistory={vi.fn()} onSelectSection={vi.fn()}
      section="models" threadID="thread-current" workspaces={[]} />
  </QueryClientProvider>);
  return { providerDefinitions, providerCredentialStatuses, queryClient };
}

describe("V2 archived settings", () => {
  it("pages older archives without losing the current title filter", async () => {
    const user = userEvent.setup();
    const getPage = vi.fn(async (_path: string, _query: unknown, cursor: string) => ({
      items: cursor ? [archivedThread("older", "Older matching task", 2)] : Array.from({ length: 100 }, (_, index) =>
        archivedThread(`newer-${index}`, `Recent ${index}`, 1)),
      page: { limit: 100, next_cursor: cursor ? "" : "archive-cursor" }, requestID: "archive-page",
    }));
    render(<QueryClientProvider client={new QueryClient()}><V2Settings
      client={{ getPage } as unknown as APIClient} onOpenHistory={vi.fn()} onSelectSection={vi.fn()}
      section="archived" threadID="" workspaces={[]} /></QueryClientProvider>);
    await screen.findByText("Recent 0");
    await user.type(screen.getByRole("searchbox", { name: "搜索已归档的聊天" }), "matching");
    expect(screen.getByText("已加载的标题中没有匹配项")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "加载更早归档" }));
    expect(await screen.findByText("Older matching task")).toBeInTheDocument();
    expect(screen.getByRole("searchbox", { name: "搜索已归档的聊天" })).toHaveValue("matching");
    expect(screen.queryByRole("button", { name: "加载更早归档" })).not.toBeInTheDocument();
  });
  it("loads only archived chats and filters locally without mutating lifecycle state", async () => {
    const controls = renderArchived([
      archivedThread("alpha", "Alpha investigation", 7),
      archivedThread("beta", "Beta delivery", 11),
    ]);
    expect(await screen.findByText("Alpha investigation")).toBeInTheDocument();
    expect(screen.getByText("Beta delivery")).toBeInTheDocument();
    expect(controls.getPage).toHaveBeenCalledWith("/threads",
      { limit: 100, status: "archived" }, "", expect.any(AbortSignal));

    fireEvent.change(screen.getByRole("searchbox", { name: "搜索已归档的聊天" }),
      { target: { value: "beta" } });
    expect(screen.queryByText("Alpha investigation")).not.toBeInTheDocument();
    expect(screen.getByText("Beta delivery")).toBeInTheDocument();
    expect(controls.transitionThread).not.toHaveBeenCalled();
  });

  it("restores with the exact Thread version", async () => {
    const user = userEvent.setup();
    const thread = archivedThread("restore", "Restore me", 7);
    const controls = renderArchived([thread]);
    const article = (await screen.findByText(thread.title)).closest("article");
    expect(article).not.toBeNull();
    await user.click(within(article!).getByRole("button", { name: "取消归档" }));

    await waitFor(() => expect(controls.transitionThread).toHaveBeenCalledWith(
      "restore", "restore", { version: "thread_lifecycle.v1", expected_version: 7 },
      expect.stringMatching(/^v2-archived-restore-/u),
    ));
  });

  it("does not delete until the destructive confirmation is accepted", async () => {
    const user = userEvent.setup();
    const thread = archivedThread("delete", "Delete me", 11);
    const controls = renderArchived([thread]);
    await user.click(await screen.findByRole("button", { name: "删除 Delete me" }));

    expect(controls.transitionThread).not.toHaveBeenCalled();
    const dialog = screen.getByRole("dialog", { name: "删除已归档的聊天" });
    expect(within(dialog).getByText(/Delete me.*审计记录按项目策略保留/u)).toBeInTheDocument();
    await user.click(within(dialog).getByRole("button", { name: "删除" }));

    await waitFor(() => expect(controls.transitionThread).toHaveBeenCalledWith(
      "delete", "delete", { version: "thread_lifecycle.v1", expected_version: 11 },
      expect.stringMatching(/^v2-archived-delete-/u),
    ));
  });
});

describe("V2 general settings", () => {
  it("switches the settings language immediately, across sections, and after remounting", async () => {
    const user = userEvent.setup();
    const draw = (section: "general" | "appearance") => <V2Settings client={{} as APIClient}
      onOpenHistory={vi.fn()} onSelectSection={vi.fn()} section={section} threadID=""
      workspaces={[]} />;
    const view = render(draw("general"));
    expect(screen.getByRole("heading", { name: "常规", level: 1 })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /^English/ }));
    expect(screen.getByRole("heading", { name: "General", level: 1 })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "English" })).toHaveAttribute("aria-pressed", "true");
    expect(screen.queryByRole("button", { name: "Manage current task permissions" })).not.toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: "Reply notification mode" })).toBeInTheDocument();
    expect(document.documentElement.lang).toBe("en-US");
    expect(window.localStorage.getItem("universal-code.locale.v1")).toBe("en-US");

    view.rerender(draw("appearance"));
    expect(screen.getByRole("heading", { name: "Appearance", level: 1 })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Dark" })).toBeInTheDocument();
    view.unmount();

    render(draw("general"));
    expect(screen.getByRole("heading", { name: "General", level: 1 })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "中文" }));
    expect(screen.getByRole("heading", { name: "常规", level: 1 })).toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: "回复提醒方式" })).toBeInTheDocument();
    expect(document.documentElement.lang).toBe("zh-CN");
    expect(window.localStorage.getItem("universal-code.locale.v1")).toBe("zh-CN");
  });

  it("loads the bundled font license only on request from About and restores keyboard focus", async () => {
    const user = userEvent.setup();
    const fetchMock = vi.fn().mockResolvedValue(new Response(
      "HarmonyOS Sans Fonts License Agreement\nTHIS HARMONYOS SANS FONTS LICENSE AGREEMENT",
      { headers: { "Content-Type": "text/plain; charset=utf-8" } },
    ));
    vi.stubGlobal("fetch", fetchMock);
    const client = { health: vi.fn().mockResolvedValue({ app_version: "test" }) } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient()}>
      <V2Settings client={client} onOpenHistory={vi.fn()} onSelectSection={vi.fn()} section="about"
        threadID="thread-current" workspaces={[]} />
    </QueryClientProvider>);
    expect(fetchMock).not.toHaveBeenCalled();
    expect(screen.getByText("中文界面使用 HarmonyOS Sans Fonts；完整许可文本随软件发布。")).toBeVisible();
    const licenseButton = screen.getByRole("button", { name: "查看许可" });
    expect(licenseButton).toBeVisible();
    await user.click(licenseButton);
    const dialog = screen.getByRole("dialog", { name: "HarmonyOS Sans Fonts 许可" });
    expect(await within(dialog).findByText(/THIS HARMONYOS SANS FONTS LICENSE AGREEMENT/u))
      .toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledWith("/licenses/HarmonyOS-Sans.txt", {
      cache: "no-store", signal: expect.any(AbortSignal),
    });
    await user.click(within(dialog).getByRole("button", { name: "关闭" }));
    expect(screen.queryByRole("dialog", { name: "HarmonyOS Sans Fonts 许可" })).not.toBeInTheDocument();
    expect(licenseButton).toHaveFocus();
  });
});

describe("V2 model provider catalog", () => {
  function pendingCredentials() {
    let resolve!: (value: ReturnType<typeof modelCredentials>) => void;
    const pending = new Promise<ReturnType<typeof modelCredentials>>((done) => { resolve = done; });
    renderModels([], { providerCredentialStatuses: vi.fn().mockReturnValue(pending) });
    return resolve;
  }

  it("keeps the focused provider accessible when a late credential response groups candidates", async () => {
    const user = userEvent.setup();
    const resolve = pendingCredentials();
    const catalog = screen.getByRole("list", { name: "模型供应商" });
    expect(catalog).toHaveAttribute("aria-busy", "true");
    expect(screen.queryByRole("button", { name: /保存 API Key/u })).not.toBeInTheDocument();
    const claude = () => screen.getByRole("button", { name: /^Claude，/u });
    screen.getByRole("button", { name: /ChatGPT，订阅账户/u }).focus();
    await user.tab();
    expect(claude()).toHaveFocus();
    resolve(modelCredentials(["official-openai"]));
    await screen.findByRole("button", { name: /^OpenAI，.*已保存 API Key/u });
    expect(claude()).toHaveAccessibleName(/尚未保存 API Key/u);
    expect(claude()).toBeVisible();
    expect(claude()).toHaveFocus();
    expect(screen.getByRole("button", { name: /^DeepSeek，/u })).not.toHaveAccessibleName(/保存 API Key/u);
    await user.keyboard("{Enter}");
    await user.click(await screen.findByRole("button", { name: "返回模型目录" }));
    await waitFor(() => expect(claude()).toHaveFocus());
    expect(claude()).toBeVisible();
  });

  it("keeps the focused provider accessible when a connected ChatGPT account arrives later", async () => {
    let resolve!: (value: unknown) => void;
    const pending = new Promise((done) => { resolve = done; });
    renderModels([], { hasChatGPTAuth: true, chatGPTAuthStatus: vi.fn().mockReturnValue(pending) });
    const claude = await screen.findByRole("button", { name: /^Claude，.*尚未保存 API Key/u });
    claude.focus();
    resolve({ available: true, accounts: [{ state: "connected" }] });
    await screen.findByRole("button", { name: /ChatGPT，订阅账户，账户已连接/u });
    const focused = screen.getByRole("button", { name: /^Claude，/u });
    expect(focused).toBeVisible();
    expect(focused).toHaveFocus();
  });

  it("does not steal focus back from a different control after a late credential response", async () => {
    const resolve = pendingCredentials();
    screen.getByRole("button", { name: /^Claude，/u }).focus();
    const pricing = screen.getByRole("button", { name: "模型价格" });
    pricing.focus();
    resolve(modelCredentials(["official-openai"]));
    expect(await screen.findByRole("button", { name: "添加模型供应商" })).toBeVisible();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(pricing).toHaveFocus();
  });

  it("removes stale saved labels on refresh failure without losing the active provider", async () => {
    const controls = renderModels(["official-openai"]);
    (await screen.findByRole("button", { name: /^OpenAI，.*已保存 API Key/u })).focus();
    controls.providerCredentialStatuses.mockRejectedValueOnce(new Error("status unavailable"));
    await controls.queryClient.invalidateQueries({ queryKey: ["v2", "provider-credentials"] });
    await screen.findByText("无法读取 API Key 状态");
    expect(screen.queryAllByRole("button", { name: /保存 API Key/u })).toHaveLength(0);
    expect(screen.getByRole("button", { name: /^OpenAI，/u })).toHaveFocus();
  });

  it("keeps setup available without claiming credentials are missing when access is disabled", () => {
    const controls = renderModels([], { hasProviderCredentials: false });
    expect(controls.providerCredentialStatuses).not.toHaveBeenCalled();
    expect(screen.getByRole("list", { name: "模型供应商" })).not.toHaveAttribute("aria-busy", "true");
    expect(screen.getByRole("button", { name: /^Claude，/u })).toBeEnabled();
    expect(screen.queryByRole("button", { name: /保存 API Key/u })).not.toBeInTheDocument();
  });

  it.each([
    ["request fails", vi.fn().mockRejectedValue(new Error("internal failure")), "无法读取 API Key 状态"],
    ["store is unavailable", vi.fn().mockResolvedValue({ items: modelCredentials().items.map(
      (item) => ({ ...item, store_available: false })) }), "凭据库不可用"],
  ] as const)("reports one credential issue when the %s without mislabeling providers", async (_, read, message) => {
    renderModels([], { providerCredentialStatuses: read });
    expect(await screen.findByText(message)).toBeVisible();
    expect(screen.queryByRole("button", { name: /保存 API Key/u })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^Claude，/u })).toBeVisible();
    expect(screen.queryByText("添加模型供应商")).not.toBeInTheDocument();
  });

  it("restores focus inside the available provider list when leaving an unsaved preset", async () => {
    const user = userEvent.setup();
    renderModels(["official-openai"]);
    await user.click(await screen.findByText("添加模型供应商"));
    const candidate = () => screen.getByRole("button", { name: /^Claude，.*尚未保存 API Key/u });
    await user.click(candidate());
    await user.click(await screen.findByRole("button", { name: "返回模型目录" }));
    await waitFor(() => expect(candidate()).toHaveFocus());
    expect(screen.getByRole("dialog", { name: "添加模型供应商" })).toContainElement(candidate());
  });

  it("opens an official preset as an editable provider draft and restores catalog focus", async () => {
    const user = userEvent.setup();
    const controls = renderModels(["official-openai"]);

    const openAI = await screen.findByRole("button", {
      name: /OpenAI，gpt-6\.3-astra，已保存 API Key/u,
    });
    await user.click(openAI);

    expect(await screen.findByRole("heading", { name: "连接 OpenAI 官方 API" })).toBeVisible();
    expect(await screen.findByLabelText("API Key")).toBeEnabled();
    expect(screen.getByLabelText("供应商 ID")).toHaveValue("official-openai");
    expect(screen.getByLabelText("显示名称")).toHaveValue("OpenAI 官方 API");
    expect(screen.getByLabelText("请求地址")).toHaveValue("https://api.openai.com/v1/responses");
    expect(screen.getByLabelText("协议")).toHaveValue("openai_responses");
    expect(screen.getByLabelText("默认模型")).toHaveValue("gpt-6.3-astra");
    await user.click(screen.getByRole("tab", { name: "高级" }));
    expect(screen.getByRole("textbox", { name: "高级 JSON" })).toBeEnabled();
    expect(controls.providerDefinitions).toHaveBeenCalled();
    expect(controls.providerCredentialStatuses).toHaveBeenCalled();

    await user.click(screen.getByRole("button", { name: "返回模型目录" }));
    expect(await screen.findByRole("heading", { name: "模型" })).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole("button", {
      name: /OpenAI，gpt-6\.3-astra，已保存 API Key/u,
    })).toHaveFocus());
  });

});

describe("V2 permission settings hierarchy", () => {
  it("keeps task-only controls out of the empty state without permission or network requests", async () => {
    window.localStorage.setItem("universal-code.locale.v1", "zh-CN");
    const getThreadExecutionPermission = vi.fn();
    const get = vi.fn();
    const changeThreadExecutionPermission = vi.fn();
    const postControl = vi.fn();
    const client = { hasExecutionPermissionControl: true, get,
      getThreadExecutionPermission, changeThreadExecutionPermission, postControl } as unknown as APIClient;
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<LocaleProvider><QueryClientProvider client={queryClient}>
      <V2Settings client={client} onOpenHistory={vi.fn()} onSelectSection={vi.fn()}
        section="permissions" threadID="" workspaces={[]} />
    </QueryClientProvider></LocaleProvider>);

    expect(screen.getByRole("heading", { name: "任务权限" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "调试运行时" })).not.toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "浏览器" })).not.toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "当前任务执行环境" })).not.toBeInTheDocument();
    expect(get).not.toHaveBeenCalled();
    expect(screen.getByText("尚未选择任务")).toBeVisible();
    expect(screen.getByRole("button", { name: "打开任务" })).toBeEnabled();
    expect(screen.queryByRole("tablist")).not.toBeInTheDocument();
    expect(screen.queryByRole("switch", { name: "完整 CDP 控制" })).not.toBeInTheDocument();
    expect(screen.queryByRole("group", { name: "执行权限档位" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /启用完全访问/u })).not.toBeInTheDocument();
    expect(getThreadExecutionPermission).not.toHaveBeenCalled();
    expect(get).not.toHaveBeenCalled();
    expect(changeThreadExecutionPermission).not.toHaveBeenCalled();
    expect(postControl).not.toHaveBeenCalled();
  });
});

describe("V2 appearance and mist glass controls", () => {
  afterEach(() => {
    applyUniversalCodeTheme("dark", false);
    window.localStorage.removeItem("universal-code.theme");
    window.localStorage.removeItem("universal-code.glass");
    window.localStorage.removeItem("universal-code.reviewColors");
    delete document.documentElement.dataset.universalCodeTheme;
    document.documentElement.style.colorScheme = "";
    document.documentElement.style.removeProperty("--universal-code-diff-add");
    document.documentElement.style.removeProperty("--universal-code-diff-delete");
  });

  it("keeps the applied theme, selected option and glass preview in sync across windows", async () => {
    localStorage.setItem("universal-code.theme", "dark");
    initializeUniversalCodeAppearance();
    function OtherWindow() {
      useLayoutEffect(() => {
        const key = "universal-code.theme";
        localStorage.setItem(key, "glass");
        window.dispatchEvent(new StorageEvent("storage", { key, storageArea: localStorage }));
      }, []);
      return null;
    }
    render(<QueryClientProvider client={new QueryClient()}>
      <OtherWindow />
      <V2Settings client={{} as APIClient} onOpenHistory={vi.fn()} onSelectSection={vi.fn()}
        section="appearance" threadID="" workspaces={[]} />
    </QueryClientProvider>);
    const update = async (key: string | null) => {
      await act(async () => { window.dispatchEvent(new StorageEvent("storage", { key, storageArea: localStorage })); });
    };
    const root = document.documentElement;
    expect(root.dataset.universalCodeTheme).toBe("glass");
    expect(screen.getByRole("button", { name: "雾透" })).toHaveAttribute("aria-pressed", "true");
    localStorage.setItem("universal-code.glass", JSON.stringify({ depth: 94 }));
    await update("universal-code.glass");
    expect(screen.getByRole("slider", { name: "深度" })).toHaveValue("94");
    expect(root.style.getPropertyValue("--mist-depth")).toBe("0.94");
    const blocked = vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => { throw new Error("blocked"); });
    try {
      await update(null);
      expect(root.dataset.universalCodeTheme).toBe("glass");
      expect(screen.getByRole("slider", { name: "深度" })).toHaveValue("94");
    } finally {
      blocked.mockRestore();
    }
    localStorage.setItem("universal-code.theme", "light");
    await update("universal-code.theme");
    expect(root.dataset.universalCodeTheme).toBe("light");
    expect(screen.getByRole("button", { name: "浅色" })).toHaveAttribute("aria-pressed", "true");
    expect(screen.queryByRole("region", { name: "背景和玻璃" })).not.toBeInTheDocument();
    expect(root.style.getPropertyValue("--mist-depth")).toBe("");
  });

  it.each([
    ["dark", "glass", "雾透"],
    ["glass", "dark", "深色"],
  ])("keeps an unsaved change from %s to %s selected when reopening settings and allows retry", (from, to, label) => {
    const key = "universal-code.theme";
    localStorage.setItem(key, from);
    initializeUniversalCodeAppearance();
    const open = () => render(<QueryClientProvider client={new QueryClient()}>
      <V2Settings client={{} as APIClient} onOpenHistory={vi.fn()} onSelectSection={vi.fn()}
        section="appearance" threadID="" workspaces={[]} />
    </QueryClientProvider>);
    const option = () => screen.getByRole("button", { name: label });
    const first = open();
    const write = Storage.prototype.setItem;
    const denied = vi.spyOn(Storage.prototype, "setItem").mockImplementation(function (this: Storage, name, value) {
      if (name === key) throw new Error("full");
      write.call(this, name, value);
    });
    try {
      fireEvent.click(option());
      first.unmount();
      open();
      expect(localStorage.getItem(key)).toBe(from);
      expect(document.documentElement.dataset.universalCodeTheme).toBe(to);
      expect(option()).toHaveAttribute("aria-pressed", "true");
      expect(Boolean(screen.queryByRole("region", { name: "背景和玻璃" }))).toBe(to === "glass");
    } finally {
      denied.mockRestore();
    }
    fireEvent.click(option());
    expect(localStorage.getItem(key)).toBe(to);
  });

  it("reveals glass tuning controls when glass theme is selected and syncs CSS variables", async () => {
    window.localStorage.setItem("universal-code.theme", "dark");
    const user = userEvent.setup();
    render(<QueryClientProvider client={new QueryClient()}>
      <V2Settings client={{} as APIClient} onOpenHistory={vi.fn()} onSelectSection={vi.fn()}
        section="appearance" threadID="" workspaces={[]} />
    </QueryClientProvider>);

    expect(screen.queryByRole("region", { name: "背景和玻璃" })).not.toBeInTheDocument();

    const themeGroup = screen.getByRole("group", { name: "应用主题" });
    expect(within(themeGroup).getAllByRole("button").map((button) => button.textContent))
      .toEqual(["系统", "浅色", "深色", "雾透", "速写本"]);
    await user.click(within(themeGroup).getByRole("button", { name: "系统" }));
    expect(within(themeGroup).getByRole("button", { name: "系统" })).toHaveAttribute("aria-pressed", "true");
    expect(window.localStorage.getItem("universal-code.theme")).toBe("system");
    await user.click(within(themeGroup).getByRole("button", { name: "雾透" }));

    const mist = within(screen.getByRole("region", { name: "背景和玻璃" }));
    expect(mist.getByText("浏览器预览，桌面透视需在客户端查看。")).toBeVisible();
    const group = within(mist.getByRole("group", { name: "玻璃背景" }));
    const style = mist.getByRole("combobox", { name: "Windows 玻璃样式" });
    expect(group.getByRole("button", { pressed: true })).toHaveAccessibleName("系统");
    expect(style).toHaveDisplayValue("Accent Blur（实验性）");
    await user.selectOptions(style, "mica");
    await user.click(group.getByRole("button", { name: "透明" }));
    expect(style).toBeDisabled();
    expect(document.documentElement.dataset.universalCodeGlassMode).toBe("transparent");
    await user.click(group.getByRole("button", { name: "系统" }));
    expect(style).toHaveValue("mica");
    expect(document.documentElement.dataset.universalCodeGlassMode).toBe("mica");

    fireEvent.change(mist.getByRole("slider", { name: "玻璃" }), { target: { value: "80" } });
    fireEvent.change(mist.getByRole("slider", { name: "深度" }), { target: { value: "37" } });
    expect(document.documentElement.style.getPropertyValue("--mist-opacity")).toBe("0.8");
    expect(document.documentElement.style.getPropertyValue("--mist-depth")).toBe("0.37");
    await user.click(mist.getByRole("button", { name: "重置玻璃" }));
    expect(document.documentElement.style.getPropertyValue("--mist-opacity")).toBe("0.2");
    expect(document.documentElement.style.getPropertyValue("--mist-depth")).toBe("0.37");
    await user.click(mist.getByRole("button", { name: "重置Windows 玻璃样式" }));
    expect(style).toHaveValue("accent");

    await user.click(within(themeGroup).getByRole("button", { name: "浅色" }));
    expect(document.documentElement.style.getPropertyValue("--mist-depth")).toBe("");
    await user.click(within(themeGroup).getByRole("button", { name: "雾透" }));
    expect(screen.getByRole("slider", { name: "深度" })).toHaveValue("37");
    await user.click(screen.getByRole("button", { name: "重置深度" }));
    expect(document.documentElement.style.getPropertyValue("--mist-depth")).toBe("0.11");
  });

  it("selects Sketchbook by keyboard, hides Mist tuning and restores the saved selection", async () => {
    window.localStorage.setItem("universal-code.locale.v1", "en-US");
    const user = userEvent.setup();
    const appearance = <QueryClientProvider client={new QueryClient()}>
      <V2Settings client={{} as APIClient} onOpenHistory={vi.fn()} onSelectSection={vi.fn()}
        section="appearance" threadID="" workspaces={[]} />
    </QueryClientProvider>;
    const view = render(appearance);
    const themes = within(screen.getByRole("group", { name: "App theme" }));
    expect(themes.getByRole("button", { pressed: true })).toHaveAccessibleName("System");
    await user.click(themes.getByRole("button", { name: "Mist" }));
    expect(screen.getByRole("region", { name: "Background and glass" })).toBeVisible();
    await user.tab();
    const sketchbook = themes.getByRole("button", { name: "Sketchbook" });
    expect(sketchbook).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(sketchbook).toHaveAttribute("aria-pressed", "true");
    expect(document.documentElement.dataset.universalCodeTheme).toBe("sketchbook");
    expect(screen.queryByRole("region", { name: "Background and glass" })).not.toBeInTheDocument();
    await waitFor(() => expect(screen.getByLabelText("Added color")).toHaveValue("#326747"));

    view.unmount();
    render(appearance);
    expect(screen.getByRole("button", { name: "Sketchbook", pressed: true })).toBeVisible();
  });

  it("edits review colors per theme and restores the theme default", async () => {
    window.localStorage.setItem("universal-code.theme", "light");
    const user = userEvent.setup();
    render(<QueryClientProvider client={new QueryClient()}>
      <V2Settings client={{} as APIClient} onOpenHistory={vi.fn()} onSelectSection={vi.fn()}
        section="appearance" threadID="" workspaces={[]} />
    </QueryClientProvider>);

    const themeGroup = screen.getByRole("group", { name: "应用主题" });
    await user.click(within(themeGroup).getByRole("button", { name: "深色" }));
    const added = screen.getByLabelText("新增色");
    const removed = screen.getByLabelText("删除色");
    await waitFor(() => expect(added).toHaveValue("#7ee787"));
    expect(removed).toHaveValue("#ffa198");
    expect(document.documentElement.style.getPropertyValue("--universal-code-diff-add")).toBe("#7ee787");

    fireEvent.change(added, { target: { value: "#66ccff" } });
    expect(added).toHaveValue("#66ccff");
    expect(document.documentElement.style.getPropertyValue("--universal-code-diff-add")).toBe("#66ccff");
    expect(JSON.parse(window.localStorage.getItem("universal-code.reviewColors") ?? "{}")).toEqual({
      dark: { add: "#66ccff", remove: "#ffa198" },
    });

    await user.click(within(themeGroup).getByRole("button", { name: "浅色" }));
    await waitFor(() => expect(screen.getByLabelText("新增色")).toHaveValue("#1a7f37"));
    await user.click(within(themeGroup).getByRole("button", { name: "深色" }));
    await waitFor(() => expect(screen.getByLabelText("新增色")).toHaveValue("#66ccff"));

    const reset = screen.getByRole("button", { name: "恢复默认" });
    expect(reset).toBeEnabled();
    await user.click(reset);
    expect(screen.getByLabelText("新增色")).toHaveValue("#7ee787");
    expect(document.documentElement.style.getPropertyValue("--universal-code-diff-add")).toBe("#7ee787");
    expect(window.localStorage.getItem("universal-code.reviewColors")).toBeNull();
    expect(reset).toBeDisabled();
  });
});

