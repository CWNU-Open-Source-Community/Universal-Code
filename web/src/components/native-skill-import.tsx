import { useRef, useState } from "react";
import { useIsMutating, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { APIClient } from "../api/client";
import { formatBytes } from "../lib/format";
import { useLocale } from "../lib/locale";
import { extensionChange, ExtensionDialog, stateLabel } from "./extension-ui";

export function WebSkillInstall({ client, onClose }: { client: APIClient; onClose: () => void }) {
  const { t } = useLocale();
  const [source, setSource] = useState("zip");
  const busy = useIsMutating({ mutationKey: extensionChange }) > 0;
  return <ExtensionDialog title={t("导入技能", "Import skill")} onClose={onClose}>
    <div className="extension-form">
      <label>{t("导入来源", "Import source")}
        <select disabled={busy} value={source} onChange={(event) => setSource(event.target.value)}>
          <option value="zip">{t("ZIP 文件", "ZIP file")}</option>
          <option value="directory">{t("技能文件夹", "Skill folder")}</option>
        </select>
      </label>
      <NativeSkillImport key={source} client={client} directory={source === "directory"} />
    </div>
  </ExtensionDialog>;
}

async function encodedFile(file: File) {
  const bytes = new Uint8Array(await file.arrayBuffer());
  let binary = "";
  for (let offset = 0; offset < bytes.length; offset += 0x8000) binary += String.fromCharCode(...bytes.subarray(offset, offset + 0x8000));
  return btoa(binary);
}

export function NativeSkillImport({ client, directory = true }: { client: APIClient; directory?: boolean }) {
  const { t } = useLocale();
  const queryClient = useQueryClient();
  const input = useRef<HTMLInputElement>(null);
  const operationKey = useRef("");
  const [files, setFiles] = useState<File[]>([]);
  const [confirmed, setConfirmed] = useState(false);
  const inventory = useQuery({ queryKey: ["extensions", "", ""],
    queryFn: ({ signal }) => client.extensionInventory("", signal), enabled: directory && client.hasSkillInstallation });
  const enabled = client.hasSkillInstallation && (!directory || Boolean(!inventory.isError && inventory.data?.onboarding?.native_skill_directory_import));
  const rootName = directory ? files[0]?.webkitRelativePath.split("/")[0] ?? "" : files[0]?.name;
  const totalBytes = files.reduce((total, file) => total + file.size, 0);
  const install = useMutation({
    mutationKey: extensionChange,
    mutationFn: async () => {
      if (!enabled || !confirmed) throw new Error(t("请确认导入权限。", "Confirm import permissions."));
      if (!directory) return client.installSkillPackage({
        version: "skill_package_installation.v1", archive_base64: await encodedFile(files[0]),
        surface: "code", confirm_untrusted: true,
      }, operationKey.current);
      if (!rootName || files.length === 0 || files.length > 1024 || totalBytes > 8 * 1024 * 1024 ||
        files.some((file) => !file.webkitRelativePath.startsWith(`${rootName}/`))) {
        throw new Error(t("请选择一个文件夹，最多 1024 个文件、合计 8 MiB。", "Choose one folder with up to 1024 files and 8 MiB total."));
      }
      const entries = await Promise.all(files.map(async (file) => ({
        path: file.webkitRelativePath.slice(rootName.length + 1), content_base64: await encodedFile(file),
      })));
      return client.installSkillPackage({ version: "plugin-installation.v2", surface: "code", confirm_untrusted: true,
        directory: { root_name: rootName, files: entries },
      }, operationKey.current);
    },
    onSuccess: (result) => queryClient.invalidateQueries({ queryKey: "installation" in result ? ["extensions"] : ["skill-package-registry", false] }),
  });
  const choose = directory ? t("选择文件夹", "Choose folder") : t("选择 ZIP 文件", "Choose ZIP file");
  const imported = install.data && "installation" in install.data && install.data.installation;
  return <>
    {directory && enabled && <p>{t("文件夹须包含 SKILL.md。最多 1024 个文件，合计不超过 8 MiB。", "Include SKILL.md in the folder. Up to 1024 files and 8 MiB total.")}</p>}
    {!enabled && <p role="status">{inventory.isLoading ? t("正在检查导入权限…", "Checking import permissions…") :
      t("无法导入文件夹，请改用 ZIP 文件。", "Folder import is unavailable. Choose a ZIP file instead.")}</p>}
    <input hidden multiple={directory} accept={directory ? undefined : "application/zip,.zip"} type="file" aria-label={choose}
      ref={(node) => { input.current = node; if (directory) node?.setAttribute("webkitdirectory", ""); }}
      disabled={!enabled || install.isPending} onChange={(event) => {
        const selected = Array.from(event.target.files ?? []);
        if (selected.length) {
          setFiles(selected);
          setConfirmed(false);
          install.reset();
          operationKey.current = `web-skill-${directory ? "directory" : "install"}-${crypto.randomUUID()}`;
        }
        event.currentTarget.value = "";
      }} />
    <button className="v2-settings-button" disabled={!enabled || install.isPending}
      onClick={() => input.current?.click()} type="button">{choose}</button>
    {files.length > 0 && !install.isSuccess && <>
      <strong>{rootName} · {formatBytes(totalBytes)}</strong>
      {directory && <ul className="extension-list" aria-label={t("待上传文件", "Files to upload")}>
        {files.map((file) => <li key={file.webkitRelativePath}>{file.webkitRelativePath} · {formatBytes(file.size)}</li>)}
      </ul>}
      <label><input checked={confirmed} type="checkbox" disabled={install.isPending}
        onChange={(event) => setConfirmed(event.target.checked)} />
        {t("允许上传并以未受信任状态导入到 Code。运行时仍需任务授权。", "Upload and import as untrusted in Code. Execution requires task permission.")}</label>
      <button className="v2-settings-button is-primary" type="button" disabled={!enabled || !confirmed || install.isPending}
        onClick={() => install.mutate()}>{install.isPending ? t("正在导入…", "Importing…") : t("导入", "Import")}</button>
    </>}
    {install.isSuccess && <p role="status">{imported ?
      imported.manifest.name + " · " + stateLabel(imported.state, t) + (imported.state === "staged" ? t("。请在已安装列表中审查并启用。", ". Review and enable it under Installed.") : "")
      : t("技能已安装。", "Skill installed.")}</p>}
    {install.error && <p role="alert">{install.error.message}</p>}
  </>;
}
