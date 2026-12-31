import { useEffect, useState } from "react";
import { compactWindow } from "../lib/compact-window";

// Keep the route, editor and pending requests mounted. A regular browser
// folds in place. Wails can additionally give the dock its own window bounds.
export function useCompactWorkbench(glass: boolean) {
  const [folded, setFolded] = useState(false);
  const compact = glass && folded;
  useEffect(() => {
    if (!glass) setFolded(false);
    if (!compact) return;
    const controller = new AbortController();
    let restore: (() => void) | undefined;
    void compactWindow(controller.signal).then((dispose) => {
      if (controller.signal.aborted) dispose?.();
      else restore = dispose;
    });
    const expand = () => setFolded(false);
    const keydown = (event: KeyboardEvent) => {
      if (event.key === "Escape" && !event.defaultPrevented && !event.isComposing) {
        event.preventDefault();
        expand();
      }
    };
    window.addEventListener("keydown", keydown);
    window.addEventListener("hashchange", expand);
    return () => {
      window.removeEventListener("keydown", keydown);
      window.removeEventListener("hashchange", expand);
      controller.abort();
      restore?.();
    };
  }, [compact, glass]);
  return { compact, setFolded };
}
