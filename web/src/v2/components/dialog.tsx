import { AlertTriangle, X } from "lucide-react";
import { useId, type RefObject } from "react";
import { createPortal } from "react-dom";
import { useModalFocusTrap } from "../../hooks/use-modal-focus-trap";
import { useLocale } from "../../lib/locale";

export function V2ConfirmDialog({ open, title, description, confirmLabel, danger = false,
  busy = false, error, returnFocusRef, onCancel, onConfirm }: {
  open: boolean;
  title: string;
  description: string;
  confirmLabel: string;
  danger?: boolean;
  busy?: boolean;
  error?: string;
  returnFocusRef?: RefObject<HTMLElement | null>;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  const { t } = useLocale();
  const id = useId();
  const ref = useModalFocusTrap<HTMLElement>(open, onCancel, busy, undefined, { isolateBackground: true, returnFocusRef });
  if (!open) return null;
  return createPortal(<div className="v2-overlay" role="presentation" onMouseDown={(event) => {
    if (event.target === event.currentTarget && !busy) onCancel();
  }}>
    <section aria-labelledby={id + "-title"} aria-describedby={id + "-description"} aria-modal="true" className="v2-dialog v2-confirm-dialog"
      ref={ref} role="dialog" tabIndex={-1}>
      <header><span className={danger ? "danger" : ""}>
        <AlertTriangle aria-hidden="true" size={17} /></span>
        <h2 id={id + "-title"}>{title}</h2>
        <button aria-label={t("关闭", "Close")} disabled={busy} onClick={onCancel} type="button">
          <X aria-hidden="true" size={16} />
        </button>
      </header>
      <p id={id + "-description"}>{description}</p>
      {error && <p className="v2-inline-error" role="alert">{error}</p>}
      <footer><button disabled={busy} onClick={onCancel} type="button">{t("取消", "Cancel")}</button>
        <button className={danger ? "danger" : "primary"} disabled={busy}
          onClick={onConfirm} type="button">{busy ? t("正在处理…", "Processing…") : confirmLabel}</button></footer>
    </section>
  </div>, document.body);
}
