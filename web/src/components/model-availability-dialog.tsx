import { useRef, useState, type RefObject } from "react";
import { useMutation, useQuery, useQueryClient, type UseQueryResult } from "@tanstack/react-query";
import { Activity, Check } from "lucide-react";
import type { APIClient } from "../api/client";
import type { ModelAvailabilityView } from "../api/types";
import { useLocale, type LocaleText } from "../lib/locale";
import { modelCheckLabel, modelCheckResultLabel } from "./model-check-label";
import { modelDisplayName, useConversationModels } from "../v2/conversation-models";
import { SettingsDialog } from "../v2/components/settings-ui";
import { PriceSnapshotsSection } from "./price-snapshots-panel";

type Provider = ModelAvailabilityView["providers"][number];
export type ModelSettingsPanel = "diagnostics" | "pricing";

function statusLabel(provider: Provider, model: string, t: LocaleText) {
  if (provider.enabled === false) return t("已停用", "Disabled");
  if (provider.status !== "available") return modelCheckLabel(t, provider.status);
  const harness = provider.harnesses.find((item) => item.model === model);
  if (harness?.latest_qualification_status && harness.latest_qualification_status !== "available") {
    return modelCheckLabel(t, harness.latest_qualification_status);
  }
  return harness?.root_eligible ? t("可用", "Available") : t("待检查兼容性", "Compatibility check needed");
}

function Diagnostics({ client, query, refresh, onClose, trigger }: {
  client: APIClient;
  query: UseQueryResult<ModelAvailabilityView>;
  refresh: () => Promise<void>;
  onClose: () => void;
  trigger: RefObject<HTMLButtonElement | null>;
}) {
  const { t } = useLocale();
  const [includePresets, setIncludePresets] = useState(false);
  const all = (query.data?.providers ?? []).filter((provider) => provider.transport !== "mock");
  // The desktop registry also advertises sign-in methods with no linked account or models.
  const configured = all.filter((provider) => provider.custom || provider.status !== "not_configured" ||
    provider.configuration_error || (provider.enabled === false && provider.models.length > 0));
  const providers = includePresets ? all : configured;
  const [filter, setFilter] = useState("");
  const search = useRef<HTMLInputElement>(null);
  const check = useMutation({
    mutationFn: async ({ provider, model, compatibility }: { provider: string; model: string; compatibility: boolean }) =>
      compatibility
        ? client.qualifyModelHarness({ version: "model_harness_qualification.v1", provider, model, confirm_qualification: true })
        : client.diagnoseProvider({ version: "provider_diagnostic.v1", provider, model, confirm_diagnostic: true }),
    onSuccess: refresh,
  });
  const needle = filter.trim().toLowerCase();
  const matches = providers.flatMap((provider) => (provider.models.length ? provider.models : [""])
    .filter((model) => [provider.display_name, provider.name, model].some((text) => text?.toLowerCase().includes(needle)))
    .map((model) => ({
      provider, model,
      canCheck: client.hasModelControl && provider.enabled !== false && model !== "" &&
        (provider.status === "available" || provider.status === "not_configured"),
    })));
  const rows = matches.map(({ provider, model, canCheck }) => {
    const reference = `${provider.name}/${model}`;
    const harness = provider.harnesses.find((entry) => entry.model === model);
    const selected = check.variables?.model === model && check.variables.provider === provider.name;
    const result = selected ? check.data : undefined;
    const status = result && canCheck && provider.status === "available" ? "" : statusLabel(provider, model, t);
    return <li key={reference}>
      <div className="v2-model-diagnostic-row">
        <div>
          <strong>{model || provider.display_name || provider.name}</strong>
          <span>{[model && (provider.display_name || provider.name), status].filter(Boolean).join(" · ")}</span>
        </div>
        {canCheck && <div className="v2-settings-actions">
          <button aria-label={t(`诊断 ${reference}`, `Diagnose ${reference}`)}
            className="v2-settings-button" disabled={check.isPending}
            onClick={() => check.mutate({ provider: provider.name, model, compatibility: false })} type="button">
            {selected && check.isPending && !check.variables.compatibility
              ? t("测试中…", "Testing…") : t("测试连接", "Test connection")}
          </button>
          <button aria-label={t(`检查 ${reference} 兼容性`, `Check ${reference} compatibility`)}
            className="v2-settings-button" disabled={check.isPending || harness?.root_eligible}
            onClick={() => check.mutate({ provider: provider.name, model, compatibility: true })} type="button">
            {selected && check.isPending && check.variables.compatibility
              ? t("检查中…", "Checking…") : t("检查兼容性", "Check compatibility")}
          </button>
        </div>}
      </div>
      {result && <p role={result.failure_reason === "none" ? "status" : "alert"}>
        {modelCheckResultLabel(t, result)}
        {" · "}{result.duration_ms} ms
        {"model_calls" in result && t(` · ${result.model_calls} 次模型调用`, ` · ${result.model_calls} model calls`)}
      </p>}
      {selected && check.isError && <p role="alert">{check.error.message}</p>}
    </li>;
  });
  return <SettingsDialog open title={t("模型诊断", "Model diagnostics")} wide onClose={onClose} busy={check.isPending}
    returnFocusRef={trigger} initialFocusRef={query.isSuccess ? search : undefined}>
    <div className="v2-model-diagnostics">
      {typeof client.modelAvailability !== "function" &&
        <p role="status">{t("当前连接不支持模型诊断。", "Model diagnostics are unavailable on this connection.")}</p>}
      {query.isLoading && <p role="status">{t("正在读取模型…", "Loading models…")}</p>}
      {query.isError && <div className="v2-settings-actions" role="alert">{query.error.message}
        <button className="v2-settings-button" disabled={query.isFetching || check.isPending}
          onClick={() => void query.refetch()} type="button">{t("重试", "Retry")}</button></div>}
      {all.length > 0 && <div className="v2-model-diagnostic-filters">
        <input aria-label={t("搜索供应商或模型", "Search providers or models")} ref={search}
          disabled={check.isPending} onChange={(event) => setFilter(event.target.value)}
          placeholder={t("搜索供应商或模型", "Search providers or models")} type="search" value={filter} />
        {all.length !== configured.length && <select aria-label={t("诊断范围", "Diagnostic scope")}
          value={includePresets ? "all" : "configured"} disabled={check.isPending}
          onChange={(event) => setIncludePresets(event.target.value === "all")}>
          <option value="configured">{t("已接入", "Configured")}</option>
          <option value="all">{t("全部供应商", "All providers")}</option>
        </select>}
      </div>}
      {matches.some((match) => match.canCheck) &&
        <p>{t("测试连接调用模型一次，检查兼容性最多调用两次，可能产生费用。",
          "A connection test makes one model call. A compatibility check makes up to two. Charges may apply.")}</p>}
      {rows.length ? <ul role="list">{rows}</ul>
        : query.isSuccess && <p role="status">{needle ? t("没有匹配的模型。", "No matching models.") : t("请先添加供应商。", "Add a provider first.")}</p>}
    </div>
  </SettingsDialog>;
}

export function ModelAvailabilitySettings({ client, initialPanel }: { client: APIClient; initialPanel?: ModelSettingsPanel }) {
  const { t } = useLocale();
  const queryClient = useQueryClient();
  const [selection, setSelection] = useState("");
  const [diagnostics, setDiagnostics] = useState(initialPanel === "diagnostics");
  const diagnosticsTrigger = useRef<HTMLButtonElement>(null);
  const query = useQuery({
    queryKey: ["models", "availability"],
    queryFn: ({ signal }) => client.modelAvailability(signal),
    enabled: (diagnostics || !client.hasModelControl) && typeof client.modelAvailability === "function",
  });
  const refreshModelRoutes = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ["models", "availability"] }),
      queryClient.invalidateQueries({ queryKey: ["v2", "models", "available-routes"] }),
      queryClient.invalidateQueries({ predicate: (candidate) =>
        candidate.queryKey[0] === "v2" && candidate.queryKey[1] === "thread" &&
        candidate.queryKey.at(-1) === "model-route" }),
    ]);
  };
  const { catalog, selectable, defaultModel } = useConversationModels(client, true);
  const status = client.hasModelControl ? catalog : query;
  const named = !client.hasModelControl ? query.data?.routes.find((item) => item.name === "code") : undefined;
  const current = defaultModel ? `${defaultModel.provider_id}/${defaultModel.model}` : "";
  const options = selectable.map(({ provider_id, provider_name, model }) => ({
    provider: provider_id, model, reference: `${provider_id}/${model}`,
    label: `${provider_name || provider_id} / ${model}`,
  }));
  const chosen = options.find((option) => option.reference === selection);
  const changed = chosen && chosen.reference !== current;
  const save = useMutation({
    mutationFn: (choice: typeof options[number]) => client.selectModelRoute("code", {
      version: "model_route_control.v1", provider: choice.provider, model: choice.model,
    }),
    onSuccess: async () => {
      await refreshModelRoutes();
      setSelection("");
    },
  });
  const label = t("新对话默认模型", "Default model for new conversations");
  const readOnlyModel = named && named.provider !== "mock" ? `${named.provider} / ${named.model}` : undefined;
  const singleModel = defaultModel && (defaultModel.provider_id.startsWith("official-") && !defaultModel.model.includes("/")
    ? modelDisplayName(defaultModel.model) : options[0]?.label);
  return <section aria-label={t("模型偏好", "Model preferences")} className="v2-settings-section v2-model-preferences">
    <div className="v2-setting-row">
      <div><strong>{label}</strong>
        {changed && <p>{t("保存后，仍使用默认模型的任务也会切换。", "Tasks that follow the default will also switch.")}</p>}
      </div>
      <div className="v2-setting-value">
        {status.isLoading ? <span role="status">{t("正在读取模型…", "Loading models…")}</span>
          : status.isError ? <button className="v2-settings-button" onClick={() => void status.refetch()} type="button">
            {t("重新加载", "Reload")}</button>
          : !client.hasModelControl ? <span>{readOnlyModel ?? t("尚未设置", "Not set")}</span>
          : options.length < 2 ? <span>{singleModel ?? t("暂无可用模型", "No available models")}</span>
          : <>
            <select aria-label={label} disabled={save.isPending}
              onChange={(event) => { save.reset(); setSelection(event.target.value); }}
              value={chosen?.reference ?? current}>
              {options.map((option) => <option key={option.reference} value={option.reference}>{option.label}</option>)}
            </select>
            {changed && <button aria-label={t("保存新对话默认模型", "Save default model for new conversations")}
              className="v2-settings-button is-primary" disabled={save.isPending}
              onClick={() => save.mutate(chosen)} type="button">
              <Check aria-hidden="true" size={15} />{save.isPending ? t("保存中…", "Saving…") : t("保存", "Save")}
            </button>}
          </>}
      </div>
    </div>
    {status.isError && <p role="alert">{status.error.message}</p>}
    {save.isError && <p role="alert">{save.error.message}</p>}
    <div className="v2-settings-actions">
      <button className="v2-settings-button" ref={diagnosticsTrigger} onClick={() => setDiagnostics(true)} type="button">
        <Activity aria-hidden="true" size={15} />{t("模型诊断", "Model diagnostics")}
      </button>
      <PriceSnapshotsSection client={client} initialOpen={initialPanel === "pricing"} />
    </div>
    {diagnostics && <Diagnostics client={client} query={query} trigger={diagnosticsTrigger}
      refresh={refreshModelRoutes} onClose={() => setDiagnostics(false)} />}
  </section>;
}
