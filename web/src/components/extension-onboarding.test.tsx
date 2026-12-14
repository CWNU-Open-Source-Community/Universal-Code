import { webcrypto } from "node:crypto";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { APIClient } from "../api/client";
import type { ExtensionInventoryView } from "../api/types";
import { LocaleProvider } from "../lib/locale";
import { lspConfiguration, lspTest, mcpServer, plugin } from "../test/extension-onboarding-fixtures";
import { ExtensionSettings } from "./shared-settings-panels";
import { MCPRegistrationForm, PluginImportForm } from "./extension-onboarding";
import { V2ExtensionSettings } from "../v2/components/advanced-settings";

afterEach(() => vi.unstubAllGlobals());
function respond(data: unknown) { return new Response(JSON.stringify({ version: "api.v1", request_id: "onboarding", data }),
  { status: 200, headers: { "Content-Type": "application/json" } }); }
function mount(children: React.ReactNode) {
  window.localStorage.setItem("universal-code.locale.v1", "zh-CN");
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(<QueryClientProvider client={queryClient}><LocaleProvider>{children}</LocaleProvider></QueryClientProvider>);
}
const emptyLSP = { protocol_version: "code-intel-lsp.v1", enabled: true, qualifications: [], servers: [], configurations: [] };

it.each(["sse", "websocket"])("registers a %s server through the normal API parser", async (transport) => {
  const user = userEvent.setup();
  const target = transport === "websocket" ? "wss://example.invalid/mcp" : "https://example.invalid/events";
  const requests: Record<string, unknown>[] = [];
  vi.stubGlobal("fetch", vi.fn(async (_url: string, init?: RequestInit) => {
    const request = JSON.parse(String(init?.body));
    requests.push(request.descriptor);
    return respond({ protocol_version: "extension-onboarding.v1", replayed: false, next_step: "approve_discovery",
      server: { ...mcpServer(), ...request.descriptor, protocol_version: "mcp-client-server.v1" } });
  }));
  mount(<MCPRegistrationForm client={new APIClient("read", "/api/v1", "control")} enabled workspaceID="project-one" runID="run-one" />);
  await user.selectOptions(screen.getByLabelText("传输方式"), transport);
  await user.type(screen.getByLabelText("服务 ID"), "first-mcp");
  const display = screen.getByLabelText("显示名称");
  expect(display).toHaveAttribute("placeholder", "first-mcp");
  expect(display).not.toBeRequired();
  if (transport === "websocket") await user.type(display, "First MCP");
  await user.type(screen.getByLabelText(transport === "websocket" ? "服务器地址（WSS / 本机 WS）" : "服务器地址（HTTPS / 本机 HTTP）"), target);
  await user.type(screen.getByLabelText("请求头（每行 Name: value）"), "X-Project: one");
  await user.type(screen.getByLabelText("凭据名称（可选）"), "server-secret");
  await user.click(screen.getByRole("button", { name: "添加服务" }));
  expect(await screen.findByRole("status")).toHaveTextContent("服务已添加，等待审查。");
  expect(requests).toEqual([expect.objectContaining({ transport, target, headers: { "X-Project": "one" },
    id: "first-mcp", name: transport === "websocket" ? "First MCP" : "first-mcp", credential_ref: "server-secret" })]);
});

it("shows prompt required and optional parameters before enabling discovered capabilities", async () => {
  const current = inventory();
  const server = mcpServer("capabilities_pending");
  server.capabilities = { negotiated: ["prompts", "resources"], tools: [], resources: ["notes://guide"], resource_templates: ["notes://{topic}"], prompts: ["prepare"],
    fingerprint: "b".repeat(64), prompt_details: [{ name: "prepare", arguments: [{ name: "topic", description: "Subject to prepare", required: true }, { name: "style", required: false }] }] };
  current.mcp_servers = [server];
  const fetchMock = vi.fn(async (url: string, _init?: RequestInit) => respond(url.split("?")[0].endsWith("/code-intel") ? { ...emptyLSP, workspace_id: "project-one" } : current));
  vi.stubGlobal("fetch", fetchMock);
  mount(<ExtensionSettings client={new APIClient("read", "/api/v1", "control")} selectedRunID="" selectedWorkspaceID="project-one" />);
  await userEvent.click(await screen.findByRole("button", { name: /管理 First MCP/ }));
  expect(screen.getByText("提示词 prepare")).toBeVisible();
  expect(screen.getByText("topic").closest("li")).toHaveTextContent("必填 · Subject to prepare");
  expect(screen.getByText("style").closest("li")).toHaveTextContent("可选");
  expect(screen.getByText("notes://{topic}")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "启用服务" })).toBeDisabled();
  expect(fetchMock.mock.calls.every(([, init]) => !init?.method || init.method === "GET")).toBe(true);
});
function inventory(): ExtensionInventoryView { return { protocol_version: "extension-inventory.v1", workspace_id: "project-one",
  mcp_servers: [], mcp_calls: [], plugins: [], onboarding: { mcp_registration: true, plugin_import: true, lsp_configuration: true } }; }

it("fetches only after explicit pinned-source submission and retains the pin on retry", async () => {
  const user = userEvent.setup();
  const importPluginPackage = vi.fn().mockRejectedValueOnce(new Error("fetch unavailable"))
    .mockResolvedValueOnce({ installation: plugin(), replayed: false });
  mount(<PluginImportForm client={{ importPluginPackage } as unknown as APIClient} enabled sourceEnabled />);
  await user.selectOptions(screen.getByRole("combobox", { name: "导入来源" }), "git");
  await user.type(screen.getByRole("textbox", { name: "Git 仓库 HTTPS 地址" }), "https://example.invalid/repo");
  await user.type(screen.getByRole("textbox", { name: /提交哈希/ }), "a".repeat(40));
  expect(importPluginPackage).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "下载并导入" }));
  await screen.findByRole("alert");
  await user.click(screen.getByRole("button", { name: "下载并导入" }));
  await screen.findByRole("status");
  expect(importPluginPackage).toHaveBeenCalledTimes(2);
  expect(importPluginPackage.mock.calls[0]).toEqual(importPluginPackage.mock.calls[1]);
  expect(importPluginPackage.mock.calls[0][0]).toEqual({ version: "extension-control.v1", source: {
    kind: "git", url: "https://example.invalid/repo", commit: "a".repeat(40), archive_path: "plugin.zip",
  } });
});

it("keeps remote sources disabled for a service that only advertises ZIP import", async () => {
  mount(<PluginImportForm client={{} as APIClient} enabled />);
  expect(screen.queryByRole("combobox", { name: "导入来源" })).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: "选择 ZIP 文件" })).toBeEnabled();
  expect(screen.getByLabelText("选择 ZIP 文件")).not.toBeVisible();
});

it("registers MCP only on submit, reviews each pinned stage, and reads actual call metadata", async () => {
  const user = userEvent.setup();
  const current = inventory();
  current.run_id = "run-one";
  const mutations: { path: string; body: Record<string, unknown> }[] = [];
  const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
    const path = url.split("?")[0];
    if (init?.method !== "POST") return respond(path.endsWith("/code-intel") ? emptyLSP : current);
    const body = JSON.parse(String(init.body));
    mutations.push({ path, body });
    if (path.endsWith("/extensions/mcp")) {
      current.mcp_servers = [mcpServer()];
      return respond({ protocol_version: "extension-onboarding.v1", replayed: false, next_step: "approve_discovery", server: current.mcp_servers[0] });
    }
    if (path.endsWith("/refresh")) current.mcp_servers = [mcpServer("capabilities_pending")];
    else current.mcp_servers = [mcpServer(body.action === "approve_discovery" ? "discovery_approved" : "enabled")];
    return respond(current.mcp_servers[0]);
  });
  vi.stubGlobal("fetch", fetchMock);
  const openTask = vi.fn();
  mount(<ExtensionSettings client={new APIClient("read", "/api/v1", "control")} selectedRunID="run-one" onOpenTask={openTask} />);
  await screen.findByText(/本次任务还没有调用 MCP 工具/);
  await user.click(screen.getByRole("button", { name: "添加 MCP 服务" }));
  await user.type(screen.getByRole("textbox", { name: "服务 ID" }), "first-mcp");
  await user.type(screen.getByRole("textbox", { name: "显示名称" }), "First MCP");
  await user.type(screen.getByRole("textbox", { name: "服务器地址（HTTPS / 本机 HTTP）" }), "https://example.invalid/mcp");
  expect(mutations).toEqual([]);
  await user.click(screen.getByRole("button", { name: "添加服务" }));
  const discovery = await screen.findByRole("button", { name: "批准连接" });
  expect(discovery).toBeDisabled();
  expect(within(screen.getByRole("dialog")).getByText("待审查")).toBeVisible();
  expect(mutations).toHaveLength(1);
  expect(mutations[0].body).toMatchObject({ descriptor: { workspace_id: "project-one", scope: "workspace" } });
  await user.click(screen.getByRole("checkbox", { name: "我已核对配置，允许连接服务并获取能力列表。" }));
  await user.click(discovery);
  await within(screen.getByRole("dialog")).findByText("待获取工具");
  expect(mutations).toHaveLength(2);
  expect(mutations[1].body).toMatchObject({ action: "approve_discovery", expected_descriptor_fingerprint: "a".repeat(64) });
  await user.click(screen.getByRole("button", { name: "获取服务能力" }));
  const enable = await screen.findByRole("button", { name: "启用服务" });
  expect(enable).toBeDisabled();
  expect(within(screen.getByRole("dialog")).getByText("待启用")).toBeVisible();
  expect(screen.getByText("lookup")).toBeInTheDocument();
  await user.click(screen.getByRole("checkbox", { name: "我已核对能力指纹和完整列表，允许启用这些能力。" }));
  await user.click(enable);
  const example = await screen.findByRole("textbox", { name: "调用示例" });
  expect((example as HTMLTextAreaElement).value).toContain("first-mcp");
  expect(example).toHaveAttribute("readonly");
  expect(screen.queryByText("配置指纹")).not.toBeInTheDocument();
  await user.click(screen.getByRole("tab", { name: "配置" }));
  expect(screen.getByText("配置指纹")).toBeVisible();
  expect(screen.getByText("b".repeat(64))).toBeVisible();
  await user.click(screen.getByRole("tab", { name: "服务" }));
  await user.click(screen.getByRole("button", { name: "返回任务" }));
  await user.keyboard("{Escape}");
  expect(openTask).toHaveBeenCalledTimes(1);
  expect(openTask).toHaveBeenCalledWith("project-one");
  expect(mutations).toHaveLength(4);
  current.mcp_calls.push({ id: "actual-call", run_id: "run-one", workspace_id: "project-one", server_id: "first-mcp", tool_name: "lookup",
    capability_fingerprint: "b".repeat(64), arguments_sha256: "c".repeat(64), status: "completed", result_bytes: 65, truncated: false,
    started_at: "2026-10-07T01:00:00Z", completed_at: "2026-10-07T01:00:01Z" });
  await user.click(screen.getByRole("button", { name: "刷新" }));
  const row = (await screen.findByText("lookup")).closest("article")!;
  expect(within(row).getByText("已完成")).toBeInTheDocument();
  await user.click(within(row).getByRole("button", {name: /详情/}));
  expect(screen.getByText(/65 B/)).toBeVisible();
});

it("refreshes saved MCP health after rediscovery fails and clears errors after recovery", async () => {
  const user = userEvent.setup();
  const current = inventory();
  current.mcp_servers = [mcpServer("enabled")];
  const healthMessage = "Connection failed: token=[REDACTED]";
  let inventoryReads = 0;
  let rediscoveries = 0;
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    const path = url.split("?")[0];
    if (path.endsWith("/code-intel")) return respond({ ...emptyLSP, workspace_id: "project-one" });
    if (init?.method !== "POST") {
      expect(path).toBe("/api/v1/extensions");
      expect(new URL(url, "http://localhost").searchParams.get("workspace_id")).toBe("project-one");
      inventoryReads++;
      return respond(current);
    }
    expect(path).toBe("/api/v1/extensions/mcp/first-mcp/refresh");
    expect(JSON.parse(String(init.body))).toEqual({ version: "extension-control.v1" });
    rediscoveries++;
    if (rediscoveries === 1) {
      current.mcp_servers = [{ ...mcpServer("enabled"), health: "unavailable", health_message: healthMessage }];
      return new Response(JSON.stringify({ version: "api.v1", request_id: "refresh-failed",
        error: { code: "UNAVAILABLE", message: "MCP server discovery failed" },
      }), { status: 503, headers: { "Content-Type": "application/json" } });
    }
    current.mcp_servers = [mcpServer("enabled")];
    return respond(current.mcp_servers[0]);
  }));
  mount(<ExtensionSettings client={new APIClient("read", "/api/v1", "control")}
    selectedRunID="" selectedWorkspaceID="project-one" />);
  await user.click(await screen.findByRole("button", { name: /管理 First MCP/ }));
  const card = screen.getByRole("dialog");
  expect(within(card).getByText("运行正常")).toBeInTheDocument();
  await user.click(within(card).getByRole("button", { name: "重新获取能力" }));
  expect(await within(card).findByText("不可用")).toBeInTheDocument();
  expect(within(card).getByText(healthMessage)).toBeInTheDocument();
  expect(screen.getByText("MCP server discovery failed")).toBeInTheDocument();
  expect(inventoryReads).toBe(2);
  expect(rediscoveries).toBe(1);

  await user.click(within(card).getByRole("button", { name: "重新获取能力" }));
  expect(await within(card).findByText("运行正常")).toBeInTheDocument();
  expect(screen.queryByText(healthMessage)).not.toBeInTheDocument();
  expect(screen.queryByText("MCP server discovery failed")).not.toBeInTheDocument();
  expect(inventoryReads).toBe(3);
  expect(rediscoveries).toBe(2);
});

it("preserves the Plugin file and exact upload on failure, then requires separate untrusted review and enable", async () => {
  const user = userEvent.setup();
  vi.stubGlobal("crypto", webcrypto);
  const current = inventory();
  const uploads: unknown[] = [];
  const reviews: Record<string, unknown>[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    const path = url.split("?")[0];
    if (init?.method !== "POST") return respond(path.endsWith("/code-intel") ? emptyLSP : current);
    const body = JSON.parse(String(init.body));
    if (path.endsWith("/import")) {
      uploads.push(body);
      if (uploads.length === 1) throw new Error("response unavailable");
      current.plugins = [{ ...plugin(), archive_sha256: body.archive_sha256 }];
      return respond({ protocol_version: "extension-onboarding.v1", replayed: false, next_step: "approve", installation: current.plugins[0] });
    }
    reviews.push(body);
    current.plugins = [{ ...current.plugins[0], state: body.action === "approve" ? "approved" : "enabled", generation: current.plugins[0].generation + 1,
      enabled_capabilities: body.capabilities ?? [] }];
    return respond(current.plugins[0]);
  }));
  mount(<ExtensionSettings client={new APIClient("read", "/api/v1", "control")} selectedRunID="" selectedWorkspaceID="project-one" />);
  await user.click(screen.getByRole("tab", {name: "插件"}));
  await screen.findByText("尚未导入插件。");
  await user.click(screen.getByRole("button", {name: "导入插件"}));
  const file = new File(["zip"], "first-plugin.zip", { type: "application/zip" });
  Object.defineProperty(file, "arrayBuffer", { value: async () => new TextEncoder().encode("zip").buffer });
  fireEvent.change(screen.getByLabelText("选择 ZIP 文件"), { target: { files: [file] } });
  expect(uploads).toEqual([]);
  const stage = screen.getByRole("button", { name: "导入" });
  expect(stage).toBeEnabled();
  expect(screen.queryByRole("checkbox", { name: /确认将此文件作为不受信任的 Plugin 暂存/ })).not.toBeInTheDocument();
  await user.click(stage);
  await screen.findByRole("alert");
  expect(screen.getByText("first-plugin.zip · 3 bytes")).toBeInTheDocument();
  expect(stage).toBeEnabled();
  await user.click(stage);
  expect(await screen.findByRole("button", { name: "通过审查" })).toBeDisabled();
  expect(uploads[0]).toEqual(uploads[1]);
  expect(reviews).toEqual([]);
  await user.click(screen.getByRole("checkbox", { name: /我已核对.*包指纹/ }));
  await user.click(screen.getByRole("button", { name: "通过审查" }));
  const enable = await screen.findByRole("button", { name: "启用所选功能" });
  expect(enable).toBeDisabled();
  await user.click(within(screen.getByRole("group", { name: "启用哪些功能" })).getByRole("checkbox", { name: "自动化规则" }));
  await user.click(screen.getByRole("checkbox", { name: /我已核对.*包指纹/ }));
  await user.click(enable);
  await within(screen.getByRole("dialog")).findAllByText("已启用");
  expect(reviews).toEqual([
    expect.objectContaining({ action: "approve", confirm_untrusted: true, expected_generation: 1 }),
    expect.objectContaining({ action: "enable", confirm_untrusted: true, capabilities: ["hooks"], expected_generation: 2 }),
  ]);
});

it("stages and reviews LSP explicitly before an actual readonly test, keeping failed query input", async () => {
  const user = userEvent.setup();
  const exactPath = " src/main.ts ";
  let configurations = [] as ReturnType<typeof lspConfiguration>[];
  const probePaths: string[] = [];
  const calls: string[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    const path = url.split("?")[0];
    if (init?.method !== "POST") return respond(path.endsWith("/code-intel") ? { ...emptyLSP, configurations } : inventory());
    calls.push(path);
    if (path.endsWith("/configurations")) {
      const body = JSON.parse(String(init?.body));
      expect(body).toMatchObject({ name: "first-lsp", server_id: "first-lsp" });
      configurations = [{ ...lspConfiguration(), server_name: body.name }];
      return respond(configurations[0]);
    }
    if (path.endsWith("/review")) {
      configurations = [{ ...lspConfiguration(true), server_name: configurations[0].server_name }];
      return respond(configurations[0]);
    }
    probePaths.push(JSON.parse(String(init?.body)).path);
    if (probePaths.length === 1) throw new Error("server unavailable");
    const tested = lspTest();
    tested.result.document_path = exactPath;
    tested.result.items[0].path = exactPath;
    return respond(tested);
  }));
  mount(<ExtensionSettings client={new APIClient("read", "/api/v1", "control")} selectedRunID="" selectedWorkspaceID="project-one" />);
  await user.click(screen.getByRole("tab", {name: "语言服务"}));
  await screen.findByText("尚未添加语言服务。");
  await user.click(screen.getByRole("button", {name: "添加语言服务"}));
  await waitFor(() => expect(screen.getByRole("textbox", { name: "服务 ID" })).toBeEnabled());
  await user.type(screen.getByRole("textbox", { name: "服务 ID" }), "first-lsp");
  expect(screen.getByRole("textbox", { name: "显示名称" })).toHaveAttribute("placeholder", "first-lsp");
  await user.type(screen.getByRole("textbox", { name: "可执行文件绝对路径" }), "C:\\tools\\server.exe");
  await user.type(screen.getByRole("textbox", { name: "可执行文件 SHA-256" }), "a".repeat(64));
  await user.type(screen.getByRole("textbox", { name: "语言 ID" }), "typescript");
  await user.type(screen.getByRole("textbox", { name: "文件后缀（逗号分隔）" }), ".ts");
  expect(calls).toEqual([]);
  await user.click(screen.getByRole("button", { name: "继续审查" }));
  const review = await screen.findByRole("button", { name: "批准并保存" });
  expect(review).toBeDisabled();
  expect(screen.queryByRole("button", { name: "运行测试" })).not.toBeInTheDocument();
  await user.click(screen.getByRole("checkbox", { name: /我已核对来源、语言和指纹/ }));
  await user.click(review);
  const input = await screen.findByRole("textbox", { name: "工作区内相对文件路径" });
  await user.type(input, exactPath);
  expect(calls).toHaveLength(2);
  const probe = screen.getByRole("button", { name: "运行测试" });
  await user.click(probe);
  await screen.findByText("server unavailable");
  expect(input).toHaveValue(exactPath);
  await user.click(probe);
  const result = await screen.findByRole("region", { name: "测试结果" });
  expect(within(result).getByText("成功")).toBeInTheDocument();
  expect(within(result).getByText('main · " src/main.ts ":1:1')).toBeInTheDocument();
  expect(probePaths).toEqual([exactPath, exactPath]);
});

it("disables onboarding when the backend capability object is absent even with a control token", async () => {
  const user = userEvent.setup();
  const readOnly = inventory();
  delete readOnly.onboarding;
  vi.stubGlobal("fetch", vi.fn(async (url: string) => respond(url.includes("/code-intel") ? emptyLSP : readOnly)));
  mount(<ExtensionSettings client={new APIClient("read", "/api/v1", "control")} selectedRunID="" selectedWorkspaceID="project-one" />);
  await screen.findByText(/当前服务不支持添加 MCP 服务/);
  expect(screen.getByRole("button", {name: "添加 MCP 服务"})).toBeDisabled();
  await user.click(screen.getByRole("tab", {name: "插件"}));
  expect(screen.getByRole("button", {name: "导入插件"})).toBeDisabled();
  await user.click(screen.getByRole("tab", {name: "语言服务"}));
  expect(screen.getByRole("button", {name: "添加语言服务"})).toBeDisabled();
  expect(screen.getByText(/使用 LSP 配置文件/)).toBeInTheDocument();
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});

it("allows a first workspace without a Run and isolates inputs when the selected workspace changes", async () => {
  const user = userEvent.setup();
  const extensionInventory = vi.fn().mockResolvedValue(inventory());
  const client = { extensionInventory, codeIntelInventory: vi.fn().mockResolvedValue(emptyLSP), hasExtensionControl: true } as unknown as APIClient;
  mount(<V2ExtensionSettings client={client} threadID="" workspaces={[{ id: "project-one", name: "One", created_at: "2026-10-07T01:00:00Z" },
    { id: "project-two", name: "Two", created_at: "2026-10-07T01:00:00Z" }]} />);
  await user.selectOptions(screen.getByRole("combobox", { name: "工作区" }), "project-one");
  await waitFor(() => expect(extensionInventory).toHaveBeenCalledWith("", expect.any(AbortSignal), "project-one"));
  await waitFor(() => expect(screen.getByRole("button", {name: "添加 MCP 服务"})).toBeEnabled());
  await user.click(screen.getByRole("button", {name: "添加 MCP 服务"}));
  await user.type(screen.getByRole("textbox", { name: "服务 ID" }), "unsaved");
  await user.keyboard("{Escape}");
  await user.selectOptions(screen.getByRole("combobox", { name: "工作区" }), "project-two");
  await waitFor(() => expect(screen.getByRole("button", {name: "添加 MCP 服务"})).toBeEnabled());
  await user.click(screen.getByRole("button", {name: "添加 MCP 服务"}));
  expect(screen.getByRole("textbox", { name: "服务 ID" })).toHaveValue("");
  expect(extensionInventory).toHaveBeenCalledWith("", expect.any(AbortSignal), "project-two");
});

it("uses the only available workspace for a new language server without an extra selection", async () => {
  const user = userEvent.setup();
  const client = { extensionInventory: vi.fn().mockResolvedValue(inventory()), hasExtensionControl: true,
    codeIntelInventory: vi.fn().mockResolvedValue(emptyLSP) } as unknown as APIClient;
  mount(<V2ExtensionSettings client={client} threadID="" initialTab="lsp"
    workspaces={[{ id: "project-one", name: "Solo", created_at: "2026-10-07T01:00:00Z" }]} />);
  await screen.findByText("尚未添加语言服务。");
  await user.click(screen.getByRole("button", { name: "添加语言服务" }));
  const dialog = within(screen.getByRole("dialog"));
  expect(dialog.queryByRole("combobox", { name: "工作区" })).not.toBeInTheDocument();
  expect(dialog.getByText("Solo")).toBeVisible();
  expect(dialog.getByLabelText("服务 ID")).toBeEnabled();
});

it("keeps a pending registration in its chosen workspace and preserves the draft after failure", async () => {
  const user = userEvent.setup();
  let fail!: (reason: Error) => void;
  const registerMCPServer = vi.fn(() => new Promise((_resolve, reject) => { fail = reject; }));
  const client = { extensionInventory: vi.fn().mockResolvedValue(inventory()), hasExtensionControl: true, registerMCPServer } as unknown as APIClient;
  mount(<V2ExtensionSettings client={client} threadID="" workspaces={[{ id: "project-one", name: "One", created_at: "2026-10-07T01:00:00Z" },
    { id: "project-two", name: "Two", created_at: "2026-10-07T01:00:00Z" }]} />);
  const add = screen.getByRole("button", { name: "添加 MCP 服务" });
  await waitFor(() => expect(add).toBeEnabled());
  await user.click(add);
  const picker = screen.getByRole("combobox", { name: "工作区" });
  expect(screen.queryByLabelText("服务 ID")).not.toBeInTheDocument();
  await user.selectOptions(picker, "project-one");
  fireEvent.change(screen.getByLabelText("服务 ID"), { target: { value: "example" } });
  fireEvent.change(screen.getByLabelText("显示名称"), { target: { value: "Example" } });
  fireEvent.change(screen.getByLabelText(/服务器地址/), { target: { value: "https://example.invalid" } });
  await user.click(screen.getByRole("button", { name: "添加服务" }));
  await waitFor(() => expect(picker).toBeDisabled());
  await user.keyboard("{Escape}");
  expect(screen.getByRole("dialog")).toHaveAttribute("aria-busy", "true");
  fail(new Error("registration unavailable"));
  await screen.findByText("registration unavailable");
  expect(picker).toBeEnabled();
  expect(picker).toHaveValue("project-one");
  expect(screen.getByLabelText("服务 ID")).toHaveValue("example");
  expect(registerMCPServer).toHaveBeenCalledTimes(1);
  await user.keyboard("{Escape}");
  expect(add).toHaveFocus();
});

it("keeps manual refresh within an unresolved Run scope instead of reading global LSP state", async () => {
  const user = userEvent.setup();
  const extensionInventory = vi.fn().mockRejectedValue(new Error("scope unavailable"));
  const codeIntelInventory = vi.fn();
  mount(<ExtensionSettings client={{ extensionInventory, codeIntelInventory } as unknown as APIClient} selectedRunID="run-one" />);
  await screen.findByText("scope unavailable");
  expect(screen.queryByText("正在加载扩展…")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "刷新" }));
  await waitFor(() => expect(extensionInventory).toHaveBeenCalledTimes(2));
  expect(codeIntelInventory).not.toHaveBeenCalled();
});

it("creates a project for the first MCP setup without starting a task", async () => {
  const user = userEvent.setup();
  const extensionInventory = vi.fn().mockResolvedValue(inventory());
  const importWorkspace = vi.fn().mockResolvedValue({ workspace: { id: "project-one", name: "Sample" } });
  const client = { extensionInventory, importWorkspace, hasWorkspaceImport: true, hasExtensionControl: true } as unknown as APIClient;
  const onOpenTask = vi.fn();
  mount(<V2ExtensionSettings client={client} threadID="" workspaces={[]} onOpenTask={onOpenTask} />);
  const addProject = await screen.findByRole("button", { name: "添加项目" });
  await user.click(addProject);
  await user.keyboard("{Escape}");
  expect(addProject).toHaveFocus();
  await user.click(addProject);
  await user.click(screen.getByRole("button", { name: "添加文件夹" }));
  await user.type(screen.getByRole("textbox", { name: "项目文件夹路径" }), "C:\\Sample");
  await user.click(screen.getByRole("button", { name: "添加" }));
  await user.click(screen.getByRole("button", { name: "创建项目" }));
  await waitFor(() => expect(extensionInventory).toHaveBeenCalledWith("", expect.any(AbortSignal), "project-one"));
  const addServer = await screen.findByRole("button", { name: "添加 MCP 服务" });
  await waitFor(() => expect(addServer).toHaveFocus());
  await user.keyboard("{Enter}");
  expect(screen.getByRole("textbox", { name: "服务 ID" })).toBeEnabled();
  await user.keyboard("{Escape}");
  expect(addServer).toHaveFocus();
  expect(onOpenTask).not.toHaveBeenCalled();
});

it.each([["", "新建任务"], ["thread-one", "返回任务"]])("labels the MCP task shortcut for thread %s even without a run", async (threadID, label) => {
  const user = userEvent.setup();
  const client = { get: vi.fn().mockResolvedValue({ thread: { id: threadID, workspace_id: "project-one" } }),
    extensionInventory: vi.fn().mockResolvedValue({ ...inventory(), mcp_servers: [mcpServer("enabled")] }) } as unknown as APIClient;
  const onOpenTask = vi.fn();
  mount(<V2ExtensionSettings client={client} threadID={threadID} onOpenTask={onOpenTask} />);
  await user.click(await screen.findByRole("button", { name: "管理 First MCP" }));
  await user.click(screen.getByRole("button", { name: label }));
  expect(onOpenTask).toHaveBeenCalledWith("project-one");
});

it("offers a single way to start when the connection cannot add a project", async () => {
  const user = userEvent.setup();
  const client = { extensionInventory: vi.fn().mockResolvedValue(inventory()), hasExtensionControl: true } as unknown as APIClient;
  const onOpenTask = vi.fn();
  mount(<V2ExtensionSettings client={client} threadID="" workspaces={[]} onOpenTask={onOpenTask} />);
  await user.click(await screen.findByRole("button", {name: "新建任务"}));
  expect(onOpenTask).toHaveBeenCalledTimes(1);
  expect(screen.queryByRole("button", {name: /添加/})).not.toBeInTheDocument();
  expect(screen.queryByText(/当前任务的调用记录/)).not.toBeInTheDocument();
});

it("keeps pending and current language configuration in one entry without hiding either review", async () => {
  const user = userEvent.setup();
  let fail!: (error: Error) => void;
  const testCodeIntelConfiguration = vi.fn(() => new Promise((_resolve, reject) => { fail = reject; }));
  const client = { extensionInventory: vi.fn().mockResolvedValue(inventory()), hasExtensionControl: true, testCodeIntelConfiguration,
    codeIntelInventory: vi.fn().mockResolvedValue({ ...emptyLSP, configurations: [lspConfiguration(true), lspConfiguration()] }) } as unknown as APIClient;
  mount(<V2ExtensionSettings client={client} threadID="" workspaces={[]} initialTab="lsp" />);
  await user.click(await screen.findByRole("button", {name: "审查 First LSP"}));
  expect(screen.getByRole("button", {name: "批准并保存"})).toBeDisabled();
  await user.click(screen.getByRole("tab", {name: "当前配置"}));
  expect(screen.getByRole("button", {name: "运行测试"})).toBeDisabled();
  const path = screen.getByLabelText("工作区内相对文件路径");
  await user.type(path, "src/app.ts");
  await user.click(screen.getByRole("button", { name: "运行测试" }));
  await user.click(screen.getByRole("tab", { name: "待审查" }));
  const confirm = screen.getByRole("checkbox", { name: /我已核对来源/ });
  expect(confirm).toBeDisabled();
  fail(new Error("test unavailable"));
  await waitFor(() => expect(confirm).toBeEnabled());
  await user.click(screen.getByRole("tab", { name: "当前配置" }));
  expect(screen.getByText("test unavailable")).toBeVisible();
  expect(path).toHaveValue("src/app.ts");
  expect(document.querySelector("details")).toBeNull();
});
