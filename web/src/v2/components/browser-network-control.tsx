import { useId, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { APIClient } from "../../api/client";
import { browserNetworkQueryKey, readBrowserNetwork, saveBrowserNetwork,
  type BrowserNetworkAccess, type BrowserNetworkTarget, type BrowserNetworkView } from "../../api/browser-network";
import { agentBrowserQueryKey } from "../../api/agent-browser";
import type { ThreadDetailView } from "../../api/types";
import { useLocale } from "../../lib/locale";
import { v2QueryKeys } from "../query-keys";
import "./browser-network-control.css";

export function V2BrowserNetworkSettings({ client, threadID, draftWorkspaceID = "" }: {
  client: APIClient; threadID: string; draftWorkspaceID?: string;
}) {
  const { t } = useLocale();
  const thread = useQuery({ queryKey: v2QueryKeys.thread(threadID), enabled: Boolean(threadID),
    queryFn: ({ signal }) => client.get<ThreadDetailView>(`/threads/${encodeURIComponent(threadID)}`, {}, signal) });
  const detail = thread.data?.thread.id === threadID ? thread.data : undefined;
  const run = detail?.active_run ?? detail?.last_run;
  const workspaceID = threadID ? detail?.thread.workspace_id ?? "" : draftWorkspaceID;
  const target: BrowserNetworkTarget | undefined = run
    ? { kind: "runs", id: run.id } : workspaceID ? { kind: "workspaces", id: workspaceID } : undefined;
  return <section className="v2-settings-section"><h2>{threadID ? t("浏览器联网", "Internet access") : t("项目浏览器设置", "Project browser settings")}</h2>
    {target ? <V2BrowserNetworkControl client={client} target={target} />
      : threadID && thread.isError ? <p role="alert">{t("无法读取浏览器设置", "Could not read browser settings")}</p>
        : threadID && thread.isPending ? <p role="status">{t("正在读取浏览器设置…", "Loading browser settings…")}</p>
          : <p className="v2-settings-empty">{t("先选择一个项目。", "Select a project first.")}</p>}
  </section>;
}

export function V2BrowserNetworkControl(props: {
  client: APIClient; target: BrowserNetworkTarget;
}) {
  return <BrowserNetworkControl key={JSON.stringify([props.client.baseURL, props.target.kind, props.target.id])} {...props} />;
}

function BrowserNetworkControl({ client, target }: {
  client: APIClient; target: BrowserNetworkTarget;
}) {
  const { t } = useLocale();
  const queries = useQueryClient();
  const id = useId();
  const [draft, setDraft] = useState<{ restricted: boolean; origins: string; revision: number } | null>(null);
  const [formError, setFormError] = useState("");
  const query = useQuery({ queryKey: browserNetworkQueryKey(client.baseURL, target),
    queryFn: ({ signal }) => readBrowserNetwork(client, target, signal), retry: false, staleTime: 5_000 });
  const current = query.data;
  const mutation = useMutation({ retry: false,
    mutationFn: ({ mode, sites, revision }: { mode: BrowserNetworkAccess; sites: string[]; revision: number }) => saveBrowserNetwork(client, target, {
      version: "browser_network_access.v1", expected_revision: revision,
      browser_network_access: mode, browser_origins: sites,
      ...(target.kind === "runs" ? { remember_for_project: true } : {}),
    }, `v2-browser-network-${globalThis.crypto.randomUUID()}`),
    onSuccess: (result) => {
      queries.setQueryData(browserNetworkQueryKey(client.baseURL, target), result);
      if (result.project_preference) {
        queries.setQueryData<BrowserNetworkView>(browserNetworkQueryKey(client.baseURL,
          { kind: "workspaces", id: result.workspace_id }), {
          version: "browser_network_access.v1", ...result.project_preference,
        });
      }
      if (target.kind === "runs") void queries.invalidateQueries({ queryKey: agentBrowserQueryKey(client.baseURL, target.id) });
      setDraft(null);
      setFormError("");
    },
    onError: () => {
      void queries.invalidateQueries({ queryKey: browserNetworkQueryKey(client.baseURL, target) });
    },
  });
  const enabled = current !== undefined && current.browser_network_access !== "off";
  const loading = query.isPending;
  const failed = query.isError;
  const disabled = !client.hasControl || !current || mutation.isPending || failed;
  const scope = !client.hasControl ? t("当前连接仅可查看浏览器联网设置。", "Browser network settings are read-only on this connection.")
    : target.kind === "workspaces" ? null : current?.for_next_run
      ? t("下次执行生效，并记为项目偏好。", "Applies to the next run and is saved for this project.")
      : t("更改会保存为项目偏好。", "Changes are saved for this project.");
  const { restricted, origins, revision } = draft ?? { restricted: !!current?.browser_origins?.length,
    origins: current?.browser_origins?.join("\n") ?? "", revision: current?.revision ?? 0 };
  const save = () => {
    const sites = restricted ? [...new Set(origins.split(/[\n,]+/u).map((site) => site.trim()).filter(Boolean))] : [];
    if (restricted && sites.length === 0) {
      setFormError(t("请添加至少一个网站。", "Add at least one site.")); return;
    }
    setFormError(""); mutation.mutate({ mode: enabled ? restricted ? "restricted" : "internet" : "off", sites, revision });
  };
  return <div className="v2-browser-network-control" aria-busy={loading || mutation.isPending}>
    <div className="v2-setting-row">
      <div><strong>{t("允许联网", "Allow internet")}</strong>
        {scope && <span id={id + "-scope"}>{scope}</span>}</div>
      <div className="v2-setting-value">
        <button aria-checked={enabled} aria-label={t("允许联网", "Allow internet")} className="v2-cdp-switch"
          aria-describedby={scope ? id + "-scope" : undefined}
          disabled={disabled || !!draft} role="switch" type="button" onClick={() => {
            const sites = current?.browser_origins ?? [];
            setFormError(""); mutation.mutate({ mode: enabled ? "off" : sites.length ? "restricted" : "internet", sites, revision });
          }}><i aria-hidden="true" /></button>
      </div>
    </div>
    {loading && <p role="status">{t("正在读取浏览器设置…", "Loading browser settings…")}</p>}
    {failed && <p role="alert">{t("无法读取浏览器设置。", "Could not read browser settings.")} <button type="button"
      className="v2-settings-button" onClick={() => { void query.refetch(); }}>{t("重试", "Retry")}</button></p>}
    {current && <>
      <div className="v2-setting-row">
        <div><strong><label htmlFor={id}>{t("访问范围", "Allowed sites")}</label></strong></div>
        <div className="v2-setting-value">
          <select id={id} value={restricted ? "restricted" : "internet"} disabled={disabled}
            onChange={event => {
              setFormError("");
              setDraft({ restricted: event.target.value === "restricted", origins, revision });
            }}>
            <option value="internet">{t("所有网站", "All sites")}</option>
            <option value="restricted">{t("仅指定网站", "Specified sites only")}</option>
          </select>
        </div>
      </div>
      {restricted && <div className="v2-setting-row v2-browser-network-sites">
        <div><strong><label htmlFor={id + "-sites"}>{t("网站白名单", "Site allowlist")}</label></strong>
          <span>{t("每行一个网站，包含协议。", "One site per line, including the scheme.")}</span></div>
        <div className="v2-setting-value"><textarea value={origins} disabled={disabled} rows={3}
          id={id + "-sites"} placeholder="https://example.com" spellCheck={false} aria-invalid={!!formError}
          onChange={event => { setFormError(""); setDraft({ restricted, origins: event.target.value, revision }); }} /></div>
      </div>}
      {formError && <p role="alert">{formError}</p>}
      {draft && <div className="v2-settings-actions">
        <button type="button" className="v2-settings-button" disabled={mutation.isPending}
          onClick={() => { setDraft(null); setFormError(""); mutation.reset(); }}>{t("取消", "Cancel")}</button>
        <button type="button" className="v2-settings-button is-primary" disabled={disabled} onClick={save}>{t("保存", "Save")}</button>
      </div>}
    </>}
    {mutation.isError && <p role="alert">{mutation.error instanceof Error ? mutation.error.message
      : t("无法更新浏览器设置。", "Could not update browser settings.")}</p>}
  </div>;
}
