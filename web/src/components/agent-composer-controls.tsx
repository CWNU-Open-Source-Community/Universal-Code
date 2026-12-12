import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  BrainCircuit,
  Check,
  ChevronDown,
  Lightbulb,
  LoaderCircle,
  PackageSearch,
  Paperclip,
  Plus,
  Target,
} from "lucide-react";
import type { APIClient } from "../api/client";
import { useLocale } from "../lib/locale";

export const defaultContextCapacityTokens = 32 * 1024;

export function AgentComposerControls({ client, route, contextTokens = 0,
  contextCapacity = defaultContextCapacityTokens, contextPartial = false,
  planMode = false, targetMode = false, onPlanModeChange, onTargetModeChange,
  onOpenFiles, onOpenPlugins, status, trailing }: {
  client: APIClient;
  route: string;
  contextTokens?: number;
  contextCapacity?: number;
  contextPartial?: boolean;
  planMode?: boolean;
  targetMode?: boolean;
  onPlanModeChange?: (selected: boolean) => void;
  onTargetModeChange?: (selected: boolean) => void;
  onOpenFiles?: () => void;
  onOpenPlugins?: () => void;
  status?: ReactNode;
  trailing?: ReactNode;
}) {
  const { t } = useLocale();
  return <div className="agent-composer-controls">
    <div className="agent-composer-left">
      <ComposerAddMenu onOpenFiles={onOpenFiles} onOpenPlugins={onOpenPlugins}
        onPlanModeChange={onPlanModeChange} onTargetModeChange={onTargetModeChange}
        planMode={planMode} targetMode={targetMode} />
      {targetMode && <span className="composer-mode-chip"><Target aria-hidden="true" size={13} />{t("目标", "Goal")}</span>}
      {planMode && <span className="composer-mode-chip"><Lightbulb aria-hidden="true" size={13} />{t("计划", "Plan")}</span>}
    </div>
    <div className="agent-composer-status">{status}</div>
    <div className="agent-composer-right">
      <ContextMeter capacity={contextCapacity} partial={contextPartial} used={contextTokens} />
      <ModelQuickPicker client={client} route={route} />
      <ReasoningPicker />
      {trailing}
    </div>
  </div>;
}

function ComposerAddMenu({ planMode, targetMode, onPlanModeChange, onTargetModeChange,
  onOpenFiles, onOpenPlugins }: {
  planMode: boolean;
  targetMode: boolean;
  onPlanModeChange?: (selected: boolean) => void;
  onTargetModeChange?: (selected: boolean) => void;
  onOpenFiles?: () => void;
  onOpenPlugins?: () => void;
}) {
  const { t } = useLocale();
  const { open, root, trigger, toggle, dismiss } = useDismissiblePopover();
  const select = (action?: () => void) => {
    // A dialog opened by a menu item needs a persistent return target.
    dismiss();
    action?.();
  };
  return <div className="composer-popover-root" ref={root}>
    <button aria-expanded={open} aria-haspopup="menu" aria-label={t("添加", "Add")}
      className="composer-icon-button" onClick={toggle} ref={trigger}
      title={t("添加", "Add")} type="button"><Plus aria-hidden="true" size={19} /></button>
    {open && <div aria-label={t("添加到任务", "Add to task")} className="composer-popover composer-add-popover" role="menu">
      <span className="composer-popover-heading">{t("添加", "Add")}</span>
      <button disabled={!onOpenFiles} onClick={() => select(onOpenFiles)} role="menuitem" type="button">
        <Paperclip aria-hidden="true" size={16} /><span><strong>{t("文件和文件夹", "Files and folders")}</strong>
          <small>{onOpenFiles ? t("浏览当前工作区", "Browse current workspace") : t("先打开一个任务，再浏览它的文件", "Open a task to browse its files")}</small></span>
      </button>
      <button aria-pressed={targetMode} disabled={!onTargetModeChange}
        onClick={() => select(() => onTargetModeChange?.(!targetMode))} role="menuitem" type="button">
        <Target aria-hidden="true" size={16} /><span><strong>{t("目标", "Goal")}</strong><small>{t("设定任务要持续完成的目标", "Set the goal for this task")}</small></span>
        {targetMode && <Check aria-hidden="true" size={15} />}
      </button>
      <button aria-pressed={planMode} disabled={!onPlanModeChange}
        onClick={() => select(() => onPlanModeChange?.(!planMode))} role="menuitem" type="button">
        <Lightbulb aria-hidden="true" size={16} /><span><strong>{t("计划模式", "Plan mode")}</strong><small>{t("先规划，再进入交付", "Plan before delivery")}</small></span>
        {planMode && <Check aria-hidden="true" size={15} />}
      </button>
      <span className="composer-popover-heading">{t("插件", "Plugins")}</span>
      <button disabled={!onOpenPlugins} onClick={() => select(onOpenPlugins)} role="menuitem" type="button">
        <PackageSearch aria-hidden="true" size={16} /><span><strong>{t("已安装插件", "Installed plugins")}</strong>
          <small>{t("选择任务需要的插件与技能", "Choose plugins and skills for your task")}</small></span>
      </button>
    </div>}
  </div>;
}

function ContextMeter({ used, capacity, partial }: {
  used: number;
  capacity: number;
  partial: boolean;
}) {
  const { t } = useLocale();
  const normalizedCapacity = Math.max(1, Math.round(capacity));
  const normalizedUsed = Math.max(0, Math.round(used));
  const percent = Math.min(100, Math.round((normalizedUsed / normalizedCapacity) * 100));
  return <div aria-label={t(`上下文已用 ${percent}%`, `Context ${percent}% used`)} className="context-meter" role="status" tabIndex={0}>
    <i aria-hidden="true" style={{ "--context-percent": `${percent * 3.6}deg` } as CSSProperties} />
    <div className="context-meter-popover" role="tooltip">
      <strong>{t(`背景信息窗口：${percent}% 已用${partial ? "（部分）" : ""}`, `Context window: ${percent}% used${partial ? " (partial)" : ""}`)}</strong>
      <span>{t(`已加载约 ${formatTokens(normalizedUsed, "zh-CN")}，本地保守窗口 ${formatTokens(normalizedCapacity, "zh-CN")}`, `About ${formatTokens(normalizedUsed, "en-US")} loaded; local conservative window ${formatTokens(normalizedCapacity, "en-US")}`)}</span>
    </div>
  </div>;
}

function ModelQuickPicker({ client, route }: { client: APIClient; route: string }) {
  const { t } = useLocale();
  const { open, root, trigger, toggle, dismiss } = useDismissiblePopover();
  const queryClient = useQueryClient();
  const query = useQuery({
    queryKey: ["models", "availability"],
    queryFn: ({ signal }) => client.modelAvailability(signal),
    enabled: open,
    staleTime: 30_000,
  });
  const mutation = useMutation({
    mutationFn: ({ provider, model }: { provider: string; model: string }) =>
      client.selectModelRoute(route, {
        version: "model_route_control.v1", provider, model,
      }),
    onSuccess: () => {
      dismiss();
      void queryClient.invalidateQueries({ queryKey: ["models", "availability"] });
    },
  });
  const selected = query.data?.routes.find((candidate) => candidate.name === route);
  const refresh = async () => {
    if (mutation.isPending || query.isFetching) return;
    trigger.current?.focus({ preventScroll: true });
    const result = await query.refetch();
    if (!result.isError) mutation.reset();
  };
  const options = useMemo(() => query.data?.providers
    .filter((provider) => provider.status === "available")
    .flatMap((provider) => provider.models.map((model) => ({ provider: provider.name, model }))) ?? [],
  [query.data]);
  const label = selected ? selected.model : route || t("模型", "Model");
  return <div className="composer-popover-root" ref={root}>
    <button aria-expanded={open} aria-haspopup="menu"
      aria-label={t(`选择模型，当前 ${label}`, `Select model, current ${label}`)} className="composer-model-button"
      onClick={toggle} ref={trigger} title={t(`模型路由：${route}`, `Model route: ${route}`)} type="button">
      {query.isFetching || mutation.isPending
        ? <LoaderCircle aria-hidden="true" className="spin" size={14} /> : null}
      <span>{label}</span><ChevronDown aria-hidden="true" size={14} />
    </button>
    {open && <div aria-label={t("选择模型", "Select model")} className="composer-popover composer-model-popover" role="menu">
      <span className="composer-popover-heading">{t("模型", "Model")} · {route}</span>
      {query.isLoading && <small className="composer-popover-note">{t("正在读取可用模型...", "Loading available models...")}</small>}
      {query.isError && <small className="composer-popover-error">{t("模型列表读取失败，请重新读取。", "Model list could not be loaded. Refresh it to continue.")}</small>}
      {options.map((option) => {
        const active = selected?.provider === option.provider && selected.model === option.model;
        return <button disabled={!client.hasModelControl || mutation.isPending || query.isFetching}
          key={`${option.provider}/${option.model}`}
          onClick={() => { trigger.current?.focus({ preventScroll: true }); mutation.mutate(option); }} role="menuitemradio"
          aria-checked={active} type="button">
          <span><strong>{option.model}</strong><small>{option.provider}</small></span>
          {active && <Check aria-hidden="true" size={15} />}
        </button>;
      })}
      {!query.isLoading && !query.isError && options.length === 0 &&
        <small className="composer-popover-note">{t("到模型设置中连接一个供应商，验证通过后在这里选择模型。", "Connect and verify a provider in model settings, then select a model here.")}</small>}
      {!client.hasModelControl && <small className="composer-popover-note">{t("当前可查看模型。切换模型需要服务启用模型管理功能。", "You can view models here. Switching requires model management to be enabled on the service.")}</small>}
      {mutation.isError && <small className="composer-popover-error">{t("模型切换结果需要确认，请重新读取当前状态。", "Refresh the current model to confirm the switch result.")}</small>}
      {(query.isError || mutation.isError) && <button disabled={query.isFetching || mutation.isPending} onClick={() => void refresh()} role="menuitem" type="button">
        {t("重新读取模型", "Refresh models")}</button>}
    </div>}
  </div>;
}

function ReasoningPicker() {
  const { t } = useLocale();
  const { open, root, trigger, toggle, dismiss } = useDismissiblePopover();
  return <div className="composer-popover-root reasoning-picker" ref={root}>
    <button aria-expanded={open} aria-haspopup="menu" aria-label={t("推理强度，当前标准", "Reasoning effort, standard")}
      className="composer-reasoning-button"
      onClick={toggle} ref={trigger} title={t("推理强度", "Reasoning effort")} type="button">
      <BrainCircuit aria-hidden="true" size={14} /><span>{t("标准", "Standard")}</span><ChevronDown aria-hidden="true" size={14} />
    </button>
    {open && <div aria-label={t("推理强度", "Reasoning effort")} className="composer-popover composer-reasoning-popover" role="menu">
      <span className="composer-popover-heading">{t("推理强度", "Reasoning effort")}</span>
      <button aria-checked="true" onClick={dismiss} role="menuitemradio" type="button"><span><strong>{t("标准", "Standard")}</strong>
        <small>{t("沿用当前连接的推理配置", "Use the reasoning configuration of this connection")}</small></span><Check aria-hidden="true" size={15} /></button>
      <button disabled role="menuitemradio" title={t("推理强度沿用当前连接配置", "Reasoning effort follows this connection's configuration")} type="button">
        <span><strong>{t("高", "High")}</strong><small>{t("待 Provider 适配", "Provider support pending")}</small></span></button>
      <button disabled role="menuitemradio" title={t("推理强度沿用当前连接配置", "Reasoning effort follows this connection's configuration")} type="button">
        <span><strong>{t("最高", "Maximum")}</strong><small>{t("待 Provider 适配", "Provider support pending")}</small></span></button>
    </div>}
  </div>;
}

function useDismissiblePopover() {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const dismiss = useCallback(() => {
    if (root.current?.contains(document.activeElement)) trigger.current?.focus({ preventScroll: true });
    setOpen(false);
  }, []);
  useEffect(() => {
    if (!open) return;
    const outside = (event: Event) => {
      if (!root.current?.contains(event.target as Node)) setOpen(false);
    };
    const keyboard = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented || event.isComposing || event.keyCode === 229) return;
      event.preventDefault();
      dismiss();
    };
    document.addEventListener("mousedown", outside);
    document.addEventListener("focusin", outside);
    window.addEventListener("keydown", keyboard);
    return () => {
      document.removeEventListener("mousedown", outside);
      document.removeEventListener("focusin", outside);
      window.removeEventListener("keydown", keyboard);
    };
  }, [open, dismiss]);
  return { open, root, trigger, toggle: () => setOpen((current) => !current), dismiss };
}

function formatTokens(value: number, locale: "zh-CN" | "en-US"): string {
  const unit = locale === "zh-CN" ? "令牌" : "tokens";
  if (value >= 1000) return `${Math.round(value / 100) / 10}k ${unit}`;
  return `${value} ${unit}`;
}
