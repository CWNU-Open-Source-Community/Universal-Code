import { useState } from "react";
import { Check, CircleAlert, Copy, LoaderCircle, RefreshCw } from "lucide-react";
import { APIRequestError } from "../../api/client";
import { useLocale, type LocaleText } from "../../lib/locale";
import { fullPermissionNotReadyMessage, localUIMessage } from "../../lib/local-ui-message";
import { V2RecoveredSubmissionError, v2TurnAwaitingTools, v2TurnFailed, v2TurnWasNotQueued } from "../use-thread-turn";

export type SubmissionObservation = "not_received" | "reserved" | "unavailable";

function submissionMessage(error: unknown, observation: SubmissionObservation | undefined, t: LocaleText) {
  if (v2TurnWasNotQueued(error)) return t("这条消息未入队，请检查引用或权限后重试。", "Message not queued. Check references and permissions, then retry.");
  if (v2TurnFailed(error)) {
    if (error instanceof APIRequestError && error.code === "FAILED_PRECONDITION" && error.message === fullPermissionNotReadyMessage)
      return localUIMessage(error.message, t);
    return t("本轮执行未完成，可发送新消息继续。", "This turn did not finish. Send a new message to continue.");
  }
  if (v2TurnAwaitingTools(error)) {
    if (observation === "not_received" || observation === "reserved")
      return t("上次操作尚未结束，稍后重试。", "The last task is still finishing. Try again shortly.");
    return t("上次操作尚未结束，暂时无法确认消息是否送达。", "The last task is still finishing. Delivery is unconfirmed.");
  }
  if (observation === "not_received") return t("暂未查到这条消息。", "No record of this message yet.");
  if (observation === "reserved") return t("消息已登记，尚未入队。", "Message recorded but not yet queued.");
  if (observation === "unavailable") return t("暂时无法核对，原消息已保留。", "Could not check delivery. The original message is saved.");
  if (error instanceof Error && !(error instanceof V2RecoveredSubmissionError) && /[\u4e00-\u9fff]/u.test(error.message))
    return localUIMessage(error.message, t);
  return t("消息是否送达尚未确认。", "Message delivery is unconfirmed.");
}

export function V2SubmissionNotice({ error, observation, busy, checking, onCheck, onResume, onRestore, append }: {
  error: unknown;
  observation?: SubmissionObservation;
  busy: boolean;
  checking: boolean;
  onCheck?: () => void;
  onResume?: () => void;
  onRestore?: () => void;
  append: boolean;
}) {
  const { t } = useLocale();
  const [copy, setCopy] = useState<"ready" | "copied" | "failed">("ready");
  const diagnostic = error instanceof Error && !(error instanceof V2RecoveredSubmissionError)
    ? [error.message, ...(error instanceof APIRequestError ? [error.code, error.requestID] : [])].filter(Boolean).join("\n") : "";
  const canResume = onResume && (observation === "not_received" || observation === "reserved");
  const checkLabel = t("重试核对", "Retry check");
  const copyLabel = copy === "copied" ? t("已复制错误详情", "Error details copied") : t("复制错误详情", "Copy error details");
  const copyDiagnostic = async () => {
    try { await navigator.clipboard.writeText(diagnostic); setCopy("copied"); }
    catch { setCopy("failed"); }
  };
  return <div className="v2-submission-notice" role={checking ? "status" : "alert"}>
    {checking ? <LoaderCircle aria-hidden="true" className="spin" size={15} /> : <CircleAlert aria-hidden="true" size={15} />}
    <span>{checking ? t("正在核对消息…", "Checking delivery…") : submissionMessage(error, observation, t)}</span>
    <div className="v2-submission-actions">
      {canResume && <button className="v2-delivery-action" type="button" disabled={busy || checking} onClick={onResume}>
        {t("重发原消息", "Retry original message")}</button>}
      {onCheck && !canResume && <button className="v2-delivery-action" type="button" disabled={busy || checking} onClick={onCheck}>{checkLabel}</button>}
      {onRestore && <button type="button" disabled={checking} onClick={onRestore}>
        {append ? t("添加到草稿", "Add to draft") : t("放回输入框", "Restore to editor")}</button>}
      {onCheck && canResume && <button className="v2-check-delivery" type="button" disabled={busy || checking}
        aria-label={checkLabel} title={checkLabel} onClick={onCheck}><RefreshCw aria-hidden="true" size={14} /></button>}
      {diagnostic && <button className="v2-copy-diagnostic" type="button" aria-label={copyLabel} title={copyLabel} onClick={() => void copyDiagnostic()}>
        {copy === "copied" ? <Check aria-hidden="true" size={14} /> : <Copy aria-hidden="true" size={14} />}
      </button>}
      {copy === "failed" && <span>{t("复制失败，请检查剪贴板权限。", "Copy failed. Check clipboard permissions.")}</span>}
    </div>
  </div>;
}
