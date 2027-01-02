import { expect, test, type Locator, type Page } from "@playwright/test";
import type { components } from "../src/api/schema.js";
import { backgroundAlpha, controlPaint, themeColor } from "./theme-colors.js";

type Thread = components["schemas"]["ThreadView"];

// Open a real idle thread on the disposable journey server. Only the list needs
// a synthetic approval so it can show an alert without starting a turn.
async function seedSidebar(page: Page, controlToken: string) {
  const api = process.env.WORKBENCH_JOURNEY_URL + "/api/v1";
  const headers = { Authorization: `Bearer ${controlToken}` };
  const created = await page.request.post(api + "/threads", {
    headers: { ...headers, "Idempotency-Key": "theme-colors-idle-thread" },
    data: { version: "thread_creation.v1", goal: "空闲示例" },
  });
  expect(created.status()).toBe(202);
  const idle: Thread = (await created.json()).data.thread;
  const waiting: Thread = { ...idle, id: "waiting", title: "待审批示例", project_workspace_id: "sample",
    last_run_id: "run-waiting", execution_state: "waiting_approval", composer_state: "waiting_approval" };
  await page.route(url => url.pathname === "/api/v1/threads", async route => {
    if (route.request().method() !== "GET") return route.continue();
    const query = new URL(route.request().url()).searchParams;
    const state = query.get("execution_state");
    const response = await route.fetch();
    const list = await response.json();
    const data = list.data.filter((thread: Thread) => thread.id === idle.id);
    if (!query.has("pinned") && (!state || state === waiting.execution_state)) data.push(waiting);
    await route.fulfill({ response, json: { ...list, data } });
  });
}

const selection = (group: Locator) => group.locator(":scope > .uc-selection");

// Text and keyboard focus belong to the button. Its shared selection frame
// paints the fill and edge behind it. Sample the composited pixels for contrast.
async function selectedPaint(group: Locator, name: string) {
  const active = group.getByRole("button", { pressed: true });
  await expect(active).toHaveAccessibleName(name);
  const frame = selection(group);
  await expect(frame).toBeVisible();
  const paint = await controlPaint(active);
  const target = await active.boundingBox();
  expect(target).not.toBeNull();
  expect(await frame.boundingBox()).toEqual(target);
  const surface = await frame.evaluate(el => {
    const { backgroundColor, borderTop, boxShadow } = getComputedStyle(el);
    return { backgroundColor, borderTop, boxShadow };
  });
  return { ...paint, ...surface };
}

async function brightWallpaper(page: Page) {
  const png = await page.evaluate(() => {
    const canvas = document.createElement("canvas");
    canvas.width = canvas.height = 8;
    const ctx = canvas.getContext("2d")!;
    ctx.fillStyle = "white";
    ctx.fillRect(0, 0, 8, 8);
    return canvas.toDataURL().split(",")[1];
  });
  const chooser = page.waitForEvent("filechooser");
  await page.getByRole("button", { name: "选择图片…" }).click();
  await (await chooser).setFiles({ name: "white.png", mimeType: "image/png", buffer: Buffer.from(png, "base64") });
  const opacity = page.getByRole("slider", { name: "图片不透明度" });
  await opacity.press("End");
  await expect(opacity).toHaveValue("100");
  await expect(page.locator("html")).toHaveAttribute("data-mist-image", "");
}

test("theme changes keep actions, status counts and filters legible on a bright wallpaper", async ({ page }, info) => {
  const button = (name: string) => page.getByRole("button", { name, exact: true });
  const color = (locator: Locator) => locator.evaluate(el => getComputedStyle(el).color);
  const metadata = JSON.parse(process.env.WORKBENCH_JOURNEY_METADATA!);
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
  await seedSidebar(page, metadata.control_token);
  await page.goto(process.env.WORKBENCH_JOURNEY_URL + "/#/new");
  await page.getByLabel(/查看令牌|Read access token/u).fill(metadata.read_token);
  await page.getByLabel(/操作令牌|Control access token/u).fill(metadata.control_token);
  await button("连接").click();

  const accents = new Set<string>();
  for (const [theme, name] of Object.entries({ glass: "雾透", light: "浅色", dark: "深色", sketchbook: "速写本" })) {
    await test.step(name, async () => {
      await button("设置").click();
      await button("外观").click();
      await button(name).click();
      const root = page.locator("html");
      await expect(root).toHaveAttribute("data-universal-code-theme", theme);
      if (theme === "glass") await brightWallpaper(page);
      else await expect(root).not.toHaveAttribute("data-mist-image");
      await button("常规").click();
      const language = await selectedPaint(page.getByRole("group", { name: "界面语言", exact: true }), "中文");
      await button("返回应用").click();
      if (theme === "glass") await button("项目与对话").click();
      await page.mouse.move(0, 0);

      const shell = page.locator(".v2-shell");
      const accent = await themeColor(shell, "--v2-accent");
      const muted = await themeColor(shell, "--v2-muted");
      accents.add(accent);
      const project = await controlPaint(button("接入项目"));
      const chat = await controlPaint(button("新对话"));
      const models = await controlPaint(button("接入模型"));
      expect.soft(project.color).toBe(accent);
      expect.soft(await color(button("接入项目").locator("span"))).toBe(project.color);
      expect.soft(chat.color).toBe(theme === "sketchbook" ? await themeColor(shell, "--universal-code-primary-fg") : accent);
      expect.soft(await color(button("新对话").locator("svg"))).toBe(chat.color);
      const filters = page.getByRole("group", { name: "按执行状态筛选", exact: true });
      const selected = await selectedPaint(filters, "全部");
      const idle = await controlPaint(button("运行中"));
      const badge = page.locator(".v2-project-live-badge");
      await expect(badge).toHaveText("1");
      const alert = await controlPaint(badge);
      const attention = theme === "sketchbook" ? "--universal-code-sketch-ink" : "--universal-code-task-attention";
      expect.soft(alert.color).toBe(await themeColor(shell, attention));
      const paints = { chat, project, models, selected, idle, language, alert };
      await info.attach(theme + "-paint", { body: JSON.stringify(paints), contentType: "application/json" });
      for (const [control, paint] of Object.entries(paints)) {
        expect.soft(paint.contrast, name + " " + control).toBeGreaterThanOrEqual(4.5);
      }
      await page.screenshot({ path: info.outputPath(theme + ".png"), animations: "disabled" });
      if (theme === "light" || theme === "dark") {
        const [r, g, b] = project.rgb;
        expect.soft([g, b]).toEqual([r, r]);
        if (theme === "dark") expect.soft(r).toBeGreaterThanOrEqual(240);
        else {
          expect.soft(r).toBeLessThanOrEqual(64);
          expect.soft(project.backgroundColor).toBe(await themeColor(shell, "white"));
        }
        const edge = await themeColor(shell, "--v2-selection-edge");
        expect.soft(edge).not.toBe(await themeColor(shell, "transparent"));
        expect.soft(chat.backgroundColor).toBe(project.backgroundColor);
        for (const action of [chat, project]) {
          expect.soft(action.boxShadow).toContain(`${edge} 0px 0px 0px 1px inset`);
        }
        expect.soft(selected.borderTop).toBe(`1px solid ${edge}`);
        expect.soft(language.borderTop).toBe(selected.borderTop);

        const thread = button("空闲示例");
        await thread.click();
        await page.mouse.move(0, 0);
        await expect(thread).toHaveAttribute("aria-current", "page");
        const row = page.locator(".v2-thread-row-shell.is-selected");
        await expect(row.locator(".v2-thread-title")).toHaveCSS("color", project.color);
        await expect(row).toHaveCSS("background-color", project.backgroundColor);
        await expect(row).toHaveCSS("box-shadow", project.boxShadow);
        await row.screenshot({ path: info.outputPath(theme + "-thread.png"), animations: "disabled" });
        await button("新对话").click();
      }
      if (theme === "glass") {
        for (const surface of [filters, selection(filters)]) {
          const alpha = await backgroundAlpha(surface);
          expect.soft(alpha).toBeGreaterThan(0);
          expect.soft(alpha).toBeLessThan(1);
        }
      }
      if (theme === "sketchbook") {
        expect.soft(await selection(filters).evaluate(el => getComputedStyle(el, "::after").content)).not.toBe("none");
      } else {
        expect.soft(selected.backgroundColor).not.toBe(idle.backgroundColor);
        expect.soft(selected.backgroundColor).toBe(language.backgroundColor);
        expect.soft(selected.color).toBe(language.color);
      }
      await button("全部").press("Tab");
      await expect(button("运行中")).toBeFocused();
      await expect(button("运行中")).toHaveCSS("outline-color", await themeColor(shell, "--universal-code-focus"));
      await expect(button("运行中")).not.toHaveCSS("outline-style", "none");
      await page.keyboard.press("Enter");
      await expect(button("运行中")).toHaveAttribute("aria-pressed", "true");
      const running = await selectedPaint(filters, "运行中");
      expect(running.backgroundColor).toBe(selected.backgroundColor);
      expect(running.borderTop).toBe(selected.borderTop);
      expect(running.contrast).toBeGreaterThanOrEqual(4.5);
      await button("全部").click();

      await page.getByLabel("项目选项").click();
      await button("按优先级分组").click();
      const count = page.getByRole("region", { name: "空闲" }).locator(".v2-priority-count");
      await expect(count).toHaveText("1");
      expect.soft(await color(count)).toBe(muted);
      await page.getByLabel("分组选项").click();
      await button("按项目分组").click();

      // Chromium draws a ButtonFace backplate directly under the label in forced colors.
      // HighlightText on that backplate can make the entire selected label disappear.
      await page.emulateMedia({ forcedColors: "active", contrast: "more" });
      await expect(selection(filters)).toBeHidden();
      await expect(button("全部")).toHaveCSS("color", await themeColor(shell, "ButtonText"));
      await expect(button("全部")).toHaveCSS("border-top-color", await themeColor(shell, "Highlight"));
      await page.emulateMedia({ forcedColors: "none", contrast: "no-preference" });
    });
  }
  expect(accents.size).toBe(4);

  await test.step("Transparent Mist over a white desktop without an image", async () => {
    const root = page.locator("html");
    await button("设置").click();
    await button("外观").click();
    await button("雾透").click();
    await button("移除图片").click();
    await button("透明").click();
    await expect(root).not.toHaveAttribute("data-mist-image");
    await expect(root).toHaveAttribute("data-universal-code-glass-mode", "transparent");
    await expect(page.getByRole("slider", { name: "玻璃", exact: true })).toHaveValue("20");
    await root.evaluate(el => (el as HTMLElement).style.background = "white");
    await expect(root).toHaveCSS("background-color", "rgb(255, 255, 255)");
    await button("常规").click();
    await page.mouse.move(0, 0);
    const group = await controlPaint(page.getByRole("heading", { name: "应用", exact: true }));
    const detail = await controlPaint(page.getByText(/^Shift \+ Enter 换行/u));
    await page.screenshot({ path: info.outputPath("white-settings.png") });
    await button("返回应用").click();
    await button("历史记录").click();
    await page.mouse.move(0, 0);
    const title = await controlPaint(page.getByRole("heading", { name: "历史记录" }));
    const history = await controlPaint(button("运行记录"));
    await page.screenshot({ path: info.outputPath("white-history.png") });
    const paints = { group, detail, title, history };
    await info.attach("white-desktop", { body: JSON.stringify(paints), contentType: "application/json" });
    for (const [control, paint] of Object.entries(paints)) {
      expect.soft(paint.contrast, "White desktop " + control).toBeGreaterThanOrEqual(4.5);
    }
  });
});
