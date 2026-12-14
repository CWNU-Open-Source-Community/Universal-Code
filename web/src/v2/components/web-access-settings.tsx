import { useId, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { APIClient } from "../../api/client";
import type { AvailableModelRouteView, WebAccessMode } from "../../api/types";
import { modelDisplayName, useConversationModels } from "../conversation-models";
import { searchModeLabel, useProviderDefinitions } from "./provider-settings";
import { SettingsDialog } from "./settings-ui";
import { canonicalizeExactNetworkTargets, exactNetworkTargetLooksValid, parseExactNetworkTargets } from "./network-scope-control";
import { V2WebAccessModeSelect, webAccessModeDetail } from "./web-access-mode";
import { useLocale } from "../../lib/locale";

function SearchSource({ client, model, onOpenModels }: {
  client: APIClient;
  model: AvailableModelRouteView;
  onOpenModels: () => void;
}) {
  const { t } = useLocale();
  const definitions = useProviderDefinitions(client);
  const provider = definitions.data?.providers.find((entry) => entry.id === model.provider_id);
  const name = modelDisplayName(model.model);
  const value = definitions.isError ? t("无法读取搜索设置", "Couldn’t load search settings")
    : definitions.isPending ? t("正在读取…", "Loading…")
    : provider?.enabled && provider.revision === model.definition_revision && provider.models.includes(model.model)
      ? `${name} · ${searchModeLabel(t, provider.search_mode)}`
      : t("请检查默认模型", "Check the default model");
  return <div className="v2-setting-row">
    <div><strong>{t("默认模型的搜索来源", "Search provider for the default model")}</strong>
      <span role={definitions.isError ? "alert" : undefined}>{value}</span></div>
    <div className="v2-setting-value">
      <button onClick={onOpenModels} type="button">{t("模型设置", "Model settings")}</button>
    </div>
  </div>;
}

export function V2WebAccessSettings({ client, mode, targets, onChange, onOpenPermissions, onOpenModels,
  hasThread }: {
  client: APIClient;
  onOpenModels: () => void;
  mode: WebAccessMode;
  targets: string[];
  onChange?: (mode: WebAccessMode, targets: string[]) => void;
  onOpenPermissions: () => void;
  hasThread: boolean;
}) {
  const { t } = useLocale();
  const showSource = mode !== "disabled" && Boolean(client.hasProviderDefinitions && client.hasModelControl);
  const { catalog, defaultModel } = useConversationModels(client, showSource);
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState("");
  const [confirmOpen, setConfirmOpen] = useState(false);
  const inputRef = useRef<HTMLTextAreaElement>(null);
  const backRef = useRef<HTMLButtonElement>(null);
  const editRef = useRef<HTMLButtonElement>(null);
  const detailID = useId();
  const raw = useMemo(() => parseExactNetworkTargets(draft), [draft]);
  const invalid = raw.filter((target) => !exactNetworkTargetLooksValid(target));
  const parsed = useMemo(() => invalid.length === 0 ? canonicalizeExactNetworkTargets(raw) : [], [invalid.length, raw]);

  const close = () => { setEditing(false); setConfirmOpen(false); };
  useLayoutEffect(() => {
    if (editing) (confirmOpen ? backRef : inputRef).current?.focus();
  }, [editing, confirmOpen]);

  return <>
    <header className="v2-settings-heading"><h1>{t("网页访问", "Web access")}</h1></header>
    <section className="v2-settings-section v2-web-access-settings">
      <div className="v2-setting-row">
        <div><strong>{t("新对话的联网权限", "Web access in new chats")}</strong><span id={detailID}>{webAccessModeDetail(mode, t)}</span></div>
        <div className="v2-setting-value"><V2WebAccessModeSelect mode={mode} describedBy={detailID}
          disabled={!onChange} onChange={(next) => {
            close();
            onChange?.(next, next === "rules" ? targets : []);
          }} /></div>
      </div>
      {mode === "rules" && <div className="v2-setting-row">
        <div><strong>{t("预先允许的域名", "Preapproved domains")}</strong>
          {targets.length > 0 && <span>{targets.join(t("、", ", "))}</span>}</div>
        <div className="v2-setting-value"><button aria-haspopup="dialog" disabled={!onChange} ref={editRef} type="button"
          onClick={() => { setDraft(targets.join("\n")); setEditing(true); }}>{t("编辑域名", "Edit domains")}</button></div>
      </div>}
      {showSource && catalog.isError && <div className="v2-setting-row">
        <div role="alert">{t("无法读取默认模型", "Couldn’t load the default model")}</div>
        <div className="v2-setting-value"><button onClick={() => void catalog.refetch()} type="button">{t("重试", "Retry")}</button></div>
      </div>}
      {showSource && catalog.isSuccess && defaultModel && defaultModel.definition_revision > 0 &&
        <SearchSource client={client} model={defaultModel} onOpenModels={onOpenModels} />}
      {hasThread && <div className="v2-setting-row">
        <div><strong>{t("当前任务", "Current task")}</strong></div>
        <div className="v2-setting-value"><button onClick={onOpenPermissions} type="button">{t("管理网页权限", "Manage web permissions")}</button></div>
      </div>}
    </section>
    <SettingsDialog open={editing && mode === "rules"} onClose={close} returnFocusRef={editRef} initialFocusRef={inputRef}
      title={confirmOpen ? t("保存新对话网页规则？", "Save web rules for new conversations?") : t("编辑域名", "Edit domains")}
      footer={<>
        <button className="v2-settings-button" type="button" ref={backRef}
          onClick={confirmOpen ? () => setConfirmOpen(false) : close}>{confirmOpen ? t("返回编辑", "Back to edit") : t("取消", "Cancel")}</button>
        <button className="v2-settings-button is-primary" disabled={!onChange || invalid.length > 0} type="button"
          onClick={() => {
            if (!confirmOpen) { setConfirmOpen(true); return; }
            onChange?.("rules", parsed);
            close();
          }}>{confirmOpen ? t("保存域名", "Save domains") : t("检查域名", "Review domains")}</button>
      </>}>
      {confirmOpen ? <div className="v2-web-access-target-editor">
        <p>{parsed.length
          ? t("新对话可以直接读取以下域名，其他网站仍需批准。", "New chats can read these domains directly. Other sites still require approval.")
          : t("清空后，新对话每次读取网页都需要批准。", "Clearing this list will require approval for web reads in new chats.")}</p>
        {parsed.length > 0 && <ul>{parsed.map((host) => <li key={host}><code>{host}</code></li>)}</ul>}
      </div> : <div className="v2-web-access-target-editor">
        <label><span>{t("每行一个公网 HTTPS 域名", "One public HTTPS domain per line")}</span>
          <textarea aria-label={t("新对话允许的 HTTPS 域名", "Allowed HTTPS domains for new conversations")}
            aria-invalid={invalid.length > 0} ref={inputRef} onChange={(event) => setDraft(event.target.value)}
            placeholder={"docs.example.com\nhttps://example.org"} rows={5} spellCheck={false} value={draft} /></label>
        {invalid.length > 0 && <p className="v2-network-error" role="alert">
          {t("只接受无路径、查询或通配符的公网 HTTPS 域名。请修改 ", "Remove paths, queries and wildcards. Check these public HTTPS domains ")}
          {invalid.join(t("、", ", "))}</p>}
      </div>}
    </SettingsDialog>
  </>;
}
