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
    // A history traversal can deliver hashchange after popstate has already
    // shown the new page and the user has folded it.
    const foldedURL = window.location.href;
    const onHashChange = () => {
      if (window.location.href !== foldedURL) expand();
    };
    const keydown = (event: KeyboardEvent) => {
      if (event.key === "Escape" && !event.defaultPrevented && !event.isComposing) {
        event.preventDefault();
        expand();
      }
    };
    window.addEventListener("keydown", keydown);
    window.addEventListener("hashchange", onHashChange);
    window.addEventListener("pagehide", restore);
    window.addEventListener("pageshow", expand);
    return () => {
      window.removeEventListener("keydown", keydown);
      window.removeEventListener("hashchange", onHashChange);
      window.removeEventListener("pagehide", restore);
      window.removeEventListener("pageshow", expand);
      restore();
    };
  }, [compact, glass]);
  return { compact, setFolded };
}
