import { useEffect, useRef, useState } from "react";
import { useIsMutating, useQuery } from "@tanstack/react-query";
import { Plus, RefreshCw } from "lucide-react";
import type { APIClient } from "../api/client";
import type { HealthView, WorkspaceView } from "../api/types";
import { useLocale } from "../lib/locale";
import { isBuiltinComputerUseServer } from "../api/computer-use";
import { formatBytes } from "../lib/format";
import { desktopWorkspaceImportEnabled } from "../lib/desktop-bridge";
import { ProjectDialog } from "../v2/components/workspace-start";
import { SettingsTabs } from "../v2/components/settings-ui";
import { HookDiagnostics } from "./plugin-lifecycle";
import { extensionChange, ExtensionDialog, ExtensionRow, InfoList, stateLabel } from "./extension-ui";
import { MCPManager, PluginManager, PluginRow } from "./extension-management";
import { UniversalCodeBrand } from "./universal-code-brand";
import { MCPRegistrationForm, PluginImportForm } from "./extension-onboarding";
import { LanguageManager, LSPConfigurationForm, languageEntries } from "./lsp-onboarding";

export { WebSkillInstall } from "./native-skill-import";
export { readDensity, persistDensity, type Density } from "../lib/ui-density";

export function ShortcutSettings() {
  const { t } = useLocale();
  return <section className="settings-page-section">
    <h1>{t("键盘快捷键", "Keyboard shortcuts")}</h1>
    <dl className="shortcut-list">
      <div><dt>{t("命令面板", "Command palette")}</dt><dd><kbd>Ctrl</kbd><kbd>K</kbd></dd></div>
      <div><dt>{t("关闭对话框或预览", "Close dialog or preview")}</dt><dd><kbd>Esc</kbd></dd></div>
      <div><dt>{t("选择上一项", "Select previous item")}</dt><dd><kbd>↑</kbd></dd></div>
      <div><dt>{t("选择下一项", "Select next item")}</dt><dd><kbd>↓</kbd></dd></div>
      <div><dt>{t("确认当前操作", "Confirm current action")}</dt><dd><kbd>Enter</kbd></dd></div>
    </dl>
  </section>;
}

export function AboutSettings({ desktop, health }: { desktop: boolean; health: HealthView }) {
  const { t } = useLocale();
  return <section className="v2-settings-section v2-about">
    <UniversalCodeBrand className="v2-about-mark" variant="icon" />
    <div><h2>Universal-Code</h2>
      <span>{desktop ? t("桌面端", "Desktop") : t("网页端", "Web")} · {health.app_version}</span></div>
  </section>;
}

type ExtensionTab = "mcp" | "lsp" | "plugins";
type ExtensionPanel = { kind: "add" } | { kind: ExtensionTab | "call"; id: string };

export function ExtensionSettings({ client, selectedRunID, selectedWorkspaceID = "", workspaces: availableWorkspaces = [], onOpenTask,
  initialTab = "mcp", allowWorkspaceSelection = false }: {
  client: APIClient;
  selectedRunID: string;
  selectedWorkspaceID?: string;
  workspaces?: WorkspaceView[];
  onOpenTask?: (workspaceID?: string) => void;
  initialTab?: ExtensionTab;
  allowWorkspaceSelection?: boolean;
}) {
  const { t, locale } = useLocale();
  const [tab, setTab] = useState<string>(initialTab);
  const [projectOpen, setProjectOpen] = useState(false);
  const [added, setAdded] = useState<WorkspaceView>();
  const addButton = useRef<HTMLButtonElement>(null);
  const focusAfterCreate = useRef(false);
  const busy = useIsMutating({ mutationKey: extensionChange }) > 0;
  const workspaces = added && !availableWorkspaces.some((item) => item.id === added.id) ?
    [added, ...availableWorkspaces] : availableWorkspaces;
  const [workspaceID, setWorkspaceID] = useState(selectedWorkspaceID);
  const [panel, setPanel] = useState<ExtensionPanel>();
  const [addWorkspaceID, setAddWorkspaceID] = useState("");
  const inventory = useQuery({
    queryKey: ["extensions", selectedRunID, workspaceID],
    queryFn: ({ signal }) => workspaceID ? client.extensionInventory(selectedRunID, signal, workspaceID)
      : client.extensionInventory(selectedRunID, signal),
  });
  const scope = workspaceID || (selectedRunID ? inventory.data?.workspace_id ?? "" : "");
  const canReadLanguage = tab === "lsp" && (!selectedRunID || Boolean(scope));
  const codeIntel = useQuery({
    queryKey: ["code-intel", scope],
    queryFn: ({ signal }) => client.codeIntelInventory(scope, signal),
    enabled: canReadLanguage,
  });
  const onboarding = inventory.data?.onboarding;
  const addingMCP = Boolean(client.hasExtensionControl && onboarding?.mcp_registration);
  const addingLSP = Boolean(client.hasExtensionControl && onboarding?.lsp_configuration);
  const addingPlugin = Boolean(client.hasExtensionControl && onboarding?.plugin_import);
  const canAdd = tab === "mcp" ? addingMCP : tab === "lsp" ? addingLSP : addingPlugin;
  const addTitle = tab === "mcp" ? t("添加 MCP 服务", "Add MCP server") : tab === "lsp" ?
    t("添加语言服务", "Add language server") : t("导入插件", "Import plugin");
  const loading = inventory.isLoading || (canReadLanguage && codeIntel.isLoading);
  const refreshing = inventory.isFetching || (canReadLanguage && codeIntel.isFetching);
  useEffect(() => {
    if (!focusAfterCreate.current || inventory.isPending) return;
    focusAfterCreate.current = false;
    addButton.current?.focus();
  }, [added, inventory.isPending]);
  const workspaceName = (id: string) => workspaces.find((item) => item.id === id)?.name || id;
  const needsWorkspace = tab !== "plugins" && !scope;
  const noWorkspace = needsWorkspace && (!allowWorkspaceSelection || !workspaces.length);
  const canCreateProject = allowWorkspaceSelection && (client.hasWorkspaceImport || desktopWorkspaceImportEnabled());
  const close = () => setPanel(undefined);
  const scopePicker = allowWorkspaceSelection && workspaces.length > 0 ?
    <label className="extension-scope-picker">{t("工作区", "Workspace")}
      <select value={workspaceID} onChange={(event) => { close(); setWorkspaceID(event.target.value); }}>
        <option value="">{t("全部工作区", "All workspaces")}</option>
        {workspaces.map((workspace) => <option key={workspace.id} value={workspace.id}>{workspace.name}</option>)}
      </select>
    </label> : scope ? <span className="extension-note">{workspaceName(scope)}</span> : null;
  const services = inventory.data?.mcp_servers ?? [];
  const calls = inventory.data?.mcp_calls ?? [];
  const plugins = inventory.data?.plugins ?? [];
  const languages = languageEntries(codeIntel.data);
  const mcp = panel?.kind === "mcp" && services.find((item) => item.id === panel.id);
  const plugin = panel?.kind === "plugins" && plugins.find((item) => item.id === panel.id);
  const language = panel?.kind === "lsp" && languages.find((item) => item.key === panel.id);
  const call = panel?.kind === "call" && calls.find((item) => item.id === panel.id);
  const taskButton = (workspace?: string) => onOpenTask && <button className="v2-settings-button" type="button"
    disabled={busy} onClick={() => onOpenTask(workspace)}>
    {allowWorkspaceSelection ? t("新建任务", "New task") : t("返回任务", "Return to task")}
  </button>;
  const content = mcp ? <MCPManager client={client} server={mcp} workspace={workspaceName(mcp.workspace_id)}
    credentialCapability={onboarding?.mcp_credentials} taskButton={taskButton(mcp.workspace_id)} />
    : plugin ? <PluginManager client={client} installation={plugin} />
    : language ? <LanguageManager client={client} entry={language} enabled={addingLSP}
      workspace={workspaceName(language.workspaceID)} />
    : call ? <InfoList items={[
      [t("服务", "Server"), call.server_id], [t("结果", "Result"), stateLabel(call.status, t)],
      [t("错误", "Error"), call.error_code], [t("完成时间", "Completed"), new Date(call.completed_at).toLocaleString(locale)],
      [t("结果大小", "Result size"), formatBytes(call.result_bytes) + (call.truncated ? t("（已截断）", " (truncated)") : "")],
      [t("任务执行 ID", "Run ID"), call.run_id], [t("能力指纹", "Capability fingerprint"), <code>{call.capability_fingerprint}</code>],
    ]} /> : null;
  const error = inventory.error || (canReadLanguage && codeIntel.error);
  const workspaceControl = scopePicker && <div className="extension-tools">{scopePicker}</div>;
  const selectedWorkspace = scope || addWorkspaceID;
  const chooseWorkspace = needsWorkspace && workspaces.length > 1;
  const managementUnavailable = inventory.data && !canAdd;
  return <>
    <header className="v2-settings-heading">
      <h1>{t("扩展", "Extensions")}</h1>
      <div className="v2-settings-actions">
        <button className="v2-settings-button" disabled={refreshing}
          onClick={() => { void inventory.refetch(); if (canReadLanguage) void codeIntel.refetch(); }} type="button">
          <RefreshCw aria-hidden="true" className={refreshing ? "spin" : ""} size={15} />{t("刷新", "Refresh")}
        </button>
        {!noWorkspace && <button className="v2-settings-button is-primary" ref={addButton} disabled={!canAdd}
          onClick={() => { setAddWorkspaceID(workspaces.length === 1 ? workspaces[0].id : ""); setPanel({ kind: "add" }); }} type="button">
          <Plus aria-hidden="true" size={15} />{addTitle}
        </button>}
      </div>
    </header>
    <SettingsTabs label={t("扩展类型", "Extension type")} value={tab} onChange={setTab} items={[
      { id: "mcp", label: t("MCP 服务", "MCP servers"), content: <>
        {workspaceControl}
        {services.map((server) => <ExtensionRow key={server.id} name={server.name} state={server.state}
          description={[isBuiltinComputerUseServer(server) && t("应用内置", "Built in"),
            !scope && workspaceName(server.workspace_id), server.health !== "unknown" && stateLabel(server.health, t),
            server.health_message].filter(Boolean).join(" · ")}
          action={client.hasExtensionControl && server.state === "staged" ? t("审查", "Review") : undefined}
          onOpen={() => setPanel({ kind: "mcp", id: server.id })} />)}
        {inventory.data && !services.length && !noWorkspace && <p className="extension-empty-message">{t("尚未添加 MCP 服务。", "No MCP servers added.")}</p>}
        {selectedRunID && inventory.data && <section className="v2-settings-section extension-calls">
          <h2>{t("当前任务的调用记录", "Calls in this task")}</h2>
          {calls.map((item) => <ExtensionRow key={item.id} name={item.tool_name} state={item.status}
            description={item.server_id + " · " + new Date(item.completed_at).toLocaleString(locale)}
            action={t("详情", "Details")} onOpen={() => setPanel({ kind: "call", id: item.id })} />)}
          {!calls.length && <p className="extension-note">{t("本次任务还没有调用 MCP 工具。", "No MCP tools called in this task.")}</p>}
        </section>}
      </> },
      { id: "lsp", label: t("语言服务", "Language servers"), content: <>
        {workspaceControl}
        {languages.map((entry) => <ExtensionRow key={entry.key} name={entry.name} state={entry.state}
          description={[!scope && workspaceName(entry.workspaceID), entry.languages].filter(Boolean).join(" · ")}
          action={addingLSP && entry.configuration ? entry.configuration.review_state === "reviewed" ? t("测试", "Test") : t("审查", "Review") : t("详情", "Details")}
          onOpen={() => setPanel({ kind: "lsp", id: entry.key })} />)}
        {codeIntel.data && !languages.length && !noWorkspace && <p className="extension-empty-message">{t("尚未添加语言服务。", "No language servers added.")}</p>}
      </> },
      { id: "plugins", label: t("插件", "Plugins"), content: <>
        {onboarding?.hook_diagnostics && <div className="extension-tools">
          {scopePicker}
          <HookDiagnostics client={client} runID={selectedRunID} workspaceID={scope} key={scope} />
        </div>}
        {plugins.map((installation) => <PluginRow client={client} installation={installation} key={installation.id}
          lifecycle={onboarding?.plugin_lifecycle} onOpen={() => setPanel({ kind: "plugins", id: installation.id })} />)}
        {inventory.data && !plugins.length && <p className="extension-empty-message">{t("尚未导入插件。", "No plugins imported.")}</p>}
      </> },
    ]} />
    {loading && <p className="extension-note" role="status">{t("正在加载扩展…", "Loading extensions…")}</p>}
    {error && <p role="alert" className="inline-warning">{error.message}</p>}
    {managementUnavailable && <p className="extension-note" role="status">{!client.hasExtensionControl ?
      t("当前连接仅可查看扩展。", "This connection has read-only access to extensions.") : tab === "lsp" ?
      t("当前服务不支持在此配置语言服务。使用 LSP 配置文件时，请直接编辑该文件。",
        "This service does not support setup here. If you use an LSP configuration file, edit it directly.")
      : tab === "mcp" ? t("当前服务不支持添加 MCP 服务。", "This service does not support adding MCP servers.")
      : t("当前服务不支持导入插件。", "This service does not support plugin imports.")}</p>}
    {noWorkspace && canAdd && !loading && <div className="extension-tools">
      <span role="status" className="extension-note">{tab === "mcp" ?
        t("添加 MCP 服务需要先选择项目。", "Choose a project before adding an MCP server.") :
        t("添加语言服务需要先选择项目。", "Choose a project before adding a language server.")}</span>
      {canCreateProject ? <button className="v2-settings-button is-primary" type="button" onClick={() => setProjectOpen(true)}>
        <Plus aria-hidden="true" size={15} />{t("添加项目", "Add project")}
      </button> : taskButton()}
    </div>}
    {projectOpen && <ProjectDialog client={client} onClose={() => setProjectOpen(false)}
      onSaved={(workspace) => { focusAfterCreate.current = true; setAdded(workspace); setWorkspaceID(workspace.id); }} />}
    {panel && <ExtensionDialog onClose={close} title={mcp ? mcp.name : plugin ? plugin.manifest.name :
      language ? language.name : call ? call.tool_name : addTitle}>
      {panel.kind === "add" ? <>
        {chooseWorkspace && <div className="extension-form">
          <label>{t("工作区", "Workspace")}<select value={addWorkspaceID} disabled={busy} onChange={(event) => setAddWorkspaceID(event.target.value)}>
            <option value="">{t("选择工作区", "Choose a workspace")}</option>
            {workspaces.map((workspace) => <option key={workspace.id} value={workspace.id}>{workspace.name}</option>)}
          </select></label>
        </div>}
        {!chooseWorkspace && selectedWorkspace && tab !== "plugins" && <InfoList items={[[t("工作区", "Workspace"), workspaceName(selectedWorkspace)]]} />}
        {tab === "plugins" && <PluginImportForm client={client} enabled={addingPlugin} sourceEnabled={Boolean(addingPlugin && onboarding?.plugin_source_import)}
          onAdded={(id) => setPanel({ kind: "plugins", id })} />}
        {tab === "mcp" && selectedWorkspace && <MCPRegistrationForm key={selectedWorkspace} client={client} enabled={addingMCP}
          runID={selectedRunID} workspaceID={selectedWorkspace} onAdded={(id) => setPanel({ kind: "mcp", id })} />}
        {tab === "lsp" && selectedWorkspace && <LSPConfigurationForm key={selectedWorkspace} client={client} enabled={addingLSP}
          workspaceID={selectedWorkspace} onAdded={(id) => setPanel({ kind: "lsp", id })} />}
      </> : content ?? <p role="alert">{t("未找到该项，请关闭后刷新列表。", "Item unavailable. Close and refresh the list.")}</p>}
    </ExtensionDialog>}
  </>;
}
