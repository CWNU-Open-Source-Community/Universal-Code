import { useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { APIClient } from "../api/client";
import type { MCPCredentialBindingView } from "../api/types";
import { extensionChange } from "./extension-ui";
import { useLocale } from "../lib/locale";

export function MCPOAuthControls({ client, binding, queryKey }: { client: APIClient; binding: MCPCredentialBindingView; queryKey: readonly unknown[] }) {
  const { t, locale } = useLocale();
  const queries = useQueryClient();
  const [issuer, setIssuer] = useState("");
  const [clientID, setClientID] = useState("");
  const [clientIDMode, setClientIDMode] = useState<"auto" | "dynamic" | "pre_registered" | "metadata_url">("auto");
  const clientSecretInput = useRef<HTMLInputElement>(null);
  const [hasClientSecret, setHasClientSecret] = useState(false);
  const [callbackPort, setCallbackPort] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const status = useQuery({ queryKey,
    queryFn: ({ signal }) => client.mcpCredentialStatus(binding, signal), retry: false,
    refetchInterval: (query) => query.state.data?.oauth?.state === "authorizing" ? 1500 : false });
  const action = useMutation({ mutationKey: extensionChange, mutationFn: (action: "oauth-discover" | "oauth-start" | "oauth-cancel") => {
    if (!status.data || !confirmed) throw new Error(t("请确认授权操作。", "Confirm the authorization action."));
    // Keep plaintext request-local; mutation variables retain only the action.
    const secret = action === "oauth-start" ? clientSecretInput.current?.value ?? "" : "";
    if (action === "oauth-start") {
      if (clientSecretInput.current) clientSecretInput.current.value = "";
      setHasClientSecret(false);
    }
    return client.changeMCPOAuth({ version: "mcp-credential.v1", binding, action, confirm: true,
      expected_reference_fingerprint: status.data.reference_fingerprint,
      ...(action === "oauth-start" ? { oauth_issuer: issuer, ...(clientIDMode !== "dynamic" && clientID ? { oauth_client_id: clientID } : {}), oauth_client_id_mode: clientIDMode, oauth_callback_port: Number(callbackPort), ...((clientIDMode === "auto" || clientIDMode === "pre_registered") && secret ? { oauth_client_secret: secret } : {}) } : action === "oauth-cancel" ? { oauth_flow_id: status.data.oauth?.flow_id } : {}) });
  }, retry: false, onSuccess: (data) => {
    if (data.oauth?.issuers?.length === 1) setIssuer(data.oauth.issuers[0]!);
    if (data.oauth?.state !== "discovered") {
      const safe = { ...data, oauth: data.oauth ? { ...data.oauth, authorization_url: undefined } : undefined };
      queries.setQueryData(queryKey, safe);
      void status.refetch();
    }
  }, onError: () => { void status.refetch(); } });
  const oauth = action.data?.oauth?.state === "discovered" ? action.data.oauth : status.data?.oauth;
  const authorizationURL = oauth?.state === "authorizing" && oauth.flow_id === action.data?.oauth?.flow_id ? action.data?.oauth?.authorization_url : undefined;
  const pending = oauth?.state === "authorizing" || action.isPending;
  const enabled = client.hasExtensionControl && status.data?.store_available && !status.error &&
    !status.data.endpoint_conflict && status.data.registration_count === 1;
  const states: Record<string, string> = {
    discovered: t("已找到授权方", "Issuer found"), starting: t("准备授权", "Starting"),
    authorizing: t("等待浏览器授权", "Waiting for browser authorization"), authorized: t("已授权", "Authorized"),
    denied: t("已拒绝", "Denied"), cancelled: t("已取消", "Cancelled"), failed: t("授权失败", "Failed"),
    expired: t("授权已过期", "Expired"), refresh_required: t("需要刷新授权", "Refresh required"),
    reauthorization_required: t("请重新授权", "Reauthorization required"), binding_changed: t("服务配置已变更", "Server settings changed"),
  };
  return <div className="extension-stack">
    <p role="status">{oauth ? states[oauth.state] : status.isPending ? t("正在读取授权状态…", "Loading authorization…") : t("尚未授权", "Not authorized")}</p>
    {oauth?.expires_at && <p>{t("过期时间", "Expires")} {new Date(oauth.expires_at).toLocaleString(locale)}</p>}
    <p>{t("请在服务所在电脑上打开浏览器。令牌和客户端密钥会在本机加密保存，加密密钥由系统凭据库保护。",
      "Use a browser on the service computer. Tokens and client secrets are encrypted locally with a key protected by the system credential store.")}</p>
    {!enabled && !status.isPending && !status.error && <p>{!client.hasExtensionControl ? t("当前连接仅可查看。", "This connection is read-only.") :
      !status.data?.store_available ? t("系统凭据库不可用。", "The system credential store is unavailable.") :
      t("浏览器授权需要专用凭据名称。", "Browser authorization requires a unique credential name.")}</p>}
    <div className="extension-form"><fieldset disabled={!enabled || action.isPending}>
      <div className="extension-checks"><label><input type="checkbox" checked={confirmed} onChange={(event) => setConfirmed(event.target.checked)} />{t("允许连接此服务查找授权方，并用专用凭据名称保存令牌。", "Allow contacting this server to find issuers and storing tokens under this dedicated credential name.")}</label></div>
      <button type="button" className="v2-settings-button" disabled={!confirmed || pending} onClick={() => action.mutate("oauth-discover")}>{t("查找授权方", "Discover OAuth issuers")}</button>
      <label>{t("信任的授权方", "Confirm trusted issuer")}
        <input value={issuer} onChange={(event) => setIssuer(event.target.value)} type="url" placeholder="https://issuer.example" disabled={pending} />
      </label>
      {oauth?.issuers?.map((value) => <button className="v2-settings-button" type="button" key={value} onClick={() => setIssuer(value)}>{value}</button>)}
      <label>{t("客户端 ID 类型", "Client ID type")}<select value={clientIDMode} disabled={pending} onChange={(event) => { setClientIDMode(event.target.value as "auto" | "dynamic" | "pre_registered" | "metadata_url"); if (clientSecretInput.current) clientSecretInput.current.value = ""; setHasClientSecret(false); }}>
        <option value="auto">{t("自动注册", "Automatic registration")}</option>
        <option value="dynamic">{t("动态客户端注册", "Dynamic client registration")}</option>
        <option value="pre_registered">{t("预注册客户端", "Pre-registered client")}</option>
        <option value="metadata_url">{t("客户端元数据 URL", "Client metadata URL")}</option>
      </select></label>
      {clientIDMode === "metadata_url" && <p>{t("请填写已托管的 HTTPS 客户端元数据文档 URL；授权方须支持此方式。", "Enter an already hosted HTTPS client metadata document URL; the issuer must advertise support.")}</p>}
      {clientIDMode !== "dynamic" && <label>{clientIDMode === "metadata_url" ? t("客户端元数据 URL", "Client metadata URL") : t("客户端 ID", "Client ID")}<input value={clientID} onChange={(event) => setClientID(event.target.value)} maxLength={256} autoComplete="off" disabled={pending} /></label>}
      {(clientIDMode === "auto" || clientIDMode === "pre_registered") && <label>{t("客户端密钥（可选）", "Client secret (optional)")}<input type="password" ref={clientSecretInput} onChange={(event) => setHasClientSecret(event.target.value.length > 0)} maxLength={1024} autoComplete="new-password" disabled={pending} /></label>}
      <label>{t("回调端口（空白表示自动）", "Callback port (blank for automatic)")}<input type="number" min={1} max={65535} step={1} value={callbackPort} onChange={(event) => setCallbackPort(event.target.value)} disabled={pending} /></label>
      {clientIDMode === "auto" && <p>{t("自动模式会使用填写的客户端 ID。留空时会动态注册。", "Automatic mode uses the supplied client ID or registers a client when left blank.")}</p>}
      <p>{t("回调地址", "Callback URL")}: <code>http://127.0.0.1:{callbackPort || "<dynamic-port>"}/oauth/callback</code></p>
      <div className="extension-inline-actions">
        <button className="v2-settings-button" type="button" disabled={!confirmed || !issuer || ((clientIDMode === "pre_registered" || clientIDMode === "metadata_url") && !clientID) || (hasClientSecret && !clientID) || (callbackPort !== "" && (!Number.isInteger(Number(callbackPort)) || Number(callbackPort) < 1 || Number(callbackPort) > 65535)) || pending} onClick={() => action.mutate("oauth-start")}>{t("开始授权", "Start authorization")}</button>
        <button className="v2-settings-button" type="button" disabled={!confirmed || oauth?.state !== "authorizing"} onClick={() => action.mutate("oauth-cancel")}>{t("取消授权", "Cancel authorization")}</button>
      </div>
    </fieldset></div>
    {authorizationURL && <a className="v2-settings-button" href={authorizationURL} target="_blank" rel="noreferrer">{t("打开授权页面", "Open authorization page")}</a>}
    <button className="v2-settings-button" type="button" disabled={status.isFetching || action.isPending} onClick={() => { action.reset(); void status.refetch(); }}>{t("刷新授权状态", "Refresh authorization state")}</button>
    <p>{t("授权后还需审查服务能力。可在“令牌”中删除本地令牌，远端授权需在服务方账户中撤销。", "Review server capabilities after authorization. Remove local access under Token and revoke remote access in your provider account.")}</p>
    {(status.error || action.error) && <p role="alert" className="inline-warning">{t("OAuth 操作未完成，请刷新状态并核对授权方和客户端配置。", "OAuth did not complete. Refresh status and check the issuer and client configuration.")}</p>}
  </div>;
}
