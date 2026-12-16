import { lazy, useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type RefObject, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { useQuery } from "@tanstack/react-query";
import {
  FileCode2,
  FileDiff,
  FolderTree,
  Globe,
  LoaderCircle,
  Maximize2,
  Minimize2,
  Microscope,
  MoreHorizontal,
  PanelRightClose,
  PanelTop,
  Plus,
  SquareTerminal,
  X,
} from "lucide-react";
import type { APIClient } from "../../api/client";
import { readThreadReview } from "../../api/task-delivery";
import type { ThreadDetailView, WorkspaceView } from "../../api/types";
import type { FileEditReviewTarget } from "../../components/file-edit-panel";
import { useFileEditLeave } from "../../components/file-edit-drafts";
import { UserTerminalPanel } from "../../components/user-terminal-panel";
import { WorkspaceExplorer } from "../../components/workspace-explorer";
import { useModalFocusTrap } from "../../hooks/use-modal-focus-trap";
import { desktopSharedBrowserEnabled, desktopUserTerminalEnabled } from "../../lib/desktop-bridge";
import { useLocale } from "../../lib/locale";
import { localUIMessage } from "../../lib/local-ui-message";
import { staticPreviewFormat, type ApplicationPreviewRequest, type FileViewRequest, type PreviewDelivery } from "../application-preview-request";
import type { ReviewCommentResult } from "../review-comment-draft";
import {
  addWorkspaceFileTab,
  clampWorkspaceWidth,
  clearWorkspaceNotice,
  closeWorkspaceTab,
  defaultWorkspaceWidth,
  focusWorkspaceSingletonTab,
  hasLegacyWorkspaceTabs,
  maxWorkspaceTabsLimitNotice,
  minWorkspaceWidth,
  openWorkspaceFile,
  promptLegacyWorkspaceTabs,
  resizeWorkspaceByKey,
  resolveWorkspaceStorageConflict,
  restoreLegacyWorkspaceTabs,
  selectWorkspaceTab,
  setWorkspaceTerminalSession,
  setWorkspaceTerminalShell,
  setWorkspaceWidth,
  setWorkspaceFullView,
  updateWorkspaceFileTabPath,
  workspaceCollapseAriaLabel,
  workspaceScopeKey,
  workspaceSurfaceAriaLabel,
  workspaceStorageConflictNotice,
  workspaceStorageConflictChangedNotice,
  workspaceLegacyTabsNotice,
  workspaceTabTitle,
  workspaceTabTooltip,
  type ThreadWorkspaceState,
  type WorkspaceTab,
} from "../workspace-tabs";
import { V2IdentityDisclosure } from "./identity-disclosure";
import { V2LazySurface } from "./lazy-surface";
import { sharedWorkspaceTabKey, V2SharedBrowser } from "./shared-browser";
import type { TaskReviewToolMemory } from "./task-review-tools";
import "./workspace-dock.css";

const V2TaskReview = lazy(() => import("./task-review").then((module) => ({ default: module.V2TaskReview })));
const V2ApplicationPreview = lazy(() =>
  import("./application-preview").then((module) => ({ default: module.V2ApplicationPreview })));

type WorkspaceMenu = "add" | "records";

function sanitizeDomToken(value: string): string {
  return value.replace(/[^a-zA-Z0-9_-]/gu, "-");
}

function tabButtonID(threadID: string, tabID: string): string {
  return `v2-ws-tab-${sanitizeDomToken(threadID)}-${sanitizeDomToken(tabID)}`;
}

function tabPanelID(threadID: string, tabID: string): string {
  return `v2-ws-panel-${sanitizeDomToken(threadID)}-${sanitizeDomToken(tabID)}`;
}

function observeWorkspaceTabs(list: HTMLDivElement | null) {
  if (!list) return;
  const reveal = () => {
    const selected = list.querySelector('.v2-workspace-tab-item[data-active="true"]');
    if (!selected) return;
    const item = selected.getBoundingClientRect();
    const viewport = list.getBoundingClientRect();
    // Keep the title and close button together without moving focus or scrolling ancestors.
    if (item.left < viewport.left) list.scrollLeft += Math.floor(item.left - viewport.left);
    else if (item.right > viewport.right) list.scrollLeft += Math.ceil(item.right - viewport.right);
  };
  reveal();
  const resize = typeof ResizeObserver === "undefined" ? undefined : new ResizeObserver(reveal);
  resize?.observe(list);
  // Native browser tabs render into this list through a portal and update independently.
  const changes = new MutationObserver(reveal);
  changes.observe(list, { subtree: true, childList: true, characterData: true, attributeFilter: ["data-active"] });
  return () => { resize?.disconnect(); changes.disconnect(); };
}

function WorkspaceTabIcon({ tab }: { tab: WorkspaceTab }) {
  switch (tab.kind) {
    case "file":
      return tab.path && tab.path !== "."
        ? <FileCode2 aria-hidden="true" size={14} />
        : <FolderTree aria-hidden="true" size={14} />;
    case "terminal":
      return <SquareTerminal aria-hidden="true" size={14} />;
    case "preview":
      return <PanelTop aria-hidden="true" size={14} />;
    case "browser":
      return <Globe aria-hidden="true" size={14} />;
    case "review":
      return <FileDiff aria-hidden="true" size={14} />;
    case "records":
      return <Microscope aria-hidden="true" size={14} />;
  }
}

export function V2FileWorkspaceContent({
  client,
  threadID,
  workspaceID: defaultWorkspaceID,
  runID,
  initialPath = ".",
  initialLine,
  active,
  previewDelivery,
  fileView,
  onPathChange,
  onQuote,
  onReturnToDraft,
}: {
  client: APIClient;
  threadID?: string;
  workspaceID: string;
  runID: string;
  initialPath?: string;
  initialLine?: number;
  active?: boolean;
  previewDelivery?: string;
  fileView?: FileViewRequest;
  onPathChange?: (path: string) => void;
  onQuote?: (content: string) => ReviewCommentResult;
  onReturnToDraft?: () => void;
}) {
  const { t } = useLocale();
  const workspaceQuery = useQuery({
    queryKey: ["v2", "file-drawer-workspace", runID, defaultWorkspaceID, threadID],
    queryFn: async ({ signal }) => {
      if (!runID) return defaultWorkspaceID;
      if (typeof client.fileEditChangeSet === "function") {
        try {
          const changeSet = await client.fileEditChangeSet(runID, signal);
          if (changeSet?.workspace_id) return changeSet.workspace_id;
        } catch (error) {
          if (signal.aborted) throw error;
          // The task review can still confirm this exact Run's workspace.
        }
      }
      if (threadID && typeof client.get === "function") {
        const review = await readThreadReview(client, threadID, signal);
        const runMatch = review.runs?.find((r) => r.run_id === runID);
        if (runMatch) {
          if (runMatch.workspace_id) return runMatch.workspace_id;
          // A recorded Run with no workspace has an unavailable target;
          // neither the current target nor the source can replace it.
          throw new Error(t("此执行的文件目录当前不可用。", "The file directory for this run is currently unavailable."));
        }
        if (review.current_run_id === runID && review.target?.state === "available" && review.target.workspace_id) {
          return review.target.workspace_id;
        }
        const changeMatch = [...(review.applied_changes ?? []), ...(review.unapplied_changes ?? [])].find(
          (c) => c.run_id === runID && c.workspace_id
        );
        if (changeMatch?.workspace_id) return changeMatch.workspace_id;
      }
      throw new Error(t("尚未找到此执行的文件目录绑定。", "No file directory binding was found for this run."));
    },
    enabled: Boolean(runID || defaultWorkspaceID),
    staleTime: 30_000,
    retry: false,
  });

  const resolvedWorkspaceID = workspaceQuery.data ?? "";

  const runDetails = runID && <V2IdentityDisclosure identity={runID} identityLabel={t("执行 ID", "Run ID")} summary={t("执行信息", "Run details")} />;

  return <>
    {runDetails && (workspaceQuery.isLoading || workspaceQuery.isError) && <div className="v2-file-drawer-context">{runDetails}</div>}
    <div className="v2-file-drawer-body">
      {workspaceQuery.isLoading ? (
        <div className="v2-file-drawer-loading" role="status">
          <LoaderCircle className="spin" size={20} />
          <span>{t("正在确认工作区…", "Confirming workspace…")}</span>
        </div>
      ) : workspaceQuery.isError ? (
        <div className="v2-notice" role="alert">
          <p>{t("无法确认此执行的工作区。", "Could not confirm the workspace for this run.")}</p>
          <button className="compact-command" disabled={workspaceQuery.isFetching} onClick={() => void workspaceQuery.refetch()} type="button">
            {t("重试工作区确认", "Retry workspace check")}
          </button>
        </div>
      ) : (
        <WorkspaceExplorer
          active={active}
          previewDelivery={previewDelivery}
          fileView={fileView}
          client={client}
          workspaceID={resolvedWorkspaceID}
          runID={runID}
          runDetails={runDetails}
          initialPath={initialPath}
          initialLine={initialLine}
          onPathChange={onPathChange}
          onQuote={onQuote}
          onReturnToDraft={onReturnToDraft}
        />
      )}
    </div>
  </>;
}

export function V2WorkspaceDock({
  client,
  threadID,
  detail,
  currentRunID,
  delivery,
  fileView,
  workspaceName,
  working,
  docked,
  panelVisible,
  layout,
  state,
  fullViewShortcutLabel,
  onToggleFullView,
  onLiveWidthChange,
  onCollapse,
  returnFocusRef,
  canQuote,
  onAddComment,
  onReturnToDraft,
  onRequestChange,
  onOpenWorktree,
  previewStartRequest,
  canRequestPreviewStart,
  onRequestPreviewStart,
  reviewFileTarget,
  reviewToolTarget,
  reviewMemoryRef,
  recordsContent,
  onOpenRecordRun,
  onOpenRecordUIEvidence,
}: {
  client: APIClient;
  threadID: string;
  detail: ThreadDetailView;
  currentRunID: string;
  delivery?: PreviewDelivery;
  fileView?: FileViewRequest;
  workspaceName: string;
  working: boolean;
  docked: boolean;
  panelVisible: boolean;
  layout: { width: number; maximum: number };
  state: ThreadWorkspaceState;
  fullViewShortcutLabel: string;
  onToggleFullView: () => void;
  onLiveWidthChange?: (liveWidth: number | null) => void;
  onCollapse: () => void;
  returnFocusRef: RefObject<HTMLElement | null>;
  canQuote: boolean;
  onAddComment?: (content: string) => ReviewCommentResult;
  onReturnToDraft: () => void;
  onRequestChange: (content: string) => void;
  onOpenWorktree?: (workspace: WorkspaceView) => void;
  previewStartRequest?: ApplicationPreviewRequest | null;
  canRequestPreviewStart: boolean;
  onRequestPreviewStart: () => void;
  reviewFileTarget?: FileEditReviewTarget;
  reviewToolTarget?: { runID: string; tool: "github-review" };
  reviewMemoryRef?: RefObject<TaskReviewToolMemory>;
  recordsContent?: ReactNode;
  onOpenRecordRun?: () => void;
  onOpenRecordUIEvidence?: () => void;
}) {
  const { t } = useLocale();
  const scopeKey = workspaceScopeKey(threadID);
  const leaveFileEdit = useFileEditLeave();
  const collapseButtonRef = useRef<HTMLButtonElement>(null);
  const addAnchorRef = useRef<HTMLDivElement>(null);
  const addTriggerRef = useRef<HTMLButtonElement>(null);
  const tabTriggerRefs = useRef(new Map<string, HTMLButtonElement>());
  const [openMenu, setOpenMenu] = useState<WorkspaceMenu | null>(null);
  const [browserTabTarget, setBrowserTabTarget] = useState<HTMLDivElement | null>(null);
  const [previewNavigation, setPreviewNavigation] = useState<{ url: string; scope: string; runID: string }>();
  const browserFullViewBeforeFullscreen = useRef<boolean | null>(null);
  const recordsMenuAnchor = useRef<HTMLDivElement>(null);
  const recordsMenuTrigger = useRef<HTMLButtonElement>(null);
  const menuInitialFocus = useRef<"first" | "last">("first");
  const toggleMenu = (menu: WorkspaceMenu) => {
    menuInitialFocus.current = "first";
    setOpenMenu((current) => current === menu ? null : menu);
  };
  const closeMenu = (menu: WorkspaceMenu) => {
    setOpenMenu(null);
    (menu === "add" ? addTriggerRef : recordsMenuTrigger).current?.focus();
  };
  const dragRef = useRef<{
    pointerID: number;
    element: HTMLDivElement;
    originX: number;
    originWidth: number;
    maximum: number;
  } | null>(null);

  const activeTab = state.tabs.find((tab) => tab.id === state.activeTabID) ?? state.tabs.at(-1) ?? null;
  useEffect(() => {
    if (previewNavigation && (!panelVisible || previewNavigation.scope !== scopeKey || previewNavigation.runID !== currentRunID ||
      state.notice === maxWorkspaceTabsLimitNotice || (activeTab?.kind !== "preview" && activeTab?.kind !== "browser"))) {
      setPreviewNavigation(undefined);
    }
  }, [activeTab?.kind, panelVisible, state.notice, scopeKey, currentRunID, previewNavigation]);
  const collapsePanel = () => {
    leaveFileEdit(onCollapse);
  };

  const handleSelectTab = (tabID: string) => {
    if (tabID === activeTab?.id) return;
    if (activeTab?.kind === "file") {
      leaveFileEdit(() => selectWorkspaceTab(threadID, tabID));
      return;
    }
    selectWorkspaceTab(threadID, tabID);
  };

  // The dialog owns its opener for the whole visit, even when a file
  // replaces the preview picker and removes the focused button.
  const modalOpener = useRef<HTMLElement | null>(null);
  useLayoutEffect(() => {
    if (docked || !panelVisible) modalOpener.current = null;
    else if (!modalOpener.current?.isConnected) modalOpener.current = returnFocusRef.current;
  }, [docked, panelVisible, returnFocusRef]);
  const dialogRef = useModalFocusTrap<HTMLElement>(!docked && panelVisible, collapsePanel, false, collapseButtonRef, {
    isolateBackground: !docked && panelVisible,
    trapFocus: !docked && panelVisible,
    returnFocusRef: modalOpener,
  });
  useLayoutEffect(() => {
    if (!docked && panelVisible && document.activeElement === document.body) {
      collapseButtonRef.current?.focus({ preventScroll: true });
    }
  }, [activeTab?.id, docked, panelVisible]);

  useEffect(() => { setOpenMenu(null); }, [threadID, panelVisible, activeTab?.id]);
  useEffect(() => {
    if (!openMenu) return;
    const anchor = (openMenu === "add" ? addAnchorRef : recordsMenuAnchor).current;
    if (!anchor) return;
    const items = anchor.querySelectorAll<HTMLButtonElement>('[role="menuitem"]');
    items[menuInitialFocus.current === "last" ? items.length - 1 : 0]?.focus();
    const closeOutside = (event: MouseEvent) => {
      if (event.target instanceof Node && !anchor.contains(event.target)) {
        setOpenMenu((current) => current === openMenu ? null : current);
      }
    };
    document.addEventListener("click", closeOutside);
    return () => document.removeEventListener("click", closeOutside);
  }, [openMenu]);

  const onMenuKeyDown = (event: KeyboardEvent<HTMLDivElement>, menu: WorkspaceMenu) => {
    if (!(event.target instanceof Node) || !event.currentTarget.contains(event.target)) return;
    const isOpen = openMenu === menu;
    if (isOpen && event.key === "Escape") {
      event.stopPropagation();
      if (!event.nativeEvent.isComposing && event.keyCode !== 229) {
        event.preventDefault(); closeMenu(menu);
      }
      return;
    }
    if (isOpen && event.key === "Tab") { closeMenu(menu); return; }
    const arrow = event.key === "ArrowDown" || event.key === "ArrowUp";
    if (!arrow && (!isOpen || event.key !== "Home" && event.key !== "End")) return;
    event.preventDefault();
    if (!isOpen) {
      menuInitialFocus.current = event.key === "ArrowUp" ? "last" : "first";
      setOpenMenu(menu);
      return;
    }
    const items = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>('[role="menuitem"]'));
    const index = items.indexOf(event.target as HTMLButtonElement);
    const next = event.key === "Home" ? 0 : event.key === "End" ? items.length - 1
      : (index + (event.key === "ArrowUp" ? -1 : 1) + items.length) % items.length;
    items[next]?.focus();
  };

  const cancelResize = () => {
    if (!dragRef.current) return;
    const current = dragRef.current;
    dragRef.current = null;
    onLiveWidthChange?.(null);
    if (current.element.hasPointerCapture(current.pointerID)) {
      current.element.releasePointerCapture(current.pointerID);
    }
  };

  useEffect(() => {
    window.addEventListener("blur", cancelResize);
    window.addEventListener("resize", cancelResize);
    return () => {
      window.removeEventListener("blur", cancelResize);
      window.removeEventListener("resize", cancelResize);
    };
  }, []);

  const canResize = docked && panelVisible && !state.fullView;
  useEffect(() => {
    if (!canResize) cancelResize();
  }, [canResize]);

  if (!activeTab) return null;

  const onResizeKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.isDefaultPrevented() || event.nativeEvent.isComposing || event.ctrlKey || event.metaKey || event.altKey) return;
    if (event.key === "Escape" && dragRef.current) {
      event.preventDefault();
      event.stopPropagation();
      cancelResize();
      return;
    }
    if (dragRef.current) return;
    if (resizeWorkspaceByKey(threadID, event.key, layout.maximum)) event.preventDefault();
  };

  const onResizePointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0 || dragRef.current) return;
    event.preventDefault();
    event.currentTarget.focus();
    dragRef.current = {
      pointerID: event.pointerId,
      element: event.currentTarget,
      originX: event.clientX,
      originWidth: layout.width,
      maximum: layout.maximum,
    };
    event.currentTarget.setPointerCapture(event.pointerId);
    onLiveWidthChange?.(layout.width);
  };

  const onResizePointerMove = (event: PointerEvent<HTMLDivElement>) => {
    const current = dragRef.current;
    if (!current || current.pointerID !== event.pointerId) return;
    const next = clampWorkspaceWidth(current.originWidth + (current.originX - event.clientX), current.maximum);
    onLiveWidthChange?.(next);
  };

  const onResizePointerUp = (event: PointerEvent<HTMLDivElement>) => {
    const current = dragRef.current;
    if (!current || current.pointerID !== event.pointerId) return;
    const next = clampWorkspaceWidth(current.originWidth + (current.originX - event.clientX), current.maximum);
    dragRef.current = null;
    onLiveWidthChange?.(null);
    if (next !== current.originWidth) {
      setWorkspaceWidth(threadID, next);
    }
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
  };

  const handleCloseTab = (tab: WorkspaceTab) => {
    const performClose = () => {
      const index = state.tabs.findIndex((item) => item.id === tab.id);
      if (index === -1) return;
      if (state.tabs.length === 1) {
        closeWorkspaceTab(threadID, tab.id);
        onCollapse();
        return;
      }
      const nextFocusID = tab.id === activeTab.id
        ? (state.tabs[index + 1]?.id ?? state.tabs[index - 1]?.id ?? null)
        : activeTab.id;
      closeWorkspaceTab(threadID, tab.id);
      if (nextFocusID) {
        requestAnimationFrame(() => tabTriggerRefs.current.get(nextFocusID)?.focus());
      }
    };
    if (tab.kind === "file") {
      leaveFileEdit(performClose);
      return;
    }
    performClose();
  };

  const terminalAvailable = desktopUserTerminalEnabled();
  const browserAvailable = desktopSharedBrowserEnabled();
  const hasBrowserTab = browserAvailable && state.tabs.some((tab) => tab.kind === "browser");
  const hasTerminalTab = state.tabs.some((tab) => tab.id === "terminal");
  const fullViewLabel = state.fullView
    ? t("退出完整视图", "Exit full view")
    : t("进入完整视图", "Enter full view");
  const surfaceLabel = workspaceSurfaceAriaLabel(activeTab?.kind ?? "file", t);
  const collapseLabel = workspaceCollapseAriaLabel(activeTab?.kind ?? "file", t);

  const content = (
    <section
      aria-label={surfaceLabel}
      aria-modal={docked ? undefined : "true"}
      className={`v2-workspace-dock${docked ? " is-docked" : ""}${docked && state.fullView ? " is-full-view" : ""}${activeTab?.kind === "file" ? " v2-file-drawer" : activeTab?.kind === "terminal" ? " v2-terminal-drawer" : ""}`}
      data-active-kind={activeTab?.kind ?? "file"}
      onKeyDown={(event) => {
        if (!docked || event.key !== "Escape" || event.isDefaultPrevented() || event.nativeEvent.isComposing) return;
        if (event.target instanceof Element && event.target.closest(".xterm")) return;
        event.stopPropagation();
        collapsePanel();
      }}
      ref={dialogRef}
      role={docked ? "complementary" : "dialog"}
      tabIndex={-1}
    >
      <header className="v2-workspace-tabbar">
        <div className="v2-workspace-tabs-track">
          <div aria-label={t("右侧工作区标签", "Workspace tabs")} className="v2-workspace-tablist"
            ref={panelVisible ? observeWorkspaceTabs : undefined} role="tablist">
            {state.tabs.map((tab) => {
              if (tab.kind === "browser" && browserAvailable) return <div key={tab.id} className="v2-browser-tab-portal" ref={setBrowserTabTarget} />;
              const isActive = tab.id === activeTab.id;
              const title = workspaceTabTitle(tab, t);
              const tooltip = workspaceTabTooltip(tab, workspaceName, t);
              return (
                <div className="v2-workspace-tab-item" data-active={isActive} data-tab-kind={tab.kind} key={tab.id}>
                  <button
                    aria-controls={tabPanelID(threadID, tab.id)}
                    aria-pressed={isActive}
                    aria-selected={isActive}
                    className="v2-workspace-tab-trigger"
                    id={tabButtonID(threadID, tab.id)}
                    onAuxClick={(event) => {
                      if (event.button === 1) {
                        event.preventDefault();
                        handleCloseTab(tab);
                      }
                    }}
                    onClick={() => handleSelectTab(tab.id)}
                    onKeyDown={sharedWorkspaceTabKey}
                    ref={(node) => {
                      if (node) tabTriggerRefs.current.set(tab.id, node);
                      else tabTriggerRefs.current.delete(tab.id);
                    }}
                    role="tab"
                    tabIndex={isActive ? 0 : -1}
                    title={tooltip}
                    type="button"
                  >
                    <WorkspaceTabIcon tab={tab} />
                    <span className="v2-workspace-tab-title">{title}</span>
                  </button>
                  <button
                    aria-label={t(`关闭标签 ${title}`, `Close tab ${title}`)}
                    className="v2-workspace-tab-close"
                    onClick={() => handleCloseTab(tab)}
                    tabIndex={isActive ? 0 : -1}
                    title={tab.kind === "terminal"
                      ? t("关闭终端标签（进程继续运行）", "Close terminal tab (process keeps running)")
                      : t("关闭标签", "Close tab")}
                    type="button"
                  >
                    <X aria-hidden="true" size={13} />
                  </button>
                </div>
              );
            })}
          </div>
          <div className="v2-workspace-add-anchor" ref={addAnchorRef} onKeyDownCapture={(event) => onMenuKeyDown(event, "add")}>
            <button
              aria-expanded={openMenu === "add"}
              aria-controls={openMenu === "add" ? `v2-workspace-add-${sanitizeDomToken(threadID)}` : undefined}
              aria-haspopup="menu"
              aria-label={t("新建或切换工作区标签", "Open workspace tab")}
              className="v2-workspace-icon-btn"
              onClick={() => toggleMenu("add")}
              ref={addTriggerRef}
              title={t("打开标签", "Open tab")}
              type="button"
            >
              {hasBrowserTab ? <MoreHorizontal aria-hidden="true" size={15} /> : <Plus aria-hidden="true" size={15} />}
            </button>
            {openMenu === "add" && (
              <div className="v2-workspace-add-menu" id={`v2-workspace-add-${sanitizeDomToken(threadID)}`}
                aria-label={t("工作区标签", "Workspace tabs")} role="menu">
                <button
                  onClick={() => {
                    closeMenu("add");
                    if (activeTab?.kind === "file") {
                      leaveFileEdit(() => addWorkspaceFileTab(threadID, currentRunID));
                      return;
                    }
                    addWorkspaceFileTab(threadID, currentRunID);
                  }}
                  role="menuitem"
                  type="button"
                >
                  <FolderTree aria-hidden="true" size={15} />
                  <span>{t("新建文件标签", "New file tab")}</span>
                </button>
                <button
                  onClick={() => {
                    closeMenu("add");
                    if (activeTab?.kind === "file") {
                      leaveFileEdit(() => focusWorkspaceSingletonTab(threadID, "terminal"));
                      return;
                    }
                    focusWorkspaceSingletonTab(threadID, "terminal");
                  }}
                  role="menuitem"
                  type="button"
                >
                  <SquareTerminal aria-hidden="true" size={15} />
                  <span>{t("终端", "Terminal")}</span>
                </button>
                <button
                  onClick={() => {
                    closeMenu("add");
                    if (activeTab?.kind === "file") {
                      leaveFileEdit(() => focusWorkspaceSingletonTab(threadID, "preview"));
                      return;
                    }
                    focusWorkspaceSingletonTab(threadID, "preview");
                  }}
                  role="menuitem"
                  type="button"
                >
                  <PanelTop aria-hidden="true" size={15} />
                  <span>{t("应用预览", "App preview")}</span>
                </button>
                {browserAvailable && <button role="menuitem" type="button" onClick={() => {
                  closeMenu("add");
                  const open = () => focusWorkspaceSingletonTab(threadID, "browser");
                  if (activeTab.kind === "file") leaveFileEdit(open); else open();
                }}><Globe aria-hidden="true" size={15} /><span>{t("浏览器", "Browser")}</span></button>}
                {hasBrowserTab && <button role="menuitem" type="button" onClick={() => {
                  closeMenu("add");
                  handleCloseTab(state.tabs.find((tab) => tab.kind === "browser")!);
                }}><X aria-hidden="true" size={15} /><span>{t("关闭浏览器面板", "Close browser panel")}</span></button>}
                <button
                  onClick={() => {
                    closeMenu("add");
                    if (activeTab?.kind === "file") {
                      leaveFileEdit(() => focusWorkspaceSingletonTab(threadID, "review"));
                      return;
                    }
                    focusWorkspaceSingletonTab(threadID, "review");
                  }}
                  role="menuitem"
                  type="button"
                >
                  <FileDiff aria-hidden="true" size={15} />
                  <span>{t("改动与交付", "Changes and delivery")}</span>
                </button>
                <button onClick={() => {
                  closeMenu("add");
                  const open = () => focusWorkspaceSingletonTab(threadID, "records");
                  if (activeTab.kind === "file") leaveFileEdit(open);
                  else open();
                }} role="menuitem" type="button">
                  <Microscope aria-hidden="true" size={15} /><span>{t("执行记录", "Execution records")}</span>
                </button>
                {hasLegacyWorkspaceTabs(threadID) && <button onClick={() => {
                  closeMenu("add");
                  promptLegacyWorkspaceTabs(threadID);
                }} role="menuitem" type="button">
                  <FolderTree aria-hidden="true" size={15} /><span>{t("查看旧标签恢复选项", "Review old tabs for restore")}</span>
                </button>}
              </div>
            )}
          </div>
        </div>
        <div className="v2-workspace-window-actions">
          {activeTab.kind === "records" && (onOpenRecordRun || onOpenRecordUIEvidence) && <div
            className="v2-workspace-add-anchor" ref={recordsMenuAnchor} onKeyDownCapture={(event) => onMenuKeyDown(event, "records")}>
            <button aria-label={t("执行记录选项", "Execution record options")} aria-expanded={openMenu === "records"}
              aria-haspopup="menu" aria-controls={openMenu === "records" ? `v2-record-options-${sanitizeDomToken(threadID)}` : undefined}
              className="v2-workspace-icon-btn" ref={recordsMenuTrigger} type="button"
              onClick={() => toggleMenu("records")}>
              <MoreHorizontal aria-hidden="true" size={16} />
            </button>
            {openMenu === "records" && <div className="v2-workspace-add-menu v2-workspace-records-menu" role="menu"
              id={`v2-record-options-${sanitizeDomToken(threadID)}`} aria-label={t("执行记录选项", "Execution record options")}>
              {onOpenRecordRun && <button role="menuitem" type="button" onClick={() => { closeMenu("records"); onOpenRecordRun(); }}>
                {t("运行与工具", "Runs and tools")}</button>}
              {onOpenRecordUIEvidence && <button role="menuitem" type="button" onClick={() => { closeMenu("records"); onOpenRecordUIEvidence(); }}>
                {t("界面观察证据", "UI evidence")}</button>}
            </div>}
          </div>}
          {docked && (
            <button
              aria-label={fullViewLabel}
              aria-pressed={state.fullView}
              className="v2-workspace-icon-btn has-kbd-tooltip"
              onClick={onToggleFullView}
              type="button"
            >
              {state.fullView ? <Minimize2 aria-hidden="true" size={15} /> : <Maximize2 aria-hidden="true" size={15} />}
              <span aria-hidden="true" className="v2-workspace-kbd-tooltip">
                <span>{fullViewLabel}</span>
                {fullViewShortcutLabel && <kbd>{fullViewShortcutLabel}</kbd>}
              </span>
            </button>
          )}
          <button
            aria-label={collapseLabel}
            className="v2-workspace-icon-btn"
            onClick={collapsePanel}
            ref={collapseButtonRef}
            title={t("收起面板（保留已打开标签与运行中的终端）", "Collapse panel (keeps open tabs and running terminals)")}
            type="button"
          >
            {docked ? <PanelRightClose aria-hidden="true" size={16} /> : <X aria-hidden="true" size={16} />}
          </button>
        </div>
      </header>
      {state.notice && (
        <div className="v2-workspace-notice" role="status">
          <span>{state.notice === workspaceLegacyTabsNotice
            ? t(workspaceLegacyTabsNotice, "Old workspace tabs were found, but their connection is unknown. Restore them only if they belong here; this replaces the current tabs.")
            : state.notice === workspaceStorageConflictNotice
            ? t(workspaceStorageConflictNotice, "Another window changed the workspace tabs. Your unsaved tabs are preserved; choose which version to keep.")
            : state.notice === workspaceStorageConflictChangedNotice
            ? t(workspaceStorageConflictChangedNotice, "Another window changed the workspace tabs again. Please choose which version to keep.")
            : localUIMessage(state.notice, t)}</span>
          {state.notice === workspaceStorageConflictNotice || state.notice === workspaceStorageConflictChangedNotice ? <>
            <button type="button" onClick={() => resolveWorkspaceStorageConflict(threadID, "local")}>{t("保留本窗口标签", "Keep this window's tabs")}</button>
            <button type="button" onClick={() => resolveWorkspaceStorageConflict(threadID, "remote")}>{t("使用另一窗口标签", "Use the other window's tabs")}</button>
          </> : state.notice === workspaceLegacyTabsNotice ? <>
            <button type="button" onClick={() => leaveFileEdit(() => restoreLegacyWorkspaceTabs(threadID))}>{t("恢复旧标签", "Restore old tabs")}</button>
            <button type="button" onClick={() => clearWorkspaceNotice(threadID)}>{t("暂不恢复", "Not now")}</button>
          </> : <button
            aria-label={t("关闭提示", "Dismiss notice")}
            className="v2-workspace-notice-close"
            onClick={() => clearWorkspaceNotice(threadID)}
            type="button"
          >
            <X aria-hidden="true" size={13} />
          </button>}
        </div>
      )}
      <div className="v2-workspace-dock-body">
        {panelVisible && activeTab.id === "records" && <div
          aria-labelledby={tabButtonID(threadID, "records")}
          className="v2-workspace-tabpanel"
          id={tabPanelID(threadID, "records")}
          role="tabpanel"
        >{recordsContent}</div>}
        {state.tabs.filter((tab) => tab.kind === "file").map((tab) => (
          <div
            aria-labelledby={tabButtonID(threadID, tab.id)}
            className="v2-workspace-tabpanel"
            hidden={tab.id !== activeTab.id}
            id={tabPanelID(threadID, tab.id)}
            key={tab.id}
            role="tabpanel"
          >
            <V2FileWorkspaceContent
              active={panelVisible && tab.id === activeTab.id}
              fileView={fileView?.threadID === threadID && fileView.runID === (tab.runID || currentRunID) &&
                fileView.path === tab.path ? fileView : undefined}
              previewDelivery={delivery && (tab.runID || currentRunID) === delivery.runID && delivery.paths.includes(tab.path) ? delivery.id : undefined}
              client={client}
              threadID={threadID}
              workspaceID={detail.thread.workspace_id ?? ""}
              runID={tab.runID || currentRunID}
              initialPath={tab.path}
              initialLine={tab.line}
              onPathChange={(nextPath) => updateWorkspaceFileTabPath(threadID, tab.id, nextPath, scopeKey)}
              onQuote={canQuote && onAddComment
                ? (content) => onAddComment(`${t("任务：", "Thread: ")}${threadID}\n${content}`)
                : undefined}
              onReturnToDraft={onReturnToDraft}
            />
          </div>
        ))}
        {hasTerminalTab && (
          <div
            aria-labelledby={tabButtonID(threadID, "terminal")}
            className="v2-workspace-tabpanel"
            hidden={activeTab.id !== "terminal"}
            id={tabPanelID(threadID, "terminal")}
            role="tabpanel"
          >
            <div className="v2-terminal-drawer-body">
              {terminalAvailable ? (
                <UserTerminalPanel
                  active={panelVisible && activeTab.id === "terminal"}
                  onQuote={canQuote && onAddComment
                    ? (content) => onAddComment(`${t("任务：", "Thread: ")}${threadID}\n${content}`)
                    : undefined}
                  onReturnToDraft={onReturnToDraft}
                  onSession={(sessionID, expectedSessionID) =>
                    setWorkspaceTerminalSession(threadID, sessionID, expectedSessionID, scopeKey)}
                  onShellChange={(shellName) => setWorkspaceTerminalShell(threadID, shellName, scopeKey)}
                  recoverable={state.hadTerminalSession}
                  runID={currentRunID}
                  sessionID={state.terminalSessionID}
                />
              ) : (
                <div className="v2-terminal-disabled-notice" role="status">
                  <SquareTerminal aria-hidden="true" size={24} />
                  <p>{t("本机终端仅在 Universal-Code 桌面端可用。", "The local terminal requires the Universal-Code desktop app.")}</p>
                </div>
              )}
            </div>
          </div>
        )}
        {/*
          Preview and review surfaces are intentionally lazy mounted only when active & visible.
          This prevents background service polling, memory overhead, and duplicate DOM status
          announcements (e.g. composer vs preview startup banner). State continuity (targets,
          runIDs, review memory) is maintained at the conversation parent level.
        */}
        {state.tabs.some((tab) => tab.kind === "browser") && <div className="v2-workspace-tabpanel" hidden={!panelVisible || activeTab.id !== "browser"}>
          {browserAvailable ? <V2SharedBrowser workspaceID={detail.thread.workspace_id ?? ""} threadID={threadID} runID={currentRunID}
            previewNavigation={previewNavigation?.scope === scopeKey && previewNavigation.runID === currentRunID ? previewNavigation : undefined}
            onPreviewConsumed={() => setPreviewNavigation(undefined)}
            tabBarTarget={browserTabTarget} active={panelVisible && activeTab.id === "browser"} onActivate={() => handleSelectTab("browser")}
            tools={[
              { id: "files", label: t("文件", "Files"), icon: <FolderTree size={20} aria-hidden="true" />, onOpen: () => addWorkspaceFileTab(threadID, currentRunID) },
              { id: "changes", label: t("变更", "Changes"), icon: <FileDiff size={20} aria-hidden="true" />, onOpen: () => focusWorkspaceSingletonTab(threadID, "review") },
              ...(terminalAvailable ? [{ id: "terminal", label: t("终端", "Terminal"), icon: <SquareTerminal size={20} aria-hidden="true" />, onOpen: () => focusWorkspaceSingletonTab(threadID, "terminal") }] : []),
              { id: "preview", label: t("应用预览", "App preview"), icon: <PanelTop size={20} aria-hidden="true" />, onOpen: () => focusWorkspaceSingletonTab(threadID, "preview") },
            ]}
            onFullscreenChange={(fullscreen) => {
              if (fullscreen) {
                browserFullViewBeforeFullscreen.current = state.fullView;
                setWorkspaceFullView(threadID, true);
              } else if (browserFullViewBeforeFullscreen.current !== null) {
                setWorkspaceFullView(threadID, browserFullViewBeforeFullscreen.current);
                browserFullViewBeforeFullscreen.current = null;
              }
            }} />
            : <p role="status">{t("此连接未提供交互浏览器。", "The interactive browser is unavailable on this connection.")}</p>}
        </div>}
        {panelVisible && activeTab.id === "preview" && (
          <div
            aria-labelledby={tabButtonID(threadID, "preview")}
            className="v2-workspace-tabpanel"
            id={tabPanelID(threadID, "preview")}
            role="tabpanel"
          >
            <V2LazySurface
              errorLabel={t("应用预览", "App preview")}
              loadingText={t("正在加载应用预览…", "Loading app preview…")}
              onDismiss={collapsePanel}
              resetKey={threadID}
            >
              <V2ApplicationPreview
                files={[...new Set([...(delivery?.paths ?? []), ...state.tabs.flatMap((tab) =>
                  tab.kind === "file" && (tab.runID || currentRunID) === currentRunID && staticPreviewFormat(tab.path) ? [tab.path] : [])])]}
                onOpenFile={(path) => path ? openWorkspaceFile(threadID, { path, runID: currentRunID }) : addWorkspaceFileTab(threadID, currentRunID)}
                onOpenBrowser={browserAvailable ? (url) => {
                  setPreviewNavigation(url ? { url, scope: scopeKey, runID: currentRunID } : undefined);
                  focusWorkspaceSingletonTab(threadID, "browser");
                } : undefined}
                canRequestStart={canRequestPreviewStart}
                client={client}
                embedded
                key={threadID}
                onClose={collapsePanel}
                onRequestStart={onRequestPreviewStart}
                returnFocusRef={returnFocusRef}
                runID={currentRunID}
                startRequest={previewStartRequest}
                threadID={threadID}
              />
            </V2LazySurface>
          </div>
        )}
        {panelVisible && activeTab.id === "review" && (
          <div
            aria-labelledby={tabButtonID(threadID, "review")}
            className="v2-workspace-tabpanel"
            id={tabPanelID(threadID, "review")}
            role="tabpanel"
          >
            <V2LazySurface
              errorLabel={t("改动审阅", "Change review")}
              loadingText={t("正在加载改动审阅…", "Loading change review…")}
              onDismiss={collapsePanel}
              resetKey={threadID}
            >
              <V2TaskReview
                client={client}
                detail={detail}
                embedded
                initialFileTarget={reviewFileTarget}
                initialToolTarget={reviewToolTarget}
                key={threadID}
                onAddComment={canQuote ? onAddComment : undefined}
                onClose={collapsePanel}
                onOpenWorktree={onOpenWorktree}
                onRequestChange={onRequestChange}
                returnFocusRef={returnFocusRef}
                toolMemoryRef={reviewMemoryRef}
                working={working}
              />
            </V2LazySurface>
          </div>
        )}
      </div>
      <div
        aria-controls={docked ? `v2-workbench-slot-${sanitizeDomToken(threadID)}` : undefined}
        aria-label={t("调整右侧工作区宽度", "Resize workspace panel")}
        aria-orientation="vertical"
        aria-valuemax={layout.maximum}
        aria-valuemin={minWorkspaceWidth}
        aria-valuenow={layout.width}
        aria-valuetext={t(`${layout.width} 像素`, `${layout.width} pixels`)}
        className="v2-workspace-resize-handle"
        hidden={!canResize}
        onDoubleClick={() => setWorkspaceWidth(threadID, defaultWorkspaceWidth)}
        onKeyDown={onResizeKeyDown}
        onLostPointerCapture={(event) => {
          if (dragRef.current?.pointerID === event.pointerId) cancelResize();
        }}
        onPointerCancel={(event) => {
          if (dragRef.current?.pointerID === event.pointerId) cancelResize();
        }}
        onPointerDown={onResizePointerDown}
        onPointerMove={onResizePointerMove}
        onPointerUp={onResizePointerUp}
        role="separator"
        tabIndex={canResize ? 0 : -1}
        title={t("拖动调整右侧工作区宽度；双击或 Enter 恢复默认", "Drag to resize workspace panel; double-click or Enter to reset")}
      />
    </section>
  );

  return docked ? content : createPortal(
    <div
      className="v2-detail-backdrop"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) collapsePanel();
      }}
      role="presentation"
    >
      {content}
    </div>,
    document.body,
  );
}
