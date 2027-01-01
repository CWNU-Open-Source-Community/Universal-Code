import { useEffect, useState } from "react";
import { desktopBridgeAvailable } from "../lib/desktop-bridge";
import { setDesktopWindowCompact } from "../lib/desktop-window";

// Keep the route, editor and pending requests mounted. A regular browser
// folds in place. Wails can additionally give the dock its own window bounds.
export function useCompactWorkbench(glass: boolean) {
  const [folded, setFolded] = useState(false);
  const compact = glass && folded;
  // Reloading a folded WebView may have interrupted the previous cleanup.
  useEffect(() => {
    if (desktopBridgeAvailable()) setDesktopWindowCompact(false);
  }, []);
  useEffect(() => {
    if (!glass) setFolded(false);
    if (!compact) return;
    let desktop = desktopBridgeAvailable();
    if (desktop) setDesktopWindowCompact(true);
    const restore = () => {
      if (desktop) setDesktopWindowCompact(false);
      desktop = false;
    };
    const expand = () => setFolded(false);
    const keydown = (event: KeyboardEvent) => {
      if (event.key === "Escape" && !event.defaultPrevented && !event.isComposing) {
        event.preventDefault();
        expand();
      }
    };
    window.addEventListener("keydown", keydown);
    window.addEventListener("hashchange", expand);
    window.addEventListener("pagehide", restore);
    window.addEventListener("pageshow", expand);
    return () => {
      window.removeEventListener("keydown", keydown);
      window.removeEventListener("hashchange", expand);
      window.removeEventListener("pagehide", restore);
      window.removeEventListener("pageshow", expand);
      restore();
    };
  }, [compact, glass]);
  return { compact, setFolded };
}
