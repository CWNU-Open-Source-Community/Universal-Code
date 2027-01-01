import { lazy, useEffect, useLayoutEffect, useMemo, useRef, useState, type RefObject } from "react";
import { QueryClient, QueryClientProvider, useInfiniteQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { Brain, SlidersHorizontal, Sparkles } from "lucide-react";
import { UniversalCodeBrand } from "../components/universal-code-brand";
import { useUniversalCodeTheme } from "../lib/appearance";
import { desktopBridgeAvailable } from "../lib/desktop-bridge";
import { APIRequestError, type APIClient } from "../api/client";
import type { ProviderDefinitionView, TaskBudgetSettings, ThreadDetailView, ThreadSearchResultView, ThreadView, WorkspaceView } from "../api/types";
import { normalizedTaskBudget } from "../api/task-configuration";
import { useConnectionStore } from "../state/connection";
import { V2Composer, v2ComposerNotSubmitted } from "./components/composer";
import type { V2PendingModelRoute } from "./components/model-route-control";
import { V2ApprovalModeControl } from "./components/approval-mode-control";
import type { ExecutionApprovalMode } from "./components/approval-mode-contract";
import { applyCreationApproval } from "./creation-approval";
import { v2FileReferenceKey, type V2FileReference } from "./components/file-context";
import { V2Conversation } from "./components/conversation";
import { V2ConfirmDialog } from "./components/dialog";
import { V2LazySurface } from "./components/lazy-surface";
import type { HistoryRecordPosition } from "./components/history-record-browser";
import type { V2NetworkMode } from "./components/network-scope-control";
import { settingsCategory } from "./settings-navigation";
import { V2SettingsSidebar, V2Sidebar, type V2SettingsSection } from "./components/sidebar";
import { V2SidebarLayout } from "./components/sidebar-layout";
import { GlassRail } from "./components/navigator-rail-dock";
import { V2Titlebar } from "./components/titlebar";
import { useV2Client } from "./client-session";
import { v2QueryKeys } from "./query-keys";
import { useV2ThreadUnread } from "./use-thread-unread";
import { registerV2RecoveredTurn, useV2RestoreTurns, useV2ThreadTurn, v2TurnFailed } from "./use-thread-turn";
import { ProjectDialog, V2WorkspaceStart } from "./components/workspace-start";
import { useV2Navigation, type V2RunPane } from "./navigation";
import { readDensity } from "../lib/ui-density";
import { useLocale, type LocaleText } from "../lib/locale";
import { V2PersistenceConflicts, V2RecoveryProvider, useV2PersistentState, useV2PersistenceWarning, useV2RecoveryStore } from "./recovery-storage";
import { useV2Drafts, validRecoveryTurn } from "./recovery-session";
import { readV2Route } from "./navigation";
import { useV2CreationRecovery } from "./recovery-creation";
import type { WorkspaceImageAttachment } from "../api/image-attachments";
import { mcpReferenceIdentities, type MCPDraftReference } from "../api/mcp-references";
import { v2MCPReferenceKey } from "./components/mcp-reference-picker";
import { fileAttachmentIdentities, type WorkspaceFileAttachment } from "../api/file-attachments";
import { v2AttachmentImportKey, v2AttachmentReferenceKey } from "./attachment-keys";
import { v2ImageReferenceKey } from "./components/image-input";
import { assertV2DraftVersion, getV2DraftDocument, readV2Draft, requireV2DraftVersion, useV2DraftDocument, v2DraftScope } from "./draft-context";
import type { V2DraftVersion } from "./draft-version";
import type { TaskReviewToolMemory } from "./components/task-review-tools";
import { V2DraftConflict } from "./components/draft-conflict";
import { FileEditDraftProvider } from "../components/file-edit-drafts";
import { V2PhasePicker, type V2WorkPhase } from "./components/phase-picker";
import { useV2DraftTaskConfiguration } from "./draft-task-configuration";
import { submitSkillChoice, type ProjectSkillChoice } from "../api/project-skills";
import { useV2WebAccessDefaults } from "./web-access-defaults";
import { useProjectlessWorkspace } from "./projectless-workspace";
import { threadProjectID } from "./components/thread-project-dialog";
import { useChatShortcuts } from "./chat-preferences";
import { useCompactWorkbench } from "./use-compact-workbench";
import { V2DraftBrowserWorkspace } from "./components/draft-browser-workspace";
import { adoptDraftSharedBrowser, bindDraftSharedBrowser } from "./shared-browser-session";

type CreationAttempt = Map<string, { operationID: string; approvalMode?: ExecutionApprovalMode; approvalRevision: number }>;
type NewThreadOptions = { networkMode: V2NetworkMode; allowedTargets: string[];
  modelRoute: V2PendingModelRoute | null };
import "./styles.css";
import "./shared-shell.css";
import "./mist.css";
import "./sketchbook.css";
import "./components/sketchbook-surfaces.css";
import "./components/glass-conversation.css";
import "./components/glass-surfaces.css";

const V2Settings = lazy(() => import("./components/settings").then((module) => ({
  default: module.V2Settings,
})));
const V2HistoryPage = lazy(() => import("./components/history-page").then((module) => ({ default: module.V2HistoryPage })));
const V2RunDetailsPage = lazy(() => import("./components/run-details-page").then((module) => ({ default: module.V2RunDetailsPage })));
const V2SessionDetailsPage = lazy(() => import("./components/session-details-page").then((module) => ({ default: module.V2SessionDetailsPage })));
const V2AutomationsPage = lazy(() => import("./components/automations-page").then((module) => ({ default: module.V2AutomationsPage })));

function NewConversation({ client, workspaces, workspaceID, projectID, workspaceNotice, onWorkspaceChange, onCreated,
  onTurnSuccess, onManageModels, onOpenTaskConfiguration, onOpenWebSettings, onBrowserAdoptionFailed, phase, onPhaseChange, budget, configurationValid, webAccessValid, projectSkills,
  draft: legacyDraft, onDraftChange: legacyDraftChange, creationAttemptRef, options, onOptionsChange, moreProjects, onImported }: {
  client: APIClient;
  workspaces: WorkspaceView[];
  workspaceID: string;
  projectID?: string;
  workspaceNotice?: React.ReactNode;
  onWorkspaceChange: (workspaceID: string) => void;
  onImported: (workspace: WorkspaceView, currentDraft?: string) => void;
  onCreated: (thread: ThreadView, submittedDraft: string, files: V2FileReference[], images?: WorkspaceImageAttachment[], version?: V2DraftVersion, attachments?: WorkspaceFileAttachment[], shouldOpen?: boolean, mcpReferences?: MCPDraftReference[]) => void;
  onTurnSuccess: (threadID: string, submittedDraft: string) => void;
  onManageModels: (prepareForDraft?: boolean) => void;
  onOpenTaskConfiguration: () => void;
  onOpenWebSettings: () => void;
  onBrowserAdoptionFailed: (threadID: string) => void;
  phase: V2WorkPhase;
  onPhaseChange: (phase: V2WorkPhase) => void;
  budget?: TaskBudgetSettings;
  configurationValid: boolean;
  webAccessValid: boolean;
  projectSkills?: ProjectSkillChoice;
  draft: string;
  onDraftChange: (content: string, expected?: string) => void;
  creationAttemptRef: RefObject<CreationAttempt>;
  options: NewThreadOptions;
  onOptionsChange: (options: NewThreadOptions) => void;
  moreProjects?: React.ReactNode;
}) {
  const { t } = useLocale();
  const theme = useUniversalCodeTheme();
  const toolsBelow = theme === "sketchbook" || theme === "glass";
  const queryClient = useQueryClient();
  const turn = useV2ThreadTurn(client);
  const recovery = useV2RecoveryStore();
  const activeRef = useRef(true);
  const workspaceRef = useRef(workspaceID);
  const creationRequestRef = useRef(0);
  useLayoutEffect(() => {
    if (workspaceRef.current !== workspaceID) {
      workspaceRef.current = workspaceID;
      creationRequestRef.current += 1;
    }
    activeRef.current = true;
    return () => { activeRef.current = false; };
  }, [workspaceID]);
  const managedDraft = useV2DraftDocument(workspaceID);
  const draft = managedDraft?.state.snapshot.text ?? legacyDraft;
  const onDraftChange = managedDraft?.changeText ?? legacyDraftChange;
  const [approvalRequest, setApprovalRequest] = useState<{ id: number; workspaceID: string } | null>(null);
  const applyingApproval = approvalRequest?.workspaceID === workspaceID;
  const creationRecovery = useV2CreationRecovery(client, workspaceID, (thread, originalDraft, files, input, shouldOpen) => {
    registerV2RecoveredTurn(queryClient, input);
    bindDraftSharedBrowser(workspaceID, thread.id);
    onCreated(thread, originalDraft, files, input.images, input.draftVersion, input.attachments,
      shouldOpen && activeRef.current && workspaceRef.current === input.workspaceID, input.mcpReferences);
  }, applyingApproval);
  const { networkMode, allowedTargets, modelRoute } = options;
  const [modelCatalogError, setModelCatalogError] = useState("");
  const [approvalChoice, setApprovalChoice] = useState<{ workspaceID: string; mode: ExecutionApprovalMode; confirmed: boolean } | null>(null);
  const approval = approvalChoice?.workspaceID === workspaceID ? approvalChoice : null;
  const create = async (content: string, files: V2FileReference[] = [], images: WorkspaceImageAttachment[] = [], draftVersion?: V2DraftVersion, attachments: WorkspaceFileAttachment[] = [], mcpReferences: MCPDraftReference[] = []) => {
    if (!webAccessValid) throw new Error(t("请在设置的“配置”页修正网页限制，草稿已保留。", "Correct web restrictions in Settings > Configuration. Your draft has been kept."));
    if (!configurationValid) throw new Error(t("任务配置尚未通过核对，请打开任务配置修正预算或重新读取项目设置。草稿已保留。", "Task configuration needs review. Open task configuration to fix the budget or reload project settings. Your draft has been kept."));
    if (projectSkills?.refs.length && !projectSkills.confirmUntrustedContext) throw new Error(t("请在任务配置中确认所选技能上下文。草稿已保留。", "Confirm the selected skill context in task configuration. Your draft has been kept."));
    normalizedTaskBudget(budget);
    if (phase === "plan" && !client.hasPlanDelivery) throw new Error(t("当前连接未启用计划确认。请检查连接，或选择直接执行。", "This connection does not support plan confirmation. Check the connection or choose direct execution."));
    if (approval?.mode === "full" && !client.hasFullAccessControl) throw new Error(t("当前连接不支持完全访问权限，请切换档位。草稿已保留。", "This connection does not support Full access. Choose another mode. Your draft has been kept."));
    if (approval?.mode === "full" && !approval.confirmed) throw new Error(t("请先确认完全访问权限，草稿已保留。", "Confirm Full access first. Your draft has been kept."));
    const selectedApproval = approval;
    const selectedApprovalMode = client.hasExecutionPermissionControl ? selectedApproval?.mode ?? "ask" : undefined;
    const submittedDraft = draft;
    setModelCatalogError("");
    const creationWorkspaceID = workspaceID;
    const browserGeneration = useConnectionStore.getState().connectionGeneration;
    const creationRequest = ++creationRequestRef.current;
    // Leaving this page, changing projects, or starting another request ends
    // this request's right to navigate, but not its original input handoff.
    const requestIsCurrent = () => activeRef.current && useConnectionStore.getState().connectionGeneration === browserGeneration &&
      workspaceRef.current === creationWorkspaceID && creationRequestRef.current === creationRequest;
    setApprovalRequest({ id: creationRequest, workspaceID: creationWorkspaceID });
    const attachBrowser = async (thread: ThreadView) => {
      try { await adoptDraftSharedBrowser(creationWorkspaceID, thread.id, thread.last_run_id, browserGeneration); }
      catch {
        if (useConnectionStore.getState().connectionGeneration === browserGeneration) onBrowserAdoptionFailed(thread.id);
      }
    };
    try {
      try {
        const catalog = await client.availableModelRoutes();
        if (!requestIsCurrent()) return v2ComposerNotSubmitted;
        const selectable = catalog.routes.filter((route) => route.selectable);
        const selected = modelRoute && selectable.find((route) =>
          route.provider_id === modelRoute.provider && route.model === modelRoute.model);
        if (!selectable.length) {
          onManageModels(true);
          return v2ComposerNotSubmitted;
        }
        if (modelRoute && !selected) {
          // Another route is available. Keep the editor and refresh the
          // chooser; substituting a model would change the user's request.
          queryClient.setQueryData(["v2", "models", "available-routes"], catalog);
          setModelCatalogError(t("所选模型已不可用。请在输入框旁选择其他模型，草稿已保留。",
            "The selected model is no longer available. Choose another model next to the composer. Your draft has been kept."));
          return v2ComposerNotSubmitted;
        }
        if (modelRoute?.reasoning_effort && !selected?.reasoning_efforts?.includes(modelRoute.reasoning_effort)) {
          queryClient.setQueryData(["v2", "models", "available-routes"], catalog);
          setModelCatalogError(t("所选推理强度已不可用，请重新选择。", "The selected reasoning effort is no longer available. Choose another level."));
          return v2ComposerNotSubmitted;
        }
      } catch (error) {
        if (!requestIsCurrent()) return v2ComposerNotSubmitted;
        setModelCatalogError(`${t("无法检查可用模型，草稿已保留。", "Could not check available models. Your draft has been kept.")}${error instanceof Error && error.message
          ? ` ${error.message}` : t(" 请检查连接后重试。", " Check the connection and try again.")}`);
        return v2ComposerNotSubmitted;
      }
      let goal = content || "文件对话";
      if (!content && images.length) goal = "图片对话";
      else if (!content && mcpReferences.length) goal = "MCP 内容";
      const request = {
        version: "thread_creation.v1",
        workspace_id: workspaceID,
        goal,
        profile: "code",
        surface: "code",
        phase,
        network_mode: "disabled",
        web_access_mode: networkMode,
        web_allowed_targets: networkMode === "rules" ? allowedTargets : [],
        ...(budget ? { budget } : {}),
        ...modelRoute,
      } satisfies Parameters<APIClient["createThread"]>[0];
      try {
        // Confirmation belongs to this attempt, never to a restored draft.
        if (selectedApproval?.mode === "full") setApprovalChoice((current) => current === selectedApproval ? { ...current, confirmed: false } : current);
        if (recovery) {
          if (managedDraft) {
            if (draftVersion) assertV2DraftVersion(managedDraft, draftVersion, { text: submittedDraft, files, images, attachments, mcpReferences });
            else draftVersion = requireV2DraftVersion(managedDraft, { text: submittedDraft, files, images, attachments, mcpReferences });
          }
          const intent = creationRecovery.prepare(request, content, files, submittedDraft, images, draftVersion, attachments, projectSkills, mcpReferences, selectedApprovalMode);
          const thread = await creationRecovery.resolve(intent, selectedApproval?.mode === "full" && selectedApproval.confirmed);
          await attachBrowser(thread);
          const input = creationRecovery.handoff(intent, thread);
          const submission = turn.mutateAsync(input);
          onCreated(thread, submittedDraft, files, images, input.draftVersion, attachments, requestIsCurrent(), mcpReferences);
          void queryClient.invalidateQueries({ queryKey: v2QueryKeys.threads("active") });
          try { await submission; }
          catch (error) { if (v2TurnFailed(error) && !input.draftVersion) onTurnSuccess(thread.id, submittedDraft); throw error; }
          if (!input.draftVersion) onTurnSuccess(thread.id, submittedDraft);
        } else {
          const fingerprint = JSON.stringify([request, files, images, fileAttachmentIdentities(attachments), projectSkills, mcpReferenceIdentities(mcpReferences)]);
          const previousAttempt = creationAttemptRef.current.get(fingerprint);
          const attempt = previousAttempt ? { ...previousAttempt, approvalMode: selectedApprovalMode,
            approvalRevision: previousAttempt.approvalRevision + (previousAttempt.approvalMode === selectedApprovalMode ? 0 : 1) }
            : { operationID: globalThis.crypto.randomUUID(), approvalMode: selectedApprovalMode, approvalRevision: 1 };
          const { operationID, approvalRevision } = attempt;
          creationAttemptRef.current.set(fingerprint, attempt);
          const result = await client.createThread(request, `v2-thread-create-${operationID}`);
          if (projectSkills?.refs.length) {
            try { await submitSkillChoice(client, result.thread.last_run_id, projectSkills, operationID); }
            catch (error) {
              void queryClient.invalidateQueries({ queryKey: v2QueryKeys.threads("active") });
              throw new Error(`${t(`对话 ${result.thread.id} 已保存，技能选择失败，尚未发送首条消息。`, `Conversation ${result.thread.id} was saved, but skill selection failed and the first message has not been sent.`)}${error instanceof Error ? error.message : t("请重试。", "Please try again.")}`);
            }
          }
          await applyCreationApproval(client, result.thread.id, `thread-creation-approval-${operationID}-${approvalRevision}`,
            selectedApprovalMode, selectedApproval?.mode === "full" && selectedApproval.confirmed);
          await attachBrowser(result.thread);
          const submission = turn.mutateAsync({ threadID: result.thread.id, workspaceID, content,
            ...(files.length ? { files } : {}),
            ...(images.length ? { images } : {}),
            ...(attachments.length ? { attachments } : {}),
            ...(mcpReferences.length ? { mcpReferences } : {}),
            operationKey: `v2-thread-create-turn-${operationID}`, createdAt: new Date().toISOString() });
          onCreated(result.thread, submittedDraft, files, images, undefined, attachments, requestIsCurrent(), mcpReferences);
          creationAttemptRef.current.delete(fingerprint);
          void queryClient.invalidateQueries({ queryKey: v2QueryKeys.threads("active") });
          try { await submission; }
          catch (error) { if (v2TurnFailed(error)) onTurnSuccess(result.thread.id, submittedDraft); throw error; }
          onTurnSuccess(result.thread.id, submittedDraft);
        }
      } catch (error) {
        // The original key/journal and Thread mutation keep this failure. It
        // must not replace a newer request's error after returning to a project.
        if (requestIsCurrent()) throw error;
        return v2ComposerNotSubmitted;
      }
      if (!requestIsCurrent()) return v2ComposerNotSubmitted;
    } finally { setApprovalRequest((current) => current?.id === creationRequest ? null : current); }
  };
  const projectTools = (browserTrigger: React.ReactNode) => <div className="v2-new-tools">
    <V2WorkspaceStart client={client} onSelect={(workspace) => onImported(workspace, draft)} />{moreProjects}{browserTrigger}
  </div>;
  return <V2DraftBrowserWorkspace workspaceID={workspaceID} tools={[
    { id: "task-configuration", label: t("任务配置", "Task configuration"), icon: <SlidersHorizontal size={20} aria-hidden="true" />, onOpen: onOpenTaskConfiguration },
    { id: "models", label: t("模型", "Models"), icon: <Brain size={20} aria-hidden="true" />, onOpen: () => onManageModels(true) },
  ]}>{(browserTrigger) => <section className="v2-new-conversation">
    <div className="v2-new-conversation-body">
      <div className="v2-new-copy">
        {theme === "glass" ? <Sparkles aria-hidden="true" /> : theme !== "sketchbook" && <UniversalCodeBrand variant="icon" />}
        <h1>{t("接下来要做什么？", "What would you like to do next?")}</h1>
        {!workspaceID && !client.hasProjectlessWorkspaces && <p>{t("先接入项目。你也可以先写下需求，选择项目后继续。", "Connect a project to get started. You can write your request first and continue after selecting a project.")}</p>}
      </div>
      {!toolsBelow && projectTools(browserTrigger)}
      <div className="v2-new-notices">
        {workspaceNotice}
        {creationRecovery.notice}
        {modelCatalogError && <div className="v2-notice" role="alert">{modelCatalogError}</div>}
        {!webAccessValid && <div className="v2-notice" role="alert">{t("保存的网页限制需要更新。", "Saved web restrictions need updating.")}
          <button onClick={onOpenWebSettings} type="button">{t("修正网页限制", "Fix web restrictions")}</button></div>}
        {!configurationValid && <div className="v2-notice" role="alert">{t("任务配置需要修正或重新核对，草稿已保留。", "Task configuration needs correction or review. Your draft has been kept.")}
          <button onClick={onOpenTaskConfiguration} type="button">{t("修正任务配置", "Fix task configuration")}</button></div>}
      </div>
    </div>
    <div className="v2-composer-dock">
      {managedDraft && <V2DraftConflict key={workspaceID} client={client} workspaceID={workspaceID} state={managedDraft.state}
        onResolve={(token, ref) => { managedDraft.document.resolve(managedDraft.scope, token, ref); }} />}
      <V2Composer client={client}
      draft={draft} onDraftChange={onDraftChange}
      disabled={!client.hasThreadControl} submitDisabled={!configurationValid || !webAccessValid || creationRecovery.pending} onSubmit={create}
      onManageModels={onManageModels} onPendingModelRouteChange={(route) => {
        setModelCatalogError("");
        onOptionsChange({ ...options, modelRoute: route });
      }}
      pendingModelRoute={modelRoute}
      projectTools={toolsBelow ? projectTools(browserTrigger) : undefined}
      projectControls={<button aria-label={t("任务配置", "Task configuration")} className="v2-composer-chip"
        onClick={onOpenTaskConfiguration} type="button"><SlidersHorizontal aria-hidden="true" size={14} /><span>{t("任务配置", "Task configuration")}{budget ? t(" · 自定义", " · Custom") : ""}</span></button>}
      newThreadControls={<><V2PhasePicker phase={phase} onChange={onPhaseChange}
        disabled={!client.hasThreadControl} planAvailable={client.hasPlanDelivery} />
      <V2ApprovalModeControl selectionOnly mode={approval?.mode ?? "ask"}
        fullActivation={!client.hasFullAccessControl ? "unavailable" : approval?.confirmed ? "active" : "inactive"}
        fullUnavailableReason={t("当前连接未开启完全访问权限。", "This connection does not allow Full access.")}
        pending={applyingApproval}
        disabled={!client.hasExecutionPermissionControl} onRequestChange={(choice) => {
          setApprovalChoice({ workspaceID, mode: choice.mode, confirmed: choice.confirmFull });
        }} /></>}
      onWorkspaceChange={onWorkspaceChange} placeholder={t("输入任务或问题…", "Enter a task or question…")} threadID=""
      workspaceID={workspaceID} projectID={projectID} allowProjectless={client.hasProjectlessWorkspaces} workspaces={workspaces} />
      </div>
  </section>}</V2DraftBrowserWorkspace>;
}

function archiveVersionChanged(error: unknown) {
  return error instanceof APIRequestError && error.code === "CONFLICT" &&
    (error.message === "Thread lifecycle version changed" || error.message === "Thread lifecycle changed concurrently");
}

function archiveErrorText(error: unknown, t: LocaleText) {
  if (error instanceof APIRequestError) {
    switch (error.message) {
      case "Thread lifecycle requires terminal Sessions to stop":
        return t("请先关闭这个对话中的终端，再归档。", "Close this conversation’s terminals before archiving.");
      case "Thread lifecycle requires command runtime Jobs to stop":
        return t("命令仍在运行。请等待命令结束或先停止它。", "A command is running. Wait for it to finish or stop it first.");
      case "Run lifecycle control requires no active execution lease":
        return t("任务仍在执行。请等它完成或先停止任务。", "Wait for the task to finish or stop it before archiving.");
      case "Run pause requires a quiescent Supervisor boundary":
        return t("对话中还有未结束的操作，请稍后再归档。", "Some actions are still pending. Try archiving again later.");
    }
    if (archiveVersionChanged(error)) {
      return t("对话状态已变化，请重新确认归档。", "The conversation changed. Confirm the archive again.");
    }
    if (error.code === "FAILED_PRECONDITION") {
      return t("还有操作结果待确认，请先查看对话中的执行记录。", "Review the conversation’s pending actions before archiving.");
    }
  }
  return t("暂时无法归档，请重试。", "Couldn’t archive the conversation. Try again.");
}

export function V2Workbench({ client }: { client: APIClient }) {
  const scopeID = useConnectionStore((state) => state.health?.data_store_id);
  const parentQueries = useQueryClient();
  const queries = useMemo(() => scopeID ? new QueryClient({ defaultOptions: parentQueries.getDefaultOptions() })
    : parentQueries, [scopeID, client.baseURL, parentQueries]);
  return <QueryClientProvider client={queries}><V2RecoveryProvider key={JSON.stringify([scopeID, client.baseURL])} client={client} scopeID={scopeID}>
    <FileEditDraftProvider><V2WorkbenchContent client={client} /></FileEditDraftProvider>
  </V2RecoveryProvider></QueryClientProvider>;
}

function V2WorkbenchContent({ client }: { client: APIClient }) {
  const { t } = useLocale();
  useV2RestoreTurns();
  const recovery = useV2RecoveryStore();
  const scopeID = useConnectionStore((state) => state.health?.data_store_id);
  const unread = useV2ThreadUnread(client, scopeID);
  const [readRequest, setReadRequest] = useState({ threadID: "", revision: 0 });
  useEffect(() => {
    document.documentElement.dataset.universalCodeDensity = readDensity();
  }, []);
  const queryClient = useQueryClient();
  const previousThreadID = useConnectionStore((state) => state.selectedThreadID);
  const selectThread = useConnectionStore((state) => state.selectThread);
  const navigation = useV2Navigation();
  const { route, navigate } = navigation;
  // Keep the search in memory only, scoped to the original history entry.
  const [historyReturn, setHistoryReturn] = useState<{ index: number; client: APIClient; position: HistoryRecordPosition }>();
  useEffect(() => {
    if (historyReturn && (historyReturn.client !== client || navigation.index < historyReturn.index)) setHistoryReturn(undefined);
  }, [client, navigation.index, historyReturn]);
  const routeRef = useRef(route);
  routeRef.current = route;
  const selectedThreadID = route.threadID ?? "";
  const reviewMemoryRef = useRef<TaskReviewToolMemory>({ generation: 0 });
  const [reviewEntry, setReviewEntry] = useState<{ threadID: string; runID: string; requestID: string }>();
  useEffect(() => {
    reviewMemoryRef.current = { generation: reviewMemoryRef.current.generation + 1 };
    setReviewEntry(undefined);
  }, [client, selectedThreadID]);
  useEffect(() => {
    if (route.kind === "run" && reviewMemoryRef.current.runID && reviewMemoryRef.current.runID !== route.resourceID)
      reviewMemoryRef.current = { generation: reviewMemoryRef.current.generation + 1 };
  }, [route.kind, route.resourceID]);
  const surface = route.section ? "settings" : route.kind === "thread" || route.kind === "new" ? "conversation" : "resource";
  const settingsSection = route.section ?? "general";
  const [settingsVisit, setSettingsVisit] = useState(0);
  const newConversation = !selectedThreadID;
  const glass = useUniversalCodeTheme() === "glass";
  const { compact, setFolded } = useCompactWorkbench(glass);
  const [narrowLayout, setNarrowLayout] = useState(() => Boolean(window.matchMedia?.("(max-width: 720px)").matches));
  // Use the theme default until the user explicitly toggles the project list.
  const [desktopSidebarVisible, setDesktopSidebarVisible] = useState<boolean>();
  // Opening settings from the dock should expose categories without pinning
  // the project list over a previously clear workspace when we return.
  const [settingsSidebarVisible, setSettingsSidebarVisible] = useState(true);
  const [narrowSidebarVisible, setNarrowSidebarVisible] = useState(false);
  const wideSidebarVisible = surface === "settings" ? settingsSidebarVisible : desktopSidebarVisible ?? !glass;
  const sidebarVisible = !compact && (narrowLayout ? narrowSidebarVisible : wideSidebarVisible);
  const sidebarOverlayOpen = sidebarVisible && narrowLayout;
  const sidebarSlot = useRef<HTMLDivElement>(null);
  const sidebarToggle = useRef<HTMLButtonElement>(null);
  const wasCompact = useRef(compact);
  useLayoutEffect(() => {
    // The narrow viewport unmounts the rail before the host restores its
    // width. Keep keyboard events (including Escape) inside the workbench.
    if (wasCompact.current && !compact && document.activeElement === document.body) {
      sidebarToggle.current?.focus({ preventScroll: true });
    }
    wasCompact.current = compact;
  }, [compact]);
  const setSidebarVisible = (visible: boolean) => {
    // A narrow drawer makes the conversation inert as soon as it opens.
    if (!visible || narrowLayout) sidebarToggle.current?.focus();
    if (narrowLayout && !compact) setNarrowSidebarVisible(visible);
    else if (surface === "settings") setSettingsSidebarVisible(visible);
    else setDesktopSidebarVisible(visible);
  };
  useEffect(() => {
    const media = window.matchMedia?.("(max-width: 720px)");
    if (!media) return;
    const onChange = (event: MediaQueryListEvent) => {
      // A visible drawer may become a visible pane with the same focused control.
      if ((event.matches || !wideSidebarVisible) && sidebarSlot.current?.contains(document.activeElement)) {
        sidebarToggle.current?.focus();
      }
      setNarrowLayout(event.matches);
      setNarrowSidebarVisible(false);
    };
    if (typeof media.addEventListener === "function") {
      media.addEventListener("change", onChange);
      return () => media.removeEventListener("change", onChange);
    }
    media.addListener?.(onChange);
    return () => media.removeListener?.(onChange);
  }, [wideSidebarVisible]);
  const [searchOpen, setSearchOpen] = useState(false);
  const visibleChatOrder = useRef<readonly string[]>([]);
  const [searchFocusRequest, setSearchFocusRequest] = useState(0);
  const focusedSearchRequest = useRef(0);
  useLayoutEffect(() => {
    // Each explicit search command selects the query once, even if the
    // compact window subsequently changes between drawer and pane layouts.
    if (focusedSearchRequest.current === searchFocusRequest || !searchOpen || !sidebarVisible) return;
    const input = sidebarSlot.current?.querySelector<HTMLInputElement>(".v2-sidebar-search input");
    if (!input) return;
    input.focus();
    if (document.activeElement !== input) return;
    input.select();
    focusedSearchRequest.current = searchFocusRequest;
  }, [searchFocusRequest, searchOpen, sidebarVisible, surface, narrowLayout]);
  const [threadSearch, setThreadSearch] = useState("");
  const [appliedThreadSearch, setAppliedThreadSearch] = useState("");
  const [includeArchivedSearch, setIncludeArchivedSearch] = useState(false);
  const [searchCurrentThread, setSearchCurrentThread] = useState(false);
  const searchThreadID = searchCurrentThread ? selectedThreadID : "";
  const [searchComposing, setSearchComposing] = useState(false);
  const normalizedThreadSearch = threadSearch.trim();
  const searchTooLong = Array.from(normalizedThreadSearch).length > 256;
  const searchPending = searchComposing || normalizedThreadSearch !== appliedThreadSearch;
  useEffect(() => {
    if (searchComposing || searchTooLong) return;
    if (!normalizedThreadSearch) { setAppliedThreadSearch(""); return; }
    const timer = window.setTimeout(() => setAppliedThreadSearch(normalizedThreadSearch), 250);
    return () => window.clearTimeout(timer);
  }, [normalizedThreadSearch, searchComposing, searchTooLong]);
  const [storedWorkspace, setWorkspaceID] = useV2PersistentState<unknown>("workspace", "");
  const projectID = typeof storedWorkspace === "string" ? storedWorkspace : "";
  const localWorkspace = useProjectlessWorkspace(client, route.kind === "new" && !route.section && !projectID);
  const workspaceID = projectID || (client.hasProjectlessWorkspaces ? localWorkspace.workspaceID : "");
  // The new conversation mounts this exact draft's image discard controls.
  const persistenceWarning = useV2PersistenceWarning(route.kind === "new" && !route.section && workspaceID
    ? `image-upload:${JSON.stringify([workspaceID, ""])}:` : undefined);
  const [savedPhase, setSavedPhase] = useV2PersistentState<unknown>(`new-thread-phase:${workspaceID}`, "deliver");
  const phase: V2WorkPhase = savedPhase === "plan" ? "plan" : "deliver";
  const draftTaskConfiguration = useV2DraftTaskConfiguration(workspaceID);
  // An explicitly imported existing project may be outside the first list page.
  // Retain its pathless receipt so selection survives list refetches.
  const [importedWorkspaces, setImportedWorkspaces] = useState<WorkspaceView[]>([]);
  const [editingProject, setEditingProject] = useState<WorkspaceView | null>(null);
  const [backgroundCreations, setBackgroundCreations] = useState<ThreadView[]>([]);
  const connectionGeneration = useConnectionStore((state) => state.connectionGeneration);
  const [browserAdoptionFailure, setBrowserAdoptionFailure] = useState<{ threadID: string; generation: number } | null>(null);
  const [drafts, setDrafts] = useV2Drafts();
  useEffect(() => {
    if (projectID || !localWorkspace.workspaceID || !drafts["new:"]) return;
    const text = drafts["new:"];
    if (recovery) {
      const document = getV2DraftDocument(recovery);
      const scope = v2DraftScope(localWorkspace.workspaceID);
      const target = readV2Draft(document, recovery, scope);
      if (target.ref || target.snapshot.text || target.error || target.conflict) return;
      const copied = document.update(scope, { text }, null);
      if (!copied.persisted || copied.error) return;
    }
    setDrafts((current) => ({ ...current,
      [`new:${localWorkspace.workspaceID}`]: current[`new:${localWorkspace.workspaceID}`] ?? text,
      "new:": current["new:"] === text ? "" : current["new:"] }));
  }, [projectID, localWorkspace.workspaceID, drafts, recovery, setDrafts]);
  const creationAttemptRef = useRef<CreationAttempt>(new Map());
  const webAccessDefaults = useV2WebAccessDefaults();
  const [newThreadModelRoute, setNewThreadModelRoute] = useState<NewThreadOptions["modelRoute"]>(null);
  const newThreadOptions: NewThreadOptions = { networkMode: webAccessDefaults.mode,
    allowedTargets: webAccessDefaults.targets, modelRoute: newThreadModelRoute };
  const setNewThreadOptions = (next: NewThreadOptions) => {
    if (next.networkMode !== newThreadOptions.networkMode ||
      next.allowedTargets !== newThreadOptions.allowedTargets) {
      webAccessDefaults.onChange(next.networkMode, next.allowedTargets);
    }
    setNewThreadModelRoute(next.modelRoute);
  };
  const [modelSetupToken, setModelSetupToken] = useState("");
  const modelSetupContextRef = useRef<{ token: string; workspaceID: string; entered: boolean } | null>(null);
  const updateModelSetupToken = (value: string, setupWorkspaceID = "") => {
    modelSetupContextRef.current = value ? { token: value, workspaceID: setupWorkspaceID, entered: false } : null;
    setModelSetupToken(value);
  };
  const draftKey = newConversation || !selectedThreadID ? `new:${workspaceID}` : `thread:${selectedThreadID}`;
  const updateDraft = (content: string, expected?: string) => setDrafts((current) =>
    expected !== undefined && (current[draftKey] ?? "") !== expected ? current
      : { ...current, [draftKey]: content });
  const selectWorkspace = (id: string) => {
    if (!workspaceID) setDrafts((current) => ({ ...current,
      [`new:${id}`]: current[`new:${id}`] ?? current["new:"] ?? "" }));
    setWorkspaceID(id);
  };
  const [archiveCandidate, setArchiveCandidate] = useState<ThreadView | null>(null);
  const [executionFilter, setExecutionFilter] = useState<"" | "running" | "waiting_approval">("");
  const workspacesQuery = useInfiniteQuery({
    queryKey: v2QueryKeys.workspaces,
    queryFn: ({ signal, pageParam }) => client.getPage<WorkspaceView>("/workspaces", { limit: 100 }, pageParam, signal),
    initialPageParam: "", getNextPageParam: (last) => last.page.next_cursor || undefined,
    staleTime: 30_000,
  });
  const retryFirstProjectPage = workspacesQuery.isError && !workspacesQuery.data;
  const moreProjects = (workspacesQuery.hasNextPage || retryFirstProjectPage || workspacesQuery.isLoading) &&
    <button className="v2-composer-chip" disabled={workspacesQuery.isFetching} type="button"
      onClick={() => retryFirstProjectPage ? void workspacesQuery.refetch() : void workspacesQuery.fetchNextPage({ cancelRefetch: false })}>
      {workspacesQuery.isFetching ? t("正在加载项目", "Loading projects")
        : retryFirstProjectPage || workspacesQuery.isFetchNextPageError ? t("重试加载项目", "Retry loading projects")
        : t("加载更多项目", "Load more projects")}
    </button>;
  const threadsQuery = useInfiniteQuery({
    queryKey: executionFilter
      ? [...v2QueryKeys.threadSearch("active", ""), { execution_state: executionFilter }]
      : v2QueryKeys.threadSearch("active", ""),
    queryFn: ({ signal, pageParam }) => client.getPage<ThreadView>("/threads",
      { limit: 100, status: "active", ...(executionFilter ? { execution_state: executionFilter } : {}) }, pageParam, signal),
    initialPageParam: "", getNextPageParam: (last) => last.page.next_cursor || undefined,
    enabled: !appliedThreadSearch && !searchPending && !searchTooLong,
    // Infinite queries refetch every cached page. Poll only a single page;
    // history still refreshes explicitly and through the existing invalidations.
    refetchInterval: (query) => !appliedThreadSearch && sidebarVisible && surface === "conversation" && !searchPending &&
      (query.state.data?.pages.length ?? 1) === 1 ? 15_000 : false,
  });
  const messageSearchQuery = useInfiniteQuery({
    queryKey: ["v2", "threads", "active", "messages", { q: appliedThreadSearch, include_archived: includeArchivedSearch, thread_id: searchThreadID }],
    queryFn: ({ signal, pageParam }) => client.getPage<ThreadSearchResultView>("/threads/search",
      { q: appliedThreadSearch, include_archived: includeArchivedSearch, limit: 50,
        ...(searchThreadID ? { thread_id: searchThreadID } : {}) }, pageParam, signal),
    initialPageParam: "", getNextPageParam: (last) => last.page.next_cursor || undefined,
    enabled: Boolean(appliedThreadSearch) && !searchPending && !searchTooLong,
    refetchInterval: (query) => sidebarVisible && surface === "conversation" && !searchPending &&
      (query.state.data?.pages.length ?? 1) === 1 ? 15_000 : false,
  });
  const sidebarQuery = appliedThreadSearch ? messageSearchQuery : threadsQuery;
  const searchResults = useMemo(() => [...new Map(messageSearchQuery.data?.pages.flatMap(({ items }) => items)
    .map((item) => [item.id, item])).values()], [messageSearchQuery.data]);
  const workspaces = useMemo(() => [...new Map([...importedWorkspaces,
    ...(workspacesQuery.data?.pages.flatMap(({ items }) => items) ?? [])]
    .map((workspace) => [workspace.id, workspace])).values()], [workspacesQuery.data, importedWorkspaces]);
  const threads = useMemo(() => [...new Map(threadsQuery.data?.pages.flatMap(({ items }) =>
    items).map((thread) => [thread.id, thread])).values()], [threadsQuery.data]);
  useEffect(() => {
    if (!client.hasProjectlessWorkspaces && !workspaceID && workspaces[0]) {
      const id = workspaces[0].id;
      setDrafts((current) => ({ ...current, [`new:${id}`]: current[`new:${id}`] ?? current["new:"] ?? "" }));
      setWorkspaceID(id);
    }
  }, [client.hasProjectlessWorkspaces, workspaceID, workspaces]);
  useEffect(() => {
    if (route.kind !== "initial" || !threadsQuery.isSuccess) return;
    const saved = recovery?.read<unknown>("route", "");
    if (typeof saved === "string" && saved) {
      const restored = readV2Route(saved);
      if (restored.kind !== "initial" && restored.kind !== "invalid") { navigate(restored, true); return; }
    }
    const id = previousThreadID || threads[0]?.id;
    navigate(id ? { kind: "thread", threadID: id } : { kind: "new" }, true);
  }, [route.kind, previousThreadID, threads, threadsQuery.isSuccess, navigate, recovery]);
  useEffect(() => {
    const setup = modelSetupContextRef.current;
    if (!setup) return;
    if (route.kind === "new" && route.section === "models" && workspaceID === setup.workspaceID) {
      setup.entered = true;
      return;
    }
    if (setup.entered) updateModelSetupToken("");
  }, [route, workspaceID]);
  useEffect(() => {
    if (route.kind === "initial" || route.kind === "invalid") return;
    try { recovery?.write("route", window.location.hash); } catch { /* Visible save notice. */ }
  }, [route, recovery]);
  useEffect(() => {
    if (route.kind !== "initial") selectThread(selectedThreadID);
  }, [route.kind, selectedThreadID, selectThread]);
  const archiveMutation = useMutation({
    mutationFn: (thread: ThreadView) => client.transitionThread(thread.id, "archive", {
      version: "thread_lifecycle.v1", expected_version: thread.version,
    }, `v2-thread-archive-${globalThis.crypto.randomUUID()}`),
    onError: async (error, thread) => {
      if (!archiveVersionChanged(error)) return;
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: v2QueryKeys.threads("active") }),
        queryClient.invalidateQueries({ queryKey: v2QueryKeys.thread(thread.id) }),
      ]);
    },
    onSuccess: (result) => {
      const fallback = threads.find(({ id }) => id !== result.thread.id);
      if (selectedThreadID === result.thread.id) {
        navigate(fallback ? { kind: "thread", threadID: fallback.id } : { kind: "new" }, true);
      }
      setArchiveCandidate(null);
      void queryClient.invalidateQueries({ queryKey: v2QueryKeys.thread(result.thread.id) });
      void queryClient.invalidateQueries({ queryKey: v2QueryKeys.threads("active") });
      void queryClient.invalidateQueries({ queryKey: v2QueryKeys.threads("archived") });
    },
  });
  const confirmArchive = () => {
    if (!archiveCandidate) return;
    let target = archiveCandidate;
    if (archiveVersionChanged(archiveMutation.error)) {
      const detail = queryClient.getQueryData<ThreadDetailView>(v2QueryKeys.thread(target.id))?.thread;
      const row = threads.find(({ id }) => id === target.id);
      if (row && row.version > target.version) target = row;
      if (detail && detail.version > target.version) target = detail;
      setArchiveCandidate(target);
    }
    archiveMutation.mutate(target);
  };
  const projectMoveKeys = useRef(new Map<string, string>());
  const moveMutation = useMutation({
    mutationFn: async ({ thread, destination }: { thread: ThreadView; destination: string }) => {
      const changingWorkspace = Boolean(destination && destination !== thread.workspace_id);
      const sourceScope = v2DraftScope(thread.workspace_id ?? "", thread.id);
      const targetScope = v2DraftScope(destination || sourceScope.workspaceID, thread.id);
      const document = recovery ? getV2DraftDocument(recovery) : null;
      const source = document && recovery ? readV2Draft(document, recovery, sourceScope) : null;
      const target = document ? document.read(targetScope) : null;
      if (recovery) {
        recovery.assertReadable("turn:");
        if (recovery.entries<unknown>("turn:").some(([, input]) => validRecoveryTurn(input) && input.threadID === thread.id))
          throw new Error(t("消息还在确认中，请等待发送结果后移动。", "Wait for the pending message to be confirmed before moving."));
      }
      if (changingWorkspace) {
        if (queryClient.getQueryData<{ pending: () => boolean }>(v2AttachmentImportKey(sourceScope.workspaceID, thread.id))?.pending() ||
          recovery?.entries(`file-upload:${JSON.stringify([sourceScope.workspaceID, thread.id])}:`).length ||
          recovery?.entries(`native-clipboard:${JSON.stringify([sourceScope.workspaceID, thread.id])}:`).length)
          throw new Error(t("此聊天的附件还在保存或待核对，请完成后再移动。", "Finish saving or checking this chat's attachments before moving."));
        if (source?.error || source?.conflict || target?.error || target?.conflict)
          throw new Error(t("请先处理此对话的草稿冲突，再移动项目。", "Resolve this conversation's draft conflict before moving."));
        const references = source ? [source.snapshot.files, source.snapshot.images,
          source.snapshot.attachments ?? [], source.snapshot.mcpReferences ?? []] : [
          queryClient.getQueryData<unknown[]>(v2FileReferenceKey(sourceScope.workspaceID, thread.id)) ?? [],
          queryClient.getQueryData<unknown[]>(v2ImageReferenceKey(sourceScope.workspaceID, thread.id)) ?? [],
          queryClient.getQueryData<unknown[]>(v2AttachmentReferenceKey(sourceScope.workspaceID, thread.id)) ?? [],
          queryClient.getQueryData<unknown[]>(v2MCPReferenceKey(sourceScope.workspaceID, thread.id)) ?? [],
        ];
        if (references.some((items) => items.length))
          throw new Error(t("草稿中还有原项目的附件或引用，请先发送或移除后移动。", "Send or remove the draft's attachments and references before moving."));
        if (target && (target.snapshot.text || target.snapshot.files.length || target.snapshot.images.length ||
          target.snapshot.attachments?.length || target.snapshot.mcpReferences?.length))
          throw new Error(t("此对话在目标目录还有未发送草稿，请先处理后再移动。", "This chat has an unsent draft in the destination folder. Resolve it before moving."));
      }
      const fingerprint = JSON.stringify([thread.id, destination, thread.project_assignment_version]);
      const key = projectMoveKeys.current.get(fingerprint) ?? `v2-project-move-${crypto.randomUUID()}`;
      projectMoveKeys.current.set(fingerprint, key);
      const result = await client.moveThreadToProject(thread.id, destination, thread.project_assignment_version!, key);
      if (changingWorkspace && document && recovery) {
        const latest = readV2Draft(document, recovery, sourceScope);
        if (!latest.error) {
          const copied = document.update(targetScope, { text: latest.snapshot.text }, target?.ref ?? null);
          if (copied.persisted && !copied.error && !copied.conflict && !latest.conflict && latest.ref)
            document.update(sourceScope, { text: "" }, latest.ref);
        }
      }
      projectMoveKeys.current.delete(fingerprint);
      return result;
    },
    onSuccess: ({ thread }) => {
      queryClient.setQueryData<ThreadDetailView>(v2QueryKeys.thread(thread.id), (current) => current ? { ...current, thread } : current);
      void queryClient.invalidateQueries({ queryKey: v2QueryKeys.thread(thread.id) });
      void queryClient.invalidateQueries({ queryKey: v2QueryKeys.threads("active") });
    },
    onError: () => { void queryClient.invalidateQueries({ queryKey: v2QueryKeys.threads("active") }); },
  });
  const closeNavigationSidebar = () => {
    // The compact window also matches this breakpoint. It has no drawer,
    // so navigating there must leave both desktop sidebar preferences alone.
    if (!compact && window.matchMedia?.("(max-width: 720px)").matches) setSidebarVisible(false);
  };
  const openConversation = (threadID: string, onAccepted?: () => void) => {
    setBackgroundCreations((current) => current.filter((thread) => thread.id !== threadID));
    updateModelSetupToken("");
    navigate({ kind: "thread", threadID }, false, onAccepted);
    closeNavigationSidebar();
  };
  const openSidebarConversation = (threadID: string) => openConversation(threadID, () => {
    unread.open(threadID);
    setReadRequest((current) => ({ threadID, revision: current.revision + 1 }));
  });
  const openAdjacentChat = (direction: -1 | 1) => {
    if (!selectedThreadID || surface !== "conversation" || searchOpen) return false;
    const index = visibleChatOrder.current.indexOf(selectedThreadID);
    const next = index < 0 ? undefined : visibleChatOrder.current[index + direction];
    if (next) openSidebarConversation(next);
    // At an edge, consume the shortcut without wrapping or leaving this chat.
  };
  const startNew = (destination?: string) => {
    updateModelSetupToken("");
    const currentThread = queryClient.getQueryData<ThreadDetailView>(
      v2QueryKeys.thread(selectedThreadID))?.thread ?? threads.find(({ id }) => id === selectedThreadID);
    selectWorkspace(destination ?? (client.hasProjectlessWorkspaces ? "" : currentThread ? threadProjectID(currentThread) : projectID));
    navigate({ kind: "new" });
    closeNavigationSidebar();
  };
  const setSettingsSection = (section: V2SettingsSection) => {
    if (section !== "models") updateModelSetupToken("");
    // A repeated search should open its panel again after the user dismissed it.
    if (section === route.section && section !== settingsCategory(section)) setSettingsVisit((visit) => visit + 1);
    const source = route.kind === "initial" || route.kind === "invalid" ? { kind: "new" as const } : route;
    navigate({ ...source, section }, Boolean(route.section));
    closeNavigationSidebar();
  };
  const goBack = () => { updateModelSetupToken(""); navigation.back(); closeNavigationSidebar(); };
  const returnFromSettings = () => {
    updateModelSetupToken("");
    navigation.back();
    closeNavigationSidebar();
  };
  const openTask = () => {
    updateModelSetupToken("");
    navigate(selectedThreadID ? { kind: "thread", threadID: selectedThreadID } : { kind: "new" });
    closeNavigationSidebar();
  };
  const openSettings = () => setSettingsSection("general");
  const openModels = (prepareForDraft = false) => {
    updateModelSetupToken(prepareForDraft && route.kind === "new" ? globalThis.crypto.randomUUID() : "",
      workspaceID);
    setSettingsSection("models");
  };
  const completeModelSetup = (token: string, definition: Pick<ProviderDefinitionView, "id" | "default_model">) => {
    const setup = modelSetupContextRef.current;
    const currentRoute = routeRef.current;
    if (!token || token !== setup?.token || !setup.entered || workspaceID !== setup.workspaceID ||
      currentRoute.section !== "models" || currentRoute.kind !== "new") return;
    setNewThreadModelRoute({ provider: definition.id, model: definition.default_model });
    updateModelSetupToken("");
    navigate({ ...currentRoute, section: undefined }, true);
    requestAnimationFrame(() => requestAnimationFrame(() =>
      document.querySelector<HTMLElement>('.v2-new-conversation .v2-composer :is(textarea, [contenteditable="true"][role="textbox"])')?.focus()));
  };
  const openHistory = () => {
    updateModelSetupToken("");
    navigate({ kind: "history" });
    closeNavigationSidebar();
  };
  const openTool = (tool: "run" | "session" | "schedule", resourceID?: string, pane?: V2RunPane) => {
    if (tool === "run" && reviewMemoryRef.current.runID !== resourceID)
      reviewMemoryRef.current = { generation: reviewMemoryRef.current.generation + 1 };
    navigate({ kind: tool === "schedule" ? "automations" : tool, ...(selectedThreadID ? { threadID: selectedThreadID } : {}),
      ...(resourceID ? { resourceID } : {}), ...(tool === "run" && pane ? { pane } : {}),
    });
  };
  const openCreatedRun = (runID: string) => {
    // The mutation retains the callback from its source route. A later source
    // selection must not be replaced by the completion of that older request.
    if (routeRef.current !== route) return;
    // Fork/Resume returns a Run, not a Thread association. Open that exact
    // record without carrying the old Thread's permissions into its scope.
    navigate({ kind: "run", resourceID: runID });
  };
  const openGithubReview = (runID: string) => {
    if (!selectedThreadID || routeRef.current !== route) return;
    setReviewEntry({ threadID: selectedThreadID, runID, requestID: globalThis.crypto.randomUUID() });
    navigate({ kind: "thread", threadID: selectedThreadID });
    closeNavigationSidebar();
  };

  const openSearch = (currentThread: boolean) => {
    if (currentThread && (!selectedThreadID || surface !== "conversation")) return false;
    if (surface === "settings") returnFromSettings();
    setSearchCurrentThread(currentThread);
    if (narrowLayout && !compact) setSidebarVisible(true);
    else setDesktopSidebarVisible(true);
    setSearchOpen(true);
    setSearchFocusRequest((request) => request + 1);
  };
  useChatShortcuts(compact ? {} : {
    newChat: () => startNew(),
    search: () => openSearch(false),
    findInChat: () => openSearch(true),
    previousChat: () => openAdjacentChat(-1),
    nextChat: () => openAdjacentChat(1),
    settings: openSettings,
    sidebar: () => setSidebarVisible(!sidebarVisible),
    composer: () => {
      if (surface === "settings") returnFromSettings();
      else if (surface === "conversation" && sidebarOverlayOpen) setSidebarVisible(false);
      requestAnimationFrame(() => document.querySelector<HTMLElement>('.v2-composer :is(textarea, [contenteditable="true"][role="textbox"])')?.focus());
    },
  });
  const closeSearch = () => {
    setSearchOpen(false);
    setSearchCurrentThread(false);
    setThreadSearch("");
    setSearchComposing(false);
  };
  // The host may expand onto a different display. Until it reports the
  // restored width, a toolbar command can target either a drawer or a pane.
  const expandFromRail = (drawer = false) => {
    if (!compact) return;
    setNarrowSidebarVisible(drawer);
    setFolded(false);
  };
  return <div className={`v2-shell${sidebarVisible ? " has-sidebar" : " no-sidebar"}`} data-compact={compact || undefined} onKeyDown={(event) => {
    if (!sidebarOverlayOpen || event.key !== "Escape" || event.defaultPrevented || event.nativeEvent.isComposing) return;
    const target = event.target;
    // A portalled menu or dialog owns its own dismissal. A populated search
    // field also gets the first Escape so the browser can clear it.
    if (!(target instanceof Element) || !event.currentTarget.contains(target) ||
      target.closest('[role="dialog"], [role="menu"], .v2-project-row.is-open, input[type="search"]:not(:placeholder-shown)')) return;
    event.preventDefault();
    setSidebarVisible(false);
  }}>
    <V2Titlebar canGoBack={navigation.canGoBack} onBack={surface === "settings" ? returnFromSettings : goBack}
      compact={compact} onToggleCompact={glass && (!narrowLayout || compact || desktopBridgeAvailable()) ? () => setFolded(!compact) : undefined}
      onAppearance={glass ? () => setSettingsSection("appearance") : undefined}
      onToggleSidebar={() => setSidebarVisible(!sidebarVisible)} sidebarVisible={sidebarVisible} sidebarToggleRef={sidebarToggle} />
    {glass && (!narrowLayout || compact) && <GlassRail compact={compact} sidebarVisible={sidebarVisible} searchOpen={searchOpen && surface !== "settings"}
      page={surface === "settings" ? "settings" : route.kind}
      onNew={() => {
        expandFromRail();
        closeSearch();
        if (surface !== "conversation" || !newConversation) startNew();
        else requestAnimationFrame(() => document.querySelector<HTMLElement>(
          '.v2-new-conversation .v2-composer :is(textarea, [contenteditable="true"][role="textbox"])')?.focus());
      }}
      onSidebar={() => {
        expandFromRail(true);
        if (surface !== "settings" && searchOpen) { closeSearch(); setSidebarVisible(true); }
        else setSidebarVisible(!sidebarVisible);
      }}
      onSearch={() => { expandFromRail(true); openSearch(false); }}
      onHistory={() => { expandFromRail(); closeSearch(); openHistory(); }}
      onSettings={() => {
        expandFromRail();
        if (surface !== "settings") openSettings();
        else if (!compact) returnFromSettings();
      }} />}
    <button aria-label={t("关闭侧栏", "Close sidebar")} className="v2-sidebar-backdrop" aria-hidden={!sidebarVisible} inert={!sidebarVisible}
      onClick={() => setSidebarVisible(false)} type="button" />
    <V2SidebarLayout threadID={surface === "conversation" ? selectedThreadID : ""} sidebarRef={sidebarSlot}
      visible={sidebarVisible} narrow={narrowLayout} suspended={compact}
      sidebar={surface === "settings" ? <V2SettingsSidebar onBack={returnFromSettings}
        onSelect={setSettingsSection} section={settingsSection} /> : <V2Sidebar
          newConversationActive={surface === "conversation" && newConversation}
          onArchive={setArchiveCandidate} onNewConversation={() => startNew()} onOpenModels={() => openModels(newConversation)}
          onNewInProject={(id) => startNew(id)} client={client}
          executionFilter={executionFilter} onExecutionFilterChange={setExecutionFilter}
          visible={sidebarVisible}
          moreProjects={moreProjects}
          onEditProject={client.hasControl ? setEditingProject : undefined}
          onMoveThread={client.hasThreadControl ? (thread, destination) => moveMutation.mutate({ thread, destination }) : undefined}
          movingThreadID={moveMutation.isPending ? moveMutation.variables.thread.id : undefined}
          moveError={moveMutation.isError ? moveMutation.error.message : undefined}
          projectAction={<V2WorkspaceStart client={client} variant="sidebar" onSelect={(workspace) => {
            setImportedWorkspaces((current) => [...current.filter(({ id }) => id !== workspace.id), workspace]);
            startNew(workspace.id);
          }} />}
          onOpenSettings={openSettings}
          onOpenConnections={() => setSettingsSection("connections")}
          onOpenHistory={openHistory}
          onOpenAutomations={() => { navigate({ kind: "automations" }); closeNavigationSidebar(); }}
          automationsActive={route.kind === "automations"}
          historyActive={route.kind === "history"}
          onSearchOpen={(open) => {
            if (open) { setSearchOpen(true); setSearchCurrentThread(false); }
            else closeSearch();
          }} onSelectThread={openSidebarConversation} searchOpen={searchOpen}
          onVisibleChatOrder={(ids) => { visibleChatOrder.current = ids; }}
          unreadThreadIDs={unread.unreadThreadIDs} onReadStateChange={unread.setRead}
          search={threadSearch} appliedSearch={appliedThreadSearch} searchPending={searchPending}
          searchTooLong={searchTooLong}
          searchResults={searchResults} includeArchived={includeArchivedSearch} onIncludeArchivedChange={setIncludeArchivedSearch}
          searchCurrentThread={Boolean(searchThreadID)} onSearchCurrentThreadChange={setSearchCurrentThread}
          onSelectSearchResult={(result) => {
            navigate({ kind: "thread", threadID: result.thread_id, ...(result.message_id ? { messageID: result.message_id } : {}) },
              false, () => unread.open(result.thread_id));
            closeNavigationSidebar();
          }}
          onSearchChange={(value) => { setThreadSearch(value); if (!value) setSearchComposing(false); }}
          onSearchCompositionChange={setSearchComposing}
          hasMore={sidebarQuery.hasNextPage} loading={sidebarQuery.isLoading}
          truncated={sidebarQuery.data?.pages.at(-1)?.page.truncated === true}
          loadingMore={sidebarQuery.isFetchingNextPage} loadFailed={sidebarQuery.isError}
          loadMoreFailed={sidebarQuery.isFetchNextPageError}
          refreshing={sidebarQuery.isFetching && !sidebarQuery.isLoading && !sidebarQuery.isFetchingNextPage}
          onRetry={() => void (sidebarQuery.isFetchNextPageError ? sidebarQuery.fetchNextPage() : sidebarQuery.refetch())}
          onLoadMore={() => void sidebarQuery.fetchNextPage()} onRefresh={() => void sidebarQuery.refetch()}
          selectedThreadID={selectedThreadID} threads={threads} workspaces={workspaces} />}>
      {editingProject && <ProjectDialog client={client} workspace={editingProject} onClose={() => setEditingProject(null)}
        onSaved={(workspace) => setImportedWorkspaces((current) => [...current.filter(({ id }) => id !== workspace.id), workspace])} />}
      <div className="v2-product-surface" inert={sidebarOverlayOpen || (moveMutation.isPending && moveMutation.variables.thread.id === selectedThreadID)}
        aria-busy={moveMutation.isPending && moveMutation.variables.thread.id === selectedThreadID}>
        {route.kind === "invalid" ? <div className="v2-notice" role="alert">{t("任务地址无法识别。", "The task address is not recognized.")}
          <button onClick={() => startNew()} type="button">{t("打开新对话", "Open new conversation")}</button></div>
          : surface === "settings" ? <V2LazySurface resetKey="settings" loadingText={t("正在加载设置…", "Loading settings…")} errorLabel={t("设置", "Settings")}>
          <V2Settings key={settingsVisit} client={client} onOpenHistory={openHistory}
          onSelectSection={setSettingsSection} onOpenThread={openConversation} onOpenTask={(workspaceID) => {
            if (!selectedThreadID && workspaceID) selectWorkspace(workspaceID);
            openTask();
          }} section={settingsSection}
          threadID={selectedThreadID} workspaces={workspaces}
          defaultWebAccessMode={webAccessDefaults.mode} defaultWebAccessTargets={webAccessDefaults.targets}
          onDefaultWebAccessChange={webAccessDefaults.onChange}
          sourceRunID={route.kind === "run" ? route.resourceID : reviewMemoryRef.current.client === client &&
            reviewMemoryRef.current.threadID === selectedThreadID ? reviewMemoryRef.current.runID : undefined}
          onOpenGithubReview={openGithubReview}
          draftWorkspaceID={workspaceID} draftPhase={phase} draftBudget={draftTaskConfiguration.budget}
          onDraftBudgetChange={draftTaskConfiguration.onBudgetChange}
          onDraftValidityChange={draftTaskConfiguration.onValidityChange}
          draftProjectSkills={draftTaskConfiguration.projectSkills} onDraftProjectSkillsChange={draftTaskConfiguration.onProjectSkillsChange}
          prepareModelForDraft={Boolean(modelSetupToken)} modelSetupToken={modelSetupToken}
          onModelReady={completeModelSetup} /></V2LazySurface> : route.kind === "run"
          ? <V2LazySurface resetKey="run" loadingText={t("正在加载运行记录…", "Loading run record…")} errorLabel={t("运行记录", "Run record")}>
            <V2RunDetailsPage client={client} resourceID={route.resourceID ?? ""} threadID={selectedThreadID} pane={route.pane}
              onBack={goBack} onOpenSettings={setSettingsSection} onOpenRun={openCreatedRun} /></V2LazySurface>
          : route.kind === "session"
          ? <V2LazySurface resetKey="session" loadingText={t("正在加载会话记录…", "Loading session record…")} errorLabel={t("会话记录", "Session record")}>
            <V2SessionDetailsPage client={client} resourceID={route.resourceID ?? ""} threadID={selectedThreadID}
              onBack={goBack} onOpenSettings={setSettingsSection} /></V2LazySurface>
          : route.kind === "automations"
          ? <V2LazySurface resetKey="automations" loadingText={t("正在加载自动化…", "Loading automations…")} errorLabel={t("自动化", "Automations")}>
            <V2AutomationsPage client={client} initialRunID={route.resourceID} initialThreadID={selectedThreadID} /></V2LazySurface>
          : route.kind === "history"
          ? <V2LazySurface resetKey="history" loadingText={t("正在加载历史记录…", "Loading history…")} errorLabel={t("历史记录", "History")}>
            <V2HistoryPage client={client}
              initialPosition={historyReturn?.client === client && historyReturn.index === navigation.index ? historyReturn.position : undefined}
              onOpenRecord={(kind, resourceID, position) => navigate({ kind, resourceID }, false, () =>
                setHistoryReturn({ index: navigation.index, client, position: { ...position, kind, id: resourceID } }))} /></V2LazySurface>
          : newConversation || !selectedThreadID
          ? <NewConversation client={client} draft={drafts[draftKey] ?? ""} onDraftChange={updateDraft}
            projectID={projectID}
            workspaceNotice={!projectID && client.hasProjectlessWorkspaces && <>
              {localWorkspace.pending && <p className="v2-notice" role="status">{t("正在准备聊天工作目录…", "Preparing the chat folder…")}</p>}
              {localWorkspace.error && <div className="v2-notice" role="alert">{localWorkspace.error}
                <button onClick={localWorkspace.retry} type="button">{t("重试", "Retry")}</button></div>}
            </>}
            phase={phase} onPhaseChange={setSavedPhase}
            creationAttemptRef={creationAttemptRef}
            options={newThreadOptions} onOptionsChange={setNewThreadOptions}
            webAccessValid={webAccessDefaults.valid}
            budget={draftTaskConfiguration.budget} configurationValid={draftTaskConfiguration.valid} projectSkills={draftTaskConfiguration.projectSkills}
            onOpenTaskConfiguration={() => setSettingsSection("task-configuration")}
            onOpenWebSettings={() => setSettingsSection("configuration")}
            onBrowserAdoptionFailed={(threadID) => setBrowserAdoptionFailure({ threadID,
              generation: useConnectionStore.getState().connectionGeneration })}
            onCreated={(thread, submittedDraft, files, images = [], version, attachments = [], shouldOpen = true, mcpReferences = []) => {
              const source = `new:${thread.workspace_id}`;
              const target = `thread:${thread.id}`;
              if (thread.project_workspace_id === "") {
                // Preserve edits made while the first message was being created.
                if (recovery && version) {
                  const document = getV2DraftDocument(recovery);
                  const original = readV2Draft(document, recovery, version.scope);
                  if (original.ref?.branchID !== version.ref.branchID || original.ref?.seq !== version.ref.seq) {
                    const targetScope = v2DraftScope(thread.workspace_id ?? "", thread.id);
                    const targetDraft = readV2Draft(document, recovery, targetScope);
                    const occupied = targetDraft.snapshot.text || targetDraft.snapshot.files.length || targetDraft.snapshot.images.length ||
                      targetDraft.snapshot.attachments?.length || targetDraft.snapshot.mcpReferences?.length;
                    document.update(targetScope, original.snapshot, occupied ? null : targetDraft.ref);
                  }
                }
                localWorkspace.consume(thread.workspace_id ?? "");
              }
              // Move the submitted version into the durable Thread's draft.
              // Anything typed or selected during creation stays in its project.
              if (!version) {
              queryClient.setQueryData<MCPDraftReference[]>(v2MCPReferenceKey(thread.workspace_id ?? "", thread.id),
                (current) => [...(current ?? []), ...mcpReferences.filter((item) => !current?.some(({ id }) => id === item.id))]);
              queryClient.setQueryData<MCPDraftReference[]>(v2MCPReferenceKey(thread.workspace_id ?? "", ""),
                (current) => current?.filter(({ id }) => !mcpReferences.some((item) => item.id === id)));
              setDrafts((current) => ({ ...current,
                [source]: current[source] === submittedDraft ? "" : current[source] ?? "",
                [target]: current[target] ?? submittedDraft }));
              queryClient.setQueryData<V2FileReference[]>(v2FileReferenceKey(thread.workspace_id ?? "", thread.id),
                (current) => [...(current ?? []), ...files.filter((file) =>
                  !current?.some(({ path }) => path === file.path))]);
              queryClient.setQueryData<V2FileReference[]>(v2FileReferenceKey(thread.workspace_id ?? "", ""),
                (current) => current?.filter(({ id }) => !files.some((file) => file.id === id)));
              queryClient.setQueryData<WorkspaceImageAttachment[]>(v2ImageReferenceKey(thread.workspace_id ?? "", thread.id),
                (current) => [...(current ?? []), ...images.filter((image) => !current?.some(({ id }) => id === image.id))]);
              queryClient.setQueryData<WorkspaceImageAttachment[]>(v2ImageReferenceKey(thread.workspace_id ?? "", ""),
                (current) => current?.filter(({ id }) => !images.some((image) => image.id === id)));
              queryClient.setQueryData<WorkspaceFileAttachment[]>(v2AttachmentReferenceKey(thread.workspace_id ?? "", thread.id),
                (current) => [...(current ?? []), ...attachments.filter((file) => !current?.some(({ id }) => id === file.id))]);
              queryClient.setQueryData<WorkspaceFileAttachment[]>(v2AttachmentReferenceKey(thread.workspace_id ?? "", ""),
                (current) => current?.filter(({ id }) => !attachments.some((file) => file.id === id)));
              }
              // The request can outlive its original new-task page. Hand off
              // its input above, but let the user keep their current task.
              if (shouldOpen) openConversation(thread.id);
              else setBackgroundCreations((current) => [...current.filter((item) => item.id !== thread.id), thread]);
              void queryClient.invalidateQueries({ queryKey: v2QueryKeys.threads("active") });
            }} onTurnSuccess={(threadID, submittedDraft) => setDrafts((current) =>
              current[`thread:${threadID}`] === submittedDraft
                ? { ...current, [`thread:${threadID}`]: "" } : current)}
            onManageModels={openModels} onWorkspaceChange={selectWorkspace}
            onImported={(workspace, currentDraft) => {
              setImportedWorkspaces((current) => [...current.filter(({ id }) => id !== workspace.id), workspace]);
              if (recovery) {
                const document = getV2DraftDocument(recovery);
                const scope = v2DraftScope(workspace.id);
                const target = readV2Draft(document, recovery, scope);
                if (!target.ref && !target.snapshot.text && !target.snapshot.files.length && !target.snapshot.images.length && !target.snapshot.attachments?.length)
                  document.update(scope, { text: currentDraft ?? "" }, null);
              } else setDrafts((current) => ({ ...current,
                [`new:${workspace.id}`]: current[`new:${workspace.id}`] ?? currentDraft ?? current[draftKey] ?? "" }));
              selectWorkspace(workspace.id);
            }}
            moreProjects={moreProjects}
            workspaceID={workspaceID} workspaces={workspaces} />
          : <V2Conversation client={client} onArchive={setArchiveCandidate}
            replyReading={unread.reading} readRequest={readRequest.threadID === selectedThreadID ? readRequest.revision : 0}
            readingEnabled={!compact && !(narrowLayout && sidebarVisible) && !archiveCandidate && !editingProject && !moveMutation.isPending}
            onOpenThread={openConversation}
            onBranchCreated={(thread) => {
              if (routeRef.current === route) openConversation(thread.id);
              else setBackgroundCreations((current) => [...current.filter(({ id }) => id !== thread.id), thread]);
            }}
            onOpenWorktree={(workspace) => {
              setImportedWorkspaces((current) => [...current.filter(({ id }) => id !== workspace.id), workspace]);
              selectWorkspace(workspace.id);
              setNewThreadModelRoute(null);
              navigate({ kind: "new" });
              closeNavigationSidebar();
            }}
            recordsRequested={route.panel === "records"} onOpenTool={openTool}
            reviewMemoryRef={reviewMemoryRef} reviewEntry={reviewEntry}
            onReviewEntryHandled={(requestID) => setReviewEntry((current) => current?.requestID === requestID ? undefined : current)}
            draft={drafts[draftKey] ?? ""} onDraftChange={updateDraft}
            onManageModels={() => openModels(false)}
            messageID={route.messageID} onExitMessage={() => navigate({ kind: "thread", threadID: selectedThreadID })}
            threadID={selectedThreadID} workspaces={workspaces} />}
      </div>
    </V2SidebarLayout>
    {browserAdoptionFailure?.generation === connectionGeneration && <div className="v2-toast" role="alert">
      {t("草稿浏览器未能附加到对话。可在工作区重新打开浏览器。", "The draft browser could not be attached to the conversation. Reopen the browser in the workspace.")}
      <button type="button" onClick={() => setBrowserAdoptionFailure(null)}>{t("关闭", "Dismiss")}</button>
    </div>}
    {backgroundCreations.length > 0 && <div className="v2-toast" role="status">
      {backgroundCreations.map((thread) => <div key={thread.id}>
        {t("对话已创建：", "Conversation created: ")}{thread.title}
        <button onClick={() => openConversation(thread.id)} type="button">{t("打开已创建的对话", "Open created conversation")}</button>
        <button aria-label={t(`关闭对话创建提示：${thread.title}`, `Dismiss conversation creation notice: ${thread.title}`)} onClick={() =>
          setBackgroundCreations((current) => current.filter((item) => item.id !== thread.id))} type="button">{t("关闭", "Close")}</button>
      </div>)}
    </div>}
    {(workspacesQuery.isError || threadsQuery.isError) && <div className="v2-toast" role="alert">
      {t("项目或对话列表加载失败，已有内容会保留。", "Projects or conversations could not be loaded. Existing content has been kept.")}
      <button className="v2-retry-action" onClick={() => { void workspacesQuery.refetch(); void threadsQuery.refetch(); }} type="button">{t("重试加载", "Retry loading")}</button>
    </div>}
    {persistenceWarning && <div className="v2-toast" role={recovery ? "alert" : "status"}>{persistenceWarning}</div>}
    <V2PersistenceConflicts />
    {unread.error && <div className="v2-toast" role="status">
      {t("未读回复暂未同步，已有标记会保留。", "Unread replies could not be refreshed. Existing markers have been kept.")}
      <button className="v2-retry-action" type="button" onClick={() => void unread.retry()}>{t("重试", "Retry")}</button>
    </div>}
    <V2ConfirmDialog busy={archiveMutation.isPending} confirmLabel={t("归档", "Archive")}
      description={t("对话将从侧栏隐藏，消息和执行记录会保留。可在设置中恢复。", "This hides the conversation from the sidebar. Messages and activity are kept. Restore it in Settings.")}
      error={archiveMutation.isError ? archiveErrorText(archiveMutation.error, t) : undefined}
      onCancel={() => { setArchiveCandidate(null); archiveMutation.reset(); }} onConfirm={confirmArchive}
      open={Boolean(archiveCandidate)} title={t("归档这个对话？", "Archive this conversation?")} />
  </div>;
}

export function V2WorkbenchEntry() {
  const client = useV2Client();
  return <V2Workbench client={client} />;
}
