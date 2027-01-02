import { memo, useEffect, useMemo, useRef, useState, type FormEvent, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient, type UseQueryResult } from "@tanstack/react-query";
import { ArrowLeft, File, Folder, FolderOpen, Paperclip, Pencil, RefreshCw, Search, ShieldCheck, X } from "lucide-react";
import type { APIClient } from "../api/client";
import type { WorkspaceExplorerView, WorkspaceSearchView } from "../api/types";
import { formatBytes, formatWorkspacePathLabel } from "../lib/format";
import { languageForPath, maxHighlightLength } from "../lib/file-language";
import { useLocale } from "../lib/locale";
import { EmptyState, ErrorState, LoadingState, StatusBadge } from "./common";
import { WorkspaceFileQuote, type WorkspaceQuoteResult } from "./workspace-file-quote";
import { FileProposalEditor } from "./file-proposal-editor";
import { useFileEditLeave } from "./file-edit-drafts";
import { SafeMarkdown } from "./safe-markdown";
import { staticPreviewFormat, type FileViewRequest } from "../v2/application-preview-request";
import type { WorkspacePathChange } from "../v2/workspace-tabs";
import { StaticPreview } from "../v2/components/static-preview";
import { SegmentedControl } from "./segmented-control";
import { revealSourceLine } from "./workspace-source-position";
import "./workspace-explorer.css";

type ExplorerLocation = {
  path: string;
  line?: number;
  term: string;
  view: FileViewRequest["view"] | "auto";
  hit?: { digest: string; searchedAt: number };
};

export function WorkspaceExplorer({ client, workspaceID, runID = "", runDetails, initialPath = ".", initialLine, active = true, previewDelivery, fileView, onSelectReference, onPathChange, onQuote, onReturnToDraft }: {
  client: APIClient;
  workspaceID: string;
  runID?: string;
  runDetails?: ReactNode;
  initialPath?: string;
  initialLine?: number;
  active?: boolean;
  previewDelivery?: string;
  fileView?: FileViewRequest;
  onSelectReference?: (file: WorkspaceExplorerView) => void;
  onPathChange?: WorkspacePathChange;
  onQuote?: (content: string) => WorkspaceQuoteResult;
  onReturnToDraft?: () => void;
}) {
  const { t } = useLocale();
  const leave = useFileEditLeave();
  const queries = useQueryClient();
  const requestedView = fileView && !initialLine && fileView.runID === runID && fileView.path === initialPath ? fileView : undefined;
  const [location, setLocation] = useState<ExplorerLocation>({
    path: initialPath, line: initialLine, term: "", view: requestedView?.view ?? "auto",
  });
  const lastView = useRef(requestedView);
  const { path, line: highlightLine } = location;
  const format = onSelectReference ? undefined : staticPreviewFormat(path);
  const highlightedLineRef = useRef<HTMLDivElement>(null);
  const pendingLineScroll = useRef(false);
  const explorerRef = useRef<HTMLElement>(null);
  const [searchInput, setSearchInput] = useState("");
  const [submittedSearch, setSubmittedSearch] = useState<{ workspaceID: string; runID: string; text: string } | null>(null);
  // Scope the submitted term before the query observer renders. Clearing it in
  // an effect alone would briefly start the previous search in the new workspace.
  const searchQuery = submittedSearch?.workspaceID === workspaceID && submittedSearch.runID === runID ? submittedSearch.text : "";
  const operationKeys = useRef(new Map<string, string>());
  const reportedNavigation = useRef<{ workspaceID: string; runID: string; path?: string }>({ workspaceID, runID });
  useEffect(() => {
    const reported = reportedNavigation.current;
    if (reported.workspaceID === workspaceID && reported.runID === runID &&
      reported.path === initialPath && initialLine === undefined) {
      reported.path = undefined;
      return;
    }
    // An external navigation ends the previous explorer's acknowledgments.
    reportedNavigation.current = { workspaceID, runID };
    setLocation({ path: initialPath, line: initialLine, term: "", view: requestedView?.view ?? "auto" });
    setSearchInput("");
    setSubmittedSearch(null);
    operationKeys.current.clear();
    proposalSource.reset();
  }, [workspaceID, runID, initialPath, initialLine]);
  useEffect(() => {
    // A second click on an already-open file changes only the view. Preserve
    // its search, scroll and edit state across unrelated conversation updates.
    if (requestedView && lastView.current !== requestedView) {
      setLocation((current) => current.path === requestedView.path ? { ...current, view: requestedView.view } : current);
    }
    lastView.current = requestedView;
  }, [requestedView]);
  const exploreKey = (target: string) => {
    const key = ["workspace", workspaceID, "explore", target];
    return !onSelectReference && staticPreviewFormat(target) ? [...key, "static"] : key;
  };
  const queryKey = exploreKey(path);
  const query = useQuery({
    queryKey,
    queryFn: ({ signal }) => format ? client.workspaceExplore(workspaceID, path, signal, "static")
      : client.workspaceExplore(workspaceID, path, signal),
    enabled: Boolean(workspaceID && (active || !format)),
    // Recheck the bounded reader on activation, before executing cached content.
    ...(format && { staleTime: 0, refetchOnWindowFocus: false }),
  });
  // Hide a stale hit during its refresh, but keep the reader mounted for
  // routine checks when returning to a larger static preview.
  const refreshingHit = Boolean(location.hit && query.isFetching &&
    query.data?.provenance.content_sha256 !== location.hit.digest && queries.getQueryState(queryKey)?.isInvalidated);
  useEffect(() => {
    // Only a new location or file snapshot requests positioning. Returning
    // to a tab after a manual scroll must leave the reader where it was.
    pendingLineScroll.current = location.line !== undefined;
  }, [location, query.data]);
  useEffect(() => {
    const target = highlightedLineRef.current;
    if (!active || refreshingHit || !pendingLineScroll.current || !target) return;
    pendingLineScroll.current = false;
    revealSourceLine(target, location.term);
  }, [active, location, query.data, refreshingHit]);
  const search = useQuery({
    queryKey: ["workspace", workspaceID, "search", searchQuery],
    queryFn: ({ signal }) => client.workspaceSearch(workspaceID, searchQuery, signal),
    enabled: Boolean(workspaceID && searchQuery),
  });
  const attachment = useMutation({
    mutationFn: ({ sourceRef, contentSHA256 }: {
      sourceRef: string;
      contentSHA256: string;
    }) => client.attachEvidence(runID, {
      version: "session_evidence_attachment.v1",
      source_kind: "workspace_file",
      source_ref: sourceRef,
      content_sha256: contentSHA256,
    }, evidenceOperationKey(operationKeys.current, sourceRef, contentSHA256)),
  });
  const proposalSource = useMutation({
    mutationFn: (sourcePath: string) => client.issueFileEditProposalSource(runID, sourcePath),
  });
  const [requestedDelivery, setRequestedDelivery] = useState(previewDelivery);
  const refreshPending = Boolean(previewDelivery && previewDelivery !== requestedDelivery);
  useEffect(() => {
    // An in-flight read may predate the delivery. Keep the latest ID pending
    // until it can start a separate read, without running the older response.
    if (!refreshPending || !active || !format || proposalSource.data || query.fetchStatus !== "idle") return;
    setRequestedDelivery(previewDelivery);
    void query.refetch();
  }, [previewDelivery, refreshPending, active, format, proposalSource.data, query.fetchStatus, query.refetch]);
  const parent = useMemo(() => parentPath(path), [path]);
  const source = query.data?.kind === "file" ? query.data.content : undefined;
  const lines = useMemo(() => source?.split("\n") ?? [], [source]);
  const searchedAt = search.dataUpdatedAt;
  const navigate = (nextPath: string, nextLine?: number, digest?: string) => leave(() => {
    proposalSource.reset();
    if (nextPath !== path) operationKeys.current.clear();
    const hit = digest ? { digest, searchedAt } : undefined;
    if (hit) {
      // A fresh search can point into a different version of an open or
      // cached file. Revalidate on selection, never just for showing results.
      const target = { queryKey: exploreKey(nextPath), exact: true };
      const cached = queries.getQueryState<WorkspaceExplorerView>(target.queryKey);
      // A larger static preview can legitimately differ from the search
      // snapshot. Share one read per scan even if their digests stay unequal.
      const repeated = nextPath === path && location.hit?.digest === hit.digest && location.hit.searchedAt === searchedAt;
      const stale = cached?.data?.provenance.content_sha256 !== hit.digest || cached?.fetchStatus !== "idle";
      const retry = cached?.status === "error" && cached.fetchStatus === "idle";
      if (cached && ((!repeated && stale) || retry)) {
        if (cached.fetchStatus !== "idle") void queries.cancelQueries(target);
        void queries.invalidateQueries(target);
      }
    }
    // Keep the clicked result's term even if the input changes during the read.
    setLocation({ path: nextPath, line: nextLine, term: nextLine ? searchQuery : "", hit, view: "auto" });
    if (!onPathChange) return;
    const reported = reportedNavigation.current;
    const change = onPathChange(nextPath);
    // Mark the path actually published, not the latest click. Several writes
    // may still be waiting when the user has already selected a later hit.
    if (change) change.whenPublished((path) => { reported.path = path; });
    else reported.path = nextPath !== initialPath || initialLine !== undefined ? nextPath : undefined;
  });

  const submitSearch = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const normalized = searchInput.trim();
    if (normalized && normalized === searchInput && normalized.length <= 128) {
      if (normalized === searchQuery && search.isError) {
        void search.refetch();
      } else {
        setSubmittedSearch({ workspaceID, runID, text: normalized });
      }
    }
  };

  const attach = (sourceRef: string, contentSHA256: string) => {
    attachment.mutate({ sourceRef, contentSHA256 });
  };

  // Search belongs to the workspace, not the file currently being read. Keep
  // its controls mounted across reads so another hit remains keyboard-accessible
  // even when the first file is slow or no longer exists.
  const searchResults = (allowAttachments: boolean) => searchQuery && <WorkspaceSearchResults key="workspace-search-results"
    client={client} runID={allowAttachments ? runID : ""} pending={attachment.isPending} query={search} onAttach={attach}
    onClear={() => setSubmittedSearch(null)} onOpen={navigate} />;

  if (!workspaceID) return <section className="workspace-explorer">
    {runDetails}
    <EmptyState>{t("未绑定项目。", "No project is bound.")}</EmptyState>
  </section>;
  if (active && format && query.isPaused && !proposalSource.data) return <section className="workspace-explorer">
    {runDetails}
    {searchResults(false)}
    <p role="status">{t("预览已暂停。恢复连接后将重新读取文件。", "Preview paused. The file will be read again when the connection returns.")}</p>
    <button className="compact-command" onClick={() => navigate(parent)} type="button">{t("返回上级目录", "Return to parent")}</button>
  </section>;
  if (query.isLoading || (refreshingHit && !proposalSource.data)) return <section className="workspace-explorer">
    {runDetails}
    {searchResults(false)}
    <LoadingState label={t("正在加载工作区文件", "Loading Workspace files")} />
  </section>;
  if (query.isError || !query.data) return <section className="workspace-explorer">
    {runDetails}
    {searchResults(false)}
    <div className="explorer-error">
      <h4><span role="alert">{t("无法读取工作区文件", "Unable to read Workspace files")}</span></h4>
      <div className="explorer-error-actions">
        <button className="compact-command" disabled={query.isFetching}
          onClick={() => void query.refetch()} type="button">{t("重试文件读取", "Retry file read")}</button>
        <button className="compact-command" disabled={path === "." || query.isFetching}
          onClick={() => navigate(parent)} type="button">{t("返回上级目录", "Return to parent")}</button>
      </div>
      <details className="explorer-error-details">
        <summary>{t("错误详情", "Error details")}</summary>
        <ErrorState error={query.error} />
      </details>
    </div>
  </section>;
  const snapshot = query.data;
  const pathLabel = formatWorkspacePathLabel(snapshot.path);
  const editing = proposalSource.data?.path === snapshot.path;
  const LocationIcon = snapshot.kind === "directory" ? FolderOpen : File;
  // Evidence and proposals still read the ordinary 64 KiB snapshot, whose digest
  // may differ from the expanded static preview.
  const canUseFileActions = !onSelectReference && runID && (!format || snapshot.total_bytes <= 64 * 1024);
  const canAttach = canUseFileActions && client.hasEvidenceAttachment;
  const canPropose = canUseFileActions && client.hasFileEditProposals &&
    !snapshot.truncated && snapshot.redaction_count === 0;

  const reading = snapshot.kind === "file" && !editing;
  const partial = snapshot.returned_bytes !== snapshot.total_bytes;
  const totalSize = t(`共 ${formatBytes(snapshot.total_bytes)}`, `${formatBytes(snapshot.total_bytes)} total`);
  const sourceInfo = <div className="explorer-source-info">
    {runDetails}
    <details className="explorer-provenance">
      <summary>{t("文件来源", "File origin")}</summary>
      <span>{snapshot.provenance.source_kind} / {t("文件来源记录", "File source record")}</span>
      <code>{snapshot.provenance.content_sha256.slice(0, 12)}</code>
      {reading && !partial && <span> · {totalSize}</span>}
    </details>
    {snapshot.redaction_count > 0 && <span>{t(`${snapshot.redaction_count} 项已脱敏`, `${snapshot.redaction_count} redacted`)}</span>}
  </div>;
  const searchForm = <form className="explorer-search" onSubmit={submitSearch} role="search">
    <input aria-label={t("搜索工作区证据", "Search Workspace evidence")} maxLength={128}
      onChange={(event) => setSearchInput(event.target.value)}
      placeholder={t("搜索文件", "Search files")} type="search" value={searchInput} />
    <button aria-label={t("搜索工作区", "Search Workspace")} className="icon-button"
      disabled={!searchInput.trim() || searchInput.trim() !== searchInput || search.isFetching}
      title={t("搜索", "Search")} type="submit"><Search aria-hidden="true" size={15} /></button>
  </form>;
  const toolbar = (
    <div className={`explorer-toolbar${reading ? " is-reading" : ""}`}>
      <div className="explorer-location">
        <button aria-label={t("打开上级目录", "Open parent directory")} className="icon-button"
          disabled={path === "." || query.isFetching} onClick={() => navigate(parent)}
          title={t("上级目录", "Parent directory")} type="button">
          <ArrowLeft aria-hidden="true" size={16} />
        </button>
        <LocationIcon aria-hidden="true" size={16} />
        <code title={pathLabel}>{pathLabel}</code>
        {snapshot.truncated && <StatusBadge status="truncated" />}
      </div>
      {reading && searchForm}
      {snapshot.kind === "file" && (onSelectReference || canAttach || (canPropose && !editing)) && <div className="explorer-toolbar-actions">
        {onSelectReference && <button className="compact-command"
          disabled={query.isFetching} onClick={() => onSelectReference(snapshot)} type="button">
          <Paperclip aria-hidden="true" size={14} />{t("引用此文件", "Reference this file")}
        </button>}
        {canAttach && <button className="compact-command" disabled={attachment.isPending}
          onClick={() => attach(snapshot.path, snapshot.provenance.content_sha256)} type="button">
          <Paperclip aria-hidden="true" size={14} />{t("附加证据", "Attach evidence")}
        </button>}
        {canPropose && !editing && <button className="compact-command" disabled={proposalSource.isPending}
          onClick={() => proposalSource.mutate(snapshot.path)} type="button">
          <Pencil aria-hidden="true" size={14} />{t("编辑提案", "Edit proposal")}
        </button>}
      </div>}
      {!reading && <>{sourceInfo}{searchForm}</>}
    </div>
  );

  return <section className="workspace-explorer" aria-label={t("工作区文件", "Workspace files")} ref={explorerRef}>
    {!editing && toolbar}
    {attachment.isError && <ErrorState error={attachment.error} />}
    {proposalSource.isError && <ErrorState error={proposalSource.error} />}
    {attachment.data && <div className="explorer-attachment-status" role="status">
      <ShieldCheck aria-hidden="true" size={14} />
      {t("证据已作为不具授权效力的上下文附加", "Evidence attached as non-authorizing context")}
      {attachment.data.replayed && <StatusBadge status="replayed" />}
    </div>}
    {searchResults(true)}
    {snapshot.kind === "directory" && snapshot.entries.length === 0 &&
      <EmptyState>{t("目录为空", "Directory is empty")}</EmptyState>}
    {snapshot.kind === "directory" && snapshot.entries.length > 0 &&
      <div className="explorer-list" role="list">
        {snapshot.entries.map((entry) => {
          const isFolder = entry.kind === "directory";
          const Icon = isFolder ? Folder : File;
          const detail = entry.kind === "file" ? formatBytes(entry.size_bytes)
            : isFolder ? t("文件夹", "Folder") : t("受限", "Blocked");
          return <div key={entry.path} role="listitem">
            <button disabled={!entry.readable || query.isFetching}
              onClick={() => navigate(entry.path)} type="button">
              <Icon aria-hidden="true" size={16} />
              <span>{formatWorkspacePathLabel(entry.name)}</span>
              <small>{detail}</small>
            </button>
          </div>;
        })}
      </div>}
    {proposalSource.data && editing ?
      <FileProposalEditor client={client} onClose={() => proposalSource.reset()}
        runID={runID} source={proposalSource.data} tools={toolbar} /> :
    snapshot.kind === "file" && (() => {
      const isMarkdown = /\.(md|markdown|mdown)$/iu.test(snapshot.path);
      const blocked = Boolean(format && (snapshot.truncated || partial || snapshot.redaction_count !== 0));
      const showPreview = !blocked && (format
        ? location.view === "preview" || (location.view === "auto" && !highlightLine)
        : isMarkdown && location.view === "preview");
      const lineOutOfRange = highlightLine !== undefined && (highlightLine < 1 || highlightLine > lines.length);
      const lineHighlighted = highlightLine !== undefined && highlightLine >= 1 && highlightLine <= lines.length;
      return <div className="explorer-file">
        <div className="explorer-file-summary">
          {(isMarkdown || format) && <SegmentedControl className="explorer-view-switch" role="group" aria-label={t("文件视图", "File view")}>
            <button aria-pressed={!showPreview} className="compact-command" type="button"
              onClick={() => setLocation((current) => ({ ...current, view: "source" }))}>{t("源码", "Source")}</button>
            <button aria-pressed={showPreview} className="compact-command" type="button" disabled={blocked}
              onClick={() => setLocation((current) => ({ ...current, view: "preview" }))}>{t("预览", "Preview")}</button>
            {format && <button type="button" className="compact-command" aria-label={t("重新加载文件", "Reload file")}
              disabled={query.isFetching} onClick={() => void query.refetch()}><RefreshCw aria-hidden="true" size={14} /></button>}
          </SegmentedControl>}
          {sourceInfo}
          {onQuote && <WorkspaceFileQuote key={JSON.stringify([workspaceID, runID, snapshot.path, snapshot.provenance.content_sha256])}
            rootRef={explorerRef} snapshot={snapshot} lineCount={lines.length} runID={runID} disabled={query.isFetching}
            onQuote={onQuote} onReturnToDraft={onReturnToDraft} />}
          {partial && <span>{t(`已显示 ${formatBytes(snapshot.returned_bytes)}`, `${formatBytes(snapshot.returned_bytes)} shown`)} · {totalSize}</span>}
        </div>
        {blocked && <div className="explorer-line-warning" role="status">
          {t("文件已截断或脱敏，仅显示源码。", "This file was truncated or redacted. Only the source is shown.")}
        </div>}
        {!showPreview && lineOutOfRange && <div className="explorer-line-warning" role="alert">
          {t(`定位到第 ${highlightLine} 行失败：超出当前显示范围（已显示 ${lines.length} 行${snapshot.truncated ? "，文件已截断" : ""}）`,
            `Failed to position line ${highlightLine}: out of loaded range (${lines.length} lines shown${snapshot.truncated ? ", truncated" : ""})`)}
        </div>}
        {!showPreview && lineHighlighted && <div className="explorer-line-notice" role="status">
          {t(`已定位到第 ${highlightLine} 行`, `Positioned at line ${highlightLine}`)}
        </div>}
        {showPreview && format ? active && !refreshPending && query.isSuccess && query.fetchStatus === "idle" && <StaticPreview
          key={JSON.stringify([workspaceID, runID, path, query.dataUpdatedAt])} format={format} path={path} content={snapshot.content} />
          : showPreview ? <section className="explorer-markdown-preview" aria-label={t("Markdown 预览", "Markdown preview")}>
          <SafeMarkdown>{snapshot.content}</SafeMarkdown>
        </section> : <SourceLines content={snapshot.content} lines={lines} path={snapshot.path}
          highlightLine={highlightLine} highlightedLineRef={highlightedLineRef} />}
      </div>;
    })()}
  </section>;
}

// Firefox caps a grid at 9,999 tracks. Keep a single sticky gutter per group
// and use absolute line numbers for highlighting, selection and quoting.
const sourceRowsPerGrid = 4096;

const SourceLines = memo(function SourceLines({ content, lines, path, highlightLine, highlightedLineRef }: {
  content: string;
  lines: string[];
  path: string;
  highlightLine?: number;
  highlightedLineRef: React.RefObject<HTMLDivElement | null>;
}) {
  const language = languageForPath(path);
  const reader = useRef<HTMLDivElement>(null);
  const [highlight, setHighlight] = useState<typeof import("./workspace-highlight").highlightSourceLines>();
  useEffect(() => {
    if (highlight || language === "plaintext" || language === "markdown" || content.length > maxHighlightLength) return;
    const controller = new AbortController();
    void import("./workspace-highlight").then(({ highlightSourceLines }) => {
      const root = reader.current;
      if (controller.signal.aborted || !root) return;
      // Do not replace the text nodes underneath an in-progress selection.
      const apply = () => {
        const selection = root.ownerDocument.getSelection();
        if (selection?.rangeCount && !selection.isCollapsed && selection.getRangeAt(0).intersectsNode(root)) return;
        setHighlight(() => highlightSourceLines);
      };
      root.ownerDocument.addEventListener("selectionchange", apply, { signal: controller.signal });
      apply();
    }).catch(() => { /* The original source remains readable without the optional chunk. */ });
    return () => controller.abort();
  }, [content, language, highlight]);
  const tokens = useMemo(() => highlight?.(content, language), [content, language, highlight]);
  const grouped = lines.length > sourceRowsPerGrid;
  const gutter = grouped ? { "--explorer-number-width": `${String(lines.length).length}ch` } as React.CSSProperties : undefined;
  const grids = [];
  for (let start = 0; start < lines.length; start += sourceRowsPerGrid) {
    const rows = grouped ? lines.slice(start, start + sourceRowsPerGrid) : lines;
    grids.push(<div className="explorer-source-grid" key={start} style={{ gridTemplateRows: `repeat(${rows.length}, auto)` }}>
      <div className="explorer-line-numbers" aria-hidden="true">
        {rows.map((_, offset) => {
          const lineNum = start + offset + 1;
          return <span className={`explorer-line-number${lineNum === highlightLine ? " is-highlighted" : ""}`}
            key={lineNum}>{lineNum}</span>;
        })}
      </div>
      {rows.map((lineContent, offset) => {
        const index = start + offset;
        const lineNum = index + 1;
        const isHighlight = lineNum === highlightLine;
        // Native copy skips empty spans, collapsing blank lines even within a single grid.
        const text = lineContent ? tokens?.[index] ?? lineContent : <br />;
        return <div className={`explorer-file-line${isHighlight ? " is-highlighted" : ""}`}
          key={lineNum} ref={isHighlight ? highlightedLineRef : undefined} data-line={lineNum}>
          <span className="explorer-line-content">{text}</span>
        </div>;
      })}
    </div>);
  }
  return <div className="explorer-file-lines" ref={reader}>
    <div className={`explorer-source-body${grouped ? " is-grouped" : ""}`} style={gutter}>{grids}</div>
  </div>;
});

function WorkspaceSearchResults({ client, runID, pending, query, onAttach, onClear, onOpen }: {
  client: APIClient;
  runID: string;
  pending: boolean;
  query: UseQueryResult<WorkspaceSearchView, Error>;
  onAttach: (path: string, digest: string) => void;
  onClear: () => void;
  onOpen: (path: string, line?: number, digest?: string) => void;
}) {
  const { t } = useLocale();
  if (query.isLoading) return <LoadingState label={t("正在搜索工作区", "Searching Workspace")} />;
  if (query.isError || !query.data) return <ErrorState error={query.error} />;
  const data = query.data;
  return <section className="explorer-search-results" aria-label={t("工作区搜索结果", "Workspace search results")}>
    <header><strong>{t(`${data.results.length} 个结果`, `${data.results.length} results`)}</strong>
      {data.truncated && <StatusBadge status="truncated" />}
      <button aria-label={t("关闭搜索结果", "Close search results")} className="icon-button" onClick={onClear}
        title={t("关闭搜索", "Close search")} type="button"><X aria-hidden="true" size={14} /></button>
    </header>
    {data.results.length === 0 && <EmptyState>{t("没有匹配的证据", "No matching evidence")}</EmptyState>}
    {data.results.map((result) => <div className="explorer-search-result" key={result.path}>
      <button className="search-result-open" onClick={() => onOpen(result.path, result.line > 0 ? result.line : undefined,
        result.provenance?.content_sha256)} type="button">
        <File aria-hidden="true" size={15} />
        <span><strong>{result.path}</strong>
          <small>{result.line > 0 ? t(`第 ${result.line} 行`, `line ${result.line}`) : result.match_kind}</small>
          {result.snippet && <code>{result.snippet}</code>}</span>
      </button>
      {client.hasEvidenceAttachment && runID &&
        <button aria-label={t(`将 ${result.path} 附加为证据`, `Attach ${result.path} as evidence`)} className="icon-button"
          disabled={pending} onClick={() => onAttach(result.path,
            result.provenance.content_sha256)} title={t("附加不具授权效力的证据", "Attach non-authorizing evidence")} type="button">
          <Paperclip aria-hidden="true" size={14} />
        </button>}
    </div>)}
  </section>;
}

function evidenceOperationKey(keys: Map<string, string>, path: string, digest: string): string {
  const identity = `${path}:${digest}`;
  const existing = keys.get(identity);
  if (existing) return existing;
  const key = `evidence-${crypto.randomUUID()}`;
  keys.set(identity, key);
  return key;
}

function parentPath(path: string): string {
  if (path === "." || !path.includes("/")) return ".";
  return path.slice(0, path.lastIndexOf("/")) || ".";
}
