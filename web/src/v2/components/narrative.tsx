import { Children, isValidElement, memo, useCallback, useContext, useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from "react";
import { replaceEqualDeep } from "@tanstack/react-query";
import ReactMarkdown, { defaultUrlTransform, type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import { Check, Copy, LoaderCircle, Split, Pencil, Quote, ChevronRight } from "lucide-react";
import { remarkCjkAutolinks } from "../../components/remark-cjk-autolinks";
import type { APIClient } from "../../api/client";
import type { ThreadSavedMessageView } from "../../api/types";
import type { NarrativeEntry } from "../projection/narrative";
import { groupNarrativeTasks, isFinalTaskReply, taskDurationLabel, type NarrativeTaskGroup } from "../projection/narrative-task";
import { useLocale, type LocaleText } from "../../lib/locale";
import { ReplyMemory } from "../reply-memory";
import { V2ImagePreview } from "./image-input";
import { V2FileAttachments } from "./file-input";
import { V2ActivityGroup } from "./activity-detail";
import { rehypeStreamReveal } from "./stream-reveal";
import { V2TurnChanges } from "./turn-changes";
import { V2PeerMessageCard } from "./thread-peer-messages";
import { ChatLinkErrors, ChatResourceContext, ResourceImage, ResourceLink, type OpenFile } from "./resource-link";
import { remarkResourceLinks } from "./remark-resource-links";
import { parseProjectFileLink } from "../../lib/chat-resources";
export { parseProjectFileLink, type FileLinkTarget } from "../../lib/chat-resources";

function extractTextFromNode(node: React.ReactNode): string {
  if (typeof node === "string") return node;
  if (typeof node === "number") return String(node);
  if (!node) return "";
  if (Array.isArray(node)) return node.map(extractTextFromNode).join("");
  if (isValidElement<{ children?: React.ReactNode }>(node)) return extractTextFromNode(node.props.children);
  return "";
}

function MarkdownCodeBlock({ children, preview, ...props }: React.HTMLAttributes<HTMLPreElement> & { preview: boolean }) {
  const { t } = useLocale();
  const [copied, setCopied] = useState<"idle" | "success" | "error">("idle");
  const codeText = useMemo(() => extractTextFromNode(children), [children]);
  const codeElement = Children.toArray(children).find((child) =>
    isValidElement<{ className?: string }>(child) && child.type === "code");
  const language = isValidElement<{ className?: string }>(codeElement)
    ? codeElement.props.className?.match(/(?:^|\s)language-(\S+)/u)?.[1] : undefined;
  const [highlighter, setHighlighter] = useState<typeof import("./syntax-highlight").highlightCode>();
  useEffect(() => {
    if (!language || language === "text" || language === "plaintext") return;
    let active = true;
    void import("./syntax-highlight").then((module) => { if (active) setHighlighter(() => module.highlightCode); })
      .catch(() => { /* The original selectable code stays available if the optional chunk cannot load. */ });
    return () => { active = false; };
  }, [language]);
  const highlighted = useMemo(() => language && highlighter?.(codeText, language.toLowerCase()), [codeText, language, highlighter]);
  const previewLabel = copied === "success" ? t("已复制可见代码", "Visible code copied") : t("复制可见代码", "Copy visible code");
  const label = copied === "error" ? t("复制失败", "Copy failed") : preview ? previewLabel
    : copied === "success" ? t("已复制代码", "Code copied") : t("复制代码", "Copy code");

  const handleCopy = async () => {
    try {
      if (navigator?.clipboard?.writeText) {
        await navigator.clipboard.writeText(codeText);
        setCopied("success");
      } else {
        setCopied("error");
      }
    } catch {
      setCopied("error");
    }
    setTimeout(() => setCopied("idle"), 2000);
  };

  return <div className="v2-markdown-code-block">
    <div className="v2-markdown-code-header">
      {language && <span className="v2-markdown-code-lang">{language === "text" || language === "plaintext" ? t("文本", "Text") : language}</span>}
      <button
        aria-label={label}
        className={`v2-copy-code-button${copied === "success" ? " is-copied" : copied === "error" ? " is-error" : ""}`}
        onClick={handleCopy}
        type="button"
      >
        {copied === "success" ? <Check size={13} aria-hidden="true" /> : <Copy size={13} aria-hidden="true" />}
        <span>{preview || copied === "error" ? label : copied === "success" ? t("已复制", "Copied") : t("复制", "Copy")}</span>
      </button>
    </div>
    <pre {...props}>{highlighted === undefined ? children : <code className={`language-${language} hljs`} dangerouslySetInnerHTML={{ __html: highlighted }} />}</pre>
  </div>;
}

type BranchReply = (sourceEventID: string, operationKey: string) => Promise<void>;

const messageTimeFormats = Object.fromEntries((["zh-CN", "en-US"] as const).map((locale) => [locale, {
  short: new Intl.DateTimeFormat(locale, { hour: "2-digit", minute: "2-digit", hourCycle: "h23" }),
  full: new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "long" }),
}]));

function MessageTime({ createdAt, completionUnconfirmed = false }: { createdAt: string; completionUnconfirmed?: boolean }) {
  const { locale, t } = useLocale();
  if (!createdAt) return null;
  const date = new Date(createdAt);
  if (!Number.isFinite(date.getTime())) return null;
  const formats = messageTimeFormats[locale];
  const full = formats.full.format(date);
  const status = completionUnconfirmed ? t("已回复", "Replied") + " · " : "";
  const description = completionUnconfirmed ? t("任务完成未确认", "Task completion unconfirmed") + " · " : "";
  return <time className="v2-message-time" dateTime={date.toISOString()} title={description + full}
    aria-label={description + t("消息时间：", "Message time: ") + full}>{status}{formats.short.format(date)}</time>;
}

async function savedMessageText(client: APIClient, threadID: string, messageID: string, signal: AbortSignal, t: LocaleText) {
  if (signal.aborted) throw new DOMException("Aborted", "AbortError");
  const saved = await client.get<ThreadSavedMessageView>(
    `/threads/${encodeURIComponent(threadID)}/messages/${encodeURIComponent(messageID)}`, {}, signal);
  if (saved.message_id !== messageID || typeof saved.content !== "string") {
    throw new Error(t("完整消息身份不匹配，请重新读取。", "The saved message identity did not match. Reload and try again."));
  }
  return saved.content;
}

async function fullReplyText(client: APIClient, threadID: string, replies: NarrativeTaskGroup["footerReplies"],
  signal: AbortSignal, t: LocaleText) {
  const paragraphs: string[] = [];
  const seen = new Set<string>();
  for (const reply of replies) {
    let text = "";
    let normalized = "";
    let offset = 0;
    for (const part of reply.previewParts ?? []) {
      const preceding = reply.text.slice(offset, part.start);
      text += preceding;
      normalized += preceding;
      offset = part.end;
      if (seen.has(part.messageID)) continue;
      seen.add(part.messageID);
      const body = await savedMessageText(client, threadID, part.messageID, signal, t);
      // Match narrative/export duplicate detection, but retain the original
      // whitespace when two equal previews turn out to have different endings.
      const trimmed = body.trim();
      if (normalized === trimmed) continue;
      const separator = normalized ? "\n\n" : "";
      text += separator + body;
      normalized += separator + trimmed;
    }
    paragraphs.push(text + reply.text.slice(offset));
  }
  return paragraphs.join("\n\n");
}

function AssistantMessageActions({ text, createdAt, branchSourceID, onBranch, user = false, onCompose, loadText, completionUnconfirmed }: {
  text: string;
  createdAt: string;
  branchSourceID?: string;
  onBranch?: BranchReply;
  user?: boolean;
  onCompose?: (text: string) => void;
  loadText?: (signal: AbortSignal) => Promise<string>;
  completionUnconfirmed?: boolean;
}) {
  const { t } = useLocale();
  const [copied, setCopied] = useState<"idle" | "success" | "error">("idle");
  const [branching, setBranching] = useState(false);
  const [branchError, setBranchError] = useState("");
  const [loading, setLoading] = useState(false);
  const pending = useRef<AbortController | null>(null);
  useLayoutEffect(() => () => pending.current?.abort(), []);
  const read = loadText && (() => {
    pending.current = new AbortController();
    return loadText(pending.current.signal);
  });
  const branchIntent = useRef<{ sourceEventID: string; key: string } | null>(null);
  const handleCopy = async () => {
    if (loading) return;
    setLoading(true); setBranchError("");
    try {
      if (navigator?.clipboard?.writeText) {
        const fullText = read ? await read() : text;
        if (pending.current?.signal.aborted) return;
        await navigator.clipboard.writeText(fullText);
        setCopied("success");
      } else {
        setCopied("error");
      }
    } catch (error) {
      setCopied("error");
      if (loadText) setBranchError(error instanceof Error ? error.message : t("无法读取完整消息，请重试。", "Could not read the full message. Try again."));
    } finally {
      setLoading(false);
    }
    setTimeout(() => setCopied("idle"), 2000);
  };
  const compose = async (quote: boolean, selected?: string) => {
    if (!onCompose || loading) return;
    setLoading(true); setBranchError("");
    try {
      const content = selected ?? (read ? await read() : text);
      if (!pending.current?.signal.aborted) onCompose(quote ? content.split("\n").map((line) => `> ${line}`).join("\n") + "\n\n" : content);
    } catch (error) {
      setBranchError(error instanceof Error ? error.message : t("无法读取完整消息，请重试。", "Could not read the full message. Try again."));
    } finally { setLoading(false); }
  };
  const handleBranch = async () => {
    if (!onBranch || !branchSourceID || branching) return;
    if (branchIntent.current?.sourceEventID !== branchSourceID) {
      branchIntent.current = { sourceEventID: branchSourceID, key: `thread-branch-${crypto.randomUUID()}` };
    }
    setBranching(true);
    setBranchError("");
    try {
      await onBranch(branchSourceID, branchIntent.current.key);
      branchIntent.current = null;
    } catch (error) {
      setBranchError(error instanceof Error ? error.message : t("无法创建新聊天，请重试。", "Could not create a new chat. Try again."));
    } finally {
      setBranching(false);
    }
  };
  const copyLabel = copied === "success" ? user ? t("已复制消息", "Message copied") : t("已复制回复", "Response copied")
    : copied === "error" ? t("复制失败", "Copy failed") : user ? t("复制消息", "Copy message") : t("复制回复", "Copy response");
  const branchLabel = branching ? t("正在创建新聊天…", "Creating new chat…") : t("分支到新聊天", "Branch into new chat");

  return <><div aria-label={user ? t("消息操作", "Message actions") : t("回复操作", "Response actions")}
    className={`v2-assistant-actions${user ? " v2-user-actions" : ""}`} role="group">
    <button
      aria-label={copyLabel}
      className={`v2-assistant-action-btn${copied === "success" ? " is-copied" : copied === "error" ? " is-error" : ""}`}
      onClick={handleCopy}
      disabled={!text || loading}
      type="button"
    >
      {copied === "success" ? <Check size={16} aria-hidden="true" /> : <Copy size={16} aria-hidden="true" />}
      <span className="v2-assistant-action-tooltip" aria-hidden="true">{copyLabel}</span>
    </button>
    {user && onCompose && <button className="v2-assistant-action-btn" type="button" disabled={!text || loading}
      aria-label={t("回填文字到输入框", "Reuse text in composer")} onClick={() => void compose(false)}>
      <Pencil size={16} aria-hidden="true" /><span className="v2-assistant-action-tooltip" aria-hidden="true">{t("回填文字到输入框", "Reuse text in composer")}</span>
    </button>}
    {onCompose && <button className="v2-assistant-action-btn" type="button" disabled={!text || loading}
      aria-label={t("引用消息", "Quote message")} onMouseDown={(event) => event.preventDefault()}
      onClick={(event) => {
        const selection = window.getSelection();
        const row = event.currentTarget.closest("li");
        const quote = selection && !selection.isCollapsed && selection.anchorNode && selection.focusNode &&
          row?.contains(selection.anchorNode) && row.contains(selection.focusNode) ? selection.toString() : undefined;
        void compose(true, quote);
      }}><Quote size={16} aria-hidden="true" /><span className="v2-assistant-action-tooltip" aria-hidden="true">{t("引用选中文字或整条消息", "Quote selected text or the whole message")}</span></button>}
    <button aria-label={branchLabel} aria-busy={branching || undefined}
      className="v2-assistant-action-btn" disabled={!branchSourceID || !onBranch || branching}
      onClick={() => void handleBranch()} type="button">
      {branching ? <LoaderCircle size={16} className="spin" aria-hidden="true" /> : <Split size={16} aria-hidden="true" />}
      <span className="v2-assistant-action-tooltip" aria-hidden="true">{branchLabel}</span>
    </button>
    <MessageTime createdAt={createdAt} completionUnconfirmed={completionUnconfirmed} />
  </div>{branchError && <p className="v2-assistant-action-error" role="alert">{branchError}</p>}</>;
}

interface NarrativeRowProps {
  client: APIClient;
  entry: NarrativeEntry;
  threadID: string;
  presentation?: "process" | "final";
  hidden?: boolean;
  onBranch?: BranchReply;
  onCompose?: (text: string) => void;
  onOpenThread?: (id: string) => void;
  onOpenFile?: OpenFile;
}

const StreamRevealSpan: Components["span"] = ({ node, children, ...props }) =>
  <span key={String(node?.properties.dataStreamStart ?? "")} {...props}>{children}</span>;

const MessageParagraph: Components["p"] = ({ node: _node, children, ...props }) =>
  <p {...props} dir="auto" data-han-text={/\p{Script=Han}/u.test(extractTextFromNode(children)) || undefined}>{children}</p>;

function MessageMarkdown({ entry, onOpenFile }: {
  entry: Extract<NarrativeEntry, { kind: "user" | "assistant" }>;
  onOpenFile: NarrativeRowProps["onOpenFile"];
}) {
  const live = entry.kind === "assistant" && entry.provisional;
  const preview = entry.kind === "assistant" && Boolean(entry.previewParts?.length);
  const [reveal, setReveal] = useState({ text: entry.text, live, start: undefined as number | undefined });
  if (reveal.text !== entry.text || reveal.live !== live) {
    // Only an append to an already visible live message animates. Opening a
    // thread, correcting text and replacing it with durable output stay immediate.
    setReveal({ text: entry.text, live, start: live && reveal.live &&
      entry.text.length > reveal.text.length && entry.text.startsWith(reveal.text)
      ? reveal.text.length : undefined });
  }
  const runID = "runId" in entry ? entry.runId : undefined;
  const components = useMemo<Components>(() => ({
    p: MessageParagraph,
    a: ({ href, children }) => <ResourceLink href={href} runID={runID} onOpenFile={onOpenFile}>{children}</ResourceLink>,
    img: ({ src, alt }) => <ResourceImage src={typeof src === "string" ? src : undefined} alt={alt} runID={runID} onOpenFile={onOpenFile} />,
    pre: ({ node: _node, children, ...props }) => <MarkdownCodeBlock {...props} preview={preview}>{children}</MarkdownCodeBlock>,
    span: StreamRevealSpan,
  }), [onOpenFile, runID, preview]);
  return <ReactMarkdown
    remarkPlugins={[remarkGfm, remarkCjkAutolinks, remarkResourceLinks]}
    rehypePlugins={reveal.start === undefined ? [] : [[rehypeStreamReveal, { start: reveal.start }]]}
    urlTransform={(url) => (parseProjectFileLink(url) ? url : defaultUrlTransform(url))}
    components={components}
  >{entry.text}</ReactMarkdown>;
}

function ReplyPreview({ client, threadID, entry, onOpenFile }: Pick<NarrativeRowProps, "client" | "threadID" | "onOpenFile"> & {
  entry: Extract<NarrativeEntry, { kind: "assistant" }>;
}) {
  const { t } = useLocale();
  const memory = useContext(ReplyMemory);
  const key = JSON.stringify([threadID, entry.id, entry.runId, entry.messageIDs, entry.previewParts]) + entry.text;
  const source = { client, memory, key };
  const initial = () => ({ ...source, text: memory?.read(key) });
  const [state, setState] = useState<typeof source & { text?: string; busy?: boolean; error?: boolean }>(initial);
  if (state.client !== client || state.memory !== memory || state.key !== key) setState(initial());
  const pending = useRef<AbortController | null>(null);
  useLayoutEffect(() => () => pending.current?.abort(), [client, memory, key]);
  const expand = async () => {
    const controller = new AbortController();
    pending.current = controller;
    setState({ ...source, busy: true });
    try {
      const text = await fullReplyText(client, threadID, [entry], controller.signal, t);
      if (controller.signal.aborted) return;
      memory?.remember(key, text);
      setState({ ...source, text });
    } catch {
      if (!controller.signal.aborted) setState({ ...source, error: true });
    }
  };
  if (state.text !== undefined) return <MessageMarkdown entry={{ ...entry, text: state.text, previewParts: undefined }} onOpenFile={onOpenFile} />;
  return <>
    <p className="v2-notice" role={state.error ? "alert" : "status"}>
      {state.error ? t("读取失败，仍显示预览。", "Could not load the full reply. Showing the preview.")
        : t("当前显示预览，内容可能不完整。", "This preview may be incomplete.")}
      <button type="button" disabled={state.busy} onClick={() => void expand()}>
        {state.busy ? t("正在读取…", "Loading…") : t("查看完整回复", "View full reply")}
      </button>
    </p>
    <MessageMarkdown entry={entry} onOpenFile={onOpenFile} />
  </>;
}

// Keep the stop event for navigation and the live region. A visible search
// summary already shows the same outcome, including partial completion.
function searchShowsStop(entry: NarrativeEntry, previous?: NarrativeEntry | NarrativeTaskGroup): boolean {
  return entry.kind === "notice" && entry.tone === "neutral" && !!entry.stoppedRunID &&
    previous?.kind === "activity" && previous.runId === entry.stoppedRunID &&
    previous.items.every((item) => item.webSearch && !item.provisional && !item.summary &&
      (item.status === "completed" || item.status === "cancelled")) &&
    previous.items.some((item) => item.status === "cancelled");
}

const NarrativeRow = memo(function NarrativeRow({ client, entry, threadID, onOpenFile, onBranch, onOpenThread, onCompose, presentation, hidden }: NarrativeRowProps) {
  const { t } = useLocale();
  if (entry.kind === "files") return <li className="v2-presented-files" data-conv-entry-key={entry.id} tabIndex={-1}>
    {entry.files.length > 0 && <ul className="v2-delivery-list" aria-label={t("交付文件", "Deliverables")}>
      {entry.files.map((path) => <li key={path}>
        <ResourceLink filePath={path} runID={entry.runId} onOpenFile={onOpenFile} />
      </li>)}
    </ul>}
    <V2ImagePreview client={client} images={entry.images ?? []} />
    <V2FileAttachments client={client} attachments={entry.attachments ?? []} />
  </li>;
  if (entry.kind === "peer") return <li className="v2-peer-turn" data-conv-entry-key={entry.id} tabIndex={-1}><V2PeerMessageCard message={entry.message}
    threadID={threadID} onOpenThread={onOpenThread} /></li>;
  if (entry.kind === "user" && entry.status === "cancelled" && entry.promotedToMessageID) return <li className="v2-user-turn" data-conv-entry-key={entry.id} data-message-ids={entry.id} tabIndex={-1}>
    <details className="v2-promoted-message-history">
      <summary title={entry.text}>{t("排队消息已转为引导", "Queued message sent as guidance")}</summary>
      <div className="v2-promoted-message-content">{entry.text}<V2ImagePreview client={client} images={entry.images ?? []} />
        <V2FileAttachments client={client} attachments={entry.attachments ?? []} /></div>
    </details></li>;
  if (entry.kind === "user") return <li className="v2-user-turn" data-conv-entry-key={entry.id} data-message-ids={entry.id} tabIndex={-1}>
    <div className="v2-user-bubble"><div className="v2-user-markdown"><MessageMarkdown entry={entry} onOpenFile={onOpenFile} /></div><V2ImagePreview client={client} images={entry.images ?? []} />
      <V2FileAttachments client={client} attachments={entry.attachments ?? []} />{entry.status === "cancelled" &&
      <small className="v2-message-status">{t("已取消，不会继续处理", "Cancelled; will not be processed")}</small>}
      {entry.deliveryMode === "steer" && entry.status !== "cancelled" && entry.status !== "pending" &&
        <small className="v2-message-status">{t("已加入当前任务", "Added to current task")}</small>}
    </div>
    {!entry.provisional && entry.status !== "pending" && <AssistantMessageActions key={threadID} user text={entry.text} createdAt={entry.createdAt}
      branchSourceID={entry.branchSourceID} onBranch={onBranch} onCompose={onCompose}
      loadText={(signal) => savedMessageText(client, threadID, entry.id, signal, t)} />}</li>;
  if (entry.kind === "assistant") return <li aria-live={entry.provisional ? "polite" : undefined}
    data-conv-entry-key={entry.id} data-message-ids={(entry.messageIDs ?? [entry.id]).join(" ")} tabIndex={-1}
    hidden={hidden} className={`v2-assistant-turn${entry.provisional ? " is-provisional" : ""}${presentation === "process" ? " is-task-progress" : ""}`}>
    {entry.previewParts?.length ? <ReplyPreview key={JSON.stringify([threadID, entry.messageIDs])}
      client={client} threadID={threadID} entry={entry} onOpenFile={onOpenFile} />
      : <MessageMarkdown entry={entry} onOpenFile={onOpenFile} />}
  </li>;
  if (entry.kind === "activity") return <li hidden={hidden} className="v2-activity-turn" data-conv-entry-key={entry.id} tabIndex={-1}>
    <V2ActivityGroup client={client} entry={entry} threadID={threadID} /></li>;
  return <li hidden={hidden} className={`v2-notice tone-${entry.tone}`} data-conv-entry-key={entry.id} tabIndex={-1}>{entry.text}</li>;
}, (previous, next) => previous.client === next.client && previous.threadID === next.threadID &&
  previous.onOpenFile === next.onOpenFile &&
  previous.onBranch === next.onBranch &&
  previous.onCompose === next.onCompose &&
  previous.onOpenThread === next.onOpenThread && previous.presentation === next.presentation && previous.hidden === next.hidden &&
  // Live updates reuse durable entries by reference. A durable refresh can
  // rebuild a group: compare its complete public projection before skipping it.
  replaceEqualDeep(previous.entry, next.entry) === previous.entry);

const NarrativeTaskRow = memo(function NarrativeTaskRow({ client, group, threadID, locatedMessageID, ...actions }: {
  client: APIClient; group: NarrativeTaskGroup; threadID: string; locatedMessageID?: string;
} & Omit<NarrativeRowProps, "client" | "entry" | "threadID" | "presentation" | "hidden">) {
  const { t } = useLocale();
  const contentID = useId();
  const terminal = group.task.state !== "running";
  const finalReply = group.task.state === "completed"
    ? group.entries.find((entry) => isFinalTaskReply(entry, group.task)) : undefined;
  const hasProcess = group.entries.some((entry) => (entry.kind === "assistant" && entry !== finalReply) || entry.kind === "activity");
  const target = locatedMessageID ? group.entries.find((entry) => entry.kind === "user" ? entry.id === locatedMessageID
    : entry.kind === "assistant" && (entry.messageIDs ?? [entry.id]).includes(locatedMessageID)) : undefined;
  const targetInProcess = target?.kind === "assistant" && target !== finalReply;
  const [expansion, setExpansion] = useState({ state: group.task.state, finishedAt: group.task.finishedAt,
    location: undefined as string | undefined, found: false, open: undefined as boolean | undefined });
  const cycleChanged = expansion.state !== group.task.state || expansion.finishedAt !== group.task.finishedAt;
  const locationChanged = expansion.location !== locatedMessageID;
  const found = Boolean(target);
  let expanded = expansion.open;
  if (cycleChanged || locationChanged || expansion.found !== found) {
    // Reveal a newly located message once, including after its history loads.
    // A later manual toggle wins; an old location cannot pin a future ending open.
    expanded = targetInProcess && (locationChanged || found && !expansion.found)
      ? true : cycleChanged ? undefined : expansion.open;
    setExpansion({ state: group.task.state, finishedAt: group.task.finishedAt,
      location: locatedMessageID, found, open: expanded });
  }
  const open = expanded ?? !(group.task.state === "completed" && group.hasFinalReply);
  const duration = terminal ? taskDurationLabel(group.task, t) : undefined;
  const completionUnconfirmed = group.task.state === "completed" && group.task.completionUnconfirmed === true;
  const processTitle = (completionUnconfirmed ? t("已回复", "Replied") + " · " : "") + (duration ?? t("查看过程", "View work"));
  const completionDetail = completionUnconfirmed ? t("任务完成未确认", "Task completion unconfirmed") : undefined;
  const firstProcess = group.entries.findIndex((entry) => entry.kind !== "user");
  const inputs = firstProcess < 0 ? group.entries : group.entries.slice(0, firstProcess);
  // Move only recorded file deliveries. Attachments and intermediate work stay in context.
  const work: NarrativeEntry[] = [];
  const deliveries: Extract<NarrativeEntry, { kind: "files" }>[] = [];
  for (let i = firstProcess; i >= 0 && i < group.entries.length; i++) {
    const entry = group.entries[i];
    if (entry === finalReply) continue;
    if (group.task.state === "completed" && entry.kind === "files" && entry.runId === group.task.runId &&
      entry.files.length && !entry.attachments?.length && !entry.images?.length) {
      deliveries.push(entry);
    } else work.push(entry);
  }
  const replies = terminal ? group.footerReplies : [];
  const footerReply = group.task.state === "completed" ? replies.find((entry) => isFinalTaskReply(entry, group.task)) : undefined;
  const lastSavedReply = replies.findLast((entry) => !entry.provisional);
  const contributors = footerReply ? [footerReply] : replies;
  const footerText = footerReply ? footerReply.text : contributors.map((entry) => entry.text).join("\n\n");
  const showActions = terminal && Boolean(footerReply || !group.task.finalMessageID);
  const changeSource = terminal && group.lastSegment && typeof client.threadChanges === "function"
    ? group.task.changeSourceEventID : undefined;
  return <li className="v2-task-turn" data-conv-entry-key={`task:${group.id}`} data-task-id={group.task.id} data-task-state={group.task.state} tabIndex={-1}>
    {inputs.length > 0 && <ol className="v2-task-inputs">{inputs.map((entry) =>
      <NarrativeRow client={client} entry={entry} key={entry.id} threadID={threadID} {...actions} />)}</ol>}
    {terminal && hasProcess && <div className="v2-task-process-heading">
      <button aria-expanded={open} aria-controls={contentID} title={completionDetail}
        aria-label={completionDetail ? processTitle + " · " + completionDetail : undefined}
        onClick={() => setExpansion((current) => ({ ...current, open: !open }))} type="button">
        {processTitle}<ChevronRight aria-hidden="true" size={14} />
      </button>
    </div>}
    <ol className="v2-task-entries" id={contentID}>{work.map((entry, index) => {
      // Inputs, external messages and failure/recovery notices stay visible.
      const process = entry.kind === "assistant" || entry.kind === "activity";
      return <NarrativeRow client={client} entry={entry} key={entry.id} threadID={threadID} {...actions}
        presentation={process ? "process" : undefined}
        hidden={process ? terminal && !open : (!terminal || open) && searchShowsStop(entry, work[index - 1])} />;
    })}</ol>
    {finalReply && <ol className="v2-task-final"><NarrativeRow client={client} entry={finalReply}
      threadID={threadID} presentation="final" {...actions} /></ol>}
    {(deliveries.length > 0 || changeSource) &&
      <V2TurnChanges client={client} threadID={threadID} runID={group.task.runId} sourceEventID={changeSource}
        deliveries={deliveries} onOpenFile={group.task.state === "completed" ? actions.onOpenFile : undefined} />}
    {terminal && group.lastSegment && (showActions && footerText ? <AssistantMessageActions key={threadID} text={footerText}
      loadText={contributors.some((entry) => entry.previewParts?.length)
        ? (signal) => fullReplyText(client, threadID, contributors, signal, t) : undefined}
      createdAt={group.task.finishedAt ?? lastSavedReply?.createdAt ?? ""}
      branchSourceID={footerReply ? footerReply.branchSourceID : lastSavedReply?.branchSourceID}
      onBranch={actions.onBranch} onCompose={actions.onCompose} completionUnconfirmed={completionUnconfirmed && !hasProcess} />
      : <div className="v2-assistant-actions"><MessageTime createdAt={group.task.finishedAt ?? ""} completionUnconfirmed={completionUnconfirmed && !hasProcess} /></div>)}
  </li>;
}, (previous, next) => previous.client === next.client && previous.threadID === next.threadID &&
  previous.locatedMessageID === next.locatedMessageID && previous.onOpenFile === next.onOpenFile &&
  previous.onBranch === next.onBranch && previous.onCompose === next.onCompose && previous.onOpenThread === next.onOpenThread &&
  replaceEqualDeep(previous.group, next.group) === previous.group);

export const V2Narrative = memo(function V2Narrative({ client, entries, threadID, workspaceID = "", onOpenFile, onBranch, onOpenThread, onCompose, locatedMessageID }: {
  client: APIClient;
  entries: NarrativeEntry[];
  threadID: string;
  workspaceID?: string;
  locatedMessageID?: string;
  onBranch?: BranchReply;
  onCompose?: (text: string) => void;
  onOpenThread?: (id: string) => void;
  onOpenFile?: OpenFile;
}) {
  // Opening a dock changes the navigation callback. Keep Markdown's link
  // components mounted so the dialog can return focus to the original link.
  const opener = useRef(onOpenFile);
  useLayoutEffect(() => { opener.current = onOpenFile; }, [onOpenFile]);
  const open = useCallback<OpenFile>((target) => opener.current?.(target), []);
  const resources = useMemo(() => ({ workspaceID }), [workspaceID]);
  const groups = useMemo(() => groupNarrativeTasks(entries), [entries]);
  return <ChatResourceContext.Provider value={resources}><ChatLinkErrors /><ol className="v2-narrative v2-conv-entries">{groups.map((entry, index) =>
    entry.kind === "task" ? <NarrativeTaskRow client={client} group={entry} key={`task:${entry.id}`} threadID={threadID}
      locatedMessageID={locatedMessageID} onOpenFile={onOpenFile && open} onBranch={onBranch} onOpenThread={onOpenThread} onCompose={onCompose} />
      : <NarrativeRow client={client} entry={entry} key={entry.id} threadID={threadID} onOpenFile={onOpenFile && open} onBranch={onBranch}
        hidden={searchShowsStop(entry, groups[index - 1])} onOpenThread={onOpenThread} onCompose={onCompose} />)}</ol></ChatResourceContext.Provider>;
});
