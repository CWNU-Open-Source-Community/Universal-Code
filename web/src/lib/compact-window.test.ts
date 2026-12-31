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
afterEach(() => {
  window.dispatchEvent(new Event("pagehide"));
  vi.useRealTimers();
  vi.unstubAllGlobals();
  delete window.runtime;
  delete window.go;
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

it("measures only after unmaximising and retries a size that was clamped by the previous minimum", async () => {
  const runtime = desktop();
  runtime.WindowIsMaximised.mockResolvedValueOnce(true).mockResolvedValueOnce(true);
  runtime.WindowSetSize.mockImplementationOnce(() => {});
  const controller = new AbortController();
  const pending = compactWindow(controller.signal);
  await vi.advanceTimersByTimeAsync(36);
  expect(runtime.WindowUnmaximise).toHaveBeenCalledOnce();
  expect(runtime.WindowGetSize).not.toHaveBeenCalled();
  await vi.advanceTimersByTimeAsync(160);
  const restore = await pending;
  expect(restore).toBeTypeOf("function");
  expect(runtime.WindowSetSize.mock.calls).toEqual([[84, 344], [84, 344]]);
  controller.abort();
  restore!();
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
