import { desktopBridgeAvailable } from "./desktop-bridge";

const compact = { w: 84, h: 344 };
// Match cmd/universal-code-desktop/main.go. Wails has no minimum-size getter.
const minimum = { w: 480, h: 600 };
type Size = { w: number; h: number };
type Point = { x: number; y: number };
const methods = [
  "WindowIsMinimised", "WindowIsFullscreen", "WindowIsMaximised", "WindowMaximise", "WindowUnmaximise",
  "WindowGetSize", "WindowGetPosition", "WindowSetSize", "WindowSetMinSize", "WindowSetPosition", "WindowCenter",
] as const;
type Runtime = NonNullable<Window["runtime"]>;
function supportsCompact(runtime?: Runtime): runtime is Runtime & Required<Pick<Runtime, typeof methods[number]>> {
  return !!runtime && methods.every((name) => typeof runtime[name] === "function");
}

// On Windows, Wails v2 reads absolute physical pixels but writes offsets from
// the *current* monitor's work area. Never replay a secondary monitor's global
// coordinates. WebView2 exposes the local offset in CSS pixels.
function workArea() {
  const { availLeft, availTop, availWidth, availHeight } = window.screen as Screen & { availLeft?: number; availTop?: number };
  const scale = window.devicePixelRatio;
  if (availLeft == null || availTop == null || ![availLeft, availTop, availWidth, availHeight, scale].every(Number.isFinite) ||
    scale <= 0 || availWidth < compact.w || availHeight < compact.h) return;
  return { left: availLeft, top: availTop, width: availWidth, height: availHeight, scale };
}

function placement(point: Point, runtime: Required<Pick<Runtime, "WindowSetPosition" | "WindowCenter">>) {
  const initial = workArea();
  const x = initial?.left ? window.screenX - initial.left : point.x / window.devicePixelRatio;
  const y = initial?.top ? window.screenY - initial.top : point.y / window.devicePixelRatio;
  return (size: Size) => {
    const area = workArea();
    if (!initial || !area || !Number.isFinite(x) || !Number.isFinite(y) ||
      initial.left !== area.left || initial.top !== area.top) {
      runtime.WindowCenter();
      return;
    }
    const dx = Math.max(0, Math.min(x, area.width - size.w));
    const dy = Math.max(0, Math.min(y, area.height - size.h));
    // Resizing keeps the top left corner. Avoid reactivating a stationary
    // window, especially during cleanup when another app may have focus.
    if (dx === window.screenX - area.left && dy === window.screenY - area.top) return;
    runtime.WindowSetPosition(Math.round(dx * area.scale), Math.round(dy * area.scale));
  };
}

let busy = false;
function attempt(change: () => void): boolean {
  try { change(); return true; }
  catch { return false; }
}

// At most one owner can temporarily relax native window constraints. Abort
// also covers unmounts that happen before the caller receives its disposer.
export async function compactWindow(signal?: AbortSignal): Promise<(() => void) | undefined> {
  if (typeof window === "undefined") return;
  const runtime = window.runtime;
  if (busy || signal?.aborted || !supportsCompact(runtime) || !desktopBridgeAvailable()) return;
  busy = true;
  let done = false;
  let maximise = false;
  let pinned = false;
  let nextPoll: number | undefined;
  let original: { size: Size; place: (size: Size) => void } | undefined;
  let release!: () => void;
  const cancelled = new Promise<undefined>((resolve) => { release = () => resolve(undefined); });
  const restore = () => {
    if (done) return;
    done = true;
    release();
    window.clearTimeout(timeout);
    window.clearTimeout(nextPoll);
    window.removeEventListener("pagehide", restore);
    signal?.removeEventListener("abort", restore);
    if (pinned) attempt(() => runtime.WindowSetAlwaysOnTop?.(false));
    if (original) {
      const { size, place } = original;
      // Each recovery action is independent, even if a native setter throws.
      attempt(() => runtime.WindowSetMinSize(minimum.w, minimum.h));
      if (!attempt(() => runtime.WindowSetSize(size.w, size.h))) maximise = true;
      if (!attempt(() => place(size))) attempt(() => runtime.WindowCenter());
    }
    if (maximise) attempt(() => runtime.WindowMaximise());
    busy = false;
  };
  const timeout = window.setTimeout(restore, 1800);
  window.addEventListener("pagehide", restore);
  signal?.addEventListener("abort", restore);
  const guard = () => {
    if (done || window.runtime !== runtime) throw new Error("Window transition interrupted");
  };
  // Wails dispatches setters on separate goroutines. Observe their result
  // before measuring the restored bounds or committing to the narrow view.
  const retry = async (check: () => Promise<boolean>) => {
    for (let i = 0; i < 12; i++) {
      await new Promise((resolve) => { nextPoll = window.setTimeout(resolve, 32); });
      guard();
      const complete = await check();
      guard();
      if (complete) return;
    }
    throw new Error("Native window did not resize");
  };
  const enter = async () => {
    const [fullscreen, minimised, maximised] = await Promise.all([
      runtime.WindowIsFullscreen(), runtime.WindowIsMinimised(), runtime.WindowIsMaximised(),
    ]);
    guard();
    if (fullscreen !== false || minimised !== false || typeof maximised !== "boolean") return;
    if (maximised) {
      maximise = true;
      runtime.WindowUnmaximise();
      await retry(async () => (await runtime.WindowIsMaximised()) === false);
    }
    const [size, point, nowFullscreen, nowMinimised] = await Promise.all([
      runtime.WindowGetSize(), runtime.WindowGetPosition(), runtime.WindowIsFullscreen(), runtime.WindowIsMinimised(),
    ]);
    guard();
    if (nowFullscreen !== false || nowMinimised !== false ||
      ![size.w, size.h, point.x, point.y].every(Number.isSafeInteger) ||
      size.w < minimum.w || size.h < minimum.h) return;
    original = { size, place: placement(point, runtime) };
    runtime.WindowSetMinSize(compact.w, compact.h);
    runtime.WindowSetSize(compact.w, compact.h);
    let retried = false;
    await retry(async () => {
      const next = await runtime.WindowGetSize();
      guard();
      if (Number.isFinite(next.w) && Number.isFinite(next.h) &&
        Math.abs(next.w - compact.w) <= 1 && Math.abs(next.h - compact.h) <= 1) return true;
      // A size request can reach the host before its new minimum.
      if (!retried) {
        retried = true;
        runtime.WindowSetSize(compact.w, compact.h);
      }
      return false;
    });
    guard();
    original.place(compact);
    if (runtime.WindowSetAlwaysOnTop) {
      pinned = true;
      runtime.WindowSetAlwaysOnTop(true);
    }
    return restore;
  };
  try {
    const result = await Promise.race([enter(), cancelled]);
    if (result && !done) return result;
  } catch { /* Unsupported or interrupted transitions use the in-app toolbar. */ }
  finally { window.clearTimeout(timeout); }
  restore();
}
