import type { ApprovalContinuationView } from "../api/types";
import { useLocale } from "../lib/locale";

export function ApprovalContinuationNotice({ continuation, path }: {
  continuation?: ApprovalContinuationView;
  path?: string;
}) {
  const { t } = useLocale();
  if (continuation?.state !== "failed" && continuation?.state !== "not_started") return null;
  const failed = continuation.state === "failed";
  const text = failed
    ? t("审批已保存，后续执行失败；请查看记录后在当前对话继续。",
      "Review saved, but subsequent execution failed. Check the records and continue in this conversation.")
    : t("发送新消息可在当前对话继续。", "Send a new message to continue in this conversation.");
  return <div className={failed ? "inline-warning" : undefined} role={failed ? "alert" : "status"}>
    {path && <p><code>{path}</code></p>}
    <p>{text}{continuation.error_code && <> <code>{continuation.error_code}</code></>}</p>
  </div>;
}
