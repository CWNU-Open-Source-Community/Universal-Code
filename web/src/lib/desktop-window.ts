import { useSyncExternalStore } from "react";

export type DesktopWindowMaterial = "accent" | "acrylic" | "mica" | "mica-alt" | "transparent" | "default";
type AppliedMaterial = DesktopWindowMaterial | "unavailable";

interface WailsWindowRuntime {
  EventsOn?: (name: string, callback: (id: string, material: AppliedMaterial) => void) => () => void;
  EventsEmit?: (name: string, id: string, material: DesktopWindowMaterial) => void;
  ClipboardGetText?: () => Promise<string>;
  ClipboardSetText?: (text: string) => Promise<boolean>;
  Quit?: () => void;
  WindowMinimise?: () => void;
  WindowIsMinimised?: () => Promise<boolean>;
  WindowIsFullscreen?: () => Promise<boolean>;
  WindowIsMaximised?: () => Promise<boolean>;
  WindowMaximise?: () => void;
  WindowUnmaximise?: () => void;
  WindowGetSize?: () => Promise<{ w: number; h: number }>;
  WindowGetPosition?: () => Promise<{ x: number; y: number }>;
  WindowSetSize?: (width: number, height: number) => void;
  WindowSetMinSize?: (width: number, height: number) => void;
  WindowSetPosition?: (x: number, y: number) => void;
  WindowSetAlwaysOnTop?: (enabled: boolean) => void;
  WindowCenter?: () => void;
  WindowSetDarkTheme?: () => void;
  WindowSetLightTheme?: () => void;
  WindowToggleMaximise?: () => void;
}

declare global {
  interface Window {
    runtime?: WailsWindowRuntime;
  }
}

export function minimiseDesktopWindow(): void {
  window.runtime?.WindowMinimise?.();
}

export function toggleDesktopWindowMaximised(): void {
  window.runtime?.WindowToggleMaximise?.();
}

export function closeDesktopWindow(): void {
  window.runtime?.Quit?.();
}

export function setDesktopWindowTheme(theme: "light" | "dark" | "glass"): void {
  if (theme === "dark" || theme === "glass") {
    window.runtime?.WindowSetDarkTheme?.();
  } else {
    window.runtime?.WindowSetLightTheme?.();
  }
}

const materialEvent = "universal-code:window-material";
let lastID = 0;
let requested: DesktopWindowMaterial | undefined;
let stopListening: (() => void) | undefined;
let awaitingMaterial = false;

function subscribeToMaterial(notify: () => void): () => void {
  const observer = new MutationObserver(notify);
  observer.observe(document.documentElement, {
    attributes: true, attributeFilter: ["data-window-material", "data-universal-code-glass-mode"],
  });
  return () => observer.disconnect();
}

// A preference can fall back on this particular Windows build. Leave the saved
// choice intact and expose only the native reply to the renderer.
export function useDesktopWindowMaterial(): AppliedMaterial | undefined {
  // Keep the old material painted during a switch, without announcing it as a fallback.
  return useSyncExternalStore(subscribeToMaterial, () =>
    awaitingMaterial ? undefined : document.documentElement.dataset.windowMaterial as AppliedMaterial | undefined);
}

export function setDesktopWindowMaterial(mode: DesktopWindowMaterial): void {
  const { EventsEmit, EventsOn } = window.runtime ?? {};
  const root = document.documentElement;
  // Only a standalone browser needs a preview canvas. Wails already supplies
  // a transparent WebView while a material is being applied or retried.
  root.toggleAttribute("data-mist-preview", mode !== "default" && !window.runtime);
  if (!EventsOn || !EventsEmit) {
    stopListening?.();
    requested = undefined;
    delete root.dataset.windowMaterial;
    return;
  }
  // Opacity, depth and image changes are paint-only, including during a drag.
  if (requested === mode) return;
  stopListening?.();
  requested = mode;
  awaitingMaterial = mode !== "default";
  if (mode === "default") delete root.dataset.windowMaterial;

  // Wails schedules handlers independently. Keep the order across webview reloads.
  lastID = Math.max(lastID + 1, Date.now() * 1000);
  const id = String(lastID);
  let timer: number | undefined;
  let unsubscribe: (() => void) | undefined;
  const dispose = () => {
    window.clearTimeout(timer);
    unsubscribe?.();
    stopListening = undefined;
    awaitingMaterial = false;
  };
  stopListening = dispose;
  const finish = (actual: AppliedMaterial) => {
    if (stopListening !== dispose) return;
    dispose();
    if (mode !== "default") root.dataset.windowMaterial = actual;
  };
  const send = (retry: boolean) => {
    // OnStartup can still be registering the listener at first paint.
    timer = window.setTimeout(() => {
      if (stopListening !== dispose) return;
      if (!retry) return send(true);
      if (mode === "default") return dispose();
      // A timeout does not cancel native work. Keep just the latest listener
      // until the real reply replaces the provisional fallback or the mode changes.
      awaitingMaterial = false;
      root.dataset.windowMaterial = "unavailable";
    }, retry ? 1800 : 550);
    try {
      EventsEmit(materialEvent, id, mode);
    } catch {
      finish("unavailable");
    }
  };
  try {
    unsubscribe = EventsOn(materialEvent + "-applied", (replyID, actual) => {
      if (replyID === id) finish(actual);
    });
    send(false);
  } catch {
    finish("unavailable");
  }
}
