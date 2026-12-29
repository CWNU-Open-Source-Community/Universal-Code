import type { ReactElement } from "react";
import type { RenderOptions } from "@testing-library/react";
import { LocaleProvider, useLocale } from "../../lib/locale";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render as renderComponent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { StrictMode } from "react";
import type { APIClient } from "../../api/client";
import type { ProviderDefinitionView } from "../../api/types";
import { V2ProviderSettings, validProviderEndpointURL, type V2ProviderDraftPreset } from "./provider-settings";

const openAIPreset: V2ProviderDraftPreset = {
  id: "official-openai",
  displayName: "OpenAI",
  note: "官方 API",
  websiteURL: "https://platform.openai.com",
  endpointURL: "https://api.openai.com/v1/responses",
  transport: "openai_responses",
  models: ["gpt-5", "gpt-5-mini"],
  defaultModel: "gpt-5",
  searchMode: "provider_native",
  nativeSearchDeclared: true,
  advancedConfig: { request_body: { store: false } },
};

function provider(overrides: Partial<ProviderDefinitionView> = {}): ProviderDefinitionView {
  return {
    version: "provider_definition.v1",
    id: "acme",
    display_name: "Acme AI",
    note: "团队账号",
    website_url: "https://acme.example",
    endpoint_url: "https://api.acme.example/v1/chat/completions",
    default_model: "acme-pro",
    models: ["acme-pro"],
    transport: "openai_chat_completions",
    search_mode: "auto",
    native_web_search_capability: "unsupported",
    enabled: true,
    revision: 4,
    advanced_config: {},
    ...overrides,
  };
}

function createClient(providers: ProviderDefinitionView[] = []) {
  let revision = providers.length ? 7 : 0;
  const providerDefinitions = vi.fn().mockImplementation(async () => ({
    version: "provider_definition_collection.v1", revision, providers,
  }));
  const providerCredentialStatuses = vi.fn().mockResolvedValue({
    protocol_version: "provider_credential.v1",
    items: providers.map((definition) => ({
      protocol_version: "provider_credential.v1", provider: definition.id,
      configured: true, store_available: true, store_kind: "windows_credential_manager",
      plaintext_returned: false, restart_required: false, registry_reloaded: false,
      registry_generation: 2,
    })),
  });
  const changeProviderCredential = vi.fn().mockImplementation(async (id, body) => ({
    protocol_version: "provider_credential.v1", provider: id,
    configured: body.action === "set", store_available: true,
    store_kind: "windows_credential_manager", plaintext_returned: false,
    restart_required: false, registry_reloaded: true, registry_generation: 3,
  }));
  const upsertProviderDefinition = vi.fn().mockImplementation(async (_id, body) => {
    revision += 1;
    const saved = { ...body.definition, revision: body.definition.revision + 1 };
    providers = [...providers.filter((item) => item.id !== saved.id), saved]
      .sort((left, right) => left.id.localeCompare(right.id));
    return {
      protocol_version: "provider_definition_control.v1", registry_reloaded: true,
      registry_generation: 3, definition: saved,
      collection: { version: "provider_definition_collection.v1", revision, providers },
    };
  });
  const deleteProviderDefinition = vi.fn().mockImplementation(async (id) => {
    revision += 1;
    providers = providers.filter((item) => item.id !== id);
    return {
      protocol_version: "provider_definition_control.v1", registry_reloaded: true,
      registry_generation: 3, deleted_id: id,
      collection: { version: "provider_definition_collection.v1", revision, providers },
    };
  });
  const diagnoseProvider = vi.fn().mockResolvedValue({
    protocol_version: "provider_diagnostic.v1",
    provider: "acme",
    model: "acme-pro",
    status: "reachable",
    outcome: "success",
    failure_reason: "none",
    retryable: false,
    network_request_attempted: true,
    model_called: true,
    tool_called: false,
    response_content_returned: false,
    duration_ms: 12,
    qualification_status: "available",
  });
  const qualifyModelHarness = vi.fn().mockImplementation(async (body) => ({
    protocol_version: "model_harness_qualification.v1",
    provider: body.provider,
    model: body.model,
    status: "qualified",
    outcome: "success",
    failure_reason: "none",
    retryable: false,
    network_request_attempted: true,
    model_calls: 2,
    synthetic_tool_calls: 1,
    tool_executed: false,
    response_content_returned: false,
    duration_ms: 25,
    qualification_status: "available",
    harness: {
      protocol_version: "model_harness.v1",
      model: body.model,
      transport_protocol: "openai_chat_completions",
      tool_strategy: "native",
      json_strategy: "native",
      qualification_status: "verified",
      latest_qualification_status: "available",
      qualification_checked_at: "2026-08-31T08:00:00Z",
      qualification_source: "harness_qualification",
      tool_calls_qualified: true,
      tool_results_qualified: true,
      strict_json_qualified: true,
      streaming_qualified: true,
      root_eligible: true,
      structured_json_eligible: true,
      qualified_at: "2026-08-31T08:00:00Z",
      expires_at: "2026-09-07T08:00:00Z",
    },
  }));
  const availableModelRoutes = vi.fn().mockImplementation(async () => ({
    protocol_version: "model_route_catalog.v1",
    generation: 3,
    routes: providers.flatMap((definition) => definition.models.map((model) => ({
      provider_id: definition.id, provider_name: definition.display_name, model,
	  definition_revision: definition.revision,
      enabled: definition.enabled, credential_status: "configured",
      qualification_status: "available", harness_ready: true, selectable: true,
      unavailable_reason: "", default_for_routes: [],
      vision_capability: { state: "unknown", source: "unknown" },
    }))),
  }));
  const discoverProviderModels = vi.fn().mockResolvedValue({
    version: "provider_model_discovery.v1", source: "provider_api", models: [], truncated: false,
  });
  return {
    client: {
      hasModelControl: true,
      hasProviderDefinitions: true,
      hasProviderCredentials: true,
      providerDefinitions,
      providerCredentialStatuses,
      changeProviderCredential,
      upsertProviderDefinition,
      deleteProviderDefinition,
      diagnoseProvider,
      qualifyModelHarness,
      availableModelRoutes,
      discoverProviderModels,
    } as unknown as APIClient,
    providerDefinitions,
    providerCredentialStatuses,
    changeProviderCredential,
    upsertProviderDefinition,
    deleteProviderDefinition,
    diagnoseProvider,
    qualifyModelHarness,
    availableModelRoutes,
    discoverProviderModels,
  };
}

function renderSettings(client: APIClient) {
  const queryClient = new QueryClient({ defaultOptions: {
    queries: { retry: false }, mutations: { retry: false },
  } });
  const view = render(<QueryClientProvider client={queryClient}>
    <V2ProviderSettings client={client} />
  </QueryClientProvider>);
  return { ...view, queryClient };
}

function openTab(name: string) {
  fireEvent.click(screen.getByRole("tab", { name }));
}

async function fillRequiredProvider(user: ReturnType<typeof userEvent.setup>) {
  await user.type(screen.getByLabelText("供应商 ID"), "nova");
  await user.type(screen.getByLabelText("显示名称"), "Nova Cloud");
  await user.type(screen.getByLabelText("请求地址"), "https://api.nova.example/v1/chat/completions");
  openTab("模型列表");
  await user.type(screen.getByRole("textbox", { name: "模型列表" }), "nova-pro");
  openTab("连接");
}

describe("V2 custom Provider settings", () => {
  it("puts the keyboard in the manual model field when adding the first model from Connection", async () => {
    const user = userEvent.setup();
    renderSettings(createClient().client);
    await user.click(await screen.findByRole("button", { name: "添加供应商" }));
    await user.click(screen.getByRole("button", { name: "添加模型" }));
    await waitFor(() => expect(screen.getByRole("textbox", { name: "手动添加模型" })).toHaveFocus());
    await user.keyboard("family/model{Enter}");
    openTab("连接");
    expect(screen.getByLabelText("默认模型")).toHaveValue("family/model");
  });

  it("keeps keyboard focus above sticky actions and inside the top of the settings pane", async () => {
    const { container } = renderSettings(createClient().client);
    container.classList.add("v2-settings-scroll");
    await userEvent.click(await screen.findByRole("button", { name: "添加供应商" }));
    const actions = container.querySelector(".v2-provider-actions")!;
    openTab("模型列表");
    const models = screen.getByRole("textbox", { name: "模型列表" });
    const endpoint = screen.getByLabelText("请求地址");
    vi.spyOn(container, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 40, 380, 480));
    vi.spyOn(actions, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 400, 380, 120));
    vi.spyOn(models, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 370, 340, 100));
    vi.spyOn(endpoint, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 10, 340, 32));

    models.focus();
    expect(container.scrollTop).toBeGreaterThanOrEqual(70);
    const previous = container.scrollTop;
    openTab("连接");
    endpoint.focus();
    expect(container.scrollTop).toBeLessThanOrEqual(previous - 30);
  });

  it("keeps an unreadable key distinct from a missing key in the provider list and editor", async () => {
    const controls = createClient([provider()]);
    controls.providerCredentialStatuses.mockRejectedValue(new Error("status unavailable"));
    renderSettings(controls.client);
    await screen.findByText("无法读取 API Key 状态");
    const row = await screen.findByRole("button", { name: /Acme AI/u });
    expect(row).not.toHaveTextContent("无系统密钥");
    await userEvent.click(row);
    expect(screen.getByText("无法读取 API Key 状态")).toBeVisible();
    expect(screen.queryByText(/未存储|请先把 API Key 保存/u)).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "测试连接与模型" })).toBeDisabled();
    openTab("模型列表");
    await userEvent.click(screen.getByRole("button", { name: "获取模型列表" }));
    expect(controls.discoverProviderModels.mock.calls[0][0]).not.toHaveProperty("expected_definition_revision");
    await userEvent.click(screen.getByRole("button", { name: "删除供应商" }));
    expect(screen.getByRole("dialog", { name: "删除 Acme AI" })).toHaveTextContent("系统凭据（如有）");
  });

  it.each(["success", "failure"])("locks editing while an unchanged save refetch is pending: %s", async (outcome) => {
    const definition = provider();
    const controls = createClient([definition]);
    const user = userEvent.setup();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    let resolveRefetch!: (value: Awaited<ReturnType<APIClient["providerDefinitions"]>>) => void;
    let rejectRefetch!: (error: Error) => void;
    controls.providerDefinitions.mockImplementationOnce(() => new Promise((resolve, reject) => {
      resolveRefetch = resolve;
      rejectRefetch = reject;
    }));
    await user.click(screen.getByRole("button", { name: "保存" }));
    expect(controls.providerDefinitions).toHaveBeenCalledTimes(2);
    expect(screen.getByLabelText("显示名称")).toBeDisabled();
    expect(screen.getByLabelText("默认模型")).toBeDisabled();
    expect(screen.getByRole("tab", { name: "高级" })).toBeDisabled();
    await user.type(screen.getByLabelText("显示名称"), " later edit");
    expect(screen.getByLabelText("显示名称")).toHaveValue(definition.display_name);
    if (outcome === "success") {
      resolveRefetch({ version: "provider_definition_collection.v1", revision: 7, providers: [definition] });
      await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
      expect(screen.getByLabelText("显示名称")).toBeEnabled();
      expect(screen.getByLabelText("显示名称")).toHaveValue(definition.display_name);
    } else {
      rejectRefetch(new Error("Could not refresh provider"));
      expect(await screen.findByRole("alert")).toHaveTextContent("Could not refresh provider");
      expect(screen.getByLabelText("显示名称")).toBeEnabled();
      await user.type(screen.getByLabelText("显示名称"), " updated");
      expect(screen.getByLabelText("显示名称")).toHaveValue("Acme AI updated");
    }
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
  });

  it("keeps the editor open when an unchanged provider was deleted elsewhere", async () => {
    const controls = createClient([provider()]);
    const user = userEvent.setup();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    vi.mocked(controls.client.providerDefinitions).mockResolvedValueOnce({
      version: "provider_definition_collection.v1", revision: 8, providers: [],
    });
    await user.click(screen.getByRole("button", { name: "保存" }));
    expect(await screen.findByText("供应商配置已更改或删除，请重新打开后再保存。")).toBeVisible();
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
  });
  it("keeps a qualified exact provider/model usable after an unchanged Save, but invalidates a real edit", async () => {
    const definition = provider({ id: "official-deepseek", display_name: "DeepSeek", default_model: "deepseek-v4-flash",
      models: ["deepseek-v4-flash"], endpoint_url: "https://api.deepseek.com/chat/completions" });
    const controls = createClient([definition]);
    let currentRevision = definition.revision;
    let qualifiedRevision = 0;
    const upsert = controls.upsertProviderDefinition.getMockImplementation()!;
    const qualify = controls.qualifyModelHarness.getMockImplementation()!;
    const available = controls.availableModelRoutes.getMockImplementation()!;
    controls.upsertProviderDefinition.mockImplementation(async (...args) => {
      const result = await upsert(...args); currentRevision = result.definition.revision; return result;
    });
    controls.qualifyModelHarness.mockImplementation(async (...args) => {
      const result = await qualify(...args); qualifiedRevision = currentRevision; return result;
    });
    controls.availableModelRoutes.mockImplementation(async () => {
      const result = await available();
      return { ...result, routes: result.routes.map((route: { definition_revision: number }) => ({ ...route,
        harness_ready: route.definition_revision === qualifiedRevision, selectable: route.definition_revision === qualifiedRevision })) };
    });
    const user = userEvent.setup();
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const threadRouteKey = ["v2", "thread", "existing-thread", "model-route"];
    queryClient.setQueryData(threadRouteKey, { harness_ready: false });
    render(<QueryClientProvider client={queryClient}><V2ProviderSettings client={controls.client} /></QueryClientProvider>);
    await user.click(await screen.findByRole("button", { name: /official-deepseek/u }));
    await user.click(screen.getByRole("button", { name: "测试连接与模型" }));
    await user.click(within(screen.getByRole("dialog", { name: "测试连接与模型？" })).getByRole("button", { name: "开始验证" }));
    expect(await screen.findByRole("status", { name: "模型兼容性检查结果" })).toHaveTextContent("验证通过");
    await waitFor(() => expect(screen.getByRole("button", { name: "保存" })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: "保存" }));
    await screen.findByRole("button", { name: /official-deepseek/u });
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
    expect(controls.changeProviderCredential).not.toHaveBeenCalled();
    expect((await controls.client.availableModelRoutes()).routes[0]).toMatchObject({
      provider_id: "official-deepseek", model: "deepseek-v4-flash", definition_revision: definition.revision, selectable: true,
    });
    expect(controls.qualifyModelHarness).toHaveBeenCalledExactlyOnceWith({ version: "model_harness_qualification.v1",
      provider: "official-deepseek", model: "deepseek-v4-flash", confirm_qualification: true });
    expect(queryClient.getQueryState(threadRouteKey)?.isInvalidated).toBe(true);

    await user.click(screen.getByRole("button", { name: /official-deepseek/u }));
    fireEvent.change(screen.getByLabelText("显示名称"), { target: { value: "DeepSeek team" } });
    await user.click(screen.getByRole("button", { name: "保存" }));
    await screen.findByRole("button", { name: /official-deepseek/u });
    expect(controls.upsertProviderDefinition).toHaveBeenCalledOnce();
    expect((await controls.client.availableModelRoutes()).routes[0]).toMatchObject({ definition_revision: definition.revision + 1, selectable: false });
    expect(controls.qualifyModelHarness).toHaveBeenCalledOnce();
  });

  it("treats advanced JSON formatting and nested object key order as the same saved definition", async () => {
    const controls = createClient([provider({ advanced_config: {
      request_body: { temperature: 0, metadata: { tags: ["a", "b"], enabled: true } },
      request_headers: { Authorization: { $credential: "acme", template: "Bearer ${secret}" }, "X-Region": "west" },
    } })]);
    const user = userEvent.setup(); renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    openTab("高级");
    fireEvent.change(screen.getByRole("textbox", { name: "高级 JSON" }), { target: { value: JSON.stringify({
      request_headers: { "X-Region": "west", Authorization: { template: "Bearer ${secret}", $credential: "acme" } },
      request_body: { metadata: { enabled: true, tags: ["a", "b"] }, temperature: 0 },
    }, null, 4) } });
    openTab("连接");
    expect(screen.getByRole("button", { name: "测试连接与模型" })).toBeEnabled();
    await user.click(screen.getByRole("button", { name: "保存" }));
    await screen.findByRole("button", { name: /Acme AI/u });
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
    expect(controls.changeProviderCredential).not.toHaveBeenCalled();
  });

  it("still saves a replacement API key when provider definition fields are unchanged", async () => {
    const controls = createClient([provider()]);
    const user = userEvent.setup(); renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    fireEvent.change(screen.getByLabelText("API Key"), { target: { value: "replacement-test-key" } });
    openTab("高级");
    await user.click(screen.getByRole("checkbox", { name: /自动插入凭据引用/u }));
    await user.click(screen.getByRole("button", { name: "保存" }));
    await screen.findByRole("button", { name: /Acme AI/u });
    expect(controls.changeProviderCredential).toHaveBeenCalledExactlyOnceWith("acme", {
      version: "provider_credential.v1", action: "set", confirm: true, secret: "replacement-test-key",
    });
    expect(controls.upsertProviderDefinition).toHaveBeenCalledOnce();
    expect(controls.qualifyModelHarness).not.toHaveBeenCalled();
  });

  it("retains discovered models and transient credentials across settings tabs", async () => {
    const controls = createClient();
    controls.discoverProviderModels.mockResolvedValue({ models: [{ id: "gpt-6-astra" }], truncated: false });
    const user = userEvent.setup();
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2ProviderSettings client={controls.client} initialPreset={{ ...openAIPreset, models: ["gpt-6.1-sol"], defaultModel: "gpt-6.1-sol" }} />
    </QueryClientProvider>);
    await screen.findByLabelText("API Key");
    expect(screen.getByLabelText("请求地址")).toBeVisible();
    expect(screen.queryByRole("button", { name: "获取模型列表" })).not.toBeInTheDocument();
    expect(screen.queryByRole("spinbutton", { name: "gpt-6.1-sol 默认输出 token" })).not.toBeInTheDocument();
    expect(screen.getByLabelText("API Key")).toBeInTheDocument();
    expect(screen.getByLabelText("默认模型")).toHaveValue("gpt-6.1-sol");
    expect(screen.getByRole("button", { name: "保存" })).toBeInTheDocument();

    openTab("输出限制");
    expect(screen.getByRole("spinbutton", { name: "gpt-6.1-sol 默认输出 token" })).toHaveValue(16384);
    expect(screen.getByRole("spinbutton", { name: "gpt-6.1-sol 单次输出上限 token" })).toHaveValue(128000);
    openTab("连接");
    fireEvent.change(screen.getByLabelText("API Key"), { target: { value: "transient-quick-key" } });
    openTab("模型列表");
    await user.click(screen.getByRole("button", { name: "获取模型列表" }));
    await user.click(screen.getByRole("checkbox", { name: "选择模型 gpt-6-astra" }));
    await user.click(screen.getByRole("button", { name: "添加所选模型" }));
    openTab("连接");
    expect(screen.getByLabelText("默认模型")).toHaveValue("gpt-6.1-sol");
    openTab("输出限制");
    await user.click(screen.getByRole("checkbox", { name: "gpt-6-astra 自定义输出限制" }));
    openTab("模型列表");
    expect(screen.getByRole("checkbox", { name: "选择模型 gpt-6-astra" })).toBeChecked();
    openTab("输出限制");
    fireEvent.change(screen.getByRole("spinbutton", { name: "gpt-6-astra 单次输出上限 token" }), { target: { value: "64000" } });
    await user.click(screen.getByRole("button", { name: "保存" }));
    await waitFor(() => expect(controls.upsertProviderDefinition).toHaveBeenCalledTimes(1));
    expect(controls.upsertProviderDefinition.mock.calls[0][1].definition.advanced_config.model_context_windows).toEqual({
      "gpt-6-astra": { window_tokens: 272000, default_output_tokens: 16384, max_output_tokens: 64000 },
    });
    expect(controls.qualifyModelHarness).not.toHaveBeenCalled();
  });

  it("describes the inherited Gemini output policy with its own numbers", async () => {
    const controls = createClient();
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2ProviderSettings client={controls.client} initialPreset={{ ...openAIPreset, id: "official-google-gemini",
        endpointURL: "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions",
        transport: "openai_chat_completions", models: ["gemini-4-neon"], defaultModel: "gemini-4-neon" }} />
    </QueryClientProvider>);
    await screen.findByLabelText("API Key");
    openTab("输出限制");
    const policy = screen.getByRole("article", { name: "gemini-4-neon 输出策略" });
    for (const [field, value] of [["默认输出", 8192], ["单次输出上限", 65536], ["上下文窗口", 512000]] as const) {
      const input = within(policy).getByRole("spinbutton", { name: `gemini-4-neon ${field} token` });
      expect(input).toHaveValue(value);
      expect(input).toBeDisabled();
    }
  });

  it("invalidates cached qualification and route state after saving a changed output policy", async () => {
    const controls = createClient([provider()]);
    const user = userEvent.setup();
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const availabilityKey = ["models", "availability"];
    const routesKey = ["v2", "models", "available-routes"];
    const threadRouteKey = ["v2", "thread", "thread-1", "model-route"];
    for (const key of [availabilityKey, routesKey, threadRouteKey]) queryClient.setQueryData(key, { qualification: "old-revision" });
    render(<QueryClientProvider client={queryClient}><V2ProviderSettings client={controls.client} /></QueryClientProvider>);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    openTab("输出限制");
    await user.click(screen.getByRole("checkbox", { name: "acme-pro 自定义输出限制" }));
    await user.click(screen.getByRole("button", { name: "保存" }));
    await screen.findByRole("button", { name: /Acme AI/u });
    for (const key of [availabilityKey, routesKey, threadRouteKey]) expect(queryClient.getQueryState(key)?.isInvalidated).toBe(true);
    expect(controls.qualifyModelHarness).not.toHaveBeenCalled();
  });

  it("aborts an outstanding discovery when the settings component unmounts", async () => {
    const controls = createClient([provider()]);
    controls.discoverProviderModels.mockImplementation(() => new Promise(() => {}));
    const user = userEvent.setup();
    const view = renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    openTab("模型列表");
    await user.click(screen.getByRole("button", { name: "获取模型列表" }));
    const signal = controls.discoverProviderModels.mock.calls[0][1] as AbortSignal;
    view.unmount();
    expect(signal.aborted).toBe(true);
  });

  it("blocks an invalid numeric policy on submit and lets the user correct the same form", async () => {
    const controls = createClient([provider()]);
    const user = userEvent.setup();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    openTab("输出限制");
    await user.click(screen.getByRole("checkbox", { name: "acme-pro 自定义输出限制" }));
    fireEvent.change(screen.getByRole("spinbutton", { name: "acme-pro 单次输出上限 token" }), { target: { value: "31744" } });
    await user.click(screen.getByRole("button", { name: "保存" }));
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
    expect(screen.getAllByRole("alert").some((node) => node.textContent?.includes("1024 token"))).toBe(true);
    expect(screen.getByRole("spinbutton", { name: "acme-pro 单次输出上限 token" })).toBeEnabled();
    fireEvent.change(screen.getByRole("spinbutton", { name: "acme-pro 单次输出上限 token" }), { target: { value: "31743" } });
    await user.click(screen.getByRole("button", { name: "保存" }));
    await waitFor(() => expect(controls.upsertProviderDefinition).toHaveBeenCalledTimes(1));
  });

  it("discovers using an existing credential revision and merges selected models without changing saved model options", async () => {
    const advanced = { model_capabilities: { "acme-pro": { vision: "supported" } },
      model_context_windows: { "acme-pro": { window_tokens: 100000, default_output_tokens: 8000, max_output_tokens: 32000 } },
      extension: { keep: true } };
    const controls = createClient([provider({ advanced_config: advanced })]);
    controls.discoverProviderModels.mockResolvedValue({ version: "provider_model_discovery.v1", source: "provider_api",
      models: [{ id: "acme-pro", input_token_limit: 16384, reasoning_unsupported: true },
        { id: "acme-new", input_token_limit: 200000, output_token_limit: 64000, reasoning_efforts: ["low", "high"] }], truncated: true });
    const user = userEvent.setup();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    openTab("模型列表");
    await user.click(screen.getByRole("button", { name: "获取模型列表" }));
    expect(controls.discoverProviderModels).toHaveBeenCalledWith({ version: "provider_model_discovery.v1", provider_id: "acme",
      endpoint_url: "https://api.acme.example/v1/chat/completions", transport: "openai_chat_completions",
      advanced_config: advanced, confirm_discovery: true, expected_definition_revision: 4 }, expect.any(AbortSignal));
    expect(screen.getByText(/结果不完整/u)).toBeInTheDocument();
    expect(screen.getByText(/输入 200,000 token · 输出 64,000 token/u)).toBeInTheDocument();
    expect(screen.getByText("推理强度 low · high")).toBeInTheDocument();
    expect(screen.getByText("不支持推理强度")).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "模型列表" })).toHaveValue("acme-pro");
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
    expect(controls.qualifyModelHarness).not.toHaveBeenCalled();
    await user.click(screen.getByRole("checkbox", { name: "选择模型 acme-new" }));
    await user.click(screen.getByRole("button", { name: "添加所选模型" }));
    expect(screen.getByRole("textbox", { name: "模型列表" })).toHaveValue("acme-pro\nacme-new");
    openTab("输出限制");
    expect(screen.getByText("供应商返回的上限")).toBeInTheDocument();
    expect(screen.getByText(/上下文窗口最多为 16,384 token/u)).toBeInTheDocument();
    expect(screen.getByRole("spinbutton", { name: "acme-new 单次输出上限 token" })).toHaveValue(64000);
    expect(screen.getByRole("spinbutton", { name: "acme-new 上下文窗口 token" })).toHaveValue(200000);
    expect(screen.getByRole("checkbox", { name: "acme-new 自定义输出限制" })).not.toBeChecked();
    openTab("连接");
    expect(screen.getByLabelText("默认模型")).toHaveValue("acme-pro");
    openTab("高级");
    const updated = { ...advanced, model_catalog_limits: {
      endpoint_url: "https://api.acme.example/v1/chat/completions", transport: "openai_chat_completions",
      models: [{ id: "acme-pro", input_token_limit: 16384, reasoning_efforts: [] },
        { id: "acme-new", input_token_limit: 200000, output_token_limit: 64000, reasoning_efforts: ["low", "high"] }],
    } };
    expect(JSON.parse((screen.getByRole("textbox", { name: "高级 JSON" }) as HTMLTextAreaElement).value)).toEqual(updated);
    await user.click(screen.getByRole("button", { name: "保存" }));
    await waitFor(() => expect(controls.upsertProviderDefinition).toHaveBeenCalledTimes(1));
    expect(controls.upsertProviderDefinition.mock.calls[0][1].definition).toMatchObject({ models: ["acme-pro", "acme-new"], default_model: "acme-pro", advanced_config: updated });
    expect(controls.changeProviderCredential).not.toHaveBeenCalled();
    expect(controls.qualifyModelHarness).not.toHaveBeenCalled();
  });

  it("refreshes configured wire models on discovery without overwriting custom limits or saving automatically", async () => {
    const advanced = { model_mapping: { "acme-pro": "wire" }, model_context_windows: {
      wire: { window_tokens: 100000, default_output_tokens: 8000, max_output_tokens: 32000 },
    } };
    const controls = createClient([provider({ advanced_config: advanced })]);
    controls.discoverProviderModels.mockResolvedValue({ models: [
      { id: "wire", output_token_limit: 1024 }, { id: "other", output_token_limit: 512 },
    ], truncated: false });
    const user = userEvent.setup();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    openTab("模型列表");
    await user.click(screen.getByRole("button", { name: "获取模型列表" }));
    openTab("输出限制");
    expect(screen.getByText(/供应商将单次输出限制在 1,024 token/u)).toBeInTheDocument();
    expect(screen.getByRole("spinbutton", { name: "wire 单次输出上限 token" })).toHaveValue(32000);
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
    await user.click(screen.getByRole("checkbox", { name: "wire 自定义输出限制" }));
    expect(screen.getByRole("spinbutton", { name: "wire 单次输出上限 token" })).toHaveValue(1024);
    openTab("连接");
    fireEvent.change(screen.getByLabelText("请求地址"), { target: { value: "https://other.example/v1" } });
    openTab("输出限制");
    expect(screen.getByRole("spinbutton", { name: "wire 单次输出上限 token" })).toHaveValue(4096);
    expect(controls.discoverProviderModels).toHaveBeenCalledTimes(1);
  });

  it.each(["请求地址", "API Key", "协议", "高级 JSON"])("aborts model discovery and discards a stale response when %s changes", async (field) => {
    const controls = createClient([provider()]);
    let resolve!: (value: unknown) => void;
    controls.discoverProviderModels.mockImplementation(() => new Promise((done) => { resolve = done; }));
    const user = userEvent.setup();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    openTab("模型列表");
    await user.click(screen.getByRole("button", { name: "获取模型列表" }));
    const signal = controls.discoverProviderModels.mock.calls[0][1] as AbortSignal;
    if (field === "高级 JSON") openTab("高级");
    else openTab("连接");
    fireEvent.change(field === "高级 JSON" ? screen.getByRole("textbox", { name: field }) : screen.getByLabelText(field), { target: { value: ({ "请求地址": "https://new.example/v1", "API Key": "new-transient-key", "协议": "openai_responses", "高级 JSON": '{"extension":true}' })[field] } });
    expect(signal.aborted).toBe(true);
    resolve({ version: "provider_model_discovery.v1", source: "provider_api", models: [{ id: "stale-model" }], truncated: false });
    openTab("模型列表");
    await waitFor(() => expect(screen.getByRole("button", { name: "获取模型列表" })).toBeEnabled());
    expect(screen.queryByRole("checkbox", { name: "选择模型 stale-model" })).not.toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "模型列表" })).toHaveValue("acme-pro");
  });

  it("aborts discovery on close and rejects late results after opening a different provider", async () => {
    const controls = createClient([provider(), provider({ id: "other", display_name: "Other AI", models: ["other-model"], default_model: "other-model" })]);
    let resolve!: (value: unknown) => void;
    controls.discoverProviderModels.mockImplementation(() => new Promise((done) => { resolve = done; }));
    const user = userEvent.setup();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    openTab("模型列表");
    await user.click(screen.getByRole("button", { name: "获取模型列表" }));
    const signal = controls.discoverProviderModels.mock.calls[0][1] as AbortSignal;
    await user.click(screen.getByRole("button", { name: "取消" }));
    expect(signal.aborted).toBe(true);
    await user.click(screen.getByRole("button", { name: /Other AI/u }));
    openTab("模型列表");
    resolve({ models: [{ id: "stale-model" }], truncated: false });
    await waitFor(() => expect(screen.getByRole("textbox", { name: "模型列表" })).toHaveValue("other-model"));
    expect(screen.queryByRole("checkbox", { name: "选择模型 stale-model" })).not.toBeInTheDocument();
  });

  it("keeps discovery bound to the saved provider after a failed background credential refresh", async () => {
    const saved = provider();
    const controls = createClient([saved]);
    const user = userEvent.setup();
    const { queryClient } = renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI.*密钥已存储/u }));
    controls.providerCredentialStatuses.mockRejectedValueOnce(new Error("refresh failed"));
    await queryClient.invalidateQueries({ queryKey: ["v2", "provider-credentials"] });
    expect(await screen.findByText("无法读取 API Key 状态")).toBeVisible();
    expect(screen.queryByText("已存储")).not.toBeInTheDocument();

    openTab("模型列表");
    const discover = screen.getByRole("button", { name: "获取模型列表" });
    await user.click(discover);
    expect(controls.discoverProviderModels).toHaveBeenCalledWith({
      version: "provider_model_discovery.v1", provider_id: saved.id, transport: saved.transport,
      endpoint_url: saved.endpoint_url, advanced_config: {}, confirm_discovery: true,
      expected_definition_revision: saved.revision,
    }, expect.any(AbortSignal));

    openTab("连接");
    fireEvent.change(screen.getByLabelText("协议"), { target: { value: "openai_responses" } });
    openTab("模型列表");
    await user.click(discover);
    expect(controls.discoverProviderModels).toHaveBeenCalledTimes(1);
    openTab("连接");
    fireEvent.change(screen.getByLabelText("协议"), { target: { value: saved.transport } });
    fireEvent.change(screen.getByLabelText("请求地址"), { target: { value: "https://new.example/v1" } });
    openTab("模型列表");
    await user.click(discover);
    expect(controls.discoverProviderModels).toHaveBeenCalledTimes(1);
    openTab("连接");
    fireEvent.change(screen.getByLabelText("API Key"), { target: { value: "temporary-api-key" } });
    openTab("模型列表");
    await user.click(discover);
    const request = controls.discoverProviderModels.mock.calls[1][0];
    expect(request.secret).toBe("temporary-api-key");
    expect(request).not.toHaveProperty("expected_definition_revision");
  });

  it("ignores cached credentials when the connection no longer supports credential access", async () => {
    const controls = createClient([provider()]);
    Object.assign(controls.client, { hasProviderCredentials: false });
    const { queryClient } = renderSettings(controls.client);
    queryClient.setQueryData(["v2", "provider-credentials"], {
      items: [{ provider: "acme", configured: true, store_available: true }],
    });
    await userEvent.click(await screen.findByRole("button", { name: /Acme AI/u }));
    openTab("模型列表");
    await userEvent.click(screen.getByRole("button", { name: "获取模型列表" }));
    expect(controls.providerCredentialStatuses).not.toHaveBeenCalled();
    expect(controls.discoverProviderModels.mock.calls[0][0]).not.toHaveProperty("expected_definition_revision");
  });

  it("never discovers a changed endpoint using its old stored credential", async () => {
    const controls = createClient([provider()]);
    const user = userEvent.setup();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    fireEvent.change(screen.getByLabelText("请求地址"), { target: { value: "https://new.example/v1" } });
    openTab("模型列表");
    await user.click(screen.getByRole("button", { name: "获取模型列表" }));
    expect(controls.discoverProviderModels).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent("请求地址或协议已变更");
    openTab("连接");
    fireEvent.change(screen.getByLabelText("API Key"), { target: { value: "new-key-for-new-endpoint" } });
    openTab("模型列表");
    await user.click(screen.getByRole("button", { name: "获取模型列表" }));
    expect(controls.discoverProviderModels.mock.calls[0][0]).toMatchObject({ secret: "new-key-for-new-endpoint", endpoint_url: "https://new.example/v1" });
    expect(controls.discoverProviderModels.mock.calls[0][0]).not.toHaveProperty("expected_definition_revision");
    expect(controls.changeProviderCredential).not.toHaveBeenCalled();
    openTab("连接");
    expect(screen.getByLabelText("API Key")).toHaveValue("new-key-for-new-endpoint");
  });

  it("keeps failed-discovery drafts intact and supports explicit manual additions and Enter", async () => {
    const controls = createClient([provider()]);
    controls.discoverProviderModels.mockRejectedValue(new Error("服务暂时无法访问"));
    const user = userEvent.setup();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    openTab("模型列表");
    await user.click(screen.getByRole("button", { name: "获取模型列表" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("服务暂时无法访问");
    expect(screen.getByRole("textbox", { name: "模型列表" })).toHaveValue("acme-pro");
    fireEvent.change(screen.getByLabelText("手动添加模型"), { target: { value: "acme-new" } });
    await user.click(screen.getByRole("button", { name: "添加模型" }));
    fireEvent.change(screen.getByLabelText("手动添加模型"), { target: { value: "acme-pro, acme-next" } });
    fireEvent.keyDown(screen.getByLabelText("手动添加模型"), { key: "Enter" });
    expect(screen.getByRole("textbox", { name: "模型列表" })).toHaveValue("acme-pro\nacme-new\nacme-next");
    expect(screen.getByLabelText("手动添加模型")).toHaveValue("");
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
  });

  it("waits for an IME candidate before Enter merges a manually added model", async () => {
    const controls = createClient([provider()]);
    const user = userEvent.setup();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    openTab("模型列表");
    const manual = screen.getByLabelText("手动添加模型");
    fireEvent.change(manual, { target: { value: "acme-new" } });
    fireEvent.keyDown(manual, { key: "Enter", isComposing: true });
    fireEvent.keyDown(manual, { key: "Enter", keyCode: 229 });
    expect(manual).toHaveValue("acme-new");
    expect(screen.getByRole("textbox", { name: "模型列表" })).toHaveValue("acme-pro");
    fireEvent.keyDown(manual, { key: "Enter" });
    expect(screen.getByRole("textbox", { name: "模型列表" })).toHaveValue("acme-pro\nacme-new");
    expect(manual).toHaveValue("");
  });

  // The over-limit fixture renders all 128 model policies plus image selectors;
  // it runs close to the 5s default on a loaded CI worker, so give it headroom
  // instead of racing the global timeout.
  it("refuses an over-limit model merge without silently truncating the draft or selection", { timeout: 15000 }, async () => {
    const models = Array.from({ length: 128 }, (_, index) => `model-${index}`);
    const controls = createClient([provider({ models, default_model: models[0] })]);
    controls.discoverProviderModels.mockResolvedValue({ models: [{ id: "one-too-many" }], truncated: false });
    const user = userEvent.setup();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    openTab("模型列表");
    await user.click(screen.getByRole("button", { name: "获取模型列表" }));
    await user.click(screen.getByRole("checkbox", { name: "选择模型 one-too-many" }));
    await user.click(screen.getByRole("button", { name: "添加所选模型" }));
    expect(screen.getByRole("alert")).toHaveTextContent("129 个模型，超过 128 个上限");
    expect(screen.getByRole("textbox", { name: "模型列表" })).toHaveValue(models.join("\n"));
    expect(screen.getByRole("checkbox", { name: "选择模型 one-too-many" })).toBeChecked();
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
  });

  it("edits one shared wire-model policy, saves it, and can restore inheritance without removing extensions", async () => {
    const advanced = { model_mapping: { "acme-pro": "wire-model", "acme-alias": "wire-model" },
      model_capabilities: { "acme-pro": { vision: "supported" } }, extension: { keep: true } };
    const controls = createClient([provider({ models: ["acme-pro", "acme-alias"], advanced_config: advanced })]);
    const user = userEvent.setup();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    openTab("输出限制");
    expect(screen.getAllByRole("article", { name: "wire-model 输出策略" })).toHaveLength(1);
    expect(screen.getByRole("spinbutton", { name: "wire-model 单次输出上限 token" })).toHaveValue(4096);
    expect(screen.getByText(/供应商上限未知/u)).toBeInTheDocument();
    await user.click(screen.getByRole("checkbox", { name: "wire-model 自定义输出限制" }));
    fireEvent.change(screen.getByRole("spinbutton", { name: "wire-model 默认输出 token" }), { target: { value: "8000" } });
    fireEvent.change(screen.getByRole("spinbutton", { name: "wire-model 单次输出上限 token" }), { target: { value: "16000" } });
    expect(screen.getByText("自定义")).toBeInTheDocument();
    openTab("高级");
    expect(JSON.parse((screen.getByRole("textbox", { name: "高级 JSON" }) as HTMLTextAreaElement).value)).toEqual({ ...advanced,
      model_context_windows: { "wire-model": { window_tokens: 32768, default_output_tokens: 8000, max_output_tokens: 16000 } } });
    openTab("输出限制");
    await user.click(screen.getByRole("checkbox", { name: "wire-model 自定义输出限制" }));
    openTab("高级");
    expect(JSON.parse((screen.getByRole("textbox", { name: "高级 JSON" }) as HTMLTextAreaElement).value)).toEqual(advanced);
    openTab("输出限制");
    await user.click(screen.getByRole("checkbox", { name: "wire-model 自定义输出限制" }));
    fireEvent.change(screen.getByRole("spinbutton", { name: "wire-model 单次输出上限 token" }), { target: { value: "24000" } });
    await user.click(screen.getByRole("button", { name: "保存" }));
    await waitFor(() => expect(controls.upsertProviderDefinition).toHaveBeenCalledTimes(1));
    expect(controls.upsertProviderDefinition.mock.calls[0][1].definition.advanced_config).toEqual({ ...advanced,
      model_context_windows: { "wire-model": { window_tokens: 32768, default_output_tokens: 1024, max_output_tokens: 24000 } } });
  });

  it("keeps malformed handwritten model policy intact and blocks lossy form changes", async () => {
    const advanced = { model_context_windows: { "acme-pro": { window_tokens: 32768, default_output_tokens: 1024, max_output_tokens: 4096, future: true } } };
    const controls = createClient([provider({ advanced_config: advanced })]);
    const user = userEvent.setup();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    openTab("输出限制");
    expect(screen.getByRole("checkbox", { name: "acme-pro 自定义输出限制" })).toBeDisabled();
    expect(screen.getByRole("spinbutton", { name: "acme-pro 默认输出 token" })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: "保存" }));
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
    openTab("高级");
    expect(JSON.parse((screen.getByRole("textbox", { name: "高级 JSON" }) as HTMLTextAreaElement).value)).toEqual(advanced);
  });

  it("keeps image empty and invalid-JSON states inside the same padded field grid", async () => {
    const controls = createClient();
    const user = userEvent.setup();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: "添加供应商" }));
    openTab("搜索与图片");
    const section = screen.getByRole("region", { name: "图片输入" });
    const empty = within(section).getByText("先填写模型列表。");
    expect(empty.parentElement).toHaveClass("v2-provider-grid");
    expect(empty).toHaveClass("v2-provider-field-help", "is-wide");
    openTab("高级");
    fireEvent.change(screen.getByRole("textbox", { name: "高级 JSON" }), { target: { value: "{" } });
    openTab("搜索与图片");
    expect(within(section).getByText("请先在“高级”中修正 JSON。").parentElement).toBe(empty.parentElement);
  });

  it.each(["remove", "rename"])("keeps image declarations aligned when models %s without transferring vision support", async (action) => {
    const controls = createClient([provider({ models: ["acme-pro", "acme-image"],
      advanced_config: { custom_extension: { keep: "unchanged" }, model_capabilities: {
        "acme-pro": { vision: "unknown" }, "acme-image": { vision: "supported" },
      } } })]);
    const user = userEvent.setup();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    openTab("模型列表");
    fireEvent.change(screen.getByRole("textbox", { name: "模型列表" }), { target: { value: action === "remove" ? "acme-pro" : "acme-pro\nacme-renamed" } });
    openTab("搜索与图片");
    if (action === "rename") expect(screen.getByRole("combobox", { name: "acme-renamed 图片输入" })).toHaveValue("unknown");
    const expected = { custom_extension: { keep: "unchanged" }, model_capabilities: { "acme-pro": { vision: "unknown" } } };
    openTab("高级");
    expect(JSON.parse((screen.getByRole("textbox", { name: "高级 JSON" }) as HTMLTextAreaElement).value)).toEqual(expected);
    await user.click(screen.getByRole("button", { name: "保存" }));
    await waitFor(() => expect(controls.upsertProviderDefinition).toHaveBeenCalledTimes(1));
    expect(controls.upsertProviderDefinition.mock.calls[0][1].definition.advanced_config).toEqual(expected);
    expect(controls.changeProviderCredential).not.toHaveBeenCalled();
  });
  it.each([
    { model_capabilities: "handwritten-invalid" },
    { model_capabilities: { "acme-pro": { vision: "supported", future_detail: "do not discard" } } },
  ])("preserves invalid handwritten image configuration through model edits and blocks lossy controls", async (advancedConfig) => {
    const controls = createClient([provider({ advanced_config: advancedConfig })]);
    const user = userEvent.setup();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    openTab("高级");
    const original = (screen.getByRole("textbox", { name: "高级 JSON" }) as HTMLTextAreaElement).value;
    openTab("搜索与图片");
    expect(screen.getByRole("combobox", { name: "acme-pro 图片输入" })).toBeDisabled();
    openTab("模型列表");
    fireEvent.change(screen.getByRole("textbox", { name: "模型列表" }), { target: { value: "acme-renamed" } });
    openTab("连接");
    await user.selectOptions(screen.getByLabelText("默认模型"), "acme-renamed");
    openTab("高级");
    expect(screen.getByRole("textbox", { name: "高级 JSON" })).toHaveValue(original);
    openTab("搜索与图片");
    expect(screen.getByRole("combobox", { name: "acme-renamed 图片输入" })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: "保存" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("原内容已保留");
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
    expect(controls.changeProviderCredential).not.toHaveBeenCalled();
  });

  it("accepts HTTPS and literal loopback HTTP model endpoints without URL normalization aliases", () => {
    for (const endpoint of ["https://api.example.com/v1/chat/completions",
      "http://127.0.0.1:18867/v1/chat/completions", "http://127.2.3.4:80/v1",
      "http://localhost:18867/v1", "http://LOCALHOST/v1", "http://[::1]:18867/v1",
      "http://[0:0:0:0:0:0:0:1]/v1", "http://[::ffff:127.0.0.1]:18867/v1"]) {
      expect(validProviderEndpointURL(endpoint), endpoint).toBe(true);
    }
    for (const endpoint of ["http://api.example.com/v1", "http://192.168.1.2/v1", "http://10.0.0.1/v1",
      "http://127.0.0.1.example.com/v1", "http://localhost.example.com/v1", "http://localhost./v1",
      "http://127.1/v1", "http://2130706433/v1", "http://0x7f000001/v1", "http://127.00.0.1/v1",
      "http://%6cocalhost/v1", "http://%31%32%37.0.0.1/v1", "http://127.0.0.1@evil.example/v1",
      "http://evil.example@localhost/v1", "http://127.0.0.1\\@evil.example/v1", "http://[::2]/v1",
      "http://[::ffff:192.168.1.2]/v1", "https://user:pass@api.example.com/v1", "https://@api.example.com/v1",
      "https://api.example.com/v1?key=secret", "http://localhost/v1#fragment", "http://localhost:/v1",
      "http://local\nhost/v1", "http:localhost/v1", "ftp://localhost/v1"]) {
      expect(validProviderEndpointURL(endpoint), endpoint).toBe(false);
    }
  });

  it("saves an exact local HTTP endpoint while keeping website links HTTPS-only", async () => {
    const controls = createClient();
    const user = userEvent.setup();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: "添加供应商" }));
    await fillRequiredProvider(user);
    const endpoint = "http://127.0.0.1:18867/v1/chat/completions";
    fireEvent.change(screen.getByLabelText("请求地址"), { target: { value: endpoint } });
    openTab("高级");
    fireEvent.change(screen.getByLabelText("官网链接"), { target: { value: "http://localhost/" } });
    await user.click(screen.getByRole("button", { name: "保存" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("官网链接必须是 HTTPS URL");
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText("官网链接"), { target: { value: "" } });
    await user.click(screen.getByRole("button", { name: "保存" }));
    await waitFor(() => expect(controls.upsertProviderDefinition).toHaveBeenCalledTimes(1));
    expect(controls.upsertProviderDefinition.mock.calls[0][1].definition.endpoint_url).toBe(endpoint);
    expect(controls.changeProviderCredential).not.toHaveBeenCalled();
  });

  it("diagnoses and qualifies a saved keyless local model without writing a credential", async () => {
    const controls = createClient([provider({ endpoint_url: "http://127.0.0.1:18867/v1/chat/completions",
      advanced_config: { operator_notes: { $credential: "unused-extension-data" } } })]);
    controls.providerCredentialStatuses.mockResolvedValue({ protocol_version: "provider_credential.v1", items: [] });
    const user = userEvent.setup();
    renderSettings(controls.client);
    const row = await screen.findByRole("button", { name: /Acme AI/u });
    expect(within(row).getByText("本机 · 可不填密钥")).toBeInTheDocument();
    await user.click(row);
    expect(screen.getByText(/本机模型未引用凭据，可留空并进行连接验证/u)).toBeInTheDocument();
    openTab("模型列表");
    await user.click(screen.getByRole("button", { name: "获取模型列表" }));
    expect(controls.discoverProviderModels.mock.calls[0][0]).not.toHaveProperty("expected_definition_revision");
    openTab("连接");
    const verify = screen.getByRole("button", { name: "测试连接与模型" });
    expect(verify).toBeEnabled();
    await user.click(verify);
    const dialog = screen.getByRole("dialog", { name: "测试连接与模型？" });
    await user.click(within(dialog).getByRole("button", { name: "开始验证" }));
    await waitFor(() => expect(controls.qualifyModelHarness).toHaveBeenCalledTimes(1));
    expect(controls.diagnoseProvider).toHaveBeenCalledTimes(1);
    expect(controls.changeProviderCredential).not.toHaveBeenCalled();
  });

  it.each([
    { endpoint_url: "https://api.example.com/v1", advanced_config: {} },
    { endpoint_url: "http://localhost:18867/v1", advanced_config: {
      request_headers: { Authorization: { $credential: "acme", template: "Bearer ${secret}" } },
    } },
    { endpoint_url: "http://[::1]:18867/v1", advanced_config: {
      request_body: { nested: [{ $credential: "acme" }] },
    } },
  ])("requires missing credentials for remote or credential-referencing models ($endpoint_url)", async (overrides) => {
    const controls = createClient([provider(overrides)]);
    controls.providerCredentialStatuses.mockResolvedValue({ protocol_version: "provider_credential.v1", items: [] });
    const user = userEvent.setup();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    expect(screen.getByRole("button", { name: "测试连接与模型" })).toBeDisabled();
    expect(screen.getByText("请先保存 API Key。")).toBeInTheDocument();
    expect(controls.diagnoseProvider).not.toHaveBeenCalled();
    expect(controls.qualifyModelHarness).not.toHaveBeenCalled();
  });

  it("opens a new preset only after definitions load and does not overwrite operator edits", async () => {
    const user = userEvent.setup();
    const controls = createClient();
    const onExit = vi.fn();
    const queryClient = new QueryClient({ defaultOptions: {
      queries: { retry: false }, mutations: { retry: false },
    } });
    const view = render(<QueryClientProvider client={queryClient}>
      <V2ProviderSettings client={controls.client} initialPreset={openAIPreset} onExit={onExit} />
    </QueryClientProvider>);

    expect(screen.getByRole("heading", { name: "连接 OpenAI" })).toBeInTheDocument();
    await screen.findByLabelText("API Key");
    expect(screen.getByLabelText("供应商 ID")).toBeVisible();
    expect(screen.getByLabelText("API Key")).toBeEnabled();

    expect(screen.getByLabelText("供应商 ID")).toHaveValue("official-openai");
    expect(screen.getByLabelText("请求地址")).toHaveValue("https://api.openai.com/v1/responses");
    expect(screen.getByLabelText("协议")).toHaveValue("openai_responses");
    expect(screen.getByLabelText("默认模型")).toHaveValue("gpt-5");
    openTab("高级");
    expect(screen.getByRole("textbox", { name: "高级 JSON" })).toHaveValue(
      JSON.stringify({ request_body: { store: false } }, null, 2),
    );

    openTab("连接");
    await user.clear(screen.getByLabelText("显示名称"));
    await user.type(screen.getByLabelText("显示名称"), "我的 OpenAI");
    await user.click(screen.getByRole("tab", { name: "高级" }));
    await user.click(screen.getByRole("tab", { name: "连接" }));
    expect(screen.getByLabelText("显示名称")).toHaveValue("我的 OpenAI");
    const changedPreset = { ...openAIPreset, displayName: "不应覆盖用户输入" };
    view.rerender(<QueryClientProvider client={queryClient}>
      <V2ProviderSettings client={controls.client} initialPreset={changedPreset} onExit={onExit} />
    </QueryClientProvider>);
    expect(screen.getByLabelText("显示名称")).toHaveValue("我的 OpenAI");

    await user.click(screen.getByRole("button", { name: "取消" }));
    expect(onExit).toHaveBeenCalledTimes(1);
  });

  it("edits the stored definition instead of replacing it with a same-ID preset", async () => {
    const user = userEvent.setup();
    const existing = provider({
      id: "official-openai",
      display_name: "团队 OpenAI",
      endpoint_url: "https://gateway.example/v1/responses",
      transport: "openai_responses",
      default_model: "team-model",
      models: ["team-model"],
    });
    const controls = createClient([existing]);
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: {
      queries: { retry: false }, mutations: { retry: false },
    } })}>
      <V2ProviderSettings client={controls.client} initialPreset={openAIPreset} />
    </QueryClientProvider>);

    expect(await screen.findByRole("heading", { name: "编辑 团队 OpenAI" })).toBeInTheDocument();

    expect(screen.getByLabelText("供应商 ID")).toBeDisabled();
    expect(screen.getByLabelText("显示名称")).toHaveValue("团队 OpenAI");
    expect(screen.getByLabelText("请求地址")).toHaveValue("https://gateway.example/v1/responses");
    expect(screen.getByLabelText("默认模型")).toHaveValue("team-model");
    await user.click(screen.getByRole("button", { name: "返回供应商列表" }));
    expect(await screen.findByRole("button", { name: /团队 OpenAI/u })).toBeInTheDocument();
  });

  it("keeps a preset API key in the OS credential path and exits only after a successful save", async () => {
    const user = userEvent.setup();
    const controls = createClient();
    const onExit = vi.fn();
    const onSaved = vi.fn();
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: {
      queries: { retry: false }, mutations: { retry: false },
    } })}>
      <V2ProviderSettings client={controls.client} initialPreset={openAIPreset}
        onExit={onExit} onSaved={onSaved} />
    </QueryClientProvider>);

    await screen.findByLabelText("API Key");
    await user.type(screen.getByLabelText("API Key"), "preset-one-time-key-123456");
    await user.click(screen.getByRole("button", { name: "保存" }));

    await waitFor(() => expect(controls.changeProviderCredential).toHaveBeenCalledWith(
      "official-openai", {
        version: "provider_credential.v1", action: "set", confirm: true,
        secret: "preset-one-time-key-123456",
      },
    ));
    await waitFor(() => expect(onSaved).toHaveBeenCalledTimes(1));
    expect(onExit).toHaveBeenCalledWith("official-openai");
    expect(onSaved.mock.calls[0][0].advanced_config).toEqual({
      request_body: { store: false },
      request_headers: {
        Authorization: { $credential: "official-openai", template: "Bearer ${secret}" },
      },
    });
    expect(JSON.stringify(controls.upsertProviderDefinition.mock.calls[0][1].definition))
      .not.toContain("preset-one-time-key-123456");
    expect(onExit).toHaveBeenCalledTimes(1);
  });

  it("saves and qualifies a first Provider once before returning its exact model to the draft", async () => {
    const user = userEvent.setup();
    const controls = createClient();
    const onReady = vi.fn();
    render(<StrictMode><QueryClientProvider client={new QueryClient({ defaultOptions: {
      queries: { retry: false }, mutations: { retry: false },
    } })}>
      <V2ProviderSettings client={controls.client} initialPreset={openAIPreset}
        prepareForDraft onReady={onReady} />
    </QueryClientProvider></StrictMode>);

    await screen.findByLabelText("API Key");
    expect(screen.getByLabelText("请求地址")).toBeVisible();
    expect(screen.queryByRole("textbox", { name: "高级 JSON" })).not.toBeInTheDocument();
    await user.selectOptions(screen.getByLabelText("默认模型"), "gpt-5-mini");
    await user.type(screen.getByLabelText("API Key"), "first-model-key-123456");
    await user.click(screen.getByRole("button", { name: "保存并检查" }));

    await waitFor(() => expect(onReady).toHaveBeenCalledWith(expect.objectContaining({
      id: "official-openai", default_model: "gpt-5-mini",
    })));
    expect(controls.upsertProviderDefinition).toHaveBeenCalledTimes(1);
    expect(controls.changeProviderCredential).toHaveBeenCalledTimes(1);
    expect(controls.diagnoseProvider).not.toHaveBeenCalled();
    expect(controls.qualifyModelHarness).toHaveBeenCalledTimes(1);
    expect(controls.qualifyModelHarness).toHaveBeenCalledWith({
      version: "model_harness_qualification.v1", provider: "official-openai",
      model: "gpt-5-mini", confirm_qualification: true,
    });
    expect(controls.availableModelRoutes).toHaveBeenCalledTimes(1);
  });

  it("returns to the connection tab when a hidden endpoint is invalid", async () => {
    const user = userEvent.setup();
    const controls = createClient();
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2ProviderSettings client={controls.client} initialPreset={openAIPreset} prepareForDraft />
    </QueryClientProvider>);
    await screen.findByLabelText("API Key");
    fireEvent.change(screen.getByLabelText("请求地址"), { target: { value: "http://remote.example/v1" } });
    await user.click(screen.getByRole("tab", { name: "高级" }));
    await user.click(screen.getByRole("button", { name: "保存并检查" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("请求地址必须使用 HTTPS");
    expect(screen.getByLabelText("请求地址")).toBeVisible();
    expect(screen.getByLabelText("请求地址")).toHaveValue("http://remote.example/v1");
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
    expect(controls.qualifyModelHarness).not.toHaveBeenCalled();
  });

  it("completes the first Provider check under the desktop StrictMode root", async () => {
    const user = userEvent.setup();
    const controls = createClient();
    const onReady = vi.fn();
    render(<StrictMode><QueryClientProvider client={new QueryClient({ defaultOptions: {
      queries: { retry: false }, mutations: { retry: false },
    } })}>
      <V2ProviderSettings client={controls.client} initialPreset={openAIPreset}
        prepareForDraft onReady={onReady} />
    </QueryClientProvider></StrictMode>);

    await screen.findByLabelText("API Key");
    await user.type(screen.getByLabelText("API Key"), "first-model-key-123456");
    await user.click(screen.getByRole("button", { name: "保存并检查" }));
    await waitFor(() => expect(onReady).toHaveBeenCalledTimes(1));
    expect(controls.qualifyModelHarness).toHaveBeenCalledTimes(1);
  });

  it("retries only the model check after a saved first Provider check fails", async () => {
    const user = userEvent.setup();
    const controls = createClient();
    controls.qualifyModelHarness.mockRejectedValueOnce(new Error("temporary Provider failure"));
    const onReady = vi.fn();
    render(<StrictMode><QueryClientProvider client={new QueryClient({ defaultOptions: {
      queries: { retry: false }, mutations: { retry: false },
    } })}>
      <V2ProviderSettings client={controls.client} initialPreset={openAIPreset}
        prepareForDraft onReady={onReady} />
    </QueryClientProvider></StrictMode>);

    await screen.findByLabelText("API Key");
    await user.type(screen.getByLabelText("API Key"), "first-model-key-123456");
    await user.click(screen.getByRole("button", { name: "保存并检查" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("temporary Provider failure");
    await user.click(screen.getByRole("button", { name: "重新检查" }));

    await waitFor(() => expect(onReady).toHaveBeenCalledTimes(1));
    expect(controls.upsertProviderDefinition).toHaveBeenCalledTimes(1);
    expect(controls.changeProviderCredential).toHaveBeenCalledTimes(1);
    expect(controls.qualifyModelHarness).toHaveBeenCalledTimes(2);
  });

  it("keeps a saved Provider and reports billing capacity without automatic retry", async () => {
    const user = userEvent.setup();
    const controls = createClient();
    const onReady = vi.fn();
    controls.qualifyModelHarness.mockResolvedValue({
      protocol_version: "model_harness_qualification.v1", provider: "official-openai", model: "gpt-5",
      status: "unreachable", outcome: "permanent", failure_reason: "capacity", retryable: false,
      network_request_attempted: true, model_calls: 1, synthetic_tool_calls: 0, tool_executed: false,
      response_content_returned: false, qualification_status: "capacity", duration_ms: 20,
      harness: { root_eligible: false },
    });
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: {
      queries: { retry: false }, mutations: { retry: false },
    } })}>
      <V2ProviderSettings client={controls.client} initialPreset={openAIPreset}
        prepareForDraft onReady={onReady} />
    </QueryClientProvider>);
    await screen.findByLabelText("API Key");
    await user.type(screen.getByLabelText("API Key"), "billing-test-key-123456");
    await user.click(screen.getByRole("button", { name: "保存并检查" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("供应商额度或容量不足，请检查账单或服务状态");
    expect(screen.getAllByText(/供应商额度或容量不足/)).toHaveLength(1);
    expect(screen.getByLabelText("默认模型")).toHaveValue("gpt-5");
    expect(screen.getByLabelText("API Key")).toHaveValue("");
    expect(screen.getByRole("button", { name: "重新检查" })).toBeEnabled();
    expect(controls.upsertProviderDefinition).toHaveBeenCalledTimes(1);
    expect(controls.changeProviderCredential).toHaveBeenCalledTimes(1);
    expect(controls.qualifyModelHarness).toHaveBeenCalledTimes(1);
    expect(controls.availableModelRoutes).not.toHaveBeenCalled();
    expect(onReady).not.toHaveBeenCalled();
  });

  it("locks the saved Provider form while the paid model check is in flight", async () => {
    const user = userEvent.setup();
    const controls = createClient();
    let rejectCheck!: (reason?: unknown) => void;
    const pending = new Promise<never>((_resolve, reject) => { rejectCheck = reject; });
    controls.qualifyModelHarness.mockImplementationOnce(() => pending);
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: {
      queries: { retry: false }, mutations: { retry: false },
    } })}>
      <V2ProviderSettings client={controls.client} initialPreset={openAIPreset}
        prepareForDraft onReady={vi.fn()} />
    </QueryClientProvider>);

    await screen.findByLabelText("API Key");
    await user.type(screen.getByLabelText("API Key"), "first-model-key-123456");
    await user.click(screen.getByRole("button", { name: "保存并检查" }));
    await waitFor(() => expect(controls.qualifyModelHarness).toHaveBeenCalledTimes(1));
    expect(screen.getByLabelText("默认模型")).toBeDisabled();
    expect(screen.getByLabelText("API Key")).toBeDisabled();
    expect(screen.getByRole("tab", { name: "高级" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "返回供应商列表" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "正在检查模型…" })).toBeDisabled();
    rejectCheck(new Error("bounded check stopped"));
    expect(await screen.findByRole("alert")).toHaveTextContent("bounded check stopped");
    expect(screen.queryByText(/正在检查/u)).not.toBeInTheDocument();
    expect(screen.getByText("已保存 OpenAI")).toBeVisible();
    expect(screen.getByLabelText("默认模型")).toBeEnabled();
    expect(screen.getByRole("tab", { name: "高级" })).toBeEnabled();
  });

  it("lists providers without redisplaying their stored API key and inserts a credential reference", async () => {
    const user = userEvent.setup();
    const controls = createClient([provider()]);
    renderSettings(controls.client);

    const row = await screen.findByRole("button", { name: /Acme AI/u });
    expect(within(row).getByText("密钥已存储")).toBeInTheDocument();
    await user.click(row);

    const keyInput = screen.getByLabelText("API Key");
    expect(keyInput).toHaveValue("");
    expect(keyInput).toHaveAttribute("type", "password");
    expect(keyInput).toHaveAttribute("placeholder", "留空以保留现有密钥");
    openTab("高级");
    await user.click(screen.getByRole("button", { name: "插入凭据引用" }));
    expect(screen.getByRole("textbox", { name: "高级 JSON" })).toHaveValue(
      JSON.stringify({ request_headers: {
        Authorization: { $credential: "acme", template: "Bearer ${secret}" },
      } }, null, 2),
    );
    expect(controls.changeProviderCredential).not.toHaveBeenCalled();
  });

  it("keeps Harness verification disabled until the exact provider configuration is saved", async () => {
    const user = userEvent.setup();
    const controls = createClient();
    renderSettings(controls.client);

    await user.click(await screen.findByRole("button", { name: "添加供应商" }));
    expect(screen.queryByRole("button", { name: "测试连接与模型" })).not.toBeInTheDocument();

    expect(controls.diagnoseProvider).not.toHaveBeenCalled();
    expect(controls.qualifyModelHarness).not.toHaveBeenCalled();
  });

  it("does not infer Provider-hosted search from Responses transport and retains an explicit choice", async () => {
    const user = userEvent.setup();
    const controls = createClient();
    renderSettings(controls.client);

    await user.click(await screen.findByRole("button", { name: "添加供应商" }));
    openTab("搜索与图片");
    expect(screen.getByLabelText("搜索方式")).toHaveValue("auto");
    expect(screen.getByLabelText("供应商支持内置搜索")).not.toBeChecked();

    openTab("连接");
    await user.selectOptions(screen.getByLabelText("协议"), "openai_responses");

    openTab("搜索与图片");
    expect(screen.getByLabelText("搜索方式")).toHaveValue("auto");
    expect(screen.getByLabelText("供应商支持内置搜索")).not.toBeChecked();
    expect(screen.getByRole("option", { name: "供应商内置搜索" })).toBeEnabled();

    await user.selectOptions(screen.getByLabelText("搜索方式"), "provider_native");
    expect(screen.getByLabelText("供应商支持内置搜索")).toBeChecked();
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
    expect(controls.diagnoseProvider).not.toHaveBeenCalled();
    expect(controls.qualifyModelHarness).not.toHaveBeenCalled();

    openTab("连接");
    await user.selectOptions(screen.getByLabelText("协议"), "openai_chat_completions");
    openTab("搜索与图片");
    expect(screen.getByLabelText("搜索方式")).toHaveValue("auto");
    expect(screen.getByLabelText("供应商支持内置搜索")).not.toBeChecked();
  });

  it.each(["https://api.deepseek.com/responses", "https://API.DEEPSEEK.COM./responses",
    "https://api.deepseek.com.proxy.example/responses", "https://gateway.example/responses"])(
    "preserves the explicit Responses search choice across quick and advanced settings at %s", async (endpointURL) => {
    const controls = createClient();
    const user = userEvent.setup();
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2ProviderSettings client={controls.client} initialPreset={{ ...openAIPreset,
        id: "official-deepseek", displayName: "DeepSeek", endpointURL,
        models: ["deepseek-v4-flash"], defaultModel: "deepseek-v4-flash" }} />
    </QueryClientProvider>);
    await screen.findByLabelText("API Key");
    openTab("搜索与图片");
    const policy = await screen.findByLabelText("搜索方式");
    expect(policy).toHaveValue("provider_native");
    await user.selectOptions(policy, "web");
    openTab("连接");
    openTab("搜索与图片");
    expect(screen.getByLabelText("搜索方式")).toHaveValue("web");
    await user.selectOptions(screen.getByLabelText("搜索方式"), "provider_native");
    expect(screen.getByLabelText("供应商支持内置搜索")).toBeChecked();
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
    expect(controls.changeProviderCredential).not.toHaveBeenCalled();
  });

  it("shows a stored official endpoint declaration without silently rewriting it from the preset", async () => {
    const existing = provider({ id: "official-deepseek", endpoint_url: "https://api.deepseek.com/responses",
      transport: "openai_responses", search_mode: "provider_native", native_web_search_capability: "declared_unverified" });
    const controls = createClient([existing]);
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2ProviderSettings client={controls.client} initialPreset={{ ...openAIPreset,
        id: "official-deepseek", endpointURL: existing.endpoint_url }} />
    </QueryClientProvider>);
    await screen.findByLabelText("API Key");

    openTab("搜索与图片");
    expect(screen.getByLabelText("搜索方式")).toHaveValue("provider_native");
    expect(screen.getByLabelText("供应商支持内置搜索")).toBeChecked();
    expect(screen.getByRole("option", { name: "供应商内置搜索" })).toBeEnabled();
    openTab("连接");
    expect(screen.getByLabelText("默认模型")).toHaveValue(existing.default_model);
    expect(screen.getByLabelText("API Key")).toHaveValue("");
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
    expect(controls.changeProviderCredential).not.toHaveBeenCalled();
  });

  it("saves independent DuckDuckGo search without a native declaration or credential changes", async () => {
    const controls = createClient([provider()]);
    const user = userEvent.setup();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    openTab("搜索与图片");
    await user.selectOptions(screen.getByLabelText("搜索方式"), "web");
    expect(screen.getByRole("option", { name: "普通网页搜索（DuckDuckGo）" })).toBeInTheDocument();
    expect(screen.getByText(/搜索查询会发送到 DuckDuckGo/u)).toHaveTextContent("遵循当前任务的网页访问范围");
    expect(screen.getByLabelText("供应商支持内置搜索")).not.toBeChecked();
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "保存" }));
    await waitFor(() => expect(controls.upsertProviderDefinition).toHaveBeenCalledTimes(1));
    expect(controls.upsertProviderDefinition.mock.calls[0][1].definition).toMatchObject({
      search_mode: "web", native_web_search_capability: "unsupported", models: ["acme-pro"],
      endpoint_url: "https://api.acme.example/v1/chat/completions",
    });
    expect(controls.changeProviderCredential).not.toHaveBeenCalled();
    expect(controls.diagnoseProvider).not.toHaveBeenCalled();
    expect(controls.qualifyModelHarness).not.toHaveBeenCalled();
  });

  it.each([
    ["https://api.deepseek.com/anthropic", true],
    ["https://api.deepseek.com/anthropic/v1/messages", true],
    ["https://api.deepseek.com/v1/tools/search", false],
    ["https://api.deepseek.com:8443/anthropic", false],
    ["https://API.DEEPSEEK.COM.:443/anthropic/v1/", true],
    ["https://api.deepseek.com/anthropic/./v1/messages", false],
    ["https://api.deepseek.com/other/../anthropic", false],
    ["https://api.deepseek.com/anthropic/%2e/v1/messages", false],
    ["https://api.deepseek.com/anthropic?", false],
    ["https://api.deepseek.com/anthropic#", false],
    ["https://@api.deepseek.com/anthropic", false],
  ])("offers the Messages search control only on supported DeepSeek routes (%s)", async (endpointURL, supported) => {
    const controls = createClient();
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2ProviderSettings client={controls.client} initialPreset={{ ...openAIPreset,
        endpointURL: String(endpointURL), transport: "anthropic_messages", models: ["deepseek-flash"], defaultModel: "deepseek-flash" }} />
    </QueryClientProvider>);
    await screen.findByLabelText("API Key");
    openTab("搜索与图片");
    const option = screen.getByRole("option", { name: "供应商内置搜索" });
    if (supported) expect(option).toBeEnabled(); else expect(option).toBeDisabled();
    expect(screen.getByLabelText("搜索方式")).toHaveValue(supported ? "provider_native" : "auto");
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
    expect(controls.diagnoseProvider).not.toHaveBeenCalled();
  });

  it("keeps native search for DeepSeek Responses and clears it for an unsupported transport", async () => {
    const controls = createClient();
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2ProviderSettings client={controls.client} initialPreset={openAIPreset} />
    </QueryClientProvider>);
    await screen.findByLabelText("API Key");

    openTab("搜索与图片");
    expect(screen.getByLabelText("搜索方式")).toHaveValue("provider_native");
    openTab("连接");
    fireEvent.change(screen.getByLabelText("请求地址"), { target: { value: "https://api.deepseek.com/responses" } });
    openTab("搜索与图片");
    expect(screen.getByLabelText("搜索方式")).toHaveValue("provider_native");
    openTab("连接");
    fireEvent.change(screen.getByLabelText("协议"), { target: { value: "openai_chat_completions" } });
    openTab("搜索与图片");
    expect(screen.getByLabelText("搜索方式")).toHaveValue("auto");
    expect(screen.getByLabelText("供应商支持内置搜索")).not.toBeChecked();
    expect(screen.getByRole("option", { name: "供应商内置搜索" })).toBeDisabled();
    openTab("连接");
    expect(screen.getByLabelText("默认模型")).toHaveValue("gpt-5");
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
  });

  it("reports one upstream failure, skips qualification and keeps transport changes opt-in", async () => {
    const user = userEvent.setup();
    const config = provider({ advanced_config: { request_body: { store: false } }, models: ["acme-pro", "acme-lite"] });
    const controls = createClient([config]);
    const failed = { protocol_version: "provider_diagnostic.v1", provider: "acme", model: "acme-pro",
      status: "unreachable", outcome: "retryable", retryable: true, network_request_attempted: true,
      model_called: true, tool_called: false, response_content_returned: false, qualification_status: "network_failed",
      failure_reason: "network", upstream_http_status: 500, duration_ms: 12 };
    controls.diagnoseProvider.mockResolvedValueOnce(failed).mockResolvedValueOnce({
      ...failed, qualification_status: "protocol_mismatch", suggested_transport: "openai_responses",
    });
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    const verify = screen.getByRole("button", { name: "测试连接与模型" });
    const run = async () => {
      await user.click(verify);
      await user.click(screen.getByRole("button", { name: "开始验证" }));
      return screen.findByRole("alert", { name: "连接诊断结果" });
    };
    const first = await run();
    expect(first).toHaveTextContent("供应商返回 HTTP 500");
    expect(first).toHaveTextContent("12 ms");
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    expect(screen.queryByText(/连接失败|连接诊断失败/)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "切换为 Responses" })).not.toBeInTheDocument();
    expect(await run()).toHaveTextContent("此模型使用 OpenAI Responses · HTTP 500");
    expect(screen.getByLabelText("协议")).toHaveValue("openai_chat_completions");
    screen.getByRole("button", { name: "切换为 Responses" }).focus();
    await user.keyboard("{Enter}");
    expect(screen.getByLabelText("协议")).toHaveValue("openai_responses");
    expect(screen.getByLabelText("协议")).toHaveFocus();
    expect(screen.getByLabelText("请求地址")).toHaveValue(config.endpoint_url);
    expect(screen.getByLabelText("默认模型")).toHaveValue(config.default_model);
    expect(screen.getByRole("option", { name: "acme-lite" })).toBeInTheDocument();
    expect(verify).toBeDisabled();
    expect(screen.getByText(/当前更改尚未保存/)).toBeVisible();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    openTab("高级");
    expect(screen.getByRole("textbox", { name: "高级 JSON" })).toHaveValue(JSON.stringify(config.advanced_config, null, 2));
    expect(controls.diagnoseProvider).toHaveBeenCalledTimes(2);
    expect(controls.qualifyModelHarness).not.toHaveBeenCalled();
    expect(controls.changeProviderCredential).not.toHaveBeenCalled();
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
    expect(controls.discoverProviderModels).not.toHaveBeenCalled();
  });

  it("clears the suggested protocol and diagnostic when the provider is disabled in the draft", async () => {
    const user = userEvent.setup();
    const controls = createClient([provider()]);
    controls.diagnoseProvider.mockResolvedValue({ model: "acme-pro", status: "unreachable", duration_ms: 12,
      failure_reason: "protocol_incompatible", qualification_status: "protocol_mismatch",
      upstream_http_status: 400, suggested_transport: "openai_responses" });
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    const verify = screen.getByRole("button", { name: "测试连接与模型" });
    await user.click(verify);
    await user.click(screen.getByRole("button", { name: "开始验证" }));
    expect(await screen.findByRole("button", { name: "切换为 Responses" })).toBeEnabled();
    const enabled = screen.getByRole("checkbox", { name: "启用" });
    await user.click(enabled);
    expect(verify).toBeDisabled();
    expect(screen.queryByRole("button", { name: "切换为 Responses" })).not.toBeInTheDocument();
    expect(screen.queryByText(/HTTP 400/)).not.toBeInTheDocument();
    await user.click(enabled);
    expect(verify).toBeEnabled();
    expect(screen.queryByRole("button", { name: "切换为 Responses" })).not.toBeInTheDocument();
    expect(controls.diagnoseProvider).toHaveBeenCalledTimes(1);
  });

  it.each([
    { failure_reason: "capacity", upstream_http_status: 402, text: "模型服务要求付款（HTTP 402）" },
    { failure_reason: "network", upstream_http_status: 502, text: "供应商返回 HTTP 502" },
    { failure_reason: "replay_limit", upstream_http_status: undefined, text: "本地续接上限" },
  ])("keeps a successful diagnostic distinct from a failed $failure_reason compatibility check", async ({ text, ...failure }) => {
    const user = userEvent.setup();
    const controls = createClient([provider()]);
    controls.qualifyModelHarness.mockResolvedValue({ ...failure, model_calls: 1,
      status: failure.failure_reason === "network" ? "unreachable" : "incompatible", harness: { root_eligible: false } });
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    await user.click(screen.getByRole("button", { name: "测试连接与模型" }));
    await user.click(screen.getByRole("button", { name: "开始验证" }));
    const result = await screen.findByRole("alert", { name: "模型兼容性检查结果" });
    expect(result).toHaveTextContent(text);
    expect(result).toHaveTextContent("1 次调用");
    expect(screen.getByRole("status", { name: "连接诊断结果" })).toHaveTextContent("连接正常");
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    expect(controls.qualifyModelHarness).toHaveBeenCalledTimes(1);
  });

  it("requires billing confirmation, diagnoses first, then displays Harness qualification expiry", async () => {
    const user = userEvent.setup();
    const controls = createClient([provider()]);
    renderSettings(controls.client);

    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    const verifyButton = screen.getByRole("button", { name: "测试连接与模型" });
    expect(verifyButton).toBeEnabled();
    await user.click(verifyButton);

    const dialog = screen.getByRole("dialog", { name: "测试连接与模型？" });
    expect(dialog).toHaveTextContent("通常还需要两次模型调用");
    expect(dialog).toHaveTextContent("可能按这些调用计费");
    expect(controls.diagnoseProvider).not.toHaveBeenCalled();
    expect(controls.qualifyModelHarness).not.toHaveBeenCalled();

    await user.click(within(dialog).getByRole("button", { name: "开始验证" }));
    await waitFor(() => expect(controls.diagnoseProvider).toHaveBeenCalledWith({
      version: "provider_diagnostic.v1",
      provider: "acme",
      model: "acme-pro",
      confirm_diagnostic: true,
    }));
    await waitFor(() => expect(controls.qualifyModelHarness).toHaveBeenCalledWith({
      version: "model_harness_qualification.v1",
      provider: "acme",
      model: "acme-pro",
      confirm_qualification: true,
    }));
    expect(controls.diagnoseProvider.mock.invocationCallOrder[0])
      .toBeLessThan(controls.qualifyModelHarness.mock.invocationCallOrder[0]);

    const result = await screen.findByRole("status", { name: "模型兼容性检查结果" });
    expect(result).toHaveTextContent("验证通过");
    expect(result).toHaveTextContent("2 次");
    expect(result).toHaveTextContent("有效期至");
    expect(within(result).queryByText("未记录")).not.toBeInTheDocument();

    await user.clear(screen.getByLabelText("显示名称"));
    await user.type(screen.getByLabelText("显示名称"), "Acme Team");
    expect(screen.getByRole("button", { name: "测试连接与模型" })).toBeDisabled();
    expect(screen.getByText(/当前更改尚未保存/u)).toBeInTheDocument();
    expect(screen.queryByRole("status", { name: "模型兼容性检查结果" })).not.toBeInTheDocument();
  });

  it("requires a second confirmation, migrates exactly one plaintext secret, and never sends it in the definition", async () => {
    const user = userEvent.setup();
    const controls = createClient();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: "添加供应商" }));
    await fillRequiredProvider(user);
    const plaintextSecret = "sk-live-super-secret-123456";
    openTab("高级");
    fireEvent.change(screen.getByRole("textbox", { name: "高级 JSON" }), { target: { value:
      JSON.stringify({ request_headers: { Authorization: `Bearer ${plaintextSecret}` } }),
    } });

    await user.click(screen.getByRole("button", { name: "保存" }));
    expect(controls.changeProviderCredential).not.toHaveBeenCalled();
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
    const dialog = screen.getByRole("dialog", { name: "迁移明文密钥？" });
    expect(within(dialog).getByText(/系统凭据管理器/u)).toBeInTheDocument();
    expect(dialog).not.toHaveTextContent(plaintextSecret);

    await user.click(within(dialog).getByRole("button", { name: "迁移并保存" }));
    await waitFor(() => expect(controls.changeProviderCredential).toHaveBeenCalledWith("nova", {
      version: "provider_credential.v1", action: "set", confirm: true,
      secret: plaintextSecret,
    }));
    await waitFor(() => expect(controls.upsertProviderDefinition).toHaveBeenCalledTimes(1));
    expect(controls.upsertProviderDefinition.mock.invocationCallOrder[0])
      .toBeLessThan(controls.changeProviderCredential.mock.invocationCallOrder[0]);
    const definition = controls.upsertProviderDefinition.mock.calls[0][1].definition;
    expect(JSON.stringify(definition)).not.toContain(plaintextSecret);
    expect(definition.advanced_config).toEqual({
      request_headers: { Authorization: { $credential: "nova", template: "Bearer ${secret}" } },
    });
    expect(screen.queryByLabelText("API Key")).not.toBeInTheDocument();
    expect(await screen.findByText("Nova Cloud")).toBeInTheDocument();
  });

  it("blocks multi-secret JSON and keeps destructive deletion keyboard-dismissible", async () => {
    const user = userEvent.setup();
    const controls = createClient([provider()]);
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));

    openTab("高级");
    fireEvent.change(screen.getByRole("textbox", { name: "高级 JSON" }), { target: { value:
      JSON.stringify({ api_key: "first-secret-value", password: "second-secret-value" }),
    } });
    await user.click(screen.getByRole("button", { name: "保存" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("多个不同的明文密钥");
    expect(screen.queryByRole("dialog", { name: "迁移明文密钥？" })).not.toBeInTheDocument();
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();

    const deleteButton = screen.getByRole("button", { name: "删除供应商" });
    await user.click(deleteButton);
    expect(screen.getByRole("dialog", { name: "删除 Acme AI" })).toBeInTheDocument();
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog", { name: "删除 Acme AI" })).not.toBeInTheDocument();
    expect(deleteButton).toHaveFocus();
    expect(controls.deleteProviderDefinition).not.toHaveBeenCalled();
  });

  it("rejects duplicate advanced JSON keys before JSON.parse can collapse them", async () => {
    const user = userEvent.setup();
    const controls = createClient();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: "添加供应商" }));
    await fillRequiredProvider(user);
    openTab("高级");
    fireEvent.change(screen.getByRole("textbox", { name: "高级 JSON" }), {
      target: { value: '{"region":"one","r\\u0065gion":"two"}' },
    });
    await user.click(screen.getByRole("button", { name: "保存" }));

    expect(await screen.findByRole("alert")).toHaveTextContent("重复字段“region”");
    expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
    expect(controls.changeProviderCredential).not.toHaveBeenCalled();
  });

  it("stores one-time API keys separately and clears the editor after save", async () => {
    const user = userEvent.setup();
    const controls = createClient();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: "添加供应商" }));
    await fillRequiredProvider(user);
    await user.type(screen.getByLabelText("API Key"), "one-time-key-123456");
    await user.click(screen.getByRole("button", { name: "保存" }));

    await waitFor(() => expect(controls.changeProviderCredential).toHaveBeenCalledWith("nova", {
      version: "provider_credential.v1", action: "set", confirm: true,
      secret: "one-time-key-123456",
    }));
    await waitFor(() => expect(controls.upsertProviderDefinition).toHaveBeenCalledTimes(1));
    expect(controls.upsertProviderDefinition.mock.invocationCallOrder[0])
      .toBeLessThan(controls.changeProviderCredential.mock.invocationCallOrder[0]);
    expect(controls.upsertProviderDefinition.mock.calls[0][1].definition)
      .not.toHaveProperty("api_key");
    expect(controls.upsertProviderDefinition.mock.calls[0][1].definition.advanced_config)
      .toEqual({ request_headers: {
        Authorization: { $credential: "nova", template: "Bearer ${secret}" },
      } });
    expect(screen.queryByLabelText("API Key")).not.toBeInTheDocument();
  });

  it("lets the operator disable JSON reference synchronization", async () => {
    const user = userEvent.setup();
    const controls = createClient();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: "添加供应商" }));
    await fillRequiredProvider(user);
    openTab("高级");
    await user.click(screen.getByRole("checkbox", { name: /自动插入凭据引用/u }));
    openTab("连接");
    await user.type(screen.getByLabelText("API Key"), "one-time-key-123456");
    await user.click(screen.getByRole("button", { name: "保存" }));

    await waitFor(() => expect(controls.changeProviderCredential).toHaveBeenCalledTimes(1));
    expect(controls.upsertProviderDefinition.mock.calls[0][1].definition.advanced_config)
      .toEqual({});
  });

  it("synchronizes Anthropic credentials as x-api-key references", async () => {
    const user = userEvent.setup();
    const controls = createClient();
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: "添加供应商" }));
    await fillRequiredProvider(user);
    await user.selectOptions(screen.getByLabelText("协议"), "anthropic_messages");
    await user.type(screen.getByLabelText("API Key"), "anthropic-key-123456");
    await user.click(screen.getByRole("button", { name: "保存" }));

    await waitFor(() => expect(controls.upsertProviderDefinition).toHaveBeenCalledTimes(1));
    expect(controls.upsertProviderDefinition.mock.calls[0][1].definition.advanced_config)
      .toEqual({ request_headers: {
        "x-api-key": { $credential: "nova" },
      } });
  });

  it("keeps a newly registered definition visible when its first credential write fails", async () => {
    const user = userEvent.setup();
    const controls = createClient();
    controls.changeProviderCredential.mockRejectedValueOnce(new Error("credential store unavailable"));
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: "添加供应商" }));
    await fillRequiredProvider(user);
    await user.type(screen.getByLabelText("API Key"), "one-time-key-123456");
    await user.click(screen.getByRole("button", { name: "保存" }));

    await waitFor(() => expect(controls.upsertProviderDefinition).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(controls.changeProviderCredential).toHaveBeenCalledTimes(1));
    expect(controls.upsertProviderDefinition.mock.invocationCallOrder[0])
      .toBeLessThan(controls.changeProviderCredential.mock.invocationCallOrder[0]);
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "供应商已保存，但 API Key 保存失败",
    );
    expect(screen.getByRole("heading", { name: "编辑 Nova Cloud" })).toBeInTheDocument();
    expect(screen.getByLabelText("供应商 ID")).toBeDisabled();
    expect(screen.getByLabelText("API Key")).toHaveValue("");
    expect(controls.deleteProviderDefinition).not.toHaveBeenCalled();
  });

  it("requires confirmation before removing a stored key and leaves the provider intact", async () => {
    const controls = createClient([provider()]);
    const user = userEvent.setup();
    renderSettings(controls.client);
    // The editor must focus before the next frame, even if a dialog opens immediately.
    fireEvent.click(await screen.findByRole("button", { name: /Acme AI/u }));
    expect(screen.getByLabelText("显示名称")).toHaveFocus();
    const remove = screen.getByRole("button", { name: "移除密钥" });
    await user.click(remove);
    const confirmation = screen.getByRole("dialog", { name: "移除 Acme AI 的密钥？" });
    expect(confirmation).toBeVisible();
    expect(within(confirmation).getByRole("button", { name: "关闭" })).toHaveFocus();
    await user.keyboard("{Escape}");
    expect(confirmation).not.toBeInTheDocument();
    await waitFor(() => expect(remove).toHaveFocus());
    expect(controls.changeProviderCredential).not.toHaveBeenCalled();
    await user.click(remove);
    const dialog = screen.getByRole("dialog", { name: "移除 Acme AI 的密钥？" });
    await user.click(within(dialog).getByRole("button", { name: "移除密钥" }));
    expect(controls.changeProviderCredential).toHaveBeenCalledWith("acme", {
      action: "delete", confirm: true, secret: "", version: "provider_credential.v1",
    });
    expect(controls.deleteProviderDefinition).not.toHaveBeenCalled();
  });

  it("delegates definition and credential deletion to one revision-bound backend operation", async () => {
    const user = userEvent.setup();
    const controls = createClient([provider()]);
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    await user.click(screen.getByRole("button", { name: "删除供应商" }));
    const dialog = screen.getByRole("dialog", { name: "删除 Acme AI" });
    expect(within(dialog).getByText(/原凭据会保留/u)).toBeInTheDocument();
    await user.click(within(dialog).getByRole("button", { name: "删除" }));

    await waitFor(() => expect(controls.deleteProviderDefinition).toHaveBeenCalledWith("acme", {
      version: "provider_definition_control.v1", expected_collection_revision: 7,
      expected_definition_revision: 4, confirm: true,
    }));
    expect(controls.changeProviderCredential).not.toHaveBeenCalled();
    await waitFor(() => expect(screen.queryByRole("heading", { name: "编辑 Acme AI" })).not.toBeInTheDocument());
  });

  it.each(["供应商仍被路由引用", "供应商版本已过期", "系统凭据清理失败，原配置已恢复"])(
    "retains the editor and refreshes both inventories when deletion is rejected: %s", async (message) => {
    const user = userEvent.setup();
    const controls = createClient([provider()]);
    controls.deleteProviderDefinition.mockRejectedValueOnce(new Error(message));
    renderSettings(controls.client);
    await user.click(await screen.findByRole("button", { name: /Acme AI/u }));
    await user.click(screen.getByRole("button", { name: "删除供应商" }));
    await user.click(within(screen.getByRole("dialog", { name: "删除 Acme AI" }))
      .getByRole("button", { name: "删除" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(message);
    expect(controls.changeProviderCredential).not.toHaveBeenCalled();
    await waitFor(() => expect(controls.providerDefinitions).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(controls.providerCredentialStatuses).toHaveBeenCalledTimes(2));
    expect(screen.getByRole("heading", { name: "编辑 Acme AI" })).toBeInTheDocument();
  });

  it("preserves edits between connection and limits during first setup", async () => {
    const user = userEvent.setup();
    const controls = createClient();
    const onReady = vi.fn();
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2ProviderSettings client={controls.client} initialPreset={openAIPreset} onReady={onReady} prepareForDraft />
    </QueryClientProvider>);

    await screen.findByLabelText("API Key");
    expect(screen.getByRole("heading", { name: "连接 OpenAI" })).toBeInTheDocument();
    expect(screen.getByLabelText("API Key")).toBeInTheDocument();
    expect(screen.getByLabelText("默认模型")).toHaveValue("gpt-5");
    expect(screen.getByRole("button", { name: "保存并检查" })).toBeInTheDocument();

    expect(screen.getByLabelText("请求地址")).toBeVisible();
    expect(screen.queryByRole("button", { name: "获取模型列表" })).not.toBeInTheDocument();
    expect(screen.queryByRole("spinbutton", { name: "gpt-5 默认输出 token" })).not.toBeInTheDocument();

    expect(screen.getByLabelText("请求地址")).toHaveValue("https://api.openai.com/v1/responses");
    openTab("输出限制");
    expect(screen.getByRole("spinbutton", { name: "gpt-5 默认输出 token" })).toBeInTheDocument();
    openTab("连接");
    fireEvent.change(screen.getByLabelText("请求地址"), { target: { value: "https://custom-gateway.openai.com/v1/responses" } });

    expect(screen.getByLabelText("请求地址")).toHaveValue("https://custom-gateway.openai.com/v1/responses");
    expect(screen.getByRole("button", { name: "保存并检查" })).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText("API Key"), { target: { value: "sk-streamlined-test-key" } });
    await user.click(screen.getByRole("button", { name: "保存并检查" }));

    await waitFor(() => expect(controls.upsertProviderDefinition).toHaveBeenCalledTimes(1));
    expect(controls.upsertProviderDefinition.mock.calls[0][1].definition.endpoint_url).toBe("https://custom-gateway.openai.com/v1/responses");
    expect(controls.changeProviderCredential).toHaveBeenCalledWith("official-openai", expect.objectContaining({
      secret: "sk-streamlined-test-key",
    }));
    await waitFor(() => expect(controls.qualifyModelHarness).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(onReady).toHaveBeenCalledTimes(1));
  });
});

function render(ui: ReactElement, options?: RenderOptions) {
  localStorage.setItem("universal-code.locale.v1", "zh-CN");
  const Wrapper = options?.wrapper;
  return renderComponent(ui, {...options, wrapper: ({children}) => <LocaleProvider>{Wrapper ? <Wrapper>{children}</Wrapper> : children}</LocaleProvider>});
}

function SwitchSettingsLocale() {
  const { setLocale } = useLocale();
  return <button onClick={() => setLocale("en-US")}>Switch to English</button>;
}

it("keeps the provider draft when language changes and validates duplicate keys in English", async () => {
  localStorage.setItem("universal-code.locale.v1", "zh-CN");
  const user = userEvent.setup(); const controls = createClient();
  renderComponent(<LocaleProvider><QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <SwitchSettingsLocale /><V2ProviderSettings client={controls.client} />
  </QueryClientProvider></LocaleProvider>);
  await user.click(await screen.findByRole("button", { name: "添加供应商" }));
  await fillRequiredProvider(user);
  openTab("高级");
  fireEvent.change(screen.getByRole("textbox", { name: "高级 JSON" }), {
    target: { value: '{"region":"one","region":"two"}' },
  });
  await user.click(screen.getByRole("button", { name: "Switch to English" }));
  openTab("Connection");
  expect(screen.getByLabelText("Display name")).toHaveValue("Nova Cloud");
  openTab("Advanced");
  expect(screen.getByRole("textbox", { name: "Advanced JSON" })).toHaveValue('{"region":"one","region":"two"}');
  await user.click(screen.getByRole("button", { name: "Save" }));
  expect(await screen.findByRole("alert")).toHaveTextContent('Advanced JSON contains the duplicate field "region".');
  expect(controls.upsertProviderDefinition).not.toHaveBeenCalled();
  expect(controls.changeProviderCredential).not.toHaveBeenCalled();
});
