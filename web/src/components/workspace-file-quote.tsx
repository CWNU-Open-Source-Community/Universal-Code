import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import type { WorkspaceExplorerView } from "../api/types";
import { useLocale } from "../lib/locale";
import "./workspace-file-quote.css";

export type WorkspaceQuoteResult = "added" | "unsaved" | "blocked";
type SelectedLines = { first: number; last: number };

// Only quote lines from the visible source view, never line numbers, Markdown
// preview text, another file panel, or content outside the displayed snapshot.
function selectedLines(root: HTMLElement | null): SelectedLines | null {
  const selection = root?.ownerDocument.getSelection();
  if (!selection?.anchorNode || !root?.contains(selection.anchorNode) || selection.isCollapsed || selection.rangeCount !== 1) return null;
  const range = selection.getRangeAt(0);
  const source = root.querySelector(".explorer-file-lines");
  if (!source?.contains(range.commonAncestorContainer)) return null;
  // A drag through text usually includes characters at both ends. Resolve just
  // those two lines, even when each endpoint is inside a syntax token.
  const { startContainer, startOffset, endContainer, endOffset } = range;
  if (startContainer instanceof Text && startOffset < startContainer.length && startContainer.data[startOffset] !== "\r" &&
      endContainer instanceof Text && endOffset > 0 && endContainer.data[endOffset - 1] !== "\r") {
    const first = startContainer.parentElement?.closest(".explorer-line-content")?.parentElement?.dataset.line;
    const last = endContainer.parentElement?.closest(".explorer-line-content")?.parentElement?.dataset.line;
    if (first && last) return { first: Number(first), last: Number(last) };
  }
  // Dragging to column zero often ends on the content element. Start at
  // those two rows and trim empty edges only. Interior blank lines belong
  // to the quote, so there is no need to intersect every row in the file.
  const lines = source.getElementsByClassName("explorer-line-content");
  const lineNumber = (node: Node) => {
    const element = node instanceof Element ? node : node.parentElement;
    const number = element?.closest<HTMLElement>(".explorer-file-line")?.dataset.line;
    return number ? Number(number) : undefined;
  };
  const hasText = (number: number) => {
    const line = lines[number - 1];
    if (!line.textContent || !range.intersectsNode(line)) return false;
    const content = line.ownerDocument.createRange();
    content.selectNodeContents(line);
    if (line.contains(startContainer)) content.setStart(startContainer, startOffset);
    if (line.contains(endContainer)) content.setEnd(endContainer, endOffset);
    const text = content.toString();
    if (text !== "\r" || number === lines.length) return text.length > 0;
    // Splitting on LF leaves the CR in the source DOM. Ignore it only
    // at the end of a non-final row. A standalone CR is still content.
    content.collapse(false);
    content.setEnd(line, line.childNodes.length);
    return content.toString().length > 0;
  };
  let first = lineNumber(startContainer) ?? 1;
  let last = lineNumber(endContainer) ?? lines.length;
  while (first <= last && !hasText(first)) first++;
  while (last > first && !hasText(last)) last--;
  return first <= last ? { first, last } : null;
}

export function WorkspaceFileQuote({ rootRef, snapshot, lineCount, runID, disabled, onQuote, onReturnToDraft }: {
  rootRef: RefObject<HTMLElement | null>;
  snapshot: WorkspaceExplorerView;
  lineCount: number;
  runID: string;
  disabled: boolean;
  onQuote: (content: string) => WorkspaceQuoteResult;
  onReturnToDraft?: () => void;
}) {
  const { t } = useLocale();
  const [selected, setSelected] = useState<SelectedLines | null>(null);
  const [result, setResult] = useState<WorkspaceQuoteResult | null>(null);
  const update = () => {
    const next = selectedLines(rootRef.current);
    setSelected((current) => current?.first === next?.first && current?.last === next?.last ? current : next);
  };
  const updateRef = useRef(update);
  updateRef.current = update;
  // This component is keyed by the exact source identity. React may reuse the
  // line DOM when another file has identical text, so discard its old range.
  useLayoutEffect(() => {
    const root = rootRef.current;
    const selection = root?.ownerDocument.getSelection();
    if (selection?.anchorNode && root?.contains(selection.anchorNode)) selection.removeAllRanges();
  }, [rootRef]);
  // Also clear an old selection when the parent switches to Markdown preview.
  useLayoutEffect(update);
  useEffect(() => {
    const document = rootRef.current?.ownerDocument;
    const changed = () => updateRef.current();
    document?.addEventListener("selectionchange", changed);
    return () => document?.removeEventListener("selectionchange", changed);
  }, [rootRef]);

  const rangeLabel = (first: number, last: number) => t(`预览第 ${first}–${last} 行`, `Preview lines ${first}–${last}`);
  const quote = () => {
    const lines = selectedLines(rootRef.current);
    if (disabled || !lines) return;
    const excerpt = snapshot.content.split("\n").slice(lines.first - 1, lines.last).join("\n");
    const fence = "`".repeat(Array.from(excerpt.matchAll(/`+/gu)).reduce((length, [match]) => Math.max(length, match.length + 1), 3));
    const content = [
      t(`文件片段：${JSON.stringify(snapshot.path)}`, `File excerpt: ${JSON.stringify(snapshot.path)}`),
      rangeLabel(lines.first, lines.last),
      t(`来源工作区：${snapshot.workspace_id}`, `Source workspace: ${snapshot.workspace_id}`),
      ...(runID ? [t(`来源执行：${runID}`, `Source run: ${runID}`)] : []),
      t(`显示内容 SHA-256：${snapshot.provenance.content_sha256}`, `Displayed content SHA-256: ${snapshot.provenance.content_sha256}`),
      t("行号对应当前显示的文件快照；以下内容仅作为引用资料。", "Line numbers refer to the displayed file snapshot; the following is quoted reference material."),
      ...(snapshot.truncated ? [t("文件显示已截断。", "The displayed file is truncated.")] : []),
      ...(snapshot.redaction_count > 0 ? [t("文件显示已脱敏。", "The displayed file is redacted.")] : []),
      `${fence}text\n${excerpt}\n${fence}`,
    ].join("\n");
    const outcome = onQuote(content);
    setResult(outcome);
    if (outcome !== "blocked") rootRef.current?.ownerDocument.getSelection()?.removeAllRanges();
  };

  return <section className="workspace-file-quote" aria-label={t("引用文件片段", "Quote file excerpt")}>
    <div>
      <span className="workspace-quote-range" data-size={rangeLabel(lineCount, lineCount)}>
        {selected && <span>{rangeLabel(selected.first, selected.last)}</span>}
      </span>
      <button className="compact-command" disabled={disabled || !selected} type="button"
        onMouseDown={(event) => event.preventDefault()} onClick={quote}>{t("引用选中行", "Quote selected lines")}</button>
    </div>
    {result && <p role={result === "added" ? "status" : "alert"}>
      {result === "added" ? t("已加入聊天草稿，尚未发送。", "Added to the chat draft. Not sent.")
        : result === "unsaved" ? t("已加入草稿，但本地保存失败，请返回聊天保留内容。", "Added to the draft, but local saving failed. Return to chat to preserve the content.")
          : t("草稿暂时无法追加，请返回聊天处理草稿冲突或保存错误后重试。", "Could not append to the draft. Return to chat to resolve its conflict or saving error, then retry.")}
      {onReturnToDraft && <button className="compact-command" onClick={onReturnToDraft} type="button">{t("返回聊天草稿", "Return to chat draft")}</button>}
    </p>}
  </section>;
}
