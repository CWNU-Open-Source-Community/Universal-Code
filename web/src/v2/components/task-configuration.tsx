import { useEffect, useState } from "react";
import type { APIClient } from "../../api/client";
import type { RunView, TaskBudgetSettings, TaskConfigurationView, TaskSkillCandidateItem } from "../../api/types";
import { normalizedTaskBudget } from "../../api/task-configuration";
import { useLocale } from "../../lib/locale";
import type { ProjectSkillChoice } from "../../api/project-skills";
import { SettingsDialog } from "./settings-ui";
import "./task-configuration.css";

export interface TaskConfigurationProps {
  client: APIClient;
  workspaceID: string;
  profile?: "code" | "review" | "learn" | "script";
  surface?: "code" | "cyber";
  phase?: "plan" | "deliver";
  budget?: TaskBudgetSettings;
  onBudgetChange?: (budget: TaskBudgetSettings | undefined) => void;
  onValidityChange?: (valid: boolean) => void;
  projectSkills?: ProjectSkillChoice;
  onProjectSkillsChange?: (choice: ProjectSkillChoice) => void;
  run?: RunView | null;
  disabled?: boolean;
}

const fields = [
  { key: "max_turns", label: ["回合上限", "Turn limit"], min: 1, max: 10_000, placeholder: ["默认 100", "Default 100"], step: "1" },
  { key: "max_tool_calls", label: ["工具调用上限", "Tool call limit"], min: 1, max: 1_000_000, placeholder: ["默认 100", "Default 100"], step: "1" },
  { key: "max_tokens", label: ["Token 上限", "Token limit"], min: 0, max: 1_000_000_000, placeholder: ["0 表示不限制", "0 means unlimited"], step: "1" },
  { key: "max_cost_usd", label: ["费用上限（USD）", "Cost limit (USD)"], min: 0, max: 100_000, placeholder: ["0 表示不限制", "0 means unlimited"], step: "0.000001" },
  { key: "timeout_seconds", label: ["时长上限（秒）", "Duration limit (seconds)"], min: 0, max: 604_800, placeholder: ["0 表示不限制", "0 means unlimited"], step: "1" },
] as const;
const errorEnglish: Record<string, string> = {
  "预算字段无效。": "Invalid budget fields.", "预算字段必须为有限数字。": "Budget fields must be finite numbers.",
  "预算超出支持范围。": "Budget exceeds the supported range.", "费用上限至少为 0.000001 USD。": "The cost limit must be at least 0.000001 USD.",
  "预算无效。": "Invalid budget.", "无法读取任务配置。": "Unable to read task configuration.",
  "任务配置响应的格式或来源不匹配。": "Task configuration response format or identity does not match.",
  "任务配置字段来源无效。": "Invalid task configuration field source.", "任务预算绑定无效。": "Invalid task budget binding.",
  "任务配置拒绝记录无效。": "Invalid task configuration rejection record.", "拒绝的配置包含部分生效记录。": "Rejected configuration contains partial effective records.",
  "项目配置投影无效。": "Invalid project configuration projection.", "缺失项目配置却包含项目快照。": "A project snapshot is present without project configuration.",
};
type ReadState = { key: string; client: APIClient; view?: TaskConfigurationView; error?: string; loading?: boolean };
type SkillReadState = { key: string; client: APIClient; items?: TaskSkillCandidateItem[]; error?: string; unavailableCount?: number };

// Go owns effective configuration and admission. This component only edits
// bounded draft inputs and presents safe read projections; previews grant no authority.
export function TaskConfiguration({ client, workspaceID, profile = "code", surface = "code", phase = "deliver", budget, onBudgetChange, onValidityChange, projectSkills, onProjectSkillsChange, run, disabled }: TaskConfigurationProps) {
  const { t, locale } = useLocale();
  const localizedFields = fields.map((field) => ({ ...field, label: t(field.label[0], field.label[1]), placeholder: t(field.placeholder[0], field.placeholder[1]) }));
  const sourceLabels: Record<string, string> = { default: t("产品默认", "Product defaults"), operator: t("任务设置", "Task settings"), project: t("项目限制", "Project restrictions"), snapshot: t("执行快照", "Existing run snapshot") };
  const fieldLabels: Record<string, string> = {
    ...Object.fromEntries(localizedFields.map((field) => [`budget.${field.key}`, field.label])),
    read_only: t("项目只读", "Read-only project"), allowed_profiles: t("允许的任务类型", "Allowed task types"), exclude_paths: t("排除路径", "Excluded paths"), skill_suggestions: t("技能建议", "Skill suggestions"),
    test_command_id: t("测试动作", "Test action"), format_command_id: t("格式化动作", "Format action"), project_config: t("项目配置文件", "Project configuration file"),
  };
  const errorLabel = (message: string) => t(message, errorEnglish[message] ?? message);
  const [sourcesOpen, setSourcesOpen] = useState(false);
  const [refresh, setRefresh] = useState(0);
  const [skillState, setSkillState] = useState<SkillReadState>({ key: "", client });
  const [state, setState] = useState<ReadState>({ key: "", client });
  const requestKey = JSON.stringify([run?.id ?? "", workspaceID, profile, budget ?? {}, refresh]);
  let inputError = "";
  try { if (!run) normalizedTaskBudget(budget); } catch (error) { inputError = error instanceof Error ? error.message : "预算无效。"; }
  const current = state.key === requestKey && state.client === client ? state : undefined;
  const view = current?.view;
  const skillRequestKey = JSON.stringify([workspaceID, surface, phase, profile, refresh]);
  const currentSkills = skillState.key === skillRequestKey && skillState.client === client ? skillState : undefined;
  const installedItems = currentSkills?.items ?? [];
  const installedRefs = installedItems.map((item) => item.ref);
  const installedError = currentSkills?.error ?? "";
  const suggestedRefs = Array.from(new Set(view?.project?.skill_suggestions ?? []));
  const selectedRefs = projectSkills?.refs ?? [];
  // The installed admission also accepts every pinned suggestion, so one mixed
  // selection travels as a single choice; the project admission accepts nothing else.
  const routeAdmits = (ref: string) => (projectSkills?.source === "installed"
    ? installedRefs.includes(ref) || suggestedRefs.includes(ref)
    : suggestedRefs.includes(ref));
  const choicesValid = selectedRefs.every(routeAdmits) && (!selectedRefs.length || projectSkills?.confirmUntrustedContext === true);
  const chooseRefs = (refs: string[]) => onProjectSkillsChange?.({
    refs, confirmUntrustedContext: false,
    ...(refs.every((ref) => suggestedRefs.includes(ref)) ? {} : { source: "installed" as const }),
  });
  useEffect(() => {
    if (inputError || (!run && !choicesValid)) onValidityChange?.(false);
    else if (view) onValidityChange?.(view.project_disposition !== "rejected" && (Boolean(run) || choicesValid));
    // An unfinished or failed read cannot clear a known project rejection.
  }, [onValidityChange, inputError, view, run, choicesValid]);

  useEffect(() => {
    if (!workspaceID || inputError) return;
    const abort = new AbortController();
    setState({ key: requestKey, client, loading: true });
    // Debounce draft edits; a task change aborts the old read and hides its view
    // immediately, even when a transport cannot cancel its pending response.
    const timer = setTimeout(() => {
      const read = run ? client.getRunTaskConfiguration(run.id, abort.signal)
        : client.previewTaskConfiguration({ workspace_id: workspaceID, profile, budget }, abort.signal);
      void read.then((result) => {
        if (!abort.signal.aborted) setState({ key: requestKey, client, view: result });
      }, (error: unknown) => {
        if (!abort.signal.aborted) setState({ key: requestKey, client, error: error instanceof Error ? error.message : "无法读取任务配置。" });
      });
    }, run ? 0 : 200);
    return () => { clearTimeout(timer); abort.abort(); };
  }, [client, requestKey, workspaceID, profile, run?.id, inputError]);

  // Candidates are a draft-only admission; an existing Run keeps its own
  // saved selection, so a pinned task never reads the live inventory. The gate is a
  // boolean because callbacks are often inline props: depending on their identity
  // would re-read the Registry on every render.
  const skillPickerEnabled = !run && Boolean(onProjectSkillsChange) && client.hasThreadControl;
  useEffect(() => {
    if (!skillPickerEnabled || !workspaceID) return;
    const abort = new AbortController();
    setSkillState({ key: skillRequestKey, client });
    void client.listTaskSkillCandidates({ workspace_id: workspaceID, surface, phase, profile }, abort.signal).then((inventory) => {
      if (abort.signal.aborted) return;
      setSkillState({ key: skillRequestKey, client, items: inventory.items, unavailableCount: inventory.unavailable_count });
    }, (error: unknown) => {
      if (abort.signal.aborted) return;
      setSkillState({ key: skillRequestKey, client, error: error instanceof Error ? error.message : "无法读取技能候选。" });
    });
    return () => abort.abort();
  }, [client, skillPickerEnabled, skillRequestKey, workspaceID, surface, phase, profile]);

  function change(key: keyof TaskBudgetSettings, text: string, badInput: boolean) {
    const next = { ...budget };
    if (badInput) next[key] = Number.NaN; else if (text === "") delete next[key]; else next[key] = Number(text);
    onBudgetChange?.(Object.keys(next).length ? next : undefined);
  }

  const editable = !run && Boolean(onBudgetChange);
  const accepted = view && view.project_disposition !== "rejected" ? view : undefined;
  const sourceOf = (key: keyof TaskBudgetSettings) => accepted?.sources.find((source) => source.field === "budget." + key)?.source;
  const limit = (key: keyof TaskBudgetSettings) => accepted?.budget[key] || t("不限制", "Unlimited");
  const project = accepted?.project;
  const showSkills = Boolean(!run && onProjectSkillsChange && (suggestedRefs.length > 0 || installedRefs.length > 0 ||
    installedError || currentSkills?.unavailableCount || (skillPickerEnabled && !currentSkills?.items)));

  const showProject = project && (project.read_only || project.allowed_profiles.length > 0 || project.excluded_path_count > 0 ||
    (project.skill_suggestion_count > 0 && !showSkills) || project.test_command_id || project.format_command_id);
  return <section className="v2-task-configuration" aria-label={t("任务预算与项目配置", "Task budget and project configuration")}>
    <header className="v2-settings-heading">
      <h2>{run ? t("本次执行配置", "Configuration for this run") : t("执行预算", "Execution budget")}</h2>
      <div className="v2-settings-actions">
        {workspaceID && <button className="v2-settings-button" type="button" disabled={Boolean(inputError) || current?.loading}
          onClick={() => setRefresh((value) => value + 1)}>{t("重新读取", "Refresh")}</button>}
        {editable && !disabled && budget && <button className="v2-settings-button" type="button"
          onClick={() => onBudgetChange?.(undefined)}>{t("恢复默认预算", "Restore default budget")}</button>}
      </div>
    </header>
    {editable && workspaceID && <fieldset disabled={disabled} className="v2-task-budget-fields">
      <legend className="sr-only">{t("预算设置", "Budget settings")}</legend>
      {localizedFields.map((field) => {
        const restricted = sourceOf(field.key) === "project";
        const preview = restricted ? t("项目限制为 ", "Project limit ") + limit(field.key)
          : field.key === "max_cost_usd" ? t("按模型价格估算。", "Estimated from model prices.") : undefined;
        return <label key={field.key} className="v2-setting-row">
          <div><strong>{field.label}</strong>{preview && <span id={"budget-note-" + field.key}>{preview}</span>}</div>
          <input aria-label={field.label} aria-describedby={preview ? "budget-note-" + field.key : undefined}
            type="number" min={field.min} max={field.max} step={field.step} placeholder={field.placeholder}
            value={Number.isNaN(budget?.[field.key]) ? "" : budget?.[field.key] ?? ""}
            onChange={(event) => change(field.key, event.target.value, event.target.validity.badInput)} />
        </label>;
      })}
    </fieldset>}
    {!workspaceID ? <p role="status">{t("选择工作区后可设置预算。", "Choose a workspace to set a budget.")}</p>
      : inputError ? <p role="alert">{errorLabel(inputError)}</p>
        : current?.error ? <p role="alert">{errorLabel(current.error)}</p>
          : !view ? <p role="status">{t("正在读取配置…", "Reading configuration…")}</p>
            : view.project_disposition === "rejected" && <div role="alert">
              <strong>{t("项目配置已拒绝，无法创建任务。", "The project configuration blocks task creation.")}</strong>
              <ul>{view.rejections.map((rejection, index) => <li key={rejection.field + index}>
                {fieldLabels[rejection.field] ?? rejection.field} · {rejection.reason}</li>)}</ul>
              <p>{t("请修正 .universal-code/config.yaml 后重新读取。", "Fix .universal-code/config.yaml and refresh.")}</p>
            </div>}
    {accepted && <>
      {!editable && <dl className="v2-task-limits">{localizedFields.map((field) => <div key={field.key}>
        <dt>{field.label}</dt><dd>{limit(field.key)}</dd></div>)}</dl>}
      <div className="v2-settings-actions">
        <button className="v2-settings-button" onClick={() => setSourcesOpen(true)} type="button">
          {t("配置来源", "Configuration sources")}</button>
      </div>
      {showProject && <section className="v2-settings-section">
        <h2>{t("项目配置", "Project configuration")}</h2>
        <dl className="v2-task-limits">
          {project.read_only && <div><dt>{fieldLabels.read_only}</dt><dd>{t("已开启", "Enabled")}</dd></div>}
          {project.allowed_profiles.length > 0 && <div><dt>{fieldLabels.allowed_profiles}</dt>
            <dd>{project.allowed_profiles.join(locale === "zh-CN" ? "、" : ", ")}</dd></div>}
          {project.excluded_path_count > 0 && <div><dt>{fieldLabels.exclude_paths}</dt>
            <dd>{project.excluded_path_count}{t(" 项", " items")}</dd></div>}
          {project.skill_suggestion_count > 0 && !showSkills && <div><dt>{fieldLabels.skill_suggestions}</dt>
            <dd>{project.skill_suggestion_count}{t(" 项", " items")}</dd></div>}
          {project.test_command_id && <div><dt>{fieldLabels.test_command_id}</dt><dd>{project.test_command_id}</dd></div>}
          {project.format_command_id && <div><dt>{fieldLabels.format_command_id}</dt><dd>{project.format_command_id}
            {project.read_only && <small>{t("只读项目无法格式化文件", "Unavailable in read-only projects")}</small>}</dd></div>}
        </dl>
      </section>}
      {showSkills && onProjectSkillsChange && <fieldset className="v2-task-skill-choices" disabled={disabled}>
          <legend>{t("任务技能", "Task skills")}</legend>
          {suggestedRefs.map((ref) => <label key={ref}><input type="checkbox" checked={selectedRefs.includes(ref)} onChange={(event) => chooseRefs(event.target.checked ? [...selectedRefs, ref] : selectedRefs.filter((item) => item !== ref))} />{ref}</label>)}
          {installedRefs.filter((ref) => !suggestedRefs.includes(ref)).length > 0 && <h4>{t("已安装的技能包", "Installed Skill packages")}</h4>}
          {installedItems.filter((item) => !suggestedRefs.includes(item.ref)).map((item) => <label key={item.ref}><input type="checkbox" checked={selectedRefs.includes(item.ref)} onChange={(event) => chooseRefs(event.target.checked ? [...selectedRefs, item.ref] : selectedRefs.filter((ref) => ref !== item.ref))} />{item.version ? `${item.name}@${item.version.length > 80 ? `${item.version.slice(0, 80)}…` : item.version}` : item.name}</label>)}
          {installedError !== "" && <p role="alert">{errorLabel(installedError)}</p>}
          {skillPickerEnabled && !currentSkills?.items && !installedError && <p role="status">{t("正在读取可选技能…", "Reading available Skills…")}</p>}
          {currentSkills?.unavailableCount ? <p>{t("部分技能与任务不匹配或未通过文件校验。", "Some installed Skills are incompatible with this task or their retained files could not be verified.")}</p> : null}
          {selectedRefs.length > 0 && <label><input type="checkbox" checked={projectSkills?.confirmUntrustedContext ?? false} onChange={(event) => onProjectSkillsChange({ refs: selectedRefs, confirmUntrustedContext: event.target.checked, ...(projectSkills?.source === "installed" ? { source: "installed" as const } : {}) })} />{t("确认使用所选技能上下文。外部内容不受信任，也不授予权限。", "Use the selected skills as context. External content is untrusted and grants no permissions.")}</label>}
        </fieldset>}
        {!run && selectedRefs.some((ref) => !routeAdmits(ref)) && <p role="alert">{t("保存的技能已不在当前可选列表中，请重新选择。", "Saved Skills are no longer selectable here. Select again.")} <button type="button" onClick={() => onProjectSkillsChange?.({ refs: [], confirmUntrustedContext: false })}>{t("清除技能选择", "Clear Skill choices")}</button></p>}
      <SettingsDialog open={sourcesOpen} title={t("配置来源", "Configuration sources")} onClose={() => setSourcesOpen(false)}>
        <dl className="v2-settings-facts v2-task-sources">
          {localizedFields.map((field) => {
            const source = sourceOf(field.key);
            return <div key={field.key}><dt>{field.label}</dt><dd>{limit(field.key)}
              {source && <small>{sourceLabels[source]}</small>}</dd></div>;
          })}
          {accepted.sources.filter(({ field }) => !field.startsWith("budget.")).map((source) => <div key={source.field}>
            <dt>{fieldLabels[source.field] ?? source.field}</dt><dd>{sourceLabels[source.source]}</dd></div>)}
          {accepted.fingerprint && <div><dt>{t("配置指纹", "Configuration fingerprint")}</dt><dd><code>{accepted.fingerprint}</code></dd></div>}
          {accepted.project_fingerprint && <div><dt>{t("项目快照指纹", "Project snapshot fingerprint")}</dt>
            <dd><code>{accepted.project_fingerprint}</code></dd></div>}
        </dl>
      </SettingsDialog>
    </>}
  </section>;
}
