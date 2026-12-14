import { useId, useMemo, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CircleStop, ExternalLink, LoaderCircle } from "lucide-react";
import type { APIClient } from "../../api/client";
import type {
  FullCDPSessionView,
  RunBrowserCDPPermissionControlView,
  RunBrowserCDPPermissionView,
  RunDetailView,
  ThreadExecutionPermissionView,
} from "../../api/types";
import { SettingsDialog } from "./settings-ui";
import { useLocale, type LocaleText } from "../../lib/locale";

type PermissionMode = ThreadExecutionPermissionView["mode"];

export const browserCDPQueryKey = (runID: string) =>
  ["v2", "run", runID, "browser-cdp-permission"] as const;

export const fullCDPSessionQueryKey = (runID: string) =>
  ["v2", "run", runID, "full-cdp-session"] as const;

function allowsFullCDP(mode: PermissionMode | null): boolean {
  return mode === "full" || mode === "full_access" || mode === "debug";
}

function statusCopy({ runID, mode, permission, loading, failed, controlEnabled,
  fullCDPEnabled, sessionControlEnabled, executionRuntimeAvailable }: {
  runID: string;
  mode: PermissionMode | null;
  permission?: RunBrowserCDPPermissionView;
  loading: boolean;
  failed: boolean;
  controlEnabled: boolean;
  fullCDPEnabled: boolean;
  sessionControlEnabled: boolean;
  executionRuntimeAvailable: boolean;
}, t: LocaleText): string {
  if (!runID) return mode === null ? t("先打开一个任务。", "Open a task first.") : t("当前任务还没有可配置的执行。", "This task has no run to configure yet.");
  if (!allowsFullCDP(mode)) {
    return t("完整控制需要完全访问权限。常规导航、读取 DOM 和截图无需开启。", "Full control requires Full access. Navigation, reading the DOM and taking screenshots work without it.");
  }
  if (!controlEnabled || !fullCDPEnabled) return t("当前运行时未提供完整 CDP 控制。", "This runtime does not provide full CDP control.");
  if (loading) return t("正在读取当前执行的浏览器权限…", "Loading browser permissions for this run…");
  if (failed || !permission) return t("无法读取当前执行的浏览器权限。", "Could not load browser permissions for this run.");
  if (!executionRuntimeAvailable) {
    return t("请在「审批」中重新确认此任务的完全访问权限。", "Confirm Full access again under Approvals for this task.");
  }
  if (permission.mode === "full_debug") {
    return permission.runtime_gate_available
      ? sessionControlEnabled
        ? t("可为当前任务打开、查看和关闭独立浏览器。", "Open, inspect and close a separate browser for this task.")
        : t("当前服务不提供独立浏览器预览。", "This service does not provide managed browser previews.")
      : t("当前执行环境尚未授权完整控制。", "The current environment has not authorized full control.");
  }
  return t("常规导航、读取 DOM 和截图无需开启。", "Navigation, reading the DOM and taking screenshots work without full control.");
}

export function V2BrowserCDPControl({ client, runID, permissionMode, active = true,
  executionRuntimeAvailable }: {
  client: APIClient;
  runID: string;
  active?: boolean;
  permissionMode: PermissionMode | null;
  executionRuntimeAvailable: boolean;
}) {
  const { t, locale } = useLocale();
  const queryClient = useQueryClient();
  const id = useId();
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [sessionConfirmOpen, setSessionConfirmOpen] = useState(false);
  const [target, setTarget] = useState("http://127.0.0.1:3000");
  const [product, setProduct] = useState<"chrome" | "edge">("edge");
  const triggerRef = useRef<HTMLButtonElement>(null);
  const sessionTriggerRef = useRef<HTMLButtonElement>(null);
  const query = useQuery({
    queryKey: browserCDPQueryKey(runID),
    queryFn: ({ signal }) => client.get<RunDetailView>(
      `/runs/${encodeURIComponent(runID)}`, {}, signal),
    enabled: active && Boolean(runID),
    staleTime: 5_000,
  });
  const mutation = useMutation({
    mutationFn: (mode: RunBrowserCDPPermissionView["mode"]) =>
      client.postControl<RunBrowserCDPPermissionControlView>(
        `/runs/${encodeURIComponent(runID)}/browser-cdp-permission`, {
          mode,
          reason: "v2 current task Full CDP control",
          ...(mode === "full_debug" ? { confirm_full_cdp_debug: true } : {}),
        }, `v2-browser-cdp-${globalThis.crypto.randomUUID()}`),
    onSuccess: (result) => {
      queryClient.setQueryData<RunDetailView>(browserCDPQueryKey(runID), (current) =>
        current ? { ...current, browser_cdp_permission: result.browser_cdp_permission } : current);
      if (!queryClient.getQueryData(browserCDPQueryKey(runID))) {
        void queryClient.invalidateQueries({ queryKey: browserCDPQueryKey(runID) });
      }
      setConfirmOpen(false);
    },
  });
  const eligible = allowsFullCDP(permissionMode);
  const browserPermission = query.data?.browser_cdp_permission;
  const checked = eligible && browserPermission?.mode === "full_debug";
  const sessionQuery = useQuery({
    queryKey: fullCDPSessionQueryKey(runID),
    queryFn: ({ signal }) => client.getFullCDPSession(runID, signal),
    enabled: active && Boolean(runID) && checked && client.hasFullCDPSessionControl,
    refetchInterval: 1_500,
  });
  const session = sessionQuery.data?.session;
  const sessionMutation = useMutation({
    mutationFn: () => client.openFullCDPSession(runID, {
      version: "full_cdp_session.v1",
      target: target.trim(),
      browser: { product, channel: "stable" },
      expected_execution_permission_revision: query.data?.execution_permission.revision ?? 0,
      expected_browser_cdp_permission_revision: query.data?.browser_cdp_permission.revision ?? 0,
      confirm_full_cdp: true,
      reason: "v2 operator-confirmed task browser session",
    }, `v2-full-cdp-open-${globalThis.crypto.randomUUID()}`),
    onSuccess: (result) => {
      queryClient.setQueryData(fullCDPSessionQueryKey(runID), result);
      setSessionConfirmOpen(false);
    },
  });
  const closeMutation = useMutation({
    mutationFn: (current: FullCDPSessionView) => client.closeFullCDPSession(runID, {
      version: "full_cdp_session_close.v1",
      expected_session_id: current.session_id ?? "",
      reason: "operator_closed",
    }, `v2-full-cdp-close-${globalThis.crypto.randomUUID()}`),
    onSuccess: (result) => queryClient.setQueryData(fullCDPSessionQueryKey(runID), result),
  });
  // A Thread preference may already be confirmed for its next Run. Starting
  // CDP still needs the exact current Run's own live Full activation.
  const currentExecutionRuntimeAvailable = executionRuntimeAvailable &&
    query.data?.execution_permission.full_activation === "active" &&
    query.data.execution_permission.runtime_gate_available;
  const canDisable = checked && Boolean(runID) && client.hasBrowserCDPPermissionControl;
  const canEnable = !checked && Boolean(runID) && eligible && currentExecutionRuntimeAvailable &&
    client.hasBrowserCDPPermissionControl && client.hasFullCDPDebug;
  const disabled = mutation.isPending || query.isLoading || query.isError ||
    !(canDisable || canEnable);
  const activeSession = session?.state === "starting" || session?.state === "ready" ||
    session?.state === "closing";
  const normalizedTarget = target.trim();
  const targetValid = useMemo(() => {
    try {
      const parsed = new URL(normalizedTarget);
      return (parsed.protocol === "http:" || parsed.protocol === "https:") &&
        (parsed.hostname === "127.0.0.1" ||
          parsed.hostname === "::1" || parsed.hostname === "[::1]");
    } catch {
      return false;
    }
  }, [normalizedTarget]);
  const canOpenSession = checked && query.isSuccess && !mutation.isPending && currentExecutionRuntimeAvailable &&
    browserPermission.runtime_gate_available && sessionQuery.isSuccess && session?.runtime_available === true &&
    !activeSession && targetValid && Boolean(query.data?.execution_permission.revision) &&
    Boolean(browserPermission?.revision) &&
    client.hasFullCDPSessionControl;
  const detail = statusCopy({
    runID,
    mode: permissionMode,
    permission: browserPermission,
    loading: query.isLoading,
    failed: query.isError,
    controlEnabled: client.hasBrowserCDPPermissionControl,
    fullCDPEnabled: client.hasFullCDPDebug,
    sessionControlEnabled: client.hasFullCDPSessionControl,
    executionRuntimeAvailable: currentExecutionRuntimeAvailable,
  }, t);
  const toggle = () => {
    mutation.reset();
    if (checked) {
      mutation.mutate("restricted");
      return;
    }
    if (canEnable) setConfirmOpen(true);
  };

  const cancelCDP = () => { mutation.reset(); setConfirmOpen(false); };
  const cancelSession = () => { sessionMutation.reset(); setSessionConfirmOpen(false); };
  const cdpError = mutation.error instanceof Error ? mutation.error.message : t("完整 CDP 更新失败", "Could not update full CDP");
  const sessionError = sessionMutation.error instanceof Error ? sessionMutation.error.message : closeMutation.error instanceof Error
    ? closeMutation.error.message : t("完整 CDP 会话操作失败", "Full CDP session action failed");

  return <section className="v2-settings-section v2-browser-permissions">
    <h2>{t("浏览器调试", "Browser debugging")}</h2>
    <div className="v2-setting-row">
      <div><strong>{t("完整 CDP 控制", "Full CDP control")}</strong><span id={id}>{detail}</span></div>
      <div className="v2-setting-value">
        <button aria-checked={checked} aria-label={t("完整 CDP 控制", "Full CDP control")} aria-describedby={id}
          className="v2-cdp-switch" disabled={disabled} onClick={toggle} ref={triggerRef} role="switch" type="button">
          <i aria-hidden="true" />
        </button>
      </div>
    </div>
    {mutation.isError && !confirmOpen && <p role="alert">{cdpError}</p>}
    <SettingsDialog open={confirmOpen} busy={mutation.isPending} onClose={cancelCDP} returnFocusRef={triggerRef}
      title={t("开启完整 CDP 控制？", "Enable full CDP control?")} footer={<>
        <button type="button" className="v2-settings-button" disabled={mutation.isPending} onClick={cancelCDP}>{t("取消", "Cancel")}</button>
        <button type="button" className="v2-settings-button is-primary" disabled={disabled || !canEnable}
          onClick={() => mutation.mutate("full_debug")}>{t("开启完整 CDP", "Enable full CDP")}</button>
      </>}>
      <p className="v2-permission-risk">{t("完整 CDP 可以读取 Cookie、捕获和修改网络请求、重放请求并调用任意 CDP 方法。", "Full CDP can read cookies, capture, modify and replay network requests, and call any CDP method.")}</p>
      <p>{t("控制范围为 Universal-Code 管理的隔离浏览器，系统浏览器和应用界面保持独立。此权限随完全访问或调试模式默认开启，关闭后重新开启需确认。", "This controls an isolated browser managed by Universal-Code. Your system browser and the app stay separate. Full access or debug mode enables CDP by default. Re-enabling it requires confirmation.")}</p>
      <p>{client.hasFullCDPSessionControl
        ? t("启用后可在“应用预览”中打开独立浏览器。", "Once enabled, open a separate browser in App preview.")
        : t("当前连接尚未开放托管浏览器。", "This connection has no managed browser.")}</p>
      {mutation.isError && <p className="v2-permission-risk" role="alert">{cdpError}</p>}
      {!canEnable && <p role="alert">{detail}</p>}
    </SettingsDialog>
    {checked && client.hasFullCDPSessionControl && <>
      <div className="v2-setting-row">
        <div><strong>{t("任务专属浏览器会话", "Task browser session")}</strong>
          <span>{sessionQuery.isLoading ? t("正在读取…", "Loading…") : sessionQuery.isError ? t("无法读取", "Unavailable")
            : session?.state === "ready" ? t("已就绪", "Ready") : session?.state === "starting"
              ? t("正在启动", "Starting") : session?.state === "closing" ? t("正在清理", "Cleaning up") : session?.state === "failed"
                ? t("启动失败", "Startup failed") : t("未运行", "Not running")}</span>
          {session?.state === "ready" && <>
            <span>{session.browser?.product ?? product} · <code>{session.target_origin}</code></span>
            {session.expires_at && <span>{t(`最迟 ${new Date(session.expires_at).toLocaleTimeString(locale)} 自动关闭`, `Closes automatically by ${new Date(session.expires_at).toLocaleTimeString(locale)}`)}</span>}
          </>}
        </div>
        {activeSession && session?.session_id && <div className="v2-setting-value">
          <button className="v2-settings-button" disabled={closeMutation.isPending || session.state === "closing"}
            onClick={() => closeMutation.mutate(session)} type="button">
            {closeMutation.isPending ? <LoaderCircle aria-hidden="true" className="spin" size={14} />
              : <CircleStop aria-hidden="true" size={14} />}{t("关闭并清理", "Close and clean up")}</button>
        </div>}
      </div>
      {!activeSession && <div className="v2-browser-launch">
        <label><span>{t("本地目标", "Local target")}</span><input aria-label={t("完整 CDP 本地目标", "Full CDP local target")}
          aria-invalid={!targetValid} onChange={event => setTarget(event.target.value)} spellCheck={false} value={target} /></label>
        <label><span>{t("浏览器", "Browser")}</span><select aria-label={t("完整 CDP 浏览器", "Full CDP browser")}
          onChange={event => setProduct(event.target.value as "chrome" | "edge")} value={product}>
          <option value="edge">Microsoft Edge</option><option value="chrome">Google Chrome</option>
        </select></label>
        <button className="v2-settings-button" disabled={!canOpenSession || sessionMutation.isPending} onClick={() => {
          sessionMutation.reset();
          setSessionConfirmOpen(true);
        }} ref={sessionTriggerRef} type="button"><ExternalLink aria-hidden="true" size={14} />{t("启动会话", "Start session")}</button>
      </div>}
      {!targetValid && !activeSession && <p role="alert">{t("请使用 127.0.0.1 或 [::1] 的 HTTP(S) 地址。", "Use an HTTP(S) address on 127.0.0.1 or [::1].")}</p>}
      {sessionQuery.isError && <p role="alert">{t("无法读取浏览器会话状态，正在重试。", "Unable to read the browser session status. Retrying.")}</p>}
      {!sessionConfirmOpen && (sessionMutation.isError || closeMutation.isError) &&
        <p role="alert">{sessionError}</p>}
      {session?.state === "failed" && <p role="alert">{t("失败代码", "Failure code")} {session.failure_code ?? "unknown"}</p>}
      {session?.state === "closed" && <p>{t("CDP ", "CDP ")}{session.cdp_closed ? t("已关闭", "closed") : t("未确认", "unconfirmed")} {t(" · 进程树 ", " · Process tree ")}{session.process_tree_quiescent ? t("已静止", "quiescent") : t("未确认", "unconfirmed")} · Profile {session.profile_cleaned ? t("已删除", "deleted") : t("待清理", "cleanup pending")}</p>}
    </>}
    <SettingsDialog open={sessionConfirmOpen} busy={sessionMutation.isPending} onClose={cancelSession}
      title={t("启动完整 CDP 会话？", "Start full CDP session?")} returnFocusRef={sessionTriggerRef} footer={<>
        <button className="v2-settings-button" type="button" disabled={sessionMutation.isPending} onClick={cancelSession}>{t("取消", "Cancel")}</button>
        <button className="v2-settings-button is-primary" type="button" disabled={!canOpenSession || sessionMutation.isPending}
          onClick={() => sessionMutation.mutate()}>{t("启动隔离浏览器", "Start isolated browser")}</button>
      </>}>
      <p>{t("当前任务将获得 5 分钟的完整 CDP 权限。目标仅限", "Grant this task full CDP for five minutes, restricted to")} <code>{normalizedTarget}</code></p>
      <p>{t("独立无头浏览器使用临时 Profile。关闭、撤权、任务终止或超时后会回收进程树并删除临时 Profile。", "The isolated headless browser uses a temporary profile. Closing it, revoking access, ending the task or timing out stops the process tree and deletes the profile.")}</p>
      {!canOpenSession && <p role="alert">{t("会话或权限已变化，请重新核对。", "Check the updated session and permissions.")}</p>}
      {sessionMutation.isError && <p className="v2-permission-risk" role="alert">{sessionError}</p>}
    </SettingsDialog>
  </section>;
}
