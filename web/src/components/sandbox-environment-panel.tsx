import { useId, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { LoaderCircle, RefreshCw, RotateCw } from "lucide-react";
import { APIRequestError, type APIClient } from "../api/client";
import type { SandboxEnvironmentBackendView, SandboxEnvironmentControlRequestView, SandboxEnvironmentSettingsView, SandboxEnvironmentView } from "../api/types";
import { sandboxBackends, sandboxEnvironmentQueryKey, sandboxSettingsMatch, validSandboxSettings } from "../api/sandbox-environment";
import { desktopErrorMessage, desktopSandboxRestartEnabled, restartDesktopWithSandboxSettings } from "../lib/desktop-bridge";
import { useLocale, type LocaleText } from "../lib/locale";
import { sandboxBackendLabels } from "./sandbox-backend-selector";
import { EnvironmentActions } from "../v2/components/environment-actions";
import { SettingsDialog } from "../v2/components/settings-ui";
import "./sandbox-environment-panel.css";

const localDefaults: SandboxEnvironmentSettingsView = {
  default_backend: "local", docker_enabled: false, docker_image_digest: "", sbx_enabled: false, sbx_template: "",
};
const saveIntentKey = ["sandbox", "environment-save-intent"] as const;
interface SaveIntent {
  body: SandboxEnvironmentControlRequestView;
  state: "pending" | "unknown" | "confirmed" | "conflict" | "rejected";
  error?: string;
  status?: number;
}

function environmentUnavailable(error: unknown) {
  return error instanceof APIRequestError && error.status === 404 && error.code === "NOT_FOUND";
}

export function SandboxEnvironmentPanel({ client }: { client: APIClient }) {
  const { t } = useLocale();
  const queries = useQueryClient();
  const id = useId();
  const pickerRef = useRef<HTMLSelectElement>(null);
  const [reportOpen, setReportOpen] = useState(false);
  const [edit, setEdit] = useState<SandboxEnvironmentControlRequestView | null>(null);
  const [restarting, setRestarting] = useState(false);
  const supported = typeof client.getSandboxEnvironment === "function";
  const environment = useQuery<SandboxEnvironmentView>({ queryKey: sandboxEnvironmentQueryKey,
    enabled: query => supported && !environmentUnavailable(query.state.error),
    queryFn: ({ signal }) => client.getSandboxEnvironment(signal), retry: false });
  const intent = useQuery<SaveIntent | null>({ queryKey: saveIntentKey, queryFn: () => null,
    enabled: false, initialData: null, gcTime: Infinity });
  const pending = intent.data?.state === "pending";
  const unknown = intent.data?.state === "unknown";
  const value = environment.data;
  const request = edit ?? (intent.data?.state !== "confirmed" ? intent.data?.body : undefined);
  const draft = request?.settings ?? value?.settings ?? localDefaults;
  const dirty = Boolean(value && !sandboxSettingsMatch(draft, value.settings));
  // Rechecking the runtime must not rebase an unsaved edit onto another writer's revision.
  const conflict = intent.data?.state === "conflict" ||
    (!pending && !unknown && dirty && request?.expected_revision !== value?.revision);
  const save = useMutation({ mutationFn: (body: SandboxEnvironmentControlRequestView) => client.saveSandboxEnvironment(body),
    onMutate: () => queries.cancelQueries({ queryKey: sandboxEnvironmentQueryKey }),
    onSuccess: (result, body) => {
      queries.setQueryData(saveIntentKey, { body, state: "confirmed" });
      queries.setQueryData(sandboxEnvironmentQueryKey, result);
      setEdit(null);
      void queries.invalidateQueries({ queryKey: sandboxEnvironmentQueryKey });
    },
    onError: (error, body) => {
      const conflict = error instanceof APIRequestError && error.status === 409;
      const rejected = error instanceof APIRequestError && [400, 401, 403, 404, 412, 413, 422].includes(error.status);
      queries.setQueryData(saveIntentKey, { body, state: conflict ? "conflict" : rejected ? "rejected" : "unknown", error: error.message,
        ...(error instanceof APIRequestError ? { status: error.status } : {}) });
    },
  });
  const restart = useMutation({ mutationFn: () => restartDesktopWithSandboxSettings(),
    onSuccess: (result) => setRestarting(result.status === "restarting") });
  const locked = pending || unknown || conflict || restarting || restart.isPending;
  const change = (next: SandboxEnvironmentSettingsView) => {
    const current = queries.getQueryData<SaveIntent | null>(saveIntentKey);
    if (!value || locked || current?.state === "pending" || current?.state === "unknown" || current?.state === "conflict") return;
    setEdit(sandboxSettingsMatch(next, value.settings) ? null :
      { version: "sandbox_environment.v1", expected_revision: value.revision, settings: next });
    if (current?.state === "confirmed" || current?.state === "rejected") queries.setQueryData(saveIntentKey, null);
  };
  const submit = (body: SandboxEnvironmentControlRequestView) => {
    const current = queries.getQueryData<SaveIntent | null>(saveIntentKey);
    if (!client.hasControl || current?.state === "pending" || conflict || restarting ||
      (current?.state === "unknown" && JSON.stringify(current.body) !== JSON.stringify(body))) return;
    queries.setQueryData(saveIntentKey, { body, state: "pending" });
    save.mutate(body);
  };
  const reread = async () => {
    const result = await environment.refetch();
    if (!result.data || result.isError) return;
    queries.setQueryData(saveIntentKey, null);
    setEdit(null);
  };
  const label = t("执行环境设置", "Execution environment settings");
  if (!supported || environmentUnavailable(environment.error)) {
    return <section aria-label={label} className="v2-settings-section v2-environment-panel">
      <p>{t("请在桌面端设置执行环境。", "Configure the execution environment in the desktop app.")}</p>
    </section>;
  }
  const valid = validSandboxSettings(draft);
  const canRestart = desktopSandboxRestartEnabled();
  const disabled = locked || !client.hasControl || environment.isError;
  const backend = draft.default_backend;
  // A probe describes the environment the running app loaded, never the draft in the picker.
  const current = value?.active_settings.default_backend;
  const observed = value?.backends.find(item => item.backend === current);
  const backendLabel = (key: SandboxEnvironmentSettingsView["default_backend"]) =>
    key === "local" ? t("本机工作区", "Local workspace") : sandboxBackendLabels[key];
  const enableRequired = (backend === "docker" && !draft.docker_enabled) || (backend === "sbx" && !draft.sbx_enabled);
  const digestInvalid = !validSandboxSettings({ ...localDefaults, docker_image_digest: draft.docker_image_digest });
  const templateInvalid = !validSandboxSettings({ ...localDefaults, sbx_template: draft.sbx_template });
  const hiddenChanges = value && [
    backend !== "docker" && (draft.docker_enabled !== value.settings.docker_enabled || draft.docker_image_digest !== value.settings.docker_image_digest) && sandboxBackendLabels.docker,
    backend !== "sbx" && (draft.sbx_enabled !== value.settings.sbx_enabled || draft.sbx_template !== value.settings.sbx_template) && sandboxBackendLabels.sbx,
  ].filter(Boolean);
  return <section aria-label={label} className="v2-settings-section v2-environment-panel">
    <EnvironmentActions tab="runtime">
      <button className="v2-settings-button" disabled={environment.isFetching || pending || restarting}
        onClick={() => void environment.refetch()} type="button">
        <RefreshCw aria-hidden="true" size={14} />{t("检测环境", "Check environments")}</button>
      {value && dirty && !locked && <button className="v2-settings-button" type="button" disabled={disabled}
        onClick={() => { change(value.settings); pickerRef.current?.focus(); }}>
        {t("撤销更改", "Discard changes")}</button>}
      {value && <button className="v2-settings-button is-primary" aria-label={t("保存执行环境设置", "Save execution environments")}
        disabled={!dirty || !valid || disabled || environment.isFetching}
        onClick={() => request && submit(request)} type="button">
        {pending && <LoaderCircle aria-hidden="true" className="spin" size={14} />}{t("保存", "Save")}</button>}
    </EnvironmentActions>
    {environment.isPending && <p role="status">{t("正在检测环境…", "Checking environments…")}</p>}
    {environment.isError && <p role="alert">{t("检测失败。", "Couldn’t check environments. ")}{environment.error.message}</p>}
    {value && observed && current && <>
      <div className="v2-setting-row">
        <div><strong><label htmlFor={id}>{t("默认环境", "Default environment")}</label></strong>
          {dirty && <span id={id + "-scope"}>{t("保存并重启后，用于未指定环境的任务。", "Save and restart to use this for tasks without an environment.")}</span>}</div>
        <div className="v2-setting-value">
          <select id={id} ref={pickerRef} aria-describedby={dirty ? id + "-scope" : undefined} disabled={disabled} value={backend}
            onChange={event => change({ ...draft, default_backend: event.target.value as typeof backend })}>
            {sandboxBackends.map(key => <option key={key} value={key}>{backendLabel(key)}</option>)}
          </select>
        </div>
      </div>
      {backend !== "local" && <>
        <div className="v2-setting-row">
          <div><strong><label htmlFor={id + "-enabled"}>{backend === "docker" ? t("启用 Docker Engine", "Enable Docker Engine")
            : t("启用 Docker Sandboxes (sbx)", "Enable Docker Sandboxes (sbx)")}</label></strong></div>
          <div className="v2-setting-value"><input id={id + "-enabled"} type="checkbox" disabled={disabled}
            checked={backend === "docker" ? draft.docker_enabled : draft.sbx_enabled}
            onChange={event => change({ ...draft, [backend === "docker" ? "docker_enabled" : "sbx_enabled"]: event.target.checked })} /></div>
        </div>
        <div className="v2-setting-row v2-environment-source">
          <div><strong><label htmlFor={id + "-source"}>{backend === "docker" ? t("镜像摘要", "Image digest") : t("sbx 模板", "sbx template")}</label></strong>
            <span id={id + "-hint"}>{backend === "docker"
              ? t("使用已审阅的 Linux 镜像的完整 SHA-256 摘要。", "Use the full SHA-256 digest of a reviewed Linux image.")
              : t("sbx 0.47.0 需登录 universal-code-sbx 命名空间。OCI 模板须含完整 SHA-256 摘要。", "Sign in to universal-code-sbx for sbx 0.47.0. Include the full SHA-256 digest in the OCI template.")}</span></div>
          <div className="v2-setting-value">
            <input id={id + "-source"} aria-describedby={id + "-hint"} aria-invalid={backend === "docker" ? digestInvalid : templateInvalid}
              autoComplete="off" disabled={disabled} maxLength={backend === "docker" ? 71 : 512} spellCheck={false}
              placeholder={backend === "docker" ? "sha256:…" : "registry/repository@sha256:…"}
              value={backend === "docker" ? draft.docker_image_digest : draft.sbx_template}
              onChange={event => change({ ...draft, [backend === "docker" ? "docker_image_digest" : "sbx_template"]: event.target.value })} />
          </div>
        </div>
      </>}
      <div className="v2-setting-row">
        <div><strong>{backend !== current ? t("当前默认环境", "Current default") : t("检测结果", "Check result")}</strong>
          <span>{backend !== current && backendLabel(current) + " · "}<BackendState backend={observed} /></span>
        </div>
        <div className="v2-setting-value"><button type="button" className="v2-settings-button" onClick={() => setReportOpen(true)}>
          {t("检测记录", "Check report")}</button></div>
      </div>
      {hiddenChanges && hiddenChanges.length > 0 && <p>{t("同时保存以下更改", "Also saving changes to")} {hiddenChanges.join(t("、", ", "))}</p>}
      {enableRequired && <p role="status">{t("请先启用所选环境，或改选其他默认环境。", "Enable the selected environment or choose a different default.")}</p>}
      {digestInvalid && <p role="alert">{t("Docker Engine 镜像摘要应以 sha256: 开头，后接 64 位小写十六进制字符。", "Use sha256: followed by 64 lowercase hexadecimal characters for the Docker Engine image digest.")}</p>}
      {templateInvalid && <p role="alert">{t("请核对 sbx 模板的仓库名和完整 SHA-256 摘要。", "Check the repository name and full SHA-256 digest of the sbx template.")}</p>}
      {!client.hasControl && <p>{t("保存需要桌面控制权限。", "Saving requires a desktop control connection.")}</p>}
      {intent.data?.state === "confirmed" && <p role="status">{t("执行环境设置已保存。", "Execution environment settings saved.")}</p>}
      {pending && <p role="status">{t("正在保存设置…", "Saving settings…")}</p>}
      {unknown && <div role="alert"><p>{t("保存结果待确认。", "Save unconfirmed. ")}{intent.data?.error}</p>
        <button className="v2-settings-button" disabled={!client.hasControl || pending} onClick={() => submit(intent.data!.body)} type="button">{t("核对保存结果", "Check save result")}</button></div>}
      {conflict && <div role="alert"><p>{t("设置已在别处更改。重新读取会替换当前草稿。", "Settings changed elsewhere. Reloading replaces this draft. ")}{intent.data?.state === "conflict" && intent.data.error}</p>
        <button className="v2-settings-button" disabled={environment.isFetching} onClick={() => void reread()} type="button">{t("重新读取配置", "Reload configuration")}</button></div>}
      {!conflict && intent.data?.state === "rejected" && <p role="alert">{t("设置未保存，请核对配置和连接权限后重试。", "Check configuration and access, then retry. ")}{intent.data.error}</p>}
      {!conflict && intent.data?.state === "rejected" && intent.data.status === 412 && <p>{t("请重新检测环境。如仍无法保存，请重启应用。", "Check environments again. If saving still fails, restart the app.")}</p>}
      {value.restart_required && <div className="v2-setting-row" role="status">
        <div><strong>{t("重启后生效", "Restart required")}</strong>
          {!canRestart && <span>{t("请关闭并重新打开桌面应用。", "Close and reopen the desktop app.")}</span>}</div>
        {canRestart && <div className="v2-setting-value"><button className="v2-settings-button"
          aria-label={t("重启并读取执行环境设置", "Restart to apply execution environments")}
          disabled={locked || dirty || environment.isFetching} onClick={() => restart.mutate()} type="button">
          <RotateCw aria-hidden="true" size={14} />{restarting ? t("正在重启…", "Restarting…") : t("重启应用", "Restart app")}</button></div>}
      </div>}
      {restart.isError && <p role="alert">{t("重启失败。", "Restart failed. ")}{desktopErrorMessage(restart.error)}</p>}
      <SettingsDialog open={reportOpen} title={t("环境检测记录", "Environment report")} onClose={() => setReportOpen(false)}>
        <EnvironmentReport value={value} />
      </SettingsDialog>
    </>}
  </section>;
}

function BackendState({ backend }: { backend: SandboxEnvironmentBackendView }) {
  const { t } = useLocale();
  if (backend.status === "not_checked") return t("待检测", "Not checked");
  if (backend.ready) return t("已就绪", "Ready");
  if (backend.blockers.some(({ code }) => code === "PROBE_FAILED" || code === "PROBE_UNAVAILABLE")) return t("未能检测", "Check unavailable");
  if (backend.status === "disabled") return t("当前未启用", "Currently disabled");
  if (backend.status === "configuration_required") return backend.backend === "sbx" ? t("需要模板", "Template required") : t("需要镜像", "Image required");
  return backend.installed ? t("尚未就绪", "Setup required") : t("未检测到安装", "Installation not found");
}

// Native probes describe the running app, even after a fix has been saved for the next launch.
function blockerMessage({ code, message }: SandboxEnvironmentBackendView["blockers"][number],
  backend: SandboxEnvironmentBackendView["backend"], enabled: boolean, source: string, t: LocaleText) {
  switch (code) {
  case "feature_disabled": case "disabled": case "BACKEND_DISABLED":
    if (backend === "local") return t(message, "Check system isolation support, or choose Docker Engine or Docker Sandboxes.");
    return enabled ? t("下次启动时启用。", "Enabled on next launch.")
      : t("启用后保存设置并重启应用。", "Enable this environment, save and restart the app.");
  case "template_missing": case "PINNED_REFERENCE_REQUIRED":
    return source ? t("重启后使用已保存的配置。", "Restart to use the saved configuration.")
      : t("填写镜像或模板摘要，保存后重启应用。", "Enter the image or template digest, save and restart the app.");
  case "PROBE_UNAVAILABLE": return t(message, "Restart the app to enable environment checks.");
  case "PROBE_FAILED": return t(message, "The check did not finish. Check the environment again.");
  case "INSTALLATION_REQUIRED": return t(message, "Check again after installation.");
  case "ENVIRONMENT_RECHECK_REQUIRED": return t(message, "Settings saved. Check the current environment again.");
  case "BACKEND_NOT_READY": return t(message, "Check the installation and local connection, then retry.");
  case "LOCAL_STARTUP_CHECK_REQUIRED": return t(message, "Restart the app to check local workspace isolation.");
  case "DOCKER_ENGINE_START_REQUIRED": return t(message, "Install and start Docker Engine. On Windows, select Linux containers in Docker Desktop.");
  case "DOCKER_ADAPTER_RESTART_REQUIRED": case "SBX_ADAPTER_RESTART_REQUIRED":
    return t(message, "Restart the app to use this environment.");
  case "cli_missing": case "cli_unavailable":
    return t(message, "Install sbx 0.47.0, set up virtualization and sign in to universal-code-sbx, then configure a pinned template.");
  case "cli_version_unsupported": return t(message, "Install sbx 0.47.0 and restart the app.");
  case "daemon_protocol_unavailable": case "daemon_unavailable":
    return t(message, "Start the universal-code-sbx daemon with sbx 0.47.0 and sign in, then check again.");
  case "ssh_forwarding_not_disabled": return t(message, "Turn off ssh.agentForwardingEnabled in universal-code-sbx and restart sandboxd.");
  case "mcp_helper_unavailable": case "backend_closed": return t(message, "Restart the app to register the sandbox helper, then check again.");
  case "mcp_local_gateway_required": return t(message, "Enable mcp.forceLocalGateway in universal-code-sbx and restart sandboxd.");
  case "platform_unsupported":
    return backend === "docker" ? t(message, "Use Linux containers in Docker Engine.")
      : t(message, "Choose Docker Engine or Docker Sandboxes on this platform.");
  case "architecture_unsupported": case "appcontainer_unavailable":
  case "filesystem_isolation_unavailable": case "process_isolation_unavailable": case "network_isolation_unavailable":
  case "credential_isolation_unavailable": case "conformance_probe_failed":
    if (backend === "local") return t(message, "Check system isolation support, or choose Docker Engine or Docker Sandboxes.");
    break;
  case "invalid_request": case "daemon_unreachable": case "api_unsupported": case "pids_limit_unavailable":
  case "resource_capacity_insufficient": case "image_unavailable": case "managed_egress_unavailable":
    if (backend === "docker") return t(message, "Check the pinned Standard Code image and its digest, save and restart the app.");
  }
  return message;
}

function EnvironmentReport({ value }: { value: SandboxEnvironmentView }) {
  const { t } = useLocale();
  const { settings, active_settings: active } = value;
  return <div className="v2-environment-report">
    {value.backends.map(backend => {
      const key = backend.backend;
      const saved = key === "docker" ? settings.docker_image_digest : key === "sbx" ? settings.sbx_template : "";
      const current = key === "docker" ? active.docker_image_digest : key === "sbx" ? active.sbx_template : "";
      const enabled = key === "local" || (key === "docker" ? settings.docker_enabled : settings.sbx_enabled);
      const messages = new Set(backend.blockers.map(blocker => blockerMessage(blocker, key, enabled, saved, t)));
      return <section key={key}>
        <header><strong>{key === "local" ? t("本机工作区", "Local workspace") : sandboxBackendLabels[key]}</strong>
          <span><BackendState backend={backend} /></span></header>
        {Array.from(messages, message => <p key={message}>{message}</p>)}
        {current && <p>{t("当前使用", "In use")} <code>{current}</code></p>}
        {saved !== current && <p>{t("下次启动", "Next launch")} <code>{saved || t("未指定", "Unspecified")}</code></p>}
      </section>;
    })}
  </div>;
}
