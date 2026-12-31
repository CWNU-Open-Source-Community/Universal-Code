import { useEffect, useId, useImperativeHandle, useRef, useState, type Ref } from "react";
import { useQuery } from "@tanstack/react-query";
import { File, Folder, X } from "lucide-react";
import type { APIClient } from "../../api/client";
import type { WorkspaceExplorerView } from "../../api/types";
import { isWorkspaceEditStagingName, validWorkspaceEntryName } from "../../api/client/validation";
import { useLocale } from "../../lib/locale";
import type { FilePathMention } from "./file-path-mention";
import "./file-path-suggestions.css";

export interface FilePathTarget extends FilePathMention { original: string }
export interface FilePathSuggestionsHandle { keyDown(event: KeyboardEvent): boolean }

export function FilePathSuggestions({ client, workspaceID, target, listID, inputRef, onActive, onClose, onSelect }: {
  client: APIClient; workspaceID: string; target: FilePathTarget; listID: string;
  inputRef: Ref<FilePathSuggestionsHandle>; onActive: (id: string | undefined) => void; onClose: () => void;
  onSelect: (target: FilePathTarget, path: string, file?: WorkspaceExplorerView) => void;
}) {
  const { t } = useLocale();
  const [selectedPath, setSelectedPath] = useState<string>();
  const [settled, setSettled] = useState("");
  const [error, setError] = useState("");
  const [readingPath, setReadingPath] = useState<string>();
  const reading = readingPath !== undefined;
  const request = useRef<{ path: string; controller: AbortController } | null>(null);
  const pendingKey = useRef<{ target: FilePathTarget; visible?: string; confirmation: number } | null>(null);
  const pickerID = useId();
  const [confirmation, setConfirmation] = useState(0);
  // A confirmation must not join an older in-flight listing or exact lookup.
  const revision = confirmation ? [pickerID, confirmation] : [];
  const options = { staleTime: 0, retry: false, ...(confirmation ? { gcTime: 0 } : {}) };
  const active = useRef<HTMLButtonElement>(null);
  const current = useRef(target);
  current.current = target;
  // Never reuse a recent negative listing as proof on reopening the picker.
  const directory = useQuery<WorkspaceExplorerView>({ ...options,
    queryKey: ["workspace", workspaceID, "directory", target.parent, ...revision],
    placeholderData: (previous) => previous?.workspace_id === workspaceID && previous.path === target.parent ? previous : undefined,
    queryFn: ({ signal }) => client.workspaceExplore(workspaceID, target.parent, signal, "directory") });
  const listed = directory.data?.kind === "directory" ? directory.data.entries.filter((entry) =>
    entry.readable && entry.name.toLocaleLowerCase().startsWith(target.prefix.toLocaleLowerCase())) : [];
  const name = target.prefix;
  const listedExact = directory.data?.entries.find((entry) => entry.name === name);
  const stagingName = isWorkspaceEditStagingName(name);
  const canMatchExactly = validWorkspaceEntryName(name) && name !== "." && name !== "..";
  const probe = canMatchExactly && !stagingName && !directory.isPlaceholderData &&
    directory.data?.kind === "directory" && directory.data.truncated && !listedExact;
  const token = probe ? JSON.stringify([workspaceID, target.parent, name]) : "";
  useEffect(() => {
    if (!token) return;
    const timer = setTimeout(() => setSettled(token), 180);
    return () => clearTimeout(timer);
  }, [token]);
  const exact = useQuery({ ...options, queryKey: ["workspace", workspaceID, "directory-entry", target.parent, name, ...revision],
    enabled: !!token && token === settled,
    queryFn: ({ signal }) => client.workspaceExplore(workspaceID, target.parent, signal, "directory", name) });
  // Resolve the requested spelling before filtering out non-attachable entries.
  // An unavailable exact entry is not a negative lookup for a prefix.
  const probedExact = probe ? exact.data?.entries.find((entry) => entry.name === name) : undefined;
  const exactEntry = listedExact ?? probedExact;
  const additional = probedExact?.readable ? probedExact : undefined;
  // Append so a keyboard selection already made in the displayed page doesn't move.
  const entries = additional ? [...listed, additional] : listed;
  // Query data survives a refresh. A cached negative lookup does not settle an
  // implicit keyboard choice before its debounce, or while either lookup runs.
  const looking = probe && (token !== settled || exact.isFetching);
  const waiting = directory.isFetching || looking;
  const manualOnly = stagingName || directory.isError || directory.fetchStatus === "paused" ||
    (probe && (exact.isError || exact.fetchStatus === "paused")) ||
    (exactEntry ? !exactEntry.readable : probe && !!exact.data?.truncated);
  const defaultIndex = manualOnly || waiting ? -1 : exactEntry ? entries.indexOf(exactEntry) : 0;
  // An explicitly highlighted row may move or vanish on refresh.
  const activePath = readingPath ?? selectedPath;
  const index = activePath === undefined ? Math.min(defaultIndex, entries.length - 1)
    : entries.findIndex((entry) => entry.path === activePath);
  const chooseExplicitly = () => setError(t("无法核实完整名称或该项不可选；请点击或用方向键选择其他条目。",
    "The exact name is unverified or unavailable. Click an entry or select it with the arrow keys."));
  const cancelRead = () => {
    request.current?.controller.abort();
    request.current = null;
  };
  useEffect(() => {
    setSelectedPath(undefined); setError(""); setReadingPath(undefined);
    return () => { pendingKey.current = null; cancelRead(); };
  }, [target, client, workspaceID]);
  useEffect(() => { onActive(index >= 0 ? `${listID}-${index}` : undefined); }, [listID, index, entries.length, onActive]);
  useEffect(() => { active.current?.scrollIntoView?.({ block: "nearest" }); }, [index, target, entries.length]);
  const highlight = (path: string) => {
    // Moving away cancels the old choice before Enter, even if the read
    // resolves between the two keystrokes.
    if (request.current && request.current.path !== path) {
      cancelRead();
      setReadingPath(undefined);
    }
    setSelectedPath(path);
  };
  const select = async (entry: typeof entries[number]) => {
    pendingKey.current = null;
    if (request.current?.path === entry.path) return;
    cancelRead();
    if (entry.kind === "directory") { setReadingPath(undefined); onSelect(target, entry.path); return; }
    const controller = new AbortController();
    request.current = { path: entry.path, controller };
    setReadingPath(entry.path); setError("");
    let attaching = false;
    try {
      const file = await client.workspaceExplore(workspaceID, entry.path, controller.signal);
      if (controller.signal.aborted || current.current !== target) return;
      if (file.kind !== "file") throw new Error(t("文件已变化，请重新选择。", "The file changed. Choose it again."));
      attaching = true;
      onSelect(target, entry.path, file);
    } catch (reason) {
      if (!controller.signal.aborted && current.current === target) setError(attaching && reason instanceof Error ? reason.message :
        t("文件读取失败，输入已保留。请重新选择文件。", "Unable to read the file. Your input is kept. Choose the file again."));
    } finally {
      if (request.current?.controller === controller) {
        request.current = null;
        setReadingPath(undefined);
      }
    }
  };
  useEffect(() => {
    const pending = pendingKey.current;
    if (!pending || pending.confirmation !== confirmation || waiting || directory.isPending) return;
    pendingKey.current = null;
    if (pending.target !== target || directory.isError) return;
    if (manualOnly) { chooseExplicitly(); return; }
    // Falling back is valid only for a prefix candidate the user actually saw,
    // and only after a complete, successful check ruled out an exact spelling.
    const complete = !canMatchExactly || !directory.data?.truncated || (probe && !!exact.data && !exact.data.truncated);
    const fallback = complete && entries.find((entry) => entry.path === pending.visible);
    const choice = exactEntry?.readable ? exactEntry : fallback;
    if (choice) void select(choice);
    else if (pending.visible) chooseExplicitly();
  });
  useImperativeHandle(inputRef, () => ({ keyDown: (event) => {
    if (event.isComposing || event.keyCode === 229 || event.ctrlKey || event.metaKey || event.altKey || event.shiftKey) return false;
    if (!["ArrowUp", "ArrowDown", "Enter", "Tab", "Escape"].includes(event.key)) return false;
    // Editing the prefix in a mounted picker does not refresh the parent listing.
    // Recheck before any implicit choice, retaining only the visible fallback.
    if ((event.key === "Tab" || event.key === "Enter") && selectedPath === undefined && !stagingName &&
      (directory.isPending || waiting || (!manualOnly && entries.length))) {
      if (!reading && !pendingKey.current) {
        const visible = exactEntry?.readable ? exactEntry.path : entries[0]?.path;
        pendingKey.current = { target, visible, confirmation: confirmation + 1 };
        setError("");
        setConfirmation(confirmation + 1);
      }
      event.preventDefault(); event.stopPropagation(); return true;
    }
    pendingKey.current = null;
    const unavailable = selectedPath === undefined ? manualOnly : index < 0;
    if ((event.key === "Tab" || event.key === "Enter") && unavailable && entries.length) {
      event.preventDefault(); event.stopPropagation();
      chooseExplicitly();
      return true;
    }
    if (event.key === "Tab" && !entries.length) { onClose(); return false; }
    event.preventDefault(); event.stopPropagation();
    if (event.key === "Escape") onClose();
    else if (event.key === "ArrowUp" && entries.length) highlight(entries[index < 0 ? entries.length - 1 : Math.max(0, index - 1)].path);
    else if (event.key === "ArrowDown" && entries.length) highlight(entries[Math.min(entries.length - 1, index + 1)].path);
    else if (entries[index]) void select(entries[index]);
    return true;
  } }));

  return <div className="v2-file-path-suggestions">
    <div className="v2-file-path-heading"><span>{t("项目路径", "Project paths")} · <code>{target.parent}</code></span>
      <button type="button" aria-label={t("关闭路径补全", "Close path suggestions")} onClick={onClose}>
        <X aria-hidden="true" size={14} /></button></div>
    <div id={listID} role="listbox" aria-label={t("项目路径候选", "Project path suggestions")} aria-busy={directory.isFetching || looking || reading}
      aria-keyshortcuts="ArrowDown ArrowUp Enter Tab Escape">
      {entries.map((entry, item) => {
        const Icon = entry.kind === "directory" ? Folder : File;
        return <button type="button" role="option" tabIndex={-1} id={`${listID}-${item}`} key={entry.path}
          ref={index === item ? active : undefined}
          aria-selected={index === item} aria-disabled={readingPath === entry.path} title={entry.path}
          onPointerDown={(event) => event.preventDefault()} onMouseDown={(event) => event.preventDefault()}
          onClick={() => { setSelectedPath(entry.path); void select(entry); }}>
          <Icon aria-hidden="true" size={15} /><span>{entry.name}{entry.kind === "directory" ? "/" : ""}</span>
          {index === item && !reading && <kbd aria-hidden="true">Tab</kbd>}
        </button>;
      })}
    </div>
    {error ? <p role="alert">{error}</p> : directory.isError ?
      <p role="alert">{t("无法列出此目录，输入已保留。", "Unable to list this directory. Your input is kept.")}</p> :
      reading ? <p role="status">{t("正在读取文件…", "Reading file…")}</p> :
        looking ? <p role="status">{t("正在核对完整名称…", "Checking the exact name…")}</p> :
        directory.isPending ? <p role="status">{t("正在列出目录…", "Listing directory…")}</p> :
          !entries.length ? <p role="status">{exactEntry && !exactEntry.readable
            ? t("此名称不可选。", "This name is not selectable.") : !directory.data?.truncated
            ? t("当前目录没有匹配项。", "No matches in this directory.")
            : exact.isError || exact.data?.truncated || !probe
              ? t("未能在有限的目录列表内核实此名称。", "This name could not be verified within the bounded directory listing.")
              : t("已显示的条目未匹配，也未找到该完整名称。", "No displayed entry matches, and the exact name was not found.")}</p> : null}
    {directory.data?.truncated && <p>{t("仅列出部分目录条目；可输入完整名称以核对扫描范围内的条目。", "Only part of this directory is listed. Type a full name to check within the scan limit.")}</p>}
  </div>;
}
