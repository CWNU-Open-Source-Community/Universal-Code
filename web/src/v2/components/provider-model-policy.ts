import type { LocaleText } from "../../lib/locale";
import { isReasoningEffortList } from "../../api/client";
import type { DiscoveredProviderModelView } from "../../api/types";

export const providerModelLimit = 128;

export type ProviderModelPolicy = {
  window_tokens: number;
  default_output_tokens: number;
  max_output_tokens: number;
};

const fallbackPolicy: ProviderModelPolicy = {
  window_tokens: 32768, default_output_tokens: 1024, max_output_tokens: 4096,
};

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

type CatalogLimit = Omit<DiscoveredProviderModelView, "display_name" | "reasoning_unsupported">;
type CatalogSnapshot = { endpoint_url: string; transport: string; models: CatalogLimit[] };

function tokenLimit(value: unknown, maximum: number): value is number {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= 1 && value <= maximum;
}

function catalogShape(value: unknown): value is CatalogSnapshot {
  return record(value) && Object.keys(value).length === 3 && typeof value.endpoint_url === "string" &&
    typeof value.transport === "string" && ["openai_chat_completions", "openai_responses", "anthropic_messages"].includes(value.transport) &&
    Array.isArray(value.models) && value.models.length > 0 && value.models.length <= providerModelLimit &&
    value.models.every((entry) => record(entry) && typeof entry.id === "string" && entry.id.length > 0 &&
      Object.keys(entry).every((key) => ["id", "input_token_limit", "output_token_limit", "reasoning_efforts"].includes(key)) &&
      (entry.input_token_limit !== undefined || entry.output_token_limit !== undefined || entry.reasoning_efforts !== undefined) &&
      (entry.output_token_limit === undefined || tokenLimit(entry.output_token_limit, 1000000)) &&
      (entry.input_token_limit === undefined || tokenLimit(entry.input_token_limit, 2097152)) &&
      (entry.reasoning_efforts === undefined || (Array.isArray(entry.reasoning_efforts) && entry.reasoning_efforts.length === 0) ||
        isReasoningEffortList(entry.reasoning_efforts))) &&
    new Set(value.models.map((entry) => entry.id)).size === value.models.length;
}

/** Only a confirmed discovery can populate this snapshot. Retain omitted
 * models on partial pages, and replace the limits of returned models. */
export function withProviderCatalogLimits(config: Record<string, unknown>, endpointURL: string, transport: string,
  models: string[], discovered: readonly DiscoveredProviderModelView[]): Record<string, unknown> {
  const previous = config.model_catalog_limits;
  if (previous !== undefined && !catalogShape(previous)) return config;
  const endpoint = endpointURL.trim();
  const matching = previous?.endpoint_url === endpoint && previous.transport === transport;
  const active = new Set(providerModelGroups(models, config).map(({ wireModel }) => wireModel));
  const limits = new Map<string, CatalogLimit>();
  if (matching) {
    for (const entry of previous.models) if (active.has(entry.id)) limits.set(entry.id, entry);
  }
  for (const { id, input_token_limit, output_token_limit, reasoning_efforts, reasoning_unsupported } of discovered) {
    if (!active.has(id)) continue;
    const entry: CatalogLimit = { id };
    if (tokenLimit(output_token_limit, 1000000)) entry.output_token_limit = output_token_limit;
    if (tokenLimit(input_token_limit, 2097152)) entry.input_token_limit = input_token_limit;
    if (reasoning_unsupported) entry.reasoning_efforts = [];
    else if (isReasoningEffortList(reasoning_efforts)) entry.reasoning_efforts = reasoning_efforts;
    if (entry.input_token_limit === undefined && entry.output_token_limit === undefined && entry.reasoning_efforts === undefined) {
      limits.delete(id);
      continue;
    }
    limits.set(id, entry);
  }
  if (!matching && !limits.size) return config;
  const updated = { ...config };
  if (limits.size) updated.model_catalog_limits = { endpoint_url: endpoint, transport, models: [...limits.values()] };
  else delete updated.model_catalog_limits;
  return updated;
}

export function policyShape(value: unknown): value is ProviderModelPolicy {
  return record(value) && Object.keys(value).length === 3 &&
    ["window_tokens", "default_output_tokens", "max_output_tokens"].every((key) => typeof value[key] === "number");
}

export function providerModelPolicyError(config: Record<string, unknown>, t: LocaleText = (chinese) => chinese): string | undefined {
  if (config.model_catalog_limits !== undefined && !catalogShape(config.model_catalog_limits)) {
    return t("高级 JSON 中的 model_catalog_limits 无效。请修正或移除此项后重新获取模型。", "Invalid model_catalog_limits in advanced JSON. Fix or remove it before fetching models again.");
  }
  const policies = config.model_context_windows;
  if (policies === undefined) return;
  if (!record(policies) || Object.keys(policies).length === 0 || Object.keys(policies).length > providerModelLimit) {
    return t("高级 JSON 中的 model_context_windows 必须包含 1–128 个模型策略；原内容已保留。", "model_context_windows in advanced JSON must contain 1–128 model policies. Original content is preserved.");
  }
  for (const [model, policy] of Object.entries(policies)) {
    if (!policyShape(policy)) return t(`模型“${model}”的输出策略含缺失或未知字段；请在高级 JSON 中修正，原内容已保留。`, `Output policy for "${model}" has missing or unknown fields. Correct advanced JSON; original content is preserved.`);
    if (!Object.values(policy).every(Number.isSafeInteger)) return t(`模型“${model}”的 token 数必须为整数。`, `Token counts for "${model}" must be integers.`);
    if (policy.window_tokens < 4096 || policy.window_tokens > 2097152) return t(`模型“${model}”的上下文窗口须为 4096–2097152 token。`, `The context window for "${model}" must be 4096–2097152 tokens.`);
    if (policy.default_output_tokens < 1 || policy.max_output_tokens < policy.default_output_tokens) return t(`模型“${model}”的默认输出须至少为 1，且不能大于单次输出上限。`, `Default output for "${model}" must be at least 1 and no greater than the per-request output limit.`);
    if (policy.max_output_tokens > 1000000 || policy.max_output_tokens >= policy.window_tokens - 1024) {
      return t(`模型“${model}”的单次输出上限须不超过 1000000，并小于上下文窗口减去 1024 token 的安全余量。`, `The output limit for "${model}" must be at most 1000000 and below the context window minus a 1024-token safety margin.`);
    }
  }
}

export function providerModelGroups(models: string[], config: Record<string, unknown>): { wireModel: string; aliases: string[] }[] {
  const mapping = record(config.model_mapping) ? config.model_mapping : {};
  const groups = new Map<string, string[]>();
  for (const model of models) {
    const mapped = mapping[model];
    const wireModel = typeof mapped === "string" && mapped.trim() ? mapped : model;
    groups.set(wireModel, [...(groups.get(wireModel) ?? []), model]);
  }
  return [...groups].map(([wireModel, aliases]) => ({ wireModel, aliases }));
}

export function providerPolicyControlsError(config: Record<string, unknown>, t: LocaleText = (chinese) => chinese): string | undefined {
  if (config.model_mapping !== undefined && (!record(config.model_mapping) ||
    Object.values(config.model_mapping).some((value) => typeof value !== "string" || value.trim() === "" || value.trim() !== value))) {
    return t("先修正高级 JSON 中的 model_mapping，再设置实际模型的输出策略。", "Fix model_mapping in advanced JSON before configuring model output policies.");
  }
  if (config.model_context_windows !== undefined && !record(config.model_context_windows)) {
    return t("先修正高级 JSON 中的 model_context_windows；原内容已保留。", "Fix model_context_windows in advanced JSON first. Original content is preserved.");
  }
}

export function withProviderModelPolicy(config: Record<string, unknown>, wireModel: string, policy: ProviderModelPolicy | null): Record<string, unknown> {
  const existing = record(config.model_context_windows) ? config.model_context_windows : {};
  const policies = policy ? { ...existing, [wireModel]: policy } : { ...existing };
  if (!policy) delete policies[wireModel];
  const next = { ...config };
  if (Object.keys(policies).length) next.model_context_windows = policies;
  else delete next.model_context_windows;
  return next;
}

/** Mirrors the runtime's endpoint-bound limits without sending a request. */
export function inheritedProviderModelPolicy(endpointURL: string, transport: string, wireModel: string, config: Record<string, unknown>): {
  policy: ProviderModelPolicy; source: "known" | "fallback" | "catalog"; reportedOutput?: number; reportedInput?: number;
} {
  const { localCap, ...inherited } = knownProviderModelPolicy(endpointURL, transport, wireModel, config);
  const snapshot = config.model_catalog_limits;
  if (!catalogShape(snapshot) || snapshot.endpoint_url !== endpointURL.trim() || snapshot.transport !== transport) return inherited;
  const catalog = snapshot.models.find((entry) => entry.id === wireModel);
  if (!catalog) return inherited;
  const output = catalog.output_token_limit;
  const input = catalog.input_token_limit && catalog.input_token_limit >= 4096 ? catalog.input_token_limit : undefined;
  if (!output && !input) return inherited;
  let window = inherited.policy.window_tokens;
  if (input !== undefined) window = localCap || !output ? Math.min(input, window) : input;
  const maximum = Math.min(output ?? inherited.policy.max_output_tokens, window - 1025);
  return { source: output ? "catalog" : inherited.source, reportedInput: input,
    reportedOutput: output ?? (inherited.source === "known" ? inherited.policy.max_output_tokens : undefined), policy: { window_tokens: window,
    default_output_tokens: Math.min(maximum, inherited.policy.default_output_tokens), max_output_tokens: maximum } };
}

function knownProviderModelPolicy(endpointURL: string, transport: string, wireModel: string, config: Record<string, unknown>): {
  policy: ProviderModelPolicy; source: "known" | "fallback"; localCap?: boolean;
} {
  const fallback = { policy: { ...fallbackPolicy }, source: "fallback" as const };
  let endpoint: URL;
  try { endpoint = new URL(endpointURL); } catch { return fallback; }
  if (endpoint.protocol !== "https:" || endpoint.port !== "" && endpoint.port !== "443" || endpoint.username || endpoint.password || endpoint.search || endpoint.hash) return fallback;
  // Go's runtime preserves dot segments instead of applying the browser URL
  // parser's path normalization. Compare the same decoded original path.
  let path: string;
  try { path = decodeURIComponent(endpointURL.trim().replace(/^[a-z]+:\/\/[^/]*/iu, "")).replace(/\/+$/u, ""); }
  catch { return fallback; }
  if (endpoint.hostname === "api.openai.com" &&
    ((transport === "openai_responses" && ["", "/v1", "/v1/responses"].includes(path)) ||
      (transport === "openai_chat_completions" && ["", "/v1", "/v1/chat/completions"].includes(path))) &&
    ["gpt-6-astra", "gpt-6.1-sol", "gpt-6-luna", "gpt-6.3-astra", "gpt-6.2-astra", "gpt-6.2-sol"].includes(wireModel)) {
    return { policy: { window_tokens: 272000, default_output_tokens: 16384, max_output_tokens: 128000 }, source: "known", localCap: true };
  }
  if (endpoint.hostname === "generativelanguage.googleapis.com") {
    if (transport !== "openai_chat_completions" ||
      (path !== "/v1beta/openai/chat/completions" && path !== "/v1beta/openai")) return fallback;
    const window = wireModel === "gemini-4-hydrogen" ? 1000000
      : ["gemini-4-carbon", "gemini-4-neon"].includes(wireModel) ? 512000 : 0;
    if (window === 0) return fallback;
    return { policy: { window_tokens: window, default_output_tokens: 8192, max_output_tokens: 65536 }, source: "known", localCap: true };
  }
  if (endpoint.hostname !== "api.deepseek.com" ||
    !["deepseek-flash", "deepseek-v4-flash", "deepseek-v4-flash-vision-exp", "deepseek-v4-pro"].includes(wireModel)) return fallback;
  if (transport === "anthropic_messages") {
    if (!["/anthropic", "/anthropic/v1", "/anthropic/v1/messages"].includes(path)) return fallback;
  } else if (transport === "openai_responses") {
    if (endpointURL.includes("%") || !["", "/v1", "/responses", "/v1/responses"].includes(path)) return fallback;
  } else if (transport !== "openai_chat_completions" || !["", "/v1", "/chat/completions", "/v1/chat/completions"].includes(path)) return fallback;
  const body = record(config.request_body) ? config.request_body : {};
  const thinking = record(body.thinking) ? body.thinking.type : undefined;
  const effort = transport === "openai_responses" ? (record(body.reasoning) ? body.reasoning.effort : undefined) : body.reasoning_effort;
  if (body.thinking !== undefined && thinking !== "enabled" && thinking !== "disabled" ||
    effort !== undefined && !["none", "low", "minimal", "medium", "high", "xhigh", "max"].includes(String(effort))) return fallback;
  const disabled = effort !== undefined ? effort === "none" : thinking === "disabled";
  return { policy: { window_tokens: 1000000, default_output_tokens: disabled ? 8192 : effort === "max" ? 131072 : 65536, max_output_tokens: 393216 }, source: "known" };
}
