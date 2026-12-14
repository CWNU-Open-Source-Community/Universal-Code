import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { APIClient } from "../api/client";
import type { SkillPackageInventoryView } from "../api/types";
import { useLocale } from "../lib/locale";
import { ExtensionDialog, extensionChange, ExtensionRow, InfoList } from "./extension-ui";
import { PluginManager, PluginRow } from "./extension-management";

export type SkillPackageRegistrySource = {
  load: (includeRemoved: boolean, signal?: AbortSignal) => Promise<SkillPackageInventoryView>;
  remove: (skill: string, operationKey: string) => Promise<unknown>;
};

export function SkillPackageRegistry({ enabled, source, client, removed = false }: {
  enabled: boolean; source: SkillPackageRegistrySource; client?: APIClient; removed?: boolean;
}) {
  const { t, locale } = useLocale();
  const queries = useQueryClient();
  const [selected, setSelected] = useState<{ kind: "package" | "plugin"; id: string }>();
  const [confirmed, setConfirmed] = useState(false);
  const [notice, setNotice] = useState("");
  const removalResult = useRef<HTMLParagraphElement>(null);
  useEffect(() => {
    if (notice) removalResult.current?.focus();
  }, [notice]);
  const operationKeys = useRef(new Map<string, string>());
  const list = useQuery({
    queryKey: ["skill-package-registry", removed],
    queryFn: ({ signal }) => source.load(removed, signal),
    enabled, refetchOnWindowFocus: false,
  });
  const extensions = useQuery({
    queryKey: ["extensions", "", ""],
    queryFn: ({ signal }) => client!.extensionInventory("", signal),
    enabled: enabled && !removed && Boolean(client), refetchOnWindowFocus: false,
  });
  const close = () => { setSelected(undefined); setConfirmed(false); };
  const removal = useMutation({
    mutationKey: extensionChange,
    mutationFn: (skill: string) => {
      const operationKey = operationKeys.current.get(skill) ?? `skill-package-remove-${globalThis.crypto.randomUUID()}`;
      operationKeys.current.set(skill, operationKey);
      return source.remove(skill, operationKey);
    },
    onSuccess: (_value, skill) => {
      operationKeys.current.delete(skill);
      setNotice(t(`已移除 ${skill}，历史任务不受影响。`, `Removed ${skill}. Past tasks are unchanged.`));
      close();
      return queries.invalidateQueries({ queryKey: ["skill-package-registry"] });
    },
  });
  if (!enabled) {
    return <p role="status" className="extension-note">{t("安装和管理技能需要管理权限。", "You need permission to install and manage skills.")}</p>;
  }
  const plugins = !removed && client ? extensions.data?.plugins.filter((item) => item.manifest.capabilities.includes("skills")) ?? [] : [];
  const items = list.data?.items.filter((item) => item.status === (removed ? "removed" : "installed")) ?? [];
  const plugin = selected?.kind === "plugin" && plugins.find((item) => item.id === selected.id);
  const selectedItem = selected?.kind === "package" && items.find((item) => item.package_fingerprint === selected.id);
  const extensionError = !removed && client && extensions.error;
  const loading = list.isPending || (!removed && client && extensions.isPending);
  return <>
    {list.error && <p role="alert" className="inline-warning">{list.error.message}</p>}
    {extensionError && <p role="alert" className="inline-warning">{extensionError.message}</p>}
    {loading && <p role="status" className="extension-note">{t("正在读取技能…", "Loading skills…")}</p>}
    {notice && <p role="status" tabIndex={-1} ref={removalResult}>{notice}</p>}
    {!loading && !list.error && !extensionError && !items.length && !plugins.length &&
      <p className="extension-empty-message">{removed ? t("暂无移除记录。", "No skills removed.") :
        t("尚未安装技能。", "No skills installed.")}</p>}
    {client && plugins.map((item) => <PluginRow key={item.id} installation={item} client={client}
      lifecycle={extensions.data?.onboarding?.plugin_lifecycle} onOpen={() => setSelected({ kind: "plugin", id: item.id })} />)}
    {items.map((item, index) => removed ?
      <article className="v2-setting-row" key={index}>
        <div><strong>{item.skill}</strong><span>{item.surface}</span></div>
        {item.removal && <time className="extension-note" dateTime={item.removal.removed_at}>{new Date(item.removal.removed_at).toLocaleString(locale)}</time>}
      </article> :
      <ExtensionRow key={item.package_fingerprint} name={item.skill} action={t("移除", "Remove")}
        description={<>{item.surface}{!item.object_verified && <span className="inline-warning"> · {t("包内容暂不可读", "Package content unavailable")}</span>}</>}
        onOpen={() => {
          removal.reset();
          setNotice("");
          setConfirmed(false);
          setSelected({ kind: "package", id: item.package_fingerprint });
        }} />)}
    {removed && items.length > 0 && <p className="extension-note">{t("移除后会保留原始包和历史任务。新任务无法再选用这些技能。", "Files and past tasks are kept. Removed skills are unavailable in new tasks.")}</p>}
    {client && plugin && <ExtensionDialog title={plugin.manifest.name} onClose={close}>
      <PluginManager client={client} installation={plugin} />
    </ExtensionDialog>}
    {selectedItem && <ExtensionDialog title={t("移除技能", "Remove skill")} onClose={close}>
      <InfoList items={[
        [t("技能", "Skill"), selectedItem.skill],
        [t("安装位置", "Installed in"), selectedItem.surface],
        [t("包指纹", "Package fingerprint"), <code>{selectedItem.package_fingerprint}</code>],
      ]} />
      <div className="extension-form">
        <p>{t("移除后，新任务无法使用此技能。原始包和历史任务会保留。", "This skill will be unavailable in new tasks. Files and past tasks will be kept.")}</p>
        <label><input checked={confirmed} disabled={removal.isPending} type="checkbox"
          onChange={(event) => setConfirmed(event.target.checked)} />
          {t("确认移除此技能", "Confirm removal")}</label>
        {removal.error && <p role="alert">{removal.error.message}</p>}
        <div className="extension-inline-actions">
          <button className="v2-settings-button" disabled={removal.isPending} type="button" onClick={close}>{t("取消", "Cancel")}</button>
          <button className="v2-settings-button is-danger" disabled={!confirmed || removal.isPending}
            onClick={() => removal.mutate(selectedItem.skill)} type="button">
            {removal.isPending ? t("正在移除…", "Removing…") : t("移除", "Remove")}
          </button>
        </div>
      </div>
    </ExtensionDialog>}
  </>;
}
