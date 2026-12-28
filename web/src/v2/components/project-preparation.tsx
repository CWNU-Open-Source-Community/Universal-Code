import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { APIRequestError, type APIClient } from "../../api/client";
import { normalizePreparationTarget, projectPreparationIsActive, validPreparationTarget, validProjectPreparationRequest,
  type ProjectPreparationOperation, type ProjectPreparationRequest, type ProjectPreparationView } from "../../api/project-preparation";
import { ErrorState } from "../../components/common";
import { useLocale } from "../../lib/locale";
import { updateBrowserStorageRecord } from "../../lib/browser-storage-record";
import { useV2PersistentState, useV2RecoveryRecordKey, useV2RecoveryStore } from "../recovery-storage";
import { taskReviewKey } from "./task-overview";
import "./project-preparation.css";

interface PreparationAttempt {
  runID: string;
  key: string;
  body: ProjectPreparationRequest;
  // Per HTTP invocation, not per logical operation. Earlier clients have one
  // unresolved submission unless they have already saved an operation ID.
  pendingReplies?: string[];
  unconfirmed?: true;
  planChanged?: true;
  preconditionFailed?: true;
  invalidArgument?: true;
  released?: true;
  operationID?: string;
  cancelKey?: string;
}
function validAttempt(value: unknown, runID: string): value is PreparationAttempt {
  if (!value || typeof value !== "object") return false;
  const attempt = value as Partial<PreparationAttempt>;
  return attempt.runID === runID && typeof attempt.key === "string" && /^project-preparation-[\w-]+$/u.test(attempt.key) &&
    validProjectPreparationRequest(attempt.body) &&
    (attempt.pendingReplies === undefined || (Array.isArray(attempt.pendingReplies) && attempt.pendingReplies.length <= 64 &&
      attempt.pendingReplies.every((id) => typeof id === "string") && new Set(attempt.pendingReplies).size === attempt.pendingReplies.length)) &&
    (attempt.unconfirmed === undefined || attempt.unconfirmed === true) &&
    (attempt.planChanged === undefined || attempt.planChanged === true) &&
    (attempt.preconditionFailed === undefined || attempt.preconditionFailed === true) &&
    (attempt.invalidArgument === undefined || attempt.invalidArgument === true) &&
    (attempt.released === undefined || (attempt.released === true &&
      (attempt.planChanged === true || attempt.preconditionFailed === true || attempt.invalidArgument === true))) &&
    (attempt.operationID === undefined || (typeof attempt.operationID === "string" && attempt.operationID.length > 0)) &&
    (attempt.cancelKey === undefined || (typeof attempt.cancelKey === "string" && /^project-preparation-cancel-[\w-]+$/u.test(attempt.cancelKey)));
}
const preparationKey = (client: APIClient, runID: string, target: string) =>
  ["run", runID, "project-preparation", client.baseURL, target] as const;
const operationKey = (client: APIClient, runID: string, operationID: string) =>
  ["run", runID, "project-preparation-operation", client.baseURL, operationID] as const;

function environmentLabel(backend: string, t: (chinese: string, english: string) => string): string {
  if (backend === "host" || backend === "host_unsandboxed") return t("本机", "Host");
  if (backend === "local" || backend === "local_sandbox" || backend === "local_windows_lpac") return t("本地沙箱", "Local sandbox");
  if (backend === "docker" || backend === "docker_sandbox" || backend === "docker_standard_code") return "Docker";
  if (backend === "sbx" || backend === "sbx_sandbox" || backend === "docker_sandboxes") return "Docker Sandboxes (sbx)";
  return backend;
}

export interface ProjectPreparationPanelProps {
  view: ProjectPreparationView;
  operation?: ProjectPreparationOperation;
  disabled?: boolean;
  busy?: boolean;
  uncertain?: boolean;
  operationReadPending?: boolean;
  operationReadFailed?: boolean;
  blockers?: ReactNode;
  emphasizePrepare?: boolean;
  explicitInspection?: boolean;
  inspectedTargetMismatch?: boolean;
  onPrepare: (selection: { allowedSources: string[]; runInstallScripts: boolean }) => void;
  onCancel: () => void;
  onReadOperation: () => void;
}

function OperationReadError({ uncertain, onReadOperation }: Pick<ProjectPreparationPanelProps, "uncertain" | "onReadOperation">) {
  const { t } = useLocale();
  return <div className="v2-preparation-recovery">
    <p role="alert">{t("无法读取准备进度。", "Could not read preparation progress.")}</p>
    <div className="v2-preparation-actions">
      <button className={uncertain ? "v2-preparation-secondary" : "v2-preparation-primary"} type="button" onClick={onReadOperation}>
        {t("重试读取进度", "Retry reading progress")}</button>
    </div>
  </div>;
}

/** Displays the Go-owned plan; a click passes the reviewed selections to its controller. */
export function ProjectPreparationPanel({ view, operation, disabled = false, busy = false, uncertain = false,
  operationReadPending = false, operationReadFailed = false, blockers, emphasizePrepare = true, explicitInspection = false, inspectedTargetMismatch = false, onPrepare, onCancel, onReadOperation }: ProjectPreparationPanelProps) {
  const { t } = useLocale();
  const [allowedSources, setAllowedSources] = useState<string[]>([]);
  const [runInstallScripts, setRunInstallScripts] = useState(false);
  const active = operation ? projectPreparationIsActive(operation.state) : false;
  const blocked = disabled || busy || active || uncertain || operationReadPending || operationReadFailed;
  const backend = environmentLabel(view.backend, t);
  const hasSources = view.plan.sources.length > 0;
  const supportsScripts = view.plan.ecosystem === "npm" || view.plan.ecosystem === "pnpm";
  const noDownloads = view.plan.ready && view.cache.status === "ready" && view.cache.total_packages === 0;
  const reason = view.reason === "开始编码以准备所选沙箱"
    ? t("开始编码后可准备项目", "Start coding to prepare the selected sandbox")
    : view.reason;
  // The backend returns the same issue list as a joined reason for an
  // incomplete plan. Keep all individual issues, not duplicate prose.
  const displayReason = reason && !view.plan.issues.includes(reason) &&
    reason !== view.plan.issues.join("; ") ? reason : "";
  const canShowPrepare = !uncertain && !active && !operationReadPending && !operationReadFailed;
  const canPrepare = canShowPrepare && view.available && !blocked;
  const prepareInspected = canPrepare && inspectedTargetMismatch;
  const showInspection = explicitInspection && canShowPrepare;
  const showPlan = canPrepare || showInspection;
  const showPermissions = canPrepare && (hasSources || supportsScripts);
  const cacheOnly = canPrepare && hasSources && view.cache.total_packages > view.cache.cached_packages && allowedSources.length === 0;
  const preparationNotes = (blockers || displayReason || cacheOnly || prepareInspected) ? <div className="v2-preparation-notes">
    {prepareInspected && <p>{t("准备已检测目录：", "Prepare inspected directory: ")}<code>{view.target}</code></p>}
    {blockers}
    {displayReason && <p>{displayReason}</p>}
    {cacheOnly && <p>{t("仅使用缓存", "Use cache only")}</p>}
  </div> : null;
  const installCommand = runInstallScripts
    ? view.plan.install_command + (view.plan.ecosystem === "pnpm" ? "\npnpm --recursive rebuild --pending" : "\nnpm rebuild --offline") : view.plan.install_command;
  const stateLabel = (state: string) => ({
    pending: t("等待开始", "Waiting to start"), downloading: t("正在获取依赖", "Fetching dependencies"),
    installing: t("正在安装依赖", "Installing dependencies"), ready: t("项目已准备", "Project prepared"),
    failed: t("准备失败", "Preparation failed"), cancelled: t("已取消准备", "Preparation cancelled"),
    interrupted: t("准备已中断", "Preparation interrupted"),
  })[state] ?? state;
  const fetchComplete = operation && operation.completed_packages === operation.total_packages;
  const installComplete = operation?.state === "ready";
  const terminalFailure = operation && ["failed", "cancelled", "interrupted"].includes(operation.state);

  const cacheCount = view.plan.ready && view.cache.total_packages > 0
    ? t(`已缓存 ${view.cache.cached_packages}/${view.cache.total_packages} 个包`,
        `Cached ${view.cache.cached_packages}/${view.cache.total_packages} packages`) : "";
  const meta = [backend, showInspection && view.plan.toolchain ? view.plan.toolchain : "",
    view.plan.requested_version ? t(`项目要求：${view.plan.requested_version}`, `Project requirement: ${view.plan.requested_version}`) : "",
    cacheCount || (showInspection && noDownloads ? t("无需下载依赖", "No downloads needed") : "")].filter(Boolean);

  return <div className="v2-preparation-plan">
    {view.plan.workspace_root && view.plan.workspace_root !== view.target && <p className="v2-delivery-muted">
      {t("依赖安装目录：", "Dependency installation directory: ")}<code>{view.plan.workspace_root}</code>
      {t("。将准备整个工作区的依赖；测试仍在所选目录 ", ". Dependencies are prepared for the whole workspace; tests still run in ")}
      <code>{view.target}</code>{t(" 中运行。", ".")}
    </p>}
    {view.plan.issues.length > 0 && <div role="alert" className="v2-preparation-issues"><ul>{view.plan.issues.map((issue) => <li key={issue}>{issue}</li>)}</ul></div>}
    {!canPrepare && preparationNotes}
    {showPlan && <div className="v2-preparation-inspection">
      {showInspection && inspectedTargetMismatch && !canPrepare && <p>{t("已检测目录：", "Inspected directory: ")}<code>{view.target}</code></p>}
      {meta.length > 0 && <p className="v2-preparation-meta">{meta.join(" · ")}</p>}
      {view.plan.files.length > 0 && (showInspection || hasSources) && <p className="v2-preparation-files">
        <span>{t("配置与锁文件：", "Configuration and lockfiles: ")}</span>
        {view.plan.files.map((file, index) => <span key={file.path}>{index > 0 && " · "}<code>{file.path}</code></span>)}
      </p>}
      {showInspection && !canPrepare && hasSources && <p className="v2-preparation-files">
        {t("依赖来源：", "Dependency sources: ")}{view.plan.sources.map((source, index) => <span key={source}>{index > 0 && " · "}<code>{source}</code></span>)}
      </p>}
      {showPermissions && <fieldset className="v2-preparation-downloads" aria-label={hasSources
        ? t("本次准备的依赖下载", "Dependency downloads for this preparation") : t("安装脚本授权", "Install script permission")}>
        {hasSources && <legend>{t("下载授权仅适用于本次锁文件。", "Download authorization applies only to this lockfile.")}</legend>}
        {view.plan.sources.map((source) => <label key={source}>
          <input type="checkbox" checked={allowedSources.includes(source)} onChange={(event) => setAllowedSources((current) =>
            event.target.checked ? [...current, source] : current.filter((item) => item !== source))} />
          <span>{t("允许下载：", "Allow downloads: ")}<code>{source}</code></span>
        </label>)}
        {supportsScripts && <label className="v2-preparation-scripts"><input type="checkbox" checked={runInstallScripts}
          onChange={(event) => setRunInstallScripts(event.target.checked)} />
          <span>{backend ? t(`运行依赖的安装脚本（在${backend}中）`, `Run dependency install scripts (in ${backend})`)
            : t("运行依赖的安装脚本", "Run dependency install scripts")}</span></label>}
        {view.plan.ecosystem === "pnpm" && <p>{t("安装脚本继续遵守项目的 pnpm 依赖构建白名单。", "Install scripts continue to respect the project's pnpm dependency build allowlist.")}</p>}
      </fieldset>}
      {(installCommand || showInspection && view.plan.test_command) && <div className="v2-preparation-commands" aria-label={t("检测出的项目命令", "Detected project commands")}>
        {installCommand && <div className="v2-preparation-install-review"><span>{t("安装：", "Install: ")}</span><code>{installCommand}</code></div>}
        {showInspection && view.plan.test_command && <div><span>{t("测试：", "Test: ")}</span><code>{view.plan.test_command}</code></div>}
      </div>}
    </div>}
    {canPrepare && <div className="v2-preparation-footer">
      {preparationNotes}
      <button className={emphasizePrepare ? "v2-preparation-primary" : "v2-preparation-secondary"}
        type="button" onClick={() => onPrepare({ allowedSources, runInstallScripts })}>
        {terminalFailure ? t("重新准备项目", "Prepare project again") : t("准备项目", "Prepare project")}</button>
    </div>}
    {operationReadPending && <p role="status">{t("正在读取准备进度…", "Reading preparation progress…")}</p>}
    {operationReadFailed && <OperationReadError uncertain={uncertain} onReadOperation={onReadOperation} />}
    {operation && <section className="v2-preparation-progress" aria-label={t("项目准备进度", "Project preparation progress")}>
      <div className="v2-delivery-heading"><div><h3 role="status" aria-live="polite">{stateLabel(operation.state)}</h3>
        <small className="v2-preparation-operation-target">{t("准备目录：", "Preparation directory: ")}<code>{operation.target}</code></small></div>
        {operation.can_cancel && <button type="button" disabled={disabled || busy} onClick={onCancel}>{t("取消准备", "Cancel preparation")}</button>}</div>
      <ol>
        <li><span>{t("确认项目与锁文件", "Review project and lockfiles")}</span><strong>{t("已确认", "Reviewed")}</strong></li>
        <li><span>{t("获取依赖", "Fetch dependencies")}</span><strong>{operation.total_packages === 0 ? t("无需下载", "No downloads needed")
          : <>{operation.completed_packages} / {operation.total_packages}
            {fetchComplete ? t("，已完成", ", complete") : operation.state === "downloading" ? t("，获取中", ", fetching") : ""}</>}</strong></li>
        <li><span>{t("在当前环境安装", "Install in the selected environment")}</span><strong>{installComplete ? t("已完成", "Complete")
          : operation.state === "installing" ? t("安装中", "Installing") : operation.job ? stateLabel(operation.state) : t("待安装", "Waiting")}</strong></li>
      </ol>
      {operation.total_packages > 0 && <progress aria-label={t("依赖获取进度", "Dependency fetch progress")} max={operation.total_packages} value={operation.completed_packages} />}
      <p className="v2-delivery-muted">{t("复用 ", "Reused ")}{operation.cache_hits}{t(" 个缓存包；下载 ", " cached packages; downloaded ")}
        {new Intl.NumberFormat().format(operation.downloaded_bytes)} {t("字节", "bytes")}</p>
      {operation.error && <p role="alert">{operation.error}</p>}
      {operation.job && (operation.job.stdout || operation.job.stderr || operation.job.exit_code !== undefined ||
        operation.job.stdout_truncated || operation.job.stderr_truncated) && <div className="v2-preparation-output">
        <p>{t("安装命令输出", "Install command output")}{operation.job.exit_code !== undefined
          ? ` (${t("退出码", "exit code")} ${operation.job.exit_code})` : ""}</p>
        {operation.job.stdout && <pre>{operation.job.stdout}</pre>}
        {operation.job.stderr && <pre aria-label={t("标准错误", "Standard error")}>{operation.job.stderr}</pre>}
        {(operation.job.stdout_truncated || operation.job.stderr_truncated) && <p>{t("此处显示保留的部分输出。", "The retained portion of output is shown.")}</p>}
      </div>}
      <p className="v2-preparation-record">{t("准备：", "Preparation: ")}<code>{operation.id}</code> ·
        {" Run "}<code>{operation.run_id}</code>{operation.job && <> · Job <code>{operation.job.id}</code></>}</p>
    </section>}
  </div>;
}

export function ProjectPreparation(props: { client: APIClient; runID: string; threadID: string; working?: boolean; onPrepared?: (target: string) => void }) {
  return <ProjectPreparationForRun key={props.client.baseURL + ":" + props.runID} {...props} />;
}

function ProjectPreparationForRun({ client, runID, threadID, working = false, onPrepared }: {
  client: APIClient; runID: string; threadID: string; working?: boolean; onPrepared?: (target: string) => void;
}) {
  const { t } = useLocale();
  const queries = useQueryClient();
  const store = useV2RecoveryStore();
  const legacyKey = "run:" + runID + ":project-preparation";
  const storageKey = legacyKey + "-serialized";
  const recordKey = useV2RecoveryRecordKey(storageKey);
  const [stored, setSaved] = useV2PersistentState<PreparationAttempt | null | undefined>(storageKey, undefined);
  // Older windows write without the lock. Only an absent slot may import their record.
  // An explicit null means a newer window already cleared the attempt.
  const readLegacy = () => store?.read<PreparationAttempt | null>(legacyKey, null) ?? null;
  const saved = stored === undefined ? readLegacy() : stored;
  const attempt = validAttempt(saved, runID) ? saved : null;
  const damaged = saved !== null && !attempt;
  const memory = useRef(attempt);
  const historyKey = "run:" + runID + ":released-preparation-checks";
  const [history, setHistory] = useV2PersistentState<PreparationAttempt[]>(historyKey, []);
  const memoryHistory = useRef(history);
  function validHistory(value: unknown): value is PreparationAttempt[] {
    return Array.isArray(value) && value.every((item) => validAttempt(item, runID) && item.released) &&
      new Set(value.map((item) => item.key)).size === value.length;
  }
  // Called only under the same cross-window lock as the active record. Archive
  // before replacing it: if storage is full, do not send the new request.
  function rememberReleased(input: PreparationAttempt, settle?: (previous: PreparationAttempt) => PreparationAttempt | undefined) {
    const records = store ? store.read<unknown>(historyKey, []) : memoryHistory.current;
    store?.assertReadable(historyKey);
    if (!validHistory(records)) throw new Error(t("无法读取已结束的核对记录。", "Could not read the history of ended checks."));
    const previous = records.find((item) => item.key === input.key);
    if (previous && !sameIntent(previous, input)) throw new Error(t("原准备请求不匹配。", "The original preparation request does not match."));
    // A response can settle only a record that was explicitly released. It
    // must not resurrect missing records or displace the active request.
    const replacement = settle ? (previous && settle(previous)) : input;
    if (!replacement || previous?.operationID) return;
    const next = previous ? records.map((item) => item.key === input.key ? replacement : item) : [...records, replacement];
    if (store) store.write(historyKey, next);
    else { memoryHistory.current = next; setHistory(next); }
  }
  const live = useRef({ mounted: true, client, working });
  live.current.client = client;
  live.current.working = working;
  useEffect(() => { live.current.mounted = true; return () => { live.current.mounted = false; }; }, []);
  const [inspectedTarget, setTarget] = useState(attempt?.body.target ?? ".");
  const [draftTarget, setDraftTarget] = useState(inspectedTarget);
  const [inspectionRequest, setInspectionRequest] = useState<{ target: string; previousUpdates: number }>();
  const [leftReceipt, setLeftReceipt] = useState<string>();
  const uncertain = Boolean(attempt && !attempt.operationID && !attempt.released);
  const followingReceipt = Boolean(attempt?.operationID && attempt.key !== leftReceipt);
  // Retain the actual submitted target throughout confirmation and progress.
  // Once a receipt is terminal, the ordinary local draft becomes editable
  // again; explicitly inspecting it leaves the receipt's directory.
  const target = attempt && (uncertain || followingReceipt) ? attempt.body.target : inspectedTarget;
  const [localError, setLocalError] = useState("");
  const [directoryError, setDirectoryError] = useState(false);
  const submitting = useRef(false);
  const plan = useQuery({ queryKey: preparationKey(client, runID, target),
    queryFn: ({ signal }) => client.getProjectPreparation(runID, target, signal), retry: false });
  const latestID = (attempt?.body.target === target ? attempt.operationID : undefined) ?? plan.data?.latest?.id;
  const operation = useQuery({ queryKey: operationKey(client, runID, latestID ?? ""),
    queryFn: ({ signal }) => client.getProjectPreparationOperation(runID, latestID!, signal),
    enabled: Boolean(latestID), retry: false, refetchOnMount: "always",
    refetchInterval: (query) => query.state.data && projectPreparationIsActive(query.state.data.state) ? 1500 : false });
  const result = operation.data ?? (plan.data?.latest?.id === latestID ? plan.data?.latest : undefined);
  const active = Boolean(result && projectPreparationIsActive(result.state));
  const operationPending = Boolean(latestID && !result && !operation.isError);
  const terminalID = result && !projectPreparationIsActive(result.state) ? result.id : undefined;
  const preparedTarget = result?.state === "ready" ? result.target : undefined;
  const baseURL = client.baseURL;
  useEffect(() => {
    if (!terminalID) return;
    void queries.invalidateQueries({ queryKey: ["run", runID, "project-preparation", baseURL] });
    void queries.invalidateQueries({ queryKey: ["run", runID, "project-actions", baseURL] });
    void queries.invalidateQueries({ queryKey: taskReviewKey(threadID) });
  }, [terminalID, baseURL, runID, threadID, queries]);
  useEffect(() => {
    if (preparedTarget !== undefined) onPrepared?.(preparedTarget);
  }, [terminalID, preparedTarget, onPrepared]);
  // Serialize the one-time import and subsequent updates under the same lock.
  async function changeAttempt(update?: (current: PreparationAttempt | null) => PreparationAttempt | null | undefined) {
    const compareAndWrite = () => {
      const value = store ? store.read<PreparationAttempt | null | undefined>(storageKey, undefined) : memory.current;
      store?.assertReadable(storageKey);
      if (!update && value !== undefined) return false;
      const current = value === undefined ? readLegacy() : value;
      if (value === undefined) store?.assertReadable(legacyKey);
      if (current !== null && !validAttempt(current, runID)) throw new Error("Invalid preparation record");
      const replacement = update ? update(current) : current;
      if (replacement === undefined) return false;
      if (store) store.write(storageKey, replacement);
      else { memory.current = replacement; setSaved(replacement); }
      return true;
    };
    if (!recordKey) return compareAndWrite();
    return new Promise<boolean>((resolve, reject) => {
      let changed = false;
      updateBrowserStorageRecord("v2_project_preparation_serial.v1", () => {
        changed = compareAndWrite();
        return undefined;
      }, (result) => result.ok ? resolve(changed) : reject(new Error(t("无法保存准备请求。", "Could not save the preparation request."))), recordKey);
    });
  }
  useEffect(() => {
    if (!store || stored !== undefined || !attempt) return;
    void changeAttempt().catch(() => setLocalError(t("无法保存准备记录。", "Could not save the preparation record.")));
  }, [recordKey, stored]);
  const sameIntent = (current: PreparationAttempt | null, expected: PreparationAttempt) => current && current.key === expected.key &&
    current.runID === expected.runID && JSON.stringify(current.body) === JSON.stringify(expected.body);
  function replaceAttempt(expected: PreparationAttempt | null, next: PreparationAttempt | null) {
    return changeAttempt((current) => {
      if (JSON.stringify(current) !== JSON.stringify(expected)) return undefined;
      if (current?.released && next && current.key !== next.key) rememberReleased(current);
      return next;
    });
  }
  // A released record can live in the active slot until the next submission,
  // then in history. Settle the original intent under the same lock in either
  // location. Only active-slot updates may refresh the displayed operation.
  function settleReply(input: PreparationAttempt, settle: (record: PreparationAttempt) => PreparationAttempt | null | undefined) {
    return changeAttempt((current) => {
      if (current && sameIntent(current, input)) return settle(current);
      rememberReleased(input, (archived) => settle(archived) ?? undefined);
      return undefined;
    });
  }
  const prepare = useMutation({ retry: false,
    mutationFn: async ({ input, observed, replyID }: { input: PreparationAttempt; observed: PreparationAttempt | null; replyID: string }) => {
      const previous = observed && sameIntent(observed, input) ? observed : null;
      const pending = previous?.pendingReplies ?? [];
      // Bound crashed-window markers without treating dropped identities as rejected.
      const unknown = previous && (previous.unconfirmed || !previous.pendingReplies || pending.length >= 64);
      if (!await replaceAttempt(observed, { ...input, pendingReplies: [...pending.slice(-63), replyID],
        ...(unknown ? { unconfirmed: true as const } : {}) }))
        throw new Error(t("另一窗口已更新准备记录，请先核对当前操作。", "Another window updated the preparation record. Check the current operation first."));
      const current = live.current;
      if (!current.mounted || current.client !== client || current.working || !client.hasControl || !client.hasRunExecution)
        throw new Error(t("任务状态已变化，请核对已保存的请求。", "The task state changed. Check the saved request."));
      return client.prepareProject(input.runID, input.body, input.key);
    },
    onSuccess: async (view, { input }) => {
      if (!view.latest) return;
      try {
        const id = view.latest.id;
        if (!await settleReply(input, (current) => {
          if (current.operationID) return undefined;
          return current.released ? { ...current, operationID: id } : { runID: input.runID, key: input.key, body: input.body, operationID: id };
        })) return;
        queries.setQueryData(preparationKey(client, input.runID, input.body.target), view);
        queries.setQueryData(operationKey(client, input.runID, view.latest.id), view.latest);
      } catch (error) { setLocalError(error instanceof Error ? error.message : t("无法保存准备记录。", "Could not save the preparation record.")); }
    },
    onError: async (error, { input, replyID }) => {
      const code = error instanceof APIRequestError ? error.code.toUpperCase() : "";
      const status = error instanceof APIRequestError ? error.status : 0;
      // Older services used CONFLICT for several unrelated admission failures.
      const changedPlan = status === 409 && (code === "PROJECT_PREPARATION_PLAN_CHANGED" ||
        (code === "CONFLICT" && error.message === "项目文件已变化，请重新检测并确认依赖源"));
      const preconditionFailed = status === 412 && code === "FAILED_PRECONDITION";
      const invalidArgument = status === 400 && code === "INVALID_ARGUMENT";
      const refused = changedPlan || invalidArgument ||
        ([401, 403].includes(status) && ["POLICY_DENIED", "PERMISSION_DENIED"].includes(code)) ||
        (status === 404 && code === "NOT_FOUND") || (status === 409 && code === "CONFLICT") ||
        preconditionFailed;
      try {
        await settleReply(input, (current) => {
          if (current.operationID || !current.pendingReplies?.includes(replyID)) return undefined;
          const remaining = current.pendingReplies.filter((id) => id !== replyID);
          const unknown = current.unconfirmed || !refused;
          if (!remaining.length && !unknown && !current.released) return null;
          return { ...current, pendingReplies: remaining, ...(unknown ? { unconfirmed: true as const } : {}),
            ...(changedPlan ? { planChanged: true as const } : {}), ...(preconditionFailed ? { preconditionFailed: true as const } : {}),
            ...(invalidArgument ? { invalidArgument: true as const } : {}) };
        });
      } catch { /* A failed save must not authorize a new preparation. */ }
    },
    onSettled: () => { submitting.current = false; void plan.refetch(); },
  });
  const cancel = useMutation({ retry: false,
    mutationFn: (input: { id: string; key: string }) => client.cancelProjectPreparation(runID, input.id, input.key),
    onSuccess: (value) => queries.setQueryData(operationKey(client, runID, value.id), value),
    onSettled: () => { void operation.refetch(); },
  });
  const disabled = working || damaged || !client.hasControl || !client.hasRunExecution;
  function submit(input: PreparationAttempt) {
    if (submitting.current || disabled) return;
    setLocalError("");
    submitting.current = true;
    prepare.mutate({ input, observed: attempt, replyID: crypto.randomUUID() });
  }
  const canRelease = uncertain && (attempt?.planChanged || attempt?.preconditionFailed || attempt?.invalidArgument);
  async function releaseLocalCheck() {
    if (!canRelease || !attempt || disabled || prepare.isPending) return;
    try {
      // Keep a tombstone: a delayed success may still identify the operation,
      // but must never displace a newer intent. This click sends no POST.
      if (await replaceAttempt(attempt, { ...attempt, released: true })) void plan.refetch();
    } catch { setLocalError(t("无法保存准备记录。", "Could not save the preparation record.")); }
  }
  async function stop() {
    if (!result?.can_cancel || disabled || cancel.isPending) return;
    const key = attempt?.operationID === result.id && attempt.cancelKey
      ? attempt.cancelKey : "project-preparation-cancel-" + result.id;
    if (attempt?.operationID === result.id) {
      try { if (!await replaceAttempt(attempt, { ...attempt, cancelKey: key })) return; }
      catch (error) { setLocalError(error instanceof Error ? error.message : t("无法保存取消请求。", "Could not save the cancellation request.")); return; }
    }
    if (!live.current.mounted || live.current.client !== client || live.current.working || !client.hasControl || !client.hasRunExecution) return;
    cancel.mutate({ id: result.id, key });
  }
  const fieldID = useId();
  const rememberInspection = (directory: string) => setInspectionRequest({ target: directory,
    previousUpdates: queries.getQueryState(preparationKey(client, runID, directory))?.dataUpdateCount ?? 0 });
  const explicitInspection = inspectionRequest?.target === target && plan.isSuccess && !plan.isFetching &&
    plan.data?.target === target &&
    (queries.getQueryState(preparationKey(client, runID, target))?.dataUpdateCount ?? 0) > inspectionRequest.previousUpdates;
  const directoryLocked = active || uncertain || prepare.isPending || operationPending || (followingReceipt && operation.isError);
  const rawDraft = draftTarget || ".";
  const inspectedDraft = validPreparationTarget(rawDraft) ? normalizePreparationTarget(rawDraft) : undefined;
  const dirty = inspectedDraft !== target;
  const emphasizeInspect = !directoryLocked && !operation.isError &&
    (dirty || !plan.data?.plan.ready || plan.isError || (!explicitInspection && (!plan.data?.available || disabled)));
  const blockers = working || !client.hasControl || !client.hasRunExecution || damaged ? <>
    {working && <p role="status">{t("代理正在执行，暂停后可准备项目。", "The agent is working. Pause it to prepare the project.")}</p>}
    {(!client.hasControl || !client.hasRunExecution) && <p>{t("当前连接可查看准备记录，运行准备需要命令执行权限。", "This connection can view preparation records; preparing requires execution control.")}</p>}
    {damaged && <p role="alert">{t("保存的准备请求无法读取，请先核对准备记录。", "The saved preparation request could not be read. Check preparation records first.")}</p>}
  </> : null;
  return <section className="v2-task-delivery v2-project-preparation" aria-labelledby={fieldID + "-heading"}>
    <h2 id={fieldID + "-heading"}>{t("项目准备", "Project preparation")}</h2>
    <form className="v2-preparation-target" onSubmit={(event) => {
      event.preventDefault();
      if (plan.isFetching) return;
      if (directoryLocked) { void plan.refetch(); return; }
      if (inspectedDraft === undefined) {
        setDirectoryError(true);
        return;
      }
      setDirectoryError(false);
      setLocalError("");
      rememberInspection(inspectedDraft);
      setDraftTarget(inspectedDraft);
      if (followingReceipt) setLeftReceipt(attempt?.key);
      setTarget(inspectedDraft);
      if (inspectedDraft === target) void plan.refetch();
      // Mark a cached plan stale so switching the query key fetches it exactly once.
      else void queries.invalidateQueries({ queryKey: preparationKey(client, runID, inspectedDraft), refetchType: "none" });
    }}>
      <label htmlFor={fieldID}>{t("目录", "Directory")}</label>
      <input id={fieldID} aria-label={t("项目目录", "Project directory")} value={directoryLocked ? target : draftTarget} disabled={directoryLocked}
        onChange={(event) => {
          const value = event.target.value;
          setDraftTarget(value);
          if (validPreparationTarget(value || ".")) setDirectoryError(false);
        }} placeholder={t("留空使用根目录", "Project root if empty")} />
      <button type="submit" className={emphasizeInspect ? "v2-preparation-primary" : "v2-preparation-secondary"} disabled={plan.isFetching}>{directoryLocked
        ? t("刷新检测", "Refresh detection") : t("检测目录", "Inspect directory")}</button>
      {directoryError && !directoryLocked && inspectedDraft === undefined && <p role="alert">
        {t("请输入项目内的相对目录。", "Enter a relative directory within the project.")}</p>}
      {dirty && !directoryLocked && <button className="v2-preparation-refresh" type="button" disabled={plan.isFetching}
        onClick={() => { rememberInspection(target); void plan.refetch(); }}>{t("刷新已检测目录：", "Refresh inspected directory: ")}<code>{target}</code></button>}
      {plan.isPending && <p role="status">{t("正在检测项目…", "Inspecting project…")}</p>}
      {plan.isError && <ErrorState error={plan.error} />}
    </form>
    {!plan.data && blockers}
    {!plan.data && operation.isError && <OperationReadError uncertain={uncertain} onReadOperation={() => void operation.refetch()} />}
    {(localError || prepare.isError || cancel.isError || prepare.isPending || uncertain) && <div className="v2-preparation-recovery">
      {localError && <p role="alert">{localError}</p>}
      {prepare.isError && <ErrorState error={prepare.error} />}
      {cancel.isError && <ErrorState error={cancel.error} />}
      {prepare.isPending && <p role="status">{t("正在提交准备请求…", "Submitting preparation…")}</p>}
      {uncertain && !prepare.isPending && <>
        <p role="status">{canRelease
          ? t("准备结果未确认。结束核对不会取消或重发任务。", "The preparation outcome is unknown. Ending this check does not cancel or resubmit the task.")
          : t("上次准备的结果尚未确认。", "The previous preparation outcome is unknown.")}</p>
        <div className="v2-preparation-actions">
          <button className="v2-preparation-primary" type="button" disabled={disabled} onClick={() => { if (attempt) submit(attempt); }}>
            {t("确认上次准备", "Check previous preparation")}</button>
          {canRelease && <button type="button" disabled={disabled} onClick={() => void releaseLocalCheck()}>
            {t("结束本地核对并重新检测", "End local check and inspect again")}</button>}
        </div>
      </>}
    </div>}
    {validHistory(history) && (history.length > 0 || attempt?.released) && <section className="v2-preparation-history" aria-label={t("已结束的本地核对", "Ended local checks")}>
      <h3>{t("已结束的本地核对", "Ended local checks")}</h3>
      <ul>{[...history.filter((item) => item.key !== attempt?.key), ...(attempt?.released ? [attempt] : [])].map((item) => <li key={item.key}>
        <code>{item.body.target}</code> · <code>{item.key}</code> · {item.operationID
          ? <code>{item.operationID}</code> : item.pendingReplies?.length === 0 && !item.unconfirmed
            ? t("提交均已被拒绝", "All submissions were rejected") : t("结果仍未确认", "Outcome still unconfirmed")}
      </li>)}</ul>
    </section>}
    {plan.data && <ProjectPreparationPanel key={plan.data.plan.fingerprint} view={plan.data} operation={result}
      disabled={disabled || plan.isError} busy={prepare.isPending || cancel.isPending} uncertain={uncertain} blockers={blockers} emphasizePrepare={!emphasizeInspect}
      explicitInspection={explicitInspection} inspectedTargetMismatch={dirty}
      operationReadPending={operationPending} operationReadFailed={operation.isError} onReadOperation={() => void operation.refetch()}
      onCancel={stop}
      onPrepare={(selection) => submit({ runID, key: "project-preparation-" + crypto.randomUUID(), body: {
        version: "project-preparation.v1", target, expected_fingerprint: plan.data!.plan.fingerprint,
        allowed_sources: [...selection.allowedSources].sort(), run_install_scripts: selection.runInstallScripts, confirm_execution: true,
      } })} />}
  </section>;
}
