import { useState } from "react";
import { useIsMutating, useMutation, useQueryClient } from "@tanstack/react-query";
import type { APIClient } from "../api/client";
import type { CodeIntelConfigurationView, CodeIntelInventoryView, CodeIntelQualificationView, CodeIntelServerView } from "../api/types";
import { formatWorkspacePathLabel } from "../lib/format";
import { useLocale } from "../lib/locale";
import { extensionChange, InfoList, stateLabel } from "./extension-ui";
import { SettingsTabs } from "../v2/components/settings-ui";

export function LSPConfigurationForm({ client, enabled, workspaceID, onAdded }: {
  client: APIClient; enabled: boolean; workspaceID: string; onAdded: (id: string) => void;
}) {
  const { t } = useLocale();
  const queryClient = useQueryClient();
  const [id, setID] = useState("");
  const [name, setName] = useState("");
  const [executable, setExecutable] = useState("");
  const [sha, setSHA] = useState("");
  const [language, setLanguage] = useState("");
  const [extensions, setExtensions] = useState("");
  const [args, setArgs] = useState("");
  const stage = useMutation({ mutationKey: extensionChange, mutationFn: () => client.stageCodeIntelConfiguration({
    version: "code-intel-configuration.v1", server_id: id.trim(), name: name.trim() || id.trim(), workspace_id: workspaceID,
    executable: executable.trim(), executable_sha256: sha.trim().toLowerCase(),
    languages: [{ id: language.trim(), extensions: extensions.split(",").map((item) => item.trim()).filter(Boolean) }],
    arguments: args.split(/\r?\n/u).filter(Boolean), request_timeout_ms: 30_000,
  }), onSuccess: async (configuration) => {
    await queryClient.invalidateQueries({ queryKey: ["code-intel"] });
    onAdded(languageKey(configuration));
  } });
  const change = (update: () => void) => { update(); stage.reset(); };
  return <>
    <form className="extension-form" onSubmit={(event) => { event.preventDefault(); stage.mutate(); }}>
      <fieldset disabled={!enabled || !workspaceID || stage.isPending}>
        <div className="extension-pair"><label>{t("服务 ID", "Server ID")}<input required maxLength={256} value={id} onChange={(event) => change(() => setID(event.target.value))} /></label>
        <label>{t("显示名称", "Display name")}<input maxLength={256}
            placeholder={id.trim() || t("默认使用服务 ID", "Defaults to server ID")} value={name}
            onChange={(event) => change(() => setName(event.target.value))} /></label></div>
        <label>{t("可执行文件绝对路径", "Absolute executable path")}<input required maxLength={4096} value={executable}
          onChange={(event) => change(() => setExecutable(event.target.value))} /></label>
        <label>{t("可执行文件 SHA-256", "Executable SHA-256")}<input required maxLength={64} pattern="[a-fA-F0-9]{64}" value={sha}
          onChange={(event) => change(() => setSHA(event.target.value))} /></label>
        <div className="extension-pair"><label>{t("语言 ID", "Language ID")}<input required maxLength={256} placeholder="typescript" value={language}
          onChange={(event) => change(() => setLanguage(event.target.value))} /></label>
        <label>{t("文件后缀（逗号分隔）", "File suffixes (comma separated)")}<input required maxLength={1024} placeholder=".ts,.tsx" value={extensions}
          onChange={(event) => change(() => setExtensions(event.target.value))} /></label></div>
        <label>{t("启动参数（可选，每行一项）", "Arguments (optional, one per line)")}<textarea rows={3} maxLength={8192} value={args}
          onChange={(event) => change(() => setArgs(event.target.value))} /></label>
        <p>{t("服务重启会清除尚未审查的配置。", "Restarting the service clears unreviewed configurations.")}</p>
        <button className="v2-settings-button is-primary" type="submit" disabled={!id.trim() || !executable.trim() ||
          !/^[a-fA-F0-9]{64}$/u.test(sha.trim()) || !language.trim() || !extensions.trim() || stage.isSuccess}>
          {stage.isPending ? t("正在保存…", "Saving…") : t("继续审查", "Continue to review")}</button>
      </fieldset>
    </form>
    {stage.error && <p className="inline-warning" role="alert">{stage.error.message}</p>}
  </>;
}

type LanguageIdentity = { workspace_id: string; server_id: string };
function languageKey(item: LanguageIdentity) {
  return JSON.stringify([item.workspace_id, item.server_id]);
}

type LanguageEntry = {
  key: string; workspaceID: string; name: string; state?: string; languages?: string;
  configuration?: CodeIntelConfigurationView;
  reviewed?: CodeIntelConfigurationView;
  server?: CodeIntelServerView;
  qualification?: CodeIntelQualificationView;
};

// A server can have a running version and a replacement awaiting review at the same time.
export function languageEntries(inventory?: CodeIntelInventoryView) {
  const entries = new Map<string, LanguageEntry>();
  function entry(item: LanguageIdentity): LanguageEntry {
    const key = languageKey(item);
    const current = entries.get(key);
    if (current) return current;
    const created = { key, workspaceID: item.workspace_id, name: item.server_id };
    entries.set(key, created);
    return created;
  }
  for (const qualification of inventory?.qualifications ?? []) {
    const item = entry(qualification);
    item.qualification = qualification;
    item.state = qualification.health;
  }
  for (const server of inventory?.servers ?? []) {
    const item = entry(server);
    item.server = server;
    item.name = server.server_name;
    item.state = server.health;
    item.languages = server.languages.join(", ");
  }
  for (const configuration of inventory?.configurations ?? []) {
    const item = entry(configuration);
    if (configuration.review_state === "reviewed") item.reviewed = configuration;
    if (item.configuration && configuration.review_state === "reviewed") continue;
    item.configuration = configuration;
    item.name = configuration.server_name;
    item.languages = configuration.languages.map((language) => language.id).join(", ");
    if (configuration.review_state !== "reviewed" || !item.state) item.state = configuration.review_state;
  }
  return [...entries.values()];
}

export function LanguageManager({ client, entry, workspace, enabled }: {
  client: APIClient; entry: LanguageEntry; workspace: string; enabled: boolean;
}) {
  const { t } = useLocale();
  const [tab, setTab] = useState("draft");
  const { configuration, reviewed, server, qualification } = entry;
  const form = (value: CodeIntelConfigurationView) => <LanguageConfiguration
    client={client} configuration={value} enabled={enabled} key={value.descriptor_fingerprint + value.review_state} />;
  const current = <div className="extension-stack">
    {server?.last_error && <p role="alert">{server.last_error}</p>}
    {qualification?.reason && <p role="alert">{qualification.reason}</p>}
    <InfoList items={[
      [t("状态", "Status"), (server || qualification) && stateLabel(server?.health ?? qualification!.health, t)],
      [t("版本", "Version"), server?.server_version],
      [t("语言", "Languages"), !reviewed && server?.languages.join(", ")],
      [t("来源", "Source"), !reviewed && server?.source_label],
      [t("可用工具", "Available tools"), server?.model_visible_tools.join(", ")],
      [t("安全检查", "Safety checks"), qualification && (qualification.eligible ? t("已通过", "Passed") : t("未通过", "Failed"))],
      [t("审查", "Review"), qualification && (qualification.reviewed ? t("已完成", "Reviewed") : t("未完成", "Pending"))],
      [t("程序校验", "Executable checksum"), qualification && (qualification.executable_hash_matched ? t("匹配", "Matched") : t("不匹配", "Mismatch"))],
      [t("最小环境", "Minimal environment"), qualification && (qualification.minimal_environment ? t("是", "Yes") : t("否", "No"))],
      [t("配置指纹", "Configuration fingerprint"), !reviewed && <code>{server?.descriptor_fingerprint ?? qualification?.descriptor_fingerprint}</code>],
      [t("能力指纹", "Capability fingerprint"), server?.capability_fingerprint && <code>{server.capability_fingerprint}</code>],
    ]} />
    {reviewed && form(reviewed)}
  </div>;
  const pending = configuration && configuration.review_state !== "reviewed" && form(configuration);
  return <>
    <InfoList items={[[t("工作区", "Workspace"), workspace], [t("服务 ID", "Server ID"), configuration?.server_id ?? server?.server_id ?? qualification?.server_id]]} />
    {pending && (reviewed || server || qualification) ? <SettingsTabs label={t("服务配置", "Server configuration")} value={tab} onChange={setTab}
      items={[{ id: "draft", label: t("待审查", "Pending review"), content: pending },
        { id: "current", label: t("当前配置", "Current configuration"), content: current }]} /> : pending || current}
  </>;
}

function LanguageConfiguration({ client, enabled, configuration }: {
  client: APIClient; enabled: boolean; configuration: CodeIntelConfigurationView;
}) {
  const { t } = useLocale();
  const queryClient = useQueryClient();
  const busy = useIsMutating({ mutationKey: extensionChange }) > 0;
  const [confirmed, setConfirmed] = useState(false);
  const [tool, setTool] = useState("code_document_symbols");
  const [path, setPath] = useState("");
  const [query, setQuery] = useState("");
  const body = { version: "code-intel-configuration.v1", workspace_id: configuration.workspace_id,
    expected_descriptor_fingerprint: configuration.descriptor_fingerprint };
  const review = useMutation({ mutationKey: extensionChange, mutationFn: () => client.reviewCodeIntelConfiguration(configuration.server_id, body),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["code-intel"] }) });
  const probe = useMutation({ mutationKey: extensionChange, mutationFn: () => client.testCodeIntelConfiguration(configuration.server_id, {
    ...body, tool, ...(tool === "code_document_symbols" ? { path } : { query: query.trim() }),
  }), onSuccess: () => queryClient.invalidateQueries({ queryKey: ["code-intel"] }) });
  const reviewed = configuration.review_state === "reviewed";
  return <div className="extension-form">
    <InfoList items={[
      [t("来源", "Source"), configuration.source_label === "managed-settings" ? t("本地设置", "Local settings") : configuration.source_label],
      [t("语言", "Languages"), configuration.languages.map((item) => item.id + " (" + item.extensions.join(", ") + ")").join(", ")],
      [t("审查人", "Reviewed by"), reviewed && configuration.reviewed_by],
      [t("配置指纹", "Configuration fingerprint"), <code>{configuration.descriptor_fingerprint}</code>],
      [t("程序 SHA-256", "Executable SHA-256"), <code>{configuration.executable_sha256}</code>],
    ]} />
    {!enabled ? <p role="status">{t("审查和测试需要语言服务管理权限。", "Review and testing require permission to manage language servers.")}</p>
      : !reviewed ? <>
        <label><input type="checkbox" checked={confirmed} disabled={busy} onChange={(event) => setConfirmed(event.target.checked)} />
          {t("我已核对来源、语言和指纹，允许启动此程序进行只读测试。", "I verified the source, languages and fingerprints and allow this program to start for read-only testing.")}</label>
        <button className="v2-settings-button is-primary" disabled={!confirmed || busy} onClick={() => review.mutate()} type="button">
          {t("批准并保存", "Approve and save")}</button>
      </> : <>
        <div className="extension-pair">
          <label>{t("只读测试", "Read-only test")}<select value={tool} disabled={busy}
            onChange={(event) => { setTool(event.target.value); probe.reset(); }}>
            <option value="code_document_symbols">{t("文件符号", "Document symbols")}</option>
            <option value="code_workspace_symbols">{t("工作区符号", "Workspace symbols")}</option>
          </select></label>
          {tool === "code_document_symbols" ? <label>{t("工作区内相对文件路径", "Workspace-relative file path")}<input value={path} disabled={busy}
            placeholder="src/main.ts" maxLength={4096} onChange={(event) => { setPath(event.target.value); probe.reset(); }} /></label>
            : <label>{t("符号名称（可选）", "Symbol name (optional)")}<input value={query} disabled={busy} maxLength={4096}
              onChange={(event) => { setQuery(event.target.value); probe.reset(); }} /></label>}
        </div>
        <p>{t("测试会启动语言服务并执行一次只读查询。", "This starts the language server and runs one read-only query.")}</p>
        <button className="v2-settings-button is-primary" disabled={busy || (tool === "code_document_symbols" && !path)}
          onClick={() => probe.mutate()} type="button">{probe.isPending ? t("测试中…", "Testing…") : t("运行测试", "Run test")}</button>
      </>}
      {review.error && <p className="inline-warning" role="alert">{review.error.message}</p>}
      {probe.error && <p className="inline-warning" role="alert">{probe.error.message}</p>}
      {probe.data && <section className="extension-section" aria-label={t("测试结果", "Test results")}>
        <p role="status">{stateLabel(probe.data.result.state, t)}{probe.data.result.page.truncated && t("（已截断）", " (truncated)")}</p>
        {probe.data.result.items.length === 0 ? <p>{t("未找到符号，请检查文件路径或更换查询。", "No symbols found. Check the file path or try another query.")}</p>
          : <ul className="extension-list">{probe.data.result.items.map((item, index) => <li key={index}>{item.name || item.kind}{item.path ? ` · ${formatWorkspacePathLabel(item.path)}` : ""}
            {item.range ? `:${item.range.start.line + 1}:${item.range.start.character + 1}` : ""}</li>)}</ul>}
        {probe.data.result.warnings.map((warning, index) => <p className="inline-warning" key={index}>{warning}</p>)}
        <InfoList items={[
          [t("能力指纹", "Capability fingerprint"), <code>{probe.data.result.capability_fingerprint}</code>],
          [t("查询指纹", "Query fingerprint"), <code>{probe.data.result.query_fingerprint}</code>],
        ]} />
      </section>}
  </div>;
}
