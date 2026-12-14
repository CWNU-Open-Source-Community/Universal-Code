import { useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { APIClient } from "../api/client";
import type { ExtensionMCPServerView, MCPCredentialBindingView } from "../api/types";
import { validMCPBearerSecret } from "../api/mcp-credentials";
import { MCPOAuthControls } from "./mcp-oauth-controls";
import { extensionChange } from "./extension-ui";
import { useLocale } from "../lib/locale";

const clients = new WeakMap<APIClient, number>();
let nextClient = 0;
function clientIdentity(client: APIClient) {
  let identity = clients.get(client);
  if (identity === undefined) { identity = ++nextClient; clients.set(client, identity); }
  return identity;
}

// Changing connection, descriptor or scope remounts all transient input and
// mutations. An old completion can only update its own metadata query key.
export function MCPCredentialControls({ client, server, capability, oauth = false }: {
  client: APIClient; server: ExtensionMCPServerView; capability?: boolean; oauth?: boolean;
}) {
  const { t } = useLocale();
  if (server.native_source || server.transport === "stdio" || !server.credential_ref) return null;
  if (!capability) return <p role="status">{t("当前服务不支持保存本地令牌。", "This service cannot store local tokens.")}</p>;
  if (oauth && server.transport !== "websocket") {
    const binding = credentialBinding(server);
    return <MCPOAuthControls client={client} key={JSON.stringify([clientIdentity(client), binding])} binding={binding}
      queryKey={["mcp-credential", clientIdentity(client), server.id, server.descriptor_fingerprint]} />;
  }
  return <BoundMCPCredentialControls key={`${clientIdentity(client)}/${server.id}/${server.descriptor_fingerprint}/${server.workspace_id}/${server.run_id ?? ""}/${server.target}/${server.credential_ref}`}
    client={client} server={server} />;
}

function credentialBinding(server: ExtensionMCPServerView): MCPCredentialBindingView {
  return { server_id: server.id, workspace_id: server.workspace_id,
    ...(server.run_id ? { run_id: server.run_id } : {}), target: server.target, credential_ref: server.credential_ref!,
    expected_descriptor_fingerprint: server.descriptor_fingerprint };
}

function BoundMCPCredentialControls({ client, server }: { client: APIClient; server: ExtensionMCPServerView }) {
  const { t } = useLocale();
  const queryClient = useQueryClient();
  const input = useRef<HTMLInputElement>(null);
  const [secretValid, setSecretValid] = useState(false);
  const [confirmed, setConfirmed] = useState("");
  const binding = credentialBinding(server);
  const queryKey = ["mcp-credential", clientIdentity(client), server.id, server.descriptor_fingerprint];
  const status = useQuery({ queryKey, queryFn: ({ signal }) => client.mcpCredentialStatus(binding, signal), retry: false });
  const change = useMutation({ mutationKey: extensionChange, mutationFn: (action: "set" | "delete") => {
    if (!status.data || confirmed !== status.data.reference_fingerprint) throw new Error(t("请刷新凭据状态并明确确认。", "Refresh credential presence and confirm the action."));
    const secret = action === "set" ? input.current?.value ?? "" : "";
    if (input.current) input.current.value = "";
    setSecretValid(false);
    setConfirmed("");
    // Mutation variables retain only the action. Plaintext is request-local,
    // never React state, query data, browser storage, drafts or error messages.
    return client.changeMCPCredential({ version: "mcp-credential.v1", binding, action, confirm: true,
      expected_reference_fingerprint: status.data.reference_fingerprint, ...(action === "set" ? { secret } : {}) });
  }, retry: false, onSuccess: (data) => queryClient.setQueryData(queryKey, data),
    onError: () => { void queryClient.invalidateQueries({ queryKey }); } });
  const canChange = client.hasExtensionControl && !!status.data?.store_available && !status.data.endpoint_conflict &&
    !status.isFetching && !change.isPending && !status.error;
  const error = status.error || change.error;
  const nextStep = ["staged", "disabled", "quarantined"].includes(server.state)
    ? t("请在“服务”中核对配置并批准连接。", "Review the configuration and approve the connection under Server.")
    : server.state === "discovery_approved" ? t("请在“服务”中获取能力列表。", "Discover capabilities under Server.")
    : server.state === "capabilities_pending" ? t("请在“服务”中核对最新能力指纹，再启用服务。", "Verify the latest capability fingerprint under Server before enabling.")
    : server.state === "enabled" ? t("重新获取服务能力可检查认证状态。", "Rediscover capabilities to check authentication.")
    : server.state === "revoked" ? t("服务已撤销，重新添加后才能连接。", "This server was revoked. Add it again to reconnect.") : "";
  return <div className="extension-stack">
    <p>{server.credential_ref} · {server.target}</p>
    <p role="status">{status.isPending ? t("正在读取凭据状态…", "Reading credential presence…") : status.error || !status.data ?
      t("凭据状态未知，请刷新。", "Credential status unknown. Refresh to retry.") : !status.data.store_available ?
      t("系统凭据库不可用，无法读取或保存令牌。", "The system credential store is unavailable; token presence and storage are unavailable.") :
      status.data.configured ? t("本地令牌已保存", "Local token stored") : t("本地尚未保存令牌", "No local token stored")}</p>
    {status.data?.configured && nextStep && <p>{nextStep}</p>}
    {status.data && status.data.registration_count > 1 && <p className="inline-warning">{t(
      `共有 ${status.data.registration_count} 个 MCP 服务使用此凭据，更改会影响所有服务。`,
      `${status.data.registration_count} MCP servers share this credential. Changes affect all of them.`)}</p>}
    {status.data?.endpoint_conflict && <p className="inline-warning">{t(
      "多个地址共用同一凭据名称，请为每个服务使用独立名称。",
      "Several endpoints share this credential name. Use a unique name per server.")}</p>}
    {!client.hasExtensionControl && <p>{t("当前连接仅可查看凭据状态。", "This connection can only read credential status.")}</p>}
    <button className="v2-settings-button" type="button" disabled={status.isFetching || change.isPending} onClick={() => {
      setConfirmed(""); change.reset(); void status.refetch();
    }}>{t("刷新凭据状态", "Refresh credential presence")}</button>
    <fieldset disabled={!canChange} className="extension-form">
      <label>{t("Bearer 令牌（8–2560 字节，无空白）", "Bearer token (8–2560 bytes, no whitespace)")}
        <input ref={input} type="password" autoComplete="off" maxLength={2560} spellCheck={false} onChange={(event) => {
          setSecretValid(validMCPBearerSecret(event.currentTarget.value)); change.reset();
        }} /></label>
      <label><input type="checkbox" checked={!!status.data && confirmed === status.data.reference_fingerprint}
        onChange={(event) => setConfirmed(event.target.checked ? status.data!.reference_fingerprint : "")} />{t(
        "我确认更改此系统凭据，所有使用它的服务都会受影响。",
        "I confirm changing this system credential for all services using it.")}</label>
      <div className="extension-inline-actions">
        <button className="v2-settings-button" type="button" disabled={!status.data || confirmed !== status.data.reference_fingerprint || !secretValid} onClick={() => change.mutate("set")}>
          {status.data?.configured ? t("更新本地令牌", "Update local token") : t("保存本地令牌", "Save local token")}</button>
        <button className="v2-settings-button is-danger" type="button" disabled={!status.data || confirmed !== status.data.reference_fingerprint || !status.data.configured} onClick={() => change.mutate("delete")}>
          {t("删除本地令牌", "Remove local token")}</button>
      </div>
    </fieldset>
    <p>{t("令牌保存在系统凭据库。删除本地令牌后，仍需在服务方账户中撤销远端令牌。",
      "Tokens are stored in the system credential store. Revoke remote tokens separately in your provider account.")}</p>
    {change.isSuccess && <p role="status">{change.data.configured ? t("令牌已保存。", "Token saved.") :
      t("本地令牌已删除。", "Local token removed.")}</p>}
    {error && <p className="inline-warning" role="alert">{error instanceof Error ? error.message : t("凭据操作失败，请刷新状态。", "Credential action failed; refresh presence.")}</p>}
  </div>;
}
