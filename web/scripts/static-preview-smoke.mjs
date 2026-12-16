// Called by TestStaticPreviewBrowser against the production HTTP headers.
import assert from "node:assert/strict";
import { chromium } from "@playwright/test";

const origin = process.argv[2];
assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+$/);
const browser = await chromium.launch({ executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE });
try {
  const page = await browser.newPage();
  page.setDefaultTimeout(5000);
  const escaped = [];
  const logs = [];
  page.on("console", message => logs.push(message.text().slice(0, 250)));
  page.on("response", request => {
    if (request.url().includes("/escape")) escaped.push(request.url());
  });
  page.on("popup", () => escaped.push("popup"));
  for (const format of ["html", "svg"]) {
    await page.goto(origin);
    await page.evaluate(({ format, origin }) => {
      const f = document.createElement("iframe");
      f.sandbox = "allow-scripts";
      window.events = [];
      addEventListener("message", ({ data, source, origin }) => {
        if (source === f.contentWindow && origin === "null") window.events.push(data.type);
      });
      const svg = '<svg viewBox="0 0 100 80" xmlns="http://www.w3.org/2000/svg"><circle r="8" cy="20"><animate attributeName="cx" values="0;80" dur="2s" repeatCount="indefinite"/></circle></svg>';
      const content = format === "svg" ? svg : `<!doctype html>${svg}
        <img src="${origin}/escape">
        <script>
          let safe = false;
          try { top.document.querySelector("#private").value = "tampered" } catch { safe = true }
          window.open("${origin}/escape");
          fetch("${origin}/escape").catch(() => { document.body.dataset.offline = String(safe) });
        </script>`;
      f.onload = () => f.contentWindow.postMessage({ type: "uc-static-preview", format, content }, "*");
      f.src = "/static-preview.html";
      document.body.appendChild(f);
    }, { format, origin });
    await page.waitForFunction(() => window.events.includes("uc-static-preview-ready")).catch(error => {
      throw new Error(`${error}: ${JSON.stringify(logs)}`);
    });
    const inner = page.mainFrame().childFrames()[0].childFrames()[0];
    assert.equal(await inner.evaluate(() => window.origin), "null");
    assert.equal(await page.locator("#private").inputValue(), "private");
    if (format === "html") await inner.locator("body[data-offline=true]").waitFor();
    const first = await inner.locator("circle").evaluate(node => node.cx.animVal.value);
    await inner.waitForFunction(value => document.querySelector("circle").cx.animVal.value !== value, first);
    await inner.evaluate(url => { location.href = url; }, origin + "/escape");
    await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
    assert.deepEqual(escaped, [], JSON.stringify(logs));
  }
  await page.goto(origin + "/snapshot");
  await page.frameLocator("iframe").locator("#snapshot-test").waitFor({ state: "attached" });
  assert.deepEqual(escaped, []);
  await page.goto(origin + "/phone");
  const button = page.frameLocator("iframe").getByRole("button", { name: "OK" });
  for (const viewport of [{ width: 1100, height: 900 }, { width: 740, height: 500 }]) {
    await page.setViewportSize(viewport);
    await page.waitForFunction(() => {
      const rect = document.querySelector("iframe")?.getBoundingClientRect();
      const scale = Math.min(1, innerWidth / 390, innerHeight / 844);
      return rect && Math.abs(rect.width - 390 * scale) < .01 && Math.abs(rect.height - 844 * scale) < .01 &&
        Math.abs(rect.x * 2 + rect.width - innerWidth) < .01 && Math.abs(rect.y * 2 + rect.height - innerHeight) < .01;
    });
    assert.deepEqual(await button.evaluate(b => [
      innerWidth, innerHeight, b.offsetWidth, window.origin,
    ]), [390, 844, 100, "null"]);
    await button.click();
    assert.equal(await button.getAttribute("id"), "clicked");
    await button.evaluate(b => b.removeAttribute("id"));
  }
  assert.deepEqual(escaped, []);
} finally {
  await browser.close();
}
