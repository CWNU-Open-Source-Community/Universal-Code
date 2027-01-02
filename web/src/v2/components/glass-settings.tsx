import { useId, useRef, useState } from "react";
import { ChevronDown, Undo2 } from "lucide-react";
import { acceptedImageTypes } from "../../api/image-attachments";
import {
  applyUniversalCodeGlassSettings,
  defaultUniversalCodeGlassSettings as defaults,
  readUniversalCodeGlassSettings,
  windowsBackdrops,
  type UniversalCodeGlassSettings,
  type WindowsBackdrop,
} from "../../lib/appearance";
import { useDesktopWindowMaterial } from "../../lib/desktop-window";
import { saveGlassBackground, useGlassBackground } from "../../lib/glass-background";
import { useLocale } from "../../lib/locale";
import { SegmentedControl } from "../../components/segmented-control";
import "./glass-settings.css";

export function GlassSettings() {
  const { t } = useLocale();
  const id = useId();
  const picker = useRef<HTMLInputElement>(null);
  const [glass, setGlass] = useState(readUniversalCodeGlassSettings);
  const [unsaved, setUnsaved] = useState<Partial<UniversalCodeGlassSettings> | null>(null);
  const image = useGlassBackground();
  const actual = useDesktopWindowMaterial();
  const browserPreview = !actual && !window.runtime?.EventsOn && !window.runtime?.EventsEmit;
  const requested = glass.systemGlass ? glass.windowsBackdrop : "transparent";
  const labels: Record<WindowsBackdrop, string> = {
    accent: t("Accent Blur（实验性）", "Accent Blur (experimental)"),
    acrylic: "Acrylic",
    mica: "Mica",
    "mica-alt": "Mica Alt",
  };
  const update = (patch: Partial<UniversalCodeGlassSettings>) => {
    // The storage helper reads the latest values. Retry only our unsaved edits
    // so changing one slider cannot undo a different window's changes.
    const changes = { ...unsaved, ...patch };
    setUnsaved(null);
    setGlass(applyUniversalCodeGlassSettings(changes, () => setUnsaved(changes), glass));
  };

  function controlLabel(key: "windowsBackdrop" | "opacity" | "depth" | "imageOpacity", label: string) {
    return <div className="v2-mist-label">
      <label htmlFor={id + key}>{label}</label>
      <button type="button" aria-label={t("重置" + label, "Reset " + label)}
        disabled={glass[key] === defaults[key] || (key === "windowsBackdrop" && !glass.systemGlass)}
        onClick={() => update({ [key]: defaults[key] })}><Undo2 size={14} aria-hidden="true" /></button>
    </div>;
  }

  function slider(key: "opacity" | "depth" | "imageOpacity", label: string) {
    return <div className="v2-mist-row">
      {controlLabel(key, label)}
      <div className="v2-mist-slider">
        <input id={id + key} type="range" min={0} max={100} step={1} value={glass[key]}
          aria-description={key === "depth" ? t("调整控件与边框的对比度", "Adjusts control and border contrast") : undefined}
          onChange={(event) => update({ [key]: event.currentTarget.valueAsNumber })} />
        <output aria-live="off" htmlFor={id + key}>{glass[key]}</output>
      </div>
    </div>;
  }

  return <section className="v2-settings-section v2-mist-settings" aria-labelledby={id + "title"}>
    <h2 id={id + "title"}>{t("背景和玻璃", "Background and glass")}</h2>
    <div className="v2-mist-row">
      <strong id={id + "background"}>{t("玻璃背景", "Glass background")}</strong>
      <SegmentedControl role="group" aria-labelledby={id + "background"} className="v2-mist-mode">
        <button type="button" aria-pressed={glass.systemGlass}
          onClick={() => update({ systemGlass: true })}>{t("系统", "System")}</button>
        <button type="button" aria-pressed={!glass.systemGlass}
          onClick={() => update({ systemGlass: false })}>{t("透明", "Transparent")}</button>
      </SegmentedControl>
    </div>
    <div className="v2-mist-row">
      {controlLabel("windowsBackdrop", t("Windows 玻璃样式", "Windows glass style"))}
      <div className="v2-mist-style">
        <select id={id + "windowsBackdrop"} value={glass.windowsBackdrop} disabled={!glass.systemGlass}
          onChange={(event) => update({ windowsBackdrop: event.currentTarget.value as WindowsBackdrop })}>
          {windowsBackdrops.map((mode) => <option key={mode} value={mode}>{labels[mode]}</option>)}
        </select>
        <ChevronDown size={15} aria-hidden="true" />
      </div>
    </div>
    {browserPreview && <p role="status">{t("浏览器预览，桌面透视需在客户端查看。",
      "Browser preview. Open the desktop app to see through the window.")}</p>}
    {actual && actual !== requested && <p role="status">{actual === "default" || actual === "unavailable"
      ? t("系统玻璃不可用。", "System glass is unavailable.")
      : actual === "transparent" ? t("当前使用透明背景。", "Using a transparent background.")
        : t("当前使用 " + labels[actual], "Currently using " + labels[actual])}</p>}
    {slider("opacity", t("玻璃", "Glass"))}
    {slider("depth", t("深度", "Depth"))}
    <div className="v2-mist-row">
      <div className="v2-mist-file">
        <strong id={id + "artwork"}>{t("星夜壁纸", "Night sky wallpaper")}</strong>
        <span id={id + "artwork-note"}>{image.name
          ? t("优先使用本地图片", "Your local image takes priority")
          : !glass.systemGlass ? t("透明模式下隐藏", "Hidden in transparent mode")
            : t("关闭后透出桌面背景", "Turn off to reveal the desktop")}</span>
      </div>
      <button type="button" role="switch" aria-labelledby={id + "artwork"} aria-describedby={id + "artwork-note"}
        className="v2-mist-artwork" aria-checked={glass.artwork} disabled={!glass.systemGlass || Boolean(image.name)}
        onClick={() => update({ artwork: !glass.artwork })} />
    </div>
    <div className="v2-mist-row">
      <div className="v2-mist-file">
        <strong>{t("背景图片", "Background image")}</strong>
        <span aria-live="polite" dir="auto">{image.busy ? t("处理中…", "Processing…")
          : image.name || t("尚未选择图片", "No image selected")}</span>
      </div>
      <div className="v2-mist-actions">
        <input hidden ref={picker} type="file" accept={acceptedImageTypes.join(",")} onChange={(event) => {
          const file = event.currentTarget.files?.[0];
          event.currentTarget.value = "";
          if (file) void saveGlassBackground(file);
        }} />
        <button className="v2-settings-button" type="button" disabled={image.busy} onClick={() => picker.current?.click()}>
          {image.name ? t("更换图片…", "Change image…") : t("选择图片…", "Choose image…")}
        </button>
        {(image.name || image.error === "restore") &&
          <button className="v2-settings-button" type="button" disabled={image.busy}
            onClick={() => void saveGlassBackground(null)}>{t("移除图片", "Remove image")}</button>}
      </div>
    </div>
    {image.error && <p role="alert">{image.error === "invalid"
      ? t("请选择有效的 PNG、JPEG 或 WebP 图片，最大 5 MB，单边不超过 8192 像素，总像素不超过 1677 万。",
        "Choose a valid PNG, JPEG or WebP up to 5 MB, 8192 pixels per side and 16.77 megapixels.")
      : image.error === "restore" ? t("无法加载背景图片，请更换或移除。", "Could not load the background. Replace or remove it.")
        : t("无法读写背景图片，请检查本机存储后重试。", "Could not access the image. Check local storage and try again.")}</p>}
    {image.name && slider("imageOpacity", t("图片不透明度", "Image opacity"))}
    {unsaved && <p role="alert">{t("无法保存玻璃设置，请检查本机存储后重试。",
      "Could not save glass settings. Check local storage and try again.")}</p>}
  </section>;
}
