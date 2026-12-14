import { useState } from "react";
import type { APIClient } from "../../api/client";
import { SandboxEnvironmentPanel } from "../../components/sandbox-environment-panel";
import { TerminalSettingsPanel } from "../../components/terminal-settings-panel";
import { VerificationSettingsPanel } from "../../components/verification-settings-panel";
import { useLocale } from "../../lib/locale";
import { EnvironmentHeader, type EnvironmentTab } from "./environment-actions";
import { SettingsTabs } from "./settings-ui";

export function EnvironmentSettings({ client, initialTab = "runtime" }: {
  client: APIClient;
  initialTab?: EnvironmentTab;
}) {
  const { t } = useLocale();
  const [tab, setTab] = useState(initialTab);
  const [target, setTarget] = useState<HTMLDivElement | null>(null);
  const title = t("执行环境", "Execution environment");
  return <EnvironmentHeader.Provider value={{ tab, target }}>
    <header className="v2-settings-heading">
      <h1>{title}</h1>
      <div className="v2-settings-actions" ref={setTarget} />
    </header>
    <SettingsTabs label={title} value={tab} onChange={setTab} items={[
      { id: "runtime", label: t("默认环境", "Default environment"), content: <SandboxEnvironmentPanel client={client} /> },
      { id: "terminal", label: t("终端", "Terminal"), content: <TerminalSettingsPanel /> },
      { id: "verification", label: t("验证", "Verification"), content: <VerificationSettingsPanel client={client} /> },
    ]} />
  </EnvironmentHeader.Provider>;
}
