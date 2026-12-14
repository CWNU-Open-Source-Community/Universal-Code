import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { APIClient } from "../api/client";
import type { HookDiagnosticsView, PluginHistoryView } from "../api/types";
import { useLocale } from "../lib/locale";
import { SettingsDialog, SettingsTabs } from "../v2/components/settings-ui";
import { capabilityLabel, InfoList, stateLabel } from "./extension-ui";
import "./plugin-lifecycle.css";

export function PluginLifecycleControls({ client, installationID }: { client: APIClient; installationID: string }) {
  const { t } = useLocale();
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const history = useQuery({ queryKey: ["plugin-history", installationID],
    queryFn: ({ signal }) => client.pluginHistory(installationID, signal), enabled: open, refetchOnWindowFocus: false });
  const title = t("版本与发布者", "Versions and publisher");
  return <>
    <button type="button" className="v2-settings-button" onClick={() => setOpen(true)}>{title}</button>
    <SettingsDialog open={open} title={title} busy={busy} onClose={() => setOpen(false)} wide>
      <div className="extension-stack">
      {history.isLoading && <p role="status">{t("正在读取版本记录…", "Reading version records…")}</p>}
      {history.error && <p className="inline-warning" role="alert">{t("版本记录读取失败，请刷新。", "Failed to load version history. Refresh to retry.")}</p>}
      <button className="v2-settings-button" disabled={history.isFetching || busy} onClick={() => void history.refetch()} type="button">{t("刷新版本记录", "Refresh version records")}</button>
      {history.data && <PluginVersionActions client={client} history={history.data} fetching={history.isFetching}
        refresh={() => history.refetch({ throwOnError: true })} setBusy={setBusy} key={`${history.data.installations.map((item) => `${item.id}/${item.generation}`).join(":")}/${history.data.publisher?.generation ?? 0}`} />}
      </div>
    </SettingsDialog>
  </>;
}

function PluginVersionActions({ client, history, fetching, refresh, setBusy }: {
  client: APIClient; history: PluginHistoryView; fetching: boolean; refresh: () => Promise<unknown>; setBusy: (busy: boolean) => void;
}) {
  const { t, locale } = useLocale();
  const queryClient = useQueryClient();
  const [tab, setTab] = useState("versions");
  const [targetID, setTargetID] = useState("");
  const [capabilities, setCapabilities] = useState<string[]>([]);
  const [confirmed, setConfirmed] = useState(false);
  const [revokeConfirmed, setRevokeConfirmed] = useState(false);
  const [trustConfirmed, setTrustConfirmed] = useState(false);
  const current = history.installations.find((item) => item.id === history.installation_id)!;
  const publisherFingerprint = current.publisher_fingerprint ?? "";
  const targets = history.installations.filter((item) => item.id !== current.id && item.state !== "enabled" && item.state !== "revoked");
  const target = targets.find((item) => item.id === targetID);
  const invalidate = async () => {
    await Promise.all([queryClient.invalidateQueries({ queryKey: ["extensions"] }),
      queryClient.invalidateQueries({ queryKey: ["plugin-history"] }), queryClient.invalidateQueries({ queryKey: ["hook-diagnostics"] })]);
  };
  const rollback = useMutation({ mutationFn: () => {
    if (!target) throw new Error(t("请选择保留版本。", "Choose a retained version."));
    return client.rollbackPluginInstallation(current.id, { version: "plugin-lifecycle.v1", target_installation_id: target.id,
      expected_current_fingerprint: current.package_fingerprint, expected_current_generation: current.generation,
      expected_target_fingerprint: target.package_fingerprint, expected_target_generation: target.generation,
      capabilities, confirm_untrusted: confirmed });
  }, onMutate: () => setBusy(true), onSuccess: invalidate, onSettled: () => setBusy(false) });
  const revoke = useMutation({ mutationFn: () => client.revokePluginPublisher(current.id, {
    version: "plugin-lifecycle.v1", expected_publisher_fingerprint: history.publisher!.fingerprint,
    expected_publisher_generation: history.publisher!.generation, confirm: revokeConfirmed,
  }), onMutate: () => setBusy(true), onSuccess: invalidate, onSettled: () => setBusy(false) });
  const trust = useMutation({ mutationFn: () => client.trustPluginPublisher(current.id, {
    version: "plugin-lifecycle.v1", expected_publisher_fingerprint: publisherFingerprint,
    expected_publisher_generation: history.publisher?.generation ?? 0, confirm: trustConfirmed,
  }), onMutate: () => setBusy(true), onSuccess: invalidate, onSettled: () => setBusy(false) });
  const pending = rollback.isPending || revoke.isPending || trust.isPending;
  const submitted = !rollback.isIdle || !revoke.isIdle || !trust.isIdle;
  const readAgain = async () => { try { await refresh(); rollback.reset(); revoke.reset(); trust.reset(); setConfirmed(false); setRevokeConfirmed(false); setTrustConfirmed(false); } catch { /* Retain the original write result while the read remains unresolved. */ } };
  const version = (item: PluginHistoryView["installations"][number]) => item.manifest.version ? `v${item.manifest.version}` :
    t(`保留快照 ${item.snapshot?.revision.slice(0, 12) ?? item.archive_sha256.slice(0, 12)}`, `Retained snapshot ${item.snapshot?.revision.slice(0, 12) ?? item.archive_sha256.slice(0, 12)}`);
  const state = (value: string) => stateLabel(value, t);
  const versions = <div className="extension-form">
    <ol className="plugin-version-history" aria-label={t("安装版本记录", "Installed version history")}>
      {history.installations.map((item) => <li key={item.id}>
        <header><strong>{version(item)}</strong><span>{state(item.state)}</span></header>
        <time dateTime={item.created_at}>{new Date(item.created_at).toLocaleString(locale)}</time>
        <InfoList items={[
          [t("安装 ID", "Installation ID"), <code>{item.id}</code>],
          [t("包指纹", "Package fingerprint"), <code>{item.package_fingerprint}</code>],
          [t("已启用", "Enabled"), item.enabled_capabilities.map((name) => capabilityLabel(name, t)).join(", ")],
        ]} />
      </li>)}
    </ol>
    {history.total_versions > history.installations.length && <p>{t(`本机保留 ${history.total_versions} 个版本，当前显示所选版本与最近记录，最多 1000 项。`, `This device retains ${history.total_versions} versions. Showing the selected version and recent records, up to 1000 entries.`)}</p>}
    {current.state === "enabled" && targets.length > 0 && <fieldset disabled={!client.hasExtensionControl || pending || fetching || submitted}>
      <legend>{t("回退版本", "Roll back version")}</legend>
      <label>{t("回退到", "Roll back to")}<select value={targetID} onChange={(event) => { setTargetID(event.target.value); setCapabilities([]); setConfirmed(false); }}>
        <option value="">{t("选择保留版本", "Choose a retained version")}</option>
        {targets.map((item) => <option key={item.id} value={item.id}>{version(item)} · {state(item.state)}</option>)}
      </select></label>
      {target && <>
        <p>{t(`切换后，${version(current)} 的能力停止加载，${version(target)} 加载下方所选能力。`,
          `After switching, ${version(current)} stops loading capabilities and ${version(target)} loads the selected capabilities below.`)}</p>
        <div className="extension-checks" role="group" aria-label={t("回退版本的权限", "Rollback permissions")}>
          {target.manifest.capabilities.map((capability) => <label key={capability}><input checked={capabilities.includes(capability)} type="checkbox"
            onChange={(event) => { setConfirmed(false); setCapabilities((items) => event.target.checked ? [...items, capability] : items.filter((item) => item !== capability)); }} />{capabilityLabel(capability, t)}</label>)}
        </div>
        <label className="plugin-confirmation"><input checked={confirmed} onChange={(event) => setConfirmed(event.target.checked)} type="checkbox" />
          {t("我已核对两个版本和所选权限，确认回退。", "I verified both versions and permissions and confirm rollback.")}</label>
        <button className="v2-settings-button" disabled={!confirmed || capabilities.length === 0} onClick={() => rollback.mutate()} type="button">{t("回退并启用", "Roll back and enable")}</button>
      </>}
    </fieldset>}
    {!client.hasExtensionControl && <p>{t("当前连接仅可查看版本。", "This connection has read-only access.")}</p>}
  </div>;
  const publisher = <div className="extension-form">
      <p>{history.publisher ? `${history.publisher.publisher} · ${history.publisher.state === "trusted" ? t("已信任", "Trusted") : t("已撤销信任", "Trust revoked")}` :
        current.signature_valid ? t("签名有效，尚未信任此发布者。", "Signature valid. This publisher is not trusted yet.") :
          t("此包没有有效签名，需要单独审查。", "This package has no valid signature and needs individual review.")}</p>
      {history.publisher?.state === "trusted" && <>
        <p>{t(`撤销信任会同时撤销 ${history.publisher.publisher} 在本机的全部 ${history.total_publisher_installations} 项安装。`,
          `Revoking trust also revokes all ${history.total_publisher_installations} installations by ${history.publisher.publisher} on this device.`)}</p>
        <InfoList items={[[t("公钥指纹", "Public key fingerprint"), <code>{history.publisher.fingerprint}</code>]]} />
        <ul className="extension-list">{history.publisher_installation_ids.map((id) => <li key={id}>
          {history.installations.find((item) => item.id === id)?.manifest.name} <code>{id}</code></li>)}</ul>
          {history.total_publisher_installations > history.publisher_installation_ids.length && <p>{t("当前显示最近 1000 个安装，撤销影响该发布者的全部安装。", "Showing the newest 1000 installations. Revocation affects all this publisher's installations.")}</p>}
        <label className="plugin-confirmation"><input checked={revokeConfirmed} disabled={!client.hasExtensionControl || pending || fetching || submitted} onChange={(event) => setRevokeConfirmed(event.target.checked)} type="checkbox" />
          {t("我已核对影响范围，确认撤销信任和全部安装。", "I reviewed the publisher and scope and revoke its trust and installation authority")}</label>
        <button className="v2-settings-button is-danger" disabled={!client.hasExtensionControl || !revokeConfirmed || pending || fetching || submitted} onClick={() => revoke.mutate()} type="button">{t("撤销发布者信任", "Revoke publisher trust")}</button>
      </>}
      {current.signature_valid && publisherFingerprint !== "" &&
        (!history.publisher || history.publisher.state === "revoked") && <>
        <p>{!history.publisher ? t("信任后仍需逐包审查和启用。", "Each package still needs review and activation.") :
          t("此发布者的包无法通过审查。恢复信任不会恢复已撤销的安装。", "Packages by this publisher cannot pass review. Restoring trust leaves revoked installations disabled.")}</p>
        <InfoList items={[[t("公钥指纹", "Public key fingerprint"), <code>{current.publisher_fingerprint}</code>]]} />
        <label className="plugin-confirmation"><input checked={trustConfirmed} disabled={!client.hasExtensionControl || pending || fetching || submitted} onChange={(event) => setTrustConfirmed(event.target.checked)} type="checkbox" />
          {t("我已核对公钥指纹，确认信任此发布者。", "I verified the public key fingerprint and trust this publisher.")}</label>
        <button className="v2-settings-button" disabled={!client.hasExtensionControl || !trustConfirmed || pending || fetching || submitted} onClick={() => trust.mutate()} type="button">{t("信任该发布者", "Trust this publisher")}</button>
      </>}
  </div>;
  return <div className="extension-stack">
    <SettingsTabs label={t("版本与信任", "Version and trust settings")} value={tab} onChange={setTab} items={[
      { id: "versions", label: t("版本记录", "Versions"), content: versions },
      { id: "publisher", label: t("发布者", "Publisher"), content: publisher },
    ]} />
    {pending && <p role="status">{t("正在更新插件…", "Updating plugin…")}</p>}
    {rollback.isSuccess && <p role="status">{t("回退已完成，所选版本已启用。", "Rollback completed. The selected version is enabled.")}</p>}
    {revoke.isSuccess && <p role="status">{t("发布者信任已撤销。", "Publisher trust revoked.")}</p>}
    {trust.isSuccess && <p role="status">{t("发布者信任已建立。每个包仍需单独审查。", "Publisher trust granted. Package capabilities still require separate review and enablement.")}</p>}
    {(rollback.error || revoke.error || trust.error) && <>
      <p className="inline-warning" role="alert">{t("操作结果需要核对，请重新读取版本记录。", "The outcome is uncertain. Reload the version history.")}</p>
      <p>{String(rollback.error ?? revoke.error ?? trust.error)}</p>
      <button className="v2-settings-button" disabled={pending || fetching} onClick={() => void readAgain()} type="button">{t("核对最新版本状态", "Check latest version state")}</button>
    </>}
  </div>;
}

export function HookDiagnostics({ client, runID, workspaceID }: { client: APIClient; runID: string; workspaceID: string }) {
  const { t } = useLocale();
  const [open, setOpen] = useState(false);
  const diagnostics = useQuery({ queryKey: ["hook-diagnostics", runID, workspaceID],
    queryFn: ({ signal }) => client.hookDiagnostics(runID, workspaceID, signal), enabled: open });
  const title = t("自动化规则与记录", "Hooks and activity");
  return <>
    <button type="button" className="v2-settings-button" onClick={() => setOpen(true)}>{title}</button>
    <SettingsDialog open={open} title={title} onClose={() => setOpen(false)} wide>
      <div className="extension-stack">
        <div className="extension-inline-actions">
          <p>{runID ? t("当前任务", "Current task") : workspaceID ? t("当前工作区", "Current workspace") : t("全部工作区", "All workspaces")}</p>
          <button className="v2-settings-button" disabled={diagnostics.isFetching} onClick={() => void diagnostics.refetch()} type="button">{t("刷新记录", "Refresh activity")}</button>
        </div>
        {diagnostics.isLoading && <p role="status">{t("正在加载记录…", "Loading activity…")}</p>}
        {diagnostics.error && <p role="alert">{t("记录读取失败，请刷新。", "Failed to load activity. Refresh to retry.")}</p>}
        {diagnostics.data && <HookRecords value={diagnostics.data} />}
      </div>
    </SettingsDialog>
  </>;
}

function HookRecords({ value }: { value: HookDiagnosticsView }) {
  const { t, locale } = useLocale();
  const events: Record<string, string> = { pre_tool: t("工具执行前", "Before tool"), post_tool: t("工具执行后", "After tool"), post_tool_failure: t("工具失败后", "After tool failure"), run_started: t("执行开始", "Run started"),
    run_completed: t("执行完成", "Run completed"), session_opened: t("会话打开", "Session opened"), session_closed: t("会话关闭", "Session closed"),
    turn_end: t("轮次结束", "Turn ended"), approval_requested: t("等待审批", "Approval requested"), user_prompt_submit: t("用户输入提交", "User prompt submit"), post_compaction: t("上下文整理后", "After compaction"), compaction: t("上下文整理", "Compaction"), subagent: t("子任务边界", "Subagent boundary"), checkpoint: t("检查点", "Checkpoint") };
  const actions: Record<string, string> = { deny: t("拒绝操作", "Reject operation"), annotate: t("附加说明", "Annotate"), narrow: t("移除所列参数", "Remove listed fields"), record: t("记录触发", "Record observation"), script: t("运行操作者脚本", "Run operator script") };
  const [tab, setTab] = useState("rules");
  const rules = <div className="hook-records">
    {value.declarations.length === 0 && <p>{t("尚无自动化规则。", "No hooks declared.")}</p>}
    <ul>{value.declarations.map((item) => <li key={item.installation_id + "/" + item.hook_id}>
      <header><strong>{item.plugin_id} / {item.hook_id}</strong>
        <span>{item.active ? t("已启用", "Enabled") : item.installation_state === "enabled" ? t("未启用", "Inactive") : stateLabel(item.installation_state, t)}</span></header>
      <p>{events[item.event]} · {actions[item.action]}{item.async && t("（后台运行）", " (background)")}</p>
      <InfoList items={[
        [t("适用工具", "Tools"), item.tool_names.join(", ") || item.tool_pattern ||
          (item.event.startsWith("pre_tool") || item.event.startsWith("post_tool") ? t("全部工具", "All tools") : "")],
        [t("移除参数", "Removed fields"), item.remove_fields.join(", ")],
        [t("失败处理", "On failure"), (item.failure_policy === "deny" ? t("拒绝操作", "Reject") : t("继续操作", "Continue")) + " · " + item.timeout_ms + " ms"],
        [t("包指纹", "Package fingerprint"), <code>{item.package_fingerprint}</code>],
      ]} />
    </li>)}</ul>
    {value.omitted_declarations > 0 && <p>{t(`另有 ${value.omitted_declarations} 条规则未显示。`, `${value.omitted_declarations} more rules omitted.`)}</p>}
  </div>;
  const observations = <div className="hook-records">
    {value.observations.length === 0 && <p>{t("暂无触发记录。", "No activity yet.")}</p>}
    {value.observations.length === 200 && <p>{t("仅显示最近 200 条记录。", "Showing the 200 most recent events.")}</p>}
    <ol>{value.observations.map((item) => <li key={item.id}>
      <header><strong>{item.plugin_id} / {item.hook_id}</strong><span>{item.decision === "rejected" ? t("已拒绝操作", "Operation rejected") : item.decision === "continued" ? t("已继续操作", "Operation continued") : t("历史记录缺少决定", "Decision unavailable")}</span></header>
      <p>{events[item.event]} {item.tool_name} · <time dateTime={item.created_at}>{new Date(item.created_at).toLocaleString(locale)}</time></p>
      <InfoList items={[
        [t("结果", "Result"), stateLabel(item.outcome, t)],
        [t("操作", "Action"), item.action && actions[item.action]],
        [t("工作区", "Workspace"), item.workspace_id],
        [t("任务执行 ID", "Run ID"), item.run_id],
        [t("包指纹", "Package fingerprint"), item.package_fingerprint && <code>{item.package_fingerprint}</code>],
      ]} />
    </li>)}</ol>
  </div>;
  return <SettingsTabs value={tab} onChange={setTab} label={t("自动化", "Hooks")} items={[
    { id: "rules", label: t("规则", "Rules"), content: rules },
    { id: "activity", label: t("触发记录", "Activity"), content: observations },
  ]} />;
}
