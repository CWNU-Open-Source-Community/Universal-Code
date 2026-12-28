import { Terminal } from "@xterm/xterm";
import { afterEach, vi } from "vitest";
import { terminalXtermTheme } from "./user-terminal-panel";

// Keep real animation frames in a fresh jsdom window, separate from the panel's fake timers.
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

it("keeps real xterm scrollback and selection when entering and leaving Sketchbook", async () => {
  vi.stubGlobal("matchMedia", () => ({ addListener() {}, removeListener() {} }));
  // xterm measures a 32-character span to convert line offsets to pixels. jsdom has no layout.
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(256);
  vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(16);
  const terminal = new Terminal({ cols: 40, rows: 5, theme: terminalXtermTheme("dark") });
  const host = document.createElement("div");
  document.body.appendChild(host);
  try {
    terminal.open(host);
    const output = Array.from({ length: 30 }, (_, i) => `line ${i}`).join("\r\n");
    await new Promise<void>((resolve) => terminal.write(output, resolve));
    terminal.scrollToLine(8);
    terminal.select(0, 9, 6);
    expect(terminal.buffer.active.viewportY).toBe(8);
    expect(terminal.getSelection()).toBe("line 9");
    for (const theme of ["sketchbook", "light"] as const) {
      terminal.options.theme = terminalXtermTheme(theme);
      await new Promise(requestAnimationFrame);
      expect(terminal.buffer.active.viewportY).toBe(8);
      expect(terminal.getSelection()).toBe("line 9");
    }
  } finally {
    terminal.dispose();
    host.remove();
  }
});
