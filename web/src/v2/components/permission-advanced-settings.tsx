import { useQuery } from "@tanstack/react-query";
import type { APIClient } from "../../api/client";
import { useLocale } from "../../lib/locale";
import { v2QueryKeys } from "../query-keys";
import { V2BrowserCDPControl } from "./browser-cdp-control";
import { V2RunNetworkAuthorityControl } from "./run-network-authority-control";

export function RunPermissionSettings({ client, threadID, panel, active, onOpenModelSettings }: {
  client: APIClient;
  threadID: string;
  panel: "web" | "browser";
  active: boolean;
  onOpenModelSettings?: () => void;
}) {
  const { t } = useLocale();
  const permission = useQuery({
    queryKey: v2QueryKeys.permission(threadID),
    queryFn: ({ signal }) => client.getThreadExecutionPermission(threadID, signal),
    enabled: active && Boolean(threadID), staleTime: 10_000,
  });
  if (permission.isError) return <p role="alert">{t("无法读取当前任务的权限。", "Could not read task permissions. ")}
    <button className="v2-settings-button" type="button" onClick={() => { void permission.refetch(); }}>{t("重试", "Retry")}</button></p>;
  if (!permission.data) return <p role="status">{t("正在读取权限…", "Reading permissions…")}</p>;
  const runID = permission.data.current_run_id ?? "";
  if (!runID) return panel === "web"
    ? <p>{t("发送消息后即可设置网页访问权限。", "Send a message to configure web access.")}</p> : null;
  if (panel === "browser") return <V2BrowserCDPControl key={runID} client={client} runID={runID} active={active}
    permissionMode={permission.data.current_run_mode ?? null}
    executionRuntimeAvailable={permission.data.current_run_synchronized &&
      permission.data.execution_permission.full_activation === "active" &&
      permission.data.execution_permission.runtime_gate_available} />;
  return <V2RunNetworkAuthorityControl key={runID} client={client} threadID={threadID}
    runID={runID} active={active} onOpenModelSettings={onOpenModelSettings} />;
}
