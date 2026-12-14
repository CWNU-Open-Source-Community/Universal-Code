import { lazy, Suspense, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArchiveRestore, ArrowRight, Blocks, Box, Cpu, Globe, History, Search, ShieldCheck, SlidersHorizontal, Trash2 } from "lucide-react";
import type { APIClient } from "../../api/client";
import type { ProviderDefinitionView, TaskBudgetSettings, ThreadDetailView, ThreadView, WebAccessMode, WorkspaceView } from "../../api/types";
import {
  applyUniversalCodeGlassSettings,
  applyUniversalCodeTheme,
  defaultUniversalCodeGlassSettings,
  defaultUniversalCodeReviewColors,
  universalCodeGlassPresets,
  universalCodeThemes,
  readUniversalCodeGlassSettings,
  readUniversalCodeReviewColors,
  readUniversalCodeThemePreference,
  resetUniversalCodeGlassSettings,
  resetUniversalCodeReviewColors,
  saveUniversalCodeReviewColors,
  useUniversalCodeTheme,
  type UniversalCodeGlassPreset,
  type UniversalCodeGlassSettings,
  type UniversalCodeReviewColors,
  type UniversalCodeTheme,
  type UniversalCodeThemePreference,
} from "../../lib/appearance";
import { settingsCategory, type V2SettingsSection } from "../settings-navigation";
import { v2QueryKeys } from "../query-keys";
import { modelDisplayName, useConversationModels } from "../conversation-models";
import { SettingsDialog } from "./settings-ui";
import { V2ConfirmDialog } from "./dialog";
import { ModelSettingsPage } from "./model-settings-page";
import { PermissionSettings } from "./permission-settings";
import { saveChatPreferences, useChatPreferences, type SendPreference } from "../chat-preferences";
import { V2KeyboardSettings } from "./keyboard-settings";
import { V2NotificationSettings } from "./notification-settings";
import { V2ProjectlessDirectorySettings } from "./projectless-directory-settings";
import { webAccessModeLabel } from "./web-access-mode";
import { V2WebAccessSettings } from "./web-access-settings";
import { TypographySettingsPanel } from "./typography-settings";
import { desktopBridgeAvailable } from "../../lib/desktop-bridge";
import { useLocale } from "../../lib/locale";
import type { ProjectSkillChoice } from "../../api/project-skills";
import { ConnectionCheck, V2AboutSettings, V2ExtensionSettings, V2RecordPreferences, V2SkillSettings } from "./advanced-settings";
import "./secondary-page.css";
import "./settings.css";

const TaskConfigurationSettings = lazy(() => import("./task-configuration-settings").then((module) => ({ default: module.TaskConfigurationSettings })));
const EnvironmentSettings = lazy(() => import("./environment-settings").then((module) => ({ default: module.EnvironmentSettings })));
const UsageSettings = lazy(() => import("./usage-settings").then((module) => ({ default: module.UsageSettings })));

function SettingRow({ title, detail, children }: { title: string; detail?: string; children: React.ReactNode }) {
  return <div className="v2-setting-row"><div><strong>{title}</strong>{detail && <span>{detail}</span>}</div>
    <div className="v2-setting-value">{children}</div></div>;
}

function ConnectionsSettings({ client, threadID, sourceRunID, onSelect, onOpenGithubReview, onOpenTask,
  workspaces, draftWorkspaceID, defaultWebAccessMode }: {
  workspaces: WorkspaceView[]; draftWorkspaceID?: string; defaultWebAccessMode: WebAccessMode;
  client: APIClient; threadID: string; sourceRunID?: string; onSelect: (section: V2SettingsSection) => void;
  onOpenGithubReview?: (runID: string) => void; onOpenTask?: (workspaceID?: string) => void;
}) {
  const { t } = useLocale();
  const thread = useQuery({ queryKey: v2QueryKeys.thread(threadID), enabled: Boolean(threadID),
    queryFn: ({ signal }) => client.get<ThreadDetailView>(`/threads/${encodeURIComponent(threadID)}`, {}, signal) });
  const detail = !thread.isError && thread.data?.thread.id === threadID ? thread.data : undefined;
  const run = sourceRunID ? detail?.runs.find((item) => item.run.id === sourceRunID)?.run
    ?? (detail?.active_run?.id === sourceRunID ? detail.active_run : detail?.last_run?.id === sourceRunID ? detail.last_run : undefined)
    : detail?.active_run ?? detail?.last_run;
  const { catalog, defaultModel } = useConversationModels(client, true);
  const modelSummary = !client.hasModelControl ? undefined
    : catalog.isError ? t("读取失败", "Couldn’t load models")
    : catalog.isPending ? t("正在读取…", "Loading…")
    : defaultModel ? t("新对话", "New chats") + " · " + modelDisplayName(defaultModel.model)
    : t("暂无可用模型", "No available models");
  const [showRecord, setShowRecord] = useState(false);
  const workspace = workspaces.find(({ id }) => id === (threadID ? detail?.thread.workspace_id : draftWorkspaceID));
  const link = (id: V2SettingsSection, Icon: typeof Cpu, name: string, value?: string) =>
    <button onClick={() => onSelect(id)} type="button">
      <Icon aria-hidden="true" size={17} /><span>{name}{value && <small>{value}</small>}</span>
      <ArrowRight aria-hidden="true" size={15} /></button>;
  return <>
    <header className="v2-settings-heading"><h1>{t("连接概览", "Connections")}</h1>
      <div className="v2-settings-actions">
        <ConnectionCheck client={client} />
        {onOpenTask && <button className="v2-settings-button is-primary" onClick={() => onOpenTask()} type="button">
          {threadID ? t("返回任务", "Return to task") : t("开始任务", "Start a task")}<ArrowRight aria-hidden="true" size={15} /></button>}
      </div>
    </header>
    <nav className="v2-connection-navigation" aria-label={t("连接与环境设置", "Connection and environment settings")}>
      <section aria-labelledby="connection-tools"><h2 id="connection-tools">{t("工具与环境", "Tools and environment")}</h2>
        {link("models", Cpu, t("模型连接", "Model connections"), modelSummary)}
        {link("configuration", Globe, t("网页访问", "Web access"),
          t("新对话", "New chats") + " · " + webAccessModeLabel(defaultWebAccessMode, t))}
        {link("extensions", Blocks, t("扩展", "Extensions"), workspace?.name ??
          (!threadID && !draftWorkspaceID && workspaces.length ? t("全部工作区", "All workspaces") : undefined))}
        {link("environment", Box, t("执行环境", "Execution environment"))}
      </section>
      <section aria-labelledby="connection-task"><h2 id="connection-task">{detail?.thread.title || t("任务", "Task")}</h2>
        {link("task-configuration", SlidersHorizontal, t("任务配置", "Task configuration"))}
        {threadID && link("permissions", ShieldCheck, t("任务权限", "Task permissions"))}
        {run && onOpenGithubReview && <button onClick={() => onOpenGithubReview(run.id)} type="button">
          <History aria-hidden="true" size={17} /><span>{t("GitHub 连接与审阅", "GitHub connections & review")}</span>
          <ArrowRight aria-hidden="true" size={15} /></button>}
        {threadID && thread.isPending && <p role="status">{t("正在读取任务…", "Loading task…")}</p>}
        {threadID && thread.isError && <p role="alert">{t("无法读取任务。", "Couldn’t load the task.")}
          <button className="v2-setting-link" onClick={() => void thread.refetch()} type="button">{t("重新读取任务", "Reload task")}</button></p>}
        {sourceRunID && detail && !run && <p role="alert">{t("找不到这次运行，无法打开对应的 GitHub 审阅。", "This run is unavailable. Its GitHub review cannot be opened.")}</p>}
      </section>
    </nav>
    {run && <button className="v2-settings-button" onClick={() => setShowRecord(true)} type="button">
      {t("查看任务和执行 ID", "View task and run IDs")}</button>}
    {run && <SettingsDialog title={t("任务和执行 ID", "Task and run IDs")} open={showRecord} onClose={() => setShowRecord(false)}>
      <dl className="v2-settings-facts"><div><dt>{t("任务 ID", "Task ID")}</dt><dd>{threadID}</dd></div>
        <div><dt>{t("执行 ID", "Run ID")}</dt><dd>{run.id}</dd></div></dl></SettingsDialog>}
  </>;
}

function GeneralSettings({ client }: { client: APIClient }) {
  const { locale, setLocale, t } = useLocale();
  const { send } = useChatPreferences();
  const [saveError, setSaveError] = useState(false);
  return <>
    <header className="v2-settings-heading"><h1>{t("常规", "General")}</h1></header>
    <section className="v2-settings-section v2-general" aria-label={t("常规", "General")}>
      <div className="v2-settings-card">
        <SettingRow title={t("语言", "Language")}>
          <div className="v2-setting-segmented" role="group" aria-label={t("界面语言", "Interface language")}>
            <button aria-pressed={locale === "zh-CN"} onClick={() => setLocale("zh-CN")} type="button">中文</button>
            <button aria-pressed={locale === "en-US"} onClick={() => setLocale("en-US")} type="button">English</button>
          </div>
        </SettingRow>
        <SettingRow title={t("发送消息", "Send messages")} detail={send === "modifier"
          ? undefined : t("Shift + Enter 换行，列表和代码块内按 Enter 继续编辑。", "Shift + Enter adds a line. Enter continues lists and code blocks.")}>
          <select aria-label={t("Enter 发送偏好", "Enter send preference")} value={send} onChange={(event) => {
            try { saveChatPreferences({ send: event.target.value as SendPreference }); setSaveError(false); }
            catch { setSaveError(true); }
          }}>
            <option value="enter">{t("Enter 发送", "Enter sends")}</option>
            <option value="multiline">{t("多行消息用 Ctrl／⌘+Enter", "Ctrl/⌘+Enter for multiline messages")}</option>
            <option value="modifier">{t("始终用 Ctrl／⌘+Enter", "Always use Ctrl/⌘+Enter")}</option>
          </select>
        </SettingRow>
        {saveError && <p role="alert">{t("发送偏好未能保存，请检查本机存储后重试。", "Could not save the send preference. Check local storage and try again.")}</p>}
      </div>
      <V2NotificationSettings />
      <V2ProjectlessDirectorySettings client={client} />
    </section>
  </>;
}

function SketchbookPreview() {
  return <g fill="var(--universal-code-sketch-wash)" stroke="var(--universal-code-sketch-line)" strokeLinejoin="round">
    <rect x="9" y="15" width="19" height="8" rx="2" fill="var(--universal-code-primary-bg)" />
    <path d="m44 40 28-1m-29 5 31-1m-28 3 17-2m14-9 3-4m-6 2 1-5" strokeLinecap="round" />
    <circle cx="92" cy="36" r="7" fill="var(--universal-code-window)" strokeWidth="1.7" />
    <path d="m97 41 8 7" strokeWidth="3.5" strokeLinecap="round" />
    <path d="M89 37q0-4 3-4t2 4q-2 2-5 0" fill="var(--universal-code-sketch-ink)" />
  </g>;
}

function ThemePreviewWindow({ theme }: { theme: UniversalCodeTheme }) {
  return <svg className="v2-theme-window" data-universal-code-theme={theme} viewBox="0 0 120 80" fill="none">
    <rect className="v2-theme-canvas" width="120" height="80" rx="9" />
    <rect className="v2-theme-sidebar" x="5" y="5" width="27" height="70" rx="5" />
    <rect className="v2-theme-panel" x="36" y="5" width="79" height="70" rx="5" />
    {theme === "sketchbook" ? <SketchbookPreview /> : <>
      <path className="v2-theme-mark" d="M12 13h5v5h-5zM18 19h5v5h-5z" />
      <path className="v2-theme-line" d="M62 16h43M46 30h47M46 42h42" />
      <path className="v2-theme-line is-muted" d="M46 24h33M46 36h54" />
    </>}
    <path className="v2-theme-line is-muted" d="M12 33h13M12 39h10M12 45h12" />
    <rect className="v2-theme-input" x="43" y="53" width="65" height="16" rx="5" />
    <path className="v2-theme-line is-muted" d="M49 59h22" />
    <circle className="v2-theme-mark" cx="101" cy="63" r="2.5" />
  </svg>;
}

function AppearanceSettings() {
  const { t } = useLocale();
  const themeLabels: Record<UniversalCodeThemePreference, string> = {
    system: t("系统", "System"),
    light: t("浅色", "Light"),
    dark: t("深色", "Dark"),
    glass: t("雾透", "Mist"),
    sketchbook: t("速写本", "Sketchbook"),
  };
  const [theme, setTheme] = useState<UniversalCodeThemePreference>(() => readUniversalCodeThemePreference());
  const [glass, setGlass] = useState<UniversalCodeGlassSettings>(() => readUniversalCodeGlassSettings());
  const appliedTheme = useUniversalCodeTheme();
  const [reviewColors, setReviewColors] = useState<UniversalCodeReviewColors>(() => readUniversalCodeReviewColors()[appliedTheme]);
  useEffect(() => {
    setReviewColors(readUniversalCodeReviewColors()[appliedTheme]);
  }, [appliedTheme]);
  const select = (next: UniversalCodeThemePreference) => {
    setTheme(next);
    applyUniversalCodeTheme(next);
  };
  const updateGlass = (patch: Partial<UniversalCodeGlassSettings>) => {
    setGlass(applyUniversalCodeGlassSettings(patch));
  };
  const applyPreset = (preset: UniversalCodeGlassPreset) => {
    updateGlass(universalCodeGlassPresets[preset]);
  };
  const resetGlass = () => {
    setGlass(resetUniversalCodeGlassSettings());
  };
  const activePreset: UniversalCodeGlassPreset | null =
    (["clear", "standard", "frosted"] as const).find(
      (key) =>
        glass.blur === universalCodeGlassPresets[key].blur &&
        glass.frost === universalCodeGlassPresets[key].frost &&
        glass.brightness === universalCodeGlassPresets[key].brightness,
    ) ?? null;
  const isDefaultGlass =
    glass.mode === defaultUniversalCodeGlassSettings.mode &&
    glass.blur === defaultUniversalCodeGlassSettings.blur &&
    glass.frost === defaultUniversalCodeGlassSettings.frost &&
    glass.brightness === defaultUniversalCodeGlassSettings.brightness &&
    glass.glow === defaultUniversalCodeGlassSettings.glow;
  const updateReviewColor = (key: "add" | "remove", value: string) => {
    setReviewColors(saveUniversalCodeReviewColors(appliedTheme, key === "add" ? { add: value } : { remove: value }));
  };
  const resetReviewColors = () => {
    setReviewColors(resetUniversalCodeReviewColors(appliedTheme));
  };
  const isDefaultReviewColors =
    reviewColors.add === defaultUniversalCodeReviewColors[appliedTheme].add &&
    reviewColors.remove === defaultUniversalCodeReviewColors[appliedTheme].remove;
  return <>
    <header className="v2-settings-heading"><h1>{t("外观", "Appearance")}</h1></header>
    <section className="v2-settings-section" aria-label={t("主题", "Theme")}>
      <div className="v2-theme-options" role="group" aria-label={t("应用主题", "App theme")}>
        {(["system", ...universalCodeThemes] as const).map((option) => <button aria-pressed={theme === option}
          key={option} onClick={() => select(option)} type="button">
          <span aria-hidden="true" className={`v2-theme-preview theme-${option}`}>
            <ThemePreviewWindow theme={option === "system" ? "light" : option} />
            {option === "system" && <ThemePreviewWindow theme="dark" />}
          </span>
          <strong>{themeLabels[option]}</strong>
        </button>)}</div>
    </section>
    {theme === "glass" && <section className="v2-settings-section" aria-label={t("雾透玻璃参数", "Mist glass tuning")}>
      <header className="v2-settings-heading"><h2>{t("雾透材质", "Mist material")}</h2>
        <button className="v2-setting-link" disabled={isDefaultGlass} onClick={resetGlass} type="button">{t("还原默认值", "Reset material")}</button>
      </header>
      <div className="v2-settings-card v2-glass-settings-card">
        <SettingRow title={t("玻璃模式", "Glass mode")}>
          <div className="v2-setting-segmented" role="group" aria-label={t("玻璃模式", "Glass mode")}>
            <button aria-pressed={glass.mode === "mica"} onClick={() => updateGlass({ mode: "mica" })} type="button">{t("云母效果", "Mica")}</button>
            <button aria-pressed={glass.mode === "compat"} onClick={() => updateGlass({ mode: "compat" })} type="button">{t("兼容模式", "Compat")}</button>
          </div>
        </SettingRow>
        <SettingRow title={t("材质预设", "Material presets")}>
          <div className="v2-setting-segmented" role="group" aria-label={t("材质预设", "Material presets")}>
            <button aria-pressed={activePreset === "clear"} onClick={() => applyPreset("clear")} type="button">{t("清透", "Clear")}</button>
            <button aria-pressed={activePreset === "standard"} onClick={() => applyPreset("standard")} type="button">{t("标准", "Standard")}</button>
            <button aria-pressed={activePreset === "frosted"} onClick={() => applyPreset("frosted")} type="button">{t("磨砂", "Frosted")}</button>
          </div>
        </SettingRow>
        <SettingRow title={t("玻璃模糊度", "Glass blur")}>
          <div className="v2-glass-slider-control">
            <input aria-label={t("玻璃模糊度", "Glass blur")} max={40} min={0}
              onChange={(event) => updateGlass({ blur: Number(event.currentTarget.value) })}
              step={0.5} type="range" value={glass.blur} />
            <output aria-live="off">{glass.blur} px</output>
          </div>
        </SettingRow>
        <SettingRow title={t("磨砂度", "Frost opacity")}>
          <div className="v2-glass-slider-control">
            <input aria-label={t("磨砂度", "Frost opacity")} max={100} min={0}
              onChange={(event) => updateGlass({ frost: Number(event.currentTarget.value) })}
              step={1} type="range" value={glass.frost} />
            <output aria-live="off">{glass.frost}%</output>
          </div>
        </SettingRow>
        <SettingRow title={t("背景亮度", "Canvas brightness")}>
          <div className="v2-glass-slider-control">
            <input aria-label={t("背景亮度", "Canvas brightness")} max={100} min={50}
              onChange={(event) => updateGlass({ brightness: Number(event.currentTarget.value) })}
              step={1} type="range" value={glass.brightness} />
            <output aria-live="off">{glass.brightness}%</output>
          </div>
        </SettingRow>
        <SettingRow title={t("氛围光斑", "Ambient glows")}>
          <button aria-checked={glass.glow} aria-label={t("氛围光斑", "Ambient glows")} className="v2-cdp-switch"
            onClick={() => updateGlass({ glow: !glass.glow })} role="switch" type="button"><i /></button>
        </SettingRow>
      </div>
    </section>}
    <TypographySettingsPanel />
    <section className="v2-settings-section" aria-label={t("审阅配色", "Review colors")}>
      <header className="v2-settings-heading"><h2>{t("审阅配色", "Review colors")}</h2>
        <button className="v2-setting-link" disabled={isDefaultReviewColors} onClick={resetReviewColors} type="button">{t("恢复默认", "Reset colors")}</button>
      </header>
      {(["add", "remove"] as const).map((key) => {
        const label = key === "add" ? t("新增色", "Added color") : t("删除色", "Removed color");
        return <div key={key} className="v2-setting-row v2-review-color-row">
          <div><strong>{label}</strong></div>
          <code className="v2-review-sample" aria-hidden="true" style={{ color: reviewColors[key] }}>
            {key === "add" ? "+ return true" : "− return false"}</code>
          <label className="v2-review-color-control">
            <input type="color" aria-label={label} value={reviewColors[key]}
              onChange={(event) => updateReviewColor(key, event.currentTarget.value)} />
            <code>{reviewColors[key].toUpperCase()}</code>
          </label>
        </div>;
      })}
    </section>
  </>;
}

function ArchivedSettings({ client, onOpenThread }: { client: APIClient; onOpenThread?: (id: string) => void }) {
  const { locale, t } = useLocale();
  const queryClient = useQueryClient();
  const [search, setSearch] = useState("");
  const [deleteCandidate, setDeleteCandidate] = useState<ThreadView | null>(null);
  const query = useInfiniteQuery({
    queryKey: v2QueryKeys.threads("archived"),
    queryFn: ({ signal, pageParam }) => client.getPage<ThreadView>("/threads",
      { limit: 100, status: "archived" }, pageParam, signal),
    initialPageParam: "", getNextPageParam: (last) => last.page.next_cursor || undefined,
  });
  const transition = useMutation({
    mutationFn: ({ thread, action }: { thread: ThreadView; action: "restore" | "delete" }) =>
      client.transitionThread(thread.id, action, {
        version: "thread_lifecycle.v1", expected_version: thread.version,
      }, `v2-archived-${action}-${globalThis.crypto.randomUUID()}`),
    onSuccess: () => {
      setDeleteCandidate(null);
      void queryClient.invalidateQueries({ queryKey: v2QueryKeys.threads("archived") });
      void queryClient.invalidateQueries({ queryKey: v2QueryKeys.threads("active") });
    },
  });
  const normalized = search.trim().toLocaleLowerCase();
  const loaded = useMemo(() => [...new Map(query.data?.pages.flatMap(({ items }) => items)
    .map((thread) => [thread.id, thread])).values()], [query.data]);
  const threads = useMemo(() => loaded.filter((thread) => !normalized ||
    thread.title.toLocaleLowerCase().includes(normalized)), [normalized, loaded]);
  const failure = transition.isError ? (transition.error instanceof Error
    ? transition.error.message : t("更新归档状态失败", "Unable to update archive status")) : undefined;
  return <>
    <header className="v2-settings-heading"><h1>{t("已归档的聊天", "Archived chats")}</h1>
      {(loaded.length > 0 || search) && <label className="v2-archive-search"><Search aria-hidden="true" size={15} />
      <input aria-label={t("搜索已归档的聊天", "Search archived chats")} onChange={(event) => setSearch(event.target.value)}
        placeholder={t("搜索已归档的聊天", "Search archived chats")} type="search" value={search} /></label>}
    </header>
    {query.hasNextPage && <p className="v2-history-scope">{t(`仅搜索已加载的 ${loaded.length} 条聊天。`, `Search covers the ${loaded.length} loaded chats.`)}</p>}
    <div className="v2-archive-list">
      {query.isLoading && <p>{t("正在加载…", "Loading…")}</p>}
      {query.isError && <p role="alert">{t("无法读取归档列表。", "Unable to load archived chats.")}<button onClick={() => void (query.isFetchNextPageError
        ? query.fetchNextPage() : query.refetch())} type="button">{t("重试归档列表", "Retry archived chats")}</button></p>}
      {!query.isLoading && !query.isError && threads.length === 0 && <div className="v2-archive-empty">
        {normalized ? t("已加载的标题中没有匹配项", "No matching titles in the loaded chats") : t("暂无已归档的聊天", "No archived chats yet")}</div>}
      {threads.map((thread) => <article key={thread.id}><div className="v2-archive-title"><strong>{onOpenThread
        ? <button className="link-button" aria-label={t(`打开 ${thread.title}`, `Open ${thread.title}`)} onClick={() => onOpenThread(thread.id)}
          type="button">{thread.title}</button> : thread.title}</strong>
        <span>{thread.archived_at ? new Date(thread.archived_at).toLocaleString(locale) : t("已归档", "Archived")}</span></div>
        <div className="v2-archive-actions"><button disabled={!client.hasThreadControl || transition.isPending}
          onClick={() => transition.mutate({ thread, action: "restore" })} type="button">
          <ArchiveRestore aria-hidden="true" size={15} />{t("取消归档", "Unarchive")}</button>
        <button aria-label={t(`删除 ${thread.title}`, `Delete ${thread.title}`)} className="danger"
          disabled={!client.hasThreadControl || transition.isPending}
          onClick={() => { transition.reset(); setDeleteCandidate(thread); }} type="button"><Trash2 aria-hidden="true" size={15} />{t("删除", "Delete")}</button></div>
      </article>)}</div>
    {query.hasNextPage && <button className="v2-load-history" disabled={query.isFetchingNextPage}
      onClick={() => void query.fetchNextPage()} type="button">
      {query.isFetchingNextPage ? t("正在加载…", "Loading…") : t("加载更早归档", "Load older archives")}</button>}
    {failure && !deleteCandidate && <p className="v2-inline-error" role="alert">{failure}</p>}
    <V2ConfirmDialog busy={transition.isPending} confirmLabel={t("删除", "Delete")} danger error={failure}
      description={t('将从聊天列表删除「' + (deleteCandidate?.title ?? "") + '」。审计记录按项目策略保留。',
        'Remove “' + (deleteCandidate?.title ?? "") + '” from the chat list. The project retention policy still applies to audit records.')}
      onCancel={() => { setDeleteCandidate(null); transition.reset(); }} onConfirm={() => deleteCandidate &&
        transition.mutate({ thread: deleteCandidate, action: "delete" })}
      open={Boolean(deleteCandidate)} title={t("删除已归档的聊天", "Delete archived chat")} />
  </>;
}

export function V2Settings({ client, section, threadID, workspaces, onSelectSection,
  onOpenHistory, onOpenThread, prepareModelForDraft = false, modelSetupToken = "",
  onModelReady, onOpenTask, sourceRunID, onOpenGithubReview, draftWorkspaceID, draftPhase, draftBudget,
  onDraftBudgetChange, onDraftValidityChange, draftProjectSkills, onDraftProjectSkillsChange,
  defaultWebAccessMode = "rules", defaultWebAccessTargets = [], onDefaultWebAccessChange,
  desktop = desktopBridgeAvailable() }: {
  client: APIClient;
  section: V2SettingsSection;
  threadID: string;
  workspaces: WorkspaceView[];
  onSelectSection: (section: V2SettingsSection) => void;
  onOpenThread?: (id: string) => void;
  onOpenTask?: (workspaceID?: string) => void;
  sourceRunID?: string;
  onOpenGithubReview?: (runID: string) => void;
  draftWorkspaceID?: string;
  draftPhase?: "plan" | "deliver";
  draftBudget?: TaskBudgetSettings;
  onDraftBudgetChange?: (budget: TaskBudgetSettings | undefined) => void;
  onDraftValidityChange?: (valid: boolean) => void;
  draftProjectSkills?: ProjectSkillChoice;
  onDraftProjectSkillsChange?: (choice: ProjectSkillChoice) => void;
  defaultWebAccessMode?: WebAccessMode;
  defaultWebAccessTargets?: string[];
  onDefaultWebAccessChange?: (mode: WebAccessMode, targets: string[]) => void;
  onOpenHistory: (returnFocus?: HTMLElement | null) => void;
  prepareModelForDraft?: boolean;
  modelSetupToken?: string;
  onModelReady?: (token: string, definition: Pick<ProviderDefinitionView, "id" | "default_model">) => void;
  desktop?: boolean;
}) {
  const { t } = useLocale();
  const scrollRef = useRef<HTMLElement>(null);
  const category = settingsCategory(section);
  const modelPanel = section === "model-pricing" ? "pricing" : section === "model-diagnostics" ? "diagnostics" : undefined;
  useLayoutEffect(() => {
    const root = scrollRef.current;
    if (!root) return;
    root.scrollTop = 0;
    if (section === "records") root.querySelector(".v2-record-preferences")?.scrollIntoView?.({ block: "nearest" });
  }, [section]);

  return <main className="v2-settings-main v2-settings-scroll v2-page-scroll" ref={scrollRef}>
    <div className={`v2-settings-content v2-page-column${section === "usage" ? " v2-usage-content" : ""}`}>
      {section === "general" && <GeneralSettings client={client} />}
      {section === "configuration" && <V2WebAccessSettings client={client} mode={defaultWebAccessMode} targets={defaultWebAccessTargets}
        onOpenModels={() => onSelectSection("models")}
        onChange={onDefaultWebAccessChange} hasThread={Boolean(threadID)}
        onOpenPermissions={() => onSelectSection("task-web")} />}
      {category === "permissions" && <PermissionSettings key={section} client={client} threadID={threadID} workspaces={workspaces}
        draftWorkspaceID={draftWorkspaceID} onOpenModelSettings={() => onSelectSection("models")} onOpenTask={onOpenHistory}
        initialTab={section === "task-web" ? "web" : section === "execution" || section === "browser" || section === "services" ? section : "approval"} />}
      {category === "appearance" && <><AppearanceSettings /><V2RecordPreferences onOpenHistory={onOpenHistory} /></>}
      {section === "usage" && <Suspense fallback={<p role="status">{t("正在加载用量统计…", "Loading usage…")}</p>}>
        <UsageSettings client={client} threadID={threadID} onOpenThread={onOpenThread} />
      </Suspense>}
      {category === "environment" && <Suspense fallback={<p role="status">{t("正在加载执行环境…", "Loading environment…")}</p>}>
        <EnvironmentSettings client={client} key={section} initialTab={section === "terminal" || section === "verification" ? section : "runtime"} />
      </Suspense>}
      {section === "connections" && <ConnectionsSettings client={client} threadID={threadID} sourceRunID={sourceRunID}
        workspaces={workspaces} draftWorkspaceID={draftWorkspaceID} defaultWebAccessMode={defaultWebAccessMode}
        onOpenGithubReview={onOpenGithubReview} onOpenTask={onOpenTask} onSelect={onSelectSection} />}
      {section === "task-configuration" && <Suspense fallback={<p role="status">{t("正在加载任务配置…", "Loading task configuration…")}</p>}>
        <TaskConfigurationSettings client={client} threadID={threadID} sourceRunID={sourceRunID} draftWorkspaceID={draftWorkspaceID} draftPhase={draftPhase}
          draftBudget={draftBudget} onDraftBudgetChange={onDraftBudgetChange} onDraftValidityChange={onDraftValidityChange}
          draftProjectSkills={draftProjectSkills} onDraftProjectSkillsChange={onDraftProjectSkillsChange} />
      </Suspense>}
      {section === "archived" && <ArchivedSettings client={client} onOpenThread={onOpenThread} />}
      {category === "models" &&
        <ModelSettingsPage client={client} initialPanel={modelPanel} key={modelPanel} initialAdvancedOpen={section === "advanced-models"}
          prepareForDraft={prepareModelForDraft} setupToken={modelSetupToken}
          onModelReady={onModelReady} />}
      {category === "extensions" && <V2ExtensionSettings client={client} onOpenTask={onOpenTask} draftWorkspaceID={draftWorkspaceID}
        initialTab={section === "plugins" || section === "lsp" ? section : "mcp"}
        threadID={threadID} workspaces={workspaces} />}
      {section === "skills" && <V2SkillSettings client={client} desktop={desktop} />}
      {section === "about" && <V2AboutSettings client={client} desktop={desktop} />}
      {category === "shortcuts" && <V2KeyboardSettings />}
    </div>
  </main>;
}
