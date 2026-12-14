import { useState, type ReactNode } from "react";
import { useIsMutating, useMutation, useQueryClient } from "@tanstack/react-query";
import type { APIClient } from "../api/client";
import type { ExtensionMCPServerView, ExtensionPluginInstallationView } from "../api/types";
import { isBuiltinComputerUseServer } from "../api/computer-use";
import { useLocale } from "../lib/locale";
import { SettingsTabs } from "../v2/components/settings-ui";
import { capabilityLabel, extensionChange, ExtensionRow, InfoList, stateLabel } from "./extension-ui";
import { MCPReviewControls, PluginReviewControls } from "./extension-onboarding";
import { MCPCredentialControls } from "./mcp-credential-controls";
import { MCPEnvironmentCredentialControls } from "./mcp-environment-credentials";
import { PluginLifecycleControls } from "./plugin-lifecycle";

export function MCPManager({ client, server, workspace, credentialCapability, taskButton }: {
  client: APIClient; server: ExtensionMCPServerView; workspace: string; credentialCapability?: boolean;
  taskButton?: ReactNode;
}) {
  const { t } = useLocale();
  const [tab, setTab] = useState("service");
  const queryClient = useQueryClient();
  const busy = useIsMutating({ mutationKey: extensionChange }) > 0;
  const builtin = isBuiltinComputerUseServer(server);
  const isLocal = server.transport === "stdio";
  const hasCredentials = !builtin && !server.native_source && (isLocal ?
    Object.keys(server.env_credential_refs ?? {}).length > 0 : Boolean(server.credential_ref));
  const refreshable = ["discovery_approved", "capabilities_pending", "enabled", "quarantined"].includes(server.state);
  const disableable = !["disabled", "revoked"].includes(server.state);
  const action = useMutation({ mutationKey: extensionChange, mutationFn: (kind: "refresh" | "disable") =>
    kind === "refresh" ? client.refreshMCPServer(server.id) : client.reviewMCPServer(server.id, {
      version: "extension-control.v1", action: "disable", expected_descriptor_fingerprint: server.descriptor_fingerprint,
    }),
    onSettled: () => queryClient.invalidateQueries({ queryKey: ["extensions"] }),
  });
  const target = builtin ? t("内置 Windows 应用控制", "Built-in Windows app control") :
    server.native_source ? server.native_source.component_id : server.target;
  const enabled = server.state === "enabled";
  const configuration = <InfoList items={[
    [t("服务 ID", "Server ID"), server.id],
    [t("任务执行 ID", "Run ID"), server.run_id],
    [t("传输方式", "Transport"), !builtin && server.transport],
    [server.native_source ? t("插件组件", "Plugin component") : isLocal ? t("程序", "Program") : t("地址", "Address"), target],
    [t("来源", "Source"), builtin ? t("由 Universal-Code 自动注册", "Registered by Universal-Code") : server.source.uri],
    [t("版本", "Version"), server.source.version],
    [t("凭据名称", "Credential name"), server.credential_ref],
    [t("工作目录", "Working directory"), server.cwd],
    [t("环境变量", "Environment"), Object.entries(server.env ?? {}).map(([name, value]) => name + "=" + value).join(", ")],
    [t("环境凭据", "Environment credentials"), Object.entries(server.env_credential_refs ?? {}).map(([name, value]) => name + "=" + value).join(", ")],
    [t("请求头", "Headers"), Object.entries(server.headers ?? {}).map(([name, value]) => name + ": " + value).join(", ")],
    [t("请求的权限", "Requested access"), server.declared_capabilities.map((value) => capabilityLabel(value, t)).join(", ")],
    [t("配置指纹", "Configuration fingerprint"), <code>{server.descriptor_fingerprint}</code>],
    [t("能力指纹", "Capability fingerprint"), server.capabilities.fingerprint && <code>{server.capabilities.fingerprint}</code>],
  ]} />;
  const details = <div className="extension-stack">
    <InfoList items={[
      [t("状态", "Status"), stateLabel(server.state, t)],
      [t("连接", "Connection"), server.health !== "unknown" && stateLabel(server.health, t)],
      [t("工作区", "Workspace"), workspace],
    ]} />
    {!enabled && configuration}
    {server.health_message && <p role="alert">{server.health_message}</p>}
    <MCPReviewControls client={client} key={[server.state, server.descriptor_fingerprint, server.capabilities.fingerprint].join("/")}
      taskButton={taskButton} server={server} busy={busy} />
    {client.hasExtensionControl && (refreshable || disableable) && <div className="extension-inline-actions">
      {refreshable && <button className={server.state === "discovery_approved" ? "v2-settings-button is-primary" : "v2-settings-button"}
        disabled={busy} onClick={() => action.mutate("refresh")} type="button">
        {server.state === "discovery_approved" ? t("获取服务能力", "Discover capabilities") : t("重新获取能力", "Rediscover capabilities")}
      </button>}
      {disableable && <button className="v2-settings-button is-danger" disabled={busy}
        onClick={() => action.mutate("disable")} type="button">{t("停用服务", "Disable server")}</button>}
    </div>}
    {action.error && <p role="alert">{action.error.message}</p>}
  </div>;
  if (!hasCredentials && !enabled) return details;
  return <SettingsTabs label={t("MCP 设置", "MCP settings")} value={tab} onChange={setTab} items={[
    { id: "service", label: t("服务", "Server"), content: details },
    ...(enabled ? [{ id: "configuration", label: t("配置", "Setup"), content: configuration }] : []),
    ...(hasCredentials ? [{ id: "credentials", label: isLocal ? t("环境凭据", "Environment credentials") : t("令牌", "Token"),
      content: isLocal ? <MCPEnvironmentCredentialControls client={client} server={server} capability={credentialCapability} />
        : <MCPCredentialControls client={client} server={server} capability={credentialCapability} /> }] : []),
    ...(hasCredentials && !isLocal && server.transport !== "websocket" && credentialCapability ? [{
      id: "oauth", label: t("浏览器授权", "OAuth login"), content:
        <MCPCredentialControls client={client} server={server} capability={credentialCapability} oauth />,
    }] : []),
  ]} />;
}

export function PluginRow({ client, installation, lifecycle, onOpen }: {
  client: APIClient; installation: ExtensionPluginInstallationView; lifecycle?: boolean; onOpen: () => void;
}) {
  const { t } = useLocale();
  return <ExtensionRow name={installation.manifest.name} state={installation.state}
    description={[installation.manifest.publisher, installation.manifest.version && "v" + installation.manifest.version,
      installation.snapshot?.surface, installation.manifest.description].filter(Boolean).join(" · ")}
    action={client.hasExtensionControl && installation.state === "staged" ? t("审查", "Review") : undefined} onOpen={onOpen}>
    {lifecycle && <PluginLifecycleControls client={client} installationID={installation.id} />}
  </ExtensionRow>;
}

export function PluginManager({ client, installation }: { client: APIClient; installation: ExtensionPluginInstallationView }) {
  const { t } = useLocale();
  const queryClient = useQueryClient();
  const busy = useIsMutating({ mutationKey: extensionChange }) > 0;
  const disable = useMutation({ mutationKey: extensionChange,
    mutationFn: () => client.reviewPluginInstallation(installation.id, {
      version: "extension-control.v1", action: "disable", expected_package_fingerprint: installation.package_fingerprint,
      expected_generation: installation.generation, confirm_untrusted: false,
    }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["extensions"] }),
  });
  return <>
    <InfoList items={[
      [t("状态", "Status"), stateLabel(installation.state, t)],
      [t("版本", "Version"), installation.manifest.version],
      [t("发布者", "Publisher"), installation.manifest.publisher],
      [t("签名", "Signature"), installation.signature_valid ? t("有效", "Valid") : installation.signature_present ?
        t("无效", "Invalid") : t("未签名", "Unsigned")],
      [t("来源", "Source"), installation.source.uri || installation.source.kind],
      [t("包指纹", "Package fingerprint"), <code>{installation.package_fingerprint}</code>],
      [t("已启用", "Enabled"), installation.enabled_capabilities.map((name) => capabilityLabel(name, t)).join(", ")],
    ]} />
    <PluginReviewControls client={client} installation={installation} busy={busy}
      key={[installation.state, installation.generation, installation.package_fingerprint].join("/")} />
    {client.hasExtensionControl && !["disabled", "rolled_back", "revoked"].includes(installation.state) &&
      <button className="v2-settings-button is-danger" disabled={busy} type="button" onClick={() => disable.mutate()}>
        {t("停用", "Disable")}
      </button>}
    {disable.error && <p role="alert">{disable.error.message}</p>}
  </>;
}
