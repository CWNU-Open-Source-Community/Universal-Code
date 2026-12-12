import { act, renderHook, waitFor } from "@testing-library/react";
import {
  applyPrayuGlassSettings,
  applyPrayuTheme,
  defaultPrayuGlassSettings,
  defaultPrayuReviewColors,
  initializePrayuAppearance,
  prayuGlassPresets,
  readPrayuGlassSettings,
  readPrayuReviewColors,
  readPrayuTheme,
  readPrayuThemePreference,
  resetPrayuGlassSettings,
  resetPrayuReviewColors,
  savePrayuReviewColors,
  usePrayuTheme,
} from "./appearance";

describe("Prayu appearance", () => {
  beforeEach(() => {
    window.localStorage.clear();
    delete document.documentElement.dataset.prayuTheme;
    delete document.documentElement.dataset.prayuGlassMode;
    document.documentElement.style.colorScheme = "";
    document.documentElement.style.removeProperty("--prayu-glass-blur");
    document.documentElement.style.removeProperty("--prayu-glass-frost");
    document.documentElement.style.removeProperty("--prayu-glass-brightness-white");
    document.documentElement.style.removeProperty("--prayu-glass-glow");
    document.documentElement.style.removeProperty("--prayu-diff-add");
    document.documentElement.style.removeProperty("--prayu-diff-delete");
  });

  afterEach(() => {
    applyPrayuTheme("dark", false);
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
      expect(readPrayuThemePreference()).toBe("system");
      applyPrayuTheme("system");
      expect(window.localStorage.getItem("prayu.theme")).toBe("system");
      expect(document.documentElement.dataset.prayuTheme).toBe("light");
      expect(light).toHaveBeenCalledOnce();
      const { result, unmount } = renderHook(usePrayuTheme);
      expect(result.current).toBe("light");

      media.matches = false;
      await act(async () => { media.dispatchEvent(new Event("change")); });
      await waitFor(() => expect(result.current).toBe("dark"));
      expect(readPrayuTheme()).toBe("dark");
      expect(readPrayuThemePreference()).toBe("system");
      expect(document.documentElement.dataset.prayuTheme).toBe("dark");
      expect(document.documentElement.style.colorScheme).toBe("dark");
      expect(dark).toHaveBeenCalledOnce();
      unmount();

      initializePrayuAppearance();
      light.mockClear();
      media.matches = true;
      media.dispatchEvent(new Event("change"));
      expect(document.documentElement.dataset.prayuTheme).toBe("light");
      expect(light).toHaveBeenCalledOnce();

      for (const theme of ["sketchbook", "glass", "dark", "light"] as const) {
        applyPrayuTheme(theme);
        media.matches = !media.matches;
        media.dispatchEvent(new Event("change"));
        expect(document.documentElement.dataset.prayuTheme).toBe(theme);
        expect(readPrayuThemePreference()).toBe(theme);
      }
    } finally {
      window.runtime = previousRuntime;
    }
  });

  it("restores Sketchbook with light controls and a light desktop window even on a dark system", () => {
    vi.stubGlobal("matchMedia", () => Object.assign(new EventTarget(), { matches: false }));
    const runtime = { WindowSetLightTheme: vi.fn(), WindowSetDarkTheme: vi.fn() };
    vi.stubGlobal("runtime", runtime);
    applyPrayuTheme("sketchbook");
    expect(window.localStorage.getItem("prayu.theme")).toBe("sketchbook");
    expect(readPrayuTheme()).toBe("sketchbook");
    expect(runtime.WindowSetLightTheme).toHaveBeenCalledOnce();

    applyPrayuTheme("system", false);
    expect(document.documentElement.dataset.prayuTheme).toBe("dark");
    expect(runtime.WindowSetDarkTheme).toHaveBeenCalledOnce();
    initializePrayuAppearance();
    expect(document.documentElement.dataset.prayuTheme).toBe("sketchbook");
    expect(document.documentElement.style.colorScheme).toBe("light");
    expect(runtime.WindowSetLightTheme).toHaveBeenCalledTimes(2);
  });

  it("persists and restores mist with default Mica parameters", () => {
    applyPrayuTheme("glass");

    expect(document.documentElement.dataset.prayuTheme).toBe("glass");
    expect(document.documentElement.dataset.prayuGlassMode).toBe("mica");
    expect(document.documentElement.style.colorScheme).toBe("light");
    expect(document.documentElement.style.getPropertyValue("--prayu-glass-blur")).toBe("5px");
    expect(document.documentElement.style.getPropertyValue("--prayu-glass-frost")).toBe("0.4");
    expect(document.documentElement.style.getPropertyValue("--prayu-glass-brightness-white")).toBe("0");
    expect(document.documentElement.style.getPropertyValue("--prayu-glass-glow")).toBe("0");
    expect(window.localStorage.getItem("prayu.theme")).toBe("glass");
    expect(readPrayuTheme()).toBe("glass");
    expect(readPrayuGlassSettings()).toEqual(defaultPrayuGlassSettings);
  });

  it("clamps, persists, and resets glass material parameters", () => {
    const updated = applyPrayuGlassSettings({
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
    expect(document.documentElement.dataset.prayuGlassMode).toBe("compat");
    expect(document.documentElement.style.getPropertyValue("--prayu-glass-blur")).toBe("40px");
    expect(document.documentElement.style.getPropertyValue("--prayu-glass-frost")).toBe("0.9");
    expect(document.documentElement.style.getPropertyValue("--prayu-glass-brightness-white")).toBe("0.5");
    expect(document.documentElement.style.getPropertyValue("--prayu-glass-glow")).toBe("1");
    expect(readPrayuGlassSettings()).toEqual(updated);

    applyPrayuGlassSettings(prayuGlassPresets.clear);
    expect(readPrayuGlassSettings()).toMatchObject({ blur: 0, frost: 8, brightness: 50 });

    const reset = resetPrayuGlassSettings();
    expect(reset).toEqual(defaultPrayuGlassSettings);
    expect(document.documentElement.dataset.prayuGlassMode).toBe("mica");
    expect(document.documentElement.style.getPropertyValue("--prayu-glass-blur")).toBe("5px");
  });

  it("keeps appearance changes non-blocking when storage is unavailable", () => {
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new DOMException("storage disabled", "SecurityError");
    });

    expect(() => applyPrayuTheme("glass")).not.toThrow();
    expect(() => applyPrayuGlassSettings({ blur: 12, frost: 45 })).not.toThrow();
    expect(document.documentElement.dataset.prayuTheme).toBe("glass");
    expect(document.documentElement.style.getPropertyValue("--prayu-glass-blur")).toBe("12px");
    expect(() => savePrayuReviewColors("glass", { add: "#66ccff" })).not.toThrow();
    expect(document.documentElement.style.getPropertyValue("--prayu-diff-add")).toBe("#66ccff");
  });

  it("applies and remembers review colors per theme", () => {
    applyPrayuTheme("dark");
    expect(document.documentElement.style.getPropertyValue("--prayu-diff-add")).toBe("#7ee787");
    expect(document.documentElement.style.getPropertyValue("--prayu-diff-delete")).toBe("#ffa198");

    const saved = savePrayuReviewColors("dark", { add: "#66CCFF" });
    expect(saved).toEqual({ add: "#66ccff", remove: "#ffa198" });
    expect(document.documentElement.style.getPropertyValue("--prayu-diff-add")).toBe("#66ccff");
    expect(JSON.parse(window.localStorage.getItem("prayu.reviewColors") ?? "{}")).toEqual({
      dark: { add: "#66ccff", remove: "#ffa198" },
    });

    applyPrayuTheme("light");
    expect(document.documentElement.style.getPropertyValue("--prayu-diff-add")).toBe("#1a7f37");
    applyPrayuTheme("dark");
    expect(document.documentElement.style.getPropertyValue("--prayu-diff-add")).toBe("#66ccff");

    const reset = resetPrayuReviewColors("dark");
    expect(reset).toEqual({ add: "#7ee787", remove: "#ffa198" });
    expect(document.documentElement.style.getPropertyValue("--prayu-diff-add")).toBe("#7ee787");
    expect(window.localStorage.getItem("prayu.reviewColors")).toBeNull();
  });

  it("normalizes stored review colors and ignores unusable values", () => {
    window.localStorage.setItem("prayu.reviewColors", JSON.stringify({
      light: { add: "#ABCDEF", remove: "red" },
      dark: "not-an-object",
      glass: { add: 42, remove: "#112233" },
    }));
    const colors = readPrayuReviewColors();
    expect(colors.light).toEqual({ add: "#abcdef", remove: "#cf222e" });
    expect(colors.dark).toEqual({ add: "#7ee787", remove: "#ffa198" });
    expect(colors.glass).toEqual({ add: "#3e7659", remove: "#112233" });

    applyPrayuTheme("dark");
    expect(savePrayuReviewColors("dark", { add: "invalid", remove: "#445566" }))
      .toEqual({ add: "#7ee787", remove: "#445566" });

    window.localStorage.setItem("prayu.reviewColors", "{");
    expect(readPrayuReviewColors()).toEqual(defaultPrayuReviewColors);
  });

  it("saves and resets Sketchbook colors without changing existing theme overrides", () => {
    const previous = {
      light: { add: "#225533", remove: "#991100" },
      dark: { add: "#aaffaa" },
      glass: { remove: "#993311" },
    };
    window.localStorage.setItem("prayu.reviewColors", JSON.stringify(previous));
    applyPrayuTheme("light");
    applyPrayuTheme("sketchbook", false);
    const style = document.documentElement.style;
    expect(style.getPropertyValue("--prayu-diff-add")).toBe("#326747");
    expect(style.getPropertyValue("--prayu-diff-delete")).toBe("#a23d38");
    savePrayuReviewColors("sketchbook", { add: "#123456" });
    expect(style.getPropertyValue("--prayu-diff-add")).toBe("#123456");

    applyPrayuTheme("light");
    expect(style.getPropertyValue("--prayu-diff-add")).toBe(previous.light.add);
    applyPrayuTheme("sketchbook");
    expect(style.getPropertyValue("--prayu-diff-add")).toBe("#123456");
    resetPrayuReviewColors("sketchbook");
    expect(style.getPropertyValue("--prayu-diff-add")).toBe("#326747");
    expect(JSON.parse(window.localStorage.getItem("prayu.reviewColors") ?? "{}")).toEqual(previous);
  });

  it("switches review colors when the system theme changes", async () => {
    const media = Object.assign(new EventTarget(), { matches: true });
    vi.stubGlobal("matchMedia", vi.fn(() => media));
    savePrayuReviewColors("light", { add: "#123456" });
    applyPrayuTheme("system");
    expect(document.documentElement.dataset.prayuTheme).toBe("light");
    expect(document.documentElement.style.getPropertyValue("--prayu-diff-add")).toBe("#123456");

    media.matches = false;
    await act(async () => { media.dispatchEvent(new Event("change")); });
    expect(document.documentElement.dataset.prayuTheme).toBe("dark");
    expect(document.documentElement.style.getPropertyValue("--prayu-diff-add")).toBe("#7ee787");
  });
});

