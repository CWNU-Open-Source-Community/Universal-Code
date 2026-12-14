import { useRef, useState, type ReactNode } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import type { APIClient } from "../api/client";
import type { ExtensionMCPServerView, ExtensionPluginInstallationView } from "../api/types";
import { isBuiltinComputerUseServer } from "../api/computer-use";
import { useLocale } from "../lib/locale";
import { capabilityLabel, extensionChange, InfoList } from "./extension-ui";
import { parseMCPConfigLines } from "../api/mcp-config";
import "./extension-onboarding.css";

function Failure({ error }: { error: unknown }) {
  const { t } = useLocale();
  return error ? <p className="inline-warning" role="alert">{error instanceof Error ? error.message : t("操作失败，请重试。", "Action failed. Try again.")}</p> : null;
}

export function MCPRegistrationForm({ client, enabled, workspaceID, runID, onAdded }: {
  client: APIClient; enabled: boolean; workspaceID: string; runID: string; onAdded?: (id: string) => void;
}) {
  const { t } = useLocale();
  const queryClient = useQueryClient();
  const [id, setID] = useState("");
  const [name, setName] = useState("");
  const [transport, setTransport] = useState("streamable_http");
  const [target, setTarget] = useState("");
  const [args, setArgs] = useState("");
  const [credential, setCredential] = useState("");
  const [cwd, setCwd] = useState("");
  const [environment, setEnvironment] = useState("");
  const [environmentCredentials, setEnvironmentCredentials] = useState("");
  const [headers, setHeaders] = useState("");
  const [scope, setScope] = useState("workspace");
  const [capabilities, setCapabilities] = useState<string[]>(["tools"]);
  const registration = useMutation({ mutationKey: extensionChange,
    mutationFn: () => client.registerMCPServer({ version: "extension-control.v1", descriptor: {
      protocol_version: "mcp-client.v3", id: id.trim(), name: name.trim() || id.trim(), transport,
      target: target.trim(), workspace_id: workspaceID, scope,
      ...(scope === "run" ? { run_id: runID } : {}),
      ...(transport === "stdio" && args ? { arguments: args.split(/\r?\n/u).filter(Boolean) } : {}),
      ...(transport === "stdio" && cwd.trim() ? { cwd: cwd.trim() } : {}),
      ...(transport === "stdio" && environment.trim() ? { env: parseMCPConfigLines(environment, "=", t("环境变量需每行填写唯一的 NAME=value。", "Use one unique NAME=value environment entry per line.")) } : {}),
      ...(transport === "stdio" && environmentCredentials.trim() ? { env_credential_refs: parseMCPConfigLines(environmentCredentials, "=", t("凭据引用需每行填写唯一的 NAME=凭据名称。", "Use one unique NAME=credential-name reference per line.")) } : {}),
      ...(transport !== "stdio" && headers.trim() ? { headers: parseMCPConfigLines(headers, ":", t("HTTP header 需每行填写唯一的 Name: value。", "Use one unique Name: value HTTP header per line.")) } : {}),
      ...(transport !== "stdio" && credential.trim() ? { credential_ref: credential.trim() } : {}),
      declared_capabilities: capabilities, call_timeout_ms: 30_000, max_result_bytes: 65_536,
    } }),
    onSuccess: async ({ server }) => {
      await queryClient.invalidateQueries({ queryKey: ["extensions"] });
      onAdded?.(server.id);
    },
  });
  const change = (update: () => void) => { update(); registration.reset(); };
  return <>
    <form className="extension-form" onSubmit={(event) => { event.preventDefault(); registration.mutate(); }}>
      <fieldset disabled={!enabled || !workspaceID || registration.isPending}>
        <div className="extension-pair">
          <label>{t("服务 ID", "Server ID")}<input required maxLength={256} value={id} onChange={(event) => change(() => setID(event.target.value))} /></label>
          <label>{t("显示名称", "Display name")}<input maxLength={256}
            placeholder={id.trim() || t("默认使用服务 ID", "Defaults to server ID")} value={name}
            onChange={(event) => change(() => setName(event.target.value))} /></label>
        </div>
        <div className="extension-pair">
          <label>{t("传输方式", "Transport")}<select value={transport} onChange={(event) => change(() => setTransport(event.target.value))}>
            <option value="streamable_http">Streamable HTTP</option><option value="stdio">{t("本地程序 (stdio)", "Local program (stdio)")}</option>
            <option value="sse">SSE</option><option value="websocket">WebSocket</option>
          </select></label>
          {runID && <label>{t("适用范围", "Scope")}<select value={scope} onChange={(event) => change(() => setScope(event.target.value))}>
            <option value="workspace">{t("工作区", "Workspace")}</option><option value="run">{t("仅本次执行", "This run only")}</option>
          </select></label>}
        </div>
        <label>{transport === "stdio" ? t("可执行文件绝对路径", "Absolute executable path") : transport === "websocket" ? t("服务器地址（WSS / 本机 WS）", "Server URL (WSS / local WS)") : t("服务器地址（HTTPS / 本机 HTTP）", "Server URL (HTTPS / local HTTP)")}
          <input required maxLength={4096} type={transport === "stdio" ? "text" : "url"} value={target}
            placeholder={transport === "stdio" ? "C:\\tools\\mcp-server.exe" : transport === "websocket" ? "wss://example.com/mcp" : "https://example.com/mcp"}
            onChange={(event) => change(() => setTarget(event.target.value))} /></label>
        <div className="extension-checks" role="group" aria-label={t("请求的权限", "Requested access")}>
          {["tools", "resources", "prompts"].map((capability) => <label key={capability}><input type="checkbox"
            checked={capabilities.includes(capability)} onChange={(event) => change(() => setCapabilities((current) =>
              event.target.checked ? [...current, capability] : current.filter((item) => item !== capability)))} />{capabilityLabel(capability, t)}</label>)}
        </div>
        {transport === "stdio" ? <><label>{t("程序参数（每行一项，可选）", "Arguments (one per line, optional)")}
          <textarea rows={3} maxLength={8192} value={args} onChange={(event) => change(() => setArgs(event.target.value))} /></label>
          <label>{t("工作目录（现存绝对路径，可选）", "Working directory (existing absolute path, optional)")}
            <input maxLength={4096} value={cwd} onChange={(event) => change(() => setCwd(event.target.value))} /></label>
          <label>{t("非敏感环境变量（每行 NAME=value）", "Non-sensitive environment (NAME=value per line)")}
            <textarea rows={3} maxLength={16384} value={environment} placeholder="NODE_ENV=production" onChange={(event) => change(() => setEnvironment(event.target.value))} /></label>
          <label>{t("环境凭据引用（每行 NAME=凭据名称）", "Environment credential references (NAME=credential-name per line)")}
            <textarea rows={3} maxLength={4096} value={environmentCredentials} placeholder="API_KEY=mcp-example" onChange={(event) => change(() => setEnvironmentCredentials(event.target.value))} /></label>
          <p>{t("程序仅继承必要的系统变量。请填写凭据名称，添加后再保存密钥。", "Only essential system variables are inherited. Use credential names here and save secrets after setup.")}</p>
          </> : <><label>{t("请求头（每行 Name: value）", "HTTP headers (Name: value per line)")}
            <textarea rows={2} maxLength={16384} value={headers} placeholder="X-Project: example" onChange={(event) => change(() => setHeaders(event.target.value))} /></label>
          <label>{t("凭据名称（可选）", "Credential name (optional)")}
            <input maxLength={64} value={credential} placeholder="mcp-example" onChange={(event) => change(() => setCredential(event.target.value))} /></label>
          <p>{t("请勿在请求头中填写密钥。需要认证时，为此服务指定专用凭据名称，添加后再授权。", "Keep secrets out of headers. For authentication, enter a unique credential name and authorize after setup.")}</p></>}
        <button className="v2-settings-button is-primary" disabled={!id.trim() || !target.trim() ||
          capabilities.length === 0 || registration.isSuccess} type="submit">
          {registration.isPending ? t("正在添加…", "Adding…") : t("添加服务", "Add server")}</button>
      </fieldset>
    </form>
    {registration.data && <p role="status">{t("服务已添加，等待审查。", "Server added for review.")}</p>}
    <Failure error={registration.error} />
  </>;
}

export function PluginImportForm({ client, enabled, sourceEnabled = false, onAdded }: {
  client: APIClient; enabled: boolean; sourceEnabled?: boolean; onAdded?: (id: string) => void;
}) {
  const { t } = useLocale();
  const queryClient = useQueryClient();
  const input = useRef<HTMLInputElement>(null);
  const [file, setFile] = useState<File | null>(null);
  const [source, setSource] = useState<"upload" | "https" | "git">("upload");
  const [url, setURL] = useState("");
  const [pin, setPin] = useState("");
  const [archivePath, setArchivePath] = useState("plugin.zip");
  const imported = useMutation({ mutationKey: extensionChange,
    mutationFn: async () => {
      if (source !== "upload" && !sourceEnabled) throw new Error(t("当前服务只支持本地文件。", "This service only supports local files."));
      if (source !== "upload") return client.importPluginPackage({ version: "extension-control.v1",
        ...(source === "https" ? { archive_sha256: pin.trim() } : {}),
        source: { kind: source, url: url.trim(), ...(source === "git" ? { commit: pin.trim(), archive_path: archivePath.trim() } : {}) },
      });
      if (!file || file.size === 0 || file.size > 4 * 1024 * 1024) throw new Error(t("请选择非空且不超过 4 MiB 的 ZIP 文件。", "Choose a nonempty ZIP file up to 4 MiB."));
      const buffer = await file.arrayBuffer();
      const digest = await crypto.subtle.digest("SHA-256", buffer);
      const archive_sha256 = Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
      let binary = "";
      const bytes = new Uint8Array(buffer);
      for (let offset = 0; offset < bytes.length; offset += 0x8000) binary += String.fromCharCode(...bytes.subarray(offset, offset + 0x8000));
      return client.importPluginPackage({ version: "extension-control.v1", archive_sha256, archive_base64: btoa(binary) });
    },
    onSuccess: async ({ installation }) => {
      await queryClient.invalidateQueries({ queryKey: ["extensions"] });
      onAdded?.(installation.id);
    },
  });
  const change = (update: () => void) => { update(); imported.reset(); };
  return <div className="extension-form">
    {sourceEnabled && <label>{t("导入来源", "Import source")}<select value={source} disabled={!enabled || imported.isPending}
      onChange={(event) => change(() => { setSource(event.target.value as "upload" | "https" | "git"); setPin(""); })}>
      <option value="upload">{t("本地 ZIP", "Local ZIP")}</option><option value="https">HTTPS</option><option value="git">Git</option>
    </select></label>}
    {source === "upload" && <p>{t("选择不超过 4 MiB 的插件 ZIP 文件。", "Choose a plugin ZIP file up to 4 MiB.")}</p>}
    {source === "upload" ? <><input hidden ref={input} type="file" accept="application/zip,.zip" aria-label={t("选择 ZIP 文件", "Choose ZIP file")}
      disabled={!enabled || imported.isPending} onChange={(event) => {
        const selected = event.target.files?.[0];
        if (selected) { setFile(selected); imported.reset(); }
        event.currentTarget.value = "";
      }} />
    <button className="v2-settings-button is-primary" disabled={!enabled || imported.isPending} onClick={() => input.current?.click()} type="button">
      {t("选择 ZIP 文件", "Choose ZIP file")}</button>
    {file && <div className="extension-stack">
      <p>{file.name} · {file.size} bytes</p>
      <button className="v2-settings-button is-primary" disabled={!enabled || imported.isPending || imported.isSuccess}
        onClick={() => imported.mutate()} type="button">{imported.isPending ? t("正在导入…", "Importing…") : t("导入", "Import")}</button>
    </div>}</> : <form className="extension-form" onSubmit={(event) => { event.preventDefault(); imported.mutate(); }}>
      <fieldset disabled={!enabled || !sourceEnabled || imported.isPending}>
        <label>{source === "git" ? t("Git 仓库 HTTPS 地址", "Git repository HTTPS URL") : t("ZIP 的 HTTPS 地址", "ZIP HTTPS URL")}
          <input required type="url" maxLength={4096} value={url} onChange={(event) => change(() => setURL(event.target.value))} /></label>
        <label>{source === "git" ? t("提交哈希（40 或 64 位）", "Full Git commit (40 or 64 characters)") : "SHA-256"}
          <input required value={pin} maxLength={64} pattern={source === "git" ? "(?:[a-f0-9]{40}|[a-f0-9]{64})" : "[a-f0-9]{64}"}
            onChange={(event) => change(() => setPin(event.target.value))} /></label>
        {source === "git" && <label>{t("仓库内 ZIP 路径", "ZIP path in repository")}
          <input required value={archivePath} maxLength={512} onChange={(event) => change(() => setArchivePath(event.target.value))} /></label>}
        <p>{t("下载时会访问该地址。请勿使用带账号、密码、查询参数或重定向的链接。", "Downloading contacts this address. Use a URL without credentials, query parameters or redirects.")}</p>
        <button className="v2-settings-button is-primary" disabled={!url.trim() || !pin.trim() || imported.isSuccess} type="submit">
          {imported.isPending ? t("正在获取…", "Fetching…") : t("下载并导入", "Download and import")}</button>
      </fieldset>
    </form>}
    {imported.data && <p role="status">{t("插件已导入，等待审查。", "Plugin imported for review.")}</p>}
    <Failure error={imported.error} />
  </div>;
}

export function MCPReviewControls({ client, server, taskButton, busy }: {
  client: APIClient; server: ExtensionMCPServerView; taskButton?: ReactNode; busy?: boolean;
}) {
  const { t } = useLocale();
  const queryClient = useQueryClient();
  const [confirmed, setConfirmed] = useState(false);
  const builtin = isBuiltinComputerUseServer(server);
  const action = server.state === "capabilities_pending" ? "enable_capabilities" : "approve_discovery";
  const reviewable = ["staged", "disabled", "quarantined", "capabilities_pending"].includes(server.state);
  const review = useMutation({ mutationKey: extensionChange, mutationFn: () => client.reviewMCPServer(server.id, {
    version: "extension-control.v1", action, expected_descriptor_fingerprint: server.descriptor_fingerprint,
    ...(action === "enable_capabilities" ? { expected_capability_fingerprint: server.capabilities.fingerprint } : {}),
  }), onSuccess: () => queryClient.invalidateQueries({ queryKey: ["extensions"] }) });
  const tool = server.capabilities.tools[0];
  const draft = t(`请按当前任务的权限和审批要求，调用 MCP 服务 ${server.id} 的 ${tool} 工具并报告结果。`,
    `Call ${tool} on MCP server ${server.id} with this task's permissions and approvals. Report the result.`);
  const published = server.capabilities;
  const noTools = !published.tools.length && !published.resources.length && !published.prompts.length && !published.resource_templates?.length;
  return <div className="extension-form">
    {builtin && <p>{t("Windows 应用操作遵循当前任务的权限和审批要求。", "Windows app control uses this task’s permissions and approvals.")}</p>}
    {!client.hasExtensionControl && <p role="status">{t("当前连接仅可查看服务。", "This connection has read-only access.")}</p>}
    {server.state === "revoked" && <p>{t("重新添加并审查服务后才能连接。", "Add and review the server again to reconnect.")}</p>}
    {server.state === "enabled" && noTools && <p>{t("未找到工具、资源或提示词。请重新获取能力。", "No tools, resources or prompts found. Rediscover capabilities.")}</p>}
    {!noTools && <InfoList items={[
      [t("工具", "Tools"), published.tools.join(", ")],
      [t("资源", "Resources"), published.resources.join(", ")],
      [t("资源模板", "Resource templates"), published.resource_templates?.join(", ")],
      [t("提示词", "Prompts"), !published.prompt_details?.length && published.prompts.join(", ")],
    ]} />}
    {published.prompt_details?.map((prompt) => <section key={prompt.name}>
      <h3>{t("提示词", "Prompt")} {prompt.name}</h3>
      {prompt.arguments.length === 0 ? <p>{t("无需参数", "No arguments")}</p> : <ul className="extension-list">{prompt.arguments.map((argument) =>
        <li key={argument.name}><code>{argument.name}</code> · {argument.required ? t("必填", "Required") : t("可选", "Optional")}
          {argument.description ? " · " + argument.description : ""}</li>)}</ul>}
    </section>)}
    {reviewable && client.hasExtensionControl && <>
      <label><input checked={confirmed} disabled={review.isPending || busy} onChange={(event) => setConfirmed(event.target.checked)} type="checkbox" />
        {action === "enable_capabilities" ? t("我已核对能力指纹和完整列表，允许启用这些能力。", "I verified the fingerprint and full list and approve these capabilities.") : t("我已核对配置，允许连接服务并获取能力列表。", "I verified the configuration and allow a connection to discover capabilities.")}</label>
      <button className="v2-settings-button is-primary" disabled={!confirmed || review.isPending || busy}
        onClick={() => review.mutate()} type="button">{action === "enable_capabilities" ? t("启用服务", "Enable server") : t("批准连接", "Approve connection")}</button>
    </>}
    {server.state === "enabled" && tool && <div className="extension-section">
      <label>{t("调用示例", "Example request")}<textarea readOnly rows={3} value={draft} onFocus={(event) => event.currentTarget.select()} /></label>
      {taskButton}
    </div>}
    <Failure error={review.error} />
  </div>;
}

export function PluginReviewControls({ client, installation, busy }: {
  client: APIClient; installation: ExtensionPluginInstallationView; busy?: boolean;
}) {
  const { t } = useLocale();
  const queryClient = useQueryClient();
  const [confirmed, setConfirmed] = useState(false);
  const [capabilities, setCapabilities] = useState<string[]>([]);
  const approve = ["staged", "quarantined"].includes(installation.state);
  const enable = ["approved", "disabled"].includes(installation.state);
  const review = useMutation({ mutationKey: extensionChange, mutationFn: () => client.reviewPluginInstallation(installation.id, {
    version: "extension-control.v1", action: approve ? "approve" : "enable",
    expected_package_fingerprint: installation.package_fingerprint, expected_generation: installation.generation,
    confirm_untrusted: confirmed, ...(approve ? {} : { capabilities }),
  }), onSuccess: () => queryClient.invalidateQueries({ queryKey: ["extensions"] }) });
  return <div className="extension-form">
    {!client.hasExtensionControl && <p role="status">{t("当前连接仅可查看。", "This connection is read-only.")}</p>}
    {installation.state === "enabled" && installation.enabled_capabilities.some((value) => value === "mcp_servers" || value === "mcp") &&
      <p>{t("请在 MCP 服务中审查并启用工具。", "Review and enable tools under MCP servers.")}</p>}
    {!enable && installation.state !== "enabled" && <InfoList items={[
      [t("请求的权限", "Requested access"), installation.manifest.capabilities.map((name) => capabilityLabel(name, t)).join(", ")],
    ]} />}
    {enable && <fieldset disabled={!client.hasExtensionControl || review.isPending || busy}>
      <legend>{t("启用哪些功能", "Capabilities to enable")}</legend>
      <div className="extension-checks">
        {installation.manifest.capabilities.map((capability) => <label key={capability}><input type="checkbox"
          checked={capabilities.includes(capability)} onChange={(event) => {
            setConfirmed(false);
            setCapabilities((current) => event.target.checked ? [...current, capability] : current.filter((item) => item !== capability));
          }} />{capabilityLabel(capability, t)}</label>)}
      </div>
    </fieldset>}
    {client.hasExtensionControl && (approve || enable) && <>
      <label><input type="checkbox" checked={confirmed} disabled={review.isPending || busy} onChange={(event) => setConfirmed(event.target.checked)} />
        {approve ? t("我已核对来源和包指纹，确认审查此未受信任的包。", "I verified the source and fingerprint and approve this untrusted package.")
          : t("我已核对包指纹，允许此未受信任的包使用所选功能。", "I verified the fingerprint and allow this untrusted package to use the selected capabilities.")}</label>
      <button className="v2-settings-button is-primary" disabled={!confirmed || review.isPending || busy || (enable && capabilities.length === 0)}
        onClick={() => review.mutate()} type="button">{approve ? t("通过审查", "Approve package") : t("启用所选功能", "Enable selected capabilities")}</button>
    </>}
    <Failure error={review.error} />
  </div>;
}
