import { useEffect, useState } from "react";
import { useLocale } from "../../lib/locale";
import { SettingsDialog } from "./settings-ui";

export function FontLicenseControl() {
  const { t } = useLocale();
  const [open, setOpen] = useState(false);
  const [license, setLicense] = useState("");
  const [error, setError] = useState("");
  useEffect(() => {
    if (!open || license) return;
    const controller = new AbortController();
    setError("");
    void fetch("/licenses/HarmonyOS-Sans.txt", { cache: "no-store", signal: controller.signal })
      .then(async (response) => {
        if (!response.ok) throw new Error(`HTTP ${response.status}`);
        const content = await response.text();
        if (!content.includes("HarmonyOS Sans Fonts License Agreement")) {
          throw new Error("Invalid license text");
        }
        setLicense(content);
      })
      .catch((reason: unknown) => {
        if (controller.signal.aborted) return;
        setError(reason instanceof Error ? reason.message : "Unable to read license text");
      });
    return () => controller.abort();
  }, [license, open]);

  return <>
    <button className="v2-setting-link" onClick={() => setOpen(true)} type="button">{t("查看许可", "View license")}</button>
    <SettingsDialog open={open} wide onClose={() => setOpen(false)}
      title={t("HarmonyOS Sans Fonts 许可", "HarmonyOS Sans Fonts license")}>
      {!license && !error && <p role="status">{t("正在读取许可…", "Loading license…")}</p>}
      {error && <p role="alert">{t("无法读取许可文本。", "Unable to read license text. ")}{error}</p>}
      {license && <pre className="v2-license-text">{license}</pre>}
    </SettingsDialog>
  </>;
}
