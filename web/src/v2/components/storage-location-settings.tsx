import { useId, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Database, Folder, FolderOpen, RotateCcw } from "lucide-react";
import type { APIClient } from "../../api/client";
import { parseProjectlessDirectory } from "../../api/client/responses/workspaces";
import { chooseDesktopProjectlessDirectory } from "../../lib/desktop-bridge";
import {
  chooseApplicationDirectory, readStorageLocations, type DirectoryChoice, type NativeStorageBridge,
} from "../../lib/desktop-storage";
import { type LocaleText, useLocale } from "../../lib/locale";
import { SettingsDialog } from "./settings-ui";
import "./storage-location-settings.css";

const dataKey = ["v2", "application-directory"] as const;
type Operation = "choose" | "schedule" | "cancel" | "workspace" | "reset" | "open-data" | "open-workspace";

function locationFailure(t: LocaleText, error: unknown) {
  const reason = error instanceof Error ? error.message : String(error);
  if (reason.includes("storage_not_empty")) return t("请选择一个空文件夹，或在目标位置新建文件夹。", "Choose an empty folder or create a new one.");
  if (reason.includes("storage_overlap")) return t("应用数据、程序和工作区需要各自独立的文件夹。", "Use separate folders for the app, its data, and workspaces.");
  if (reason.includes("storage_invalid")) return t("请选择本机上的实际文件夹，避开磁盘根目录和链接。", "Choose a local folder outside drive roots and links.");
  if (reason.includes("storage_changed")) return t("文件夹已改变，请重新选择。", "The folder changed. Select it again.");
  return t("无法使用该文件夹，请检查磁盘连接和读写权限。", "Check the drive connection and folder permissions.");
}

export function StorageLocationSettings({ client, bridge, queryKey }: {
  client: APIClient; bridge: NativeStorageBridge; queryKey: readonly string[];
}) {
  const { t } = useLocale();
  const queries = useQueryClient();
  const heading = useId();
  const [choice, setChoice] = useState<DirectoryChoice | null>(null);
  const [feedback, setFeedback] = useState("");
  const returnFocus = useRef<HTMLButtonElement>(null);
  const cancelFocus = useRef<HTMLButtonElement>(null);
  const data = useQuery({ queryKey: dataKey, queryFn: () => readStorageLocations(bridge), retry: false });
  const work = useQuery({ queryKey, queryFn: ({ signal }) => client.getProjectlessDirectory(signal), retry: false });
  const current = work.data?.directory_path;
  const defaultPath = work.data?.default_directory_path;
  const location = data.data;
  const action = useMutation({
    mutationFn: async (op: Operation) => {
      if (op === "open-data" || op === "open-workspace") {
        await bridge.OpenStorageDirectory(op === "open-data" ? "data" : "workspace");
      } else if (op === "choose") {
        setChoice(await chooseApplicationDirectory(bridge));
      } else if (op === "schedule" || op === "cancel") {
        if (op === "schedule") {
          if (!choice) throw new Error("storage_changed");
          await bridge.ScheduleDataMigration(choice.handle);
        } else await bridge.CancelDataMigration();
        setChoice(null);
        await queries.invalidateQueries({ queryKey: dataKey });
      } else {
        const result = op === "reset" ? parseProjectlessDirectory(await bridge.ResetProjectlessDirectory())
          : await chooseDesktopProjectlessDirectory();
        if (!result) return;
        await queries.cancelQueries({ queryKey });
        queries.setQueryData(queryKey, result);
        setFeedback(t("新工作区将使用此文件夹。", "New workspaces will use this folder."));
      }
    },
    onMutate: () => setFeedback(""),
  });
  const busy = action.isPending;
  const failure = action.isError && <p className="v2-inline-error" role="alert">{locationFailure(t, action.error)}</p>;
  const dismiss = () => { setChoice(null); action.reset(); };
  const title = t("迁移应用数据", "Move app data");
  const retry = (reload: () => void) => <button type="button" className="v2-setting-link" onClick={reload}>{t("重新读取", "Retry")}</button>;
  const pathButton = (kind: "data" | "workspace", path: string, label: string) =>
    <button className="v2-storage-path" aria-label={label} type="button" disabled={busy}
      onClick={() => action.mutate(kind === "data" ? "open-data" : "open-workspace")}>
      <bdi dir="ltr">{path}</bdi><FolderOpen aria-hidden="true" size={14} />
    </button>;

  return <section className="v2-settings-section v2-storage" aria-labelledby={heading}>
    <h2 id={heading}>{t("存储位置", "Storage")}</h2>
    <div className="v2-storage-row">
      <Database size={17} aria-hidden="true" />
      <div className="v2-storage-info">
        <strong>{t("应用数据", "App data")}</strong>
        {data.isError ? <span role="alert">{t("无法读取应用数据位置。", "Could not read the data location.")}</span>
          : location ? <>
            <span>{location.managed ? t("由环境变量 UNIVERSAL_CODE_HOME 指定。", "Set by UNIVERSAL_CODE_HOME.")
              : t("会话记录、模型配置和应用偏好", "Conversation history, model settings and preferences")}</span>
            {pathButton("data", location.directory, t("打开应用数据文件夹", "Open app data folder"))}
          </> : <span>{t("正在读取…", "Loading…")}</span>}
      </div>
      <div className="v2-setting-value">
        {data.isError ? retry(() => void data.refetch()) : location && !location.managed && !location.pending &&
          <button type="button" ref={returnFocus} disabled={busy} aria-label={title}
            onClick={() => action.mutate("choose")}>{t("迁移…", "Move…")}</button>}
      </div>
    </div>
    {location?.pending && <div className="v2-storage-pending">
      <div role={location.failed ? "alert" : "status"}>
        {location.failed ? t("上次迁移未完成，仍在使用原目录。下次启动时会重试。", "The move failed. Your original folder is in use. Another attempt is scheduled for next launch.")
          : t("下次启动时迁移到", "Moving on next launch to")}
        <bdi dir="ltr">{location.pending}</bdi>
      </div>
      <button type="button" className="v2-setting-link" disabled={busy} onClick={() => action.mutate("cancel")}>
        {t("取消迁移", "Cancel move")}
      </button>
    </div>}
    <div className="v2-storage-row">
      <Folder size={17} aria-hidden="true" />
      <div className="v2-storage-info">
        <strong>{t("新工作区", "New workspaces")}</strong>
        {work.isError ? <span role="alert">{t("无法读取默认文件夹。", "Could not read the default folder.")}</span>
          : current ? <>
            <span>{t("未指定项目时，新对话在这里创建文件夹。已有文件保留在原处。", "Chats without a project start here. Existing files stay in place.")}</span>
            {pathButton("workspace", current, t("打开工作区默认文件夹", "Open default workspace folder"))}
          </> : <span>{t("正在读取…", "Loading…")}</span>}
      </div>
      <div className="v2-setting-value">
        {work.isError ? retry(() => void work.refetch()) : current && <>
          {current !== defaultPath && <button type="button" disabled={busy} onClick={() => action.mutate("reset")}>
            <RotateCcw size={13} aria-hidden="true" />{t("恢复默认", "Reset")}
          </button>}
          <button type="button" disabled={busy} aria-label={t("更改新工作区文件夹", "Change workspace folder")}
            onClick={() => action.mutate("workspace")}>{t("更改…", "Change…")}</button>
        </>}
      </div>
    </div>
    {!choice && failure}
    {feedback && <p role="status" className="v2-storage-feedback">{feedback}</p>}
    <SettingsDialog open={!!choice} title={title} busy={busy} onClose={dismiss} initialFocusRef={cancelFocus}
      returnFocusRef={returnFocus} footer={<>
        <button type="button" ref={cancelFocus} disabled={busy} className="v2-settings-button" onClick={dismiss}>{t("取消", "Cancel")}</button>
        <button type="button" disabled={busy || action.isError} className="v2-settings-button is-primary"
          onClick={() => action.mutate("schedule")}>{t("下次启动时迁移", "Move on next launch")}</button>
      </>}>
      <dl className="v2-storage-route">
        <dt>{t("当前", "From")}</dt><dd><bdi dir="ltr">{location?.directory}</bdi></dd>
        <dt>{t("迁移到", "To")}</dt><dd><bdi dir="ltr">{choice?.path}</bdi></dd>
      </dl>
      <p className="v2-storage-note">{t("校验通过后切换到新目录。原数据留作备份，工作区和项目文件保持原位。", "The app will switch after verifying the copy. Original data stays as a backup. Workspaces and projects stay in place.")}</p>
      {failure}
    </SettingsDialog>
  </section>;
}
