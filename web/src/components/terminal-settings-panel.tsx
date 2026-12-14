import { useId, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useLocale } from "../lib/locale";
import { desktopErrorMessage } from "../lib/desktop-bridge";
import { desktopTerminalSettingsAvailable, getDesktopTerminalSettings, saveDesktopTerminalSettings,
  type TerminalSettings } from "../lib/desktop-terminal-settings";
import { RefreshCw } from "lucide-react";
import { EnvironmentActions } from "../v2/components/environment-actions";
import "./terminal-settings-panel.css";

const settingsKey = ["desktop-terminal-settings"] as const;
export function TerminalSettingsPanel() {
  const { t } = useLocale();
  const queries = useQueryClient();
  const id = useId();
  const available = desktopTerminalSettingsAvailable();
  const [draft, setDraft] = useState<{ revision: number; value: TerminalSettings } | null>(null);
  const [notice, setNotice] = useState("");
  const query = useQuery({ queryKey: settingsKey, queryFn: getDesktopTerminalSettings, enabled: available, retry: false, refetchOnWindowFocus: false });
  const save = useMutation({ mutationFn: async () => {
    if (!draft) throw new Error("No terminal preference change");
    return saveDesktopTerminalSettings(draft.revision, draft.value);
  }, onSuccess: (result) => {
    if (result.status === "saved") {
      queries.setQueryData(settingsKey, result.view); setDraft(null);
      setNotice(t("已保存。授权立即生效，新终端使用所选 Shell。", "Saved. Access settings apply now. New terminals use the selected shell."));
    } else setNotice(t("已取消，设置未改变。", "Cancelled. Settings are unchanged."));
  } });
  const view = query.data;
  const value = draft?.value ?? view?.settings;
  const change = (patch: Partial<TerminalSettings>) => {
    if (!view || !value) return;
    setDraft({ revision: draft?.revision ?? view.revision, value: { ...value, ...patch } }); setNotice(""); save.reset();
  };
  const reload = async () => { const result = await query.refetch(); if (result.isSuccess) { setDraft(null); save.reset(); setNotice(""); } };
  const shell = view?.shells.find(item => item.id === value?.default_shell);
  const validDuration = !!value && Number.isInteger(value.manual_ttl_seconds) &&
    value.manual_ttl_seconds >= 15 && value.manual_ttl_seconds <= 900;
  const dirty = !!value && !!view && (value.agent_control !== view.settings.agent_control ||
    value.default_shell !== view.settings.default_shell || value.manual_ttl_seconds !== view.settings.manual_ttl_seconds);
  const disabled = save.isPending || query.isFetching || !view?.can_save;
  return <section className="v2-settings-section v2-environment-panel terminal-settings" aria-label={t("内置终端", "Integrated terminal")}>
    {available && <EnvironmentActions tab="terminal">
      <button type="button" className="v2-settings-button" disabled={save.isPending || query.isFetching}
        aria-label={t("重新读取终端设置", "Reload terminal settings")} onClick={() => void reload()}>
        <RefreshCw aria-hidden="true" size={14} />{t("重新读取", "Reload")}</button>
      {view && <button type="button" className="v2-settings-button is-primary" aria-label={t("保存终端设置", "Save terminal settings")}
        disabled={disabled || !dirty || !validDuration} onClick={() => save.mutate()}>
        {save.isPending ? t("正在保存…", "Saving…") : t("保存", "Save")}</button>}
    </EnvironmentActions>}
    {!available ? <p>{t("请在桌面应用中设置终端。", "Configure the terminal in the desktop app.")}</p>
      : !value ? <p role={query.isError ? "alert" : "status"}>{query.isError ? desktopErrorMessage(query.error) : t("正在读取终端设置…", "Loading terminal settings…")}</p>
      : <>
        <div className="v2-setting-row">
          <div><strong><label htmlFor={id + "-access"}>{t("Agent 操作内置终端", "Agent access to the terminal")}</label></strong>
            <span id={id + "-access-info"}>{value.agent_control === "full"
              ? t("有完全访问权限的任务可直接读取输出、提交命令。可随时在终端停止授权。", "Tasks with Full access can read output and run commands without approval. Stop access in the terminal at any time.")
              : value.agent_control === "disabled" ? t("仅允许手动操作。", "You can still use the terminal manually.")
                : t("在终端点击“允许 Agent”，到期后需重新授权。", "Choose Allow Agent in the terminal. Renew access after it expires.")}</span></div>
          <div className="v2-setting-value"><select id={id + "-access"} disabled={disabled}
            aria-describedby={id + "-access-info"} value={value.agent_control}
            onChange={event => change({ agent_control: event.target.value as TerminalSettings["agent_control"],
              ...(!validDuration && view ? { manual_ttl_seconds: view.settings.manual_ttl_seconds } : {}) })}>
            <option value="disabled">{t("禁止", "Disabled")}</option>
            <option value="manual">{t("手动限时授权", "Manual temporary access")}</option>
            <option value="full">{t("完全允许", "Fully allowed")}</option>
          </select></div>
        </div>
        {value.agent_control === "manual" && <div className="v2-setting-row">
          <div><strong><label htmlFor={id + "-duration"}>{t("每次授权时长（秒）", "Authorization duration (seconds)")}</label></strong>
            <span id={id + "-range"} role={!validDuration ? "alert" : undefined}>
              {t("15–900 秒，默认 300 秒。", "15–900 seconds. Default is 300.")}</span></div>
          <div className="v2-setting-value"><input id={id + "-duration"} type="number" min={15} max={900} step={1}
            aria-invalid={!validDuration} aria-describedby={id + "-range"} disabled={disabled}
            value={Number.isFinite(value.manual_ttl_seconds) ? value.manual_ttl_seconds : ""}
            onChange={event => change({ manual_ttl_seconds: event.target.valueAsNumber })} /></div>
        </div>}
        <div className="v2-setting-row">
          <div><strong><label htmlFor={id + "-shell"}>{t("新终端的 Shell", "Shell for new terminals")}</label></strong>
            {value.default_shell === "auto" && <span>{t("Windows 优先使用 PowerShell 7。", "Windows prefers PowerShell 7.")}</span>}
            {value.default_shell === "cmd" && <span>{t("Windows 隔离环境仍使用 PowerShell 7。", "Isolated Windows tasks still use PowerShell 7.")}</span>}
            {shell?.available && <span className="terminal-shell-path"><code>{shell.path}</code>{shell.version && " · " + shell.version}</span>}</div>
          <div className="v2-setting-value"><select disabled={disabled} id={id + "-shell"} value={value.default_shell}
            onChange={event => change({ default_shell: event.target.value as TerminalSettings["default_shell"] })}>
            <option value="auto">{t("自动", "Automatic")}</option>
            {view?.shells.map(item => <option key={item.id} value={item.id} disabled={!item.available}>{item.name}{!item.available ? t(" · 未安装", " · Not installed") : ""}</option>)}
          </select></div>
        </div>
      </>}
    {value && query.isError && <p role="alert">{desktopErrorMessage(query.error)}</p>}
    {save.isError && <p role="alert">{desktopErrorMessage(save.error)}</p>}
    {view && !view.can_save && <p>{t("直接打开桌面应用即可保存终端偏好。", "Open the desktop app normally to save terminal preferences.")}</p>}
    {notice && <p role="status">{notice}</p>}
  </section>;
}
