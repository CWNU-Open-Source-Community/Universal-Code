import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { APIClient } from "../../api/client";
import type { ThreadExecutionPermissionControlView } from "../../api/types";
import { useLocale } from "../../lib/locale";
import { v2QueryKeys } from "../query-keys";
import { V2ApprovalModeControl } from "./approval-mode-control";
import type { ApprovalModeSelectionRequest } from "./approval-mode-contract";
import { agentBrowserQueryKey } from "../../api/agent-browser";
import { browserNetworkQueryKey } from "../../api/browser-network";
import { browserCDPQueryKey } from "./browser-cdp-control";

function activeRunMode(result: ThreadExecutionPermissionControlView) {
  if (!result.current_run_id) return;
  // Synchronization compares policy snapshots. Their live Full grants can
  // still differ when the Run alone has been confirmed in this process.
  const differentGrant = result.current_run_mode === "full" && result.current_run_full_activation !== undefined &&
    result.current_run_full_activation !== result.execution_permission.full_activation;
  if (result.current_run_synchronized && !differentGrant) return;
  switch (result.current_run_mode) {
    case "ask": case "auto": case "full": return result.current_run_mode;
    case "debug": case "full_access": return "full";
    case "approval": case "conservative": case "workspace_access": return "ask";
  }
}

function switchingFrom(result?: ThreadExecutionPermissionControlView) {
  if (result?.current_run_effect !== "deferred") return;
  const target = result.execution_permission;
  if (target.approval_mode === "full" && target.full_activation !== "active") return;
  return activeRunMode(result);
}

type PermissionControlProps = {
  client: APIClient;
  threadID: string;
  variant?: "menu" | "settings";
};

export function V2PermissionControl(props: PermissionControlProps) {
  // Target changes discard confirmation/pending/error UI. An already submitted
  // mutation keeps its original instance and can only update that Thread's cache.
  return <ThreadPermissionControl key={props.threadID} {...props} />;
}

function ThreadPermissionControl({ client, threadID, variant = "menu" }: PermissionControlProps) {
  const { t } = useLocale();
  const queryClient = useQueryClient();
  const query = useQuery({
    queryKey: v2QueryKeys.permission(threadID),
    queryFn: ({ signal }) => client.getThreadExecutionPermission(threadID, signal),
    enabled: Boolean(threadID), staleTime: 10_000,
    refetchInterval: ({ state }) => switchingFrom(state.data) && !state.error ? 1500 : false,
  });
  const mutation = useMutation({
    mutationFn: async (request: ApprovalModeSelectionRequest) => {
      await queryClient.cancelQueries({ queryKey: v2QueryKeys.permission(threadID), exact: true });
      const result = await client.changeThreadExecutionPermission(threadID, {
        mode: request.mode, confirm_full: request.confirmFull, reason: "Thread approval preference selection",
      }, `thread-approval-preference-${globalThis.crypto.randomUUID()}`);
      const permission = result.execution_permission;
      if (permission.approval_mode !== request.mode || (request.mode === "full" && permission.full_activation !== "active")) {
        throw new Error(t("权限未按选择更新，请核对当前档位。", "The change did not take effect. Check the current mode."));
      }
      return result;
    },
    // A lost response may follow a committed change. Read back the actual
    // permission without retrying a privileged write or guessing the outcome.
    onError: () => queryClient.invalidateQueries({ queryKey: v2QueryKeys.permission(threadID), exact: true }),
    onSuccess: (result) => {
      queryClient.setQueryData(v2QueryKeys.permission(threadID), result);
      void queryClient.invalidateQueries({ queryKey: v2QueryKeys.thread(threadID) });
      if (result.current_run_id) {
        void queryClient.invalidateQueries({ queryKey: ["run", result.current_run_id] });
        void queryClient.invalidateQueries({ queryKey: browserCDPQueryKey(result.current_run_id) });
        void queryClient.invalidateQueries({ queryKey: agentBrowserQueryKey(client.baseURL, result.current_run_id) });
        void queryClient.invalidateQueries({ queryKey: browserNetworkQueryKey(client.baseURL, { kind: "runs", id: result.current_run_id }) });
      }
    },
  });
  if (!threadID) return <p className="v2-settings-empty">{t("先从侧栏打开一个对话。", "Open a conversation from the sidebar first.")}</p>;
  if (query.isPending) return <span role="status">{t("正在读取权限…", "Reading permissions…")}</span>;
  if (query.isError || !query.data) return <p role="alert">{t("无法读取权限设置", "Unable to read permission settings")}
    {variant === "settings" && <> <button type="button" className="v2-settings-button" disabled={query.isFetching}
      onClick={() => void query.refetch()}>{t("重试", "Retry")}</button></>}</p>;
  const permission = query.data.execution_permission;
  const switching = switchingFrom(query.data);
  const active = activeRunMode(query.data);
  return <div className={`v2-permission-host is-${variant}`}>
    <V2ApprovalModeControl mode={permission.approval_mode} fullActivation={permission.full_activation}
      currentRun={active && { mode: active, switching: Boolean(switching), fullActivation: query.data.current_run_full_activation }}
      effect={query.data.current_run_effect === "paused_and_applied" ? t("权限已更新，任务已暂停。", "Permissions updated. Task paused.") : null}
      fullUnavailableReason={permission.full_unavailable_reason} pending={mutation.isPending}
      disabled={!client.hasExecutionPermissionControl} variant={variant}
      error={mutation.isError ? mutation.error instanceof Error ? mutation.error.message
        : t("权限更新失败", "Failed to update permissions") : undefined}
      onRequestChange={(request) => { mutation.reset(); mutation.mutate(request); }} />
    {variant === "settings" && !client.hasExecutionPermissionControl &&
      <p>{t("当前连接仅可查看审批设置。", "Approval settings are read-only on this connection.")}</p>}
  </div>;
}
