import { desktopBridgeAvailable } from "./desktop-bridge";

const compact = { w: 84, h: 344 };
// Match cmd/universal-code-desktop/main.go. Wails has no minimum-size getter.
const minimum = { w: 480, h: 600 };
type Size = { w: number; h: number };
type Point = { x: number; y: number };
type Check = (lastAttempt: boolean) => boolean | Promise<boolean>;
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

function fitToScreen(size: Size): Size {
  const area = workArea();
  if (!area) return size;
  return {
    w: Math.max(minimum.w, Math.min(size.w, area.width)),
    h: Math.max(minimum.h, Math.min(size.h, area.height)),
  };
}

function placement(point: Point, runtime: Required<Pick<Runtime, "WindowSetPosition" | "WindowCenter">>) {
  const initial = workArea();
  const x = initial?.left ? window.screenX - initial.left : point.x / window.devicePixelRatio;
  const y = initial?.top ? window.screenY - initial.top : point.y / window.devicePixelRatio;
  const at = (left: number, top: number) => () =>
    Math.abs(window.screenX - left) <= 1 && Math.abs(window.screenY - top) <= 1;
  return (size: Size): Check | undefined => {
    const area = workArea();
    if (!initial || !area || !Number.isFinite(x) || !Number.isFinite(y) ||
      initial.left !== area.left || initial.top !== area.top) {
      // Centering a window taller than this monitor would hide its titlebar.
      if (area && (size.w > area.width || size.h > area.height)) {
        runtime.WindowSetPosition(0, 0);
        return at(area.left, area.top);
      }
      runtime.WindowCenter();
      if (area) return at(area.left + (area.width - size.w) / 2, area.top + (area.height - size.h) / 2);
      return;
    }
    const dx = Math.max(0, Math.min(x, area.width - size.w));
    const dy = Math.max(0, Math.min(y, area.height - size.h));
    // Resizing keeps the top left corner. Avoid reactivating a stationary
    // window, especially during cleanup when another app may have focus.
    if (dx === window.screenX - area.left && dy === window.screenY - area.top) return;
    runtime.WindowSetPosition(Math.round(dx * area.scale), Math.round(dy * area.scale));
    return at(area.left + dx, area.top + dy);
  };
}

let busy = false;
let restoring: Promise<boolean> | undefined;
function attempt(change: () => void): boolean {
  try { change(); return true; }
  catch { return false; }
}

// At most one owner can temporarily relax native window constraints. Abort
// also covers unmounts that happen before the caller receives its disposer.
export async function compactWindow(signal?: AbortSignal): Promise<(() => void) | undefined> {
  if (typeof window === "undefined") return;
  const runtime = window.runtime;
  if (restoring && !(await restoring)) return;
  if (busy || signal?.aborted || runtime !== window.runtime || !supportsCompact(runtime) || !desktopBridgeAvailable()) return;
  busy = true;
  let phase: "owned" | "restoring" | "released" = "owned";
  let maximise = false;
  let pinned = false;
  let pendingChange: Check | undefined;
  let nextPoll: number | undefined;
  let original: { size: Size; place: ReturnType<typeof placement> } | undefined;
  let release!: () => void;
  const cancelled = new Promise<undefined>((resolve) => { release = () => resolve(undefined); });
  const restore = (event?: Event) => {
    if (phase !== "owned") return;
    phase = "restoring";
    release();
    window.clearTimeout(timeout);
    window.clearTimeout(nextPoll);
    window.removeEventListener("pagehide", restore);
    signal?.removeEventListener("abort", restore);
    if (pinned) attempt(() => runtime.WindowSetAlwaysOnTop?.(false));
    const steps: (() => Check | void)[] = [];
    // A quick Escape can arrive before an asynchronous setter has run.
    // Observing the old bounds at that moment does not confirm recovery.
    if (pendingChange && event?.type === "abort") steps.push(() => pendingChange);
    const size = original && fitToScreen(original.size);
    if (original && size) {
      const { place } = original;
      const resize = () => runtime.WindowSetSize(size.w, size.h);
      let misses = 0;
      const atSize = async () => {
        const next = await runtime.WindowGetSize();
        guard("restoring");
        if (next.w >= minimum.w && next.h >= minimum.h &&
          Math.abs(next.w - size.w) <= 1 && Math.abs(next.h - size.h) <= 1) {
          misses = 0;
          return true;
        }
        // A compact resize issued immediately before cancellation can arrive late.
        if (++misses === 3) resize();
        return false;
      };
      // SetMinSize can itself resize a small window. Let the app regain its
      // original size first, then check again after restoring the constraint.
      steps.push(() => {
        if (attempt(resize)) return atSize;
        maximise = true;
      }, () => {
        runtime.WindowSetMinSize(minimum.w, minimum.h);
        return atSize;
      }, () => {
        try { return place(size); }
        catch { runtime.WindowCenter(); }
      });
    }
    if (maximise || original) steps.push(() => {
      if (!maximise) return;
      runtime.WindowMaximise();
      return async (last) => {
        if (!(await runtime.WindowIsMaximised())) return false;
        if (!size || last) return true;
        guard("restoring");
        const next = await runtime.WindowGetSize();
        return next.w !== size.w || next.h !== size.h;
      };
    });

    let complete: ((canResume: boolean) => void) | undefined;
    let deadline: number | undefined;
    const finish = (interruption?: Event) => {
      if (phase !== "restoring") return;
      phase = "released";
      window.removeEventListener("pagehide", finish);
      window.clearTimeout(deadline);
      window.clearTimeout(nextPoll);
      // Unloading, failed or stalled reads cannot await native confirmation.
      // Issue every remaining recovery step once, even if one setter throws.
      for (const step of steps.splice(0)) attempt(step);
      busy = false;
      restoring = undefined;
      complete?.(interruption?.type !== "pagehide");
    };
    if (!steps.length || event?.type === "pagehide") { finish(); return; }
    restoring = new Promise<boolean>((resolve) => { complete = resolve; });
    deadline = window.setTimeout(finish, 1800);
    window.addEventListener("pagehide", finish);
    const recover = async () => {
      while (steps.length) {
        const check = steps.shift()!();
        if (check) await retry(check, "restoring");
      }
    };
    void recover().then(() => finish(), () => finish());
  };
  const timeout = window.setTimeout(restore, 1800);
  window.addEventListener("pagehide", restore);
  signal?.addEventListener("abort", restore);
  const guard = (expected: "owned" | "restoring" = "owned") => {
    if (phase !== expected || window.runtime !== runtime) throw new Error("Window transition interrupted");
  };
  // Wails dispatches setters on separate goroutines. Observe their result
  // before measuring the restored bounds or committing to the narrow view.
  const retry = async (check: Check, expected: "owned" | "restoring" = "owned") => {
    for (let remaining = 12; remaining > 0; remaining--) {
      await new Promise((resolve) => { nextPoll = window.setTimeout(resolve, 32); });
      guard(expected);
      const complete = await check(remaining === 1);
      guard(expected);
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
      const before = await runtime.WindowGetSize();
      guard();
      maximise = true;
      runtime.WindowUnmaximise();
      pendingChange = async () => (await runtime.WindowIsMaximised()) === false;
      await retry(async (last) => {
        if ((await runtime.WindowIsMaximised()) !== false) return false;
        guard();
        // The style and WebView viewport may update before the native bounds.
        // Allow a normal window to fill the same work area after a short wait.
        const next = await runtime.WindowGetSize();
        return next.w !== before.w || next.h !== before.h || last;
      });
      pendingChange = undefined;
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
    pendingChange = async () => {
      const next = await runtime.WindowGetSize();
      return next.w !== size.w || next.h !== size.h;
    };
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
    pendingChange = undefined;
    original.place(compact);
    if (runtime.WindowSetAlwaysOnTop) {
      pinned = true;
      runtime.WindowSetAlwaysOnTop(true);
    }
    return restore;
  };
  try {
    const result = await Promise.race([enter(), cancelled]);
    if (result && phase === "owned") return result;
  } catch { /* Unsupported or interrupted transitions use the in-app toolbar. */ }
  finally { window.clearTimeout(timeout); }
  restore();
}
