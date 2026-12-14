import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { APIClient } from "../api/client";
import type { SkillCatalogPublisherView } from "../api/types";
import { useLocale } from "../lib/locale";

import { extensionChange, ExtensionDialog, ExtensionRow, InfoList } from "./extension-ui";
import { Plus, RefreshCw } from "lucide-react";

const queryKey = ["skill-catalog-publishers"];

export function SkillCatalogTrust({ client }: { client: APIClient }) {
  const { t } = useLocale();
  const [panel, setPanel] = useState("");
  const queryClient = useQueryClient();
  const list = useQuery({ queryKey, queryFn: ({ signal }) => client.listSkillCatalogPublishers(signal), retry: false });
  const [name, setName] = useState("");
  const [team, setTeam] = useState("");
  const [publicKey, setPublicKey] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const trust = useMutation({ mutationKey: extensionChange, mutationFn: async () => {
    const encoded = publicKey.trim();
    if (!/^[a-zA-Z0-9+/]{43}=$/u.test(encoded)) throw new Error(t("请输入 Base64 编码的 Ed25519 公钥。", "Enter a base64 Ed25519 public key."));
    const decoded = Uint8Array.from(atob(encoded), (char) => char.charCodeAt(0));
    if (decoded.length !== 32 || btoa(String.fromCharCode(...decoded)) !== encoded) throw new Error(t("请输入规范 Base64 格式的 32 字节 Ed25519 公钥。", "Enter a canonical base64 Ed25519 public key of 32 bytes."));
    const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", decoded));
    const fingerprint = Array.from(digest, (byte) => byte.toString(16).padStart(2, "0")).join("");
    return client.controlSkillCatalogPublisher({ version: "skill-catalog-control.v1", action: "trust", expected_updated_at: "",
      fingerprint, public_key: encoded, name: name.trim(), team: team.trim(), confirm: true });
  }, onSuccess: async () => {
    setPanel("");
    await queryClient.invalidateQueries({ queryKey });
  }, onError: () => { setConfirmed(false); void queryClient.invalidateQueries({ queryKey }); } });
  const enabled = client.hasSkillInstallation && list.data?.control_enabled === true && !list.isError;
  const change = (update: () => void) => { update(); setConfirmed(false); trust.reset(); };
  const selected = list.data?.publishers.find((publisher) => publisher.fingerprint === panel);
  return <>
    <div className="extension-tools">
      <p className="extension-note">{t("公钥用于验证技能目录中的签名。", "Public keys verify signatures in the skill catalog.")}</p>
      <div className="v2-settings-actions">
        <button className="v2-settings-button" type="button" disabled={list.isFetching || trust.isPending}
          onClick={() => void list.refetch()}><RefreshCw size={15} aria-hidden="true" />{t("刷新", "Refresh")}</button>
        {enabled && <button className="v2-settings-button is-primary" type="button"
          onClick={() => { setName(""); setTeam(""); setPublicKey(""); change(() => setPanel("new")); }}>
          <Plus size={15} aria-hidden="true" />{t("添加发布者", "Add publisher")}</button>}
      </div>
    </div>
    {list.isPending && <p role="status">{t("正在读取发布者…", "Loading publishers…")}</p>}
    {list.error && <p role="alert">{list.error.message}</p>}
    {list.data && !enabled && <p role="status" className="extension-note">{t("当前连接仅可查看发布者。", "This connection has read-only access to publishers.")}</p>}
    {list.data?.publishers.map((publisher) => <ExtensionRow name={publisher.name} key={publisher.fingerprint}
      description={publisher.team} state={publisher.trust_class}
      action={enabled ? t("管理", "Manage") : t("详情", "Details")} onOpen={() => setPanel(publisher.fingerprint)} />)}
    {list.data?.publishers.length === 0 && <p className="extension-empty-message">{t("尚未添加发布者。", "No publishers added.")}</p>}
    {selected && <ExtensionDialog title={selected.name} onClose={() => setPanel("")}>
      <PublisherControl client={client} enabled={enabled} key={selected.updated_at} publisher={selected} />
    </ExtensionDialog>}
    {panel === "new" && <ExtensionDialog title={t("添加发布者", "Add publisher")} onClose={() => setPanel("")}>
      <form className="extension-form" onSubmit={(event) => { event.preventDefault(); trust.mutate(); }}>
        <fieldset disabled={!enabled || trust.isPending}>
          <div className="extension-pair">
            <label>{t("发布者名称", "Publisher name")}<input required maxLength={96} value={name} onChange={(event) => change(() => setName(event.target.value))} /></label>
            <label>{t("团队（可选）", "Team (optional)")}<input maxLength={128} value={team} onChange={(event) => change(() => setTeam(event.target.value))} /></label>
          </div>
          <label>{t("Ed25519 公钥（Base64）", "Ed25519 public key (base64)")}<input required maxLength={44} value={publicKey} onChange={(event) => change(() => setPublicKey(event.target.value))} /></label>
          <label><input type="checkbox" checked={confirmed} onChange={(event) => setConfirmed(event.target.checked)} />
            {t("我已核对公钥来源，信任此发布者。", "I verified the key source and trust this publisher.")}</label>
          <button className="v2-settings-button is-primary" type="submit" disabled={!confirmed || !name.trim() || !publicKey.trim()}>
            {trust.isPending ? t("正在保存…", "Saving…") : t("信任发布者", "Trust publisher")}</button>
        </fieldset>
      </form>
      {trust.error && <p role="alert">{trust.error.message}</p>}
    </ExtensionDialog>}
  </>;
}

function PublisherControl({ client, enabled, publisher }: { client: APIClient; enabled: boolean; publisher: SkillCatalogPublisherView }) {
  const { t, locale } = useLocale();
  const queryClient = useQueryClient();
  const [confirmed, setConfirmed] = useState(false);
  const action = publisher.trust_class === "trusted" ? "revoke" : "trust";
  const change = useMutation({ mutationKey: extensionChange, mutationFn: () => client.controlSkillCatalogPublisher({
    version: "skill-catalog-control.v1", action, fingerprint: publisher.fingerprint,
    expected_updated_at: publisher.updated_at, confirm: true,
    ...(action === "trust" ? { public_key: publisher.public_key, name: publisher.name, team: publisher.team } : {}),
  }), onSettled: () => { setConfirmed(false); return queryClient.invalidateQueries({ queryKey }); } });
  return <>
    <InfoList items={[
      [t("团队", "Team"), publisher.team],
      [t("公钥指纹", "Key fingerprint"), <code>{publisher.fingerprint}</code>],
      [t("公钥", "Public key"), <code>{publisher.public_key}</code>],
      [t("更新于", "Updated"), new Date(publisher.updated_at).toLocaleString(locale)],
    ]} />
    {enabled && <div className="extension-form">
      <label><input type="checkbox" checked={confirmed} disabled={change.isPending} onChange={(event) => setConfirmed(event.target.checked)} />
        {action === "revoke" ? t("确认撤销对此发布者的信任。", "Confirm revoking trust in this publisher.") :
          t("我已重新核对公钥来源，确认恢复信任。", "I rechecked the public key source and confirm restoring trust.")}</label>
      <button className={"v2-settings-button " + (action === "revoke" ? "is-danger" : "is-primary")} type="button" disabled={!confirmed || change.isPending} onClick={() => change.mutate()}>
        {action === "revoke" ? t("撤销信任", "Revoke trust") : t("恢复信任", "Restore trust")}</button>
    </div>}
    {change.error && <p role="alert">{change.error.message}</p>}
  </>;
}
