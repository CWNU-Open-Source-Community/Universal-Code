import { act, renderHook, waitFor } from "@testing-library/react";
import { setDesktopWindowMaterial, useDesktopWindowMaterial, type DesktopWindowMaterial } from "./desktop-window";

function mockDesktop() {
  let receive: (id: string, mode: DesktopWindowMaterial | "unavailable") => void;
  const remove = vi.fn();
  const send = vi.fn();
  window.runtime = {
    EventsEmit: send,
    EventsOn(name, callback) {
      expect(name).toBe("universal-code:window-material-applied");
      receive = callback;
      return remove;
    },
  };
  return { send, remove, reply: () => receive };
}

describe("desktop window material", () => {
  beforeEach(() => { vi.useFakeTimers(); });
  afterEach(() => {
    delete window.runtime;
    setDesktopWindowMaterial("default");
    vi.useRealTimers();
  });

  it("only supplies a preview canvas outside a desktop window", () => {
    setDesktopWindowMaterial("accent");
    const root = document.documentElement;
    expect(root.hasAttribute("data-mist-preview")).toBe(true);
    expect(root.dataset.windowMaterial).toBeUndefined();
    expect(vi.getTimerCount()).toBe(0);
    setDesktopWindowMaterial("default");
    expect(root.hasAttribute("data-mist-preview")).toBe(false);
    window.runtime = {};
    setDesktopWindowMaterial("accent");
    expect(root.hasAttribute("data-mist-preview")).toBe(false);
  });

  it("observes fallback, ignores late replies and restores the original Windows material", () => {
    const { send, remove, reply } = mockDesktop();
    const root = document.documentElement.dataset;
    setDesktopWindowMaterial("accent");
    const oldReply = reply();
    const first = send.mock.calls[0][1];
    expect(send).toHaveBeenCalledWith("universal-code:window-material", first, "accent");
    setDesktopWindowMaterial("accent");
    expect(send).toHaveBeenCalledTimes(1);
    setDesktopWindowMaterial("mica");
    const second = send.mock.calls[1][1];
    expect(Number(second)).toBeGreaterThan(Number(first));
    expect(remove).toHaveBeenCalledTimes(1);
    reply()(first, "accent");
    expect(root.windowMaterial).toBeUndefined();
    reply()(second, "acrylic");
    oldReply(first, "accent");
    expect(root.windowMaterial).toBe("acrylic");
    expect(remove).toHaveBeenCalledTimes(2);
    setDesktopWindowMaterial("transparent");
    reply()(send.mock.calls[2][1], "transparent");
    expect(root.windowMaterial).toBe("transparent");
    setDesktopWindowMaterial("default");
    expect(root.windowMaterial).toBeUndefined();
    reply()(send.mock.calls[3][1], "default");
    expect(root.windowMaterial).toBeUndefined();
    expect(vi.getTimerCount()).toBe(0);
  });

  it("retries only once on startup and cancels a material superseded by a theme switch", () => {
    const { send, remove } = mockDesktop();
    setDesktopWindowMaterial("mica-alt");
    setDesktopWindowMaterial("accent");
    vi.runAllTimers();
    expect(send.mock.calls.map(call => call[2])).toEqual(["mica-alt", "accent", "accent"]);
    expect(send.mock.calls[2][1]).toBe(send.mock.calls[1][1]);
    expect(remove).toHaveBeenCalledOnce(); // The current mode can still be acknowledged.
    expect(document.documentElement.dataset.windowMaterial).toBe("unavailable");
    expect(document.documentElement.hasAttribute("data-mist-preview")).toBe(false);
  });

  it("accepts a late native reply after a timeout, but never after switching away", () => {
    const { send, remove, reply } = mockDesktop();
    setDesktopWindowMaterial("mica");
    const first = send.mock.calls[0][1];
    vi.runAllTimers();
    expect(document.documentElement.dataset.windowMaterial).toBe("unavailable");
    reply()(first, "acrylic");
    expect(document.documentElement.dataset.windowMaterial).toBe("acrylic");
    expect(remove).toHaveBeenCalledOnce();
    setDesktopWindowMaterial("accent");
    const late = reply();
    vi.runAllTimers();
    setDesktopWindowMaterial("default");
    late(send.mock.calls[2][1], "accent");
    expect(document.documentElement.dataset.windowMaterial).toBeUndefined();
    expect(remove).toHaveBeenCalledTimes(2);
    vi.runAllTimers();
    expect(remove).toHaveBeenCalledTimes(3);
  });

  it("does not announce the previous material as a fallback during a switch", async () => {
    vi.useRealTimers();
    const { send, reply } = mockDesktop();
    setDesktopWindowMaterial("accent");
    reply()(send.mock.calls[0][1], "accent");
    const { result, rerender } = renderHook(useDesktopWindowMaterial);
    expect(result.current).toBe("accent");
    act(() => { setDesktopWindowMaterial("transparent"); });
    rerender();
    expect(result.current).toBeUndefined();
    expect(document.documentElement.dataset.windowMaterial).toBe("accent");
    act(() => { reply()(send.mock.calls[1][1], "transparent"); });
    await waitFor(() => expect(result.current).toBe("transparent"));
  });

  it("never leaves the window unpainted if the host rejects a request", () => {
    const { send, remove } = mockDesktop();
    send.mockImplementation(() => { throw new Error("host closed"); });
    setDesktopWindowMaterial("mica");
    expect(document.documentElement.dataset.windowMaterial).toBe("unavailable");
    expect(remove).toHaveBeenCalledOnce();
    expect(vi.getTimerCount()).toBe(0);
  });
});
