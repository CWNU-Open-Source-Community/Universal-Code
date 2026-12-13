import { useSyncExternalStore } from "react";
import { setDesktopWindowTheme } from "./desktop-window";
import { applyTypography, readTypography } from "./typography";

export const universalCodeThemes = ["light", "dark", "glass", "sketchbook"] as const;
export type UniversalCodeTheme = typeof universalCodeThemes[number];
export type UniversalCodeThemePreference = UniversalCodeTheme | "system";

export interface UniversalCodeReviewColors {
  add: string;
  remove: string;
}
export type UniversalCodeGlassMode = "mica" | "compat";
export type UniversalCodeGlassPreset = "clear" | "standard" | "frosted";

export interface UniversalCodeGlassSettings {
  mode: UniversalCodeGlassMode;
  blur: number;
  frost: number;
  brightness: number;
  glow: boolean;
}

const themeStorageKey = "universal-code.theme";
const glassStorageKey = "universal-code.glass";
const reviewColorStorageKey = "universal-code.reviewColors";
let stopWatchingSystemTheme: (() => void) | undefined;

export const defaultUniversalCodeGlassSettings: Readonly<UniversalCodeGlassSettings> = Object.freeze({
  mode: "mica",
  blur: 5,
  frost: 20,
  brightness: 50,
  glow: false,
});

export const defaultUniversalCodeReviewColors: Readonly<Record<UniversalCodeTheme, Readonly<UniversalCodeReviewColors>>> = Object.freeze({
  light: Object.freeze({ add: "#1a7f37", remove: "#cf222e" }),
  dark: Object.freeze({ add: "#7ee787", remove: "#ffa198" }),
  glass: Object.freeze({ add: "#3e7659", remove: "#955151" }),
  sketchbook: Object.freeze({ add: "#326747", remove: "#a23d38" }),
});

export const universalCodeGlassPresets: Readonly<
  Record<UniversalCodeGlassPreset, Readonly<Pick<UniversalCodeGlassSettings, "blur" | "frost" | "brightness">>>
> = Object.freeze({
  clear: Object.freeze({ blur: 0, frost: 8, brightness: 50 }),
  standard: Object.freeze({ blur: 5, frost: 20, brightness: 50 }),
  frosted: Object.freeze({ blur: 12, frost: 45, brightness: 50 }),
});

function clampStep(value: unknown, min: number, max: number, step: number, fallback: number): number {
  const num = typeof value === "number" ? value : Number(value);
  if (!Number.isFinite(num)) return fallback;
  const clamped = Math.min(max, Math.max(min, num));
  const stepped = Math.round(clamped / step) * step;
  return Number(stepped.toFixed(2));
}

export function normalizeUniversalCodeGlassSettings(
  input?: Partial<UniversalCodeGlassSettings> | null,
): UniversalCodeGlassSettings {
  const mode: UniversalCodeGlassMode = input?.mode === "compat" ? "compat" : "mica";
  const blur = clampStep(input?.blur, 0, 40, 0.5, defaultUniversalCodeGlassSettings.blur);
  const frost = clampStep(input?.frost, 0, 100, 1, defaultUniversalCodeGlassSettings.frost);
  const brightness = clampStep(
    input?.brightness,
    50,
    100,
    1,
    defaultUniversalCodeGlassSettings.brightness,
  );
  const glow = typeof input?.glow === "boolean" ? input.glow : defaultUniversalCodeGlassSettings.glow;
  return { mode, blur, frost, brightness, glow };
}

export function readUniversalCodeGlassSettings(): UniversalCodeGlassSettings {
  if (typeof window === "undefined") return { ...defaultUniversalCodeGlassSettings };
  try {
    const raw = window.localStorage.getItem(glassStorageKey);
    if (!raw) return { ...defaultUniversalCodeGlassSettings };
    const parsed = JSON.parse(raw) as Partial<UniversalCodeGlassSettings>;
    return normalizeUniversalCodeGlassSettings(parsed);
  } catch {
    return { ...defaultUniversalCodeGlassSettings };
  }
}

function syncGlassVariables(settings: UniversalCodeGlassSettings): void {
  const root = document.documentElement;
  root.dataset.universalCodeGlassMode = settings.mode;
  const frostMultiplier = Number(Math.min(settings.frost / 50, 1.4).toFixed(3));
  const brightnessWhite = Number(
    Math.max(0, Math.min(1, (settings.brightness - 50) / 50)).toFixed(3),
  );
  root.style.setProperty("--universal-code-glass-blur", `${settings.blur}px`);
  root.style.setProperty("--universal-code-glass-frost", String(frostMultiplier));
  root.style.setProperty("--universal-code-glass-brightness-white", String(brightnessWhite));
  root.style.setProperty("--universal-code-glass-glow", settings.glow ? "1" : "0");
}

export function applyUniversalCodeGlassSettings(
  next: Partial<UniversalCodeGlassSettings>,
  persist = true,
): UniversalCodeGlassSettings {
  const current = readUniversalCodeGlassSettings();
  const normalized = normalizeUniversalCodeGlassSettings({ ...current, ...next });
  syncGlassVariables(normalized);
  if (persist) {
    try {
      window.localStorage.setItem(glassStorageKey, JSON.stringify(normalized));
    } catch {
      // Display preferences must never block the workbench.
    }
  }
  return normalized;
}

export function resetUniversalCodeGlassSettings(persist = true): UniversalCodeGlassSettings {
  const normalized = { ...defaultUniversalCodeGlassSettings };
  syncGlassVariables(normalized);
  if (persist) {
    try {
      window.localStorage.setItem(glassStorageKey, JSON.stringify(normalized));
    } catch {
      // Display preferences must never block the workbench.
    }
  }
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

export function readUniversalCodeThemePreference(): UniversalCodeThemePreference {
  if (typeof window === "undefined") return "system";
  try {
    const stored = window.localStorage.getItem(themeStorageKey);
    if (stored === "system" || isUniversalCodeTheme(stored)) return stored;
  } catch {
    // Fall through to the system preference.
  }
  return "system";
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
    document.documentElement.dataset.universalCodeTheme = resolved;
    document.documentElement.style.colorScheme = resolved === "dark" ? "dark" : "light";
    setDesktopWindowTheme(resolved === "sketchbook" ? "light" : resolved);
    syncReviewColorVariables(resolved);
  };
  syncTheme();
  syncGlassVariables(readUniversalCodeGlassSettings());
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

export function initializeUniversalCodeAppearance(): void {
  applyUniversalCodeTheme(readUniversalCodeThemePreference(), false);
  applyTypography(readTypography());
}

