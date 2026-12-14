import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { APIClient } from "../../api/client";
import { LocaleProvider } from "../../lib/locale";
import { V2Settings } from "./settings";
import type { V2SettingsSection } from "./sidebar";
import { useConnectionStore } from "../../state/connection";

function mount(client: Partial<APIClient>, section: V2SettingsSection, threadID = "", desktop = false) {
  window.localStorage.setItem("universal-code.locale.v1", "zh-CN");
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  const view = (currentSection: V2SettingsSection) => <QueryClientProvider client={queryClient}><LocaleProvider>
    <V2Settings client={{ extensionInventory: vi.fn().mockResolvedValue(emptyExtensions), ...client } as APIClient} desktop={desktop} onOpenHistory={vi.fn()}
      onSelectSection={vi.fn()} section={currentSection} threadID={threadID} workspaces={[]} />
  </LocaleProvider></QueryClientProvider>;
  const rendered = render(view(section));
  return { ...rendered, queryClient,
    rerenderSection: (next: V2SettingsSection) => rendered.rerender(view(next)) };
}

const emptyExtensions = { mcp_servers: [], mcp_calls: [], plugins: [], workspace_id: "workspace-one" };
const emptyCodeIntel = { servers: [], qualifications: [] };

describe("shared advanced settings", () => {
  beforeEach(() => window.localStorage.clear());
  afterEach(() => useConnectionStore.getState().disconnect());

  it("opens extensions in the active draft project, with a way to browse all workspaces", async () => {
    const user = userEvent.setup();
    const extensionInventory = vi.fn().mockResolvedValue(emptyExtensions);
    const client = { extensionInventory } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient()}><LocaleProvider>
      <V2Settings client={client} onOpenHistory={vi.fn()} onSelectSection={vi.fn()} section="mcp"
        threadID="" draftWorkspaceID="workspace-one" workspaces={[
          { id: "workspace-two", name: "Two", created_at: "2026-12-12" },
          { id: "workspace-one", name: "One", created_at: "2026-12-14" }]} />
    </LocaleProvider></QueryClientProvider>);
    const picker = await screen.findByRole("combobox", { name: "工作区" });
    expect(picker).toHaveValue("workspace-one");
    expect(extensionInventory).toHaveBeenCalledExactlyOnceWith("", expect.any(AbortSignal), "workspace-one");
    await user.selectOptions(picker, "");
    expect(extensionInventory).toHaveBeenLastCalledWith("", expect.any(AbortSignal));
  });

  it("resolves the current Thread before reading its extension scope", async () => {
    const get = vi.fn().mockResolvedValue({ thread: { id: "thread-one", title: "Current task" },
      active_run: { id: "run-one" }, last_run: { id: "old-run" } });
    const extensionInventory = vi.fn().mockResolvedValue(emptyExtensions);
    const codeIntelInventory = vi.fn().mockResolvedValue(emptyCodeIntel);
    mount({ get, extensionInventory, codeIntelInventory }, "extensions", "thread-one");
    await userEvent.click(await screen.findByRole("tab", { name: "语言服务" }));
    await waitFor(() => expect(codeIntelInventory).toHaveBeenCalledWith("workspace-one", expect.any(AbortSignal)));
    expect(get).toHaveBeenCalledWith("/threads/thread-one", {}, expect.any(AbortSignal));
    expect(extensionInventory).toHaveBeenCalledWith("run-one", expect.any(AbortSignal));
    expect(extensionInventory).not.toHaveBeenCalledWith("", expect.anything());
  });

  it("does not silently fall back to global extension scope when the selected Thread fails to load", async () => {
    const extensionInventory = vi.fn();
    const codeIntelInventory = vi.fn();
    mount({ get: vi.fn().mockRejectedValue(new Error("not found")), extensionInventory, codeIntelInventory },
      "extensions", "missing-thread");
    expect(await screen.findByRole("alert")).toHaveTextContent("无法确定当前任务的扩展范围");
    expect(extensionInventory).not.toHaveBeenCalled();
    expect(codeIntelInventory).not.toHaveBeenCalled();
  });

  it("keeps the old plugins address mapped to the real global inventory when no task is selected", async () => {
    const extensionInventory = vi.fn().mockResolvedValue(emptyExtensions);
    const codeIntelInventory = vi.fn().mockResolvedValue(emptyCodeIntel);
    mount({ extensionInventory, codeIntelInventory }, "plugins");
    await waitFor(() => expect(extensionInventory).toHaveBeenCalledWith("", expect.any(AbortSignal)));
    expect(screen.getByRole("tab", {name: "插件"})).toHaveAttribute("aria-selected", "true");
    expect(codeIntelInventory).not.toHaveBeenCalled();
  });

  it("requires explicit untrusted registration before web installation and keeps its key on retry", async () => {
    const user = userEvent.setup();
    const installSkillPackage = vi.fn().mockRejectedValueOnce(new Error("response unavailable"))
      .mockResolvedValueOnce({});
    mount({ hasSkillInstallation: true, installSkillPackage, listSkillPackages: vi.fn().mockResolvedValue({ items: [] }) }, "skills");
    await user.click(screen.getByRole("button", { name: "导入技能" }));
    const file = new File(["zip"], "review.zip", { type: "application/zip" });
    Object.defineProperty(file, "arrayBuffer", { value: async () => new TextEncoder().encode("zip").buffer });
    expect(screen.getByLabelText("选择 ZIP 文件")).not.toBeVisible();
    expect(screen.getByRole("button", { name: "选择 ZIP 文件" })).toBeEnabled();
    fireEvent.change(screen.getByLabelText("选择 ZIP 文件"), { target: { files: [file] } });
    expect(installSkillPackage).not.toHaveBeenCalled();
    const install = screen.getByRole("button", { name: "导入" });
    expect(install).toBeDisabled();
    await user.click(screen.getByRole("checkbox", { name: /允许上传并以未受信任状态导入到 Code/ }));
    await user.click(install);
    await screen.findByText("response unavailable");
    await user.click(install);
    await screen.findByText("技能已安装。");
    expect(installSkillPackage).toHaveBeenCalledTimes(2);
    expect(installSkillPackage.mock.calls[0]).toEqual(installSkillPackage.mock.calls[1]);
    expect(installSkillPackage.mock.calls[0][0]).toEqual({ version: "skill_package_installation.v1",
      archive_base64: btoa("zip"), surface: "code", confirm_untrusted: true });
    expect(install).not.toBeInTheDocument();
  });

  it("keeps read-only installation closed while the desktop preview remains available", async () => {
    const user = userEvent.setup();
    const installSkillPackage = vi.fn();
    mount({ hasSkillInstallation: false, installSkillPackage }, "skills", "", true);
    expect(screen.getByText(/安装和管理技能需要管理权限/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "预览技能" }));
    expect(screen.getByRole("dialog", { name: "预览技能" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "安装" })).not.toBeInTheDocument();
    expect(installSkillPackage).not.toHaveBeenCalled();
  });

  it("lists registered Skill packages and gates removal behind explicit confirmation", async () => {
    const user = userEvent.setup();
    const item = { skill: "review.helper@1.0.0", surface: "code", profiles: ["review"],
      surfaces: ["code"], phases: ["deliver"], roles: ["root"], user_invocable: true,
      model_invocable: false, explicit_only: true, tool_dependencies: ["read_file"],
      content_sha256: "a".repeat(64), content_bytes: 24, content_token_upper_bound: 24,
      archive_sha256: "b".repeat(64), package_fingerprint: "c".repeat(64), archive_bytes: 512,
      uncompressed_bytes: 256, entry_count: 2, trust_class: "operator_installed_untrusted",
      risk_codes: [], status: "installed", object_verified: false, operator_confirmed: true,
      import_command_execution: false, import_network_access: false,
      import_provider_calls: false, run_selection_authorized: false,
      context_injection_authorized: false, tool_capability_grant: false,
      content_body_exposed: false, installed_by: "operator",
      created_at: "2026-10-15T00:00:00Z", completed_at: "2026-10-15T00:00:01Z" };
    const inventory = { protocol_version: "skill_package_inventory.v1", capability_grant: false,
      surface: "", profile: "", include_removed: false, items: [item], returned_count: 1,
      unverified_count: 1 };
    const listSkillPackages = vi.fn().mockResolvedValue(inventory);
    const removeSkillPackage = vi.fn().mockResolvedValue({});
    mount({ hasSkillInstallation: true, listSkillPackages, removeSkillPackage }, "skills");
    expect(await screen.findByText("review.helper@1.0.0")).toBeInTheDocument();
    expect(listSkillPackages).toHaveBeenCalledWith({ includeRemoved: false }, expect.any(AbortSignal));
    expect(screen.getByText(/包内容暂不可读/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /移除 review.helper/ }));
    const remove = screen.getByRole("button", { name: "移除" });
    expect(remove).toBeDisabled();
    await user.click(screen.getByRole("checkbox", { name: /确认移除此技能/ }));
    await user.click(remove);
    await screen.findByText(/已移除 review.helper/);
    expect(removeSkillPackage).toHaveBeenCalledTimes(1);
    expect(removeSkillPackage.mock.calls[0][0]).toEqual({
      protocol_version: "skill_package_removal_request.v1", skill: "review.helper@1.0.0",
      confirm_remove: true,
    });
    expect(removeSkillPackage.mock.calls[0][1]).toMatch(/^skill-package-remove-/u);
  });

  it("lists skill plugins directly and keeps publisher and history reads lazy", async () => {
    const user = userEvent.setup();
    const listSkillPackages = vi.fn().mockResolvedValue({ items: [] });
    const listSkillCatalogPublishers = vi.fn().mockResolvedValue({ publishers: [] });
    const reviewPluginInstallation = vi.fn();
    mount({ hasSkillInstallation: true, hasExtensionControl: true, listSkillPackages, listSkillCatalogPublishers, reviewPluginInstallation,
      extensionInventory: vi.fn().mockResolvedValue({ ...emptyExtensions, plugins: [
        { id: "plugin-one", manifest: { name: "New skill", capabilities: ["skills"] }, state: "staged", enabled_capabilities: [],
          source: { kind: "upload", uri: "upload" }, generation: 1, package_fingerprint: "a".repeat(64) },
        { id: "plugin-two", manifest: { name: "Other plugin", capabilities: ["hooks"] } },
      ] }) }, "skills");
    await user.click(await screen.findByRole("button", { name: "审查 New skill" }));
    expect(screen.queryByText("Other plugin")).not.toBeInTheDocument();
    expect(screen.getByRole("button", {name: "通过审查"})).toBeDisabled();
    expect(listSkillCatalogPublishers).not.toHaveBeenCalled();
    expect(reviewPluginInstallation).not.toHaveBeenCalled();
    expect(listSkillPackages).toHaveBeenCalledTimes(1);
    await user.keyboard("{Escape}");
    await user.click(screen.getByRole("tab", {name: "移除记录"}));
    await screen.findByText("暂无移除记录。");
    expect(listSkillPackages).toHaveBeenLastCalledWith({ includeRemoved: true }, expect.any(AbortSignal));
    await user.click(screen.getByRole("tab", {name: "发布者信任"}));
    await screen.findByText("尚未添加发布者。");
    expect(listSkillCatalogPublishers).toHaveBeenCalledTimes(1);
    expect(document.querySelector("details")).toBeNull();
  });

  it("keeps the Skill registry closed on a read-only web connection", async () => {
    const listSkillPackages = vi.fn();
    mount({ hasSkillInstallation: false, listSkillPackages }, "skills");
    expect(await screen.findByText(/安装和管理技能需要管理权限/)).toBeInTheDocument();
    expect(listSkillPackages).not.toHaveBeenCalled();
  });

  it("shows one conversation default and opens model pricing on demand", async () => {
    const user = userEvent.setup();
    const providerCredentialStatuses = vi.fn().mockResolvedValue({ items: [] });
    const selectModelRoute = vi.fn().mockResolvedValue({});
    const importPriceSnapshot = vi.fn().mockResolvedValue({});
    const { queryClient } = mount({ hasModelControl: true, hasControl: true, hasProviderCredentials: true,
      providerCredentialStatuses, selectModelRoute, importPriceSnapshot,
      availableModelRoutes: vi.fn().mockResolvedValue({ routes: ["one", "two"].map((model) => ({
        provider_id: "sample", provider_name: "Sample", model, selectable: true, default_for_routes: model === "one" ? ["code"] : [],
      })) }),
      modelAvailability: vi.fn().mockResolvedValue({ providers: [{ name: "sample", status: "available",
        models: ["one", "two"], harnesses: [] }], routes: [
        { name: "code", provider: "sample", model: "one", available: true, harness_ready: true },
        { name: "review", provider: "sample", model: "one", available: true, harness_ready: true },
      ] }), listPriceSnapshots: vi.fn().mockResolvedValue({ items: [] }) }, "models");
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");
    expect(screen.queryByRole("textbox", { name: "价格文档" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "保存新对话默认模型" })).not.toBeInTheDocument();
    await user.selectOptions(await screen.findByRole("combobox", { name: "新对话默认模型" }), "sample/two");
    expect(screen.queryByRole("combobox", { name: "review 模型路由" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "保存新对话默认模型" }));
    await waitFor(() => expect(selectModelRoute).toHaveBeenCalledWith("code", {
      version: "model_route_control.v1", provider: "sample", model: "two" }));
    await waitFor(() => expect(invalidate).toHaveBeenCalledWith({
      queryKey: ["v2", "models", "available-routes"],
    }));
    await user.click(screen.getByRole("button", { name: "模型价格" }));
    expect(screen.getByRole("dialog", { name: "模型价格" })).toBeVisible();
    fireEvent.change(screen.getByRole("textbox", { name: "价格文档" }), { target: { value: '{"source":"review"}' } });
    await user.click(screen.getByRole("button", { name: "导入价格表" }));
    await waitFor(() => expect(importPriceSnapshot).toHaveBeenCalledWith({ version: "price_snapshot.v1",
      document: '{"source":"review"}' }, expect.any(String)));
    expect(providerCredentialStatuses).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("heading", { name: "系统凭证" })).not.toBeInTheDocument();
  });

  it("opens model preferences from an old settings address", async () => {
    mount({ modelAvailability: vi.fn().mockResolvedValue({ providers: [], routes: [] }),
      listPriceSnapshots: vi.fn().mockResolvedValue({ items: [] }) }, "advanced-models");
    expect(screen.getByRole("heading", { name: "模型", level: 1 })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "模型偏好" })).toBeVisible();
    await waitFor(() => expect(screen.getByRole("button", { name: "模型诊断" })).toBeEnabled());
    expect(screen.getByRole("button", { name: "模型价格" })).toBeVisible();
  });

  it("shows the old advanced address while preserving an unsaved provider draft", async () => {
    const user = userEvent.setup();
    const { rerenderSection } = mount({ hasProviderDefinitions: true, hasModelControl: true,
      providerDefinitions: vi.fn().mockResolvedValue({ providers: [] }),
      modelAvailability: vi.fn().mockResolvedValue({ providers: [], routes: [] }),
      listPriceSnapshots: vi.fn().mockResolvedValue({ items: [] }) }, "models");
    await user.click(screen.getByRole("button", { name: /DeepSeek/ }));
    const displayName = await screen.findByRole("textbox", { name: "显示名称" });
    await user.clear(displayName);
    await user.type(displayName, "尚未保存的名称");
    rerenderSection("advanced-models");
    expect(screen.getByRole("textbox", { name: "显示名称" })).toHaveValue("尚未保存的名称");
    expect(screen.getAllByRole("heading", { level: 1 })).toHaveLength(1);
    await user.click(screen.getByRole("button", { name: "返回模型目录" }));
    expect(await screen.findByRole("region", { name: "模型偏好" })).toBeVisible();
  });

  it("uses existing local Record preferences without making a service request", async () => {
    const user = userEvent.setup();
    mount({}, "records");
    await user.click(screen.getByRole("button", { name: "紧凑" }));
    await user.click(screen.getByRole("button", { name: "完整诊断" }));
    expect(window.localStorage.getItem("universal-code.ui-density")).toBe("compact");
    expect(document.documentElement.dataset.universalCodeDensity).toBe("compact");
    expect(window.localStorage.getItem("universal-code.run-navigation.v1")).toBe("diagnostic");
  });

  it("reports unknown versions on health failure instead of displaying a fabricated development version", async () => {
    const safeWebReadiness = vi.fn();
    mount({ health: vi.fn().mockRejectedValue(new Error("offline")), safeWebReadiness }, "about");
    expect(await screen.findByRole("alert")).toHaveTextContent("版本未知");
    expect(screen.queryByText("dev")).not.toBeInTheDocument();
    expect(safeWebReadiness).not.toHaveBeenCalled();
  });

  it("clears only the web interface connection and its cache without sending a task stop", async () => {
    const user = userEvent.setup();
    useConnectionStore.setState({ token: "test-read-connection", controlToken: "test-control-connection" });
    const interruptThread = vi.fn();
    const controlRunLifecycle = vi.fn();
    const { queryClient } = mount({ health: vi.fn().mockResolvedValue({ status: "ok", app_version: "test",
      api_version: "api.v1", schema_version: 157 }), interruptThread, controlRunLifecycle }, "about");
    queryClient.setQueryData(["test-connection-cache"], { id: "saved" });
    await screen.findByText(/· test$/u);
    expect(screen.getByText(/任务仍在服务端运行/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "断开连接" }));
    expect(queryClient.getQueryData(["test-connection-cache"])).toBeUndefined();
    expect(useConnectionStore.getState().token).toBe("");
    expect(useConnectionStore.getState().controlToken).toBe("");
    expect(interruptThread).not.toHaveBeenCalled();
    expect(controlRunLifecycle).not.toHaveBeenCalled();
  });

  it("does not offer web disconnection in the native settings surface", async () => {
    mount({ health: vi.fn().mockResolvedValue({ status: "ok", app_version: "native-test",
      api_version: "api.v1", schema_version: 157 }) }, "about", "", true);
    await screen.findByText(/· native-test$/u);
    expect(screen.queryByRole("button", { name: "断开连接" })).not.toBeInTheDocument();
  });
});
