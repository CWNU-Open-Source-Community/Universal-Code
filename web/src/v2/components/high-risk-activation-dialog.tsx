import { useRef, type RefObject } from "react";
import { SettingsDialog } from "./settings-ui";
import { useLocale, type LocaleText } from "../../lib/locale";

export type V2HighRiskProfile = "full_access" | "debug";
export type V2HighRiskActivationPhase = "idle" | "applying" | "confirming" | "restarting";

interface CapabilityCopy {
  title: string;
  description: string;
}

interface ProfileCopy {
  title: string;
  introduction: string;
  capabilities: CapabilityCopy[];
  risk: string;
  boundary: string;
  confirmLabel: string;
}

const profileCopy = (t: LocaleText): Record<V2HighRiskProfile, ProfileCopy> => ({
  full_access: {
    title: t("要开启完全访问权限吗？", "Enable full access?"),
    introduction: t("当前任务将能在当前系统用户权限范围内操作此设备，无需逐次批准。", "This task can act on this device with your system user's permissions, without approval for each action."),
    capabilities: [
      {
        title: t("文件和文件夹", "Files and folders"),
        description: t("读取、创建、修改、上传或删除此设备上任意位置的文件", "Read, create, edit, upload or delete files anywhere on this device"),
      },
      {
        title: t("终端命令", "Terminal commands"),
        description: t("运行未沙箱化的按次命令、安装软件和更改系统设置", "Run unsandboxed commands, install software and change system settings"),
      },
      {
        title: t("互联网、浏览器和已连接的应用", "Internet, browsers and connected apps"),
        description: t("可访问网站、发送数据和使用已启用的集成。完整 CDP 随完全访问默认开启，可单独关闭，重新开启需确认。", "Visit websites, send data and use enabled integrations. Full CDP starts enabled. You can disable it and confirm to enable it again."),
      },
    ],
    risk: t("这可能导致敏感数据丢失或泄露，也可能放大提示注入带来的风险。", "This may cause sensitive data loss or disclosure and increase the risks of prompt injection."),
    boundary: t("启用范围为当前任务，应用保持运行。请先暂停执行并等待资源释放完成。降低权限会阻止新调用，并在安全时终止现有进程。持久终端、后台进程和限时输入需单独启用调试模式。", "Applies to this task while the app stays open. First pause execution and wait for resources to be released. Reducing permissions blocks new calls and stops existing processes when safe. Persistent terminals, background processes and timed input require debug mode."),
    confirmLabel: t("启用完全访问", "Enable full access"),
  },
  debug: {
    title: t("要开启调试模式吗？", "Enable debug mode?"),
    introduction: t("调试模式使用你的系统账户权限。仅在信任当前工作区及其内容时启用。", "Debug mode uses your system account permissions. Only enable it in a trusted workspace."),
    capabilities: [
      {
        title: t("独立的任务权限", "Permissions for each task"),
        description: t("完全访问仍需逐个任务明确确认。网络、浏览器、集成和验证功能各自的限制仍有效。", "Confirm Full access separately for each task. Network, browser, integration and verification limits still apply."),
      },
      {
        title: t("持久终端和后台进程", "Persistent terminals and background processes"),
        description: t("需要本地执行、Debug 交互和完全访问。降低权限会立即阻止新调用。", "Requires local execution, Debug interaction and Full access. Lowering permissions immediately blocks new calls."),
      },
      {
        title: t("终端输入与调试控制", "Terminal input and debug controls"),
        description: t("限时授权后才能向持久终端输入内容或调试。", "Send input to persistent terminals and debug within a separately authorized time window"),
      },
    ],
    risk: t("终端和后台进程可能在界面操作结束后继续运行，凭证、环境变量和调试数据也可能暴露。", "Terminals and background processes may continue after UI actions finish. Credentials, environment variables and debug data may be exposed."),
    boundary: t("确认桌面警告后，应用重启并准备持久终端、后台进程和限时终端输入。任务已保存的权限会保留。重启后请暂停执行，等待资源释放并重新确认完全访问。", "Confirm the desktop warning to restart and prepare persistent terminals, background processes and timed input. Saved permissions are retained. After restarting, pause the task and wait for resources to be released before reconfirming Full access."),
    confirmLabel: t("启用并重启", "Enable and restart"),
  },
});

export function V2HighRiskActivationDialog({ open, profile, phase = "idle", error,
  returnFocusRef, onCancel, onConfirm }: {
  open: boolean;
  profile: V2HighRiskProfile | null;
  phase?: V2HighRiskActivationPhase;
  error?: string;
  returnFocusRef?: RefObject<HTMLElement | null>;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  const { t } = useLocale();
  const cancelRef = useRef<HTMLButtonElement>(null);
  const busy = phase !== "idle";
  if (!profile || !open) return null;
  const copy = profileCopy(t)[profile];
  const progress = phase === "restarting" ? t("正在重启…", "Restarting…") : phase === "applying"
    ? t("正在应用…", "Applying…") : t("等待系统确认…", "Waiting for system confirmation…");
  return <SettingsDialog open={open} title={copy.title} onClose={onCancel} busy={busy}
    initialFocusRef={cancelRef} returnFocusRef={returnFocusRef} footer={<>
      {busy && <span role="status">{progress}</span>}
      <button className="v2-settings-button" disabled={busy} onClick={onCancel} ref={cancelRef} type="button">{t("取消", "Cancel")}</button>
      <button className="v2-settings-button is-primary" type="button" disabled={busy} onClick={onConfirm}>{copy.confirmLabel}</button>
    </>}>
    <p>{copy.introduction}</p>
    <dl className="v2-risk-capabilities">{copy.capabilities.map(({ title, description }) =>
      <div key={title}><dt>{title}</dt><dd>{description}</dd></div>)}</dl>
    <div role="note"><strong>{t("影响范围", "Scope")}</strong><p>{copy.boundary}</p></div>
    <p className="v2-permission-risk">{copy.risk}</p>
    {error && <p className="v2-permission-risk" role="alert">{error}</p>}
  </SettingsDialog>;
}
