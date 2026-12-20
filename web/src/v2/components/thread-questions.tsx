import { useEffect, useId, useRef, useState } from "react";
import { InquirySelect } from "./inquiry-select";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import type { APIClient } from "../../api/client";
import { isRecord } from "../../api/client/validation";
import type { components } from "../../api/schema";
import { useLocale } from "../../lib/locale";
import { v2QueryKeys } from "../query-keys";
import { useV2PersistentState, useV2RecoveryStore, type V2RecoveryStore } from "../recovery-storage";
import { inputClientID } from "./mcp-input-cards";

type QuestionRequest = components["schemas"]["ThreadQuestionRequest"];
type AnswerInput = { choice: string; text: string };

function answerInput(draft: unknown, id: string): AnswerInput {
  const input = isRecord(draft) && Object.hasOwn(draft, id) ? draft[id] : undefined;
  return {
    choice: isRecord(input) && typeof input.choice === "string" ? input.choice : "",
    text: isRecord(input) && typeof input.text === "string" ? input.text : "",
  };
}

function clearQuestionDraft(store: V2RecoveryStore | null, key: string) {
  try { store?.discardDraft(key); } catch { /* The workbench reports local storage failures. */ }
}

export function ThreadQuestionCards({ client, threadID, working = false, runStatus = "" }: { client: APIClient; threadID: string; working?: boolean; runStatus?: string }) {
  const { t } = useLocale();
  const queries = useQueryClient();
  const store = useV2RecoveryStore();
  const draftPrefix = `question-draft:${encodeURIComponent(threadID)}:`;
  const canAnswer = client.hasThreadControl && client.hasRunExecution && client.hasSessionMessages;
  const connection = inputClientID(client);
  const key = [...v2QueryKeys.thread(threadID), "questions", connection];
  const query = useQuery({ queryKey: key, queryFn: async ({ signal }) => {
    // A reply can settle in another window or while this page is reloading.
    // Only reconcile drafts known before this read so a later request keeps its input.
    const previous = queries.getQueryData<QuestionRequest[]>(key);
    const known = !store || !canAnswer ? [] : previous
      ? previous.map((group) => draftPrefix + group.request_id)
      : store.draftKeys(draftPrefix);
    const groups = await client.get<QuestionRequest[]>(`/threads/${encodeURIComponent(threadID)}/questions`, {}, signal);
    if (!Array.isArray(groups) || groups.some((group) => group.thread_id !== threadID || !group.request_id ||
      !Array.isArray(group.questions) || !group.questions.length || group.questions.length > 8 ||
      group.questions.some((q) => !/^[A-Za-z0-9_-]{1,64}$/u.test(q.id) || typeof q.question !== "string" ||
        (q.options !== undefined && (!Array.isArray(q.options) || !q.options.every((v) => typeof v === "string")))))) {
      throw new Error(t("问题记录无效。", "Invalid question record."));
    }
    if (known.length && !signal.aborted) {
      const pending = new Set(groups.map((group) => draftPrefix + group.request_id));
      for (const recordKey of known) if (!pending.has(recordKey)) clearQuestionDraft(store, recordKey);
    }
    return groups;
  }, refetchInterval: (q) => working || q.state.data?.length ? 2500 : false, retry: false });
  const previousStatus = useRef(runStatus);
  const { refetch } = query;
  useEffect(() => {
    if (previousStatus.current !== runStatus) {
      previousStatus.current = runStatus;
      void refetch();
    }
  }, [runStatus, refetch]);
  return <>
    {query.data?.map((group) => <QuestionForm key={`${connection}/${threadID}/${group.request_id}`} group={group}
      canAnswer={canAnswer} draftKey={draftPrefix + group.request_id}
      submit={async (answers) => {
        try {
          await client.submitThreadTurn(threadID, { version: "thread_message_submission.v1", content: "",
            question_reply: { request_id: group.request_id, answers } }, `question-${group.request_id}`);
          queries.setQueryData<QuestionRequest[]>(key, (pending) => pending?.filter((item) => item.request_id !== group.request_id));
          clearQuestionDraft(store, draftPrefix + group.request_id);
        } finally {
          await Promise.all([queries.invalidateQueries({ queryKey: v2QueryKeys.thread(threadID) }),
            queries.invalidateQueries({ queryKey: v2QueryKeys.threads() })]);
        }
      }} />)}
    {query.isError && <p role="status">{t("未能读取待答问题。", "Could not load pending questions.")} <button onClick={() => void query.refetch()} type="button">{t("重试", "Retry")}</button></p>}
  </>;
}

function QuestionForm({ group, canAnswer, draftKey, submit }: { group: QuestionRequest; canAnswer: boolean; draftKey: string; submit: (answers: Record<string, string>) => Promise<void> }) {
  const { t } = useLocale();
  const formID = useId();
  const [draft, setDraft] = useV2PersistentState<unknown>(draftKey, null);
  const edit = (id: string, change: Partial<AnswerInput>) => setDraft((current: unknown) => ({
    ...(isRecord(current) ? current : {}), [id]: { ...answerInput(current, id), ...change },
  }));
  const [sending, setSending] = useState(false);
  const [error, setError] = useState("");
  return <form aria-labelledby={`${formID}-question-0`} className="v2-approval-card v2-mcp-input v2-thread-inquiry" onSubmit={async (event) => {
    event.preventDefault();
    if (!canAnswer || sending) return;
    const answers = Object.fromEntries(group.questions.map((q) => {
      const { choice, text } = answerInput(draft, q.id);
      return [q.id, q.options?.length && choice !== "custom" && choice !== "" ? q.options[Number(choice)] : text.trim()];
    }));
    setError(""); setSending(true);
    try { await submit(answers); }
    catch (cause) { setError(cause instanceof Error ? cause.message : t("未能提交答复。", "Could not submit this reply.")); }
    finally { setSending(false); }
  }}>
    <div className="v2-inquiry-fields">
      {group.questions.map((q, index) => {
        const { choice, text } = answerInput(canAnswer ? draft : null, q.id);
        const options = q.options ?? [];
        const questionID = `${formID}-question-${index}`;
        const answerID = `${formID}-answer-${index}`;
        const custom = options.length > 0 && choice === "custom";
        const customLabel = custom ? t("你的回答", "Your answer") : undefined;
        return <div className="v2-inquiry-field" key={q.id}>
          <label className="v2-approval-question" htmlFor={answerID} id={questionID}>{q.question}</label>
          <div className="v2-inquiry-controls">
            {options.length > 0 && <InquirySelect id={answerID} required disabled={!canAnswer || sending} value={choice}
              onChange={(e) => edit(q.id, { choice: e.currentTarget.value })}>
              <option value="">{t("请选择", "Choose an option")}</option>
              {options.map((option, optionIndex) => <option value={optionIndex} key={option}>{option}</option>)}
              <option value="custom">{t("自行填写", "Write an answer")}</option>
            </InquirySelect>}
            {(!options.length || custom) && <textarea aria-describedby={custom ? questionID : undefined} aria-label={customLabel}
              id={custom ? undefined : answerID} placeholder={customLabel} required rows={2}
              disabled={!canAnswer || sending} value={text} maxLength={16384}
              onKeyDown={(event) => {
                if (event.key !== "Enter" || event.shiftKey || event.ctrlKey || event.altKey || event.metaKey ||
                  event.nativeEvent.isComposing || event.keyCode === 229) return;
                event.preventDefault();
                if (!event.repeat) event.currentTarget.form?.requestSubmit();
              }} onChange={(e) => edit(q.id, { text: e.currentTarget.value })} />}
          </div>
        </div>;
      })}
    </div>
    {error && <p role="alert">{error}</p>}
    {canAnswer && <footer className="v2-approval-actions">
      {group.questions.some((q) => !q.options?.length || answerInput(draft, q.id).choice === "custom") &&
        <small>{t("Enter 提交，Shift+Enter 换行。", "Enter submits; Shift+Enter adds a line.")}</small>}
      <button type="submit" className="primary" disabled={sending}>{t("提交答复", "Submit reply")}</button></footer>}
  </form>;
}
