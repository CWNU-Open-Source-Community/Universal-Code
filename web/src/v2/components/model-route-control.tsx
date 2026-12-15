import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, ChevronDown, ChevronLeft, ChevronRight, CircleAlert,
  LoaderCircle, RefreshCw, RotateCcw, Settings } from "lucide-react";
import type { APIClient } from "../../api/client";
import { useLocale } from "../../lib/locale";
import { useChatShortcuts } from "../chat-preferences";
import { modelDisplayName, useConversationModels } from "../conversation-models";
import { moveMenuFocus } from "../menu-focus";
import type { AvailableModelRouteCollectionView, AvailableModelRouteView,
  ProviderModelDiscoveryView, ThreadModelRouteView } from "../../api/types";

export type V2AvailableModelRoute = AvailableModelRouteView;
export type V2ModelRouteCatalog = AvailableModelRouteCollectionView;
export type V2ThreadModelRoute = ThreadModelRouteView;

export type V2PendingModelRoute = Pick<V2ThreadModelRoute, "provider" | "model" | "reasoning_effort">;

function effortLabel(effort: string, t: ReturnType<typeof useLocale>["t"]): string {
  switch (effort) {
    case "": return t("随模型", "Model default");
    case "none": return t("关闭", "Off");
    case "minimal": return t("最低", "Minimal");
    case "low": return t("低", "Low");
    case "medium": return t("中", "Medium");
    case "high": return t("高", "High");
    case "xhigh": return t("超高", "Extra high");
    case "max": return t("最高", "Max");
    default: return effort;
  }
}

function effortCheckStatus(source: ProviderModelDiscoveryView["reasoning_source"], probe: boolean,
  hasLevels: boolean, t: ReturnType<typeof useLocale>["t"]): string {
  if (!source) return "";
  if (source === "unknown") return probe
    ? t("未能确认可用档位。", "No levels could be confirmed.")
    : t("供应商目录未列出推理档位。", "The provider catalog does not list reasoning levels.");
  if (source === "unsupported" || !hasLevels) {
    return t("当前连接不支持调节推理强度。", "This connection does not support adjustable reasoning effort.");
  }
  return t("已更新可用档位。", "Available levels updated.");
}

const knownProviderNames: Record<string, string> = {
  "official-anthropic": "Claude",
  "official-openai": "OpenAI",
  "official-deepseek": "DeepSeek",
  "official-google-gemini": "Gemini",
  "official-xai": "Grok",
  "official-minimax": "MiniMax",
  "official-mimo": "MiMo",
  "official-kimi": "Kimi",
  "official-kimi-coding": "Kimi for Coding",
  "opencode-go": "OpenCode Go",
  "github-copilot": "GitHub Copilot",
};

function unavailableReason(route: V2AvailableModelRoute, t: ReturnType<typeof useLocale>["t"]): string {
  const reason = route.unavailable_reason.trim();
  const reasons: Record<string, string> = {
    provider_disabled: t("供应商已停用", "Provider disabled"),
    credential_not_configured: t("API Key 尚未配置", "API key not configured"),
    invalid_configuration: t("供应商配置无效，请检查端点和高级 JSON", "Invalid provider configuration. Check the endpoint and advanced JSON."),
    provider_unavailable: t("供应商当前不可用", "Provider currently unavailable"),
    harness_qualification_required: t("Harness 尚未通过能力验证", "Harness capability verification pending"),
    not_configured: t("尚未完成 Harness 能力验证", "Harness capability verification incomplete"),
    protocol_mismatch: t("API 协议与 Harness 不兼容", "API protocol is incompatible with the harness"),
    auth_failed: t("API Key 验证失败", "API key verification failed"),
    network_failed: t("无法连接模型供应商", "Unable to connect to model provider"),
    rate_limit: t("供应商正在限流，请稍后重试", "Provider rate limit reached. Try again later."),
    capacity: t("供应商额度或容量不足，请检查账单或服务状态", "Provider quota or capacity is insufficient. Check billing or service status."),
    model_unsupported: t("供应商不支持该模型", "Provider does not support this model"),
    unavailable: t("Harness 可用性尚未确认", "Harness availability is unconfirmed"),
  };
  if (reason) return reasons[reason] ?? t("当前路由不可用，请检查供应商配置", "Current route unavailable. Check provider configuration.");
  if (!route.enabled) return t("供应商已停用", "Provider disabled");
  if (!["configured", "not_required"].includes(route.credential_status)) return t("API Key 尚未配置", "API key not configured");
  if (!route.harness_ready) return t("Harness 尚未通过能力验证", "Harness capability verification pending");
  if (!["available", "trusted_builtin", "verified"].includes(route.qualification_status)) {
    return reasons[route.qualification_status] ?? t("当前模型尚未完成能力验证", "Model capability verification incomplete");
  }
  return t("当前路由不可用", "Current route unavailable");
}

export function V2ModelRouteControl({ client, threadID, pendingRoute, runActive = false,
  onManageModels, onPendingRouteChange }: {
  client: APIClient;
  threadID: string;
  pendingRoute?: V2PendingModelRoute | null;
  runActive?: boolean;
  onManageModels: (prepareForDraft?: boolean) => void;
  onPendingRouteChange?: (route: V2PendingModelRoute | null) => void;
}) {
  const { t } = useLocale();
  const catalogAvailable = Boolean(client.hasModelControl);
  const routeControlAvailable = catalogAvailable && (threadID
    ? true
    : typeof onPendingRouteChange === "function");
  const queryClient = useQueryClient();
  const [level, setLevel] = useState<"closed" | "settings" | "models" | "effort">("closed");
  const [nextRunNotice, setNextRunNotice] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const effortButtonRef = useRef<HTMLButtonElement>(null);
  const checkButtonRef = useRef<HTMLButtonElement>(null);
  const probeButtonRef = useRef<HTMLButtonElement>(null);
  const probeNoticeID = useId();
  const previousLevel = useRef(level);
  const open = level !== "closed";
  const pendingFocusOriginRef = useRef<HTMLElement | null>(null);
  const routeKey = ["v2", "thread", threadID, "model-route"] as const;

  useChatShortcuts({ modelPicker: () => {
    if (!routeControlAvailable || rootRef.current?.closest("[inert]")) return false;
    setLevel("models");
  } });

  const closeMenu = () => {
    // Restore before removing the focused menu item. A later animation frame
    // could steal focus from a composer the operator has already returned to.
    // Async route completion must likewise respect focus outside this control.
    const active = document.activeElement;
    const origin = pendingFocusOriginRef.current;
    // Cache/mutation notification may re-enable the original item before this
    // callback. Its recorded focus ownership survives that DOM state change.
    const pendingMenuLostFocus = active === document.body && origin && rootRef.current?.contains(origin);
    pendingFocusOriginRef.current = null;
    if (rootRef.current?.contains(active) || pendingMenuLostFocus) triggerRef.current?.focus();
    setLevel("closed");
  };

  const routeQuery = useQuery({
    queryKey: routeKey,
    queryFn: ({ signal }) => client.threadModelRoute(threadID, signal),
    enabled: routeControlAvailable && Boolean(threadID),
    staleTime: 15_000,
  });
  const { catalog: catalogQuery, selectable, defaultModel: fallback } = useConversationModels(client,
    routeControlAvailable && (level !== "closed" || (!threadID && !pendingRoute)));
  const mutation = useMutation({
    mutationFn: (route: V2PendingModelRoute | null) => client.selectThreadModelRoute(threadID, {
      version: "thread_model_route_control.v1", action: route ? "select" : "reset",
      ...route, operation_key: globalThis.crypto.randomUUID(), requested_by: "desktop-ui",
    }),
    onSuccess: (route) => {
      queryClient.setQueryData(routeKey, route);
      setNextRunNotice(runActive && route.applies_to === "next_run");
      closeMenu();
    },
  });

  useLayoutEffect(() => {
    if (!mutation.isError) return;
    // A disabled choice may lose focus while saving. Wait until it is enabled again.
    const origin = pendingFocusOriginRef.current;
    pendingFocusOriginRef.current = null;
    if (document.activeElement === document.body && origin && rootRef.current?.contains(origin)) origin.focus();
  }, [mutation.isError]);

  useEffect(() => {
    if (!runActive) setNextRunNotice(false);
  }, [runActive]);

  useEffect(() => {
    if (level === "closed") return;
    const outside = (event: MouseEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) {
        pendingFocusOriginRef.current = null;
        setLevel("closed");
      }
    };
    const keyboard = (event: globalThis.KeyboardEvent) => {
      if (event.key !== "Escape") return;
      event.preventDefault();
      closeMenu();
    };
    const focusOutside = (event: FocusEvent) => {
      if (event.target !== document.body && !rootRef.current?.contains(event.target as Node)) {
        pendingFocusOriginRef.current = null;
      }
    };
    document.addEventListener("mousedown", outside);
    document.addEventListener("focusin", focusOutside);
    window.addEventListener("keydown", keyboard);
    return () => {
      document.removeEventListener("mousedown", outside);
      document.removeEventListener("focusin", focusOutside);
      window.removeEventListener("keydown", keyboard);
    };
  }, [level]);

  useLayoutEffect(() => {
    const menu = menuRef.current;
    if (!open || !menu) return;
    // The composer is centered on a new thread and bottom-aligned in a conversation.
    // Its footer becomes the positioning parent at compact widths.
    const surface = menu.closest(".v2-product-surface");
    const composer = menu.closest(".v2-composer-dock");
    const position = () => {
      const anchor = menu.offsetParent?.getBoundingClientRect();
      if (!anchor) return;
      const bounds = surface?.getBoundingClientRect();
      const above = anchor.top - Math.max(0, bounds?.top ?? 0);
      const below = Math.min(window.innerHeight, bounds?.bottom ?? window.innerHeight) - anchor.bottom;
      const flip = above < 190 && below > above;
      menu.toggleAttribute("data-below", flip);
      // Allow for the trigger gap, edge inset and the popover's own border.
      const border = menu.offsetHeight - menu.clientHeight;
      const room = (flip ? below : above) - 16 - border;
      menu.style.setProperty("--v2-route-room", `${Math.max(0, room)}px`);
    };
    position();
    const observer = typeof ResizeObserver === "function" ? new ResizeObserver(position) : null;
    if (composer) observer?.observe(composer);
    if (surface) observer?.observe(surface);
    const scroller = menu.closest(".v2-new-conversation");
    scroller?.addEventListener("scroll", position);
    window.addEventListener("resize", position);
    return () => {
      observer?.disconnect();
      scroller?.removeEventListener("scroll", position);
      window.removeEventListener("resize", position);
    };
  }, [open]);

  useLayoutEffect(() => {
    const menu = menuRef.current;
    const returningFromEffort = previousLevel.current === "effort" && level === "settings";
    previousLevel.current = level;
    const selected = level === "effort"
      ? menu?.querySelector<HTMLButtonElement>('[aria-checked="true"]:not(:disabled)')
      : returningFromEffort && !effortButtonRef.current?.disabled ? effortButtonRef.current : null;
    (selected ?? menu?.querySelector<HTMLButtonElement>('[role^="menuitem"]:not(:disabled)'))?.focus();
  }, [level]);

  const groups = useMemo(() => {
    const grouped = new Map<string, { name: string; routes: V2AvailableModelRoute[] }>();
    for (const route of catalogQuery.data?.routes ?? []) {
      const existing = grouped.get(route.provider_id);
      if (existing) existing.routes.push(route);
      else grouped.set(route.provider_id, { name: route.provider_name || route.provider_id, routes: [route] });
    }
    return [...grouped.entries()].map(([id, value]) => ({ id, ...value }));
  }, [catalogQuery.data?.routes]);
  const hasSelectableRoutes = selectable.length > 0;
  const current: (V2PendingModelRoute & { source: string }) | undefined = threadID ? routeQuery.data
    : pendingRoute ? { ...pendingRoute, source: "composer_override" }
      : fallback ? { provider: fallback.provider_id, model: fallback.model, source: "default" } : undefined;
  const label = current?.model || (routeQuery.isLoading ? t("正在读取模型", "Loading model") : t("模型", "Model"));
  const currentRoute = catalogQuery.data?.routes.find((route) =>
    route.provider_id === current?.provider && route.model === current.model);
  const providerLabel = current ? currentRoute?.provider_name ||
    knownProviderNames[current.provider] || current.provider : "";
  const effort = current?.reasoning_effort ?? "";
  const efforts = currentRoute?.reasoning_efforts ?? [];
  const editable = routeControlAvailable && currentRoute?.selectable && !mutation.isPending;
  const canCheck = editable && currentRoute.reasoning_discovery === true &&
    client.hasProviderDefinitions && typeof client.discoverProviderModels === "function";
  const canSetEffort = editable && !catalogQuery.isError && (efforts.length > 0 || !!effort);
  const discovery = useMutation({
    mutationKey: ["v2", "models", "reasoning", currentRoute?.provider_id, currentRoute?.model, currentRoute?.definition_revision],
    retry: false,
    mutationFn: async ({ route, probe }: { route: V2AvailableModelRoute; probe: boolean }) => {
      const result = await client.discoverProviderModels({
        version: "provider_model_discovery.v1", provider_id: route.provider_id, reasoning_model: route.model,
        confirm_discovery: true, ...(probe ? { confirm_effort_probe: true } : {}),
      });
      // The route catalog applies the transport's support rules to upstream levels.
      await catalogQuery.refetch({ throwOnError: true });
      return result.reasoning_source;
    },
    onSettled: () => {
      if (document.activeElement === probeButtonRef.current) checkButtonRef.current?.focus();
    },
  });
  const checkEffort = (probe: boolean) => {
    if (!canCheck || !currentRoute || discovery.isPending) return;
    discovery.mutate({ route: currentRoute, probe });
  };
  const probing = discovery.variables?.probe === true;
  const showProbe = probing ? discovery.isPending : discovery.data === "unknown";
  const detectionStatus = effortCheckStatus(discovery.data, probing, efforts.length > 0, t);
  const effortTitle = t("推理强度", "Reasoning effort");
  const effortValue = effortLabel(effort, t);
  const triggerLabel = modelDisplayName(label);
  const routeDescription = t(`${providerLabel || "默认"} · ${label}；推理强度：${effortValue}`,
    `${providerLabel || "Default"} · ${label}; Reasoning effort: ${effortValue}`);
  const selectRoute = (route: V2AvailableModelRoute | null, nextEffort = effort) => {
    const selection = route ? {
      provider: route.provider_id, model: route.model,
      ...(nextEffort && route.reasoning_efforts?.includes(nextEffort) ? { reasoning_effort: nextEffort } : {}),
    } : null;
    if (!threadID) {
      onPendingRouteChange?.(selection);
      closeMenu();
      return;
    }
    pendingFocusOriginRef.current = rootRef.current?.contains(document.activeElement)
      ? document.activeElement as HTMLElement : null;
    mutation.mutate(selection);
  };
  const closeForNavigation = () => {
    pendingFocusOriginRef.current = null;
    setLevel("closed");
    onManageModels(!threadID && catalogQuery.isSuccess && !hasSelectableRoutes);
  };
  const updateError = mutation.isError && <p className="v2-model-route-error" role="alert">
    <CircleAlert aria-hidden="true" size={14} />{mutation.error instanceof Error
      ? mutation.error.message : t("模型路由更新失败", "Failed to update model route")}</p>;

  return <div className="v2-model-route-control" ref={rootRef}>
    <button aria-expanded={level !== "closed"} aria-haspopup="menu"
      aria-label={t(`模型路由，当前 ${routeDescription}`, `Model route, current ${routeDescription}`)} className="v2-model-route-trigger"
      disabled={!routeControlAvailable} onClick={() => setLevel((currentLevel) =>
        currentLevel === "closed" ? "settings" : "closed")} ref={triggerRef}
      title={routeControlAvailable ? routeDescription : t("当前启动未开放模型路由控制", "Model route control is unavailable in this launch")}
      type="button">
      {(routeQuery.isFetching || mutation.isPending) && <LoaderCircle aria-hidden="true" className="spin" size={14} />}
      <span>{triggerLabel}</span>{nextRunNotice && <em>{t("下一轮", "Next turn")}</em>}
      <ChevronDown aria-hidden="true" size={14} />
    </button>

    {open && <div ref={menuRef} className="v2-model-route-popover" role="menu"
      aria-label={level === "settings" ? t("模型与响应设置", "Model and response settings")
        : level === "effort" ? effortTitle : t("选择模型路由", "Select model route")}
      onKeyDown={(event) => {
        if (level !== "settings" && event.key === "ArrowLeft") {
          event.preventDefault();
          setLevel("settings");
          return;
        }
        moveMenuFocus(event);
      }}>
      {level === "settings" ? <div key="settings" className="v2-model-route-settings">
        {current && <dl className="v2-model-route-current" aria-label={t("当前模型完整路由", "Full current model route")}>
          <div><dt>{t("供应商", "Provider")}</dt><dd>{providerLabel}{providerLabel !== current.provider ? `（${current.provider}）` : ""}</dd></div>
          <div><dt>{t("模型 ID", "Model ID")}</dt><dd><code>{current.model}</code></dd></div>
        </dl>}
        <button onClick={() => setLevel("models")} onKeyDown={(event) => {
          if (event.key === "ArrowRight") { event.preventDefault(); setLevel("models"); }
        }} role="menuitem" type="button">
          <span>{t("模型", "Model")}</span><strong title={routeDescription}>{triggerLabel}</strong><ChevronRight aria-hidden="true" size={15} />
        </button>
        <button ref={effortButtonRef} disabled={!canSetEffort && !canCheck} role="menuitem" type="button"
          aria-haspopup="menu" onClick={() => setLevel("effort")} onKeyDown={(event) => {
            if (event.key === "ArrowRight") { event.preventDefault(); setLevel("effort"); }
          }}>
          <span>{effortTitle}</span><strong>{effortValue}</strong><ChevronRight aria-hidden="true" size={15} />
        </button>
        <button disabled role="menuitem" title={t("速度由当前模型路由决定", "Speed is determined by the current model route")} type="button">
          <span>{t("速度", "Speed")}</span><strong>{t("自动", "Automatic")}</strong><ChevronRight aria-hidden="true" size={15} />
        </button>
        <i aria-hidden="true" />
        <button disabled={mutation.isPending || !current || (current.source === "default" && !effort)}
          onClick={() => selectRoute(null)} role="menuitem" type="button">
          <RotateCcw aria-hidden="true" size={15} /><span>{t("重置为默认设置", "Reset to defaults")}</span>
        </button>
        {nextRunNotice && <p className="v2-model-route-notice">{t("新设置将在下一轮生效。", "Changes apply next turn.")}</p>}
        {updateError}
      </div> : <div key={level} className="v2-model-route-list">
        <header><button aria-label={t("返回模型设置", "Back to model settings")} onClick={() => setLevel("settings")}
          role="menuitem" type="button"><ChevronLeft aria-hidden="true" size={16} /></button>
          <strong>{level === "effort" ? effortTitle : t("模型", "Model")}</strong></header>
        {level === "effort" ? <div className="v2-model-route-scroll">
          <section>
            {["", ...efforts].map((value) => <button key={value} type="button"
              role="menuitemradio" aria-checked={value === effort} disabled={!editable || catalogQuery.isError || discovery.isPending}
              onClick={() => value === effort ? closeMenu() : currentRoute && selectRoute(currentRoute, value)}>
              <span><strong>{effortLabel(value, t)}</strong></span>
              {value === effort && <Check aria-hidden="true" size={16} />}
            </button>)}
          </section>
          {canCheck && <section>
            <button type="button" role="menuitem" ref={checkButtonRef} onClick={() => checkEffort(false)}
              aria-disabled={discovery.isPending} aria-busy={discovery.isPending && !probing}>
              <span><strong>{discovery.isPending && !probing ? t("正在检测…", "Checking…")
                : t("检测可用档位", "Check available levels")}</strong></span>
              {discovery.isPending && !probing ? <LoaderCircle className="spin" aria-hidden="true" size={15} />
                : <RefreshCw aria-hidden="true" size={15} />}
            </button>
            {discovery.isError && <p className="v2-model-route-error" role="alert">
              {t("检测失败，请重试。", "Could not check reasoning levels. Try again.")}</p>}
            {detectionStatus && <p className="v2-model-route-notice" role="status">{detectionStatus}</p>}
            {showProbe && <button type="button" role="menuitem" ref={probeButtonRef} onClick={() => checkEffort(true)}
              aria-disabled={discovery.isPending} aria-busy={discovery.isPending} aria-describedby={probeNoticeID}
              aria-label={t("测试兼容性", "Test compatibility")}>
              <span><strong>{discovery.isPending ? t("正在测试…", "Testing…") : t("测试兼容性", "Test compatibility")}</strong>
                <small id={probeNoticeID}>{t("最多发送 1 次简短请求，可能计费。", "Sends up to one short request. Charges may apply.")}</small></span>
              {discovery.isPending && <LoaderCircle className="spin" aria-hidden="true" size={15} />}
            </button>}
          </section>}
        </div> : <div className="v2-model-route-scroll">
          {catalogQuery.isLoading && <p className="v2-model-route-empty">
            <LoaderCircle aria-hidden="true" className="spin" size={15} />{t("正在读取可用模型…", "Loading available models…")}</p>}
          {catalogQuery.isError && <p className="v2-model-route-error" role="alert">
            <CircleAlert aria-hidden="true" size={14} />{t("模型列表暂时不可用", "Model list temporarily unavailable")}</p>}
          {!catalogQuery.isLoading && !catalogQuery.isError && groups.length === 0 &&
            <p className="v2-model-route-empty">{t("还没有可用模型。请先配置供应商和 API Key。", "No models available yet. Configure a provider and API key first.")}</p>}
          {groups.map((group) => <section aria-label={group.name} key={group.id}>
            <h3>{group.name}</h3>
            {group.routes.map((route) => {
              const selected = current?.provider === route.provider_id && current.model === route.model;
              const reason = route.selectable ? "" : unavailableReason(route, t);
              return <button aria-checked={selected} disabled={!route.selectable || mutation.isPending}
                key={`${route.provider_id}\u0000${route.model}`}
                onClick={() => selectRoute(route)}
                role="menuitemradio" title={reason || `${group.name} · ${route.model}`} type="button">
                <span><strong>{route.model}</strong>{reason && <small>{reason}</small>}</span>
                {selected && <Check aria-hidden="true" size={16} />}
              </button>;
            })}
          </section>)}
        </div>}
        {(level === "models" || mutation.isError) && <footer>
          {updateError}
          {level === "models" && <button onClick={closeForNavigation} role="menuitem" type="button">
            <Settings aria-hidden="true" size={15} /><span>{hasSelectableRoutes ? t("管理模型供应商…", "Manage model providers…") : t("添加模型供应商", "Add model provider")}</span>
          </button>}
        </footer>}
      </div>}
    </div>}
  </div>;
}
