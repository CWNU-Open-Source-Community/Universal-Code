import { SegmentedControl } from "../../components/segmented-control";
import { localUIMessage } from "../../lib/local-ui-message";
import { Fragment, lazy, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type RefObject } from "react";
import { createPortal } from "react-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Archive, BookOpen, ChevronDown, Ellipsis, Download, FileDiff, FolderTree, LoaderCircle, MessageSquare, MessagesSquare, Microscope, RefreshCw, Globe, PanelTop, SquareTerminal, X } from "lucide-react";
import { APIRequestError, type APIClient } from "../../api/client";
import { useLocale } from "../../lib/locale";
import type { ThreadDetailView, ThreadView, WorkspaceView } from "../../api/types";
import { latestRunStateFrame } from "../../hooks/use-run-detail-event-refresh";
import { usePublicModelStream } from "../../hooks/use-public-model-stream";
import { useRunEventStream } from "../../hooks/use-run-event-stream";
import { mergePendingNarrative, prepareThreadNarrative, projectLiveThreadNarrative, type NarrativeEntry } from "../projection/narrative";
import { useV2ThreadTranscript } from "../use-thread-transcript";
import { useV2ReplyReading } from "../use-reply-reading";
import type { V2ReplyReading } from "../use-thread-unread";
import { useV2SavedMessage } from "../use-saved-message";
import { V2Narrative } from "./narrative";
import { V2LazySurface } from "./lazy-surface";
import { projectAgentActivity } from "../projection/agent-activity";
import { V2AgentActivity } from "./agent-activity";
import { narrativeRepresentsFailedSubmission, recoveryRepresentsNotice } from "../projection/failure-feedback";
import { v2QueryKeys } from "../query-keys";
import { ControlledCommandProposalPanel } from "../../components/controlled-command-proposal-panel";
import { HostCommandProposalPanel } from "../../components/host-command-proposal-panel";
import { v2FileReferenceKey, type V2FileReference } from "./file-context";
import { imageIdentities, type WorkspaceImageAttachment } from "../../api/image-attachments";
import { fileAttachmentIdentities, type WorkspaceFileAttachment } from "../../api/file-attachments";
import { mcpReferenceIdentities, type MCPDraftReference } from "../../api/mcp-references";
import { v2MCPReferenceKey } from "./mcp-reference-picker";
import { useV2QueuedMessagesQuery, V2QueuedMessages } from "./queued-messages";
import { v2AttachmentReferenceKey } from "../attachment-keys";
import { v2ImageReferenceKey } from "./image-input";
import { threadDisplayTitle } from "../projection/thread-title";
import { applicationPreviewStartRequest, applicationPreviewRequestCopy, applicationPreviewRequestKey, applicationServicesQueryKey,
  staticPreviewFormat, trackApplicationPreviewSubmission, usePreviewDelivery, type ApplicationPreviewRequest, type FileViewRequest } from "../application-preview-request";
import type { FileEditReviewTarget } from "../../components/file-edit-panel";
import type { V2RunPane } from "../navigation";
import type { TaskReviewToolMemory } from "./task-review-tools";
import { V2ThreadContext } from "./thread-context";
import { V2ComposerStats } from "./composer-stats";
import { V2ThreadPinPrompt } from "./thread-context-controls";
import { V2ThreadPlanControl } from "./thread-plan";
import { useV2ThreadSubmissions, useV2ThreadTurn, V2MemoryDraft, V2SubmissionError, V2RecoveredSubmissionError, removeV2Submission, v2TurnFailed, v2TurnNeedsStopCheck, v2TurnOutcomeKnown, v2TurnWasNotQueued, type V2TurnInput } from "../use-thread-turn";
import { V2SubmissionNotice, type SubmissionObservation } from "./submission-notice";
import { inspectV2SteeringRequest, inspectV2TurnRequest } from "../recovery-api";
import { useV2RecoveryStore } from "../recovery-storage";
import { settleRecoveryTurn } from "../recovery-session";
import { appendReviewComment, type ReviewCommentResult } from "../review-comment-draft";
import { assertV2DraftVersion, matchesPendingDraft, useV2DraftDocument } from "../draft-context";
import type { V2DraftVersion } from "../draft-version";
import { V2DraftConflict } from "./draft-conflict";
import { MCPInputCards } from "./mcp-input-cards";
import { ThreadQuestionCards } from "./thread-questions";
import { V2ApprovalCards } from "./approval-cards";
import { V2Composer } from "./composer";
import { V2ThreadRunRecovery } from "./thread-run-recovery";
import { useV2ThreadExecution, useV2ThreadStop, V2PausedThreadControl } from "./thread-execution-control";
import { useFileEditLeave } from "../../components/file-edit-drafts";
import { UserTerminalPanel, type TerminalQuoteResult } from "../../components/user-terminal-panel";
import { desktopSharedBrowserEnabled, desktopUserTerminalEnabled } from "../../lib/desktop-bridge";
import { useModalFocusTrap } from "../../hooks/use-modal-focus-trap";
import { eventShortcut, shortcutLabel, useChatPreferences } from "../chat-preferences";
import {
  collapseWorkspacePanel,
  compactConversationWidth,
  focusWorkspaceFiles,
  focusWorkspaceSingletonTab,
  openWorkspaceFile,
  setWorkspaceFullView,
  toggleWorkspaceFiles,
  toggleWorkspaceFullView,
  toggleWorkspaceSingletonTab,
  useThreadWorkspaceState,
  useWorkspaceLayout,
} from "../workspace-tabs";
import { StaticPreviewVisibility } from "./static-preview";
import { V2FileWorkspaceContent, V2WorkspaceDock } from "./workspace-dock";
import { V2ThreadExport } from "./thread-export";
import { useV2ScrollMemory } from "../use-scroll-memory";
import { V2NavigatorRail } from "./navigator-rail";

export { parseProjectFileLink, type FileLinkTarget } from "./narrative";

const V2ExecutionRecords = lazy(() => import("./execution-records").then((module) => ({ default: module.V2ExecutionRecords })));

function messageContentKey(text: string, { images, attachments }: Pick<V2TurnInput, "images" | "attachments">) {
  return JSON.stringify([text, imageIdentities(images), fileAttachmentIdentities(attachments)]);
}

function submissionFingerprint(input: Pick<V2TurnInput, "content" | "deliveryMode" | "files" | "images" | "attachments" | "mcpReferences">) {
  return JSON.stringify([input.deliveryMode ?? "next_turn", input.content, input.files ?? [],
    imageIdentities(input.images), fileAttachmentIdentities(input.attachments), mcpReferenceIdentities(input.mcpReferences)]);
}

function hasSealedTurnFailure(error: unknown, threadID: string) {
  return error instanceof APIRequestError && error.turnFailed === true && error.turnFailure?.thread_id === threadID;
}

function conversationMenuItems(menu: HTMLElement | null) {
  return Array.from(menu?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)') ?? [])
    .filter((item) => getComputedStyle(item).display !== "none");
}

export function V2FileDrawer({
  client,
  threadID,
  workspaceID: defaultWorkspaceID,
  runID,
  initialPath = ".",
  initialLine,
  onPathChange,
  onQuote,
  onReturnToDraft,
  onClose: close,
  returnFocusRef,
  docked = false,
}: {
  client: APIClient;
  threadID?: string;
  workspaceID: string;
  runID: string;
  initialPath?: string;
  initialLine?: number;
  onPathChange?: (path: string) => void;
  onQuote?: (content: string) => ReviewCommentResult;
  onReturnToDraft?: () => void;
  onClose: () => void;
  returnFocusRef: RefObject<HTMLElement | null>;
  docked?: boolean;
}) {
  const { t } = useLocale();
  const closeButton = useRef<HTMLButtonElement>(null);
  const leaveFileEdit = useFileEditLeave();
  const onClose = () => leaveFileEdit(close);
  const dialog = useModalFocusTrap<HTMLElement>(!docked, onClose, false, closeButton, {
    isolateBackground: !docked,
    trapFocus: !docked,
    returnFocusRef,
  });

  const content = (
      <section
        aria-label={t("工作区文件", "Workspace files")}
        aria-modal={docked ? undefined : "true"}
        className={`v2-detail-drawer v2-file-drawer${docked ? " is-docked" : ""}`}
        ref={dialog}
        role={docked ? "complementary" : "dialog"}
        onKeyDown={(event) => { if (docked && event.key === "Escape") { event.stopPropagation(); onClose(); } }}
        tabIndex={-1}
      >
        <header>
          <div className="v2-file-drawer-title">
            <FolderTree aria-hidden="true" size={17} />
            <strong>{t("工作区文件", "Workspace files")}</strong>
          </div>
          <button aria-label={t("关闭文件面板", "Close file panel")} onClick={onClose} ref={closeButton} type="button">
            <X aria-hidden="true" size={18} />
          </button>
        </header>
        <V2FileWorkspaceContent
          client={client}
          threadID={threadID}
          workspaceID={defaultWorkspaceID}
          runID={runID}
          initialPath={initialPath}
          initialLine={initialLine}
          onPathChange={onPathChange}
          onQuote={onQuote}
          onReturnToDraft={onReturnToDraft}
        />
      </section>
  );
  return docked ? content : createPortal(
    <div className="v2-detail-backdrop" role="presentation" onMouseDown={(event) => {
      if (event.target === event.currentTarget) onClose();
    }}>{content}</div>, document.body);
}

export function V2TerminalDrawer({
  runID,
  sessionID,
  threadTitle,
  workspaceName,
  onSession,
  onQuote,
  onReturnToDraft,
  onClose,
  returnFocusRef,
  docked = false,
}: {
  runID: string;
  sessionID: string;
  threadTitle: string;
  workspaceName: string;
  onSession: (sessionID: string) => void;
  onQuote?: (content: string) => TerminalQuoteResult;
  onReturnToDraft?: () => void;
  onClose: () => void;
  returnFocusRef: RefObject<HTMLElement | null>;
  docked?: boolean;
}) {
  const { t } = useLocale();
  const closeButton = useRef<HTMLButtonElement>(null);
  const dialog = useModalFocusTrap<HTMLElement>(!docked, onClose, false, closeButton, {
    isolateBackground: !docked,
    trapFocus: !docked,
    returnFocusRef,
  });
  const terminalAvailable = desktopUserTerminalEnabled();

  const content = (
      <section
        aria-label={t("任务终端", "Task terminal")}
        aria-modal={docked ? undefined : "true"}
        className={`v2-detail-drawer v2-terminal-drawer${docked ? " is-docked" : ""}`}
        onKeyDown={(event) => { if (docked && event.key === "Escape") { event.stopPropagation(); onClose(); } }}
        ref={dialog}
        role={docked ? "complementary" : "dialog"}
        tabIndex={-1}
      >
        <header className="v2-terminal-drawer-header">
          <div className="v2-terminal-drawer-title">
            <SquareTerminal aria-hidden="true" size={17} />
            <div className="v2-terminal-drawer-heading">
              <h3 title={threadTitle}>{t("终端", "Terminal")}</h3>
              <p title={workspaceName}>{workspaceName}</p>
            </div>
          </div>
          <div className="v2-terminal-header-actions">
            <button
              aria-label={t("收起终端", "Collapse terminal")}
              className="v2-terminal-action-btn"
              onClick={onClose}
              ref={closeButton}
              title={t("收起终端（后台进程保持运行）", "Collapse terminal (background processes keep running)")}
              type="button"
            >
              <ChevronDown aria-hidden="true" size={14} />
              <span>{t("收起", "Collapse")}</span>
            </button>
          </div>
        </header>
        <div className="v2-terminal-drawer-body">
          {terminalAvailable ? (
            <UserTerminalPanel runID={runID} sessionID={sessionID} onSession={onSession}
              onQuote={onQuote} onReturnToDraft={onReturnToDraft} />
          ) : (
            <div className="v2-terminal-disabled-notice" role="status">
              <SquareTerminal aria-hidden="true" size={24} />
              <p>{t("本机终端仅在 Universal-Code 桌面端可用。", "The local terminal requires the Universal-Code desktop app.")}</p>
            </div>
          )}
        </div>
      </section>
  );
  return docked ? content : createPortal(
    <div className="v2-detail-backdrop" role="presentation" onMouseDown={(event) => {
      if (event.target === event.currentTarget) onClose();
    }}>{content}</div>, document.body);
}

export function V2Conversation({ client, threadID, workspaces, onArchive, onManageModels, messageID = "", onExitMessage,
  draft: legacyDraft, onDraftChange: legacyDraftChange, recordsRequested = false, onOpenTool, onOpenWorktree,
  reviewEntry, onReviewEntryHandled, reviewMemoryRef, onBranchCreated, onOpenThread,
  replyReading, readRequest = 0, readingEnabled = true }: {
  client: APIClient;
  threadID: string;
  messageID?: string;
  onExitMessage?: () => void;
  workspaces: WorkspaceView[];
  onArchive: (thread: ThreadView) => void;
  onManageModels: () => void;
  draft?: string;
  onDraftChange?: (content: string, expected?: string) => void;
  recordsRequested?: boolean;
  onOpenTool?: (tool: "run" | "session" | "schedule", resourceID?: string, pane?: V2RunPane) => void;
  onOpenWorktree?: (workspace: WorkspaceView) => void;
  reviewEntry?: { threadID: string; runID: string; requestID: string };
  onReviewEntryHandled?: (requestID: string) => void;
  reviewMemoryRef?: RefObject<TaskReviewToolMemory>;
  onBranchCreated?: (thread: ThreadView) => void;
  onOpenThread?: (threadID: string) => void;
  replyReading?: V2ReplyReading;
  readRequest?: number;
  readingEnabled?: boolean;
}) {
  const { t } = useLocale();
  const queryClient = useQueryClient();
  const branchReply = useCallback(async (sourceEventID: string, operationKey: string) => {
    const result = await client.postControl<{ version: string; thread: ThreadView; source_event_id: string }>(
      `/threads/${encodeURIComponent(threadID)}/branches`,
      { version: "thread_branch.v1", source_event_id: sourceEventID }, operationKey);
    if (result?.version !== "thread_branch.v1" || !result.thread?.id || result.thread.id === threadID || result.source_event_id !== sourceEventID) {
      throw new Error(t("无法确认新聊天，请重试。", "Could not confirm the new chat. Try again."));
    }
    void queryClient.invalidateQueries({ queryKey: v2QueryKeys.threads() });
    onBranchCreated?.(result.thread);
  }, [client, threadID, queryClient, onBranchCreated, t]);
  const previewRequest = useQuery<ApplicationPreviewRequest | null>({
    queryKey: applicationPreviewRequestKey(threadID), queryFn: () => null,
    initialData: null, enabled: false, gcTime: Infinity,
  });
  // The preview panel owns network reads and polling. This observer retains its
  // validated source matches without loading the panel or fetching on arrival.
  const previewServices = useQuery({ queryKey: applicationServicesQueryKey(threadID),
    queryFn: ({ signal }) => client.listThreadApplicationServices(threadID, signal), enabled: false });
  const recovery = useV2RecoveryStore();
  const checkedRecovery = useRef(new Set<string>());
  const [checking, setChecking] = useState<string[]>([]);
  const [observations, setObservations] = useState<Record<string, SubmissionObservation>>({});
  const [menuOpen, setMenuOpen] = useState(false);
  const [exportThreadID, setExportThreadID] = useState<string | null>(null);
  useEffect(() => setExportThreadID(null), [threadID]);
  const workspaceState = useThreadWorkspaceState(threadID);
  const activeWorkspaceTab = workspaceState.tabs.find((tab) => tab.id === workspaceState.activeTabID)
    ?? workspaceState.tabs.at(-1)
    ?? null;
  const chatPreferences = useChatPreferences();
  const fullViewShortcut = Object.values(chatPreferences.shortcuts).includes("Mod+Shift+F") ? "" : "Mod+Shift+F";
  const fullViewShortcutLabel = fullViewShortcut ? shortcutLabel(fullViewShortcut) : "";
  const [contextOpen, setContextOpen] = useState(false);
  const [compactPaneOpen, setCompactPaneOpen] = useState(false);
  const [liveDockWidth, setLiveDockWidth] = useState<number | null>(null);
  const workbenchSlot = useRef<HTMLDivElement>(null);
  const dockFocusedBeforeResize = useRef(false);
  const rememberDockFocus = useCallback(() => {
    // Records, review and preview unmount their content when the dock is hidden.
    dockFocusedBeforeResize.current = workbenchSlot.current?.contains(document.activeElement) ?? false;
  }, []);
  const layout = useWorkspaceLayout(workspaceState.width, liveDockWidth, rememberDockFocus);
  const docked = layout.stageWidth > compactConversationWidth;
  const hasWorkspaceTabs = activeWorkspaceTab !== null;
  const dockVisible = docked && hasWorkspaceTabs && workspaceState.open;
  const modalVisible = !docked && hasWorkspaceTabs && compactPaneOpen;
  const workspaceVisible = dockVisible || modalVisible;
  const stageFullView = dockVisible && workspaceState.fullView;
  const leaveFileEdit = useFileEditLeave();
  const [reviewFileTarget, setReviewFileTarget] = useState<FileEditReviewTarget | undefined>();
  const [reviewToolTarget, setReviewToolTarget] = useState<{ runID: string; tool: "github-review" }>();
  const reviewReturnFocus = useRef<HTMLButtonElement | null>(null);
  const previewTrigger = useRef<HTMLButtonElement>(null);
  const browserTrigger = useRef<HTMLButtonElement>(null);
  const composerContainerRef = useRef<HTMLDivElement>(null);
  const mainColumnRef = useRef<HTMLDivElement>(null);
  const [composerFocusRequest, setComposerFocusRequest] = useState<{ threadID: string } | null>(null);
  const [confirmedSubmission, setConfirmedSubmission] = useState<V2TurnInput | null>(null);
  const reviewTrigger = useRef<HTMLButtonElement>(null);
  const fileTrigger = useRef<HTMLButtonElement>(null);
  const fileReturnFocus = useRef<HTMLElement | null>(null);
  const [fileView, setFileView] = useState<FileViewRequest>();
  const [staticPreviewVisible, setStaticPreviewVisible] = useState(false);
  const terminalTrigger = useRef<HTMLButtonElement>(null);
  const terminalReturnFocus = useRef<HTMLElement | null>(null);
  const terminalAvailable = desktopUserTerminalEnabled();
  const currentRunIDRef = useRef("");
  const focusRecordsOnOpen = useRef(false);
  const focusAfterCollapse = useRef<HTMLElement | null>(null);

  const openSingletonSurface = useCallback((kind: "terminal" | "preview" | "browser" | "review" | "records") => {
    setContextOpen(false);
    const perform = () => {
      focusRecordsOnOpen.current = docked && kind === "records";
      focusWorkspaceSingletonTab(threadID, kind);
      if (!docked) setCompactPaneOpen(true);
    };
    if ((workspaceVisible || !docked) && activeWorkspaceTab?.kind === "file") {
      leaveFileEdit(perform);
      return;
    }
    perform();
  }, [activeWorkspaceTab?.kind, docked, leaveFileEdit, threadID, workspaceVisible]);

  const toggleSingletonSurface = useCallback((kind: "terminal" | "preview" | "browser" | "review" | "records") => {
    setContextOpen(false);
    if (docked) {
      if (workspaceVisible && activeWorkspaceTab?.kind === "file") {
        leaveFileEdit(() => toggleWorkspaceSingletonTab(threadID, kind));
        return;
      }
      toggleWorkspaceSingletonTab(threadID, kind);
      return;
    }
    if (modalVisible && activeWorkspaceTab?.kind === kind) {
      leaveFileEdit(() => {
        setCompactPaneOpen(false);
        collapseWorkspacePanel(threadID);
      });
      return;
    }
    leaveFileEdit(() => {
      focusWorkspaceSingletonTab(threadID, kind);
      setCompactPaneOpen(true);
    });
  }, [activeWorkspaceTab?.kind, docked, leaveFileEdit, modalVisible, threadID, workspaceVisible]);

  const openFile = useCallback(({
    path,
    line,
    runID,
    triggerElement,
    view,
  }: {
    path: string;
    view?: "preview" | "source";
    line?: number;
    runID?: string;
    triggerElement?: HTMLElement | null;
  }) => {
    setContextOpen(false);
    const perform = () => {
      fileReturnFocus.current = triggerElement ?? fileTrigger.current;
      setFileView(!line && staticPreviewFormat(path) ? {
        threadID, runID: runID || currentRunIDRef.current, path, view: view ?? "preview",
      } : undefined);
      openWorkspaceFile(threadID, { path, line, runID }, currentRunIDRef.current || undefined);
      if (!docked) setCompactPaneOpen(true);
    };
    if ((workspaceVisible || !docked) && activeWorkspaceTab?.kind === "file") {
      leaveFileEdit(perform);
      return;
    }
    perform();
  }, [activeWorkspaceTab?.kind, docked, leaveFileEdit, threadID, workspaceVisible]);
  const turn = useV2ThreadTurn(client);
  const submissions = useV2ThreadSubmissions(threadID);
  const submitTrackedTurn = async (input: V2TurnInput) => {
    trackApplicationPreviewSubmission(queryClient, input, "submitting");
    try {
      const result = await turn.mutateAsync(input);
      trackApplicationPreviewSubmission(queryClient, input, "accepted", {
        runID: "run_id" in result ? result.run_id : undefined, messageID: result.steering.id,
      });
      const location = currentMessageLocation.current;
      if (messageID && location?.threadID === input.threadID && location.messageID === messageID) location.exit();
      return result;
    } catch (error) {
      trackApplicationPreviewSubmission(queryClient, input,
        v2TurnFailed(error) ? "failed" : v2TurnWasNotQueued(error) ? "rejected" : "unconfirmed",
        error instanceof APIRequestError ? { runID: error.turnFailure?.run_id, messageID: error.turnFailure?.message_id } : undefined);
      throw error;
    }
  };
  const confirmSubmission = async (input: V2TurnInput): Promise<"accepted" | "rejected" | "unresolved"> => {
    // Older connectors without the read contract retain their explicit-key
    // retry behavior. A durable recovery scope always uses the read-only API.
    if (!recovery) {
      // Confirmation consumes the original references. Check the user's selection
      // before that happens, including changes that did not alter the text.
      const key = [input.workspaceID, input.threadID] as const;
      const sameSelection = submissionFingerprint(input) === submissionFingerprint({
        content: input.content, deliveryMode: input.deliveryMode,
        files: queryClient.getQueryData<V2FileReference[]>(v2FileReferenceKey(...key)),
        images: queryClient.getQueryData<WorkspaceImageAttachment[]>(v2ImageReferenceKey(...key)),
        attachments: queryClient.getQueryData<WorkspaceFileAttachment[]>(v2AttachmentReferenceKey(...key)),
        mcpReferences: queryClient.getQueryData<MCPDraftReference[]>(v2MCPReferenceKey(...key)),
      });
      try {
        await submitTrackedTurn(input);
      } catch (error) {
        if (!v2TurnOutcomeKnown(error)) throw new V2SubmissionError(input, error);
        // A sealed failure confirms the original input. A second operation
        // key for that same intent would enqueue it twice.
        if (!hasSealedTurnFailure(error, input.threadID)) {
          setConfirmedSubmission(input);
          return "rejected";
        }
      }
      setConfirmedSubmission(input);
      if (sameSelection && !input.memoryDraft?.edited && draft === (input.draft ?? input.content)) onDraftChange?.("", draft);
      return "accepted";
    }
    setChecking((current) => [...current, input.operationKey]);
    try {
      const result = input.deliveryMode === "steer"
        ? await inspectV2SteeringRequest(client, input)
        : await inspectV2TurnRequest(client, input);
      if ("workspace_id" in result && result.workspace_id !== input.workspaceID) {
        throw new Error(t("消息所属项目不匹配。", "The message belongs to a different project."));
      }
      if (result.state === "not_received" || (result.state === "received" && !result.message_id)) {
        setObservations((current) => ({ ...current, [input.operationKey]: result.state === "not_received" ? "not_received" : "reserved" }));
        return "unresolved";
      }
      const accepted = result.state !== "rejected" &&
        !(input.deliveryMode === "steer" && result.message_status === "cancelled");
      trackApplicationPreviewSubmission(queryClient, input,
        result.state === "failed" ? "failed" : accepted ? "accepted" : "rejected",
        { runID: "run_id" in result ? result.run_id : undefined, messageID: result.message_id });
      settleRecoveryTurn(recovery, input, accepted);
      if (accepted && !input.draftVersion) queryClient.setQueryData<V2FileReference[]>(v2FileReferenceKey(input.workspaceID, input.threadID),
        (current) => current?.filter(({ id }) => !input.files?.some((file) => file.id === id)));
      if (accepted && !input.draftVersion) queryClient.setQueryData<WorkspaceImageAttachment[]>(v2ImageReferenceKey(input.workspaceID, input.threadID),
        (current) => current?.filter(({ id }) => !input.images?.some((image) => image.id === id)));
      if (accepted && !input.draftVersion) queryClient.setQueryData<WorkspaceFileAttachment[]>(v2AttachmentReferenceKey(input.workspaceID, input.threadID),
        (current) => current?.filter((file) => !input.attachments?.some((sent) => sent.id === file.id &&
          sent.workspace_id === file.workspace_id && sent.sha256 === file.sha256 && sent.byte_size === file.byte_size)));
      if (accepted && !input.draftVersion) queryClient.setQueryData<MCPDraftReference[]>(v2MCPReferenceKey(input.workspaceID, input.threadID),
        (current) => current?.filter(({ id }) => !input.mcpReferences?.some((item) => item.id === id)));
      removeV2Submission(queryClient, input);
      setConfirmedSubmission(input);
      if (accepted && !managedDraft && !input.draftVersion && draft === (input.draft ?? input.content)) onDraftChange?.("", draft);
      await Promise.allSettled([
        queryClient.invalidateQueries({ queryKey: v2QueryKeys.thread(input.threadID) }),
        queryClient.invalidateQueries({ queryKey: v2QueryKeys.transcript(input.threadID) }),
      ]);
      return accepted ? "accepted" : "rejected";
    } catch (error) {
      setObservations((current) => ({ ...current, [input.operationKey]: "unavailable" }));
      throw new V2SubmissionError(input, error);
    } finally { setChecking((current) => current.filter((key) => key !== input.operationKey)); }
  };
  const executionQuery = useV2ThreadExecution(client, threadID);
  const confirmedExecution = client.hasThreadExecutionRead === true && !executionQuery.isError &&
    executionQuery.data?.thread_id === threadID ? executionQuery.data : undefined;
  const interrupted = confirmedExecution?.state === "idle" && confirmedExecution.last_turn_interrupted;
  const needsInspection = (input: V2TurnInput, error: unknown) => Boolean(recovery && error && !v2TurnOutcomeKnown(error) &&
    (error instanceof V2RecoveredSubmissionError || (input.deliveryMode !== "steer" &&
      typeof client.inspectThreadTurnRequest === "function" && (interrupted || v2TurnNeedsStopCheck(error)))));
  useEffect(() => {
    for (const { input, error } of submissions) {
      // A stop receipt belongs to the execution, not every queued follow-up.
      // Read the original operation before retiring its exact draft or key.
      if (!needsInspection(input, error) || checkedRecovery.current.has(input.operationKey)) continue;
      checkedRecovery.current.add(input.operationKey);
      void confirmSubmission(input).catch(() => undefined);
    }
  }, [submissions, interrupted, recovery, client]);
  const stopAction = useV2ThreadStop(client, threadID, confirmedExecution);
  const scrollRef = useRef<HTMLDivElement>(null);
  const menuTriggerRef = useRef<HTMLButtonElement>(null);
  const workspaceFocusTarget: RefObject<HTMLElement | null> = {
    get current() {
      switch (activeWorkspaceTab?.kind) {
        case "file":
          return fileReturnFocus.current?.isConnected ? fileReturnFocus.current : fileTrigger.current;
        case "terminal":
          return terminalReturnFocus.current?.isConnected ? terminalReturnFocus.current : terminalTrigger.current;
        case "browser":
          return browserTrigger.current;
        case "preview":
          return previewTrigger.current;
        case "review":
          return reviewReturnFocus.current?.isConnected ? reviewReturnFocus.current : reviewTrigger.current;
        case "records":
          return menuTriggerRef.current;
        default:
          return fileTrigger.current;
      }
    },
  };
  const menuRef = useRef<HTMLDivElement>(null);
  const focusLastMenuItem = useRef(false);
  const tabbingFromMenu = useRef(false);
  const olderScrollAnchorRef = useRef<{ threadID: string; height: number; top: number; pages: number;
    row?: HTMLElement; offset?: number } | null>(null);
  const locatedMessageRef = useRef<{ key: string; row: HTMLElement } | null>(null);
  const reportReplyReadingRef = useRef<() => void>(() => undefined);
  const resetScrollMemoryRef = useRef<() => void>(() => undefined);
  const returnToLatestMessage = useCallback(() => {
    resetScrollMemoryRef.current();
    onExitMessage?.();
  }, [onExitMessage]);
  const currentMessageLocation = useRef<{ threadID: string; messageID: string; exit: () => void } | null>(null);
  useLayoutEffect(() => {
    currentMessageLocation.current = { threadID, messageID, exit: returnToLatestMessage };
    return () => { currentMessageLocation.current = null; };
  }, [threadID, messageID, returnToLatestMessage]);
  const optimistic = useMemo(() => submissions.filter(({ pending }) => pending).map(({ input }) => ({
    id: input.operationKey, text: input.content, images: input.images, attachments: input.attachments, createdAt: input.createdAt,
  })), [submissions]);
  const turnSubmitting = submissions.some(({ pending }) => pending);
  const reconciling = submissions.some((submission) => submission.reconciling);
  const detailQuery = useQuery({
    queryKey: v2QueryKeys.thread(threadID),
    queryFn: ({ signal }) => client.get<ThreadDetailView>(
      `/threads/${encodeURIComponent(threadID)}`, {}, signal),
    enabled: Boolean(threadID),
    refetchInterval: (query) => {
      const detail = query.state.data;
      if (detail?.active_run && ["preparing", "running", "waiting_approval"]
        .includes(detail.active_run.status)) return 1_500;
      return optimistic.length > 0 ? 750 : detail?.thread.status === "active" ? 5_000 : false;
    },
  });
  const managedDraft = useV2DraftDocument(detailQuery.data?.thread.workspace_id ?? "", threadID);
  const draft = managedDraft?.state.snapshot.text ?? legacyDraft;
  const memoryDraft = recovery ? undefined : new V2MemoryDraft();
  const onDraftChange = managedDraft?.changeText ?? (legacyDraftChange && ((...args: Parameters<typeof legacyDraftChange>) => {
    const [, expected] = args;
    if (expected !== undefined && (memoryDraft?.edited || expected !== (legacyDraft ?? ""))) return;
    // The request can start before its pending state reaches this render.
    if (memoryDraft) memoryDraft.revision++;
    for (const { input } of submissions) {
      if (input.memoryDraft && input.workspaceID === detailQuery.data?.thread.workspace_id) input.memoryDraft.revision++;
    }
    legacyDraftChange(...args);
  }));
  const pendingDraft = submissions.some((submission) =>
    matchesPendingDraft(submission, detailQuery.data?.thread.workspace_id ?? "", draft, managedDraft));
  const visibleDraft = pendingDraft ? "" : draft;
  const composeTarget = useRef({ draft, visibleDraft, onDraftChange });
  composeTarget.current = { draft, visibleDraft, onDraftChange };
  const activeRun = detailQuery.data?.active_run;
  const streamRunID = activeRun?.id ?? "";
  // The approval cards own polling. Queue and activity indicators share their snapshot.
  const { data: approvalState } = useQuery({
    queryKey: v2QueryKeys.approvals(streamRunID),
    queryFn: ({ signal }) => client.approvalQueue(streamRunID, signal),
    enabled: false,
    select: (queue) => queue.items.some((item) => item.status === "pending") ? "pending" : queue.items.length ? "recovery" : null,
  });
  const pendingApproval = approvalState === "pending";
  const previousApprovalThread = useRef<string | null>(null);
  useEffect(() => {
    const settledHere = previousApprovalThread.current === threadID && !approvalState;
    previousApprovalThread.current = approvalState ? threadID : null;
    if (settledHere && client.hasThreadControl && document.activeElement === document.body) {
      setComposerFocusRequest({ threadID });
    }
  }, [approvalState, threadID, client.hasThreadControl]);
  const focusComposer = useCallback(() => setComposerFocusRequest({ threadID }), [threadID]);
  const composeMessage = useCallback((text: string) => {
    const current = composeTarget.current;
    current.onDraftChange?.(current.visibleDraft ? `${current.visibleDraft}\n\n${text}` : text, current.draft);
    focusComposer();
  }, [focusComposer]);
  const streamEnabled = Boolean(activeRun && ["preparing", "running", "waiting_approval"]
    .includes(activeRun.status));
  const queuedRun = activeRun;
  const queueBinding = queuedRun?.session_id ? { threadID, runID: queuedRun.id, sessionID: queuedRun.session_id,
    workspaceID: detailQuery.data?.thread.workspace_id ?? "" } : null;
  // Last-run metadata identifies local records, not a live queue endpoint.
  const lastRun = detailQuery.data?.last_run;
  const queuePanelBinding = queueBinding ?? (lastRun ? { threadID, runID: lastRun.id,
    sessionID: lastRun.session_id ?? "", workspaceID: detailQuery.data?.thread.workspace_id ?? "" } : null);
  // The panel owns polling; this observer shares its validated snapshots.
  const queueQuery = useV2QueuedMessagesQuery(client, queueBinding, false);
  const eventStream = useRunEventStream(client, streamEnabled ? streamRunID : "");
  const publicStream = usePublicModelStream(client, streamRunID, streamEnabled);
  // Keep the first retries quiet while the other stream and durable history continue to update.
  const progressStopped = Boolean(eventStream.status === "stopped" && eventStream.error ||
    publicStream.status === "stopped" && publicStream.error);
  const progressRetrying = Boolean(eventStream.status === "reconnecting" && eventStream.error ||
    publicStream.status === "reconnecting" && publicStream.error);
  const [delayedRunID, setDelayedRunID] = useState("");
  useEffect(() => {
    if (!progressRetrying) {
      setDelayedRunID("");
      return;
    }
    const timer = window.setTimeout(() => setDelayedRunID(streamRunID), 3_000);
    return () => window.clearTimeout(timer);
  }, [progressRetrying, streamRunID]);
  const latestTranscriptQuery = useV2ThreadTranscript(client, threadID, {
    // Events drive ordinary updates. A slower head-only check also covers a
    // quiet connection or a durable write that follows its notification.
    refetchInterval: optimistic.length > 0 ? 750 : streamEnabled
      ? eventStream.status === "live" ? 10_000 : 1_200 : detailQuery.data?.thread.status === "active" ? 5_000 : false,
  });
  const savedMessageQuery = useV2SavedMessage(client, threadID, messageID);
  const transcriptQuery = messageID ? savedMessageQuery : latestTranscriptQuery;
  const refreshTranscript = latestTranscriptQuery.refetch;
  const liveSnapshot = publicStream.snapshot?.call.run_id === streamRunID
    ? publicStream.snapshot : null;
  const latestFrame = useMemo(() => latestRunStateFrame(eventStream.frames, streamRunID), [eventStream.frames, streamRunID]);
  const refreshTimer = useRef<number | null>(null);
  useEffect(() => {
    if (!latestFrame || latestFrame.run_id !== streamRunID ||
      latestFrame.event.type === "model.delta" || refreshTimer.current !== null) return;
    refreshTimer.current = window.setTimeout(() => {
      refreshTimer.current = null;
      void queryClient.invalidateQueries({ queryKey: v2QueryKeys.threads("active") });
      void queryClient.invalidateQueries({ queryKey: v2QueryKeys.thread(threadID), exact: true });
      void queryClient.invalidateQueries({ queryKey: v2QueryKeys.transcript(threadID), exact: true }, { cancelRefetch: false });
      void queryClient.invalidateQueries({ queryKey: v2QueryKeys.approvals(streamRunID) });
      void queryClient.invalidateQueries({ queryKey: ["run", streamRunID] });
    }, 100);
  }, [latestFrame, queryClient, streamRunID, threadID]);
  useEffect(() => () => {
    if (refreshTimer.current !== null) {
      window.clearTimeout(refreshTimer.current);
      refreshTimer.current = null;
    }
  }, [streamRunID, threadID]);
  const previousStream = useRef<{ threadID: string; runID: string; enabled: boolean;
    events: string; model: string; finalizing: boolean } | null>(null);
  useEffect(() => {
    const previous = previousStream.current;
    const finalizing = publicStream.status === "finalizing" || Boolean(previous?.threadID === threadID &&
      previous.runID === streamRunID && previous.finalizing);
    const modelSettled = finalizing && publicStream.status === "waiting";
    previousStream.current = { threadID, runID: streamRunID, enabled: streamEnabled,
      events: eventStream.status, model: publicStream.status, finalizing: finalizing && !modelSettled && streamEnabled };
    if (!previous || previous.threadID !== threadID) return;
    const finished = previous.enabled && (!streamEnabled || previous.runID !== streamRunID);
    const reconnected = previous.events === "reconnecting" && eventStream.status === "live" ||
      previous.model === "reconnecting" && (publicStream.status === "live" || publicStream.status === "waiting");
    if (finished || modelSettled || reconnected) {
      // If an older read is still in flight, request one sequential catch-up
      // pass so it cannot hide a terminal write or a changed historical status.
      void refreshTranscript({ refreshMutable: true });
    }
  }, [threadID, streamRunID, streamEnabled, eventStream.status, publicStream.status, refreshTranscript]);
  const transcriptItems = transcriptQuery.items;
  const delivery = usePreviewDelivery(client, threadID, messageID ? "" : activeRun?.id ?? detailQuery.data?.last_run?.id ?? "", transcriptItems);
  const preparedNarrative = useMemo(() => prepareThreadNarrative(transcriptItems, t), [transcriptItems, t]);
  const durableNarrative = preparedNarrative.entries;
  const liveNarrative = useMemo(() => messageID ? durableNarrative : projectLiveThreadNarrative(preparedNarrative, {
    runId: streamRunID, snapshot: liveSnapshot, status: publicStream.status,
  }), [messageID, durableNarrative, liveSnapshot, publicStream.status, streamRunID, preparedNarrative]);
  const existingUserText = useMemo(() => new Set(durableNarrative.filter((entry) => entry.kind === "user")
    .map((entry) => messageContentKey(entry.text, entry))),
  [durableNarrative]);
  const narrative = useMemo(() => {
    if (messageID) return durableNarrative;
    const pending: NarrativeEntry[] = optimistic.filter((input) => !existingUserText.has(messageContentKey(input.text, input)))
      .map((entry) => ({ id: entry.id, kind: "user", text: entry.text,
        images: entry.images, attachments: entry.attachments, createdAt: entry.createdAt, provisional: true }));
    return mergePendingNarrative(liveNarrative, pending);
  }, [messageID, durableNarrative, liveNarrative, existingUserText, optimistic]);
  const transcriptSources = useMemo(() => new Map(transcriptItems.map((item) => [item.id, item])), [transcriptItems]);
  const { visibleNarrative, messagesInTranscript } = useMemo(() => {
    // The complete queue is identity checked by readQueuedMessages. A failed
    // refresh or a different Run must keep every unconfirmed historical row.
    const queuedIDs = new Set(queueQuery.isSuccess ? queueQuery.data.items.map((item) => item.id) : []);
    const messagesInTranscript = new Set<string>();
    // The creation request can reach the queue before its transcript event.
    // Only the original first input belongs to that provisional bubble.
    const first = queueQuery.isSuccess ? queueQuery.data.items.find((item) => item.sequence === 1) : undefined;
    if (first && first.revision === 0 && !first.content_redacted && !messageID &&
      optimistic.some((input) => input.id.startsWith("v2-thread-create-turn-") &&
        messageContentKey(input.text, input) === messageContentKey(first.content, first))) {
      messagesInTranscript.add(first.id);
    }
    const visibleNarrative = narrative.filter((entry) => {
      if (recoveryRepresentsNotice(entry, detailQuery.data?.recovery)) return false;
      const source = entry.kind === "user" ? transcriptSources.get(entry.id) : undefined;
      // The main input stays pending until the whole task commits, including
      // internal tool continuations. Its exact task binding proves it has
      // already started; only inputs still waiting belong solely to the queue.
      if (source?.task && source.task.input_message_id === source.canonical_id) {
        if (source.run_id === queueBinding?.runID && source.durable && !source.provisional && source.source_ref) {
          messagesInTranscript.add(source.source_ref);
        }
        return true;
      }
      return !(source?.source === "operator" && source.kind === "operator_input" && source.status === "pending" &&
        source.durable && !source.provisional && source.run_id === queueBinding?.runID &&
        source.source_ref && queuedIDs.has(source.source_ref) && !messagesInTranscript.has(source.source_ref));
    });
    return { visibleNarrative, messagesInTranscript };
  }, [narrative, optimistic, messageID, detailQuery.data?.recovery, queueBinding?.runID, queueQuery.data, queueQuery.isSuccess, transcriptSources]);
  // Contents the user already submitted: in-flight, just confirmed, or the
  // latest durable user entry. A draft identical to any of these is leftover
  // from a sent message, so the composer offers to clear it before the user
  // accidentally appends a new request to already-submitted text.
  const submissionWorkspaceID = detailQuery.data?.thread.workspace_id ?? "";
  const submittedContents = useMemo(() => {
    const contents = new Set<string>();
    for (const { input, pending } of submissions) if (pending) contents.add(input.content);
    // A request can settle after this component has switched to another Thread.
    if (confirmedSubmission?.threadID === threadID &&
      confirmedSubmission.workspaceID === submissionWorkspaceID) contents.add(confirmedSubmission.content);
    const lastUserEntry = durableNarrative.findLast((entry) => entry.kind === "user");
    if (lastUserEntry?.kind === "user") contents.add(lastUserEntry.text);
    return contents;
  }, [submissions, confirmedSubmission, durableNarrative, threadID, submissionWorkspaceID]);
  const failedSubmissions = submissions.filter(({ pending, error }) => !pending && error);
  const isPaginatingOlder = useCallback(() => olderScrollAnchorRef.current?.threadID === threadID, [threadID]);
  const handleAfterScrollStateChange = useCallback(() => { reportReplyReadingRef.current(); }, []);
  const scrollMemory = useV2ScrollMemory({
    threadID,
    scrollRef,
    entries: visibleNarrative,
    ready: !transcriptQuery.isLoading,
    detailReady: detailQuery.isSuccess,
    revision: `${detailQuery.data?.active_run?.status ?? ""}:${liveSnapshot?.revision ?? ""}`,
    readingHistoryWindow: Boolean(messageID),
    isPaginatingOlder,
    onAfterScrollStateChange: handleAfterScrollStateChange,
  });
  resetScrollMemoryRef.current = scrollMemory.resetToLatest;

  const observedDelivery = useRef("");
  useEffect(() => {
    if (!delivery || !layout.stageWidth || !detailQuery.isSuccess || transcriptQuery.isLoading || transcriptQuery.isError) return;
    const key = JSON.stringify([threadID, delivery.id]);
    if (key === observedDelivery.current) return;
    // A receipt and the approval queue travel independently. A pending
    // decision defers auto-open, but an intentional dismissal still wins.
    if (approvalState || activeRun?.status === "waiting_approval") return;
    observedDelivery.current = key;
    // A mobile dialog would trap focus. Keep its delivery link and the App
    // preview picker available instead. Never displace an ongoing review.
    if (!docked || layout.stageWidth - layout.width < 480 || contextOpen || messageID || !readingEnabled ||
      !scrollMemory.followLatestRef.current || recordsRequested || reviewEntry || detailQuery.data.thread.status !== "active") return;
    const path = delivery.paths.find((file) => /\.html?$/iu.test(file)) ?? delivery.paths[0];
    openWorkspaceFile(threadID, { path, runID: delivery.runID, previewDelivery: delivery.id });
  }, [delivery, threadID, layout.stageWidth, detailQuery.isSuccess, detailQuery.data, transcriptQuery.isLoading,
    transcriptQuery.isError, docked, contextOpen, messageID, readingEnabled, scrollMemory.followLatestRef,
    recordsRequested, reviewEntry, approvalState, activeRun?.status, layout.width]);

  useLayoutEffect(() => {
    const element = scrollRef.current;
    const anchor = olderScrollAnchorRef.current;
    if (!element || transcriptQuery.isLoading || anchor?.threadID !== threadID) return;
    // Streaming can repaint while an older page is still in flight. Keep the
    // anchor until that page actually arrives instead of consuming it early.
    if ((transcriptQuery.data?.pages.length ?? 0) <= anchor.pages) {
      if (transcriptQuery.isFetchNextPageError && !transcriptQuery.isFetchingNextPage) olderScrollAnchorRef.current = null;
      return;
    }
    element.scrollTop = anchor.row?.isConnected && anchor.offset !== undefined
      ? element.scrollTop + anchor.row.getBoundingClientRect().top - anchor.offset
      : anchor.top + (element.scrollHeight - anchor.height);
    olderScrollAnchorRef.current = null;
    scrollMemory.recordProgrammaticScroll(element.scrollTop, scrollMemory.followLatestRef.current);
  }, [visibleNarrative, transcriptQuery.data?.pages.length, transcriptQuery.isLoading,
    transcriptQuery.isFetchNextPageError, transcriptQuery.isFetchingNextPage, threadID, scrollMemory]);

  useLayoutEffect(() => {
    const location = messageID ? `${threadID}:${messageID}` : "";
    if (locatedMessageRef.current?.key === location) return;
    locatedMessageRef.current?.row.classList.remove("is-search-target");
    if (!location) { locatedMessageRef.current = null; return; }
    const row = [...(scrollRef.current?.querySelectorAll<HTMLElement>("[data-message-ids]") ?? [])]
      .find((element) => element.dataset.messageIds?.split(" ").includes(messageID));
    if (!row) return;
    scrollMemory.followLatestRef.current = false;
    row.scrollIntoView?.({ block: "start" });
    row.focus({ preventScroll: true });
    row.classList.add("is-search-target");
    locatedMessageRef.current = { key: location, row };
  }, [threadID, messageID, visibleNarrative, detailQuery.isLoading, scrollMemory.followLatestRef]);

  useEffect(() => {
    setMenuOpen(false);
    setContextOpen(false);
    setCompactPaneOpen(false);
    focusRecordsOnOpen.current = false;
    focusAfterCollapse.current = null;
    setLiveDockWidth(null);
    setReviewFileTarget(undefined);
    setReviewToolTarget(undefined);
    setComposerFocusRequest(null);
    olderScrollAnchorRef.current = null;
  }, [threadID]);
  const reportReplyReading = useV2ReplyReading({ threadID, request: readRequest, reading: replyReading,
    readable: readingEnabled && !messageID && !contextOpen && !modalVisible && !stageFullView,
    ready: detailQuery.isSuccess && !latestTranscriptQuery.isLoading && !latestTranscriptQuery.isError,
    content: visibleNarrative, scroll: scrollRef,
    following: () => scrollMemory.readingThreadRef.current === threadID && scrollMemory.followLatestRef.current && olderScrollAnchorRef.current === null,
    refresh: refreshTranscript });
  reportReplyReadingRef.current = reportReplyReading;
  useEffect(() => {
    if (!reviewEntry || reviewEntry.threadID !== threadID) return;
    setReviewFileTarget(undefined);
    setReviewToolTarget({ runID: reviewEntry.runID, tool: "github-review" });
    reviewReturnFocus.current = reviewTrigger.current;
    openSingletonSurface("review");
    onReviewEntryHandled?.(reviewEntry.requestID);
  }, [openSingletonSurface, reviewEntry?.requestID, threadID]);
  useEffect(() => {
    if (!composerFocusRequest || composerFocusRequest.threadID !== threadID ||
      contextOpen || modalVisible || stageFullView) return;
    const frame = requestAnimationFrame(() => {
      const container = composerContainerRef.current;
      if (container?.dataset.threadId === composerFocusRequest.threadID && !container.hidden) {
        const compact = container.querySelector<HTMLElement>(".v2-composer-compact-trigger");
        const target = compact?.getClientRects().length ? compact
          : container.querySelector<HTMLElement>('textarea, [contenteditable="true"][role="textbox"]');
        target?.focus();
      }
      setComposerFocusRequest((current) => current === composerFocusRequest ? null : current);
    });
    return () => cancelAnimationFrame(frame);
  }, [composerFocusRequest, threadID, contextOpen, modalVisible, stageFullView]);
  useEffect(() => {
    if (!docked || !dockVisible || !fullViewShortcut) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.repeat || event.isComposing || event.keyCode === 229) return;
      if (document.querySelector('[role="dialog"][aria-modal="true"]')) return;
      if (eventShortcut(event) !== fullViewShortcut) return;
      event.preventDefault();
      toggleWorkspaceFullView(threadID);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [docked, dockVisible, fullViewShortcut, threadID]);
  useEffect(() => {
    if (!stageFullView) return;
    if (mainColumnRef.current?.contains(document.activeElement)) {
      workbenchSlot.current?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]')?.focus();
    }
  }, [stageFullView]);
  useEffect(() => {
    if (!menuOpen) return;
    tabbingFromMenu.current = false;
    const actions = conversationMenuItems(menuRef.current);
    (focusLastMenuItem.current ? actions.at(-1) : actions[0])?.focus();
    const closeForOutsideClick = (event: MouseEvent) => {
      const target = event.target;
      if (!(target instanceof Node) || menuRef.current?.contains(target) ||
        menuTriggerRef.current?.contains(target)) return;
      setMenuOpen(false);
    };
    const closeForEscape = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      event.preventDefault();
      event.stopPropagation();
      setMenuOpen(false);
      menuTriggerRef.current?.focus();
    };
    document.addEventListener("click", closeForOutsideClick);
    document.addEventListener("keydown", closeForEscape);
    return () => {
      document.removeEventListener("click", closeForOutsideClick);
      document.removeEventListener("keydown", closeForEscape);
    };
  }, [menuOpen]);

  useLayoutEffect(() => {
    // A full view keeps the header inert until the collapse has actually committed.
    if (!dockVisible && focusAfterCollapse.current) {
      focusAfterCollapse.current.focus();
      focusAfterCollapse.current = null;
    }
    if (!docked) {
      focusRecordsOnOpen.current = false;
      const active = document.activeElement;
      if (workbenchSlot.current?.contains(active) || (dockFocusedBeforeResize.current && active === document.body)) {
        workspaceFocusTarget.current?.focus();
      }
      dockFocusedBeforeResize.current = false;
      return;
    }
    // Tab activation can complete after the action menu has unmounted (IndexedDB).
    if (focusRecordsOnOpen.current && dockVisible && activeWorkspaceTab?.kind === "records") {
      focusRecordsOnOpen.current = false;
      workbenchSlot.current?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]')?.focus();
    }
  }, [docked, dockVisible, activeWorkspaceTab?.kind, menuOpen]);

  useEffect(() => { if (docked) setCompactPaneOpen(false); }, [docked]);

  const handledRecordsRequest = useRef("");
  useEffect(() => {
    if (!recordsRequested) { handledRecordsRequest.current = ""; return; }
    if (!detailQuery.isSuccess || handledRecordsRequest.current === threadID) return;
    handledRecordsRequest.current = threadID;
    openSingletonSurface("records");
    setWorkspaceFullView(threadID, false);
  }, [recordsRequested, detailQuery.isSuccess, threadID, openSingletonSurface]);

  if (detailQuery.isLoading) return <div className="v2-main-loading"><LoaderCircle className="spin" size={20} />
    <span>{t("正在打开对话…", "Opening conversation…")}</span></div>;
  if (detailQuery.isError || !detailQuery.data) return <div className="v2-main-error" role="alert">
    <strong>{t("无法打开对话", "Unable to open conversation")}</strong><span>{t("请检查服务连接，然后重试。已有输入会保留。", "Check the service connection and retry. Your input is kept.")}</span>
    <button className="v2-retry-action" onClick={() => void detailQuery.refetch()} type="button"><RefreshCw aria-hidden="true" size={15} />{t("重新打开", "Reopen")}</button>
    <details><summary><ChevronDown aria-hidden="true" size={14} />{t("查看原因", "Show reason")}</summary>{detailQuery.error instanceof Error
      ? localUIMessage(detailQuery.error.message, t) : t("请求未返回对话数据", "No conversation data returned")}</details></div>;
  const detail = detailQuery.data;
  const currentRun = detail.active_run ?? detail.last_run;
  const stoppedInTranscript = visibleNarrative.findLast((entry) => entry.kind === "user" ||
    (entry.kind === "notice" && entry.stoppedRunID === currentRun.id))?.kind === "notice";
  const stoppedSubmission = (error: unknown) => error instanceof APIRequestError && error.turnFailed &&
    error.code === "CANCELLED" && error.turnFailure?.thread_id === threadID && error.turnFailure.run_id === currentRun.id;
  const stoppedInExecution = !turnSubmitting && (interrupted || stoppedSubmission(failedSubmissions.at(-1)?.error)) &&
    detail.recovery?.run_id !== currentRun.id;
  const submissionNotices = failedSubmissions.filter(({ error }) => !stoppedSubmission(error) && !(error instanceof APIRequestError &&
    error.turnFailed && narrativeRepresentsFailedSubmission(durableNarrative, threadID, error.turnFailure)));
  const canSubmit = client.hasThreadControl && detail.thread.status === "active";
  const checkingSubmission = (input: V2TurnInput, error: unknown) => checking.includes(input.operationKey) ||
    (!observations[input.operationKey] && needsInspection(input, error));
  const submissionBlocked = reconciling || failedSubmissions.some(({ input, error }) => checkingSubmission(input, error)) ||
    executionQuery.data?.state === "stopping" ||
    executionQuery.data?.state === "stop_failed";
  currentRunIDRef.current = currentRun.id;
  const workspace = workspaces.find(({ id }) => id === detail.thread.workspace_id);
  const runActive = executionQuery.data ? executionQuery.data.state !== "idle"
    : Boolean(detail.active_run && ["preparing", "running"].includes(detail.active_run.status));
  const modelActive = Boolean(liveSnapshot) &&
    (publicStream.status === "live" || publicStream.status === "finalizing");
  const working = turnSubmitting || modelActive || (!executionQuery.isError &&
    (executionQuery.data?.state === "running" || executionQuery.data?.state === "stopping"));
  const replyToPinProposal = async (content: string, operationKey: string) => {
    const previous = submissions.find((item) => item.input.operationKey === operationKey)?.input;
    if (previous && previous.content !== content) throw new Error(t("原答复身份与当前内容不一致，请重新读取。", "The original reply identity does not match the current content. Reload it."));
    await submitTrackedTurn(previous ?? { threadID, workspaceID: detail.thread.workspace_id ?? "",
      content, operationKey, createdAt: new Date().toISOString() });
  };
  const canSteer = executionQuery.data?.state === "running" ||
    (!executionQuery.data && detail.active_run?.status === "running");
  const fileReferenceUnavailableReason = currentRun.status === "waiting_approval"
      ? t("当前任务正在等待批准，暂时不能新增文件引用。请先处理待批准的操作。", "This task is awaiting approval. Resolve pending approvals before adding file references.")
      : working || runActive ? modelActive || confirmedExecution?.state === "running" || confirmedExecution?.state === "stopping"
        ? t("项目内文件引用需等执行结束后发送；补充文字和上传附件可以排队。", "Send project file references after execution finishes. Text and uploaded attachments can be queued.")
        : turnSubmitting ? t("消息正在提交，暂时不能新增文件引用。已有输入会保留。", "A message is being submitted. Existing input is kept; file references cannot be added yet.")
          : confirmedExecution?.state === "stop_failed" ? t("停止尚未完成，暂时不能新增文件引用。请先重试停止。", "Stopping has not finished. Retry stopping before adding file references.")
            : t("活动状态尚未确认，暂时不能新增文件引用。已有输入会保留。", "The activity status is not yet confirmed. Existing input is kept; file references cannot be added yet.")
        : undefined;

  const send = async (content: string, files?: V2FileReference[], images?: WorkspaceImageAttachment[], draftVersion?: V2DraftVersion, attachments?: WorkspaceFileAttachment[], mcpReferences?: MCPDraftReference[]) => {
    const fingerprint = submissionFingerprint({ content, files, images, attachments, mcpReferences });
    let replaced = submissions.findLast(({ error }) => v2TurnOutcomeKnown(error))?.input.operationKey;
    // The user's new request waits for unknown earlier submissions to settle.
    // Confirmation uses the original payload and key, never the edited draft.
    for (const { input } of submissions.filter(({ error }) => error && !v2TurnOutcomeKnown(error))) {
      const sameIntent = submissionFingerprint(input) === fingerprint;
      // This next request is not in the mutation cache yet. The preceding one
      // records edits even if the user leaves this Thread and comes back.
      const revision = input.memoryDraft?.revision;
      const outcome = await confirmSubmission(input);
      if (memoryDraft && input.memoryDraft?.revision !== revision) memoryDraft.revision++;
      if (outcome === "accepted" && sameIntent) return;
      if (outcome === "rejected") replaced = input.operationKey;
      if (outcome === "unresolved") {
        if (recovery) {
          if (sameIntent) { await submitTrackedTurn(input); return; }
          throw new V2SubmissionError(input, new Error(t("请先核对或重发原消息。新草稿已保留。", "The original submission is unconfirmed. Your new draft is kept; check or retry the original message first.")));
        }
        replaced = input.operationKey;
      }
    }
    if (managedDraft && draftVersion) assertV2DraftVersion(managedDraft, draftVersion,
      { text: draft ?? content, files: files ?? [], images: images ?? [], attachments, mcpReferences });
    const operationKey = `v2-thread-turn-${globalThis.crypto.randomUUID()}`;
    const input: V2TurnInput = { threadID, workspaceID: detail.thread.workspace_id ?? "", content,
      ...(draft !== undefined ? { draft } : {}),
      ...(memoryDraft ? { memoryDraft } : {}),
      operationKey, createdAt: new Date().toISOString(), ...(files?.length ? { files } : {}),
      ...(images?.length ? { images } : {}),
      ...(attachments?.length ? { attachments } : {}),
      ...(mcpReferences?.length ? { mcpReferences } : {}),
      ...(draftVersion ? { draftVersion } : {}),
      ...(replaced ? { replacesOperationKey: replaced } : {}) };
    trackApplicationPreviewSubmission(queryClient, input, "submitting", undefined, true);
    try {
      await submitTrackedTurn(input);
      // Remember the accepted payload: once the settled mutation leaves the
      // cache, a matching leftover draft is still recognized as submitted.
      setConfirmedSubmission(input);
    } catch (error) {
      // The client validates this sealed reference against this request's Thread.
      // Its input was committed even though execution failed. Let the Composer
      // retire only this submitted draft/files; the failed mutation and durable
      // explanation stay visible. Original-key confirmations use the path above.
      if (hasSealedTurnFailure(error, input.threadID)) { setConfirmedSubmission(input); return; }
      throw new V2SubmissionError(input, error);
    }
  };

  const loadOlderTranscript = async () => {
    const element = scrollRef.current;
    const top = element?.getBoundingClientRect().top ?? 0;
    const row = element ? Array.from(element.querySelectorAll<HTMLElement>(".v2-narrative > li"))
      .find((candidate) => { const rect = candidate.getBoundingClientRect(); return rect.height > 0 && rect.bottom > top; }) : undefined;
    const anchor = element ? { threadID, height: element.scrollHeight, top: element.scrollTop,
      pages: transcriptQuery.data?.pages.length ?? 0, row,
      offset: row?.getBoundingClientRect().top } : null;
    olderScrollAnchorRef.current = anchor;
    try {
      await transcriptQuery.fetchNextPage();
    } catch {
      if (olderScrollAnchorRef.current === anchor) olderScrollAnchorRef.current = null;
    }
  };

  const agentActivity = projectAgentActivity({ threadID, runID: detail.active_run?.id,
    runStatus: currentRun.status, approvalVisible: Boolean(approvalState), archived: detail.thread.status !== "active",
    execution: executionQuery.data, executionReadable: client.hasThreadExecutionRead === true,
    executionError: executionQuery.isError, submitting: turnSubmitting, reconciling,
    snapshot: liveSnapshot, streamStatus: publicStream.status,
    progressError: progressStopped ? "stopped" : progressRetrying && delayedRunID === streamRunID ? "reconnecting" : undefined,
    transcript: transcriptQuery.isError && !transcriptQuery.isFetchNextPageError ? [] : transcriptItems }, t);
  const appendDraftAndReveal = (content: string) => {
    if (content) onDraftChange?.(visibleDraft?.trim() ? `${visibleDraft}\n\n${content}` : content);
    setContextOpen(false);
    if (!docked) {
      setCompactPaneOpen(false);
      collapseWorkspacePanel(threadID);
    } else if (workspaceState.fullView) {
      setWorkspaceFullView(threadID, false);
    }
    focusComposer();
  };
  const addReviewComment = (content: string): ReviewCommentResult => {
    if (managedDraft) return appendReviewComment(managedDraft, content, submissions);
    const current = composeTarget.current;
    if (!current.onDraftChange) return "blocked";
    const next = current.visibleDraft ? `${current.visibleDraft}\n\n${content}` : content;
    current.onDraftChange(next, current.draft);
    composeTarget.current = { ...current, draft: next, visibleDraft: next };
    return "added";
  };
  const handleCollapseWorkspace = () => {
    if (docked && workbenchSlot.current?.contains(document.activeElement)) {
      focusAfterCollapse.current = workspaceFocusTarget.current;
    }
    setCompactPaneOpen(false);
    collapseWorkspacePanel(threadID);
  };
  const handlePreviewStartRequest = () => {
    if (!onDraftChange) return;
    const previousRequest = previewRequest.data;
    const request = previousRequest && ["draft", "rejected"].includes(previousRequest.phase)
      ? previousRequest.request : applicationPreviewStartRequest(t);
    if (!visibleDraft?.includes(request)) appendDraftAndReveal(request);
    else appendDraftAndReveal("");
    queryClient.setQueryData<ApplicationPreviewRequest>(applicationPreviewRequestKey(threadID), {
      request, phase: "draft",
    });
  };
  const renderWorkspaceDock = (isDocked: boolean, isVisible: boolean) => {
    const dock = <V2WorkspaceDock
      canQuote={Boolean(onDraftChange)}
      canRequestPreviewStart={Boolean(onDraftChange)}
      client={client}
      currentRunID={currentRun.id}
      delivery={delivery}
      fileView={fileView}
      detail={detail}
      docked={isDocked}
      fullViewShortcutLabel={fullViewShortcutLabel}
      layout={layout}
      key={threadID}
      onAddComment={onDraftChange ? addReviewComment : undefined}
      onCollapse={handleCollapseWorkspace}
      onOpenWorktree={onOpenWorktree}
      onRequestChange={appendDraftAndReveal}
      onRequestPreviewStart={handlePreviewStartRequest}
      onLiveWidthChange={setLiveDockWidth}
      onReturnToDraft={() => appendDraftAndReveal("")}
      onToggleFullView={() => toggleWorkspaceFullView(threadID)}
      panelVisible={isVisible}
      previewStartRequest={previewRequest.data}
      returnFocusRef={workspaceFocusTarget}
      reviewFileTarget={reviewFileTarget}
      reviewMemoryRef={reviewMemoryRef}
      onOpenRecordRun={onOpenTool ? () => onOpenTool("run", currentRun.id) : undefined}
      onOpenRecordUIEvidence={onOpenTool ? () => onOpenTool("run", currentRun.id, "ui-evidence") : undefined}
      recordsContent={<>
        {!transcriptQuery.isLoading && <V2LazySurface loadingText={t("正在加载执行记录…", "Loading execution records…")}
          errorLabel={t("执行记录", "Execution records")} resetKey={threadID} onDismiss={handleCollapseWorkspace}>
          <V2ExecutionRecords client={client} key={threadID} detail={detail} execution={confirmedExecution} threadID={threadID} durableItems={transcriptItems}
            liveSnapshot={liveSnapshot} liveStatus={publicStream.status}
            hasOlder={Boolean(transcriptQuery.hasNextPage)} isFetchingOlder={transcriptQuery.isFetchingNextPage}
            onLoadOlder={() => void loadOlderTranscript()} />
        </V2LazySurface>}
      </>}
      reviewToolTarget={reviewToolTarget}
      state={workspaceState}
      threadID={threadID}
      working={working}
      workspaceName={workspace?.name ?? t("本地工作区", "Local workspace")}
    />;
    return <StaticPreviewVisibility.Provider value={setStaticPreviewVisible}>{dock}</StaticPreviewVisibility.Provider>;
  };
  const singlePreview = delivery?.paths.length === 1 ? delivery.paths[0] : undefined;
  const showingDelivery = workspaceVisible && staticPreviewVisible && activeWorkspaceTab?.kind === "file" &&
    activeWorkspaceTab.path === singlePreview && (activeWorkspaceTab.runID || currentRun.id) === delivery?.runID;
  const taskNavigation = (
    <nav key="task-navigation" className="v2-task-navigation" aria-label={t("任务工作区", "Task workspace")}>
      <SegmentedControl className="v2-task-workbench" role="group" aria-label={t("对话与工作台", "Conversation and workbench")}>
        <button aria-pressed={!workspaceVisible && !contextOpen}
          onClick={() => {
            const showConversation = () => {
              setContextOpen(false);
              setCompactPaneOpen(false);
              collapseWorkspacePanel(threadID);
            };
            if (modalVisible || (workspaceVisible && activeWorkspaceTab?.kind === "file")) leaveFileEdit(showConversation);
            else showConversation();
          }} title={t("对话", "Conversation")} type="button"><MessagesSquare size={16} aria-hidden="true" /><span className="v2-task-nav-label">{t("对话", "Conversation")}</span></button>
        <button aria-label={t("工作区文件", "Workspace files")} aria-pressed={workspaceVisible && activeWorkspaceTab?.kind === "file" && !showingDelivery} onClick={() => {
          if (showingDelivery && singlePreview) {
            openFile({ path: singlePreview, runID: delivery?.runID, triggerElement: fileTrigger.current, view: "source" });
            return;
          }
          setContextOpen(false);
          fileReturnFocus.current = fileTrigger.current;
          if (docked) {
            if (workspaceVisible && activeWorkspaceTab?.kind === "file") {
              leaveFileEdit(() => toggleWorkspaceFiles(threadID, currentRun.id));
              return;
            }
            toggleWorkspaceFiles(threadID, currentRun.id);
            return;
          }
          if (modalVisible && activeWorkspaceTab?.kind === "file") {
            leaveFileEdit(() => {
              setCompactPaneOpen(false);
              collapseWorkspacePanel(threadID);
            });
            return;
          }
          focusWorkspaceFiles(threadID, currentRun.id);
          setCompactPaneOpen(true);
        }} ref={fileTrigger} title={t("工作区文件", "Workspace files")} type="button"><FolderTree aria-hidden="true" size={16} /><span className="v2-task-nav-label">{t("文件", "Files")}</span></button>
        <button aria-label={t("终端", "Terminal")} aria-pressed={workspaceVisible && activeWorkspaceTab?.kind === "terminal"} title={terminalAvailable ? t("打开任务终端", "Open task terminal") : t("桌面终端仅在桌面端可用", "The terminal is available in the desktop app")} onClick={() => {
          terminalReturnFocus.current = terminalTrigger.current;
          toggleSingletonSurface("terminal");
        }} ref={terminalTrigger} type="button"><SquareTerminal aria-hidden="true" size={16} /><span className="v2-task-nav-label">{t("终端", "Terminal")}</span></button>
        {desktopSharedBrowserEnabled() && <button aria-label={t("浏览器", "Browser")} aria-pressed={workspaceVisible && activeWorkspaceTab?.kind === "browser"} onClick={() => toggleSingletonSurface("browser")}
          ref={browserTrigger} title={t("浏览器", "Browser")} type="button"><Globe aria-hidden="true" size={16} /><span className="v2-task-nav-label">{t("浏览器", "Browser")}</span></button>}
        <button aria-label={t("应用预览", "App preview")} aria-pressed={showingDelivery || (workspaceVisible && activeWorkspaceTab?.kind === "preview")} onClick={(event) => {
          if (showingDelivery) {
            leaveFileEdit(handleCollapseWorkspace);
          } else if (singlePreview && !(workspaceVisible && activeWorkspaceTab?.kind === "preview")) {
            openFile({ path: singlePreview, runID: delivery?.runID, triggerElement: event.currentTarget, view: "preview" });
          } else toggleSingletonSurface("preview");
        }}
          ref={previewTrigger} title={t("应用预览", "App preview")} type="button"><PanelTop aria-hidden="true" size={16} /><span className="v2-task-nav-label">{t("预览", "Preview")}</span></button>
        <button aria-label={t("审阅改动", "Review changes")} aria-pressed={workspaceVisible && activeWorkspaceTab?.kind === "review"} onClick={() => {
          setReviewFileTarget(undefined);
          setReviewToolTarget(undefined);
          reviewReturnFocus.current = reviewTrigger.current;
          toggleSingletonSurface("review");
        }} ref={reviewTrigger} title={t("改动与交付", "Changes and delivery")} type="button"><FileDiff aria-hidden="true" size={16} /><span className="v2-task-nav-label">{t("改动", "Changes")}</span></button>
      </SegmentedControl>
    </nav>
  );
  return <section className="v2-conversation" ref={layout.stageRef}>
    <div className={`v2-conversation-stage${stageFullView ? " is-full-view" : ""}`}>
    <div className="v2-conversation-main-column" ref={mainColumnRef} aria-hidden={stageFullView || undefined} inert={stageFullView}>
    <header className="v2-conversation-header">
      <div className="v2-chat-heading"><MessageSquare aria-hidden="true" size={16} /><h1 title={detail.thread.title}>{threadDisplayTitle(detail.thread, detail.mission?.goal)}</h1></div>
      {taskNavigation}
      <div className="v2-header-actions">
        <button aria-expanded={menuOpen} aria-haspopup="menu" aria-label={t("对话操作", "Conversation actions")}
          onClick={() => { focusLastMenuItem.current = false; setMenuOpen((value) => !value); }}
          onKeyDown={(event) => {
            if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
            event.preventDefault();
            focusLastMenuItem.current = event.key === "ArrowUp";
            setMenuOpen(true);
          }} ref={menuTriggerRef} title={t("对话操作", "Conversation actions")} type="button">
          <Ellipsis aria-hidden="true" size={18} />
        </button>
        {menuOpen && <div aria-label={t("对话操作", "Conversation actions")} className="v2-thread-menu" ref={menuRef} role="menu"
          onBlur={(event) => {
            if (!event.currentTarget.contains(event.relatedTarget) &&
              (event.relatedTarget !== menuTriggerRef.current || tabbingFromMenu.current)) setMenuOpen(false);
          }}
          onKeyDown={(event) => {
            if (event.key === "Tab") { tabbingFromMenu.current = true; return; }
            if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return;
            event.preventDefault();
            const items = conversationMenuItems(event.currentTarget);
            const current = items.indexOf(document.activeElement as HTMLButtonElement);
            const next = event.key === "Home" ? 0 : event.key === "End" ? items.length - 1
              : (current + (event.key === "ArrowDown" ? 1 : -1) + items.length) % items.length;
            items[next]?.focus();
          }}>
          <button disabled={detail.thread.status !== "active" || !client.hasThreadControl} onClick={() => {
            setMenuOpen(false);
            menuTriggerRef.current?.focus();
            onArchive(detail.thread);
          }} role="menuitem" tabIndex={-1} type="button">
            <Archive aria-hidden="true" size={15} />{t("归档对话", "Archive conversation")}</button>
          <button onClick={() => { setMenuOpen(false); setExportThreadID(threadID); }} role="menuitem" tabIndex={-1} type="button">
            <Download aria-hidden="true" size={15} />{t("导出对话", "Export conversation")}</button>
          {singlePreview && <button onClick={() => {
            setMenuOpen(false); menuTriggerRef.current?.focus(); openSingletonSurface("preview");
          }} role="menuitem" tabIndex={-1} type="button">
            <PanelTop aria-hidden="true" size={15} />{t("其他预览与服务", "Other previews and services")}</button>}
          <button onClick={() => {
            setMenuOpen(false); setContextOpen(true);
          }} role="menuitem" tabIndex={-1} type="button"><BookOpen aria-hidden="true" size={15} />{t("查看上下文", "View context")}</button>
          <button onClick={() => {
            setMenuOpen(false); menuTriggerRef.current?.focus(); openSingletonSurface("records");
          }} role="menuitem" tabIndex={-1} type="button">
            <Microscope aria-hidden="true" size={15} />{t("执行记录", "Execution records")}</button>
        </div>}
      </div>
    </header>
    <div className="v2-conversation-viewport">
    <div className="v2-conversation-scroll" ref={scrollRef} onScroll={scrollMemory.onScroll}>
      <div className="v2-conversation-content">
        {messageID && <p className="v2-notice v2-message-location" role="status">
          {t("正在查看搜索命中的消息及更早记录。", "Viewing the matching message and earlier history.")}
          <button type="button" onClick={returnToLatestMessage}>{t("返回最新消息", "Back to latest messages")}</button>
        </p>}
        {detail.thread.status === "archived" && <p className="v2-notice" role="status">
          {t("此对话已归档，仍可查看记录。请在设置的「已归档的聊天」中取消归档后继续发送。", "This conversation is archived. You can still view its history. Unarchive it in Settings → Archived chats to continue sending messages.")}
        </p>}
        {transcriptQuery.isLoading && <div className="v2-transcript-loading"><LoaderCircle className="spin" size={16} />
          {t("正在整理工作记录…", "Preparing work history…")}</div>}
        {transcriptQuery.hasNextPage && <div className="v2-transcript-loading">
          <button className="v2-composer-chip" disabled={transcriptQuery.isFetchingNextPage}
            onClick={() => void loadOlderTranscript()} type="button">
            {transcriptQuery.isFetchingNextPage
              ? <><LoaderCircle aria-hidden="true" className="spin" size={16} />{t("正在加载更早记录…", "Loading earlier history…")}</>
              : t("加载更早记录", "Load earlier history")}
          </button>
        </div>}
        {transcriptQuery.isFetchNextPageError && <div className="v2-notice tone-warning" role="alert">
          {t("更早的工作记录加载失败，请重试。", "Earlier work history failed to load. Please retry.")}
        </div>}
        {transcriptQuery.isError && !transcriptQuery.isFetchNextPageError && <div className="v2-notice tone-warning" role="alert">
          {t("工作记录加载失败，任务结果尚待核对。请重新读取记录。", "Work history failed to load. Reload it to confirm the task result.")}
          <button onClick={() => void transcriptQuery.refetch()} type="button">{t("重试工作记录", "Retry work history")}</button>
        </div>}
        {!client.hasThreadExecutionRead && <div className="v2-notice" role="status">
          {t("当前连接不提供 Agent 活动状态。对话与工作记录仍可查看。", "Agent activity is unavailable for this connection. Conversation and work history remain available.")}
        </div>}
        {executionQuery.isError && <div className="v2-notice tone-warning" role="alert">
          {t("Agent 的当前活动尚待确认。请刷新执行状态；已有对话内容仍可查看。", "Agent activity is not yet confirmed. Refresh execution status; existing conversation content remains available.")}
          <button onClick={() => void executionQuery.refetch()} type="button">{t("刷新执行状态", "Refresh execution status")}</button>
        </div>}
        {!transcriptQuery.isLoading && !transcriptQuery.isError && narrative.length === 0 && <div className="v2-transcript-empty">
          <MessageSquare aria-hidden="true" size={19} /><p>{detail.thread.status === "archived"
            ? t("此归档对话没有公开进展记录。", "This archived conversation has no public progress history.") : t("还没有消息。", "No messages yet.")}</p></div>}
        <V2Narrative client={client} entries={visibleNarrative} locatedMessageID={messageID} threadID={threadID} workspaceID={detail.thread.workspace_id ?? ""} onOpenFile={openFile}
          onBranch={client.hasThreadControl && onBranchCreated ? branchReply : undefined} onOpenThread={onOpenThread}
          onCompose={client.hasThreadControl && onDraftChange && detail.thread.status !== "archived" ? composeMessage : undefined} />
        {submissionNotices.map(({ input, error }) =>
          <V2SubmissionNotice key={input.operationKey} error={error} observation={observations[input.operationKey]}
            busy={turnSubmitting || submissionBlocked} checking={checkingSubmission(input, error)}
            onCheck={!v2TurnOutcomeKnown(error) && (recovery || canSubmit) ? () => {
              void confirmSubmission(input).then((outcome) => {
                if (outcome !== "unresolved" && document.activeElement === document.body) focusComposer();
              }).catch(() => undefined);
            } : undefined}
            onResume={recovery && canSubmit && !v2TurnOutcomeKnown(error) ? () => {
              void submitTrackedTurn(input).then(() => {
                if (!managedDraft && !input.draftVersion && draft === (input.draft ?? input.content)) onDraftChange?.("", draft);
                if (document.activeElement === document.body) focusComposer();
              }).catch(() => undefined);
            } : undefined}
            append={Boolean(visibleDraft?.trim())}
            onRestore={canSubmit && onDraftChange && input.content.trim() && visibleDraft?.trim() !== input.content.trim()
              ? () => appendDraftAndReveal(input.content) : undefined} />)}
        {detail.active_run && <div className="v2-command-approvals">
          <ControlledCommandProposalPanel client={client} runID={currentRun.id} threadID={threadID} />
          <HostCommandProposalPanel client={client} runID={currentRun.id} threadID={threadID} />
        </div>}
      </div>
    </div>
    {!messageID && !transcriptQuery.isLoading && <V2NavigatorRail
      entries={visibleNarrative}
      scrollRef={scrollRef}
      scopeRef={mainColumnRef}
      enabled={!contextOpen && !modalVisible && !stageFullView}
      onJumpToEntry={(entryKey, _stop, nextScrollTop) => {
        const scroller = scrollRef.current;
        if (!scroller) return;
        const top = nextScrollTop ?? scroller.scrollTop;
        const atBottom = scroller.scrollHeight - scroller.clientHeight - top <= 48;
        scrollMemory.recordProgrammaticScroll(top, atBottom, atBottom ? null : entryKey, 12);
        reportReplyReading();
      }}
    />}
    {scrollMemory.showScrollToBottom && <button
      className={`v2-jump-latest${scrollMemory.isUnreadAnchored ? " has-unread" : ""}`}
      onClick={scrollMemory.jumpToBottom}
      type="button"
    >
      <span>{scrollMemory.isUnreadAnchored ? t("↓ 跳至最新", "↓ Jump to bottom") : t("↓ 回到底部", "↓ Scroll to bottom")}</span>
      {scrollMemory.unreadCount > 0 && <span className="v2-jump-latest-badge" data-testid="scroll-unread-badge">{scrollMemory.unreadCount}</span>}
    </button>}
    </div>
    <div className="v2-composer-dock">
      {(agentActivity || currentRun.status === "paused") && <div className="v2-composer-status">
      <V2AgentActivity activity={agentActivity} />
      {currentRun.status === "paused" && <V2PausedThreadControl client={client} threadID={threadID} runID={currentRun.id} />}
      </div>}
      {previewRequest.data && <p className="v2-composer-caption" role={previewRequest.data.phase === "failed" ? "alert" : "status"}>
        {applicationPreviewRequestCopy(previewRequest.data, !previewServices.isError && Boolean(previewRequest.data.runID &&
          previewRequest.data.messageID && previewServices.data?.services.some((service) =>
            service.run_id === previewRequest.data?.runID && service.source_message_id === previewRequest.data?.messageID)), t)}
        <button onClick={() => openSingletonSurface("preview")} type="button">{t("查看应用服务", "View app services")}</button>
      </p>}
      {managedDraft && <V2DraftConflict key={threadID} client={client} workspaceID={detail.thread.workspace_id ?? ""}
        state={managedDraft.state} onResolve={(token, ref) => { managedDraft.document.resolve(managedDraft.scope, token, ref); }} />}
      {stopAction?.unconfirmed && <p className="v2-composer-caption" role="alert">
        {t("停止请求未确认，请刷新执行状态后重试。", "The stop request is unconfirmed. Refresh execution status before retrying.")}
      </p>}
      {executionQuery.data?.state === "stop_failed" && <p className="v2-composer-caption" role="alert">
        {t("停止尚未完成。请重试停止，确认后再发送；已受理的要求会保留。", "Stopping has not finished. Retry stopping and confirm before sending. Accepted instructions are kept.")}
      </p>}
      {reconciling && <p className="v2-composer-caption" role="status">{t("正在核对上次提交…", "Checking the last submission…")}</p>}
      {detail.recovery && <V2ThreadRunRecovery recovery={detail.recovery}
        approvalSaved={narrative.some((entry) => recoveryRepresentsNotice(entry, detail.recovery))} />}
      <p className={stoppedInExecution && !stoppedInTranscript ? "v2-composer-caption" : "sr-only"}
        role="status" aria-live="polite" aria-atomic="true">
        {stoppedInExecution || stoppedInTranscript ? t("已停止", "Stopped") : null}
      </p>
      <div className="v2-queue-composer-stack">
      {queuePanelBinding && <V2QueuedMessages client={client} {...queuePanelBinding} recoveryOnly={!queueBinding} running={working || runActive}
        messagesInTranscript={messagesInTranscript}
        canPromote={client.hasThreadExecutionRead === true
          ? executionQuery.isSuccess && executionQuery.data.state === "running" &&
            executionQuery.data.execution_id === queueQuery.data?.execution_id
          : !executionQuery.isError && canSteer} />}
      {detail.thread.status === "active" && <div className="v2-approval-dock" key={threadID}>
        {client.hasControl && <V2ThreadPinPrompt client={client} threadID={threadID}
          paused={working || Boolean(pendingApproval) || contextOpen || modalVisible || stageFullView || menuOpen}
          onReply={replyToPinProposal} onClose={focusComposer} />}
        <ThreadQuestionCards client={client} threadID={threadID} working={working} runStatus={currentRun.status} />
        {activeRun && <Fragment key={activeRun.id}>
          <MCPInputCards client={client} runID={activeRun.id} />
          <V2ApprovalCards key={activeRun.id} client={client} runID={activeRun.id} threadID={threadID}
            onReviewFile={(target, trigger) => {
              reviewReturnFocus.current = trigger; setReviewToolTarget(undefined); setReviewFileTarget(target); openSingletonSurface("review");
            }} />
        </Fragment>}
      </div>}
      <div className="v2-shared-composer" ref={composerContainerRef} data-thread-id={threadID}>
      <V2Composer client={client} disabled={!canSubmit}
        submitDisabled={submissionBlocked}
        draft={draft} onDraftChange={onDraftChange}
        onStartNextMessage={!managedDraft && working && draft && onDraftChange && submittedContents.has(draft.trim())
          ? () => onDraftChange("") : undefined}
        onStop={stopAction?.request} stopState={stopAction?.state}
        threadControls={(hasUnsentDraft) => <V2ThreadPlanControl client={client} threadID={threadID} runID={currentRun.id}
          active={detail.thread.status === "active"} working={working || turnSubmitting || reconciling}
          hasUnsentDraft={hasUnsentDraft}
          onRequestChange={appendDraftAndReveal} />}
        confirmedSubmission={confirmedSubmission}
        presentedSubmissionErrors={failedSubmissions.map(({ input }) => input)}
        fileReferenceUnavailableReason={fileReferenceUnavailableReason}
        key={threadID}
        onManageModels={onManageModels} onSubmit={send} onWorkspaceChange={() => undefined}
        placeholder={t("输入消息…", "Type a message…")} runActive={runActive}
        runID={currentRun.id} threadID={threadID} workspaceID={detail.thread.workspace_id ?? ""}
        workspaces={workspaces} />
      <V2ComposerStats key={`statistics:${threadID}`} statistics={detail.statistics} />
      </div>
      </div>
    </div>
    </div>
    {!modalVisible && <div
      aria-hidden={!dockVisible}
      className={`v2-workbench-slot${dockVisible ? " is-open" : ""}`}
      data-resizing={liveDockWidth !== null || undefined}
      id={`v2-workbench-slot-${threadID.replace(/[^a-zA-Z0-9_-]/gu, "-")}`}
      inert={!dockVisible}
      ref={workbenchSlot}
      style={{ "--v2-workbench-width": `${layout.width}px` } as CSSProperties}
    >
      {hasWorkspaceTabs && renderWorkspaceDock(true, dockVisible)}
    </div>}
    </div>
    {contextOpen && <V2ThreadContext client={client} threadID={threadID} detail={detail}
      onReply={replyToPinProposal}
      onOpenRecovery={onOpenTool ? (pane) => { setContextOpen(false); onOpenTool("run", currentRun.id, pane); } : undefined}
      onOpenSession={onOpenTool && currentRun.session_id ? () => { setContextOpen(false); onOpenTool("session", currentRun.session_id); } : undefined}
      onClose={() => setContextOpen(false)} onRequestChange={appendDraftAndReveal} returnFocusRef={menuTriggerRef} />}
    {modalVisible && renderWorkspaceDock(false, true)}
    {exportThreadID === threadID && <V2ThreadExport key={threadID} client={client} threadID={threadID} title={detail.thread.title}
      returnFocusRef={menuTriggerRef} onClose={() => setExportThreadID(null)} />}
  </section>;
}
