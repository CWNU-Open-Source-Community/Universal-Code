import { useSyncExternalStore } from "react";
import { setDesktopWindowMaterial, setDesktopWindowTheme } from "./desktop-window";
import { setGlassBackgroundActive } from "./glass-background";
import { applyTypography, readTypography } from "./typography";
import { createAppearanceSetting } from "./appearance-setting";

export const universalCodeThemes = ["light", "dark", "glass", "sketchbook"] as const;
export type UniversalCodeTheme = typeof universalCodeThemes[number];
export type UniversalCodeThemePreference = UniversalCodeTheme | "system";

export interface UniversalCodeReviewColors {
  add: string;
  remove: string;
}

export const windowsBackdrops = ["accent", "acrylic", "mica", "mica-alt"] as const;
export type WindowsBackdrop = typeof windowsBackdrops[number];

export interface UniversalCodeGlassSettings {
  systemGlass: boolean;
  windowsBackdrop: WindowsBackdrop;
  opacity: number;
  depth: number;
  imageOpacity: number;
}

const themeStorageKey = "universal-code.theme";
const glassStorageKey = "universal-code.glass";
const reviewColorStorageKey = "universal-code.reviewColors";
let stopWatchingSystemTheme: (() => void) | undefined;

export const defaultUniversalCodeGlassSettings: Readonly<UniversalCodeGlassSettings> = Object.freeze({
  systemGlass: true,
  windowsBackdrop: "accent",
  opacity: 20,
  depth: 11,
  imageOpacity: 28,
});

export const defaultUniversalCodeReviewColors: Readonly<Record<UniversalCodeTheme, Readonly<UniversalCodeReviewColors>>> = Object.freeze({
  light: Object.freeze({ add: "#1a7f37", remove: "#cf222e" }),
  dark: Object.freeze({ add: "#7ee787", remove: "#ffa198" }),
  glass: Object.freeze({ add: "#7ee787", remove: "#ffa198" }),
  sketchbook: Object.freeze({ add: "#326747", remove: "#a23d38" }),
});

function percentage(value: unknown, fallback: number): number {
  return typeof value === "number" && Number.isFinite(value)
    ? Math.max(0, Math.min(100, Math.round(value))) : fallback;
}

export function normalizeUniversalCodeGlassSettings(
  input?: Partial<UniversalCodeGlassSettings> | null,
): UniversalCodeGlassSettings {
  const defaults = defaultUniversalCodeGlassSettings;
  return {
    systemGlass: typeof input?.systemGlass === "boolean" ? input.systemGlass : defaults.systemGlass,
    windowsBackdrop: windowsBackdrops.find((mode) => mode === input?.windowsBackdrop) ?? defaults.windowsBackdrop,
    // Legacy frost controlled light panels. It cannot determine the whole window's tint.
    opacity: percentage(input?.opacity, defaults.opacity),
    depth: percentage(input?.depth, defaults.depth),
    imageOpacity: percentage(input?.imageOpacity, defaults.imageOpacity),
  };
}

// The preview outlives the settings page, but must never outlive its document.
// Only the fields edited here should win over another window's changes on retry.
const unsavedGlass = new WeakMap<Document, {
  preview: UniversalCodeGlassSettings;
  changes: Partial<UniversalCodeGlassSettings>;
}>();

export function hasUnsavedGlassSettings(): boolean {
  return typeof document !== "undefined" && unsavedGlass.has(document);
}

export function readUniversalCodeGlassSettings(): UniversalCodeGlassSettings {
  const draft = typeof document !== "undefined" && unsavedGlass.get(document);
  if (draft) return { ...draft.preview };
  return readStoredGlassSettings() ?? { ...(glassSettings.current() ?? defaultUniversalCodeGlassSettings) };
}

function readStoredGlassSettings(): UniversalCodeGlassSettings | undefined {
  if (typeof window === "undefined") return;
  let raw: string | null;
  try {
    raw = window.localStorage.getItem(glassStorageKey);
  } catch {
    // An inaccessible store may contain newer edits from another window.
    return;
  }
  if (!raw) return { ...defaultUniversalCodeGlassSettings };
  try {
    const parsed = JSON.parse(raw) as Partial<UniversalCodeGlassSettings>;
    return normalizeUniversalCodeGlassSettings(parsed);
  } catch {
    return { ...defaultUniversalCodeGlassSettings };
  }
}

function syncGlassVariables(settings: UniversalCodeGlassSettings): void {
  const root = document.documentElement;
  const mode = settings.systemGlass ? settings.windowsBackdrop : "transparent";
  root.dataset.universalCodeGlassMode = mode;
  setDesktopWindowMaterial(mode);
  root.style.setProperty("--mist-opacity", String(settings.opacity / 100));
  root.style.setProperty("--mist-depth", String(settings.depth / 100));
  root.style.setProperty("--mist-image-opacity", String(settings.imageOpacity / 100));
  glassSettings.publish(settings);
}

export function applyUniversalCodeGlassSettings(
  next: Partial<UniversalCodeGlassSettings>,
  onSaveError?: () => void,
  lastVisible: UniversalCodeGlassSettings = defaultUniversalCodeGlassSettings,
): UniversalCodeGlassSettings {
  const stored = readStoredGlassSettings();
  const draft = unsavedGlass.get(document);
  const changes = { ...draft?.changes, ...next };
  const normalized = normalizeUniversalCodeGlassSettings({ ...(stored ?? draft?.preview ?? lastVisible), ...changes });
  if (readAppliedTheme() === "glass") syncGlassVariables(normalized);
  if (stored) {
    try {
      window.localStorage.setItem(glassStorageKey, JSON.stringify(normalized));
      unsavedGlass.delete(document);
      return normalized;
    } catch {
      // A failed write keeps the same preview as an unavailable store.
    }
  }
  unsavedGlass.set(document, { preview: normalized, changes });
  onSaveError?.();
  return normalized;
}

type UniversalCodeReviewColorOverrides = Partial<Record<UniversalCodeTheme, Partial<UniversalCodeReviewColors>>>;

function normalizeUniversalCodeReviewColor(value: unknown, fallback: string): string {
  if (typeof value !== "string") return fallback;
  const normalized = value.toLowerCase();
  return /^#[0-9a-f]{6}$/u.test(normalized) ? normalized : fallback;
}

function normalizeUniversalCodeReviewColors(
  input: Partial<UniversalCodeReviewColors> | null | undefined,
  fallback: Readonly<UniversalCodeReviewColors>,
): UniversalCodeReviewColors {
  return {
    add: normalizeUniversalCodeReviewColor(input?.add, fallback.add),
    remove: normalizeUniversalCodeReviewColor(input?.remove, fallback.remove),
  };
}

function readUniversalCodeReviewColorOverrides(): UniversalCodeReviewColorOverrides {
  if (typeof window === "undefined") return {};
  try {
    const raw = window.localStorage.getItem(reviewColorStorageKey);
    if (!raw) return {};
    const parsed: unknown = JSON.parse(raw);
    return parsed && typeof parsed === "object" && !Array.isArray(parsed)
      ? parsed as UniversalCodeReviewColorOverrides
      : {};
  } catch {
    return {};
  }
}

function persistUniversalCodeReviewColorOverrides(overrides: UniversalCodeReviewColorOverrides): void {
  try {
    if (Object.keys(overrides).length === 0) window.localStorage.removeItem(reviewColorStorageKey);
    else window.localStorage.setItem(reviewColorStorageKey, JSON.stringify(overrides));
  } catch {
    // Display preferences must never block the workbench.
  }
}

export function readUniversalCodeReviewColors(): Record<UniversalCodeTheme, UniversalCodeReviewColors> {
  const overrides = readUniversalCodeReviewColorOverrides();
  return {
    light: normalizeUniversalCodeReviewColors(overrides.light, defaultUniversalCodeReviewColors.light),
    dark: normalizeUniversalCodeReviewColors(overrides.dark, defaultUniversalCodeReviewColors.dark),
    glass: normalizeUniversalCodeReviewColors(overrides.glass, defaultUniversalCodeReviewColors.glass),
    sketchbook: normalizeUniversalCodeReviewColors(overrides.sketchbook, defaultUniversalCodeReviewColors.sketchbook),
  };
}

function isUniversalCodeTheme(value: string | null | undefined): value is UniversalCodeTheme {
  return universalCodeThemes.some((theme) => theme === value);
}

function syncReviewColorVariables(
  theme: UniversalCodeTheme,
  colors: Readonly<UniversalCodeReviewColors> = readUniversalCodeReviewColors()[theme],
): void {
  document.documentElement.style.setProperty("--universal-code-diff-add", colors.add);
  document.documentElement.style.setProperty("--universal-code-diff-delete", colors.remove);
}

export function saveUniversalCodeReviewColors(theme: UniversalCodeTheme, input: Partial<UniversalCodeReviewColors>): UniversalCodeReviewColors {
  const current = readUniversalCodeReviewColors();
  const next = normalizeUniversalCodeReviewColors({ ...current[theme], ...input }, current[theme]);
  const overrides = readUniversalCodeReviewColorOverrides();
  overrides[theme] = next;
  persistUniversalCodeReviewColorOverrides(overrides);
  if (readAppliedTheme() === theme) syncReviewColorVariables(theme, next);
  return next;
}

export function resetUniversalCodeReviewColors(theme: UniversalCodeTheme): UniversalCodeReviewColors {
  const overrides = readUniversalCodeReviewColorOverrides();
  delete overrides[theme];
  persistUniversalCodeReviewColorOverrides(overrides);
  const colors = { ...defaultUniversalCodeReviewColors[theme] };
  if (readAppliedTheme() === theme) syncReviewColorVariables(theme, colors);
  return colors;
}

function readStoredThemePreference(): UniversalCodeThemePreference | undefined {
  if (typeof window === "undefined") return;
  try {
    const stored = window.localStorage.getItem(themeStorageKey);
    if (stored === "system" || isUniversalCodeTheme(stored)) return stored;
  } catch {
    // A blocked read does not mean another window removed the theme.
    return;
  }
  return "system";
}

export function readUniversalCodeThemePreference(): UniversalCodeThemePreference {
  return readStoredThemePreference() ?? themePreference.current() ?? "system";
}

export function readUniversalCodeTheme(): UniversalCodeTheme {
  const preference = readUniversalCodeThemePreference();
  if (preference !== "system") return preference;
  return typeof window !== "undefined" && window.matchMedia?.("(prefers-color-scheme: light)").matches ? "light" : "dark";
}

function subscribeToTheme(onChange: () => void): () => void {
  const observer = new MutationObserver(onChange);
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ["data-universal-code-theme"] });
  return () => observer.disconnect();
}

function readAppliedTheme(): UniversalCodeTheme {
  const applied = document.documentElement.dataset.universalCodeTheme;
  return isUniversalCodeTheme(applied) ? applied : readUniversalCodeTheme();
}

export function useUniversalCodeTheme(): UniversalCodeTheme {
  return useSyncExternalStore(subscribeToTheme, readAppliedTheme, readUniversalCodeTheme);
}

export function applyUniversalCodeTheme(theme: UniversalCodeThemePreference, persist = true): void {
  stopWatchingSystemTheme?.();
  stopWatchingSystemTheme = undefined;
  const systemTheme = theme === "system" ? window.matchMedia?.("(prefers-color-scheme: light)") : undefined;
  const syncTheme = () => {
    const resolved = theme === "system" ? systemTheme?.matches ? "light" : "dark" : theme;
    const root = document.documentElement;
    root.dataset.universalCodeTheme = resolved;
    root.style.colorScheme = resolved === "dark" || resolved === "glass" ? "dark" : "light";
    setDesktopWindowTheme(resolved === "sketchbook" ? "light" : resolved);
    if (resolved === "glass") {
      syncGlassVariables(readUniversalCodeGlassSettings());
    } else if (root.dataset.universalCodeGlassMode) {
      delete root.dataset.universalCodeGlassMode;
      root.style.removeProperty("--mist-opacity");
      root.style.removeProperty("--mist-depth");
      root.style.removeProperty("--mist-image-opacity");
      setDesktopWindowMaterial("default");
    }
    setGlassBackgroundActive(resolved === "glass");
    syncReviewColorVariables(resolved);
  };
  syncTheme();
  themePreference.publish(theme);
  if (systemTheme) {
    systemTheme.addEventListener("change", syncTheme);
    stopWatchingSystemTheme = () => systemTheme.removeEventListener("change", syncTheme);
  }
  if (!persist) return;
  try {
    window.localStorage.setItem(themeStorageKey, theme);
  } catch {
    // Display preferences must never block the workbench.
  }
}

// A failed write can leave the applied preference ahead of the saved one.
const themePreference = createAppearanceSetting<UniversalCodeThemePreference>(
  (current) => current && isUniversalCodeTheme(document.documentElement.dataset.universalCodeTheme)
    ? current : readUniversalCodeThemePreference(),
);
const glassSettings = createAppearanceSetting(readUniversalCodeGlassSettings);
export const useThemePreference = themePreference.useValue;
export const useGlassSettings = glassSettings.useValue;

function onAppearanceStorage(event: StorageEvent) {
  if (event.key !== null && event.key !== themeStorageKey && event.key !== glassStorageKey) return;
  try { if (event.storageArea && event.storageArea !== window.localStorage) return; }
  catch { return; }
  // Read the latest values instead of replaying a queued slider event. Keep
  // fields this document could not save until its next explicit local edit.
  let glass: UniversalCodeGlassSettings | undefined;
  if (event.key !== themeStorageKey) {
    const stored = readStoredGlassSettings();
    if (stored) {
      const draft = unsavedGlass.get(document);
      if (draft) draft.preview = normalizeUniversalCodeGlassSettings({ ...stored, ...draft.changes });
      glass = draft?.preview ?? stored;
    }
  }
  const theme = event.key !== glassStorageKey ? readStoredThemePreference() : undefined;
  if (theme) {
    applyUniversalCodeTheme(theme, false);
  } else if (glass && readAppliedTheme() === "glass") {
    syncGlassVariables(glass);
  }
}

export function initializeUniversalCodeAppearance(): void {
  window.addEventListener("storage", onAppearanceStorage);
  applyUniversalCodeTheme(readUniversalCodeThemePreference(), false);
  applyTypography(readTypography());
}

