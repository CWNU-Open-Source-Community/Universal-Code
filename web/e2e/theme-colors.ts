import type { Locator } from "@playwright/test";

// Resolve CSS variables and system colors without the probe itself being recolored.
export function themeColor(surface: Locator, token: string) {
  return surface.evaluate((el, token) => {
    const probe = el.appendChild(document.createElement("span"));
    probe.hidden = true;
    probe.style.forcedColorAdjust = "none";
    probe.style.backgroundColor = token.startsWith("--") ? `var(${token})` : token;
    const color = getComputedStyle(probe).backgroundColor;
    probe.remove();
    return color;
  }, token);
}

export function backgroundAlpha(surface: Locator) {
  return surface.evaluate(el => {
    const ctx = document.createElement("canvas").getContext("2d")!;
    ctx.fillStyle = getComputedStyle(el).backgroundColor;
    ctx.fillRect(0, 0, 1, 1);
    return ctx.getImageData(0, 0, 1, 1).data[3] / 255;
  });
}

// Sample painted padding, away from glyphs and borders. The transcript has
// block padding but its trailing edge can belong to a right-aligned bubble.
export async function controlPaint(control: Locator, sample: "inline" | "block" = "inline") {
  const png = await control.screenshot({ scale: "css", animations: "disabled" });
  return control.evaluate(async (el, { base64, sample }) => {
    const bytes = Uint8Array.from(atob(base64), c => c.charCodeAt(0));
    const image = await createImageBitmap(new Blob([bytes], { type: "image/png" }));
    const ctx = document.createElement("canvas").getContext("2d", { willReadFrequently: true })!;
    const style = getComputedStyle(el);
    const padding = parseFloat(style.paddingInlineStart);
    const x = sample === "block" ? Math.floor(image.width / 2) : padding ? Math.floor(padding / 2) : image.width - 1;
    const y = sample === "block" ? Math.floor(parseFloat(style.paddingBlockStart) / 2) : Math.floor(image.height / 2);
    ctx.drawImage(image, x, y, 1, 1, 0, 0, 1, 1);
    image.close();
    const pixel = () => ctx.getImageData(0, 0, 1, 1).data;
    const luminance = () => {
      const [r, g, b] = Array.from(pixel(), value => value / 255)
        .map(c => c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);
      return 0.2126 * r + 0.7152 * g + 0.0722 * b;
    };
    const { color, backgroundColor, boxShadow, borderTop } = getComputedStyle(el);
    const base = luminance();
    ctx.fillStyle = color;
    ctx.fillRect(0, 0, 1, 1);
    const ink = luminance();
    return { color, backgroundColor, boxShadow, borderTop, rgb: Array.from(pixel().slice(0, 3)),
      contrast: (Math.max(base, ink) + 0.05) / (Math.min(base, ink) + 0.05) };
  }, { base64: png.toString("base64"), sample });
}
