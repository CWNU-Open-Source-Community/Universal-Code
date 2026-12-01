import { useEffect, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import type { APIClient } from "../../api/client";
import type { components } from "../../api/schema";
import { useLocale } from "../../lib/locale";
import { v2QueryKeys } from "../query-keys";
import { inputClientID } from "./mcp-input-cards";

type QuestionRequest = components["schemas"]["ThreadQuestionRequest"];

export function ThreadQuestionCards({ client, threadID, working = false, runStatus = "" }: { client: APIClient; threadID: string; working?: boolean; runStatus?: string }) {
  const { t } = useLocale();
  const queries = useQueryClient();
  const connection = inputClientID(client);
  const key = [...v2QueryKeys.thread(threadID), "questions", connection];
  const query = useQuery({ queryKey: key, queryFn: async ({ signal }) => {
    const groups = await client.get<QuestionRequest[]>(`/threads/${encodeURIComponent(threadID)}/questions`, {}, signal);
    if (!Array.isArray(groups) || groups.some((group) => group.thread_id !== threadID || !group.request_id ||
      !Array.isArray(group.questions) || !group.questions.length || group.questions.length > 8 ||
      group.questions.some((q) => !/^[A-Za-z0-9_-]{1,64}$/u.test(q.id) || typeof q.question !== "string" ||
        (q.options !== undefined && (!Array.isArray(q.options) || !q.options.every((v) => typeof v === "string")))))) {
      throw new Error(t("问题记录无效。", "Invalid question record."));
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
      canAnswer={client.hasThreadControl && client.hasRunExecution && client.hasSessionMessages}
      submit={async (answers) => {
        try {
          await client.submitThreadTurn(threadID, { version: "thread_message_submission.v1", content: "",
            question_reply: { request_id: group.request_id, answers } }, `question-${group.request_id}`);
        } finally {
          await Promise.all([queries.invalidateQueries({ queryKey: v2QueryKeys.thread(threadID) }),
            queries.invalidateQueries({ queryKey: v2QueryKeys.threads() })]);
        }
      }} />)}
    {query.isError && <p role="status">{t("未能读取待答问题。", "Could not load pending questions.")} <button onClick={() => void query.refetch()} type="button">{t("重试", "Retry")}</button></p>}
  </>;
}

function QuestionForm({ group, canAnswer, submit }: { group: QuestionRequest; canAnswer: boolean; submit: (answers: Record<string, string>) => Promise<void> }) {
  const { t } = useLocale();
  const [choices, setChoices] = useState<Record<string, string>>({});
  const [custom, setCustom] = useState<Record<string, string>>({});
  const [sending, setSending] = useState(false);
  const [error, setError] = useState("");
  return <form className="v2-approval-card v2-mcp-input" onSubmit={async (event) => {
    event.preventDefault();
    if (!canAnswer || sending) return;
    const answers = Object.fromEntries(group.questions.map((q) => {
      const choice = Object.hasOwn(choices, q.id) ? choices[q.id] : "";
      const customValue = Object.hasOwn(custom, q.id) ? custom[q.id].trim() : "";
      return [q.id, q.options?.length && choice !== "custom" && choice !== "" ? q.options[Number(choice)] : customValue];
    }));
    setError(""); setSending(true);
    try { await submit(answers); }
    catch (cause) { setError(cause instanceof Error ? cause.message : t("未能提交答复。", "Could not submit this reply.")); }
    finally { setSending(false); }
  }}>
    {group.questions.map((q) => {
      const choice = Object.hasOwn(choices, q.id) ? choices[q.id] : "";
      const customValue = Object.hasOwn(custom, q.id) ? custom[q.id] : "";
      const free = !q.options?.length || choice === "custom";
      return <div key={q.id}>
        {Boolean(q.options?.length) && <label>{q.question}
          <select required disabled={!canAnswer || sending} value={choice}
            onChange={(e) => setChoices((prev) => ({ ...prev, [q.id]: e.target.value }))}>
            <option value="">{t("请选择", "Choose an option")}</option>
            {q.options?.map((option, index) => <option value={index} key={option}>{option}</option>)}
            <option value="custom">{t("自行填写", "Write an answer")}</option>
          </select>
        </label>}
        {free && <label>{q.options?.length ? t("你的回答", "Your answer") : q.question}
          <input required type="text" disabled={!canAnswer || sending} value={customValue} maxLength={16384}
            onChange={(e) => setCustom((prev) => ({ ...prev, [q.id]: e.target.value }))} />
        </label>}
      </div>;
    })}
    {error && <p role="alert">{error}</p>}
    {canAnswer && <footer><button type="submit" className="primary" disabled={sending}>{t("提交答复", "Submit reply")}</button></footer>}
  </form>;
}
