import { useId, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { FolderOpen } from "lucide-react";
import type { APIClient } from "../../api/client";
import type { ProjectlessDirectory } from "../../api/types";
import { chooseDesktopProjectlessDirectory, desktopBridgeAvailable, desktopProjectlessDirectoryEnabled, desktopStorageBridge } from "../../lib/desktop-bridge";
import { SettingsDialog } from "./settings-ui";
import { StorageLocationSettings } from "./storage-location-settings";
import { useLocale } from "../../lib/locale";

export const projectlessDirectoryQueryKey = ["v2", "projectless-directory"] as const;

export function V2ProjectlessDirectorySettings({ client }: { client: APIClient }) {
  if (!client.hasProjectlessWorkspaces) return null;
  const storage = desktopProjectlessDirectoryEnabled() && desktopStorageBridge();
  return storage ? <StorageLocationSettings client={client} bridge={storage} queryKey={projectlessDirectoryQueryKey} />
    : <ProjectlessDirectorySettings client={client} />;
}

function ProjectlessDirectorySettings({ client }: { client: APIClient }) {
  const { t } = useLocale();
  const queries = useQueryClient();
  const inputID = useId();
  const [editing, setEditing] = useState(false);
  const pathRef = useRef<HTMLInputElement>(null);
  const [path, setPath] = useState("");
  const [saved, setSaved] = useState(false);
  const native = desktopProjectlessDirectoryEnabled();
  const canImport = !desktopBridgeAvailable() && client.hasWorkspaceImport;
  const current = useQuery({ queryKey: projectlessDirectoryQueryKey,
    queryFn: ({ signal }) => client.getProjectlessDirectory(signal),
    enabled: client.hasProjectlessWorkspaces === true, retry: false });
  const update = useMutation({
    mutationFn: async (directory: string | undefined): Promise<ProjectlessDirectory | null> => {
      if (native) return chooseDesktopProjectlessDirectory();
      return client.setProjectlessDirectory(directory!);
    },
    onMutate: () => setSaved(false),
    onSuccess: async (settings) => {
      if (!settings) return;
      await queries.cancelQueries({ queryKey: projectlessDirectoryQueryKey });
      queries.setQueryData(projectlessDirectoryQueryKey, settings);
      setEditing(false);
      setPath("");
      setSaved(true);
    },
  });
  const close = () => { setEditing(false); update.reset(); setPath(""); };
  const failure = update.isError && <p className="v2-inline-error" role="alert">
    {t("目录未能更改，", "Could not change directory. ")}{update.error.message}</p>;
  return <section className="v2-settings-section v2-projectless-directory" aria-labelledby={`${inputID}-heading`}>
    <div className="v2-setting-row">
      <div><strong id={`${inputID}-heading`}>{t("本地聊天目录", "Local chat directory")}</strong>
        {current.data && !current.isError ? <code className="v2-projectless-path">{current.data.directory_path}</code>
          : current.isPending ? <span>{t("正在读取目录…", "Loading directory…")}</span> : null}
        {(native || canImport) && <span>{t("新聊天会在这里创建独立子目录。", "Each new chat gets a separate subfolder here.")}</span>}
      </div>
      {(native || canImport) && <div className="v2-setting-value"><button disabled={update.isPending} type="button"
        onClick={() => { update.reset(); setSaved(false); if (native) update.mutate(undefined); else setEditing(true); }}>
        <FolderOpen aria-hidden="true" size={14} />{update.isPending ? t("正在更改…", "Changing…") : t("更改目录", "Change directory")}
      </button></div>}
    </div>
    <SettingsDialog open={editing && canImport} title={t("更改目录", "Change directory")} initialFocusRef={pathRef}
      busy={update.isPending} onClose={close} footer={<>
        <button type="button" className="v2-settings-button" disabled={update.isPending} onClick={close}>{t("取消", "Cancel")}</button>
        <button className="v2-settings-button is-primary" disabled={!path.trim() || update.isPending}
          form={inputID + "-form"} type="submit">{t("使用此目录", "Use this directory")}</button>
      </>}>
      <form id={inputID + "-form"} className="v2-projectless-form" onSubmit={(event) => {
        event.preventDefault(); if (path.trim() && !update.isPending) update.mutate(path);
      }}>
        <label htmlFor={inputID}>{t("服务电脑上的目录", "Directory on the service computer")}</label>
        <input autoComplete="off" disabled={update.isPending} id={inputID} maxLength={4096}
          placeholder={t("已有文件夹的完整路径", "Full path to an existing folder")} ref={pathRef}
          onChange={(event) => setPath(event.target.value)} required spellCheck={false} value={path} />
        {failure}
      </form>
    </SettingsDialog>
    {current.isError && <><p className="v2-inline-error" role="alert">{t("无法读取目录：", "Could not load the directory: ")}{current.error.message}</p>
      <button className="v2-setting-link" onClick={() => void current.refetch()} type="button">{t("重新读取目录", "Reload directory")}</button></>}
    {!editing && failure}
    {saved && <p className="v2-settings-hint" role="status">{t("默认目录已更新。", "Default directory updated.")}</p>}
  </section>;
}
