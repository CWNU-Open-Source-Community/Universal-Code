import { useContext, useId, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RefreshCw, RotateCw } from "lucide-react";
import type { APIClient } from "../api/client";
import { confirmDesktopVerificationSettings, desktopErrorMessage, desktopVerificationSettingsAvailable,
  desktopVerificationSettingsProtocol, getDesktopVerificationSettings, restartDesktopWithVerificationSettings,
  type DesktopVerificationSettingsRequest } from "../lib/desktop-bridge";
import { useLocale } from "../lib/locale";
import { useV2PersistenceWarning, useV2RecoveryStore } from "../v2/recovery-storage";
import { EnvironmentActions, EnvironmentHeader } from "../v2/components/environment-actions";

const settingsKey = ["desktop-verification-settings"] as const;
const features = ["ui_evidence_enabled", "batch_validation_enabled"] as const;

export function VerificationSettingsPanel({ client }: { client: Pick<APIClient, "baseURL"> }) {
  const { t } = useLocale();
  const header = useContext(EnvironmentHeader);
  const id = useId();
  const available = client.baseURL === "/api/v1" && desktopVerificationSettingsAvailable();
  const queries = useQueryClient();
  const recovery = useV2RecoveryStore();
  const persistenceWarning = useV2PersistenceWarning();
  const [draft, setDraft] = useState<DesktopVerificationSettingsRequest | null>(null);
  const [notice, setNotice] = useState("");
  const settings = useQuery({ queryKey: settingsKey, queryFn: getDesktopVerificationSettings,
    enabled: available, retry: false, refetchOnWindowFocus: false });
  const save = useMutation({ mutationFn: (request: DesktopVerificationSettingsRequest) => confirmDesktopVerificationSettings(request),
    onSuccess: (result) => {
      queries.setQueryData(settingsKey, result.view);
      if (result.status === "saved") setDraft(null);
      setNotice(result.status === "cancelled" ? t("已取消保存，启用偏好未更改。", "Save cancelled.") :
        result.view.restart_required ? t("验证设置已保存，重启应用后生效。", "Verification settings saved. Restart to apply.") : t("验证设置已保存。", "Verification settings saved."));
      void queries.invalidateQueries({ predicate: (query) => query.queryKey.includes("capability-readiness") });
    },
  });
  const restart = useMutation({ mutationFn: async () => {
    if (persistenceWarning) throw new Error(t("部分草稿或待确认请求尚未保存，请先处理保存提示再重启。", "Save pending drafts and requests before restarting."));
    recovery?.assertReadable();
    return restartDesktopWithVerificationSettings();
  }, onSuccess: (result) => setNotice(result.status === "cancelled" ? t("已取消重启，保存的设置仍保留。", "Restart cancelled. Your settings are saved.") : t("正在重启应用…", "Restarting…")) });
  const value = settings.data;
  const selection = draft?.settings ?? value?.settings;
  const dirty = !!value && !!selection && features.some(key => selection[key] !== value.settings[key]);
  const restarting = restart.isPending || restart.data?.status === "restarting";
  const busy = save.isPending || restarting;
  const reload = async () => {
    const result = await settings.refetch();
    if (!result.error) { setDraft(null); save.reset(); restart.reset(); setNotice(t("已重新读取保存的验证设置。", "Verification settings reloaded.")); }
  };

  const conflict = dirty && draft?.expected_revision !== value?.revision;
  const disabled = busy || !value?.can_save || save.isError || settings.isFetching || conflict;
  return <section aria-label={t("验证功能设置", "Verification settings")} className="v2-settings-section v2-environment-panel">
    {!header && <h2>{t("验证功能", "Verification")}</h2>}
    {!available ? <p>{t("请在支持验证设置的桌面版本中连接本机服务。", "Connect to a local service in a supported desktop app.")}</p> : <>
      <EnvironmentActions tab="verification">
        <button type="button" className="v2-settings-button" disabled={busy || settings.isFetching}
          aria-label={t("重新读取验证设置", "Reload verification settings")} onClick={() => void reload()}>
          <RefreshCw aria-hidden="true" size={14} />{t("重新读取", "Reload")}</button>
        {value && selection && <button type="button" className="v2-settings-button is-primary" disabled={!dirty || disabled}
          aria-label={t("保存验证设置", "Save verification settings")}
          onClick={() => { if (draft) { setNotice(""); save.mutate(draft); } }}>
          {save.isPending ? t("等待确认…", "Waiting for confirmation…") : t("保存", "Save")}</button>}
      </EnvironmentActions>
      {settings.isPending && <p role="status">{t("正在读取验证设置…", "Loading verification settings…")}</p>}
      {settings.isError && <p role="alert">{t("无法读取验证设置。", "Couldn’t load verification settings. ")}{desktopErrorMessage(settings.error)}</p>}
      {value && selection && <>
        <h2>{t("下次启动时启用", "Enable on next launch")}</h2>
        {features.map(key => {
          const differs = selection[key] !== value.active_settings[key];
          return <div className="v2-setting-row" key={key}>
            <div><strong><label htmlFor={id + key}>{key === "ui_evidence_enabled"
              ? t("浏览器验证", "Browser verification") : t("批量验证（Go / npm）", "Batch verification (Go / npm)")}</label></strong>
              {differs && <span id={id + key + "-active"}>{value.active_settings[key]
                ? t("当前进程：已启用", "Currently enabled") : t("当前进程：未启用", "Currently disabled")}</span>}</div>
            <div className="v2-setting-value"><input type="checkbox" id={id + key} checked={selection[key]} disabled={disabled}
              aria-describedby={differs ? id + key + "-active" : undefined}
              onChange={event => {
                const next = { ...selection, [key]: event.currentTarget.checked };
                setDraft(features.every(field => next[field] === value.settings[field]) ? null :
                  { protocol_version: desktopVerificationSettingsProtocol, expected_revision: value.revision, settings: next });
                setNotice("");
              }} /></div>
          </div>;
        })}
        {!value.can_save && <p>{t("当前桌面会话仅可查看验证设置。", "Verification settings are read-only in this desktop session.")}</p>}
        {conflict && <p role="alert">{t("验证设置已在别处更改。重新读取会替换当前草稿。", "Verification settings changed elsewhere. Reloading replaces this draft.")}</p>}
        {value.restart_required && <>
          <div className="v2-setting-row"><div><strong>{t("重启应用", "Restart app")}</strong>
            <span>{t("重启后会重新核对任务权限。", "Task permissions will be checked again.")}</span></div>
            <div className="v2-setting-value"><button type="button" className="v2-settings-button"
              aria-label={t("重启以应用验证设置", "Restart to apply verification settings")}
              disabled={busy || dirty || settings.isFetching || save.isError || !value.can_restart || !!persistenceWarning}
              onClick={() => { setNotice(""); restart.mutate(); }}><RotateCw aria-hidden="true" size={14} />
              {restarting ? t("正在重启…", "Restarting…") : t("重启并应用", "Restart to apply")}</button></div>
          </div>
          {persistenceWarning && <p role="alert">{persistenceWarning} {t("请先处理保存问题，再重启应用。", "Resolve the save issue before restarting.")}</p>}
        </>}
      </>}
      {save.isError && <p role="alert">{t("保存结果待核对。", "Save unconfirmed. ")}{desktopErrorMessage(save.error)} {t("请重新读取设置后继续。", "Reload the settings to continue.")}</p>}
      {restart.isError && <p role="alert">{t("重启失败，已保存的设置仍保留。", "Restart failed. Your settings are saved. ")}{desktopErrorMessage(restart.error)}</p>}
      {notice && !conflict && <p role="status">{notice}</p>}
    </>}
  </section>;
}
