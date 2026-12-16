import { useState } from "react";
import { useIsFetching, useQuery, useQueryClient } from "@tanstack/react-query";
import type { APIClient } from "../../api/client";
import type { ThreadDetailView, WorkspaceView } from "../../api/types";
import { Plus, RefreshCw } from "lucide-react";
import { SettingsDialog, SettingsTabs } from "./settings-ui";
import { FontLicenseControl } from "./font-license-control";
import { DesktopSkillPreviewDialog } from "../../components/desktop-skill-preview";
import { SkillPackageRegistry, type SkillPackageRegistrySource } from "../../components/skill-package-registry";
import { SkillCatalogTrust } from "../../components/skill-catalog-trust";
import { listDesktopSkillPackages, removeDesktopSkillPackage } from "../../lib/desktop-bridge";
import { SafeWebReadinessPanel } from "../../components/safe-web-readiness";
import { AboutSettings, ExtensionSettings, WebSkillInstall, persistDensity, readDensity,
  type Density } from "../../components/shared-settings-panels";
import { applyRunNavigationMode, readRunNavigationMode, type RunNavigationMode } from "../../lib/run-navigation";
import { v2QueryKeys } from "../query-keys";
import { useConnectionStore } from "../../state/connection";
import { useLocale } from "../../lib/locale";
import { SegmentedControl } from "../../components/segmented-control";
import "./advanced-settings.css";

export function V2ExtensionSettings({ client, threadID, workspaces = [], onOpenTask, initialTab = "mcp", draftWorkspaceID }: {
  client: APIClient; threadID: string; workspaces?: WorkspaceView[]; onOpenTask?: (workspaceID?: string) => void;
  initialTab?: "mcp" | "lsp" | "plugins";
  draftWorkspaceID?: string;
}) {
  const { t } = useLocale();
  const thread = useQuery({
    queryKey: v2QueryKeys.thread(threadID),
    queryFn: ({ signal }) => client.get<ThreadDetailView>(`/threads/${encodeURIComponent(threadID)}`, {}, signal),
    enabled: Boolean(threadID),
  });
  const runID = (thread.data?.active_run ?? thread.data?.last_run)?.id;
  const workspaceID = threadID ? thread.data?.thread.workspace_id : workspaces.find(({ id }) => id === draftWorkspaceID)?.id ?? "";
  if (threadID && (thread.isPending || thread.isError || (!runID && !workspaceID))) return <>
    <header className="v2-settings-heading"><h1>{t("扩展", "Extensions")}</h1></header>
    {thread.isPending ? <p role="status">{t("正在读取任务…", "Loading task…")}</p> : <p role="alert">
      {t("无法确定当前任务的扩展范围。", "Unable to determine which extensions apply to this task.")} <button className="v2-settings-button" onClick={() => void thread.refetch()}
        type="button">{t("重试", "Retry")}</button></p>}
  </>;
  return <ExtensionSettings client={client} key={JSON.stringify([threadID, runID, workspaceID, initialTab])}
    initialTab={initialTab} onOpenTask={onOpenTask} selectedRunID={runID ?? ""} selectedWorkspaceID={workspaceID}
    workspaces={workspaces} allowWorkspaceSelection={!threadID} />;
}

export function V2SkillSettings({ client, desktop }: { client: APIClient; desktop: boolean }) {
  const { t } = useLocale();
  const [previewOpen, setPreviewOpen] = useState(false);
  const [tab, setTab] = useState("installed");
  const queryClient = useQueryClient();
  const refreshing = useIsFetching({ queryKey: ["skill-package-registry", tab === "removed"] }) +
    useIsFetching({ queryKey: ["extensions", "", ""] }) > 0;
  const refreshInstalled = () => Promise.all([
    queryClient.invalidateQueries({ queryKey: ["skill-package-registry", false] }),
    queryClient.invalidateQueries({ queryKey: ["extensions"] }),
  ]);
  const registry: SkillPackageRegistrySource = desktop ? {
    load: (includeRemoved, signal) => listDesktopSkillPackages({ includeRemoved })
      .then((value) => { if (signal?.aborted) throw new Error("Desktop Skill registry read was cancelled"); return value; }),
    remove: (skill, operationKey) => removeDesktopSkillPackage(skill, operationKey),
  } : {
    load: (includeRemoved, signal) => client.listSkillPackages({ includeRemoved }, signal),
    remove: (skill, operationKey) => client.removeSkillPackage({
      protocol_version: "skill_package_removal_request.v1", skill, confirm_remove: true,
    }, operationKey),
  };
  return <>
    <header className="v2-settings-heading">
      <h1>{t("技能", "Skills")}</h1>
      <div className="v2-settings-actions">
        {client.hasSkillInstallation && tab !== "publishers" && <button className="v2-settings-button" type="button" disabled={refreshing}
          onClick={() => tab === "installed" ? void refreshInstalled() :
            void queryClient.invalidateQueries({ queryKey: ["skill-package-registry", true] })}>
          <RefreshCw aria-hidden="true" className={refreshing ? "spin" : ""} size={15} />{t("刷新", "Refresh")}
        </button>}
        {(client.hasSkillInstallation || desktop) && tab === "installed" && <button className="v2-settings-button is-primary"
          onClick={() => setPreviewOpen(true)} type="button"><Plus aria-hidden="true" size={15} />
          {client.hasSkillInstallation ? t("导入技能", "Import skill") : t("预览技能", "Preview skill")}
        </button>}
      </div>
    </header>
    <SettingsTabs label={t("技能管理", "Skill management")} value={tab} onChange={setTab} items={[
      { id: "installed", label: t("已安装", "Installed"), content:
        <SkillPackageRegistry client={client} enabled={client.hasSkillInstallation} source={registry} /> },
      ...(client.hasSkillInstallation ? [{ id: "removed", label: t("移除记录", "Removal history"), content:
        <SkillPackageRegistry removed enabled={client.hasSkillInstallation} source={registry} /> }] : []),
      { id: "publishers", label: t("发布者信任", "Publisher trust"), content: <SkillCatalogTrust client={client} /> },
    ]} />
    {desktop ? <DesktopSkillPreviewDialog installationEnabled={client.hasSkillInstallation}
      onClose={() => setPreviewOpen(false)} onInstalled={() => void refreshInstalled()} open={previewOpen} />
      : client.hasSkillInstallation && previewOpen && <WebSkillInstall client={client} onClose={() => setPreviewOpen(false)} />}
  </>;
}

export function V2RecordPreferences({ onOpenHistory }: {
  onOpenHistory: (returnFocus?: HTMLElement | null) => void;
}) {
  const { t } = useLocale();
  const [density, setDensity] = useState(readDensity);
  const [navigation, setNavigation] = useState(readRunNavigationMode);
  const changeDensity = (value: Density) => {
    setDensity(value);
    document.documentElement.dataset.universalCodeDensity = value;
    persistDensity(value);
  };
  const changeNavigation = (value: RunNavigationMode) => {
    setNavigation(value);
    applyRunNavigationMode(value);
  };
  return <section className="v2-settings-section v2-record-preferences" aria-label={t("记录显示", "Record preferences")}>
    <header className="v2-settings-heading"><h2>{t("记录显示", "Record preferences")}</h2>
      <button className="v2-setting-link" onClick={(event) => onOpenHistory(event.currentTarget)} type="button">{t("打开历史记录", "Open history")}</button>
    </header>
    <div className="v2-setting-row"><div><strong>{t("记录间距", "Record spacing")}</strong></div>
      <div className="v2-setting-value"><SegmentedControl className="v2-setting-segmented" role="group" aria-label={t("记录间距", "Record spacing")}>
        {(["comfortable", "compact"] as const).map((value) => <button aria-pressed={density === value}
          key={value} onClick={() => changeDensity(value)} type="button">{value === "compact" ? t("紧凑", "Compact") : t("舒展", "Comfortable")}</button>)}
      </SegmentedControl></div>
    </div>
    <div className="v2-setting-row"><div><strong>{t("运行记录导航", "Run navigation")}</strong></div>
      <div className="v2-setting-value"><SegmentedControl className="v2-setting-segmented" role="group" aria-label={t("运行记录导航", "Run navigation")}>
        {(["compact", "diagnostic"] as const).map((value) => <button aria-pressed={navigation === value}
          key={value} onClick={() => changeNavigation(value)} type="button">{value === "compact" ? t("精简", "Compact") : t("完整诊断", "Full diagnostics")}</button>)}
      </SegmentedControl></div>
    </div>
  </section>;
}

export function V2AboutSettings({ client, desktop }: { client: APIClient; desktop: boolean }) {
  const { t } = useLocale();
  const queryClient = useQueryClient();
  const disconnect = useConnectionStore((state) => state.disconnect);
  const health = useQuery({ queryKey: ["health"], queryFn: ({ signal }) => client.health(signal), retry: false });
  return <>
    <header className="v2-settings-heading"><h1>{t("关于", "About")}</h1></header>
    {health.isPending ? <p role="status">{t("正在读取应用版本…", "Loading app version…")}</p>
      : health.isError ? <p role="alert">{t("应用信息读取失败，版本未知。", "Unable to load app information. Version unknown.")}
        <button className="v2-setting-link" onClick={() => void health.refetch()} type="button">{t("重试", "Retry")}</button></p>
        : <AboutSettings desktop={desktop} health={health.data} />}
    <section className="v2-settings-section" aria-label={t("许可和服务", "Licensing and service")}>
      <div className="v2-setting-row">
        <div><strong>{t("第三方字体", "Third-party fonts")}</strong>
          <span>{t("中文界面使用 HarmonyOS Sans Fonts；完整许可文本随软件发布。", "Chinese text uses HarmonyOS Sans Fonts. The full license is bundled with the app.")}</span></div>
        <div className="v2-setting-value"><FontLicenseControl /></div>
      </div>
      <div className="v2-setting-row">
        <div><strong>{t("连接与网页诊断", "Connection & web diagnostics")}</strong></div>
        <div className="v2-setting-value">
          <ConnectionCheck client={client} />
        </div>
      </div>
      {!desktop && <div className="v2-setting-row">
        <div><strong>{t("当前连接", "Current connection")}</strong>
          <span>{t("断开连接后，任务仍在服务端运行。", "Tasks keep running on the server after disconnecting.")}</span></div>
        <div className="v2-setting-value">
          <button onClick={() => { queryClient.clear(); disconnect(); }} type="button">{t("断开连接", "Disconnect")}</button>
        </div>
      </div>}
    </section>
  </>;
}

export function ConnectionCheck({ client }: { client: APIClient }) {
  const { t } = useLocale();
  const [open, setOpen] = useState(false);
  const health = useQuery({ queryKey: ["health"], queryFn: ({ signal }) => client.health(signal), enabled: open, retry: false });
  return <>
    <button className="v2-settings-button" onClick={() => setOpen(true)} type="button">{t("检查连接", "Check connection")}</button>
    <SettingsDialog open={open} title={t("连接与网页诊断", "Connection & web diagnostics")} onClose={() => setOpen(false)}>
      {health.isPending ? <p role="status">{t("正在检查服务…", "Checking service…")}</p>
        : health.isError ? <p role="alert">{t("无法读取服务状态。", "Service status unavailable.")}
          <button className="v2-setting-link" onClick={() => void health.refetch()} type="button" disabled={health.isFetching}>
            {t("重试", "Retry")}</button></p>
        : health.data && <dl className="v2-settings-facts">
          <div><dt>{t("服务状态", "Service status")}</dt><dd>{health.data.status === "ok" ? t("正常", "Online") : health.data.status}</dd></div>
          <div><dt>{t("API 协议", "API version")}</dt><dd>{health.data.api_version}</dd></div>
          <div><dt>{t("数据库", "Database schema")}</dt><dd>v{health.data.schema_version}</dd></div>
        </dl>}
      <SafeWebReadinessPanel client={client} />
    </SettingsDialog>
  </>;
}
