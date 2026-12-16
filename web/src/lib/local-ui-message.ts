import type { LocaleText } from "./locale";

export const fullPermissionNotReadyMessage = "Full 权限在当前应用中尚未就绪。请在聊天权限中重新确认 Full，或切换为 Ask / Auto 后重试。";
const invalidModelResponse = "模型答复未通过校验，本轮已结束。此前已完成的操作已保留，可发送新消息继续。";
const paymentRequired = "模型服务要求付款（HTTP 402）。已完成的操作已保留，请检查账户余额或切换模型。";
const paymentRequiredEnglish = "The model provider requires payment (HTTP 402). Check the account balance or switch models. Completed work is saved.";
const replayLimit = "这次回复超出本地续接上限（1 MiB）。请降低推理强度或分步继续。";

// Match the complete recovery detail. The heading can already confirm approval.
const approvalDetails = new Map<string, [chinese: string, english: string]>([
  ["审批已保存，但模型没有返回有效答复，后续执行未完成。此前已完成的操作仍保留，请查看执行记录。",
    ["模型没有返回有效答复，后续执行未完成。此前已完成的操作仍保留，请查看执行记录。",
      "The model returned no usable answer. Completed actions are preserved. Check the execution records."]],
  ["审批已保存，但模型的工具请求未通过校验，该批请求尚未执行。此前已完成的操作仍保留，请查看执行记录。",
    ["模型的工具请求未通过校验，该批请求尚未执行。此前已完成的操作仍保留，请查看执行记录。",
      "The model's tool request failed validation. This batch was not executed. Completed actions are preserved. Check the execution records."]],
  ["审批已保存。模型服务要求付款（HTTP 402）。已完成的操作已保留，请检查账户余额或切换模型。", [paymentRequired, paymentRequiredEnglish]],
  ["审批已保存，后续回复超出本地续接上限（1 MiB）。请降低推理强度或分步继续。",
    [replayLimit, "The next response exceeded the local replay limit (1 MiB). Lower the reasoning effort or continue in smaller steps."]],
  ["审批已保存，但模型答复格式无效，后续执行未完成。此前已完成的操作仍保留，请查看执行记录。",
    ["模型答复格式无效，后续执行未完成。此前已完成的操作仍保留，请查看执行记录。",
      "The model returned an invalid response. Completed actions are preserved. Check the execution records."]],
]);

// A token budget, context overflow and a truncated completion can all use
// RESOURCE_EXHAUSTED. Show only the matching, server-owned failure message.
export function actionableTurnFailure(code: string, message: string, t: LocaleText): string | undefined {
  if (code === "FAILED_PRECONDITION" && message === fullPermissionNotReadyMessage) return localUIMessage(message, t);
  if (code === "FAILED_PRECONDITION" && message === "The model returned an invalid response. This turn ended; earlier completed actions are preserved and you can send a new message to continue") {
    return localUIMessage(invalidModelResponse, t);
  }
  if (code === "FAILED_PRECONDITION" && message === paymentRequiredEnglish) {
    return t(paymentRequired, paymentRequiredEnglish);
  }
  if (code === "FAILED_PRECONDITION" && message === "The model response exceeded the local replay limit. Lower the reasoning effort or continue in smaller steps.") {
    return localUIMessage(replayLimit, t);
  }
  if (code === "RESOURCE_EXHAUSTED" && message === "The model reached its output limit. Ask it to continue in smaller steps.") {
    return t("模型单次输出达到上限。已完成的操作已保留，可让模型分步继续。", message);
  }
  return undefined;
}

// Local recovery records retain their original messages. Translate these known
// interface messages only when displayed; unfamiliar server errors remain intact.
const messages: Record<string, string> = {
  [invalidModelResponse]: "The model returned an invalid response. This turn ended. Completed actions are preserved. Send a new message to continue.",
  "模型回复超出本地上限": "The model response exceeded the local limit",
  [paymentRequired]: paymentRequiredEnglish,
  "模型服务要求付款": "Payment required by the model provider",
  "审批已保存，模型服务要求付款": "Approval saved. Payment required by the model provider.",
  [replayLimit]: "The model response exceeded the local replay limit (1 MiB). Lower the reasoning effort or continue in smaller steps.",
  "审批已保存，模型回复超出本地上限": "Approval saved. The model response exceeded the local limit.",
  "审批已保存，后续执行因模型没有返回有效答复而结束。此前已完成的操作仍保留，请查看工具记录。": "Approval saved. The model returned no usable answer. Completed actions are preserved. Check the tool records.",
  "审批已保存，后续执行中的工具请求未通过校验，该批请求尚未执行。此前已完成的操作仍保留。": "Approval saved. The model's tool request failed validation. This batch was not executed. Completed actions are preserved.",
  "审批已保存，后续执行中的模型答复未通过校验。此前已完成的操作仍保留，请查看工具记录。": "Approval saved. The model returned an invalid response. Completed actions are preserved. Check the tool records.",
  "模型单次输出达到上限": "The model reached its output limit",
  "这次输出被截断，未执行其中的操作。请让模型分步继续。": "The response was cut off. No actions from it were run. Ask the model to continue in smaller steps.",
  [fullPermissionNotReadyMessage]: "Full permission is not ready in this app process. Reconfirm Full in the chat permissions, or switch to Ask / Auto, then retry.",
  "原创建请求无法可靠核对；已保留原记录，未创建或发送新消息。": "The original creation request could not be checked reliably. Its record is preserved; no new conversation or message was created.",
  "当前连接尚未提供数据存储身份，草稿仅保留在本窗口。": "This connection has no storage identity. Drafts are kept only in this window.",
  "无法读取本机恢复数据；原记录保持不变，当前编辑可能仅保留在本窗口。": "Could not read local recovery data. Original records are unchanged; current edits may exist only in this window.",
  "无法保存本机恢复数据；当前编辑可能仅保留在本窗口，刷新或退出后会丢失。": "Could not save local recovery data. Current edits may exist only in this window and be lost on reload or exit.",
  "本机恢复记录格式异常；原记录已保留，当前修改无法覆盖它。": "The local recovery record has an invalid format. It is preserved and cannot be overwritten by current changes.",
  "无法移除本机恢复记录；原记录可能仍然存在。": "Could not remove the local recovery record. The original may still exist.",
  "草稿版本记录异常；原记录已保留，未覆盖其他窗口的内容。": "The draft version record is invalid. Original records are preserved; other windows' content has not been overwritten.",
  "这版草稿尚未保存到本机；内容仍在本窗口，刷新或退出可能丢失。": "This draft has not been saved locally. It remains in this window and may be lost on reload or exit.",
  "其他窗口的草稿版本已经变化，请重新查看后选择。": "The draft version in another window has changed. Review it again before choosing.",
  "当前连接无法持久保存草稿；内容仅保留在本窗口。": "This connection cannot persist drafts. Content is kept only in this window.",
  "旧草稿暂时无法读取，请保留当前页面。": "The previous draft could not be read. Keep this page open.",
  "旧草稿记录格式异常，已保留原记录。请保留当前页面和正文，暂不能发送。": "The previous draft record has an invalid format and is preserved. Keep this page and text; sending is unavailable until resolved.",
  "草稿已在其他窗口更新，请查看当前版本后再发送。": "The draft was updated in another window. Review the current version before sending.",
  "草稿尚未可靠保存，请保留当前页面后重试。": "The draft has not been saved reliably. Keep this page open and retry.",
  "草稿在提交前发生变化，请查看当前版本后再发送。原消息标识和新草稿均已保留。": "The draft changed before submission. Review the current version before sending. The original message identity and new draft are kept.",
  "编辑稿尚未保存，请保留本页。": "The edit has not been saved. Keep this page open.",
  "排队消息的本机恢复记录异常，原记录已保留；请保留当前编辑内容。": "The queued message's local recovery record is invalid and is preserved. Keep your current edit.",
  "原操作内容已变化，不能覆盖后重发。": "The original operation content has changed. It cannot be overwritten and resent.",
  "提交结果已确认，但草稿清理尚未保存。原请求标识已保留。": "The submission result is confirmed, but draft cleanup has not been saved. The original request identity is kept.",
  "原草稿清理尚未保存。": "Cleanup of the original draft has not been saved.",
  "消息发送失败": "Message could not be sent",
  "上次退出时提交结果尚待确认。请使用“重试核对”查看原提交记录。": "The submission result was unconfirmed when you last exited. Use Retry check to read the original submission record.",
  "文件附件的项目或保存身份无效，未发送消息。": "The attachment's project or saved identity is invalid. No message was sent.",
  "MCP 引用身份无效，请重新选择。": "The MCP reference identity is invalid. Select it again.",
  "原提交记录内容异常，未发送新消息。原数据已保留。": "The original submission record is invalid. No new message was sent; original data is preserved.",
  "提交内容无法可靠保存，请检查原消息与文件引用。": "The submission cannot be saved reliably. Check the original message and file references.",
  "原提交标识已经绑定其他内容，未发送消息。": "The original submission identity is already bound to other content. No message was sent.",
  "更新当前任务仅支持文字；附件和引用仍保留在草稿中。": "Updating the current task supports text only. Attachments and references remain in the draft.",
  "工作目录请求尚未保存，请保留当前页面后重试。": "The working directory request has not been saved. Keep this page open and retry.",
  "无法准备聊天工作目录。": "Could not prepare the conversation's working directory.",
  "保存的工作目录请求无法读取，原记录已保留。": "The saved working directory request could not be read. The original record is preserved.",
  "最新工作记录存在未读取的间隔，请重试同步。": "There is an unread gap in the latest work records. Retry syncing.",
  "工作记录分页游标未推进，已有记录已保留。": "Work record pagination did not advance. Existing records are kept.",
  "无法保存工作区标签；当前状态仅保留在本窗口。": "Workspace tabs could not be saved. The current state is kept only in this window.",
  "已达到 12 个工作区标签上限，请先关闭暂不使用的标签。": "Maximum of 12 workspace tabs reached. Please close unused tabs before opening new ones.",
};

export function localUIMessage(message: string, t: LocaleText): string {
  const approval = approvalDetails.get(message);
  if (approval) return t(message, `Approval saved. ${approval[1]}`);
  return Object.hasOwn(messages, message) ? t(message, messages[message]) : message;
}

export function localRecoveryDetail(message: string, approvalSaved: boolean, t: LocaleText): string {
  const detail = approvalSaved && approvalDetails.get(message);
  return detail ? t(...detail) : localUIMessage(message, t);
}
