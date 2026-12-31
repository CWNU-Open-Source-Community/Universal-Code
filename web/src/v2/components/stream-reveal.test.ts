import type { Root } from "hast";
import { expect, it, vi } from "vitest";

it("keeps mixed nodes intact and reveals new nodes without Intl.Segmenter", async () => {
  vi.resetModules();
  vi.stubGlobal("Intl", {});
  try {
    const { rehypeStreamReveal } = await import("./stream-reveal");
    const mixed = "👩‍💻新增";
    const source = mixed + "\n\n新段落";
    const point = (offset: number) => ({ line: 1, column: offset + 1, offset });
    const text = (value: string, from: number) => ({
      type: "text" as const, value,
      position: { start: point(from), end: point(from + value.length) },
    });
    const first = text(mixed, 0);
    const tree: Root = { type: "root", children: [first, text("新段落", mixed.length + 2)] };
    rehypeStreamReveal({ start: "👩".length })(tree, { value: source });
    expect(tree.children).toMatchObject([
      { type: "text", value: mixed },
      { type: "element", tagName: "span", children: [{ type: "text", value: "新段落" }] },
    ]);
  } finally {
    vi.unstubAllGlobals();
    vi.resetModules();
  }
});
