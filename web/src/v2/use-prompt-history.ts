import { useEffect, useMemo, useRef, useState } from "react";
import type { APIClient } from "../api/client";
import type { ThreadSavedMessageView, ThreadTranscriptItemView } from "../api/types";
import { throwIfAborted } from "../lib/abort";
import { localUIMessage } from "../lib/local-ui-message";
import { useLocale, type LocaleText } from "../lib/locale";
import { projectThreadNarrative } from "./projection/narrative";

export type HistoryDirection = "older" | "newer";

// Transcript cursors walk durable (run ordinal, source sequence) windows
// newest first. Keep that same order across pages, including after a clock
// adjustment, and read full bodies only for entries the user actually selects.
interface PromptHistoryIndex {
  ids: string[];
  seenIDs: Set<string>;
  seenCursors: Set<string>;
  cursor: string;
  end?: "complete" | "truncated";
}

export function newPromptHistoryIndex(): PromptHistoryIndex {
  return { ids: [], seenIDs: new Set(), seenCursors: new Set(), cursor: "" };
}

export async function readPromptHistoryThrough(client: Pick<APIClient, "getPage">, threadID: string,
  signal: AbortSignal, t: LocaleText, index: PromptHistoryIndex, target: number): Promise<string | undefined> {
  while (index.ids.length <= target) {
    throwIfAborted(signal);
    if (index.end === "complete") return undefined;
    if (index.end === "truncated") throw new Error(t("已达到历史读取上限，无法读取更早的输入。", "Earlier prompts are beyond the history reading limit."));
    const cursor = index.cursor;
    const page = await client.getPage<ThreadTranscriptItemView>(`/threads/${encodeURIComponent(threadID)}/transcript`, { limit: 100 }, cursor, signal);
    throwIfAborted(signal);
    const next = page.page.next_cursor ?? "";
    // Keep this cursor retryable when a transient response would loop. Do
    // not commit IDs or advance the frontier until the page is consistent.
    if (!page.page.truncated && next && (next === cursor || index.seenCursors.has(next))) {
      throw new Error(t("输入历史分页重复，请重试。", "Prompt history repeated a page. Try again."));
    }
    const candidates = page.items.filter((item) => item.durable && !item.provisional && item.activity_type === "message" &&
      item.source === "operator" && item.kind === "operator_input" && item.status !== "pending" &&
      item.status !== "cancelled" && item.detail?.trim());
    const visible = new Set(projectThreadNarrative(candidates).filter((entry) => entry.kind === "user").map((entry) => entry.id));
    candidates.sort((a, b) => b.run_ordinal - a.run_ordinal || b.sequence - a.sequence);
    for (const item of candidates) {
      if (visible.has(item.id) && !index.seenIDs.has(item.id)) {
        index.seenIDs.add(item.id);
        index.ids.push(item.id);
      }
    }
    index.seenCursors.add(cursor);
    index.cursor = next;
    if (page.page.truncated) index.end = "truncated";
    else if (!index.cursor) index.end = "complete";
  }
  return index.ids[target];
}

interface HistorySession {
  abort: AbortController;
  original: string;
  expected: string;
  history: PromptHistoryIndex;
  bodies: Map<string, string>;
  index: number;
  loading: boolean;
}

export function usePromptHistory({ client, threadID, scope, value, blocked, apply, atBoundary }: {
  client: APIClient; threadID: string; scope: string; value: string; blocked: boolean;
  apply: (next: string, expected: string) => void;
  atBoundary: (direction: HistoryDirection) => boolean;
}) {
  const { t } = useLocale();
  const owner = useMemo(() => ({ current: null as HistorySession | null }), [client, threadID, scope]);
  const latest = useRef({ owner, value, blocked, apply, atBoundary });
  latest.current = { owner, value, blocked, apply, atBoundary };
  const [notice, setNotice] = useState<{ owner: typeof owner; text: string; error?: boolean } | null>(null);
  const cancel = () => { owner.current?.abort.abort(); owner.current = null; setNotice(null); };
  useEffect(() => () => { owner.current?.abort.abort(); owner.current = null; }, [owner]);
  // Compare with the expectation captured in this render, and only cancel the
  // session this render actually observed: a passive effect can run after the
  // next history step advanced the mutable session, or after a replacement
  // session was created, and reading either at effect time would misread a
  // stale value as an operator edit.
  const session = owner.current;
  const expecting = session?.expected;
  useEffect(() => {
    if (!session || owner.current !== session) return;
    if (blocked || value !== expecting) cancel();
  }, [owner, session, blocked, value, expecting]);

  const navigate = (direction: HistoryDirection): boolean => {
    if (!threadID || blocked || !atBoundary(direction)) return false;
    let session = owner.current;
    if (session && value !== session.expected) { cancel(); session = null; }
    if (!session) {
      if (direction !== "older" || value !== "") return false;
      session = { abort: new AbortController(), original: value, expected: value, index: -1, loading: false, bodies: new Map(), history: newPromptHistoryIndex() };
      owner.current = session;
    }
    const target = session.index + (direction === "older" ? 1 : -1);
    if (direction === "newer" && target < 0) {
      apply(session.original, session.expected); cancel(); return true;
    }
    if (session.loading) {
      if (direction === "older") return true;
      // Step back from the last displayed prompt. Share the confirmed pages
      // and bodies, but isolate the pending request's cleanup from this step.
      session.abort.abort();
      session = { ...session, abort: new AbortController() };
      owner.current = session;
    }
    session.loading = true;
    setNotice({ owner, text: t("正在读取历史输入…", "Reading prompt history…") });
    const current = session;
    const stillCurrent = () => owner.current === current && !current.abort.signal.aborted &&
      latest.current.owner === owner && !latest.current.blocked && latest.current.value === current.expected && latest.current.atBoundary(direction);
    void (async () => {
      const id = current.history.ids[target] ?? await readPromptHistoryThrough(client, threadID, current.abort.signal, t, current.history, target);
      if (!stillCurrent()) { if (owner.current === current) cancel(); return; }
      if (!id) {
        setNotice({ owner, text: current.history.ids.length ? t("已到最早的输入。", "You have reached the oldest prompt.") : t("暂无可回填的历史输入。", "No previous prompts to recall.") });
        return;
      }
      let text = current.bodies.get(id);
      if (text === undefined) {
        const saved = await client.get<ThreadSavedMessageView>(`/threads/${encodeURIComponent(threadID)}/messages/${encodeURIComponent(id)}`, {}, current.abort.signal);
        throwIfAborted(current.abort.signal);
        if (saved.message_id !== id || typeof saved.content !== "string" || !saved.content.trim()) {
          throw new Error(t("历史输入原文不可用，请重试。", "The original prompt is unavailable. Try again."));
        }
        text = saved.content; current.bodies.set(id, text);
      }
      if (!stillCurrent()) { if (owner.current === current) cancel(); return; }
      latest.current.apply(text, current.expected);
      current.expected = text; current.index = target;
      const total = current.history.end === "complete" ? String(current.history.ids.length) : `${current.history.ids.length}+`;
      setNotice({ owner, text: t(`历史输入 ${target + 1} / ${total}（仅文字）· 开头 ↑ 更早，末尾 ↓ 返回`,
        `Prompt history ${target + 1} / ${total} (text only) · ↑ at start for older, ↓ at end to return`) });
    })().catch((failure: unknown) => {
      if (!stillCurrent()) { if (owner.current === current) cancel(); return; }
      setNotice({ owner, error: true, text: t("历史输入未回填：", "Prompt was not recalled: ") +
        (failure instanceof Error ? localUIMessage(failure.message, t) : t("读取失败，请重试。", "Read failed. Try again.")) });
    }).finally(() => { current.loading = false; });
    return true;
  };
  return { navigate, cancel, notice: notice?.owner === owner ? notice : null };
}
