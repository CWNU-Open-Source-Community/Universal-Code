import { useEffect, useState, type ReactNode } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import Editor from "@monaco-editor/react";
import { Check, FileDiff, LoaderCircle, Pencil, RefreshCw, X } from "lucide-react";
import type { APIClient } from "../api/client";
import type { FileEditProposalSourceView } from "../api/types";
import { useLocale } from "../lib/locale";
import { useUniversalCodeTheme } from "../lib/appearance";
import { languageForPath } from "../lib/file-language";
import { ErrorState } from "./common";
import { type FileEditReceipt, useFileEditDraft, useFileEditLeave, useFileEditLeaveEntry } from "./file-edit-drafts";
import { FileProposalDiff } from "./file-proposal-diff";
import { SegmentedControl } from "./segmented-control";
import "./file-proposal.css";

export function FileProposalEditor({ client, runID, source, onClose, tools }: {
  client: APIClient;
  runID: string;
  source: FileEditProposalSourceView;
  onClose: () => void;
  tools?: ReactNode;
}) {
  return <FileProposalSession key={JSON.stringify([source.workspace_id, runID, source.path, source.content_sha256])}
    client={client} runID={runID} source={source} onClose={onClose} tools={tools} />;
}

function FileProposalSession({ client, runID, source, onClose, tools }: Parameters<typeof FileProposalEditor>[0]) {
  const { t } = useLocale();
  const queryClient = useQueryClient();
  const [activeSource, setActiveSource] = useState(source);
  const recovery = useFileEditDraft(runID, activeSource);
  const leave = useFileEditLeave();
  const [expired, setExpired] = useState(Date.parse(source.expires_at) <= Date.now());
  const [mode, setMode] = useState<"edit" | "diff">("edit");
  const [versionError, setVersionError] = useState("");
  const [editorState, setEditorState] = useState<"loading" | "ready" | "failed">("loading");
  useEffect(() => {
    let active = true;
    void import("../lib/monaco-local").then(({ configureLocalMonaco }) => {
      configureLocalMonaco();
      if (active) setEditorState("ready");
    }).catch(() => {
      if (active) setEditorState("failed");
    });
    return () => { active = false; };
  }, []);
  useEffect(() => {
    setActiveSource(source);
  }, [source]);
  useEffect(() => {
    const remaining = Date.parse(activeSource.expires_at) - Date.now();
    setExpired(remaining <= 0);
    if (remaining <= 0) return;
    const timer = window.setTimeout(() => setExpired(true),
      Math.min(remaining, 2_147_483_647));
    return () => window.clearTimeout(timer);
  }, [activeSource.expires_at]);
  const [receipt, setReceipt] = useState<FileEditReceipt>();
  const mutation = useMutation({
    mutationFn: async (submission: ReturnType<typeof recovery.captureSubmission>) => {
      const proposal = await client.createFileEditProposal(runID, {
        version: "file_edit_proposal.v1",
        source_handle: activeSource.source_handle,
        proposed_text: submission.text,
      });
      return { ...submission, id: proposal.edit.id };
    },
    onSuccess: (saved) => {
      setReceipt(saved);
      recovery.submitted(saved.ref);
      void queryClient.invalidateQueries({ queryKey: ["run", runID, "file-edits"] });
      void queryClient.invalidateQueries({ queryKey: ["run", runID, "file-edit-change-set"] });
      void queryClient.invalidateQueries({ queryKey: ["run", runID, "approvals"] });
    },
  });
  const resetSubmission = () => { mutation.reset(); setReceipt(undefined); };
  const draft = recovery.draft?.text ?? receipt?.text ?? activeSource.content;
  const proposalCreated = receipt && (!recovery.draft ||
    recovery.ref?.branchID === receipt.ref?.branchID && recovery.ref?.seq === receipt.ref?.seq);
  const refresh = useMutation({
    mutationFn: () => client.reissueFileEditProposalSource(runID, activeSource.path,
      activeSource.content_sha256),
    onSuccess: (renewed) => {
      setActiveSource(renewed);
      resetSubmission();
    },
  });
  const bytes = new TextEncoder().encode(draft).length;
  // A source refresh replaces the handle and resets the previous submission result.
  const invalid = refresh.isPending || editorState !== "ready" || bytes > 256 * 1024 ||
    draft === activeSource.content || expired || recovery.changedBase || recovery.conflict;
  const language = languageForPath(activeSource.path);
  const theme = useUniversalCodeTheme();
  const monacoTheme = theme === "dark" || theme === "glass" ? "vs-dark" : "vs";
  useFileEditLeaveEntry({ draftID: recovery.draftID, path: activeSource.path, dirty: Boolean(recovery.draft),
    busy: mutation.isPending, canSave: !invalid,
    save: () => mutation.mutateAsync(recovery.captureSubmission(draft)),
    updateReceipt: (saved) => { mutation.reset(); setReceipt(saved); },
    keep: recovery.keep,
    discard: () => { recovery.discard(); resetSubmission(); },
  });

  return <section className="file-proposal-editor" aria-label={t(`编辑 ${activeSource.path} 的提案`, `Edit proposal for ${activeSource.path}`)}>
    <header className="file-proposal-header">
      <div className="file-proposal-tools">
        <SegmentedControl className="file-proposal-modes" role="group" aria-label={t("编辑器模式", "Editor mode")}>
          <button aria-pressed={mode === "edit"} onClick={() => setMode("edit")} type="button">
            <Pencil aria-hidden="true" size={14} />{t("编辑", "Edit")}
          </button>
          <button aria-pressed={mode === "diff"} onClick={() => setMode("diff")} type="button">
            <FileDiff aria-hidden="true" size={14} />{t("差异", "Diff")}
          </button>
        </SegmentedControl>
        {tools}
      </div>
      <button aria-label={t("关闭文件提案编辑器", "Close file proposal editor")} className="icon-button"
        onClick={() => leave(onClose)} title={t("关闭编辑器", "Close editor")} type="button">
        <X aria-hidden="true" size={16} />
      </button>
    </header>
    <div className="monaco-proposal-surface">
      {mode === "diff" && <div className="proposal-diff-labels">
        <span>{t("原文件", "Original")}</span><span>{t("修改后", "Proposed")}</span>
      </div>}
      {editorState === "loading" && <div className="monaco-local-state" role="status">
        {t("正在加载本地编辑器", "Loading local editor")}
      </div>}
      {editorState === "failed" && <div className="monaco-local-state inline-warning" role="alert">
        {t("无法加载本地编辑器资源", "Local editor assets could not be loaded")}
      </div>}
      {editorState === "ready" && (mode === "edit" ?
        <Editor height="100%" language={language} onChange={(value) => {
          recovery.change(value ?? ""); resetSubmission(); setVersionError("");
        }}
        options={{ automaticLayout: true, fontFamily: 'var(--universal-code-font-mono, "JetBrains Mono", Consolas, monospace)', fontSize: 14, lineHeight: 22, padding: { top: 8, bottom: 8 }, letterSpacing: 0, minimap: { enabled: false },
          readOnly: mutation.isPending, renderWhitespace: "selection", scrollBeyondLastLine: false, tabSize: 2, wordWrap: "off" }}
        path={`proposal://${runID}/${activeSource.content_sha256}/${activeSource.path}`}
        theme={monacoTheme} value={draft} /> :
        <FileProposalDiff language={language} modified={draft} original={activeSource.content}
          options={{ automaticLayout: true, fontFamily: 'var(--universal-code-font-mono, "JetBrains Mono", Consolas, monospace)', fontSize: 14, lineHeight: 22, padding: { top: 8, bottom: 8 }, letterSpacing: 0, minimap: { enabled: false },
            lineDecorationsWidth: 22, lineNumbersMinChars: 3, readOnly: true, renderSideBySide: true, scrollBeyondLastLine: false }}
          theme={monacoTheme} />)}
    </div>
    <footer className="file-proposal-footer">
      <div className="file-proposal-meta">
        <span>{bytes.toLocaleString()} B / 256 KiB</span>
        <span title={`SHA-256: ${activeSource.content_sha256}`}>{t("来源", "Source")} {activeSource.content_sha256.slice(0, 12)}</span>
      </div>
      {recovery.persisted && recovery.draft && <span role="status">{t("草稿已保存在本机", "Draft saved locally")}</span>}
      <div className="file-proposal-actions">
        {!proposalCreated && (expired || mutation.isError) &&
          <button className="compact-command" disabled={refresh.isPending || mutation.isPending}
            onClick={() => refresh.mutate()} type="button">
            {refresh.isPending ? <LoaderCircle aria-hidden="true" className="spin" size={14} />
              : <RefreshCw aria-hidden="true" size={14} />}
            {t("刷新来源", "Refresh source")}
          </button>}
        {proposalCreated ? <span className="proposal-created-status" role="status" title={receipt.id}>
          <Check aria-hidden="true" size={14} />{t("等待审阅", "Pending review")}
        </span> : <button className="compact-command file-proposal-submit" disabled={invalid || mutation.isPending}
          onClick={() => mutation.mutate(recovery.captureSubmission(draft))} type="button">
          {mutation.isPending ? <LoaderCircle aria-hidden="true" className="spin" size={14} />
            : <FileDiff aria-hidden="true" size={14} />}
          {t("提交审阅", "Submit for review")}
        </button>}
      </div>
    </footer>
    {!recovery.persisted && (recovery.draft || recovery.error) && <div role="alert">
      {recovery.error ?? t("草稿仅保留在本窗口", "Draft is only kept in this window")}
    </div>}
    {recovery.conflict && <details className="inline-warning">
      <summary>{t("其他窗口也有文件草稿，请核对版本", "Other windows have file drafts. Review the versions.")}</summary>
      {recovery.versions.map((version, index) => <div key={JSON.stringify(version.ref)}>
        <pre>{version.draft.text}</pre>
        <button disabled={mutation.isPending} onClick={() => {
          try {
            recovery.resolve(recovery.headToken, version.ref); resetSubmission(); setVersionError("");
          } catch (error) { setVersionError(error instanceof Error ? error.message : String(error)); }
        }} type="button">{t(`选用版本 ${index + 1}`, `Use version ${index + 1}`)}</button>
      </div>)}
      {versionError && <p role="alert">{versionError}</p>}
    </details>}
    {recovery.changedBase && <div className="inline-warning" role="alert">
      <p>{t("文件自草稿保存后已变化。请核对差异，再以当前文件创建提案。", "The file has changed since this draft was saved. Review the diff before creating a proposal against the current file.")}</p>
      <button onClick={() => setMode("diff")} type="button">{t("核对差异", "Review diff")}</button>
      <button onClick={recovery.rebase} type="button">{t("已核对，使用当前版本", "Use current version after review")}</button>
    </div>}
    {bytes > 256 * 1024 && <div className="inline-warning" role="alert">
      {t("提案超过 Go 控制平面的 256 KiB 上限", "Proposal exceeds the 256 KiB Go boundary")}
    </div>}
    {mutation.isError && <ErrorState error={mutation.error} />}
    {refresh.isError && <ErrorState error={refresh.error} />}
  </section>;
}
