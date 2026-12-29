import { useLocale, type LocaleText } from "../../lib/locale";
import { type FocusEvent, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ArrowLeft, Check, ChevronRight, CircleAlert, KeyRound, LoaderCircle,
  Plus, Save, Server, ShieldCheck, Trash2,
} from "lucide-react";
import type { APIClient } from "../../api/client";
import type {
  ModelHarnessQualificationView,
  ProviderDiagnosticView,
  ProviderDefinitionCollectionView,
  ProviderDefinitionMutationView,
  ProviderDefinitionView,
  DiscoveredProviderModelView,
} from "../../api/types";
import { V2ConfirmDialog } from "./dialog";
import { SettingsTabs } from "./settings-ui";
import { modelCheckResultLabel } from "../../components/model-check-label";
import "./model-settings.css";
import {
  inheritedProviderModelPolicy, policyShape, providerModelGroups, providerModelLimit,
  providerModelPolicyError, providerPolicyControlsError, withProviderCatalogLimits, withProviderModelPolicy,
  type ProviderModelPolicy,
} from "./provider-model-policy";

const definitionQueryKey = ["v2", "provider-definitions"] as const;
const credentialQueryKey = ["v2", "provider-credentials"] as const;
const reservedProviderIDs = new Set([
  "anthropic", "deepseek", "mimo", "mock", "ollama", "openai",
]);

export function useProviderDefinitions(client: APIClient) {
  return useQuery({
    queryKey: definitionQueryKey,
    queryFn: ({ signal }) => client.providerDefinitions(signal),
    enabled: Boolean(client.hasProviderDefinitions),
  });
}

export function useProviderCredentials(client: APIClient) {
  const { t } = useLocale();
  const enabled = Boolean(client.hasProviderCredentials);
  const query = useQuery({
    queryKey: credentialQueryKey,
    queryFn: ({ signal }) => client.providerCredentialStatuses(signal),
    enabled,
  });
  const items = enabled && query.isSuccess ? query.data.items : undefined;
  // An unavailable OS store reports configured=false without checking the key.
  const configured = useMemo(() => new Map(items?.filter((item) => item.store_available)
    .map((item) => [item.provider, item.configured])), [items]);
  const error = enabled && query.isError ? t("无法读取 API Key 状态", "Could not read API key status")
    : items?.some((item) => !item.store_available) ? t("凭据库不可用", "Credential store unavailable") : "";
  // After a failed refresh, only discovery may use the last confirmed status.
  // Go checks the saved definition before and after reading the actual key.
  const canRequestStoredKey = (provider: string) => configured.get(provider) ??
    (enabled && query.isRefetchError && query.data.items.some((item) =>
      item.provider === provider && item.store_available && item.configured));
  return { configured, error, loading: enabled && query.isPending, canRequestStoredKey };
}

type ProviderDraft = {
  existing: ProviderDefinitionView | null;
  id: string;
  displayName: string;
  note: string;
  websiteURL: string;
  endpointURL: string;
  transport: "openai_chat_completions" | "openai_responses" | "anthropic_messages";
  models: string;
  defaultModel: string;
  enabled: boolean;
  searchMode: "disabled" | "auto" | "web" | "searxng" | "provider_native";
  nativeSearchDeclared: boolean;
  advancedJSON: string;
  apiKey: string;
  syncCredentialReference: boolean;
};

export type V2ProviderDraftPreset = {
  id: string;
  displayName: string;
  note: string;
  websiteURL: string;
  endpointURL: string;
  transport: ProviderDraft["transport"];
  models: readonly string[];
  defaultModel: string;
  searchMode: ProviderDraft["searchMode"];
  nativeSearchDeclared: boolean;
  advancedConfig: Record<string, unknown>;
};

type V2ProviderSettingsProps = {
  client: APIClient;
  initialPreset?: V2ProviderDraftPreset;
  /** A saved provider opens for editing. Null opens a blank custom connection. */
  initialProvider?: ProviderDefinitionView | null;
  /** Restore the matching catalog row, or the add button when no row remains. */
  onExit?: (providerID?: string) => void;
  onSaved?: (definition: ProviderDefinitionView) => void;
  prepareForDraft?: boolean;
  onReady?: (definition: Pick<ProviderDefinitionView, "id" | "default_model">) => void;
};

type SecretMigration = {
  definition: ProviderDefinitionView;
  sanitizedJSON: string;
};

type SecretScan = {
  secret: string;
  sanitized: unknown;
  count: number;
};

function blankDraft(): ProviderDraft {
  return {
    existing: null,
    id: "",
    displayName: "",
    note: "",
    websiteURL: "",
    endpointURL: "",
    transport: "openai_chat_completions",
    models: "",
    defaultModel: "",
    enabled: true,
    searchMode: "auto",
    nativeSearchDeclared: false,
    advancedJSON: "{}",
    apiKey: "",
    syncCredentialReference: true,
  };
}

function draftFromDefinition(definition: ProviderDefinitionView): ProviderDraft {
  return {
    existing: definition,
    id: definition.id,
    displayName: definition.display_name,
    note: definition.note,
    websiteURL: definition.website_url,
    endpointURL: definition.endpoint_url,
    transport: definition.transport as ProviderDraft["transport"],
    models: definition.models.join("\n"),
    defaultModel: definition.default_model,
    enabled: definition.enabled,
    searchMode: definition.search_mode as ProviderDraft["searchMode"],
    nativeSearchDeclared: definition.native_web_search_capability === "declared_unverified",
    advancedJSON: JSON.stringify(definition.advanced_config, null, 2),
    apiKey: "",
    syncCredentialReference: true,
  };
}

function draftFromPreset(preset: V2ProviderDraftPreset): ProviderDraft {
  const nativeUnsupported = knownNativeSearchUnsupported(preset.endpointURL, preset.transport);
  return {
    existing: null,
    id: preset.id,
    displayName: preset.displayName,
    note: preset.note,
    websiteURL: preset.websiteURL,
    endpointURL: preset.endpointURL,
    transport: preset.transport,
    models: preset.models.join("\n"),
    defaultModel: preset.defaultModel,
    enabled: true,
    searchMode: nativeUnsupported && preset.searchMode === "provider_native" ? "auto" : preset.searchMode,
    nativeSearchDeclared: !nativeUnsupported && preset.nativeSearchDeclared,
    advancedJSON: JSON.stringify(preset.advancedConfig, null, 2),
    apiKey: "",
    syncCredentialReference: true,
  };
}

function normalizeModels(value: string): string[] {
  return [...new Set(value.split(/[\n,]/u).map((model) => model.trim()).filter(Boolean))];
}

function knownNativeSearchUnsupported(endpoint: string, transport: ProviderDraft["transport"]): boolean {
  if (transport === "openai_responses") return false;
  try {
    const url = new URL(endpoint);
    if (url.hostname.toLowerCase().replace(/\.$/u, "") !== "api.deepseek.com") return false;
    // WHATWG URL resolves dot segments and drops empty credentials before we
    // can inspect them. The form saves the original string; match its literal
    // authority and escaped path against the same allowlist as the backend.
    const official = /^https:\/\/api\.deepseek\.com\.?(?::443)?(\/[^?#]*)$/iu.exec(endpoint.trim());
    return !(transport === "anthropic_messages" && official &&
      ["/anthropic", "/anthropic/v1", "/anthropic/v1/messages"].includes(official[1].replace(/\/+$/u, "")));
  } catch {
    return false;
  }
}

function knownVisionDeclaration(value: unknown): value is { vision: string } {
  return isRecord(value) && Object.keys(value).length === 1 &&
    typeof value.vision === "string" && ["supported", "unsupported", "unknown"].includes(value.vision);
}

function draftWithModels(t: LocaleText, draft: ProviderDraft, models: string, discovered: DiscoveredProviderModelView[] | null): ProviderDraft {
  const next = { ...draft, models };
  const advanced = parseAdvancedJSON(t, draft.advancedJSON).value;
  if (!advanced) return next;
  const selected = new Set(normalizeModels(models));
  const updated = withProviderCatalogLimits(advanced, draft.endpointURL, draft.transport, [...selected], discovered ?? []);
  const capabilities = isRecord(advanced.model_capabilities) ? { ...advanced.model_capabilities } : {};
  let changed = false;
  for (const model of normalizeModels(draft.models)) {
    // Removing a model also removes its exact, understood declaration. A new
    // model never inherits vision support from a renamed identifier. Handwritten
    // unknown values stay intact for the operator to inspect in advanced JSON.
    if (!selected.has(model) && knownVisionDeclaration(capabilities[model])) {
      delete capabilities[model];
      changed = true;
    }
  }
  if (!changed && updated === advanced) return next;
  return { ...next, advancedJSON: JSON.stringify(changed ? { ...updated, model_capabilities: capabilities } : updated, null, 2) };
}

function modelCapabilitiesError(t: LocaleText, config: Record<string, unknown>, models: string[]): string | undefined {
  if (config.model_capabilities === undefined) return undefined;
  if (!isRecord(config.model_capabilities)) return t("高级 JSON 中的 model_capabilities 必须是对象；原内容已保留，请手动修正。", "model_capabilities in advanced JSON must be an object. Your content is preserved; correct it manually.");
  for (const [model, value] of Object.entries(config.model_capabilities)) {
    if (!models.includes(model)) return t(`图片能力仍引用模型列表以外的“${model}”；原内容已保留，请在高级 JSON 中核对修正。`, `Image capabilities reference "${model}" outside the model list. Content is preserved; correct it in advanced JSON.`);
    if (!knownVisionDeclaration(value)) return t(`模型“${model}”的图片能力配置含无效或未知字段；原内容已保留，请在高级 JSON 中核对修正。`, `Image capabilities for "${model}" contain invalid or unknown fields. Content is preserved; correct it in advanced JSON.`);
  }
  return undefined;
}

function validHTTPSURL(value: string, optional = false): boolean {
  if (optional && value === "") return true;
  try {
    const parsed = new URL(value);
    return parsed.protocol === "https:" && parsed.username === "" && parsed.password === "";
  } catch {
    return false;
  }
}

export function validProviderEndpointURL(value: string): boolean {
  if (new TextEncoder().encode(value).length > 2_048 || /[\\\u0000-\u0020\u007f?#]/u.test(value)) {
    return false;
  }
  try {
    const parsed = new URL(value);
    if (!/^https?:\/\//iu.test(value) || parsed.username || parsed.password) return false;
    // URL normalizes shorthand, integer and escaped IPv4 hosts. Inspect the
    // original authority as well, matching Go's literal net.ParseIP boundary.
    const authority = value.slice(value.indexOf("://") + 3).split("/", 1)[0];
    if (authority.includes("@") || authority.endsWith(":") || /[^\x21-\x7e]|%/u.test(authority)) return false;
    if (parsed.protocol === "https:") return true;
    return parsed.protocol === "http:" && literalProviderLoopbackHost(authority, parsed);
  } catch {
    return false;
  }
}

function literalProviderLoopbackHost(authority: string, parsed: URL): boolean {
  const host = authority.startsWith("[")
    ? authority.slice(0, authority.indexOf("]") + 1) : authority.split(":", 1)[0];
  if (host.toLowerCase() === "localhost") return true;
  if (/^127(?:\.(?:0|[1-9]\d{0,2})){3}$/u.test(host)) return parsed.hostname === host;
  return host.startsWith("[") && (parsed.hostname === "[::1]" ||
    /^\[::ffff:7f[0-9a-f]{2}:[0-9a-f]{1,4}\]$/u.test(parsed.hostname));
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function rejectDuplicateJSONKeys(t: LocaleText, source: string): void {
  let cursor = 0;
  const whitespace = () => {
    while (cursor < source.length && /\s/u.test(source[cursor])) cursor += 1;
  };
  const stringToken = (): string => {
    const start = cursor;
    if (source[cursor] !== '"') throw new Error("expected string");
    cursor += 1;
    while (cursor < source.length) {
      if (source[cursor] === "\\") {
        cursor += 2;
        continue;
      }
      if (source[cursor] === '"') {
        cursor += 1;
        return JSON.parse(source.slice(start, cursor)) as string;
      }
      cursor += 1;
    }
    throw new Error("unterminated string");
  };
  const value = (): void => {
    whitespace();
    if (source[cursor] === "{") {
      cursor += 1;
      whitespace();
      const keys = new Set<string>();
      if (source[cursor] === "}") {
        cursor += 1;
        return;
      }
      while (cursor < source.length) {
        whitespace();
        const key = stringToken();
        if (keys.has(key)) throw new Error(t(`高级 JSON 包含重复字段“${key}”。`, `Advanced JSON contains the duplicate field "${key}".`));
        keys.add(key);
        whitespace();
        if (source[cursor] !== ":") throw new Error("expected colon");
        cursor += 1;
        value();
        whitespace();
        if (source[cursor] === "}") {
          cursor += 1;
          return;
        }
        if (source[cursor] !== ",") throw new Error("expected comma");
        cursor += 1;
      }
      throw new Error("unterminated object");
    }
    if (source[cursor] === "[") {
      cursor += 1;
      whitespace();
      if (source[cursor] === "]") {
        cursor += 1;
        return;
      }
      while (cursor < source.length) {
        value();
        whitespace();
        if (source[cursor] === "]") {
          cursor += 1;
          return;
        }
        if (source[cursor] !== ",") throw new Error("expected comma");
        cursor += 1;
      }
      throw new Error("unterminated array");
    }
    if (source[cursor] === '"') {
      stringToken();
      return;
    }
    const primitive = /(?:true|false|null|-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?)/uy;
    primitive.lastIndex = cursor;
    const match = primitive.exec(source);
    if (!match) throw new Error("invalid value");
    cursor = primitive.lastIndex;
  };
  value();
  whitespace();
  if (cursor !== source.length) throw new Error("trailing data");
}

function parseAdvancedJSON(t: LocaleText, source: string): { value?: Record<string, unknown>; error?: string } {
  let parsed: unknown;
  try {
    parsed = JSON.parse(source);
    rejectDuplicateJSONKeys(t, source);
  } catch (reason) {
    const message = reason instanceof Error && reason.message.startsWith(t("高级 JSON", "Advanced JSON"))
      ? reason.message : t("高级 JSON 不是有效的 JSON。", "Advanced JSON is not valid JSON.");
    return { error: message };
  }
  if (!isRecord(parsed)) return { error: t("高级 JSON 的顶层必须是对象。", "Advanced JSON must have an object at its top level.") };
  return { value: parsed };
}

function sensitiveKey(key: string): boolean {
  if (key === "$credential") return false;
  return /(?:api[-_]?key|authorization|auth[-_]?token|access[-_]?token|password|secret|token|credential)/iu
    .test(key);
}

function secretValue(value: string): { secret: string; template?: string } | null {
  const trimmed = value.trim();
  if (trimmed.length < 8 || trimmed.includes("${") || trimmed.startsWith("$credential")) {
    return null;
  }
  const bearer = /^Bearer\s+(.+)$/iu.exec(trimmed);
  if (bearer?.[1] && bearer[1].length >= 8) {
    return { secret: bearer[1], template: "Bearer ${secret}" };
  }
  return { secret: trimmed };
}

function scanPlaintextSecrets(value: unknown, providerID: string): SecretScan | null {
  const candidates: Array<{ secret: string; template?: string }> = [];
  const collect = (current: unknown): void => {
    if (Array.isArray(current)) {
      current.forEach(collect);
      return;
    }
    if (!isRecord(current)) return;
    for (const [key, child] of Object.entries(current)) {
      if (sensitiveKey(key) && typeof child === "string") {
        const candidate = secretValue(child);
        if (candidate) candidates.push(candidate);
      } else {
        collect(child);
      }
    }
  };
  collect(value);
  if (candidates.length === 0) return null;
  const secrets = new Set(candidates.map((candidate) => candidate.secret));
  if (secrets.size !== 1) return { secret: "", sanitized: value, count: secrets.size };
  const secret = candidates[0].secret;
  const replace = (current: unknown): unknown => {
    if (Array.isArray(current)) return current.map(replace);
    if (!isRecord(current)) return current;
    return Object.fromEntries(Object.entries(current).map(([key, child]) => {
      if (!sensitiveKey(key) || typeof child !== "string") return [key, replace(child)];
      const candidate = secretValue(child);
      if (!candidate || candidate.secret !== secret) return [key, child];
      return [key, candidate.template
        ? { $credential: providerID, template: candidate.template }
        : { $credential: providerID }];
    }));
  };
  return { secret, sanitized: replace(value), count: 1 };
}

function hasOwnedCredentialReference(value: unknown, providerID?: string): boolean {
  if (Array.isArray(value)) return value.some((child) => hasOwnedCredentialReference(child, providerID));
  if (!isRecord(value)) return false;
  if (Object.hasOwn(value, "$credential") && (providerID === undefined || value.$credential === providerID)) return true;
  return Object.values(value).some((child) => hasOwnedCredentialReference(child, providerID));
}

function permitsKeylessLocalProvider(definition: ProviderDefinitionView | undefined): boolean {
  if (!definition || !validProviderEndpointURL(definition.endpoint_url)) return false;
  const authority = definition.endpoint_url.slice(definition.endpoint_url.indexOf("://") + 3).split("/", 1)[0];
  if (!literalProviderLoopbackHost(authority, new URL(definition.endpoint_url))) return false;
  const config = definition.advanced_config;
  return isRecord(config) && !hasOwnedCredentialReference(config.request_headers) &&
    !hasOwnedCredentialReference(config.request_body);
}

function withSyncedCredentialReference(t: LocaleText, value: unknown, draft: ProviderDraft): {
  value?: Record<string, unknown>;
  error?: string;
} {
  if (!isRecord(value)) return { error: t("高级 JSON 的顶层必须是对象。", "Advanced JSON must have an object at its top level.") };
  if (hasOwnedCredentialReference(value, draft.id.trim())) return { value };
  const currentHeaders = value.request_headers;
  if (currentHeaders !== undefined && !isRecord(currentHeaders)) {
    return { error: t("要同步凭据引用，request_headers 必须是 JSON 对象。", "request_headers must be a JSON object to sync credential references.") };
  }
  const headerName = draft.transport === "anthropic_messages" ? "x-api-key" : "Authorization";
  const headers = { ...(currentHeaders ?? {}) } as Record<string, unknown>;
  const conflictingHeader = Object.keys(headers).find((key) => key.toLowerCase() === headerName.toLowerCase());
  if (conflictingHeader) {
    return { error: t(`高级 JSON 已定义 ${conflictingHeader}；请改为 $credential 引用，或关闭“同步凭据引用”。`, `Advanced JSON already defines ${conflictingHeader}. Use a $credential reference or disable credential reference sync.`) };
  }
  headers[headerName] = draft.transport === "anthropic_messages"
    ? { $credential: draft.id.trim() }
    : { $credential: draft.id.trim(), template: "Bearer ${secret}" };
  return { value: { ...value, request_headers: headers } };
}

function definitionFromDraft(t: LocaleText, draft: ProviderDraft): { definition?: ProviderDefinitionView; error?: string; tab?: ProviderTab } {
  const id = draft.id.trim();
  if (!/^[a-z][a-z0-9_-]{0,63}$/u.test(id) || reservedProviderIDs.has(id)) {
    return { error: t("供应商 ID 需以小写字母开头，只能包含小写字母、数字、_ 或 -，且不能使用内置名称。", "Provider IDs must start with a lowercase letter and contain only lowercase letters, numbers, _ or -. Built-in names are reserved.") };
  }
  if (draft.displayName.trim() === "") return { error: t("请填写供应商名称。", "Enter a provider name.") };
  if (!validProviderEndpointURL(draft.endpointURL.trim())) return { error: t("请求地址必须使用 HTTPS；仅本机回环地址可使用 HTTP。地址不能包含凭据、查询参数或片段。", "Endpoints must use HTTPS; only loopback addresses may use HTTP. Credentials, query parameters and fragments are not allowed in the URL.") };
  if (!validHTTPSURL(draft.websiteURL.trim(), true)) return { tab: "advanced", error: t("官网链接必须是 HTTPS URL。", "The website URL must use HTTPS.") };
  const models = normalizeModels(draft.models);
  if (models.length === 0) return { tab: "models", error: t("请至少填写一个模型名称。", "Enter at least one model name.") };
  if (models.length > providerModelLimit) return { tab: "models", error: t("每个供应商最多保存 128 个模型；请调整模型列表后再保存。", "A provider can have up to 128 models. Adjust the list before saving.") };
  const defaultModel = draft.defaultModel.trim() || models[0];
  if (!models.includes(defaultModel)) return { error: t("默认模型必须存在于模型列表中。", "The default model must be in the model list.") };
  if (draft.searchMode === "provider_native" && !draft.nativeSearchDeclared) {
    return { tab: "features", error: t("请确认供应商支持内置搜索，再保存并检查。", "Confirm the provider supports built-in search, then save and check.") };
  }
  const advanced = parseAdvancedJSON(t, draft.advancedJSON);
  if (!advanced.value) return { tab: "advanced", error: advanced.error };
  const advancedConfig = advanced.value;
  const capabilitiesError = modelCapabilitiesError(t, advancedConfig, models);
  if (capabilitiesError) return { tab: "advanced", error: capabilitiesError };
  const policyError = providerModelPolicyError(advancedConfig, t);
  if (policyError) return { tab: "limits", error: policyError };
  return { definition: {
    version: "provider_definition.v1",
    id,
    display_name: draft.displayName.trim(),
    note: draft.note.trim(),
    website_url: draft.websiteURL.trim(),
    endpoint_url: draft.endpointURL.trim(),
    default_model: defaultModel,
    models,
    transport: draft.transport,
    search_mode: draft.searchMode,
    native_web_search_capability: draft.nativeSearchDeclared
      ? "declared_unverified" : "unsupported",
    enabled: draft.enabled,
    revision: draft.existing?.revision ?? 0,
    advanced_config: advancedConfig,
  } };
}

export function searchModeLabel(t: LocaleText, mode: string): string {
  return ({ disabled: t("关闭", "Off"), auto: t("自动选择", "Automatic"), web: t("普通网页搜索（DuckDuckGo）", "Web search (DuckDuckGo)"), searxng: "SearXNG", provider_native: t("供应商内置搜索", "Provider search") })[mode]
    ?? mode;
}

function definitionFingerprint(definition: ProviderDefinitionView): string {
  return JSON.stringify({
    id: definition.id,
    display_name: definition.display_name,
    note: definition.note,
    website_url: definition.website_url,
    endpoint_url: definition.endpoint_url,
    default_model: definition.default_model,
    models: definition.models,
    transport: definition.transport,
    search_mode: definition.search_mode,
    native_web_search_capability: definition.native_web_search_capability,
    enabled: definition.enabled,
    advanced_config: definition.advanced_config,
  }, (_key, value: unknown) => isRecord(value)
    ? Object.fromEntries(Object.keys(value).sort().map((key) => [key, value[key]])) : value);
}


function timestampLabel(t: LocaleText, value: string): string {
  if (!value) return t("未记录", "Not recorded");
  const parsed = new Date(value);
  return Number.isNaN(parsed.valueOf()) ? value : parsed.toLocaleString(t("zh-CN", "en-US"));
}

// Native focus scrolling can leave a partially visible textarea behind the sticky actions.
function revealProviderControl({ currentTarget, target }: FocusEvent<HTMLFormElement>) {
  const actions = currentTarget.querySelector(".v2-provider-actions");
  const scroll = currentTarget.closest(".v2-settings-scroll");
  if (!scroll || !actions || actions.contains(target) || !target.matches(":focus-visible")) return;
  const control = (target.closest(".v2-provider-enabled") ?? target).getBoundingClientRect();
  const top = scroll.getBoundingClientRect().top + 8;
  const bottom = actions.getBoundingClientRect().top - 8;
  if (control.top < top) scroll.scrollTop += control.top - top;
  else if (control.bottom > bottom) scroll.scrollTop += Math.min(control.bottom - bottom, control.top - top);
}

type ProviderTab = "connection" | "models" | "limits" | "features" | "advanced";

function qualificationPassed(result: ModelHarnessQualificationView) {
  return result.status === "qualified" && result.failure_reason === "none" && result.harness.root_eligible;
}

export function V2ProviderSettings({ client, initialPreset, initialProvider, onExit, onSaved,
  prepareForDraft = false, onReady }: V2ProviderSettingsProps) {
  const { t } = useLocale();
  const queryClient = useQueryClient();
  const [draft, setDraft] = useState<ProviderDraft | null>(() =>
    initialProvider === undefined ? null : initialProvider ? draftFromDefinition(initialProvider) : blankDraft());
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [tab, setTab] = useState<ProviderTab>("connection");
  const [removeKeyOpen, setRemoveKeyOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [migration, setMigration] = useState<SecretMigration | null>(null);
  const [harnessConfirmOpen, setHarnessConfirmOpen] = useState(false);
  const [harnessBusy, setHarnessBusy] = useState(false);
  const [harnessError, setHarnessError] = useState("");
  const [diagnostic, setDiagnostic] = useState<ProviderDiagnosticView | null>(null);
  const [qualification, setQualification] = useState<ModelHarnessQualificationView | null>(null);
  const [preparedDefinition, setPreparedDefinition] = useState<ProviderDefinitionView | null>(null);
  const [manualModel, setManualModel] = useState("");
  const [discoveryBusy, setDiscoveryBusy] = useState(false);
  const [discoveryError, setDiscoveryError] = useState("");
  const [discoveredModels, setDiscoveredModels] = useState<DiscoveredProviderModelView[] | null>(null);
  const [discoveryTruncated, setDiscoveryTruncated] = useState(false);
  const [selectedDiscoveredModels, setSelectedDiscoveredModels] = useState<string[]>([]);
  const discoveryAbortRef = useRef<AbortController | null>(null);
  const discoveryVersionRef = useRef(0);
  const migrationSecretRef = useRef("");
  const addButtonRef = useRef<HTMLButtonElement>(null);
  const removeKeyButtonRef = useRef<HTMLButtonElement>(null);
  const deleteButtonRef = useRef<HTMLButtonElement>(null);
  const saveButtonRef = useRef<HTMLButtonElement>(null);
  const harnessButtonRef = useRef<HTMLButtonElement>(null);
  const transportRef = useRef<HTMLSelectElement>(null);
  const firstFieldRef = useRef<HTMLInputElement>(null);
  const manualModelRef = useRef<HTMLInputElement>(null);
  const returnFocusRef = useRef<HTMLElement | null>(null);
  const initializedPresetIDRef = useRef<string | null>(null);
  const harnessOperationRef = useRef(false);
  const harnessOperationVersionRef = useRef(0);
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      harnessOperationVersionRef.current += 1;
      harnessOperationRef.current = false;
      discoveryAbortRef.current?.abort();
      discoveryVersionRef.current += 1;
    };
  }, []);

  const definitions = useProviderDefinitions(client);
  const credentials = useProviderCredentials(client);

  const invalidateDiscovery = () => {
    discoveryAbortRef.current?.abort();
    discoveryAbortRef.current = null;
    discoveryVersionRef.current += 1;
    setDiscoveryBusy(false);
    setDiscoveryError("");
    setDiscoveredModels(null);
    setDiscoveryTruncated(false);
    setSelectedDiscoveredModels([]);
  };

  useEffect(() => {
    if (!initialPreset) {
      initializedPresetIDRef.current = null;
      return;
    }
    if (!definitions.data || initializedPresetIDRef.current === initialPreset.id) return;
    initializedPresetIDRef.current = initialPreset.id;
    invalidateDiscovery();
    setManualModel("");
    const existing = definitions.data.providers.find((provider) => provider.id === initialPreset.id);
    setError("");
    setNotice("");
    setTab("connection");
    setDraft(existing ? draftFromDefinition(existing) : draftFromPreset(initialPreset));
  }, [definitions.data, initialPreset]);

  useLayoutEffect(() => {
    // A deferred focus can steal keyboard input from a newly opened confirmation.
    if (draft) firstFieldRef.current?.focus();
  }, [draft !== null, draft?.existing?.id]);

  const openEditor = (next: ProviderDraft, trigger: HTMLElement) => {
    invalidateDiscovery();
    setManualModel("");
    returnFocusRef.current = trigger;
    setError("");
    setNotice("");
    setHarnessError("");
    setDiagnostic(null);
    setQualification(null);
    setPreparedDefinition(null);
    setTab("connection");
    setDraft(next);
  };
  const closeEditor = () => {
    invalidateDiscovery();
    const target = returnFocusRef.current;
    harnessOperationVersionRef.current += 1;
    harnessOperationRef.current = false;
    migrationSecretRef.current = "";
    setMigration(null);
    setDeleteOpen(false);
    setHarnessConfirmOpen(false);
    setDraft(null);
    setError("");
    if (onExit) {
      onExit(draft?.existing?.id ?? initialPreset?.id);
      return;
    }
    requestAnimationFrame(() => target?.focus());
  };
  const update = <K extends keyof ProviderDraft>(key: K, value: ProviderDraft[K], preserveDiscovery = false) => {
    if (!preserveDiscovery && ["id", "endpointURL", "transport", "apiKey", "advancedJSON"].includes(key)) invalidateDiscovery();
    setDraft((current) => current ? { ...current, [key]: value } : current);
    setError("");
    setNotice("");
    setHarnessError("");
    setDiagnostic(null);
    setQualification(null);
    setPreparedDefinition(null);
  };

  const mergeModels = (incoming: string[]): boolean => {
    if (!draft) return false;
    const models = [...new Set([...normalizeModels(draft.models), ...incoming])];
    if (models.length > providerModelLimit) {
      setDiscoveryError(t(`合并后共有 ${models.length} 个模型，超过 128 个上限。请减少勾选，或先从模型列表移除不需要的项；当前列表已保留。`, `Adding these would total ${models.length} models, exceeding the 128-model limit. Select fewer or remove existing models first. The current list is preserved.`));
      return false;
    }
    setDraft((current) => current ? draftWithModels(t, current, models.join("\n"), discoveredModels) : current);
    setDiscoveryError(""); setError(""); setNotice("");
    setHarnessError(""); setDiagnostic(null); setQualification(null); setPreparedDefinition(null);
    return true;
  };

  const discoverModels = async () => {
    if (!draft || discoveryAbortRef.current || typeof client.discoverProviderModels !== "function") return;
    const advanced = parseAdvancedJSON(t, draft.advancedJSON);
    if (!advanced.value || !validProviderEndpointURL(draft.endpointURL.trim())) {
      setDiscoveryError(advanced.error ?? t("请先填写有效的请求地址，再获取模型。", "Enter a valid endpoint before fetching models."));
      return;
    }
    const existing = draft.existing;
    const useStoredKey = !draft.apiKey && credentials.canRequestStoredKey(draft.id);
    if (useStoredKey && (!existing || draft.id !== existing.id ||
      draft.endpointURL.trim() !== existing.endpoint_url || draft.transport !== existing.transport)) {
      setDiscoveryError(t("请求地址或协议已变更。请填写此地址的 API Key 后获取模型，或先保存新的连接配置。", "The endpoint or protocol changed. Enter this endpoint's API key to fetch models, or save the new connection first."));
      return;
    }
    if (scanPlaintextSecrets(advanced.value, draft.id)?.count) {
      setDiscoveryError(t("高级 JSON 含明文密钥。请先移到 API Key 输入框，并修正凭据引用，再获取模型。", "Advanced JSON contains a plaintext key. Move it to the API key field and fix credential references before fetching models."));
      return;
    }
    const controller = new AbortController();
    const version = ++discoveryVersionRef.current;
    discoveryAbortRef.current = controller;
    setDiscoveryBusy(true); setDiscoveryError(""); setDiscoveredModels(null); setSelectedDiscoveredModels([]);
    try {
      const result = await client.discoverProviderModels({
        version: "provider_model_discovery.v1", provider_id: draft.id.trim() || "model-discovery-draft",
        endpoint_url: draft.endpointURL.trim(), transport: draft.transport,
        advanced_config: advanced.value, confirm_discovery: true,
        ...(draft.apiKey ? { secret: draft.apiKey } : useStoredKey && existing ? { expected_definition_revision: existing.revision } : {}),
      }, controller.signal);
      if (!mountedRef.current || controller.signal.aborted || version !== discoveryVersionRef.current) return;
      setDiscoveredModels(result.models);
      setDiscoveryTruncated(result.truncated);
      setDraft((current) => current ? draftWithModels(t, current, current.models, result.models) : current);
    } catch (reason) {
      if (!mountedRef.current || controller.signal.aborted || version !== discoveryVersionRef.current) return;
      setDiscoveryError(reason instanceof Error ? reason.message : t("无法获取模型列表。当前模型与配置已保留，可手动添加。", "Could not fetch models. Existing models and configuration are preserved; add models manually if needed."));
    } finally {
      if (mountedRef.current && version === discoveryVersionRef.current) {
        discoveryAbortRef.current = null;
        setDiscoveryBusy(false);
      }
    }
  };

  const refreshModelRoutes = () => Promise.all([
    queryClient.invalidateQueries({ queryKey: ["models", "availability"] }),
    queryClient.invalidateQueries({ queryKey: ["v2", "models", "available-routes"] }),
    queryClient.invalidateQueries({ predicate: (query) => query.queryKey[0] === "v2" &&
      query.queryKey[1] === "thread" && query.queryKey.at(-1) === "model-route" }),
  ]);

  const verifyHarness = async () => {
    if (!draft?.existing || harnessOperationRef.current) return;
    harnessOperationRef.current = true;
    const operationVersion = ++harnessOperationVersionRef.current;
    setHarnessConfirmOpen(false);
    setHarnessBusy(true);
    setHarnessError("");
    setDiagnostic(null);
    setQualification(null);
    const provider = draft.existing.id;
    const model = draft.existing.default_model;
    try {
      const diagnosticResult = await client.diagnoseProvider({
        version: "provider_diagnostic.v1", provider, model, confirm_diagnostic: true,
      });
      if (!mountedRef.current || operationVersion !== harnessOperationVersionRef.current) return;
      setDiagnostic(diagnosticResult);
      if (diagnosticResult.status !== "reachable" || diagnosticResult.failure_reason !== "none") return;
      const qualificationResult = await client.qualifyModelHarness({
        version: "model_harness_qualification.v1", provider, model,
        confirm_qualification: true,
      });
      if (!mountedRef.current || operationVersion !== harnessOperationVersionRef.current) return;
      setQualification(qualificationResult);
      await refreshModelRoutes();
    } catch (reason) {
      if (!mountedRef.current || operationVersion !== harnessOperationVersionRef.current) return;
      setHarnessError(reason instanceof Error ? reason.message : t("模型兼容性检查失败，请检查供应商配置和网络权限。", "Model compatibility check failed. Check the provider configuration and network permissions."));
    } finally {
      if (mountedRef.current && operationVersion === harnessOperationVersionRef.current) {
        harnessOperationRef.current = false;
        setHarnessBusy(false);
      }
    }
  };

  const prepareSavedProvider = async (definition: ProviderDefinitionView) => {
    if (harnessOperationRef.current) return;
    harnessOperationRef.current = true;
    const operationVersion = ++harnessOperationVersionRef.current;
    setHarnessBusy(true);
    setHarnessError("");
    setDiagnostic(null);
    setQualification(null);
    try {
      const result = await client.qualifyModelHarness({
        version: "model_harness_qualification.v1",
        provider: definition.id,
        model: definition.default_model,
        confirm_qualification: true,
      });
      if (!mountedRef.current || operationVersion !== harnessOperationVersionRef.current) return;
      setQualification(result);
      if (!qualificationPassed(result)) return;
      await refreshModelRoutes();
      if (!mountedRef.current || operationVersion !== harnessOperationVersionRef.current) return;
      const catalog = await client.availableModelRoutes();
      if (!mountedRef.current || operationVersion !== harnessOperationVersionRef.current) return;
      const selected = catalog.routes.find((route) => route.provider_id === definition.id &&
        route.model === definition.default_model);
      if (!selected?.selectable || selected.definition_revision !== definition.revision) {
        setHarnessError(t("已通过检查，但当前配置尚不可用。请稍后重新检查。", "The check passed, but this configuration is not available yet. Check again later."));
        return;
      }
      setNotice(t(`${definition.display_name} / ${definition.default_model} 已可用，正在返回原草稿。`, `${definition.display_name} / ${definition.default_model} is available. Returning to the original draft.`));
      onReady?.(definition);
    } catch (reason) {
      if (!mountedRef.current || operationVersion !== harnessOperationVersionRef.current) return;
      setHarnessError(reason instanceof Error ? reason.message : t("模型检查失败，请重试。", "Model check failed. Try again."));
    } finally {
      if (mountedRef.current && operationVersion === harnessOperationVersionRef.current) {
        harnessOperationRef.current = false;
        setHarnessBusy(false);
      }
    }
  };

  const finishSavedProvider = async (saved: ProviderDefinitionView) => {
    invalidateDiscovery();
    setNotice(t(`已保存 ${saved.display_name}`, `Saved ${saved.display_name}`));
    onSaved?.(saved);
    if (prepareForDraft) {
      setPreparedDefinition(saved);
      setDraft(draftFromDefinition(saved));
      await prepareSavedProvider(saved);
      return;
    }
    setDraft(null);
    if (onExit) { onExit(saved.id); return; }
    requestAnimationFrame(() => returnFocusRef.current?.focus());
  };

  const persist = async (definition: ProviderDefinitionView, oneTimeSecret = "") => {
    if (!definitions.data) {
      setError(t("供应商定义尚未加载完成。", "Provider definitions are still loading."));
      return;
    }
    if (oneTimeSecret && !client.hasProviderCredentials) {
      setError(t("系统凭据存储当前不可用，未保存任何明文密钥。", "System credential storage is unavailable. No plaintext key was saved."));
      return;
    }
    setBusy(true);
    setError("");
    try {
      const existing = definitions.data.providers.find((provider) => provider.id === definition.id);
      if (!oneTimeSecret && existing?.revision === definition.revision &&
        definitionFingerprint(existing) === definitionFingerprint(definition)) {
        // An upsert increments the binding revision and invalidates its Harness.
        // Closing an unchanged editor must preserve the verified saved binding.
        const { data } = await definitions.refetch({ throwOnError: true });
        const saved = data?.providers.find((provider) => provider.id === definition.id);
        if (!saved || saved.revision !== definition.revision || definitionFingerprint(saved) !== definitionFingerprint(definition)) {
          setError(t("供应商配置已更改或删除，请重新打开后再保存。", "The provider changed or was deleted. Reopen it before saving."));
          return;
        }
        await finishSavedProvider(saved);
        return;
      }
      const setCredential = () => client.changeProviderCredential(definition.id, {
        version: "provider_credential.v1" as const, action: "set" as const, confirm: true,
        secret: oneTimeSecret,
      });
      const upsert = () => client.upsertProviderDefinition(definition.id, {
        version: "provider_definition_control.v1",
        expected_collection_revision: definitions.data.revision, definition, confirm: true,
      });
      let result: ProviderDefinitionMutationView;
      if (definition.revision === 0) {
        // A first-time credential is not addressable until the definition joins the registry.
        // The definition is already sanitized, so persisting it before the transient secret is safe.
        result = await upsert();
        queryClient.setQueryData<ProviderDefinitionCollectionView>(definitionQueryKey,
          result.collection);
        if (oneTimeSecret) {
          try {
            await setCredential();
          } catch {
            const saved = result.definition ?? { ...definition, revision: 1 };
            setDraft(draftFromDefinition(saved));
            setError(t("供应商已保存，但 API Key 保存失败。请检查系统凭据管理器，重新输入密钥并保存。", "Provider saved. The API key could not be saved. Check your credential manager and enter the key again."));
            await queryClient.invalidateQueries({ queryKey: credentialQueryKey });
            return;
          }
        }
      } else {
        if (oneTimeSecret) await setCredential();
        result = await upsert();
      }
      queryClient.setQueryData<ProviderDefinitionCollectionView>(definitionQueryKey,
        result.collection);
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: credentialQueryKey }),
        refreshModelRoutes(),
      ]);
      const saved = result.definition ?? definition;
      await finishSavedProvider(saved);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : t("保存供应商失败。", "Could not save provider."));
    } finally {
      setBusy(false);
    }
  };

  const save = () => {
    if (!draft || busy || harnessBusy) return;
    invalidateDiscovery();
    const parsed = definitionFromDraft(t, draft);
    if (!parsed.definition) {
      setTab(parsed.tab ?? "connection");
      setError(parsed.error ?? t("供应商配置无效。", "Invalid provider configuration."));
      return;
    }
    const scan = scanPlaintextSecrets(parsed.definition.advanced_config, parsed.definition.id);
    if (scan?.count && scan.count > 1) {
      setTab("advanced");
      setError(t("高级 JSON 中检测到多个不同的明文密钥。请分别写入系统凭据后，再用 $credential 引用替换。未保存配置。", "Advanced JSON contains multiple different plaintext keys. Save each in system credentials and replace it with a $credential reference. Configuration was not saved."));
      return;
    }
    if (scan?.count === 1) {
      if (draft.apiKey && draft.apiKey !== scan.secret) {
        setTab("advanced");
        setError(t("API Key 输入框与高级 JSON 中的明文密钥不同。请只保留一个值，避免把错误凭据写入系统凭据库。", "The API key field and advanced JSON contain different keys. Keep one value to avoid saving the wrong credential."));
        return;
      }
      migrationSecretRef.current = scan.secret;
      const sanitizedJSON = JSON.stringify(scan.sanitized, null, 2);
      setMigration({
        definition: { ...parsed.definition, advanced_config: scan.sanitized },
        sanitizedJSON,
      });
      return;
    }
    let definition = parsed.definition;
    if (draft.apiKey && draft.syncCredentialReference) {
      const synced = withSyncedCredentialReference(t, definition.advanced_config, draft);
      if (!synced.value) {
        setError(synced.error ?? t("无法把凭据引用同步到高级 JSON。", "Could not sync the credential reference to advanced JSON."));
        return;
      }
      definition = { ...definition, advanced_config: synced.value };
    }
    const oneTimeSecret = draft.apiKey;
    if (oneTimeSecret) update("apiKey", "");
    void persist(definition, oneTimeSecret);
  };

  const confirmMigration = () => {
    if (!draft || !migration || busy) return;
    const secret = migrationSecretRef.current;
    migrationSecretRef.current = "";
    const sanitized = migration.sanitizedJSON;
    const definition = migration.definition;
    setDraft({ ...draft, advancedJSON: sanitized, apiKey: "" });
    setMigration(null);
    if (!secret) {
      setError(t("迁移密钥已失效，请重新输入。未保存配置。", "The key to migrate has expired. Re-enter it. Configuration was not saved."));
      return;
    }
    void persist(definition, secret);
  };

  const insertCredentialReference = () => {
    if (!draft) return;
    const providerID = draft.id.trim();
    if (!/^[a-z][a-z0-9_-]{0,63}$/u.test(providerID)) {
      setError(t("请先填写有效的供应商 ID，再插入凭据引用。", "Enter a valid provider ID before inserting a credential reference."));
      return;
    }
    try {
      const parsed = parseAdvancedJSON(t, draft.advancedJSON);
      if (!parsed.value) {
        setError(parsed.error ?? t("请先修复高级 JSON，再插入凭据引用。", "Fix advanced JSON before inserting a credential reference."));
        return;
      }
      const value = parsed.value;
      const synced = withSyncedCredentialReference(t, value, draft);
      if (!synced.value) {
        setError(synced.error ?? t("无法插入凭据引用。", "Could not insert credential reference."));
        return;
      }
      update("advancedJSON", JSON.stringify(synced.value, null, 2));
      setNotice(t("已插入凭据引用。", "Credential reference inserted."));
    } catch {
      setError(t("请先修复高级 JSON，再插入凭据引用。", "Fix advanced JSON before inserting a credential reference."));
    }
  };

  const removeCredential = async () => {
    if (!draft || !client.hasProviderCredentials || busy) return;
    setRemoveKeyOpen(false);
    setBusy(true);
    setError("");
    try {
      await client.changeProviderCredential(draft.id, {
        version: "provider_credential.v1", action: "delete", confirm: true, secret: "",
      });
      await Promise.all([queryClient.invalidateQueries({ queryKey: credentialQueryKey }), refreshModelRoutes()]);
      invalidateDiscovery();
      setDiagnostic(null);
      setQualification(null);
      setNotice(t("系统凭据已移除。供应商定义未改变。", "System credential removed. Provider definition unchanged."));
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : t("移除系统凭据失败。", "Could not remove system credential."));
    } finally {
      setBusy(false);
    }
  };

  const removeDefinition = async () => {
    if (!draft?.existing || !definitions.data || busy) return;
    setDeleteOpen(false);
    setBusy(true);
    setError("");
    try {
      const result = await client.deleteProviderDefinition(draft.id, {
        version: "provider_definition_control.v1",
        expected_collection_revision: definitions.data.revision,
        expected_definition_revision: draft.existing.revision,
        confirm: true,
      });
      queryClient.setQueryData<ProviderDefinitionCollectionView>(definitionQueryKey,
        result.collection);
      await Promise.all([queryClient.invalidateQueries({ queryKey: credentialQueryKey }), refreshModelRoutes()]);
      invalidateDiscovery();
      setDraft(null);
      if (onExit) {
        onExit();
        return;
      }
      requestAnimationFrame(() => addButtonRef.current?.focus());
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : t("删除供应商失败。", "Could not delete provider."));
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: definitionQueryKey }),
        queryClient.invalidateQueries({ queryKey: credentialQueryKey }),
      ]);
      invalidateDiscovery();
    } finally {
      setBusy(false);
    }
  };

  if (!client.hasProviderDefinitions) {
    return <><div className="v2-settings-heading v2-provider-editor-heading">
      {onExit && <button aria-label={t("返回模型目录", "Back to model catalog")} onClick={() => onExit(initialPreset?.id)} type="button">
        <ArrowLeft aria-hidden="true" size={17} /></button>}
      <h1>{t("添加供应商", "Add provider")}</h1>
    </div><p role="alert">{t("请连接具备控制与模型管理权限的服务。", "Connect to a service with control and model permissions.")}</p></>;
  }

  if (initialPreset && !draft && initializedPresetIDRef.current !== initialPreset.id) {
    return <><div className="v2-settings-heading v2-provider-editor-heading">
      {onExit && <button aria-label={t("返回模型目录", "Back to model catalog")} onClick={() => onExit(initialPreset.id)} type="button">
        <ArrowLeft aria-hidden="true" size={17} /></button>}
      <h1>{t(`连接 ${initialPreset.displayName}`, `Connect ${initialPreset.displayName}`)}</h1></div>
      {definitions.isError
        ? <section className="v2-provider-message" role="alert">
          <CircleAlert aria-hidden="true" size={22} /><strong>{t("无法读取供应商", "Could not load providers")}</strong>
          <p>{definitions.error instanceof Error ? definitions.error.message : t("请求失败", "Request failed")}</p>
          <button className="v2-settings-button" onClick={() => void definitions.refetch()} type="button">{t("重试", "Retry")}</button></section>
        : <section className="v2-provider-message"><p>{t("正在读取供应商…", "Loading providers…")}</p></section>}
    </>;
  }

  if (!draft) {
    const providers = definitions.data?.providers ?? [];
    return <><div className="v2-settings-heading v2-provider-heading"><div><h1>{t("自定义配置", "Custom configuration")}</h1></div>
      <button className="primary" disabled={definitions.isLoading || definitions.isError}
        onClick={(event) => openEditor(blankDraft(), event.currentTarget)} ref={addButtonRef} type="button">
        <Plus aria-hidden="true" size={15} />{t("添加供应商", "Add provider")}</button></div>
      {notice && <p aria-live="polite" className="v2-provider-notice"><Check aria-hidden="true" size={15} />{notice}</p>}
      {definitions.isLoading && <div className="v2-provider-message"><p>{t("正在读取供应商…", "Loading providers…")}</p></div>}
      {definitions.isError && <div className="v2-provider-message" role="alert">
        <CircleAlert aria-hidden="true" size={22} /><strong>{t("无法读取供应商", "Could not load providers")}</strong>
        <p>{definitions.error instanceof Error ? definitions.error.message : t("请求失败", "Request failed")}</p>
        <button onClick={() => void definitions.refetch()} type="button">{t("重试", "Retry")}</button></div>}
      {credentials.error && <p role="status">{credentials.error}</p>}
      {!definitions.isLoading && !definitions.isError && <section aria-label={t("自定义供应商", "Custom providers")} aria-busy={credentials.loading} className="v2-settings-section v2-provider-list">
        {providers.length === 0 && <div className="v2-provider-message"><Server aria-hidden="true" size={24} />
          <strong>{t("还没有自定义供应商", "No custom providers yet")}</strong></div>}
        {providers.map((provider) => {
          const configured = credentials.configured.get(provider.id);
          const keyStatus = configured ? t("密钥已存储", "Key stored") : permitsKeylessLocalProvider(provider)
            ? t("本机 · 可不填密钥", "Local · Key optional") : configured === false ? t("无系统密钥", "No system key") : "";
          return <button className="v2-provider-row" key={provider.id}
            onClick={(event) => openEditor(draftFromDefinition(provider), event.currentTarget)} type="button">
            <span className="v2-provider-mark"><Server aria-hidden="true" size={18} /></span>
            <span className="v2-provider-row-copy"><strong>{provider.display_name}</strong>
              <small>{provider.id} · {provider.default_model}</small></span>
            <span className="v2-provider-tags"><i className={provider.enabled ? "is-ready" : ""}>
              {provider.enabled ? t("已启用", "Enabled") : t("已停用", "Disabled")}</i>
              {keyStatus && <i>{keyStatus}</i>}
              <i>{searchModeLabel(t, provider.search_mode)}</i></span>
            <ChevronRight aria-hidden="true" size={16} /></button>;
        })}
      </section>}
    </>;
  }

  const configuredCredential = credentials.configured.get(draft.id);
  const modelOptions = normalizeModels(draft.models);
  const quickSetup = Boolean(initialPreset);

  const parsedDraftDefinition = definitionFromDraft(t, draft).definition;
  const keylessLocal = permitsKeylessLocalProvider(parsedDraftDefinition);
  const modelField = <label>{t("默认模型", "Default model")}<select disabled={modelOptions.length === 0}
    onChange={(event) => update("defaultModel", event.target.value)}
    value={!draft.defaultModel ? modelOptions[0] : modelOptions.includes(draft.defaultModel) ? draft.defaultModel : ""}>
    <option value="" disabled>{t("选择默认模型", "Choose default model")}</option>
    {modelOptions.map((model) => <option key={model} value={model}>{model}</option>)}</select></label>;
  const credentialField = <><div className="v2-provider-credential-row" aria-busy={credentials.loading}><label>API Key
    <input aria-describedby="provider-key-help" autoComplete="new-password"
      disabled={!client.hasProviderCredentials} onChange={(event) => update("apiKey", event.target.value)}
      placeholder={configuredCredential ? t("留空以保留现有密钥", "Leave blank to keep the existing key") : t("粘贴提供商的 API Key", "Paste the provider's API key")}
      ref={quickSetup ? firstFieldRef : undefined} type="password" value={draft.apiKey} /></label>
    {configuredCredential && <button className="v2-settings-button" disabled={busy || !client.hasProviderCredentials}
      onClick={() => setRemoveKeyOpen(true)} ref={removeKeyButtonRef} type="button"><KeyRound aria-hidden="true" size={14} />{t("移除密钥", "Remove key")}</button>}</div>
    <p className="v2-provider-help" id="provider-key-help">{!client.hasProviderCredentials
      ? t("当前连接不支持保存密钥。", "This connection cannot save API keys.")
      : credentials.error || (keylessLocal ? t("本机模型未引用凭据，可留空并进行连接验证。", "You can test this local model without a key.")
        : t("密钥保存在系统凭据管理器中。", "Keys are stored in your system credential manager."))}</p>
  </>;
  const syncCredentialField = <label className="v2-provider-check v2-provider-sync"><input checked={draft.syncCredentialReference}
    onChange={(event) => update("syncCredentialReference", event.target.checked)} type="checkbox" />
    <span><strong>{t("自动插入凭据引用", "Insert credential references automatically")}</strong>
      <small>{t("保存新密钥时更新请求头中的 $credential。", "Update $credential in request headers when saving a new key.")}</small></span></label>;
  const searchPolicyField = <label className="is-wide">{t("搜索方式", "Search method")}<select aria-label={t("搜索方式", "Search method")} onChange={(event) => {
    const mode = event.target.value as ProviderDraft["searchMode"];
    setDraft((current) => current ? { ...current, searchMode: mode,
      nativeSearchDeclared: mode === "provider_native" || current.nativeSearchDeclared } : current);
    setError("");
    setNotice("");
    setHarnessError("");
    setDiagnostic(null);
    setPreparedDefinition(null);
    setQualification(null);
  }} value={draft.searchMode}>
    <option value="disabled">{t("关闭", "Off")}</option><option value="auto">{t("自动选择", "Automatic")}</option>
    <option value="web">{t("普通网页搜索（DuckDuckGo）", "Web search (DuckDuckGo)")}</option>
    <option value="searxng">SearXNG</option>
    <option disabled={knownNativeSearchUnsupported(draft.endpointURL, draft.transport)} value="provider_native">{t("供应商内置搜索", "Provider search")}</option>
  </select>
    {draft.searchMode === "provider_native" && <small>{t("由所选模型联网搜索。搜索和回答会消耗模型额度。", "Uses the selected model’s built-in search. Model usage applies.")}</small>}
    {draft.searchMode === "web" && <small>{t("搜索查询会发送到 DuckDuckGo，网页访问遵循当前任务的网页访问范围。", "Queries go to DuckDuckGo. The task’s web access permissions still apply.")}</small>}
    {draft.searchMode === "auto" && <small>{t("优先使用已验证的原生搜索，其次使用已配置的 SearXNG。", "Prefers verified native search, then a configured SearXNG service.")}</small>}
    {draft.searchMode === "searxng" && <small>{t("请在桌面启动配置中设置 SearXNG 地址。", "Set the SearXNG URL in desktop startup settings.")}</small>}
  </label>;

  const parsedCapabilities = parseAdvancedJSON(t, draft.advancedJSON).value;
  const modelCapabilities = isRecord(parsedCapabilities?.model_capabilities) ? parsedCapabilities.model_capabilities : {};
  const capabilitiesError = parsedCapabilities ? modelCapabilitiesError(t, parsedCapabilities, modelOptions) : undefined;
  const policyControlsError = parsedCapabilities ? providerPolicyControlsError(parsedCapabilities, t) : undefined;
  const policyError = parsedCapabilities ? providerModelPolicyError(parsedCapabilities, t) : undefined;
  const policyGroups = providerModelGroups(modelOptions, parsedCapabilities ?? {});
  const modelPolicies = isRecord(parsedCapabilities?.model_context_windows) ? parsedCapabilities.model_context_windows : {};
  const changePolicy = (wireModel: string, policy: ProviderModelPolicy | null) => {
    if (!parsedCapabilities || policyControlsError) return;
    // Local planning values do not change the catalog request's endpoint or
    // authentication. Keep returned limits visible while the user edits them.
    update("advancedJSON", JSON.stringify(withProviderModelPolicy(parsedCapabilities, wireModel, policy), null, 2), true);
  };

  const needsCredential = !configuredCredential && !keylessLocal;
  const savedConfiguration = Boolean(draft.existing && parsedDraftDefinition && !draft.apiKey &&
    definitionFingerprint(parsedDraftDefinition) === definitionFingerprint(draft.existing));
  const harnessControlAvailable = client.hasModelControl &&
    typeof client.diagnoseProvider === "function" && typeof client.qualifyModelHarness === "function";
  const qualificationFailed = qualification && !qualificationPassed(qualification);
  const harnessBlocker = !savedConfiguration ? t("当前更改尚未保存，保存后可测试。", "Save changes before testing.")
      : needsCredential && client.hasProviderCredentials && !credentials.loading && !credentials.error
        ? t("请先保存 API Key。", "Save an API key first.")
        : !harnessControlAvailable ? t("当前连接不支持模型诊断。", "Model diagnostics are unavailable on this connection.")
          : !draft.enabled ? t("启用并保存供应商后可测试。", "Enable and save the provider before testing.") : "";
  const identityFields = <>
    <label>{t("供应商 ID", "Provider ID")}<input autoComplete="off" disabled={Boolean(draft.existing)}
      maxLength={64} onChange={(event) => update("id", event.target.value)}
      placeholder={t("例如 acme-ai", "For example, acme-ai")} ref={!quickSetup && !draft.existing ? firstFieldRef : undefined} required spellCheck={false}
      value={draft.id} /></label>
    <label>{t("显示名称", "Display name")}<input autoComplete="organization" maxLength={128}
      onChange={(event) => update("displayName", event.target.value)}
      placeholder={t("例如 Acme AI", "For example, Acme AI")} ref={!quickSetup && draft.existing ? firstFieldRef : undefined}
      required value={draft.displayName} /></label>
  </>;
  const connection = <section className="v2-provider-fields" data-provider-tab="connection">
    {quickSetup && credentialField}
    <div className="v2-provider-grid">
      {!quickSetup && identityFields}
      <label className="is-wide">{t("请求地址", "Endpoint")}<input inputMode="url"
        onChange={(event) => {
          invalidateDiscovery();
          const endpointURL = event.target.value;
          setDraft((current) => current ? { ...current, endpointURL,
            ...(knownNativeSearchUnsupported(endpointURL, current.transport) ? {
              searchMode: current.searchMode === "provider_native" ? "auto" : current.searchMode,
              nativeSearchDeclared: false,
            } : {}),
          } : current);
          setError(""); setNotice(""); setHarnessError(""); setDiagnostic(null); setQualification(null); setPreparedDefinition(null);
        }}
        placeholder="https://api.example.com/v1/chat/completions" required type="url"
        value={draft.endpointURL} /></label>
      <label>{t("协议", "Protocol")}<select ref={transportRef} onChange={(event) => {
        invalidateDiscovery();
        const transport = event.target.value as ProviderDraft["transport"];
        setDraft((current) => current ? {
          ...current,
          transport,
          // Transport compatibility does not declare hosted-search support.
          // Keep an explicit declaration only while its transport can use it.
          ...(transport !== "openai_responses" ? {
            searchMode: current.searchMode === "provider_native" ? "auto" : current.searchMode,
            nativeSearchDeclared: false,
          } : {}),
        } : current);
        setError("");
        setNotice("");
        setHarnessError("");
        setDiagnostic(null);
        setQualification(null);
        setPreparedDefinition(null);
      }} value={draft.transport}>
        <option value="openai_chat_completions">OpenAI Chat Completions</option>
        <option value="openai_responses">OpenAI Responses</option>
        <option value="anthropic_messages">Anthropic Messages</option>
      </select></label>
      {modelOptions.length ? modelField : <div className="v2-model-first-choice">
        <span>{t("默认模型", "Default model")}</span>
        <button className="v2-settings-button" onClick={() => {
          setTab("models");
          requestAnimationFrame(() => manualModelRef.current?.focus());
        }} type="button">
          <Plus size={14} aria-hidden="true" />{t("添加模型", "Add a model")}</button>
      </div>}
      {quickSetup && identityFields}
    </div>
    {!quickSetup && credentialField}
  </section>;
  const models = (
      <section className="v2-provider-fields" data-provider-tab="models" aria-labelledby="provider-models-title">
        <header><h2 id="provider-models-title">{t("可用模型", "Available models")}</h2>
          <button className="v2-settings-button" disabled={busy || discoveryBusy || typeof client.discoverProviderModels !== "function"}
            onClick={() => void discoverModels()} type="button">
            {discoveryBusy && <LoaderCircle aria-hidden="true" className="spin" size={14} />}
            {discoveryBusy ? t("正在获取模型…", "Fetching models…") : t("获取模型列表", "Fetch models")}</button></header>
        <div className="v2-provider-grid">
          <div className="v2-provider-model-add is-wide"><label>{t("手动添加模型", "Add model manually")}<input autoComplete="off" ref={manualModelRef}
            onChange={(event) => setManualModel(event.target.value)} placeholder={t("输入完整模型名称", "Enter the full model name")} spellCheck={false} value={manualModel}
            onKeyDown={(event) => {
              if (event.key !== "Enter" || event.nativeEvent.isComposing || event.keyCode === 229) return;
              event.preventDefault();
              if (manualModel.trim() && mergeModels(normalizeModels(manualModel))) setManualModel("");
            }} /></label><button className="v2-settings-button" disabled={!manualModel.trim() || busy}
            onClick={() => { if (mergeModels(normalizeModels(manualModel))) setManualModel(""); }} type="button">
            <Plus aria-hidden="true" size={14} />{t("添加模型", "Add model")}</button></div>
          <label className="is-wide">{t("模型列表", "Model list")}<textarea aria-describedby="provider-models-help"
            aria-label={t("模型列表", "Model list")}
            onChange={(event) => {
              const models = event.target.value;
              setDraft((current) => current ? draftWithModels(t, current, models, discoveredModels) : current);
              setError(""); setNotice(""); setHarnessError(""); setDiagnostic(null); setQualification(null); setPreparedDefinition(null);
            }}
            placeholder={"model-a\nmodel-b"} rows={3} spellCheck={false} value={draft.models} />
            <small id="provider-models-help">{t(`每行一个或用逗号分隔（${modelOptions.length}/128）。移除模型也会清除其图片设置。`,
              `One per line or comma-separated (${modelOptions.length}/128). Removing a model also clears its image settings.`)}</small></label>
          {typeof client.discoverProviderModels !== "function" && <p className="v2-provider-field-help is-wide">{t("此服务仅支持手动输入完整模型名。", "This service accepts full model names entered manually.")}</p>}
          {discoveryError && <p className="v2-inline-error is-wide" role="alert">{discoveryError}</p>}
          {discoveredModels && <div aria-label={t("获取到的模型", "Fetched models")} className="v2-provider-discovery is-wide">
            <p aria-live="polite">{discoveredModels.length ? t(`找到 ${discoveredModels.length} 个模型`, `${discoveredModels.length} models found`) : t("服务没有返回模型。可手动添加模型名。", "No models returned. Enter a model name manually.")}</p>
            {discoveredModels.some((model) => model.output_token_limit) && <p>{t("保存后，已添加的模型会使用供应商返回的输出上限，并保留更低的自定义限制。",
              "Saving applies the reported output limits to added models and keeps lower custom limits.")}</p>}
            {discoveryTruncated && <p>{t("结果不完整，可手动添加未列出的模型。", "The list is incomplete. Unlisted models can be entered manually.")}</p>}
            <div className="v2-provider-discovery-options">{discoveredModels.map((model) => {
              const added = modelOptions.includes(model.id);
              return <label className="v2-provider-check" key={model.id}><input type="checkbox"
                aria-label={t(`选择模型 ${model.id}`, `Select model ${model.id}`)} checked={added || selectedDiscoveredModels.includes(model.id)} disabled={added}
                onChange={(event) => setSelectedDiscoveredModels((current) => event.target.checked ? [...current, model.id] : current.filter((id) => id !== model.id))} />
                <span><strong>{model.id}{added ? t(" · 已添加", "· Added") : ""}</strong>
                  {model.display_name && model.display_name !== model.id && <small>{model.display_name}</small>}
                  {model.reasoning_efforts?.length ? <small>{t("推理强度 ", "Reasoning effort ")}{model.reasoning_efforts.join(" · ")}</small> : null}
                  {model.reasoning_unsupported && <small>{t("不支持推理强度", "Reasoning effort unsupported")}</small>}
                  {(model.input_token_limit !== undefined || model.output_token_limit !== undefined) && <small>{t("供应商上限 ", "Provider limits ")}{model.input_token_limit !== undefined && t(`上下文/输入 ${model.input_token_limit.toLocaleString(t("zh-CN", "en-US"))} token`, `Context/input ${model.input_token_limit.toLocaleString(t("zh-CN", "en-US"))} tokens`)}
                    {model.input_token_limit !== undefined && model.output_token_limit !== undefined && " · "}
                    {model.output_token_limit !== undefined && t(`输出 ${model.output_token_limit.toLocaleString(t("zh-CN", "en-US"))} token`, `Output ${model.output_token_limit.toLocaleString(t("zh-CN", "en-US"))} tokens`)}</small>}
                </span></label>;
            })}</div>
            {discoveredModels.length > 0 && <button className="v2-settings-button" disabled={!selectedDiscoveredModels.some((model) => !modelOptions.includes(model))}
              onClick={() => { if (mergeModels(selectedDiscoveredModels)) setSelectedDiscoveredModels([]); }} type="button">{t("添加所选模型", "Add selected models")}</button>}
          </div>}
        </div>
      </section>
  );
  const limits = (
      <section className="v2-provider-fields" data-provider-tab="limits" aria-labelledby="provider-output-title">
        <header><div><h2 id="provider-output-title">{t("模型输出限制", "Model output limits")}</h2>
          <p>{t("自动模式使用已知的单次输出上限。自定义模式使用默认输出。可用上下文和任务预算会限制实际输出，推理也计入其中。",
            "Automatic mode uses the known per-request limit. Custom mode uses the default output. Available context and task budgets limit the total, including reasoning.")}</p></div></header>
        <div className="v2-provider-grid">
          {!modelOptions.length && <p className="v2-provider-field-help is-wide">{t("先填写模型列表。", "Enter models first.")}</p>}
          {!parsedCapabilities && <p className="v2-provider-field-help is-wide">{t("请先在“高级”中修正 JSON。", "Fix the JSON under Advanced first.")}</p>}
          {policyControlsError && <p className="v2-provider-field-help is-wide" role="alert">{policyControlsError}</p>}
          {policyError && <p className="v2-provider-field-help is-wide" role="alert">{policyError}</p>}
          {policyGroups.map(({ wireModel, aliases }) => {
            const inherited = inheritedProviderModelPolicy(draft.endpointURL, draft.transport, wireModel, parsedCapabilities ?? {});
            const custom = Object.hasOwn(modelPolicies, wireModel);
            const rawPolicy = modelPolicies[wireModel];
            const invalidShape = custom && !policyShape(rawPolicy);
            const policy = custom && policyShape(rawPolicy) ? rawPolicy : inherited.policy;
            const providerLimit = inherited.reportedOutput ?? (inherited.source === "known" ? inherited.policy.max_output_tokens : undefined);
            const disabled = !parsedCapabilities || Boolean(policyControlsError) || invalidShape;
            const source = custom ? t("自定义", "Custom") : inherited.source === "catalog" ? t("供应商返回的上限", "Provider catalog")
              : inherited.source === "known" ? t("已知模型上限", "Known model limits") : t("估算值，供应商上限未知", "Estimate, provider limits unknown");
            return <article aria-label={t(`${wireModel} 输出策略`, `${wireModel} output policy`)} className="v2-provider-policy is-wide" key={wireModel}>
              <div className="v2-provider-policy-heading"><strong>{aliases.join(" / ")}</strong><span>{source}</span></div>
              {(aliases.length > 1 || aliases[0] !== wireModel) &&
                <p>{t(`以上名称共用 ${wireModel} 的限制。`, `These names share the limits for ${wireModel}.`)}</p>}
              {custom && inherited.reportedInput !== undefined && inherited.reportedInput < policy.window_tokens &&
                <p>{t(`根据供应商返回的限制，上下文窗口最多为 ${inherited.reportedInput.toLocaleString("zh-CN")} token。`,
                  `The provider limit caps the context window at ${inherited.reportedInput.toLocaleString("en-US")} tokens.`)}</p>}
              {custom && providerLimit !== undefined && providerLimit < policy.max_output_tokens &&
                <p>{t(`供应商将单次输出限制在 ${providerLimit.toLocaleString("zh-CN")} token 以内。`,
                  `The provider limits output to ${providerLimit.toLocaleString("en-US")} tokens per request.`)}</p>}
              <label className="v2-provider-check"><input aria-label={t(`${wireModel} 自定义输出限制`, `${wireModel} custom output limits`)} type="checkbox" checked={custom} disabled={disabled}
                onChange={(event) => changePolicy(wireModel, event.target.checked ? inherited.policy : null)} />{t("自定义输出限制", "Customize output limits")}</label>
              <div className="v2-provider-policy-fields">{([
                ["default_output_tokens", t("默认输出 token", "Default output tokens"), 1, 1000000],
                ["max_output_tokens", t("单次输出上限 token", "Maximum output tokens per request"), 1, 1000000],
                ["window_tokens", t("上下文窗口 token", "Context window tokens"), 4096, 2097152],
              ] as const).map(([field, label, min, max]) => <label key={field}>{label}<input type="number" inputMode="numeric"
                aria-label={`${wireModel} ${label}`} min={min} max={max} step={1} disabled={disabled || !custom} value={policy[field] || ""}
                onChange={(event) => {
                  const value = Number(event.target.value);
                  changePolicy(wireModel, { ...policy, [field]: Number.isFinite(value) ? value : 0 });
                }} /></label>)}</div>
              {custom && <p>{t("默认输出不能超过单次上限。单次上限最多 1,000,000 token，须比上下文窗口少至少 1,025 token。",
                "The default cannot exceed the per-request limit. Keep that limit at or below 1,000,000 tokens and at least 1,025 below the context window.")}</p>}
            </article>;
          })}
        </div>
      </section>
  );
  const features = <>
      <section className="v2-provider-fields" aria-labelledby="provider-search-title">
        <header><h2 id="provider-search-title">{t("网页搜索", "Web search")}</h2></header>
        <div className="v2-provider-grid">
          {searchPolicyField}
          <label className="v2-provider-check is-wide"><input aria-label={t("供应商支持内置搜索", "Provider supports built-in search")}
            checked={draft.nativeSearchDeclared}
            disabled={draft.searchMode === "provider_native" || knownNativeSearchUnsupported(draft.endpointURL, draft.transport)}
            onChange={(event) => update("nativeSearchDeclared", event.target.checked)} type="checkbox" />
            <span><strong>{t("供应商支持内置搜索", "Provider supports built-in search")}</strong>
              <small>{t("首次搜索会发送验证请求，可能产生 API 费用。网页读取仍受任务权限限制。", "The first search sends a verification request that may incur API charges. Task permissions apply to page reads.")}</small></span></label>
        </div>
      </section>
      <section className="v2-provider-fields" aria-labelledby="provider-images-title">
        <header><div><h2 id="provider-images-title">{t("图片输入", "Image input")}</h2><p>{t("原始图片会发送到此供应商的请求地址。", "Original images are sent to this provider’s endpoint.")}</p></div></header>
        <div className="v2-provider-grid">{modelOptions.map((model) => {
          const capability = modelCapabilities[model];
          const state = isRecord(capability) && ["supported", "unsupported", "unknown"].includes(String(capability.vision)) ? String(capability.vision) : "unknown";
          return <label key={model}>{model}<select aria-label={t(`${model} 图片输入`, `${model} image input`)} disabled={!parsedCapabilities || Boolean(capabilitiesError)}
            value={state} onChange={(event) => {
              if (!parsedCapabilities || capabilitiesError) return;
              update("advancedJSON", JSON.stringify({ ...parsedCapabilities,
                model_capabilities: { ...modelCapabilities, [model]: { vision: event.target.value } } }, null, 2));
            }}><option value="unknown">{t("尚未确认", "Unconfirmed")}</option><option value="supported">{t("支持图片", "Images supported")}</option><option value="unsupported">{t("不支持图片", "Images unsupported")}</option></select></label>;
        })}
        {!modelOptions.length && <p className="v2-provider-field-help is-wide">{t("先填写模型列表。", "Enter models first.")}</p>}
        {!parsedCapabilities && <p className="v2-provider-field-help is-wide">{t("请先在“高级”中修正 JSON。", "Fix the JSON under Advanced first.")}</p>}
        {capabilitiesError && <p className="v2-provider-field-help is-wide">{capabilitiesError}</p>}
        </div>
      </section>
  </>;
  const advanced = <section className="v2-provider-fields" data-provider-tab="advanced" aria-labelledby="provider-json-title">
    <div className="v2-provider-grid">
          <label>{t("备注", "Notes")}<input maxLength={2048}
            onChange={(event) => update("note", event.target.value)}
            placeholder={t("可选，例如团队账号", "Optional, for example a team account")} value={draft.note} /></label>
          <label>{t("官网链接", "Website")}<input inputMode="url"
            onChange={(event) => update("websiteURL", event.target.value)}
            placeholder={t("https://example.com（可选）", "https://example.com (optional)")} type="url" value={draft.websiteURL} /></label>
    </div>
    <header><h2 id="provider-json-title">{t("高级 JSON", "Advanced JSON")}</h2>
          <button className="v2-settings-button" onClick={insertCredentialReference} type="button">
            <KeyRound aria-hidden="true" size={14} />{t("插入凭据引用", "Insert credential reference")}</button></header>
        <label className="v2-provider-json">
          <textarea aria-label={t("高级 JSON", "Advanced JSON")} onChange={(event) => update("advancedJSON", event.target.value)}
            spellCheck={false} value={draft.advancedJSON} /></label>
    {syncCredentialField}
    <p className="v2-provider-help">{t("如有明文密钥，保存前会要求确认迁移。",
      "Saving a plaintext key requires confirmation to move it to system storage.")}</p>
  </section>;

  return <div className="v2-model-editor">
    <header className="v2-settings-heading v2-provider-editor-heading">
      <button aria-label={onExit ? t("返回模型目录", "Back to model catalog") : t("返回供应商列表", "Back to providers")}
        disabled={busy || harnessBusy} onClick={closeEditor} type="button">
        <ArrowLeft aria-hidden="true" size={17} /></button>
      <h1>{draft.existing ? t(`编辑 ${draft.existing.display_name}`, `Edit ${draft.existing.display_name}`)
        : initialPreset ? t(`连接 ${initialPreset.displayName}`, `Connect ${initialPreset.displayName}`)
          : t("添加供应商", "Add provider")}</h1>
      <label className="v2-provider-enabled"><input checked={draft.enabled} disabled={busy || harnessBusy}
        onChange={(event) => update("enabled", event.target.checked)} type="checkbox" />
        <span aria-hidden="true"><i /></span>{t("启用", "Enable")}</label>
    </header>
    <form className="v2-provider-form" onFocus={revealProviderControl}
      onInvalid={(event) => {
        const control = event.target as HTMLInputElement;
        if (!control.closest('[role="tabpanel"][hidden]')) return;
        event.preventDefault();
        const target = control.closest<HTMLElement>("[data-provider-tab]")?.dataset.providerTab;
        if (target) {
          setTab(target as ProviderTab);
          setError(control.validationMessage);
          requestAnimationFrame(() => control.focus());
        }
      }}
      onSubmit={(event) => { event.preventDefault(); save(); }}>
      <fieldset className="v2-provider-operation-lock" disabled={busy || harnessBusy}>
        <SettingsTabs<ProviderTab> label={t("供应商设置", "Provider settings")} value={tab} onChange={setTab}
          items={[
            { id: "connection", label: t("连接", "Connection"), content: connection },
            { id: "models", label: t("模型列表", "Models"), content: models },
            { id: "limits", label: t("输出限制", "Output limits"), content: limits },
            { id: "features", label: t("搜索与图片", "Search and images"), content: features },
            { id: "advanced", label: t("高级", "Advanced"), content: advanced },
          ]} />
        {(prepareForDraft || (draft.existing && tab === "connection")) &&
          <div className="v2-model-verification">
            <div className="v2-settings-actions">
              {!prepareForDraft && <button className="v2-settings-button" disabled={needsCredential || Boolean(harnessBlocker) || busy || harnessBusy}
                onClick={() => setHarnessConfirmOpen(true)} ref={harnessButtonRef} type="button">
                {harnessBusy ? <LoaderCircle aria-hidden="true" className="spin" size={14} />
                  : <ShieldCheck aria-hidden="true" size={14} />}
                {harnessBusy ? t("正在验证…", "Verifying…") : t("测试连接与模型", "Test connection and model")}</button>}
              {prepareForDraft && preparedDefinition && (harnessError || qualificationFailed) && <button className="v2-settings-button"
                disabled={busy || harnessBusy} onClick={() => void prepareSavedProvider(preparedDefinition)}
                ref={harnessButtonRef} type="button"><ShieldCheck aria-hidden="true" size={14} />{t("重新检查", "Recheck")}</button>}
              {prepareForDraft ? <p>{t("保存后最多调用两次模型，可能产生费用。检查通过后自动返回草稿。",
                "Saving makes up to two model calls. Charges may apply. A successful check returns you to the draft.")}</p>
                : harnessBlocker && <p>{harnessBlocker}</p>}
            </div>
            {diagnostic && <div className="v2-settings-actions">
              <p role={diagnostic.status === "reachable" ? "status" : "alert"} aria-label={t("连接诊断结果", "Connection diagnostic results")}>
                {diagnostic.model} · {modelCheckResultLabel(t, diagnostic)} · {diagnostic.duration_ms} ms
              </p>
              {diagnostic.suggested_transport === "openai_responses" && draft.transport === "openai_chat_completions" &&
                !harnessBlocker && <button className="v2-settings-button" type="button" onClick={() => {
                  update("transport", "openai_responses");
                  transportRef.current?.focus();
                }}>{t("切换为 Responses", "Switch to Responses")}</button>}
            </div>}
            {qualification && <p role={qualificationFailed ? "alert" : "status"} aria-label={t("模型兼容性检查结果", "Model compatibility results")}>
              {qualificationFailed && t("模型检查未通过 · ", "Model check failed · ")}
              {modelCheckResultLabel(t, qualification)}
              {t(` · ${qualification.model_calls} 次调用`, ` · ${qualification.model_calls} model calls`)}
              {!qualificationFailed && qualification.harness.qualified_at && t(` · 验证于 ${timestampLabel(t, qualification.harness.qualified_at)}`,
                ` · Verified ${timestampLabel(t, qualification.harness.qualified_at)}`)}
              {!qualificationFailed && qualification.harness.expires_at && t(` · 有效期至 ${timestampLabel(t, qualification.harness.expires_at)}`,
                ` · Expires ${timestampLabel(t, qualification.harness.expires_at)}`)}
            </p>}
            {harnessError && <p role="alert">{harnessError}</p>}
          </div>}

        {error && <p className="v2-inline-error v2-provider-error" role="alert">
          <CircleAlert aria-hidden="true" size={16} />{error}</p>}
        {notice && <p aria-live="polite" className="v2-provider-notice"><Check aria-hidden="true" size={15} />{notice}</p>}
        <footer className="v2-provider-actions">
          {draft.existing && <button className="danger-quiet" disabled={busy}
            onClick={() => setDeleteOpen(true)} ref={deleteButtonRef} type="button">
            <Trash2 aria-hidden="true" size={15} />{t("删除供应商", "Delete provider")}</button>}
          <span />
          <button disabled={busy} onClick={closeEditor} type="button">{t("取消", "Cancel")}</button>
          <button className="primary" disabled={busy} ref={saveButtonRef} type="submit">
            <Save aria-hidden="true" size={15} />{prepareForDraft && harnessBusy ? t("正在检查模型…", "Checking model…")
              : busy ? t("正在保存…", "Saving…") : prepareForDraft ? t("保存并检查", "Save and check") : t("保存", "Save")}</button>
        </footer>
      </fieldset>
    </form>

    <V2ConfirmDialog busy={busy} confirmLabel={t("移除密钥", "Remove key")} danger
      description={t("将从系统凭据管理器移除密钥。此供应商的其他设置会保留。",
        "This removes the key from system credentials and keeps the other provider settings.")}
      onCancel={() => setRemoveKeyOpen(false)} onConfirm={() => void removeCredential()}
      open={removeKeyOpen} returnFocusRef={removeKeyButtonRef}
      title={t(`移除 ${draft.displayName || draft.id} 的密钥？`, `Remove the key for ${draft.displayName || draft.id}?`)} />
    <V2ConfirmDialog busy={busy} confirmLabel={t("删除", "Delete")} danger
      description={configuredCredential !== false
        ? t("同时删除系统凭据（如有）。若仍有任务使用此供应商或配置已更改，原凭据会保留。",
          "This also removes the saved key, if any. The key is kept if the provider is still in use or its settings changed.")
        : t("将移除这个供应商及其模型。如果仍在使用，请先改选其他模型。",
          "This removes the provider and its models. Switch any tasks using them to another model first.")}
      onCancel={() => setDeleteOpen(false)} onConfirm={() => void removeDefinition()}
      open={deleteOpen} returnFocusRef={deleteButtonRef} title={t(`删除 ${draft.displayName || draft.id}`, `Delete ${draft.displayName || draft.id}`)} />
    <V2ConfirmDialog busy={busy} confirmLabel={t("迁移并保存", "Migrate and save")} danger
      description={t("高级 JSON 中的明文密钥会移入系统凭据管理器，原位置将替换为 $credential 引用。",
        "The plaintext key in advanced JSON will move to system credentials and be replaced with a $credential reference.")}
      onCancel={() => { migrationSecretRef.current = ""; setMigration(null); }}
      onConfirm={confirmMigration} open={Boolean(migration)} returnFocusRef={saveButtonRef}
      title={t("迁移明文密钥？", "Migrate plaintext key?")} />
    <V2ConfirmDialog busy={harnessBusy} confirmLabel={t("开始验证", "Start verification")}
      description={t(`将测试 ${draft.displayName || draft.id} 的连接。通过后，检查 ${draft.defaultModel} 通常还需要两次模型调用，供应商可能按这些调用计费。`,
        `Test the connection to ${draft.displayName || draft.id}. If it succeeds, checking ${draft.defaultModel} usually makes two more model calls. Charges may apply.`)}
      onCancel={() => setHarnessConfirmOpen(false)} onConfirm={() => void verifyHarness()}
      open={harnessConfirmOpen} returnFocusRef={harnessButtonRef}
      title={t("测试连接与模型？", "Test connection and model?")} />
  </div>;
}
