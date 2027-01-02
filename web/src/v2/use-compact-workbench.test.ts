import { act, renderHook } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { useCompactWorkbench } from "./use-compact-workbench";

function desktop() {
  window.go = { desktop: { DesktopBridge: {
    Bootstrap: vi.fn(), InstallSkillPackage: vi.fn(), SelectSkillPackage: vi.fn(), PreviewSkillPackage: vi.fn(),
  } } };
  const send = vi.fn();
  window.runtime = { EventsEmit: send };
  return send;
}

afterEach(() => {
  delete window.runtime;
  delete window.go;
  vi.restoreAllMocks();
});

it("supersedes a previous page's folded state and orders rapid fold and restore requests", () => {
  const send = desktop();
  vi.spyOn(Date, "now").mockReturnValue(1_800_000_000_000);
  const { result, unmount } = renderHook(() => useCompactWorkbench(true));
  expect(send).toHaveBeenCalledExactlyOnceWith("universal-code:window-compact", expect.any(String), false);
  for (let i = 0; i < 5; i++) {
    act(() => result.current.setFolded(true));
    act(() => { window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" })); });
    expect(result.current.compact).toBe(false);
  }
  unmount();
  expect(send).toHaveBeenCalledTimes(11);
  let last = 0;
  send.mock.calls.forEach(([event, id, enabled], index) => {
    expect(event).toBe("universal-code:window-compact");
    expect(Number(id)).toBeGreaterThan(last);
    expect(enabled).toBe(index % 2 === 1);
    last = Number(id);
  });
});

it("ignores a late notification for the current route but restores on the next navigation", () => {
  const send = desktop();
  const before = window.location.href;
  const state = window.history.state;
  const hook = renderHook(() => useCompactWorkbench(true));
  try {
    window.history.replaceState(state, "", "#/new");
    const folded = window.location.href;
    act(() => hook.result.current.setFolded(true));
    act(() => { window.dispatchEvent(new HashChangeEvent("hashchange", { oldURL: before, newURL: folded })); });
    expect(hook.result.current.compact).toBe(true);
    expect(send.mock.calls.map((call) => call[2])).toEqual([false, true]);
    window.history.replaceState(state, "", "#/history");
    act(() => { window.dispatchEvent(new HashChangeEvent("hashchange", { oldURL: folded, newURL: window.location.href })); });
    expect(hook.result.current.compact).toBe(false);
    expect(send.mock.calls.map((call) => call[2])).toEqual([false, true, false]);
  } finally {
    hook.unmount();
    window.history.replaceState(state, "", before);
  }
});

it.each(["unmount", "pagehide", "theme"])("releases the native window on %s", (change) => {
  const send = desktop();
  const hook = renderHook((glass: boolean) => useCompactWorkbench(glass), { initialProps: true });
  act(() => hook.result.current.setFolded(true));
  act(() => { window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", isComposing: true })); });
  expect(hook.result.current.compact).toBe(true);
  if (change === "theme") hook.rerender(false);
  if (change === "pagehide") {
    act(() => { window.dispatchEvent(new Event(change)); });
    expect(send.mock.calls.at(-1)?.[2]).toBe(false);
    act(() => { window.dispatchEvent(new Event("pageshow")); });
  }
  if (change !== "unmount") expect(hook.result.current.compact).toBe(false);
  hook.unmount();
  expect(send.mock.calls.map((call) => call[2])).toEqual([false, true, false]);
});

it.each(["browser", "missing", "disconnected"])("folds in place with a %s runtime", (kind) => {
  const send = desktop();
  if (kind === "browser") delete window.go;
  if (kind === "missing") delete window.runtime;
  if (kind === "disconnected") send.mockImplementation(() => { throw new Error("disconnected"); });
  const { result, unmount } = renderHook(() => useCompactWorkbench(true));
  act(() => result.current.setFolded(true));
  expect(result.current.compact).toBe(true);
  unmount();
  if (kind !== "disconnected") expect(send).not.toHaveBeenCalled();
});

it("can restore a folded host after a WebView reload and a backwards clock correction", async () => {
  const send = desktop();
  const start = 1_800_000_000_000;
  const wall = vi.spyOn(Date, "now").mockReturnValue(start + 5000);
  const origin = vi.spyOn(performance, "timeOrigin", "get").mockReturnValue(start);
  const elapsed = vi.spyOn(performance, "now").mockReturnValue(5000);
  vi.resetModules();
  (await import("../lib/desktop-window")).setDesktopWindowCompact(true);
  // A new document starts its elapsed clock at zero. The Go host still
  // remembers the previous document's last request.
  wall.mockReturnValue(start - 3_600_000);
  origin.mockReturnValue(start + 5100);
  elapsed.mockReturnValue(0.25);
  vi.resetModules();
  (await import("../lib/desktop-window")).setDesktopWindowCompact(false);
  const [fold, restore] = send.mock.calls.map(([, id]) => BigInt(id));
  expect(restore).toBeGreaterThan(fold!);
});
