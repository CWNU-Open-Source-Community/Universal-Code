import { useEffect, useRef, useState } from "react";
import { FolderOpen, LoaderCircle } from "lucide-react";
import { SettingsDialog } from "../v2/components/settings-ui";
import { InfoList, stateLabel } from "./extension-ui";
import {
  desktopErrorMessage,
  installDesktopSkillPackage,
  selectDesktopSkillPreview,
  type DesktopSkillInstallResult,
  type DesktopSkillPreview,
} from "../lib/desktop-bridge";
import { formatBytes, formatNumber } from "../lib/format";
import { useLocale } from "../lib/locale";

export function DesktopSkillPreviewDialog({ open, onClose, onInstalled, installationEnabled = false }: {
  onInstalled?: () => void;
  open: boolean;
  onClose: () => void;
  installationEnabled?: boolean;
}) {
  const { t } = useLocale();
  const [preview, setPreview] = useState<DesktopSkillPreview | null>(null);
  const [installed, setInstalled] = useState<DesktopSkillInstallResult | null>(null);
  const [surface, setSurface] = useState<"code" | "cyber">("code");
  const [confirmed, setConfirmed] = useState(false);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const operationKey = useRef("");


  useEffect(() => {
    if (!open) {
      setPreview(null);
      setSurface("code");
      setInstalled(null);
      setConfirmed(false);
      setError("");
      setLoading(false);
    }
  }, [open]);

  if (!open) {
    return null;
  }

  const select = async () => {
    if (loading) {
      return;
    }
    setLoading(true);
    setError("");
    try {
      const selected = await selectDesktopSkillPreview();
      if (selected) {
        setPreview(selected);
        setInstalled(null);
        setConfirmed(false);
        operationKey.current = `desktop-skill-install-${globalThis.crypto.randomUUID()}`;
      }
    } catch (caught) {
      setError(desktopErrorMessage(caught));
    } finally {
      setLoading(false);
    }
  };

  const install = async () => {
    if (!preview || !installationEnabled || !confirmed || loading || installed) return;
    setLoading(true);
    setError("");
    try {
      setInstalled(await installDesktopSkillPackage(preview, surface, operationKey.current));
      onInstalled?.();
    } catch (caught) {
      setError(desktopErrorMessage(caught));
    } finally {
      setLoading(false);
    }
  };

  const choose = <button className="v2-settings-button" disabled={loading} onClick={() => void select()} type="button">
    {loading ? <LoaderCircle aria-hidden="true" className="spin" size={15} /> : <FolderOpen aria-hidden="true" size={15} />}
    {preview ? t("重新选择", "Choose again") : t("选择文件", "Choose file")}
  </button>;
  return <SettingsDialog open busy={loading} onClose={onClose}
    title={installationEnabled ? t("导入技能", "Import skill") : t("预览技能", "Preview skill")}
    footer={preview && <>
      {choose}
      {installed ? <button className="v2-settings-button is-primary" type="button" onClick={onClose}>{t("完成", "Done")}</button>
        : installationEnabled && <button className="v2-settings-button is-primary" disabled={loading || !confirmed}
          onClick={() => void install()} type="button">{loading ? t("正在导入…", "Importing…") : t("导入", "Import")}</button>}
    </>}>
    <div className="extension-stack">
      {!preview && <>
        <p>{t("支持 SKILL.md、plugin.json 和 ZIP 文件。", "Choose SKILL.md, plugin.json or a ZIP file.")}</p>
        {choose}
      </>}
      {preview && <SkillPreviewDetails preview={preview} />}
      {preview && installationEnabled && !installed && <div className="extension-form">
        <label>{t("安装到", "Install in")}
          <select value={surface} disabled={loading} onChange={(event) => {
            setSurface(event.target.value as "code" | "cyber");
            setConfirmed(false);
            operationKey.current = `desktop-skill-install-${crypto.randomUUID()}`;
          }}>
            <option value="code">Code</option><option value="cyber">Cyber</option>
          </select>
        </label>
        {"skill_count" in preview && <p>{t("导入后需审查并启用。", "Review and enable after importing.")}</p>}
        <label><input checked={confirmed} disabled={loading} onChange={(event) => setConfirmed(event.target.checked)} type="checkbox" />
          {t("确认以未受信任状态导入。运行时仍需任务授权。", "Import as untrusted. Execution requires task permission.")}</label>
      </div>}
      {installed && <p role="status">{"installation" in installed ?
        stateLabel(installed.installation.state, t) + (installed.installation.state === "staged" ? t("。请在已安装列表中审查并启用。", ". Review and enable it under Installed.") : "") :
        installed.receipt.replayed ? t("已确认上次安装成功。", "Previous installation confirmed.") :
          t(`已安装到 ${installed.surface}。`, `Installed in ${installed.surface}.`)}</p>}
      {error && <p role="alert">{error}</p>}
    </div>
  </SettingsDialog>;
}

function SkillPreviewDetails({ preview }: { preview: DesktopSkillPreview }) {
  const { t } = useLocale();
  const native = "skill_count" in preview;
  const risks: Record<string, string> = {
    untrusted_instructions: t("技能指令来自未受信任的来源。", "The skill contains untrusted instructions."),
    declared_tools_not_capabilities: t("工具权限需单独批准。", "Tools require separate permission."),
  };
  return <>
    <strong>{preview.name} {preview.version}</strong>
    <InfoList items={[
      [t("技能数", "Skills"), native && formatNumber(preview.skill_count)],
      [t("适用模式", "Modes"), !native && preview.profiles.join(", ")],
      [t("所需工具", "Tools"), !native && preview.declared_tools.join(", ")],
      [t("内容大小", "Content size"), !native && formatBytes(preview.content_bytes)],
      [t("令牌上限", "Token limit"), !native && formatNumber(preview.content_token_upper_bound)],
      [t("文件数", "Files"), formatNumber(preview.entry_count)],
      [t("压缩包大小", "Archive size"), formatBytes(preview.archive_bytes)],
      ["SHA-256", <code>{preview.archive_sha256}</code>],
      [t("包指纹", "Package fingerprint"), !native && <code>{preview.package_fingerprint}</code>],
    ]} />
    {!native && preview.risk_codes.length > 0 && <p className="inline-warning">{preview.risk_codes.map((risk) => risks[risk] ?? risk).join(" ")}</p>}
  </>;
}
