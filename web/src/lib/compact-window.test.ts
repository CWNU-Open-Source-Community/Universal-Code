import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { compactWindow } from "./compact-window";

function desktop() {
  vi.stubGlobal("screen", { availLeft: 0, availTop: 0, availWidth: 1600, availHeight: 1000 });
  vi.stubGlobal("screenX", 160);
  vi.stubGlobal("screenY", 120);
  vi.stubGlobal("devicePixelRatio", 1);
  window.go = { desktop: { DesktopBridge: {
    Bootstrap: vi.fn(), InstallSkillPackage: vi.fn(), SelectSkillPackage: vi.fn(), PreviewSkillPackage: vi.fn(),
  } } };
  let size = { w: 1220, h: 804 };
  const runtime = {
    WindowIsFullscreen: vi.fn(async () => false),
    WindowIsMinimised: vi.fn(async () => false),
    WindowIsMaximised: vi.fn(async () => false),
    WindowUnmaximise: vi.fn(),
    WindowMaximise: vi.fn(),
    WindowGetPosition: vi.fn(async () => ({ x: 160, y: 120 })),
    WindowGetSize: vi.fn(async () => size),
    WindowSetSize: vi.fn((w: number, h: number) => { size = { w, h }; }),
    WindowSetMinSize: vi.fn(),
    WindowSetPosition: vi.fn(),
    WindowSetAlwaysOnTop: vi.fn(),
    WindowCenter: vi.fn(),
  };
  window.runtime = runtime;
  return runtime;
}

async function enter(signal?: AbortSignal) {
  const pending = compactWindow(signal);
  await vi.advanceTimersByTimeAsync(500);
  return pending;
}

beforeEach(() => vi.useFakeTimers());
afterEach(async () => {
  window.dispatchEvent(new Event("pagehide"));
  await vi.runAllTimersAsync();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  delete window.runtime;
  delete window.go;
});

it("observes restoration before reapplying the minimum that could clamp a still-small window", async () => {
  const runtime = desktop();
  const restore = await enter();
  let size = { w: 84, h: 344 };
  runtime.WindowGetSize.mockImplementation(async () => size);
  runtime.WindowSetSize.mockImplementation((w, h) => {
    window.setTimeout(() => { size = { w, h }; }, 64);
  });
  runtime.WindowSetMinSize.mockImplementation((w: number, h: number) => {
    // The native setter may measure the old size, then resize asynchronously.
    if (size.w < w || size.h < h) window.setTimeout(() => { size = { w, h }; }, 96);
  });
  restore!();
  await vi.advanceTimersByTimeAsync(500);
  expect(size).toEqual({ w: 1220, h: 804 });
  expect(runtime.WindowSetMinSize).toHaveBeenLastCalledWith(480, 600);
  expect(vi.getTimerCount()).toBe(0);
});

it("waits for the prior restore before folding again and honours cancellation during the wait", async () => {
  const runtime = desktop();
  const restore = await enter();
  let size = { w: 84, h: 344 };
  runtime.WindowGetSize.mockImplementation(async () => size);
  runtime.WindowSetSize.mockImplementation((w, h) => {
    window.setTimeout(() => { size = { w, h }; }, 48);
  });
  restore!();
  const controller = new AbortController();
  const abandoned = compactWindow(controller.signal);
  controller.abort();
  const next = compactWindow();
  await vi.advanceTimersByTimeAsync(800);
  expect(await abandoned).toBeUndefined();
  const expand = await next;
  expect(expand).toBeTypeOf("function");
  expect(size).toEqual({ w: 84, h: 344 });
  expand!();
  await vi.advanceTimersByTimeAsync(500);
  expect(size).toEqual({ w: 1220, h: 804 });
  expect(runtime.WindowSetMinSize.mock.calls).toEqual([[84, 344], [480, 600], [84, 344], [480, 600]]);
});

it("never starts a queued fold after pagehide ends the previous restore", async () => {
  const runtime = desktop();
  const restore = await enter();
  restore!();
  const pending = compactWindow();
  await vi.advanceTimersByTimeAsync(8);
  window.dispatchEvent(new Event("pagehide"));
  await vi.runAllTimersAsync();
  expect(await pending).toBeUndefined();
  expect(runtime.WindowSetMinSize).toHaveBeenLastCalledWith(480, 600);
  expect(runtime.WindowSetAlwaysOnTop).toHaveBeenLastCalledWith(false);
});

it("recovers an interrupted fold even when the first native resize is delivered late", async () => {
  const runtime = desktop();
  let size = { w: 1220, h: 804 };
  let minimum = { w: 480, h: 600 };
  runtime.WindowGetSize.mockImplementation(async () => size);
  runtime.WindowSetMinSize.mockImplementation((w, h) => { minimum = { w, h }; });
  runtime.WindowSetSize.mockImplementation((w, h) => {
    window.setTimeout(() => {
      size = { w: Math.max(minimum.w, w), h: Math.max(minimum.h, h) };
    }, w === 84 ? 96 : 8);
  });
  const controller = new AbortController();
  const pending = compactWindow(controller.signal);
  await vi.advanceTimersByTimeAsync(8);
  controller.abort();
  await vi.runAllTimersAsync();
  expect(await pending).toBeUndefined();
  expect(size).toEqual({ w: 1220, h: 804 });
  expect(minimum).toEqual({ w: 480, h: 600 });
  expect(runtime.WindowSetAlwaysOnTop).not.toHaveBeenCalled();
});

it("re-maximises after a delayed unmaximise when cancelled before the first measurement", async () => {
  const runtime = desktop();
  let maximised = true;
  runtime.WindowIsMaximised.mockImplementation(async () => maximised);
  runtime.WindowUnmaximise.mockImplementation(() => {
    window.setTimeout(() => { maximised = false; }, 96);
  });
  runtime.WindowMaximise.mockImplementation(() => { maximised = true; });
  const controller = new AbortController();
  const pending = compactWindow(controller.signal);
  await vi.advanceTimersByTimeAsync(8);
  controller.abort();
  await vi.runAllTimersAsync();
  expect(await pending).toBeUndefined();
  expect(maximised).toBe(true);
  expect(runtime.WindowSetMinSize).not.toHaveBeenCalled();
});

it("recovers a late resize and completes placement before restoring maximisation", async () => {
  const runtime = desktop();
  runtime.WindowIsMaximised.mockResolvedValueOnce(true);
  const restore = await enter();
  vi.stubGlobal("screenX", 900);
  let maximised = false;
  runtime.WindowSetPosition.mockImplementation(() => {
    window.setTimeout(() => vi.stubGlobal("screenX", 160), 64);
  });
  runtime.WindowMaximise.mockImplementation(() => {
    window.setTimeout(() => { maximised = true; }, 64);
  });
  runtime.WindowIsMaximised.mockImplementation(async () => maximised);
  // A late native size change overtakes the first restore request.
  restore!();
  window.setTimeout(() => runtime.WindowSetSize(480, 600), 40);
  await vi.advanceTimersByTimeAsync(180);
  expect(runtime.WindowSetSize).toHaveBeenLastCalledWith(1220, 804);
  expect(runtime.WindowSetPosition).toHaveBeenCalledExactlyOnceWith(160, 120);
  expect(runtime.WindowMaximise).not.toHaveBeenCalled();
  await vi.advanceTimersByTimeAsync(60);
  expect(runtime.WindowMaximise).toHaveBeenCalledOnce();
  expect(maximised).toBe(false);
  const controller = new AbortController();
  const queued = compactWindow(controller.signal);
  await vi.advanceTimersByTimeAsync(10);
  controller.abort();
  await vi.advanceTimersByTimeAsync(500);
  expect(await queued).toBeUndefined();
  expect(maximised).toBe(true);
  expect(runtime.WindowUnmaximise).toHaveBeenCalledOnce();
  expect(vi.getTimerCount()).toBe(0);
});

it.each(["pagehide", "timeout"])("finishes a stalled restore on %s and ignores its late measurement", async (reason) => {
  const runtime = desktop();
  const restore = await enter();
  let finish!: (size: { w: number; h: number }) => void;
  runtime.WindowGetSize.mockReturnValueOnce(new Promise((resolve) => { finish = resolve; }));
  restore!();
  await vi.advanceTimersByTimeAsync(40);
  if (reason === "pagehide") window.dispatchEvent(new Event("pagehide"));
  else await vi.advanceTimersByTimeAsync(1800);
  expect(runtime.WindowSetMinSize.mock.calls).toEqual([[84, 344], [480, 600]]);
  const next = await enter();
  expect(next).toBeTypeOf("function");
  finish({ w: 84, h: 344 });
  await vi.runAllTimersAsync();
  expect(runtime.WindowSetMinSize).toHaveBeenLastCalledWith(84, 344);
  expect(runtime.WindowSetSize).toHaveBeenCalledTimes(3);
  next!();
});

it("leaves browser tabs, incomplete runtimes and fullscreen or minimised windows alone", async () => {
  expect(await compactWindow()).toBeUndefined();
  const runtime = desktop();
  window.runtime = { ...runtime, WindowSetPosition: undefined };
  expect(await compactWindow()).toBeUndefined();
  window.runtime = runtime;
  runtime.WindowIsFullscreen.mockResolvedValueOnce(true);
  expect(await compactWindow()).toBeUndefined();
  runtime.WindowIsMinimised.mockResolvedValueOnce(true);
  expect(await compactWindow()).toBeUndefined();
  runtime.WindowGetSize.mockResolvedValueOnce({ w: 0, h: 0 });
  expect(await compactWindow()).toBeUndefined();
  delete window.go;
  expect(await compactWindow()).toBeUndefined();
  expect(runtime.WindowSetMinSize).not.toHaveBeenCalled();
  expect(runtime.WindowSetAlwaysOnTop).not.toHaveBeenCalled();
  expect(vi.getTimerCount()).toBe(0);
});

it("keeps one owner and restores the original position, size and minimum exactly once", async () => {
  const runtime = desktop();
  const pending = enter();
  expect(await compactWindow()).toBeUndefined();
  const restore = await pending;
  expect(restore).toBeTypeOf("function");
  expect(await compactWindow()).toBeUndefined();
  expect(runtime.WindowSetMinSize).toHaveBeenCalledWith(84, 344);
  expect(runtime.WindowSetSize).toHaveBeenCalledWith(84, 344);
  expect(runtime.WindowSetAlwaysOnTop).toHaveBeenCalledWith(true);
  expect(runtime.WindowSetPosition).not.toHaveBeenCalled();
  vi.stubGlobal("screenX", 800); // The compact window was dragged.
  restore!();
  restore!();
  window.dispatchEvent(new Event("pagehide"));
  expect(runtime.WindowSetPosition).toHaveBeenCalledExactlyOnceWith(160, 120);
  expect(runtime.WindowSetMinSize.mock.calls).toEqual([[84, 344], [480, 600]]);
  expect(runtime.WindowSetSize.mock.calls).toEqual([[84, 344], [1220, 804]]);
  expect(runtime.WindowSetAlwaysOnTop.mock.calls).toEqual([[true], [false]]);
  expect(runtime.WindowMaximise).not.toHaveBeenCalled();
  expect(vi.getTimerCount()).toBe(0);
});

it("keeps the normal bounds across a quick re-fold when maximised flags change before native bounds", async () => {
  const runtime = desktop();
  let size = { w: 1600, h: 1000 };
  vi.stubGlobal("innerWidth", size.w);
  vi.stubGlobal("innerHeight", size.h);
  let maximised = true;
  runtime.WindowIsMaximised.mockImplementation(async () => maximised);
  runtime.WindowMaximise.mockImplementation(() => {
    maximised = true;
    window.setTimeout(() => { size = { w: 1600, h: 1000 }; }, 80);
  });
  runtime.WindowUnmaximise.mockImplementation(() => {
    maximised = false;
    // The renderer may also resize before WindowGetSize catches up.
    window.setTimeout(() => {
      vi.stubGlobal("innerWidth", 1220);
      vi.stubGlobal("innerHeight", 804);
    }, 24);
    window.setTimeout(() => {
      size = { w: 1220, h: 804 };
    }, 320);
  });
  runtime.WindowGetSize.mockImplementation(async () => size);
  runtime.WindowSetSize.mockImplementation((w, h) => { size = { w, h }; });
  const restore = await enter();
  expect(size).toEqual({ w: 84, h: 344 });
  restore!();
  const refold = compactWindow();
  await vi.runAllTimersAsync();
  expect(size).toEqual({ w: 84, h: 344 });
  (await refold)!();
  await vi.runAllTimersAsync();
  expect(runtime.WindowSetSize).toHaveBeenLastCalledWith(1220, 804);
  expect(runtime.WindowMaximise).toHaveBeenCalledTimes(2);
  expect(size).toEqual({ w: 1600, h: 1000 });
});

it("waits for normal placement even at the same size and retries a resize clamped by the previous minimum", async () => {
  const runtime = desktop();
  runtime.WindowIsMaximised.mockResolvedValueOnce(true).mockResolvedValueOnce(true);
  runtime.WindowSetSize.mockImplementationOnce(() => {});
  const controller = new AbortController();
  const pending = compactWindow(controller.signal);
  await vi.advanceTimersByTimeAsync(36);
  expect(runtime.WindowUnmaximise).toHaveBeenCalledOnce();
  expect(runtime.WindowGetPosition).not.toHaveBeenCalled();
  expect(runtime.WindowSetMinSize).not.toHaveBeenCalled();
  await vi.runAllTimersAsync();
  const restore = await pending;
  expect(restore).toBeTypeOf("function");
  expect(runtime.WindowSetSize.mock.calls).toEqual([[84, 344], [84, 344]]);
  controller.abort();
  restore!();
  await vi.advanceTimersByTimeAsync(500);
  expect(runtime.WindowSetSize).toHaveBeenLastCalledWith(1220, 804);
  expect(runtime.WindowMaximise).toHaveBeenCalledOnce();
});

it("uses work-area offsets on a left-hand high-DPI screen and recentres after a monitor change", async () => {
  const runtime = desktop();
  vi.stubGlobal("devicePixelRatio", 1.5);
  vi.stubGlobal("screen", { availLeft: -1440, availTop: 20, availWidth: 1440, availHeight: 900 });
  vi.stubGlobal("screenX", -1520);
  vi.stubGlobal("screenY", 100);
  runtime.WindowGetPosition.mockResolvedValue({ x: -2280, y: 150 });
  const restore = await enter();
  expect(runtime.WindowSetPosition).toHaveBeenCalledExactlyOnceWith(0, 120);
  vi.stubGlobal("screen", { availLeft: 0, availTop: 0, availWidth: 1920, availHeight: 1080 });
  window.dispatchEvent(new Event("pagehide"));
  restore!();
  expect(runtime.WindowCenter).toHaveBeenCalledOnce();
  expect(runtime.WindowSetAlwaysOnTop).toHaveBeenLastCalledWith(false);
  expect(runtime.WindowSetPosition).toHaveBeenCalledOnce();
});

it.each([
  { width: 1280, height: 680, size: [1220, 680], position: undefined },
  { width: 960, height: 540, size: [960, 600], position: [0, 0] },
])("keeps the titlebar reachable on a smaller $width × $height secondary screen", async ({ width, height, size, position }) => {
  const runtime = desktop();
  const restore = await enter();
  vi.stubGlobal("devicePixelRatio", 1.5);
  vi.stubGlobal("screen", { availLeft: -width, availTop: 0, availWidth: width, availHeight: height });
  vi.stubGlobal("screenX", -width + 120);
  vi.stubGlobal("screenY", 80);
  restore!();
  await vi.advanceTimersByTimeAsync(600);
  expect(runtime.WindowSetSize).toHaveBeenLastCalledWith(...size);
  expect(runtime.WindowSetMinSize).toHaveBeenLastCalledWith(480, 600);
  if (position) {
    expect(runtime.WindowCenter).not.toHaveBeenCalled();
    expect(runtime.WindowSetPosition).toHaveBeenLastCalledWith(...position);
  } else {
    expect(runtime.WindowCenter).toHaveBeenCalledOnce();
  }
});

it("restores constraints after a native exception and still tries later recovery steps", async () => {
  const runtime = desktop();
  runtime.WindowSetAlwaysOnTop.mockImplementation(() => { throw new Error("bridge unavailable"); });
  expect(await enter()).toBeUndefined();
  expect(runtime.WindowSetAlwaysOnTop).toHaveBeenLastCalledWith(false);
  expect(runtime.WindowSetMinSize).toHaveBeenLastCalledWith(480, 600);
  expect(runtime.WindowSetSize).toHaveBeenLastCalledWith(1220, 804);
  expect(vi.getTimerCount()).toBe(0);
});

it("does not pin or leave relaxed constraints on a host ignoring size requests", async () => {
  const runtime = desktop();
  runtime.WindowSetSize.mockImplementation(() => {});
  expect(await enter()).toBeUndefined();
  expect(runtime.WindowSetMinSize).toHaveBeenLastCalledWith(480, 600);
  expect(runtime.WindowSetAlwaysOnTop).not.toHaveBeenCalled();
});

it("cancels during a native resize and ignores the abandoned attempt on the next collapse", async () => {
  const runtime = desktop();
  const controller = new AbortController();
  const pending = compactWindow(controller.signal);
  await vi.advanceTimersByTimeAsync(8);
  expect(runtime.WindowSetMinSize).toHaveBeenCalledWith(84, 344);
  controller.abort();
  expect(await pending).toBeUndefined();
  await vi.advanceTimersByTimeAsync(500);
  expect(runtime.WindowSetMinSize).toHaveBeenLastCalledWith(480, 600);
  expect(runtime.WindowSetAlwaysOnTop).not.toHaveBeenCalled();
  expect(vi.getTimerCount()).toBe(0);
  const restore = await enter();
  expect(restore).toBeTypeOf("function");
  expect(runtime.WindowSetAlwaysOnTop).toHaveBeenCalledExactlyOnceWith(true);
  restore!();
});

it("bounds a stalled read and never resizes when its late response arrives", async () => {
  const runtime = desktop();
  let finish!: (value: boolean) => void;
  runtime.WindowIsFullscreen.mockReturnValueOnce(new Promise((resolve) => { finish = resolve; }));
  const pending = compactWindow();
  await vi.advanceTimersByTimeAsync(2000);
  expect(await pending).toBeUndefined();
  finish(false);
  await vi.runAllTimersAsync();
  expect(runtime.WindowSetMinSize).not.toHaveBeenCalled();
  expect(vi.getTimerCount()).toBe(0);
});
