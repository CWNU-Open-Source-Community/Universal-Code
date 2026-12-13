import { act, renderHook, waitFor } from "@testing-library/react";
import {
  applyUniversalCodeGlassSettings,
  applyUniversalCodeTheme,
  defaultUniversalCodeGlassSettings,
  defaultUniversalCodeReviewColors,
  initializeUniversalCodeAppearance,
  universalCodeGlassPresets,
  readUniversalCodeGlassSettings,
  readUniversalCodeReviewColors,
  readUniversalCodeTheme,
  readUniversalCodeThemePreference,
  resetUniversalCodeGlassSettings,
  resetUniversalCodeReviewColors,
  saveUniversalCodeReviewColors,
  useUniversalCodeTheme,
} from "./appearance";

describe("Universal-Code appearance", () => {
  beforeEach(() => {
    window.localStorage.clear();
    delete document.documentElement.dataset.universalCodeTheme;
    delete document.documentElement.dataset.universalCodeGlassMode;
    document.documentElement.style.colorScheme = "";
    document.documentElement.style.removeProperty("--universal-code-glass-blur");
    document.documentElement.style.removeProperty("--universal-code-glass-frost");
    document.documentElement.style.removeProperty("--universal-code-glass-brightness-white");
    document.documentElement.style.removeProperty("--universal-code-glass-glow");
    document.documentElement.style.removeProperty("--universal-code-diff-add");
    document.documentElement.style.removeProperty("--universal-code-diff-delete");
  });

  afterEach(() => {
    applyUniversalCodeTheme("dark", false);
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("follows system changes, restores the preference, and stops following after a manual choice", async () => {
    const media = Object.assign(new EventTarget(), { matches: true });
    vi.stubGlobal("matchMedia", vi.fn(() => media));
    const light = vi.fn();
    const dark = vi.fn();
    const previousRuntime = window.runtime;
    window.runtime = { WindowSetLightTheme: light, WindowSetDarkTheme: dark };
    try {
      expect(readUniversalCodeThemePreference()).toBe("system");
      applyUniversalCodeTheme("system");
      expect(window.localStorage.getItem("universal-code.theme")).toBe("system");
      expect(document.documentElement.dataset.universalCodeTheme).toBe("light");
      expect(light).toHaveBeenCalledOnce();
      const { result, unmount } = renderHook(useUniversalCodeTheme);
      expect(result.current).toBe("light");

      media.matches = false;
      await act(async () => { media.dispatchEvent(new Event("change")); });
      await waitFor(() => expect(result.current).toBe("dark"));
      expect(readUniversalCodeTheme()).toBe("dark");
      expect(readUniversalCodeThemePreference()).toBe("system");
      expect(document.documentElement.dataset.universalCodeTheme).toBe("dark");
      expect(document.documentElement.style.colorScheme).toBe("dark");
      expect(dark).toHaveBeenCalledOnce();
      unmount();

      initializeUniversalCodeAppearance();
      light.mockClear();
      media.matches = true;
      media.dispatchEvent(new Event("change"));
      expect(document.documentElement.dataset.universalCodeTheme).toBe("light");
      expect(light).toHaveBeenCalledOnce();

      for (const theme of ["sketchbook", "glass", "dark", "light"] as const) {
        applyUniversalCodeTheme(theme);
        media.matches = !media.matches;
        media.dispatchEvent(new Event("change"));
        expect(document.documentElement.dataset.universalCodeTheme).toBe(theme);
        expect(readUniversalCodeThemePreference()).toBe(theme);
      }
    } finally {
      window.runtime = previousRuntime;
    }
  });

  it("restores Sketchbook with light controls and a light desktop window even on a dark system", () => {
    vi.stubGlobal("matchMedia", () => Object.assign(new EventTarget(), { matches: false }));
    const runtime = { WindowSetLightTheme: vi.fn(), WindowSetDarkTheme: vi.fn() };
    vi.stubGlobal("runtime", runtime);
    applyUniversalCodeTheme("sketchbook");
    expect(window.localStorage.getItem("universal-code.theme")).toBe("sketchbook");
    expect(readUniversalCodeTheme()).toBe("sketchbook");
    expect(runtime.WindowSetLightTheme).toHaveBeenCalledOnce();

    applyUniversalCodeTheme("system", false);
    expect(document.documentElement.dataset.universalCodeTheme).toBe("dark");
    expect(runtime.WindowSetDarkTheme).toHaveBeenCalledOnce();
    initializeUniversalCodeAppearance();
    expect(document.documentElement.dataset.universalCodeTheme).toBe("sketchbook");
    expect(document.documentElement.style.colorScheme).toBe("light");
    expect(runtime.WindowSetLightTheme).toHaveBeenCalledTimes(2);
  });

  it("persists and restores mist with default Mica parameters", () => {
    applyUniversalCodeTheme("glass");

    expect(document.documentElement.dataset.universalCodeTheme).toBe("glass");
    expect(document.documentElement.dataset.universalCodeGlassMode).toBe("mica");
    expect(document.documentElement.style.colorScheme).toBe("light");
    expect(document.documentElement.style.getPropertyValue("--universal-code-glass-blur")).toBe("5px");
    expect(document.documentElement.style.getPropertyValue("--universal-code-glass-frost")).toBe("0.4");
    expect(document.documentElement.style.getPropertyValue("--universal-code-glass-brightness-white")).toBe("0");
    expect(document.documentElement.style.getPropertyValue("--universal-code-glass-glow")).toBe("0");
    expect(window.localStorage.getItem("universal-code.theme")).toBe("glass");
    expect(readUniversalCodeTheme()).toBe("glass");
    expect(readUniversalCodeGlassSettings()).toEqual(defaultUniversalCodeGlassSettings);
  });

  it("clamps, persists, and resets glass material parameters", () => {
    const updated = applyUniversalCodeGlassSettings({
      mode: "compat",
      blur: 48,
      frost: 45,
      brightness: 75,
      glow: true,
    });

    expect(updated).toEqual({
      mode: "compat",
      blur: 40,
      frost: 45,
      brightness: 75,
      glow: true,
    });
    expect(document.documentElement.dataset.universalCodeGlassMode).toBe("compat");
    expect(document.documentElement.style.getPropertyValue("--universal-code-glass-blur")).toBe("40px");
    expect(document.documentElement.style.getPropertyValue("--universal-code-glass-frost")).toBe("0.9");
    expect(document.documentElement.style.getPropertyValue("--universal-code-glass-brightness-white")).toBe("0.5");
    expect(document.documentElement.style.getPropertyValue("--universal-code-glass-glow")).toBe("1");
    expect(readUniversalCodeGlassSettings()).toEqual(updated);

    applyUniversalCodeGlassSettings(universalCodeGlassPresets.clear);
    expect(readUniversalCodeGlassSettings()).toMatchObject({ blur: 0, frost: 8, brightness: 50 });

    const reset = resetUniversalCodeGlassSettings();
    expect(reset).toEqual(defaultUniversalCodeGlassSettings);
    expect(document.documentElement.dataset.universalCodeGlassMode).toBe("mica");
    expect(document.documentElement.style.getPropertyValue("--universal-code-glass-blur")).toBe("5px");
  });

  it("keeps appearance changes non-blocking when storage is unavailable", () => {
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new DOMException("storage disabled", "SecurityError");
    });

    expect(() => applyUniversalCodeTheme("glass")).not.toThrow();
    expect(() => applyUniversalCodeGlassSettings({ blur: 12, frost: 45 })).not.toThrow();
    expect(document.documentElement.dataset.universalCodeTheme).toBe("glass");
    expect(document.documentElement.style.getPropertyValue("--universal-code-glass-blur")).toBe("12px");
    expect(() => saveUniversalCodeReviewColors("glass", { add: "#66ccff" })).not.toThrow();
    expect(document.documentElement.style.getPropertyValue("--universal-code-diff-add")).toBe("#66ccff");
  });

  it("applies and remembers review colors per theme", () => {
    applyUniversalCodeTheme("dark");
    expect(document.documentElement.style.getPropertyValue("--universal-code-diff-add")).toBe("#7ee787");
    expect(document.documentElement.style.getPropertyValue("--universal-code-diff-delete")).toBe("#ffa198");

    const saved = saveUniversalCodeReviewColors("dark", { add: "#66CCFF" });
    expect(saved).toEqual({ add: "#66ccff", remove: "#ffa198" });
    expect(document.documentElement.style.getPropertyValue("--universal-code-diff-add")).toBe("#66ccff");
    expect(JSON.parse(window.localStorage.getItem("universal-code.reviewColors") ?? "{}")).toEqual({
      dark: { add: "#66ccff", remove: "#ffa198" },
    });

    applyUniversalCodeTheme("light");
    expect(document.documentElement.style.getPropertyValue("--universal-code-diff-add")).toBe("#1a7f37");
    applyUniversalCodeTheme("dark");
    expect(document.documentElement.style.getPropertyValue("--universal-code-diff-add")).toBe("#66ccff");

    const reset = resetUniversalCodeReviewColors("dark");
    expect(reset).toEqual({ add: "#7ee787", remove: "#ffa198" });
    expect(document.documentElement.style.getPropertyValue("--universal-code-diff-add")).toBe("#7ee787");
    expect(window.localStorage.getItem("universal-code.reviewColors")).toBeNull();
  });

  it("normalizes stored review colors and ignores unusable values", () => {
    window.localStorage.setItem("universal-code.reviewColors", JSON.stringify({
      light: { add: "#ABCDEF", remove: "red" },
      dark: "not-an-object",
      glass: { add: 42, remove: "#112233" },
    }));
    const colors = readUniversalCodeReviewColors();
    expect(colors.light).toEqual({ add: "#abcdef", remove: "#cf222e" });
    expect(colors.dark).toEqual({ add: "#7ee787", remove: "#ffa198" });
    expect(colors.glass).toEqual({ add: "#3e7659", remove: "#112233" });

    applyUniversalCodeTheme("dark");
    expect(saveUniversalCodeReviewColors("dark", { add: "invalid", remove: "#445566" }))
      .toEqual({ add: "#7ee787", remove: "#445566" });

    window.localStorage.setItem("universal-code.reviewColors", "{");
    expect(readUniversalCodeReviewColors()).toEqual(defaultUniversalCodeReviewColors);
  });

  it("saves and resets Sketchbook colors without changing existing theme overrides", () => {
    const previous = {
      light: { add: "#225533", remove: "#991100" },
      dark: { add: "#aaffaa" },
      glass: { remove: "#993311" },
    };
    window.localStorage.setItem("universal-code.reviewColors", JSON.stringify(previous));
    applyUniversalCodeTheme("light");
    applyUniversalCodeTheme("sketchbook", false);
    const style = document.documentElement.style;
    expect(style.getPropertyValue("--universal-code-diff-add")).toBe("#326747");
    expect(style.getPropertyValue("--universal-code-diff-delete")).toBe("#a23d38");
    saveUniversalCodeReviewColors("sketchbook", { add: "#123456" });
    expect(style.getPropertyValue("--universal-code-diff-add")).toBe("#123456");

    applyUniversalCodeTheme("light");
    expect(style.getPropertyValue("--universal-code-diff-add")).toBe(previous.light.add);
    applyUniversalCodeTheme("sketchbook");
    expect(style.getPropertyValue("--universal-code-diff-add")).toBe("#123456");
    resetUniversalCodeReviewColors("sketchbook");
    expect(style.getPropertyValue("--universal-code-diff-add")).toBe("#326747");
    expect(JSON.parse(window.localStorage.getItem("universal-code.reviewColors") ?? "{}")).toEqual(previous);
  });

  it("switches review colors when the system theme changes", async () => {
    const media = Object.assign(new EventTarget(), { matches: true });
    vi.stubGlobal("matchMedia", vi.fn(() => media));
    saveUniversalCodeReviewColors("light", { add: "#123456" });
    applyUniversalCodeTheme("system");
    expect(document.documentElement.dataset.universalCodeTheme).toBe("light");
    expect(document.documentElement.style.getPropertyValue("--universal-code-diff-add")).toBe("#123456");

    media.matches = false;
    await act(async () => { media.dispatchEvent(new Event("change")); });
    expect(document.documentElement.dataset.universalCodeTheme).toBe("dark");
    expect(document.documentElement.style.getPropertyValue("--universal-code-diff-add")).toBe("#7ee787");
  });
});

