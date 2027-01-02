import { act, renderHook, waitFor } from "@testing-library/react";
import {
  applyUniversalCodeGlassSettings,
  applyUniversalCodeTheme,
  defaultUniversalCodeGlassSettings,
  defaultUniversalCodeReviewColors,
  hasUnsavedGlassSettings,
  initializeUniversalCodeAppearance,
  normalizeUniversalCodeGlassSettings,
  readUniversalCodeGlassSettings,
  readUniversalCodeReviewColors,
  readUniversalCodeTheme,
  readUniversalCodeThemePreference,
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

  it("restores a dark Mist window, applies only material changes and leaves other themes clean", () => {
    const send = vi.fn();
    let reply: (id: string, mode: "accent" | "mica-alt" | "transparent" | "default") => void;
    const runtime = {
      WindowSetDarkTheme: vi.fn(),
      EventsOn: (_: string, fn: typeof reply) => { reply = fn; return () => {}; },
      EventsEmit: (name: string, id: string, mode: Parameters<typeof reply>[1]) => {
        send(name, id, mode);
        reply(id, mode);
      },
    };
    vi.stubGlobal("runtime", runtime);
    applyUniversalCodeTheme("glass");
    const { dataset, style } = document.documentElement;
    expect(runtime.WindowSetDarkTheme).toHaveBeenCalledOnce();
    expect(style.colorScheme).toBe("dark");
    expect(style.getPropertyValue("--mist-opacity")).toBe("0.2");
    expect(style.getPropertyValue("--mist-depth")).toBe("0.11");
    expect(style.getPropertyValue("--mist-image-opacity")).toBe("0.28");
    expect(style.getPropertyValue("--mist-image")).toBe("none");
    expect(readUniversalCodeGlassSettings()).toEqual(defaultUniversalCodeGlassSettings);

    applyUniversalCodeGlassSettings({ depth: 99, opacity: 0, imageOpacity: 42 });
    expect(send).toHaveBeenCalledOnce();
    applyUniversalCodeGlassSettings({ windowsBackdrop: "mica-alt" });
    applyUniversalCodeGlassSettings({ systemGlass: false });
    expect(dataset.universalCodeGlassMode).toBe("transparent");
    applyUniversalCodeTheme("light", false);
    expect(dataset.universalCodeGlassMode).toBeUndefined();
    for (const name of ["--mist-opacity", "--mist-depth", "--mist-image-opacity", "--mist-image"]) {
      expect(style.getPropertyValue(name)).toBe("");
    }

    initializeUniversalCodeAppearance();
    expect(dataset.universalCodeTheme).toBe("glass");
    expect(dataset.universalCodeGlassMode).toBe("transparent");
    expect(style.getPropertyValue("--mist-opacity")).toBe("0");
    expect(style.getPropertyValue("--mist-depth")).toBe("0.99");
    expect(style.getPropertyValue("--mist-image-opacity")).toBe("0.42");
    applyUniversalCodeGlassSettings({ systemGlass: true });
    expect(send.mock.calls.map((call) => call[2]))
      .toEqual(["accent", "mica-alt", "transparent", "default", "transparent", "mica-alt"]);
  });

  it.each([0, 100])("ignores legacy panel frost %i without rewriting the stored record on startup", (frost) => {
    const legacy = JSON.stringify({ mode: "compat", blur: 7.5, frost, glow: true });
    localStorage.setItem("universal-code.glass", legacy);
    applyUniversalCodeTheme("glass");
    expect(readUniversalCodeGlassSettings()).toEqual(defaultUniversalCodeGlassSettings);
    expect(localStorage.getItem("universal-code.glass")).toBe(legacy);
    expect(document.documentElement.style.getPropertyValue("--mist-opacity")).toBe("0.2");
    expect(document.documentElement.style.getPropertyValue("--mist-depth")).toBe("0.11");
  });

  it.each([0, 100])("restores explicit window opacity %i independently of legacy panel frost", (opacity) => {
    localStorage.setItem("universal-code.glass", JSON.stringify({ opacity, frost: 100 - opacity }));
    applyUniversalCodeTheme("glass");
    expect(readUniversalCodeGlassSettings().opacity).toBe(opacity);
    expect(document.documentElement.style.getPropertyValue("--mist-opacity")).toBe(String(opacity / 100));
  });

  it("normalizes unsupported glass preferences", () => {
    for (const value of ["{", "null", "[]", JSON.stringify({
      systemGlass: 0, windowsBackdrop: "invalid", opacity: "25", depth: null, imageOpacity: true,
    })]) {
      localStorage.setItem("universal-code.glass", value);
      expect(readUniversalCodeGlassSettings()).toEqual(defaultUniversalCodeGlassSettings);
    }
    expect(normalizeUniversalCodeGlassSettings({ opacity: -1, depth: 101, imageOpacity: 60.7 }))
      .toEqual({ ...defaultUniversalCodeGlassSettings, opacity: 0, depth: 100, imageOpacity: 61 });
    expect(normalizeUniversalCodeGlassSettings({ opacity: Infinity, depth: NaN })).toEqual(defaultUniversalCodeGlassSettings);
  });

  it("keeps inactive Mist settings out of the current theme", () => {
    applyUniversalCodeTheme("sketchbook");
    applyUniversalCodeGlassSettings({ opacity: 100, windowsBackdrop: "acrylic" });
    expect(document.documentElement.style.getPropertyValue("--mist-opacity")).toBe("");
    expect(document.documentElement.dataset.universalCodeGlassMode).toBeUndefined();
    applyUniversalCodeTheme("glass");
    expect(document.documentElement.style.getPropertyValue("--mist-opacity")).toBe("1");
    expect(document.documentElement.dataset.universalCodeGlassMode).toBe("acrylic");
  });

  it("keeps the applied preferences when storage becomes unreadable before opening settings", () => {
    vi.stubGlobal("matchMedia", () => Object.assign(new EventTarget(), { matches: false }));
    localStorage.setItem("universal-code.glass", JSON.stringify({ depth: 75 }));
    applyUniversalCodeTheme("glass");
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => { throw new Error("blocked"); });

    expect(readUniversalCodeThemePreference()).toBe("glass");
    expect(readUniversalCodeGlassSettings().depth).toBe(75);
    applyUniversalCodeTheme("system", false);
    expect(document.documentElement.dataset.universalCodeTheme).toBe("dark");
    expect(readUniversalCodeThemePreference()).toBe("system");
  });

  it("keeps appearance changes non-blocking when storage is unavailable", () => {
    const blocked = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new DOMException("storage disabled", "SecurityError");
    });

    expect(() => applyUniversalCodeTheme("glass")).not.toThrow();
    const onError = vi.fn();
    expect(() => applyUniversalCodeGlassSettings({ opacity: 45 }, onError)).not.toThrow();
    expect(onError).toHaveBeenCalledOnce();
    expect(document.documentElement.dataset.universalCodeTheme).toBe("glass");
    expect(document.documentElement.style.getPropertyValue("--mist-opacity")).toBe("0.45");
    expect(() => saveUniversalCodeReviewColors("glass", { add: "#66ccff" })).not.toThrow();
    expect(document.documentElement.style.getPropertyValue("--universal-code-diff-add")).toBe("#66ccff");
    blocked.mockRestore();
    expect(hasUnsavedGlassSettings()).toBe(true);
    vi.stubGlobal("document", document.implementation.createHTMLDocument());
    try {
      expect(hasUnsavedGlassSettings()).toBe(false);
      expect(readUniversalCodeGlassSettings()).toEqual(defaultUniversalCodeGlassSettings);
    } finally {
      vi.unstubAllGlobals();
    }
    applyUniversalCodeGlassSettings({ depth: 54 });
    expect(hasUnsavedGlassSettings()).toBe(false);
    expect(readUniversalCodeGlassSettings()).toMatchObject({ opacity: 45, depth: 54 });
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
    expect(colors.glass).toEqual({ add: "#7ee787", remove: "#112233" });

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

