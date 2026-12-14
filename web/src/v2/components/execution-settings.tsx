import { useQuery } from "@tanstack/react-query";
import type { APIClient } from "../../api/client";
import type { RunDetailView, ThreadDetailView, WorkspaceView } from "../../api/types";
import { ExecutionDetails, ExecutionInteractionPanel, ExecutionProfilePanel } from "../../components/run-permission-settings";
import { useLocale } from "../../lib/locale";
import { v2QueryKeys } from "../query-keys";

export function V2ExecutionSettings({ client, threadID, workspaces }: {
  client: APIClient;
  threadID: string;
  workspaces: WorkspaceView[];
}) {
  const { t } = useLocale();
  const thread = useQuery({
    queryKey: v2QueryKeys.thread(threadID),
    queryFn: ({ signal }) => client.get<ThreadDetailView>(
      `/threads/${encodeURIComponent(threadID)}`, {}, signal),
    enabled: Boolean(threadID),
  });
  const currentRun = thread.data?.active_run ?? thread.data?.last_run;
  const runID = currentRun?.id ?? "";
  const detail = useQuery({
    queryKey: ["run", runID],
    queryFn: ({ signal }) => client.get<RunDetailView>(`/runs/${encodeURIComponent(runID)}`, {}, signal),
    enabled: Boolean(runID),
  });
  const readiness = useQuery({
    queryKey: ["run", runID, "capability-readiness"],
    queryFn: ({ signal }) => client.runCapabilityReadiness(runID, signal),
    enabled: Boolean(runID),
  });
  const retry = () => {
    void thread.refetch();
    if (runID) {
      void detail.refetch();
      void readiness.refetch();
    }
  };
  const project = workspaces.find(({ id }) => id === thread.data?.thread.workspace_id);
  return <section aria-label={t("当前任务执行环境", "Task execution environment")} className="v2-settings-section v2-execution-settings">
    {!threadID ? <p className="v2-settings-empty">{t("先打开一个对话，再选择执行环境。", "Open a conversation to choose an execution environment.")}</p>
      : thread.isSuccess && !runID ? <p>{t("发送消息后即可选择执行环境。", "Send a message to choose an environment.")}</p>
      : thread.isError || detail.isError || readiness.isError
        ? <p role="alert">{t("无法读取当前任务的执行环境。", "Could not read this task's execution environment.")}<button className="v2-settings-button" onClick={retry} type="button">{t("重试执行环境", "Reload execution environment")}</button></p>
        : thread.isPending || detail.isPending || readiness.isPending || !detail.data || !readiness.data
          ? <p role="status">{t("正在读取执行环境…", "Loading execution environment…")}</p>
          : <>
            <div className="v2-setting-row v2-task-workspace">
              <div><strong>{project?.name ?? t("当前项目", "Current project")}</strong>
                <span>{detail.data.run.standard_code_preset_configured
                  ? t("文件编辑和沙箱命令使用隔离工作区。", "Edits and sandboxed commands use an isolated workspace.")
                  : t("文件编辑使用已连接的项目目录。", "Edits use the connected project directory.")}</span></div>
              <div className="v2-setting-value">
                <ExecutionDetails detail={detail.data} readiness={readiness.data} key={runID} />
              </div>
            </div>
            {!client.hasControl && <p>{t("当前连接仅可查看执行设置。", "Execution settings are read-only on this connection.")}</p>}
            <ExecutionProfilePanel client={client} detail={detail.data} readiness={readiness.data} key={`profile-${runID}`} />
            <ExecutionInteractionPanel client={client} detail={detail.data} readiness={readiness.data} key={`interaction-${runID}`} />
          </>}
  </section>;
}
