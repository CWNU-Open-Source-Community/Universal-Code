// WebView2 94 supports AbortSignal but predates throwIfAborted and reason.
export function throwIfAborted(signal: AbortSignal) {
  if (!signal.aborted) return;
  throw signal.reason === undefined ? new DOMException("Aborted", "AbortError") : signal.reason;
}
