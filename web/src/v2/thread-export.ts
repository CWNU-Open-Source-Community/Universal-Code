import type { APIClient } from "../api/client";
import type { ThreadSavedMessageView, ThreadTranscriptItemView } from "../api/types";
import { throwIfAborted } from "../lib/abort";
import type { LocaleText } from "../lib/locale";
import { projectThreadNarrative, type NarrativeEntry } from "./projection/narrative";

export type ExportMessage = Extract<NarrativeEntry, { kind: "user" | "assistant" }>;
export type ThreadExportFormat = "markdown" | "text";

function isSavedMessage(item: ThreadTranscriptItemView): boolean {
  return item.activity_type === "message" && (item.source === "operator" && item.kind === "operator_input" ||
    item.source === "model" && item.kind === "model_update");
}

// Read independently of the visible transcript window: older pages and full
// saved bodies must all succeed before the caller receives anything to save.
export async function readThreadExport(client: Pick<APIClient, "get" | "getPage">, threadID: string,
  signal: AbortSignal, t: LocaleText): Promise<ExportMessage[]> {
  const path = `/threads/${encodeURIComponent(threadID)}`;
  const items = new Map<string, ThreadTranscriptItemView>();
  const cursors = new Set<string>();
  let cursor = "";
  do {
    throwIfAborted(signal);
    if (cursors.has(cursor)) throw new Error(t("聊天历史分页重复，请重新导出。", "Conversation history repeated a page. Try exporting again."));
    cursors.add(cursor);
    const page = await client.getPage<ThreadTranscriptItemView>(`${path}/transcript`, { limit: 100 }, cursor, signal);
    throwIfAborted(signal);
    if (page.page.truncated) throw new Error(t("聊天历史未完整读取，请重新导出。", "Conversation history could not be read in full. Try exporting again."));
    for (const item of page.items) {
      if (item.durable && !item.provisional && !items.has(item.id)) items.set(item.id, item);
    }
    cursor = page.page.next_cursor ?? "";
  } while (cursor);

  const ordered = [...items.values()].sort((left, right) => left.run_ordinal - right.run_ordinal ||
    left.sequence - right.sequence || (left.position ?? 0) - (right.position ?? 0));
  // Use the conversation's existing visibility rules for synthetic inputs and
  // internal model updates, then resolve every contributing original message.
  const visible = new Set(projectThreadNarrative(ordered, undefined, t, isSavedMessage).flatMap((entry) =>
    entry.kind === "user" ? [entry.id] : entry.kind === "assistant" ? entry.messageIDs ?? [entry.id] : []));
  const messages = ordered.filter((item) => visible.has(item.id));
  const savedBodies = new Map<string, string>();
  for (let offset = 0; offset < messages.length; offset += 4) {
    throwIfAborted(signal);
    await Promise.all(messages.slice(offset, offset + 4).map(async (item) => {
      const saved = await client.get<ThreadSavedMessageView>(`${path}/messages/${encodeURIComponent(item.id)}`, {}, signal);
      throwIfAborted(signal);
      if (saved.message_id !== item.id || typeof saved.content !== "string") {
        throw new Error(t("完整消息身份不匹配，请重新导出。", "A saved message did not match the conversation. Try exporting again."));
      }
      savedBodies.set(item.id, saved.content);
    }));
  }
  throwIfAborted(signal);
  const savedText = (id: string) => {
    const text = savedBodies.get(id);
    if (text === undefined) throw new Error(t("完整消息身份不匹配，请重新导出。", "A saved message did not match the conversation. Try exporting again."));
    return text;
  };
  // Keep visibility, grouping and duplicate-ending decisions in the shared
  // projection. Its display text is trimmed, so reconstruct only the export
  // from contributing saved bodies with the same paragraph separator.
  // Keep visible non-message rows as grouping boundaries without fetching
  // their bodies or serializing them into the export.
  const complete = ordered.map((item) => savedBodies.has(item.id) ? { ...item, detail: savedText(item.id) } : item);
  return projectThreadNarrative(complete, undefined, t, (item) => savedBodies.has(item.id)).filter((entry): entry is ExportMessage =>
    entry.kind === "user" || entry.kind === "assistant").map((entry) => ({ ...entry,
      text: entry.kind === "user" ? savedText(entry.id)
        : (entry.textMessageIDs ?? [entry.id]).map(savedText).join("\n\n"),
    }));
}

export function formatThreadExport(title: string, messages: ExportMessage[], format: ThreadExportFormat, t: LocaleText): string {
  const heading = title.replace(/[\r\n]+/gu, " ").trim() || t("对话", "Conversation");
  const sections = messages.map((message) => {
    const role = message.kind === "user" ? t("用户", "User") : t("助手", "Assistant");
    const status = message.kind === "user" && message.status === "cancelled" ? t("（已撤回）", " (withdrawn)")
      : message.kind === "user" && message.status === "pending" ? t("（待处理）", " (pending)") : "";
    const attachments = message.kind === "user" ? [
      ...(message.images ?? []).map((image) => image.name || t("图片", "Image")),
      ...(message.attachments ?? []).map((file) => file.name),
    ] : [];
    const files = attachments.length ? `\n\n${t("附件：", "Attachments: ")}${attachments.join(", ")}` : "";
    return `${format === "markdown" ? "## " : ""}${role}${status}\n\n${message.text}${files}`;
  });
  return `${format === "markdown" ? "# " : ""}${heading}\n\n${sections.join("\n\n---\n\n")}\n`;
}

function* exportTitleSegments(value: string): Generator<string> {
  if (typeof Intl === "undefined" || !("Segmenter" in Intl)) {
    yield* value;
    return;
  }
  for (const segment of new Intl.Segmenter(undefined, { granularity: "grapheme" }).segment(value)) {
    yield segment.segment;
  }
}

// Limit both user-perceived characters and UTF-8 bytes. A single grapheme can
// contain many code points, and common filesystems limit each filename to 255
// bytes. Keep graphemes whole where Intl.Segmenter is available; otherwise
// truncate at code-point boundaries.
function truncateExportTitle(value: string, maxGraphemes: number, maxBytes: number): string {
  const encoder = new TextEncoder();
  let name = "";
  let count = 0;
  let bytes = 0;
  for (const segment of exportTitleSegments(value)) {
    const segmentBytes = encoder.encode(segment).length;
    if (count >= maxGraphemes || bytes + segmentBytes > maxBytes) break;
    name += segment;
    count += 1;
    bytes += segmentBytes;
  }
  return name;
}

export function threadExportFilename(title: string, format: ThreadExportFormat): string {
  const prefix = "conversation-";
  const extension = format === "markdown" ? ".md" : ".txt";
  const clean = title.replace(/[\\/:*?"<>|\u0000-\u001f]/gu, "_").trim().replace(/[. ]+$/u, "");
  const name = truncateExportTitle(clean, 100, 255 - prefix.length - extension.length).replace(/[. ]+$/u, "");
  return `${prefix}${name || "export"}${extension}`;
}
