import { useState } from "react";
import type { APIClient } from "../../api/client";
import type { WorkspaceView } from "../../api/types";
import { desktopCurrentRiskProfile } from "../../lib/desktop-bridge";
import { useLocale } from "../../lib/locale";
import { V2BrowserNetworkSettings } from "./browser-network-control";
import { V2CommandServiceSettings } from "./command-service-settings";
import { V2ExecutionSettings } from "./execution-settings";
import { RunPermissionSettings } from "./permission-advanced-settings";
import { V2PermissionControl } from "./permission-control";
import { V2RuntimeCapabilityControl } from "./runtime-capability-control";
import { SettingsTabs } from "./settings-ui";
import "./permission-settings.css";

type PermissionTab = "approval" | "execution" | "web" | "browser" | "services";
interface PermissionSettingsProps {
  client: APIClient;
  threadID: string;
  workspaces: WorkspaceView[];
  draftWorkspaceID?: string;
  onOpenModelSettings: () => void;
  onOpenTask?: () => void;
  initialTab?: PermissionTab;
}

export function PermissionSettings(props: PermissionSettingsProps) {
  // Drafts and open confirmations belong to one conversation only.
  return <TaskPermissions key={props.threadID} {...props} />;
}

function TaskPermissions({ client, threadID, workspaces, draftWorkspaceID, onOpenModelSettings,
  onOpenTask, initialTab = "approval" }: PermissionSettingsProps) {
  const { t } = useLocale();
  const [tab, setTab] = useState(initialTab);
  const title = t("任务权限", "Task permissions");
  const browser = <V2BrowserNetworkSettings client={client} threadID={threadID} draftWorkspaceID={draftWorkspaceID} />;
  return <div className="v2-permission-page">
    <header className="v2-settings-heading"><h1>{title}</h1></header>
    {!threadID ? <>
      <section className="v2-settings-section">
        <div className="v2-setting-row">
          <div><strong>{t("尚未选择任务", "No task selected")}</strong>
            {!onOpenTask && <span>{t("先从侧栏打开一个对话。", "Open a conversation from the sidebar first.")}</span>}</div>
          {onOpenTask && <div className="v2-setting-value">
            <button className="v2-settings-button" type="button" onClick={onOpenTask}>{t("打开任务", "Open task")}</button>
          </div>}
        </div>
      </section>
      {draftWorkspaceID && browser}
      {desktopCurrentRiskProfile() && <V2RuntimeCapabilityControl />}
    </> : <SettingsTabs label={title} value={tab} onChange={setTab} items={[
      { id: "approval", label: t("审批", "Approvals"), content:
        <V2PermissionControl client={client} threadID={threadID} variant="settings" /> },
      { id: "execution", label: t("执行", "Execution"), content: <>
        <V2ExecutionSettings client={client} threadID={threadID} workspaces={workspaces} />
        <V2RuntimeCapabilityControl />
      </> },
      { id: "web", label: t("网页与搜索", "Web and search"), content:
        <RunPermissionSettings client={client} threadID={threadID} panel="web" active={tab === "web"} onOpenModelSettings={onOpenModelSettings} /> },
      { id: "browser", label: t("浏览器", "Browser"), content: <>
        {browser}
        <RunPermissionSettings client={client} threadID={threadID} panel="browser" active={tab === "browser"} />
      </> },
      { id: "services", label: t("开发服务", "Dev services"), content:
        <V2CommandServiceSettings client={client} threadID={threadID} active={tab === "services"} /> },
    ]} />}
  </div>;
}
