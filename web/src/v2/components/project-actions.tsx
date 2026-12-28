import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { APIRequestError, type APIClient } from "../../api/client";
import { projectActionIsRunning } from "../../api/project-actions";
import { normalizePreparationTarget } from "../../api/project-preparation";
import { ErrorState, StatusLabel } from "../../components/common";
import { useLocale } from "../../lib/locale";
import { useProjectActionAttempt, type ProjectActionAttempt } from "../project-action-attempt";
import { useV2RecoveryRecordKey } from "../recovery-storage";
import { taskReviewKey } from "./task-overview";
import "./project-actions.css";

const actionKey = (client: APIClient, runID: string) => ["run", runID, "project-actions", client.baseURL] as const;
const jobKey = (client: APIClient, runID: string, jobID: string) => ["run", runID, "project-action-job", client.baseURL, jobID] as const;

export function ProjectActions(props: {
  client: APIClient; runID: string; threadID: string; working?: boolean;
  onFeedback?: (context: string) => void;
  testTarget?: string;
  onTestTargetChange?: (target: string) => void;
  preparedShortcut?: { target: string; select: () => void };
}) {
  const recordKey = useV2RecoveryRecordKey("run:" + props.runID + ":project-action");
  return <ProjectActionsForRun key={JSON.stringify([props.client.baseURL, props.runID, recordKey])}
    {...props} recordKey={recordKey} />;
}

function ProjectActionsForRun({ client, runID, threadID, working = false, onFeedback, testTarget, onTestTargetChange, preparedShortcut, recordKey }: {
  client: APIClient; runID: string; threadID: string; working?: boolean;
  onFeedback?: (context: string) => void;
  testTarget?: string;
  onTestTargetChange?: (target: string) => void;
  preparedShortcut?: { target: string; select: () => void };
  recordKey?: string;
}) {
  const { t } = useLocale();
  const queries = useQueryClient();
  const { attempt, ready, error: recoveryError, update, refresh } = useProjectActionAttempt(runID, recordKey);
  const [targets, setTargets] = useState({ test: "", format: "" });
  const [localError, setLocalError] = useState("");
  const submitting = useRef(false);
  const live = useRef({ mounted: false, client, working });
  live.current.client = client;
  live.current.working = working;
  useEffect(() => {
    live.current.mounted = true;
    return () => { live.current.mounted = false; };
  }, []);
  const job = useQuery({ queryKey: jobKey(client, runID, attempt?.jobID ?? ""),
    queryFn: ({ signal }) => client.getProjectActionJob(runID, attempt!.jobID!, signal),
    enabled: Boolean(attempt?.jobID), retry: false, refetchOnMount: "always",
    refetchInterval: (query) => query.state.data && projectActionIsRunning(query.state.data.job.state) ? 1500 : false });
  const result = job.data;
  const terminalJobID = result && !projectActionIsRunning(result.job.state) ? result.job.id : undefined;
  const baseURL = client.baseURL;
  useEffect(() => {
    if (!terminalJobID) return;
    void queries.invalidateQueries({ queryKey: ["run", runID, "project-actions", baseURL] });
    void queries.invalidateQueries({ queryKey: taskReviewKey(threadID) });
  }, [terminalJobID, baseURL, runID, threadID, queries]);
  const active = Boolean(attempt && (!attempt.jobID || !result || projectActionIsRunning(result.job.state)));
  const execute = useMutation({ retry: false,
    mutationFn: async ({ input, observed }: { input: ProjectActionAttempt; observed: ProjectActionAttempt | null }) => {
      let saved: ProjectActionAttempt | null;
      try {
        saved = await update((current) => current?.key === observed?.key &&
          current?.submissionID === observed?.submissionID && current?.jobID === observed?.jobID
          ? input : undefined);
      } catch {
        throw new Error(t("无法保存运行请求。", "Could not save the execution request."));
      }
      if (saved?.key !== input.key || saved.submissionID !== input.submissionID || saved.jobID) {
        throw new Error(t("另一窗口已更新运行记录，请先核对当前操作。", "Another window updated the execution record. Check the current operation first."));
      }
      const current = live.current;
      if (!current.mounted || current.client !== client || current.working ||
        !current.client.hasControl || !current.client.hasRunExecution) {
        throw new Error(t("任务状态已变化，请核对已保存的请求。", "The task state changed. Check the saved request."));
      }
      return client.runProjectAction(input.runID, input.slot, input.target, input.key);
    },
    onSuccess: async (value, { input }) => {
      queries.setQueryData(jobKey(client, input.runID, value.job.id), value);
      try {
        await update((current) => current?.key === input.key && !current.jobID
          ? { ...current, jobID: value.job.id } : undefined);
      } catch {
        setLocalError(t("无法保存运行结果，请用原请求核对。", "Could not save the result. Check the original request."));
      }
    },
    onError: async (error, { input }) => {
      // Rejections before admission cannot have started a Job. Unknown outcomes
      // retain the original key so a retry reads the same execution.
      if (error instanceof APIRequestError && error.status >= 400 && error.status < 500) {
        try {
          await update((current) => current?.key === input.key &&
            current.submissionID === input.submissionID && !current.jobID ? null : undefined);
        }
        catch { setLocalError(t("无法更新原运行记录。", "Could not update the original execution record.")); }
      }
    },
    onSettled: () => {
      submitting.current = false;
      void queries.invalidateQueries({ queryKey: actionKey(client, runID) });
      void queries.invalidateQueries({ queryKey: taskReviewKey(threadID) });
    },
  });
  const stop = useMutation({ retry: false,
    mutationFn: (jobID: string) => client.stopThreadApplicationService(threadID, runID, jobID),
    onSettled: () => { void job.refetch(); },
  });
  function submit(input: ProjectActionAttempt) {
    if (!ready || submitting.current || !client.hasControl || !client.hasRunExecution || working) return;
    setLocalError("");
    submitting.current = true;
    execute.mutate({ input: { ...input, submissionID: crypto.randomUUID() }, observed: attempt });
  }
  const targetLocked = !ready || execute.isPending || active || working;
  const pending = execute.isPending ? execute.variables?.input : active ? attempt : null;
  const testDirectory = pending?.slot === "test" ? pending.target : testTarget ?? targets.test;
  let inspectedTarget: string | undefined;
  try { inspectedTarget = normalizePreparationTarget(testDirectory || "."); }
  catch { /* Invalid input stays editable and cannot start an action. */ }
  const actions = useQuery({ queryKey: [...actionKey(client, runID), inspectedTarget ?? null],
    queryFn: ({ signal }) => client.listProjectActions(runID, inspectedTarget!, signal),
    enabled: inspectedTarget !== undefined, retry: false });
  const backend = actions.data?.backend ?? result?.backend;
  const backendLabel = backend === "host" || backend === "host_unsandboxed" ? t("本机", "Host")
    : backend === "local" || backend === "local_sandbox" || backend === "local_windows_lpac" ? t("本地沙箱", "Local sandbox")
      : backend === "docker" || backend === "docker_sandbox" || backend === "docker_standard_code" ? "Docker"
        : backend === "docker_sandboxes" ? "Docker Sandboxes (sbx)" : backend;
  const failed = result && !projectActionIsRunning(result.job.state) &&
    (result.job.state !== "completed" || result.job.exit_code !== 0);
  const reasonLabel = (reason: string) => {
    if (reason === "rebuild the Standard Code Docker image to enable npm tests and gofmt")
      return t("请重建 Standard Code Docker 镜像，以启用 npm 测试和 Go 格式化。", reason);
    if (reason === "read-only project cannot be formatted") return t("项目设为只读，无法格式化文件。", reason);
    if (reason === "Run is not executable") return t("此执行已结束。返回对话继续任务后，可以运行项目动作。", reason);
    if (reason === "project actions require Code Deliver phase")
      return t("请先进入代码模式的交付阶段，再运行项目动作。", reason);
    if (reason === "command runtime is unavailable" || reason === "project action execution is disabled" ||
      reason === "selected project command runtime is unavailable")
      return t("当前连接的命令执行环境不可用。", reason);
    if (reason === "selected sandbox command runtime is not ready" || reason === "sandbox workspace is unavailable")
      return t("请先在任务设置中准备沙箱工作区。", reason);
    if (reason.startsWith("project command toolchain is unavailable: "))
      return t("当前环境未找到工具：", "Tool not found in this environment: ") + reason.slice("project command toolchain is unavailable: ".length);
    return reason;
  };
  const testReason = actions.data?.actions.find((action) => action.slot === "test")?.reason;
  const formatReason = actions.data?.actions.find((action) => action.slot === "format")?.reason;
  const sharedReason = testReason && testReason === formatReason ? testReason : undefined;
  return <section className="v2-task-delivery v2-project-actions" aria-label={t("项目测试与格式化", "Project tests and formatting")}>
    <div className="v2-delivery-heading"><h2>{t("项目测试与格式化", "Project tests and formatting")}</h2>
      <button type="button" disabled={actions.isFetching || inspectedTarget === undefined} onClick={() => {
        refresh();
        void actions.refetch();
      }}>{t("刷新动作", "Refresh actions")}</button></div>
    {backendLabel && <p className="v2-delivery-muted">{t("执行环境：", "Environment: ")}{backendLabel}</p>}
    {actions.isFetching && <p role="status">{t("正在读取项目动作…", "Reading project actions…")}</p>}
    {inspectedTarget === undefined && <p role="alert">{t("请输入项目内的相对测试目录。", "Enter a relative test directory within the project.")}</p>}
    {actions.isError && <ErrorState error={actions.error} />}
    {working && <p role="status">{t("代理正在执行，暂停后可手动运行项目动作。", "The agent is working. Pause it to run project actions manually.")}</p>}
    {(!client.hasControl || !client.hasRunExecution) && <p role="status">{t("当前连接仅可查看结果，没有命令执行权限。", "This connection can view results but cannot execute commands.")}</p>}
    {recoveryError === "invalid" && <p role="alert">{t("保存的运行请求无法读取，请先到命令记录核对。", "The saved request could not be read. Check command history first.")}</p>}
    {recoveryError === "unavailable" && <p role="alert">{t("无法读取本机运行记录，请刷新动作后重试。", "Could not read local execution history. Refresh actions and try again.")}</p>}
    {localError && <p role="alert">{localError}</p>}
    {sharedReason && <p className="v2-delivery-muted">{reasonLabel(sharedReason)}</p>}
    <div className="v2-project-action-forms">
      {(["test", "format"] as const).map((slot) => {
        const action = actions.data?.actions.find((item) => item.slot === slot);
        const available = Boolean(action?.available && actions.data?.target === inspectedTarget && !actions.isFetching && !actions.isError);
        const directory = slot === "test";
        const needsFile = !directory;
        return <form key={slot} onSubmit={(event) => {
          event.preventDefault();
          if (!ready || !available || active) return;
          submit({ runID, slot, target: directory ? inspectedTarget! : targets.format, key: "project-action-" + crypto.randomUUID() });
        }}>
          <h3>{slot === "test" ? t("测试", "Tests") : t("格式化", "Formatting")}</h3>
          {action?.command_id ? (action.available || action.configured) && <p><code>{action.command_id}</code>
            {!action.configured && <> · <small>{t("根据项目文件检测", "Detected from project files")}</small></>}</p>
            : action && <p>{t("未检测到命令", "No command detected")}</p>}
          {(directory || action?.command_id) && <label>
            {directory ? t("测试目录（相对路径，留空为项目根目录）", "Test directory (relative path, empty for project root)") : t("要格式化的文件（相对路径）", "File to format (relative path)")}
            <input value={directory ? testDirectory : targets.format} required={needsFile} disabled={targetLocked}
              aria-label={directory ? t("测试目录", "Test directory") : t("要格式化的文件", "File to format")}
              placeholder={directory ? "web" : "internal/example.go"}
              onChange={(event) => {
                if (directory && onTestTargetChange) onTestTargetChange(event.target.value);
                else setTargets((current) => ({ ...current, [slot]: event.target.value }));
              }} />
          </label>}
          {directory && preparedShortcut && <button type="button" className="v2-setting-link"
            disabled={targetLocked} onClick={preparedShortcut.select}>
            {t(`使用已准备的测试目录：${preparedShortcut.target}`, `Use prepared test directory: ${preparedShortcut.target}`)}
          </button>}
          {action?.reason && action.reason !== sharedReason && <p className="v2-delivery-muted">{reasonLabel(action.reason)}</p>}
          {(!action || action.command_id) && <button type="submit" disabled={!ready || !available || active || execute.isPending || working || !client.hasControl ||
            !client.hasRunExecution || (needsFile && targets.format === "")}>
            {slot === "test" ? t("运行测试", "Run tests") : t("格式化文件", "Format file")}
          </button>}
        </form>;
      })}
    </div>
    {execute.isPending && <p role="status">{t("正在启动命令…", "Starting command…")}</p>}
    {execute.isError && <ErrorState error={execute.error} />}
    {attempt && !attempt.jobID && !execute.isPending && <div role="status">
      <p>{t("上次请求的运行结果尚未确认。", "The previous request's outcome is not confirmed.")}</p>
      <button type="button" disabled={working || !client.hasControl || !client.hasRunExecution} onClick={() => submit(attempt)}>{t("确认上次运行", "Check previous execution")}</button>
    </div>}
    {attempt?.jobID && job.isPending && <p role="status">{t("正在读取命令结果…", "Reading command results…")}</p>}
    {job.isError && <div role="alert"><p>{t("命令状态读取失败。", "Could not read command status.")}</p>
      <button type="button" onClick={() => void job.refetch()}>{t("重试读取", "Retry reading")}</button></div>}
    {result && <section className="v2-project-action-result" aria-label={t("最近运行结果", "Latest execution result")}>
      <div className="v2-delivery-heading"><h3>{result.slot === "test" ? t("测试结果", "Test result") : t("格式化结果", "Formatting result")}</h3>
        <StatusLabel status={job.isError ? "unknown" : failed ? "failed" : result.job.state} /></div>
      {attempt?.jobID === result.job.id && attempt.slot === result.slot && <p>
        {result.slot === "test" ? t("测试目录：", "Test directory: ") : t("格式化文件：", "Formatted file: ")}
        <code>{attempt.target || "."}</code></p>}
      {result.job.exit_code !== undefined && <p>{t("退出码：", "Exit code: ")}{result.job.exit_code}</p>}
      <details><summary>{t("命令记录", "Command record")}</summary><p>Job <code>{result.job.id}</code></p><p>Run <code>{runID}</code></p></details>
      {result.job.can_stop && <button type="button" disabled={stop.isPending || !client.hasControl || !client.hasRunExecution}
        onClick={() => stop.mutate(result.job.id)}>{t("停止运行", "Stop execution")}</button>}
      {stop.isError && <ErrorState error={stop.error} />}
      <h4>{t("标准输出", "Standard output")}</h4><pre>{result.job.stdout || t("暂无输出。", "No output yet.")}</pre>
      {result.job.stderr && <><h4>{t("标准错误", "Standard error")}</h4><pre>{result.job.stderr}</pre></>}
      {(result.job.stdout_truncated || result.job.stderr_truncated) && <p>{t("输出较长，此处显示保留的部分。", "Only the retained portion of the output is shown.")}</p>}
      {failed && onFeedback && <button type="button" onClick={() => onFeedback(
        t("请修复这次项目验证失败。\nRun: ", "Fix this project verification failure.\nRun: ") + runID + "\nJob: " + result.job.id + t("\n动作: ", "\nAction: ") + result.command_id +
        t("\n退出码: ", "\nExit code: ") + result.job.exit_code + "\n" + (result.job.stderr || result.job.stdout).slice(-4000))}>
        {t("将失败结果放回对话", "Send failure to conversation")}</button>}
    </section>}
  </section>;
}
