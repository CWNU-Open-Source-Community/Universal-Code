import { useEffect, useMemo, useState } from "react";
import type { APIClient } from "../../api/client";
import type { ProviderDefinitionView } from "../../api/types";
import type { ModelSettingsPanel } from "../../components/model-availability-dialog";
import { useLocale } from "../../lib/locale";
import { V2ModelSettings } from "./model-settings";
import { localizedModelProviderPresets, type V2ConfiguredModelProviderPreset } from "./model-provider-presets";
import { useProviderCredentials, V2ProviderSettings } from "./provider-settings";
import "./model-settings.css";

export function ModelSettingsPage({ client, initialPanel, prepareForDraft = false, setupToken = "", onModelReady }: {
  client: APIClient;
  /** Both settings URLs now expose the default model directly. */
  initialAdvancedOpen?: boolean;
  initialPanel?: ModelSettingsPanel;
  prepareForDraft?: boolean;
  setupToken?: string;
  onModelReady?: (token: string, definition: Pick<ProviderDefinitionView, "id" | "default_model">) => void;
}) {
  const { t } = useLocale();
  const [selected, setSelected] = useState<V2ConfiguredModelProviderPreset | null>(null);
  const [returnProviderID, setReturnProviderID] = useState<string>();
  // Only the first catalog mount consumes a search shortcut. The catalog
  // mounts again after editing a provider or signing in to an account.
  const [entryPanel, setEntryPanel] = useState(initialPanel);
  useEffect(() => setEntryPanel(undefined), []);
  const credentials = useProviderCredentials(client);
  const presets = useMemo(() => localizedModelProviderPresets(t).map((preset) => ({
    ...preset, credentialConfigured: credentials.configured.get(preset.id),
  })), [credentials.configured, t]);
  const ready = (source: Pick<ProviderDefinitionView, "id" | "default_model">) => onModelReady?.(setupToken, source);

  if (selected) {
    return <V2ProviderSettings client={client} initialPreset={selected.draft}
      onExit={(id = "") => { setReturnProviderID(id); setSelected(null); }}
      prepareForDraft={prepareForDraft} onReady={ready} />;
  }

  return <V2ModelSettings client={client} presets={presets} initialPanel={entryPanel}
    onSelectPreset={(preset) => setSelected(presets.find((entry) => entry.id === preset.id) ?? null)}
    initialFocusID={returnProviderID} credentialsLoading={credentials.loading} credentialError={credentials.error}
    configuredKeys={credentials.configured} prepareForDraft={prepareForDraft} onReady={ready} />;
}
