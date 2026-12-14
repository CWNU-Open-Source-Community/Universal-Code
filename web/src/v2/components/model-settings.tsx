import { useEffect, useRef, useState, type ReactNode } from "react";
import { ChevronRight, Plus, Server, UserRound } from "lucide-react";
import type { APIClient } from "../../api/client";
import type { ProviderDefinitionView } from "../../api/types";
import { ModelAvailabilitySettings, type ModelSettingsPanel } from "../../components/model-availability-dialog";
import { useLocale, type LocaleText } from "../../lib/locale";
import { V2ChatGPTAccountSettings, useChatGPTAuthStatus, type V2ReadyModelSource } from "./chatgpt-account-settings";
import { useProviderDefinitions, V2ProviderSettings } from "./provider-settings";
import { SettingsDialog } from "./settings-ui";

export type V2ModelProviderPreset = {
  id: string;
  providerName: string;
  modelName: string;
  icon: ReactNode;
  /** Undefined until the OS credential store reports this provider's status. */
  credentialConfigured?: boolean;
};

export type V2ModelSettingsProps = {
  client: APIClient;
  presets: readonly V2ModelProviderPreset[];
  credentialsLoading?: boolean;
  credentialError?: string;
  configuredKeys?: ReadonlyMap<string, boolean>;
  initialFocusID?: string;
  initialPanel?: ModelSettingsPanel;
  prepareForDraft?: boolean;
  onReady?: (source: V2ReadyModelSource) => void;
  onSelectPreset: (preset: V2ModelProviderPreset, trigger: HTMLButtonElement) => void;
};

function setupStateLabel(configured: boolean | undefined, t: LocaleText): string {
  if (configured === undefined) return "";
  return configured ? t("已保存 API Key", "API key saved") : t("尚未保存 API Key", "No API key saved");
}

export function V2ModelSettings({ client, presets, credentialsLoading, credentialError, configuredKeys,
  initialFocusID, initialPanel, onSelectPreset, prepareForDraft, onReady }: V2ModelSettingsProps) {
  const { t } = useLocale();
  const chatGPT = useChatGPTAuthStatus(client);
  const definitions = useProviderDefinitions(client);
  const providers = client.hasProviderDefinitions ? definitions.data?.providers ?? [] : [];
  const saved = new Map(providers.map((provider) => [provider.id, provider]));
  const configured = presets.filter((preset) => preset.credentialConfigured || saved.has(preset.id));
  const candidates = presets.filter((preset) => !configured.includes(preset));
  const custom = providers.filter((provider) => !presets.some((preset) => preset.id === provider.id));

  const accountStatus = client.hasChatGPTAuth && chatGPT.isSuccess ? chatGPT.data : undefined;
  const hasAccount = accountStatus?.accounts.some((account) => account.state === "connected");
  const hasSaved = Boolean(configured.length || custom.length || hasAccount);
  const [view, setView] = useState<"catalog" | "chatgpt" | { provider: ProviderDefinitionView | null }>("catalog");
  const [adding, setAdding] = useState(() => hasSaved && candidates.some((preset) => preset.id === initialFocusID));
  const [focusedID, setFocusedID] = useState<string>();
  const focusOnReturn = useRef(initialFocusID);
  const rows = useRef(new Map<string, HTMLButtonElement>());
  const addButton = useRef<HTMLButtonElement>(null);
  const customButtonRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (view !== "catalog" || focusOnReturn.current === undefined) return;
    const frame = requestAnimationFrame(() => {
      const trigger = rows.current.get(focusOnReturn.current ?? "");
      (trigger ?? (adding ? customButtonRef.current : addButton.current))?.focus();
      focusOnReturn.current = undefined;
    });
    return () => cancelAnimationFrame(frame);
  }, [view, adding]);

  const returnToCatalog = (id = "") => {
    focusOnReturn.current = id;
    setView("catalog");
    setAdding(adding && !id && hasSaved);
  };
  if (view === "chatgpt") {
    return <V2ChatGPTAccountSettings client={client} query={chatGPT} onExit={() => returnToCatalog("chatgpt")}
      prepareForDraft={prepareForDraft} onReady={onReady} />;
  }
  if (typeof view === "object") {
    return <V2ProviderSettings client={client} initialProvider={view.provider}
      onExit={returnToCatalog} prepareForDraft={prepareForDraft} onReady={onReady} />;
  }

  const chatGPTState = !client.hasChatGPTAuth ? t("登录未启用", "Sign-in disabled")
    : chatGPT.isError ? t("账户状态读取失败", "Could not load account")
      : chatGPT.isPending ? t("正在读取账户…", "Loading account…")
        : accountStatus?.login?.state === "waiting" ? t("等待登录", "Waiting for sign-in")
          : hasAccount ? t("账户已连接", "Account connected")
            : accountStatus?.available === false ? t("凭据库不可用", "Credential store unavailable")
              : t("登录", "Sign in");

  // A background refresh can finish after the user has already tabbed into
  // the first-run list. Keep that list in place until focus leaves it.
  const inline = !adding && (!hasSaved || candidates.some((preset) => preset.id === focusedID));
  const providerRow = (preset: V2ModelProviderPreset, definition?: ProviderDefinitionView) => {
    const provider = definition ?? saved.get(preset.id);
    const keyStatus = setupStateLabel(preset.credentialConfigured, t);
    const model = provider?.default_model || preset.modelName;
    const name = provider?.display_name || preset.providerName;
    const state = provider?.enabled === false ? t("已停用", "Disabled") : keyStatus;
    return <li key={preset.id}>
      <button aria-label={[name, model, state].filter(Boolean).join(t("，", ", "))}
        className="v2-model-card" data-model-provider-id={preset.id}
        ref={(button) => {
          if (button) rows.current.set(preset.id, button);
          else rows.current.delete(preset.id);
        }}
        onClick={(event) => definition ? setView({ provider: definition }) : onSelectPreset(preset, event.currentTarget)}
        type="button">
        <span aria-hidden="true" className="v2-model-card-icon">{preset.icon}</span>
        <span className="v2-model-card-copy"><strong>{name}</strong><span>{model}</span>
          {(preset.credentialConfigured || provider?.enabled === false) && <span>{state}</span>}</span>
        <ChevronRight size={15} aria-hidden="true" />
      </button>
    </li>;
  };
  const customButton = <button className="v2-settings-button" disabled={definitions.isLoading || definitions.isError}
    onClick={() => setView({ provider: null })} ref={inline ? addButton : customButtonRef} type="button">
    <Plus size={15} aria-hidden="true" />{t("自定义供应商", "Custom provider")}</button>;

  return <div className="v2-model-settings">
    <header className="v2-settings-heading">
      <h1>{t("模型", "Models")}</h1>
      {inline ? customButton : <button className="v2-settings-button is-primary" onClick={() => setAdding(true)}
        ref={addButton} type="button"><Plus aria-hidden="true" size={15} />{t("添加模型供应商", "Add provider")}</button>}
    </header>
    <ModelAvailabilitySettings client={client} initialPanel={initialPanel} />
    <section className="v2-settings-section">
      <h2>{t("模型供应商", "Model providers")}</h2>
      {credentialError && <p role="status">{credentialError}</p>}
      {definitions.isError && <div className="v2-settings-actions" role="alert">
        {t("无法读取已保存的供应商。", "Could not load saved providers.")}
        <button className="v2-settings-button" onClick={() => void definitions.refetch()} type="button">{t("重试", "Retry")}</button>
      </div>}
      <ul aria-label={t("模型供应商", "Model providers")} aria-busy={credentialsLoading}
        className="v2-model-catalog" role="list"
        onFocus={(event) => setFocusedID(event.target.dataset.modelProviderId)}
        onBlur={(event) => { if (!event.currentTarget.contains(event.relatedTarget)) setFocusedID(undefined); }}>
        {[
          ...configured.map((preset) => providerRow(preset)),
          ...custom.map((provider) => providerRow({ id: provider.id, icon: <Server />,
            providerName: provider.display_name, modelName: provider.default_model,
            credentialConfigured: configuredKeys?.get(provider.id) }, provider)),
          <li key="chatgpt-account">
            <button aria-label={t(`ChatGPT，订阅账户，${chatGPTState}`, `ChatGPT, subscription account, ${chatGPTState}`)}
              className="v2-model-card" onClick={() => setView("chatgpt")}
              ref={(button) => {
                if (button) rows.current.set("chatgpt", button);
                else rows.current.delete("chatgpt");
              }} type="button">
              <span aria-hidden="true" className="v2-model-card-icon"><UserRound /></span>
              <span className="v2-model-card-copy"><strong>ChatGPT</strong>
                <span>{t("订阅账户", "Subscription account")}</span><span>{chatGPTState}</span></span>
              <ChevronRight size={15} aria-hidden="true" />
            </button>
          </li>,
          ...(inline ? candidates.map((preset) => providerRow(preset)) : []),
        ]}
      </ul>
    </section>
    <SettingsDialog open={adding} title={t("添加模型供应商", "Add provider")} onClose={() => setAdding(false)}
      footer={customButton} returnFocusRef={addButton}>
      {candidates.length ? <ul aria-label={t("可添加的供应商", "Available providers")}
        className="v2-model-catalog" role="list">{candidates.map((preset) => providerRow(preset))}</ul>
        : <p>{t("已添加所有预设供应商，可以继续添加自定义供应商。", "All presets are in use. You can still add a custom provider.")}</p>}
    </SettingsDialog>
  </div>;
}
