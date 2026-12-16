import { createContext, useContext, useLayoutEffect, useRef, useState } from "react";
import { useLocale } from "../../lib/locale";
import "./static-preview.css";

// Only the active, displayable file mounts this component. Report that
// actual view so the toolbar also follows changes made inside the file tab.
export const StaticPreviewVisibility = createContext<((visible: boolean) => void) | null>(null);

// The host serves this shell with a separate CSP. Only its nested, opaque
// document sees the file, never the workbench DOM or a workspace URL.
export function StaticPreview({ format, path, content }: {
  format: "html" | "svg"; path: string; content: string;
}) {
  const { t } = useLocale();
  const onVisibility = useContext(StaticPreviewVisibility);
  useLayoutEffect(() => {
    onVisibility?.(true);
    return () => onVisibility?.(false);
  }, [onVisibility]);
  const frame = useRef<HTMLIFrameElement>(null);
  const sent = useRef(false);
  const focusBeforeLoad = useRef<HTMLElement | null>(null);
  const [status, setStatus] = useState<"loading" | "ready" | "failed">("loading");
  useLayoutEffect(() => {
    const timeout = window.setTimeout(() => setStatus("failed"), 8000);
    const onMessage = (event: MessageEvent) => {
      if (!sent.current || !frame.current || event.source !== frame.current.contentWindow ||
        event.origin !== "null" || event.data?.type !== "uc-static-preview-ready") return;
      window.clearTimeout(timeout);
      // A file can call element.focus() during startup even in a sandbox.
      if (document.activeElement === frame.current && focusBeforeLoad.current?.isConnected) {
        focusBeforeLoad.current.focus({ preventScroll: true });
      }
      setStatus("ready");
    };
    window.addEventListener("message", onMessage);
    return () => { window.clearTimeout(timeout); window.removeEventListener("message", onMessage); };
  }, []);
  if (status === "failed") return <p role="alert">
    {t("隔离预览未能加载。请重新加载文件，或切换到源码。", "The isolated preview could not load. Reload the file or switch to Source.")}
  </p>;
  return <div className="v2-static-preview" aria-busy={status === "loading"}>
    {status === "loading" && <span role="status">{t("正在加载预览…", "Loading preview…")}</span>}
    <iframe ref={frame} title={t(`预览 ${path}`, `Preview ${path}`)} sandbox="allow-scripts" referrerPolicy="no-referrer"
      src="/static-preview.html" onError={() => setStatus("failed")} onLoad={(event) => {
        const target = event.currentTarget.contentWindow;
        if (!target || sent.current) { setStatus("failed"); return; }
        sent.current = true;
        focusBeforeLoad.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
        // Sandboxing without allow-same-origin gives the shell an opaque origin.
        target.postMessage({ type: "uc-static-preview", format, content }, "*");
      }} />
  </div>;
}
