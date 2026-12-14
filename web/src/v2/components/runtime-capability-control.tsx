import { useId, useRef, useState, type MouseEvent } from "react";
import { useMutation } from "@tanstack/react-query";
import { LoaderCircle, RotateCw } from "lucide-react";
import {
  desktopCurrentRiskProfile,
  desktopDebugRestartEnabled,
  desktopErrorMessage,
  restartDesktopInDebugMode,
  type DesktopRuntimeRiskProfile,
} from "../../lib/desktop-bridge";
import {
  V2HighRiskActivationDialog,
} from "./high-risk-activation-dialog";

import { useLocale, type LocaleText } from "../../lib/locale";

const sessionCopy = (t: LocaleText): Record<DesktopRuntimeRiskProfile, {
  label: string;
  detail: string;
}> => ({
  safe: {
    label: t("标准运行时", "Standard runtime"),
    detail: t("开启完全访问前，先暂停任务并等待资源释放。重启后需重新确认权限。", "Pause the task and wait for resources to be released before enabling Full access. Confirm it again after restart."),
  },
  debug: {
    label: t("调试已开启", "Debug enabled"),
    detail: t("持久终端和后台进程还需本地执行、Debug 交互及任务的完全访问权限。", "Persistent terminals and background processes require local execution, Debug interaction and Full access."),
  },
});

function actionState(current: DesktopRuntimeRiskProfile | null,
  restartEnabled: boolean, t: LocaleText): { disabled: boolean; label: string } {
  if (current === null) return { disabled: true, label: t("桌面会话不可用", "Desktop session unavailable") };
  if (current === "debug") return { disabled: true, label: t("调试运行时已开启", "Debug runtime enabled") };
  if (!restartEnabled) return { disabled: true, label: t("重启入口不可用", "Restart unavailable") };
  return { disabled: false, label: t("启用调试模式并重启", "Enable debug mode and restart") };
}

export function V2RuntimeCapabilityControl() {
  const { t } = useLocale();
  const titleID = useId();
  const [open, setOpen] = useState(false);
  const [restarting, setRestarting] = useState(false);
  const returnFocusRef = useRef<HTMLButtonElement>(null);
  const current = desktopCurrentRiskProfile();
  const restartEnabled = desktopDebugRestartEnabled();
  const mutation = useMutation({
    mutationFn: () => restartDesktopInDebugMode(),
    onSuccess: (result) => {
      if (result.status === "cancelled") {
        setOpen(false);
        return;
      }
      setRestarting(true);
    },
  });
  const beginActivation = (event: MouseEvent<HTMLButtonElement>) => {
    returnFocusRef.current = event.currentTarget;
    mutation.reset();
    setRestarting(false);
    setOpen(true);
  };
  const close = () => {
    if (mutation.isPending || restarting) return;
    mutation.reset();
    setOpen(false);
  };
  const phase = restarting ? "restarting" : mutation.isPending ? "confirming" : "idle";
  const status = current ? sessionCopy(t)[current] : {
    label: t("无法读取", "Unavailable"),
    detail: t("请在桌面应用中启用调试模式。", "Enable debug mode in the desktop app."),
  };

  const action = actionState(current, restartEnabled, t);
  return <section aria-labelledby={titleID} className="v2-settings-section">
    <h2 id={titleID}>{t("调试运行时", "Debug runtime")}</h2>
    <div className="v2-setting-row" role="group" aria-label={t("调试运行时能力", "Debug runtime capabilities")}>
      <div><strong className="v2-runtime-state">{status.label}</strong>
        <span>{status.detail}</span></div>
      <div className="v2-setting-value"><button aria-label={action.label} disabled={action.disabled || mutation.isPending || restarting}
        className="v2-settings-button" onClick={beginActivation} type="button">
        {mutation.isPending ? <LoaderCircle aria-hidden="true" className="spin" size={14} />
          : !action.disabled ? <RotateCw aria-hidden="true" size={14} /> : null}
        {action.label}
      </button></div>
    </div>
    <V2HighRiskActivationDialog error={mutation.isError
      ? desktopErrorMessage(mutation.error) : undefined}
      onCancel={close} onConfirm={() => mutation.mutate()}
      open={open} phase={phase} profile="debug"
      returnFocusRef={returnFocusRef} />
  </section>;
}
