import { expect, test, type Locator, type Page, type TestInfo } from "@playwright/test";
import { readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import type { components } from "../src/api/schema.js";
import { backgroundAlpha, controlPaint, themeColor } from "./theme-colors.js";

type Metadata = { workspace: string; read_token: string; control_token: string };
const metadata = () => JSON.parse(process.env.WORKBENCH_JOURNEY_METADATA!) as Metadata;
const origin = () => process.env.WORKBENCH_JOURNEY_URL!;
type Timing = { operation: string; elapsed_ms: number; hang_budget_ms: number; settled: boolean };

async function measure(timings: Timing[], operation: string, action: () => Promise<void>) {
  const started = performance.now();
  let settled = false;
  try {
    await action();
    settled = true;
    // A generous regression bound catches hangs; this is not a responsiveness SLA.
    expect(performance.now() - started, `${operation} did not settle within the hang budget`).toBeLessThan(30_000);
  } finally {
    timings.push({ operation, elapsed_ms: Math.round(performance.now() - started), hang_budget_ms: 30_000, settled });
  }
}

async function record(timings: Timing[], info: TestInfo) {
  const path = info.outputPath("interaction-timings.json");
  await writeFile(path, JSON.stringify({ purpose: "Observed user-operation durations; budgets only detect hangs", timings }, null, 2));
  await info.attach("interaction-timings", { path, contentType: "application/json" });
}

async function connect(page: Page) {
  await page.goto(origin());
  await reconnect(page);
  const dock = page.getByRole("button", { name: "新建对话", exact: true });
  await dock.or(page.getByRole("button", { name: "新对话", exact: true })).first().click();
  await expect(page.getByRole("textbox", { name: "开始新对话" })).toBeVisible();
  // These command journeys use exact plain-text sentinels for their offline
  // provider. Exercise the supported source mode; rich editing has its own tests.
  await page.getByRole("button", { name: "切换为纯文本编辑" }).click();
}

async function reconnect(page: Page) {
  await page.getByLabel(/查看令牌|Read access token/u).fill(metadata().read_token);
  await page.getByLabel(/操作令牌|Control access token/u).fill(metadata().control_token);
  await page.getByRole("button", { name: "连接", exact: true }).click();
}

async function importProject(page: Page) {
  const trigger = page.getByRole("button", { name: "接入项目", exact: true });
  await trigger.focus();
  await page.keyboard.press("Enter");
  const dialog = page.getByRole("dialog", { name: "创建项目" });
  const input = dialog.getByRole("textbox", { name: "项目名称" });
  await expect(input).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(trigger).toBeFocused();
  await page.keyboard.press("Enter");
  await dialog.getByRole("button", { name: "添加文件夹", exact: true }).click();
  await dialog.getByRole("textbox", { name: "项目文件夹路径" }).fill(metadata().workspace);
  await dialog.getByRole("button", { name: "添加", exact: true }).click();
  await input.focus();
  await page.keyboard.press("Shift+Tab");
  await expect(dialog.getByRole("button", { name: "关闭项目窗口" })).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(dialog.getByRole("button", { name: "创建项目", exact: true })).toBeFocused();
  await dialog.getByRole("button", { name: "创建项目", exact: true }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole("combobox", { name: "选择工作区" })).not.toHaveValue("");
}

async function submitRead(page: Page) {
  await page.getByRole("textbox", { name: "开始新对话" }).fill(
    "JOURNEY_READ: Read README.md using the file tool and report the exact journey proof.");
  await page.getByRole("button", { name: "发送消息", exact: true }).click();
  await expect(page.getByRole("textbox", { name: "继续对话" })).toBeVisible();
  await expect(page.getByText("Read README.md: JOURNEY_FILE_PROOF_2026", { exact: true })).toBeVisible();
}

async function askOfficeFormat(page: Page) {
  await connect(page);
  await importProject(page);
  const workbook = await readFile(new URL("../../internal/application/testdata/office-budget.xlsx", import.meta.url));
  await page.getByLabel("选择图片或文件", { exact: true }).setInputFiles({
    name: "部门预算.xlsx", mimeType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", buffer: workbook,
  });
  await expect(page.getByRole("button", { name: "下载文件 部门预算.xlsx" })).toBeEnabled();
  await page.getByRole("textbox", { name: "开始新对话" }).fill("请先确认交付格式，再转换部门预算并展示首页。");
  await page.getByRole("button", { name: "发送消息", exact: true }).click();
  const select = page.getByRole("group", { name: "交付格式？", exact: true });
  await expect(select).toBeVisible();
  await page.reload();
  await reconnect(page);
  await expect(select).toBeVisible();
  return select;
}

async function checkQuestionLayout(page: Page, select: Locator, info: TestInfo) {
  const dock = page.locator(".v2-composer-dock");
  const card = dock.locator("form").filter({ has: select });
  const composer = dock.locator(".v2-shared-composer .v2-composer-surface");
  const textElements = {
    message: page.locator(".v2-user-markdown").getByText("请先确认交付格式，再转换部门预算并展示首页。", { exact: true }),
    question: card.locator("legend").first(), choice: select.getByText("PDF", { exact: true }), answer: card.getByRole("textbox", { name: "你的回答" }),
    submit: card.getByRole("button", { name: "提交答复" }),
  };
  const samples = [];
  for (const size of ["desktop", "mobile"] as const) {
    if (size === "mobile") {
      await narrowConversation(page);
      await expect.poll(() => dock.evaluate((el) => Math.round(el.getBoundingClientRect().width))).toBe(390);
    }
    for (const theme of ["light", "dark"] as const) {
      await page.emulateMedia({ colorScheme: theme });
      await expect(page.locator("html")).toHaveAttribute("data-universal-code-theme", theme);
      await expect(card).toBeInViewport({ ratio: 1 });
      await expect(composer).toBeInViewport({ ratio: 1 });
      const questionBox = (await card.boundingBox())!, composerBox = (await composer.boundingBox())!;
      expect(questionBox.x).toBeCloseTo(composerBox.x, 0);
      expect(questionBox.width).toBeCloseTo(composerBox.width, 0);
      const gap = composerBox.y - (questionBox.y + questionBox.height);
      expect(gap).toBeGreaterThanOrEqual(-1);
      expect(gap).toBeLessThanOrEqual(16);
      const typography = Object.fromEntries(await Promise.all(Object.entries(textElements).map(async ([name, field]) =>
        [name, await field.evaluate((el) => {
          const { fontSize, lineHeight } = getComputedStyle(el);
          return { fontSize, lineHeight };
        })] as const)));
      for (const [name, style] of Object.entries(typography)) {
        expect.soft(style, `${name} typography at ${size}/${theme}`).toEqual(typography.message);
      }
      samples.push({ size, theme, viewport: page.viewportSize(), card: questionBox, composer: composerBox, gap, typography });
      await page.screenshot({ path: info.outputPath(`inquiry-${size}-${theme}.png`), animations: "disabled" });
    }
  }
  await writeFile(info.outputPath("inquiry-layout.json"), JSON.stringify(samples, null, 2));

  await page.setViewportSize({ width: 390, height: 500 });
  const history = page.locator(".v2-conversation-scroll");
  await expect.poll(() => history.evaluate((el) => el.scrollHeight - el.clientHeight)).toBeGreaterThan(32);
  await history.evaluate((el) => { el.scrollTop = 0; });
  const before = (await card.boundingBox())!;
  await history.hover({ position: { x: 24, y: 20 } });
  await page.mouse.wheel(0, 240);
  await expect.poll(() => history.evaluate((el) => el.scrollTop)).toBeGreaterThan(16);
  expect((await card.boundingBox())!.y).toBeCloseTo(before.y, 0);
  await page.setViewportSize({ width: 390, height: 844 });
}

test("structured questions keep an unfinished custom answer across reload in the original conversation", async ({ page }, info) => {
  const select = await askOfficeFormat(page);
  const conversation = page.url();
  await page.emulateMedia({ colorScheme: "light" });
  await expect(page.locator("html")).toHaveAttribute("data-universal-code-theme", "light");
  await select.getByRole("radio", { name: "PDF", exact: true }).check();
  await page.screenshot({ path: info.outputPath("inquiry-options.png"), animations: "disabled" });
  await select.getByRole("radio", { name: "自行填写", exact: true }).check();
  const answer = page.getByRole("textbox", { name: "你的回答", exact: true });
  await answer.fill("保留原文件，");
  await page.reload();
  await reconnect(page);
  await expect(page).toHaveURL(conversation);
  await expect(answer).toHaveValue("保留原文件，");
  const narrative = page.locator(".v2-narrative");
  await expect(narrative.getByText("请选择交付格式。", { exact: true })).toBeVisible();
  await expect(narrative).not.toContainText("ask_user");
  await expect(page.getByText("发送消息即可继续，也可以仅解除暂停。", { exact: true })).toBeHidden();
  await page.getByRole("button", { name: "解除暂停", exact: true }).click({ trial: true });
  await checkQuestionLayout(page, select, info);
  await answer.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("ask-user-resumed-draft.png"), animations: "disabled" });
  await answer.press("End");
  await page.keyboard.insertText("无需转换或预览。");
  await answer.press("Enter");
  const reply = page.getByText("已保留原工作簿。", { exact: true });
  await expect(reply).toBeVisible();
  await expect(select).toHaveCount(0);
  await page.reload();
  await reconnect(page);
  await expect(page).toHaveURL(conversation);
  await expect(reply).toBeVisible();
  await expect(page.getByText("交付格式？ 保留原文件，无需转换或预览。", { exact: true })).toBeVisible();
  await expect(select).toHaveCount(0);
});

test("Office deliveries persist in the original conversation", async ({ page }, info) => {
  test.skip(process.env.UNIVERSAL_CODE_TEST_OFFICE !== "1", "Requires the optional Office engine.");
  test.setTimeout(120_000);
  const select = await askOfficeFormat(page);
  const conversation = page.url();
  await select.getByRole("radio", { name: "PDF", exact: true }).check();
  await select.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("ask-user.png") });
  await page.getByRole("button", { name: "提交答复", exact: true }).click();
  const pdf = page.getByRole("button", { name: "下载文件 部门预算.pdf", exact: true });
  const preview = page.getByRole("button", { name: "预览图片 部门预算-p1.png", exact: true });
  await expect(pdf).toBeEnabled({ timeout: 60_000 });
  await expect(preview).toBeEnabled({ timeout: 60_000 });
  await page.reload();
  await reconnect(page);
  await expect(page).toHaveURL(conversation);
  await expect(page.getByText("交付格式？ PDF", { exact: true })).toBeVisible();
  await expect(select).toHaveCount(0);
  await preview.scrollIntoViewIfNeeded();
  await expect(pdf).toBeVisible();
  await preview.locator("img").evaluate((image: HTMLImageElement) => image.decode());
  await page.screenshot({ path: info.outputPath("office-delivery.png") });
  const [download] = await Promise.all([page.waitForEvent("download"), pdf.click()]);
  expect(download.suggestedFilename()).toBe("部门预算.pdf");
  const downloaded = info.outputPath(download.suggestedFilename());
  await download.saveAs(downloaded);
  expect((await readFile(downloaded)).subarray(0, 5).toString()).toBe("%PDF-");
  await preview.click();
  const viewer = page.getByRole("dialog", { name: "图片预览 部门预算-p1.png" });
  await expect(viewer).toBeVisible();
  await expect.poll(() => viewer.locator("img").evaluate((image: HTMLImageElement) => image.naturalWidth)).toBeGreaterThan(1);
  await page.screenshot({ path: info.outputPath("office-page.png") });
});

async function withinViewport(locator: Locator, page: Page) {
  const bounds = await locator.boundingBox();
  expect(bounds).not.toBeNull();
  const viewport = page.viewportSize()!;
  expect(bounds!.x).toBeGreaterThanOrEqual(-1);
  expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(viewport.width + 1);
}

test("present opens the delivered file from its recorded Run", async ({ page }, info) => {
  await connect(page);
  await importProject(page);
  const title = "发布核对清单.md";
  const changes = "变更记录.csv";
  const line = "发布前请复核默认权限和迁移结果。";
  await writeFile(join(metadata().workspace, title), `# 发布核对清单\n\n${line}\n`);
  await writeFile(join(metadata().workspace, changes), "模块,变更\n工作台,支持交付已有文件\n");
  await page.getByRole("textbox", { name: "开始新对话" }).fill("请交付发布核对清单和变更记录，供发布评审使用。");
  await page.getByRole("button", { name: "发送消息", exact: true }).click();
  const files = page.getByRole("list", { name: "交付文件", exact: true });
  await expect(files.getByRole("listitem")).toHaveCount(2);
  const link = files.getByRole("link", { name: title, exact: true });
  await expect(link).toBeVisible();
  await expect(files.getByRole("link", { name: changes, exact: true })).toBeVisible();
  await expect(page.getByText("发布核对清单和变更记录已交付。", { exact: true })).toBeVisible();
  const threadID = decodeURIComponent(new URL(page.url()).hash.split("/")[2]);
  const journal = await page.request.get(`${origin()}/api/v1/threads/${encodeURIComponent(threadID)}/transcript?limit=100`, {
    headers: { Authorization: `Bearer ${metadata().read_token}` },
  });
  expect(journal.ok()).toBe(true);
  const { data } = await journal.json() as { data: components["schemas"]["ThreadTranscriptItemView"][] };
  const receipt = data.find((item) => item.tool_name === "present" && item.presented_files?.includes(title));
  expect(receipt?.presented_files).toEqual([title, changes]);
  await files.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("present-files.png") });
  await link.click();
  const explorer = page.getByRole("region", { name: "工作区文件", exact: true });
  await expect(explorer.locator(".explorer-file")).toContainText(line);
  const identity = explorer.locator("details").filter({ has: page.getByText("执行信息", { exact: true }) });
  await identity.locator("summary").click();
  await expect(identity.locator("code")).toHaveText(receipt!.run_id);
  await expect(identity.getByRole("button", { name: "复制完整 ID" })).toBeInViewport({ ratio: 1 });
  await page.screenshot({ path: info.outputPath("present-source-run.png"), animations: "disabled" });
});

test("chat schedule is visible in Automations pending confirmation", async ({ page }, info) => {
  await connect(page);
  await importProject(page);
  await page.getByRole("textbox", { name: "开始新对话" }).fill("请从明天上午九点起，每天汇总未完成的发布待办，连续三天。");
  await page.getByRole("button", { name: "发送消息", exact: true }).click();
  await expect(page.getByText("已准备连续三天的发布待办汇总。请在自动化中确认首次执行时间。", { exact: true })).toBeVisible();
  const href = new URL(page.url()).hash;
  const threadID = decodeURIComponent(href.split("/")[2]);
  const response = await page.request.get(`${origin()}/api/v1/scheduled-jobs?limit=100`, {
    headers: { Authorization: `Bearer ${metadata().read_token}` },
  });
  expect(response.ok()).toBe(true);
  const { data } = await response.json() as { data: components["schemas"]["ScheduledJobListView"] };
  const schedule = data.items.find((job) => job.spec.execution_target?.thread_id === threadID);
  const prompt = "汇总尚未完成的发布待办，列出负责人和当前阻塞。";
  expect(schedule?.spec.execution_target?.prompt).toBe(prompt);
  expect(schedule?.status).toBe("paused");
  expect(schedule?.execution_consent_version ?? 0).toBe(0);
  expect(schedule?.rounds_completed).toBe(0);
  expect(schedule?.spec.max_rounds).toBe(3);
  await page.getByRole("button", { name: "自动化", exact: true }).click();
  await page.locator(".scheduled-task-list button").filter({ hasText: schedule!.id }).click();
  const detail = page.locator(".scheduled-task-detail");
  await expect(detail).toContainText(prompt);
  await expect(detail.getByText(/^1\s*天$/u)).toBeVisible();
  const confirm = detail.getByRole("button", { name: "确认定时执行", exact: true });
  await expect(confirm).toBeEnabled();
  await page.setViewportSize({ width: 1280, height: 620 });
  const source = detail.getByRole("link", { name: "打开执行任务", exact: true });
  await source.scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("schedule-pending-confirmation.png") });
  await source.click();
  await expect(page).toHaveURL(new RegExp(`${href}$`, "u"));
});

async function narrowConversation(page: Page) {
  // Wait for the reconnected workbench to mount before changing its viewport.
  await expect(page.getByRole("textbox", { name: "继续对话" })).toBeVisible();
  await page.setViewportSize({ width: 390, height: 844 });
  const toggle = page.getByRole("button", { name: /^(?:显示|隐藏)侧栏$/u });
  await expect(toggle).toBeVisible();
  // Resizing closes the sidebar automatically; clicking during that change can reopen it.
  await expect(toggle).toHaveAttribute("aria-pressed", "false");
  await expect(page.getByRole("navigation", { name: "对话导航", exact: true })).toBeHidden();
}

async function expectWelcomeSpacing(page: Page) {
  const welcome = (await page.getByRole("heading", { name: "接下来要做什么？" }).boundingBox())!;
  const composer = (await page.getByRole("form", { name: "消息编辑器" }).boundingBox())!;
  expect(composer.y).toBeGreaterThan(welcome.y + welcome.height);
  expect(composer.y - welcome.y - welcome.height).toBeLessThan(48);
}

test("Sketchbook is opt-in, persists and keeps project import usable on a narrow canvas", async ({ page }) => {
  const button = (name: string) => page.getByRole("button", { name, exact: true });
  const art = new Set<string>();
  page.on("request", (request) => {
    const asset = /\/sketchbook-([a-z]+)[^/]*\.(?:webp|svg)$/u.exec(request.url());
    if (asset?.[1]) art.add(asset[1]);
  });
  await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
  await connect(page);
  await button("设置").click();
  await button("外观").click();
  await expect(button("速写本")).toHaveAttribute("aria-pressed", "false");
  await expect(page.locator("html")).toHaveAttribute("data-universal-code-theme", "dark");
  expect(art.size).toBe(0);
  await button("速写本").click();
  await expect(button("速写本")).toHaveAttribute("aria-pressed", "true");
  await button("返回应用").click();
  await expect.poll(() => [...art].sort()).toEqual(["frame", "loupe"]);
  await page.reload();
  await expect(page.locator("html")).toHaveAttribute("data-universal-code-theme", "sketchbook");
  await reconnect(page);
  await button("新对话").click();
  await page.mouse.move(0, 0);
  await expect(button("新对话")).toHaveCSS("color", "rgb(255, 255, 255)");
  await expect(button("新对话")).toHaveCSS("background-color", "rgb(35, 35, 35)");
  await expect(page.locator(".v2-composer-surface")).toHaveCSS("background-color", "rgb(255, 255, 255)");
  const draft = page.getByRole("textbox", { name: "开始新对话" });
  await draft.fill("保留这段草稿");
  const project = button("接入项目");
  for (const [width, height] of [[1280, 720], [840, 320], [390, 684], [320, 400]]) {
    await page.setViewportSize({ width, height });
    if (width >= 840) {
      await expect(page.locator(".v2-project-section-heading")).toBeInViewport({ ratio: 1 });
      await expect(button("设置")).toBeInViewport({ ratio: 1 });
    }
    await expect(project).toBeInViewport({ ratio: 1 });
    await expect.poll(() => page.locator(".v2-new-conversation").evaluate((el) =>
      el.scrollWidth <= el.clientWidth && el.scrollHeight <= el.clientHeight)).toBe(true);
    await expectWelcomeSpacing(page);
  }
  await project.press("Enter");
  await expect(page.getByRole("textbox", { name: "项目名称" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(project).toBeFocused();
  await expect(draft).toHaveValue("保留这段草稿");
  await page.setViewportSize({ width: 1280, height: 720 });
  await button("设置").click();
  await button("外观").click();
  await button("系统").click();
  await expect(page.locator("html")).toHaveAttribute("data-universal-code-theme", "dark");
  await button("返回应用").click();
  await expect(page.locator(".v2-new-conversation-body .v2-new-tools")).toBeVisible();
  await expect(draft).toHaveValue("保留这段草稿");
});

test("Mist docks the toolbar on either side and keeps the draft while folded", async ({ page }, info) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.addInitScript(() => localStorage.setItem("universal-code.theme", "glass"));
  await connect(page);
  const button = (name: string) => page.getByRole("button", { name, exact: true });
  const rail = page.getByRole("navigation", { name: "悬浮工具栏" });
  const draft = page.getByRole("textbox", { name: "开始新对话" });
  const search = page.getByRole("searchbox", { name: "搜索对话" });
  const sidebar = button("项目与对话");
  await expect(sidebar).toHaveAttribute("aria-expanded", "false");
  await draft.fill("保留未发送的任务");
  const url = page.url();
  const start = (await button("浏览历史记录").boundingBox())!;
  await page.mouse.move(start.x + 10, start.y + 10);
  await page.mouse.down();
  await page.mouse.move(1240, 350, { steps: 6 });
  await page.mouse.up();
  await expect(rail).toBeInViewport({ ratio: 1 });
  await expect.poll(async () => (await rail.boundingBox())!.x).toBeGreaterThan(1100);
  await expect(page).toHaveURL(url);
  await expect(draft).toHaveValue("保留未发送的任务");
  await button("收起到悬浮栏").click();
  await expect(page.locator(".v2-shell-body")).toHaveAttribute("inert", "");
  await page.setViewportSize({ width: 84, height: 344 });
  await expect(rail).toBeInViewport({ ratio: 1 });
  await expect(button("展开工作台")).toBeInViewport({ ratio: 1 });
  await expect(button("移动悬浮栏")).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("mist-floating.png"), animations: "disabled" });
  await page.keyboard.press("Escape");
  await page.setViewportSize({ width: 1280, height: 900 });
  await expect(draft).toHaveValue("保留未发送的任务");
  await button("收起到悬浮栏").click();
  await button("搜索全部对话").click();
  await expect(search).toBeFocused();
  await sidebar.click();
  await expect(search).toBeHidden();
  await expect(sidebar).toHaveAttribute("aria-expanded", "true");
  await expect(draft).toHaveValue("保留未发送的任务");
  await page.reload();
  await reconnect(page);
  await expect.poll(async () => (await rail.boundingBox())?.x).toBeGreaterThan(1100);
  await button("移动悬浮栏").press("Home");
  await expect.poll(async () => (await rail.boundingBox())!.x).toBeLessThan(30);
  await page.setViewportSize({ width: 720, height: 900 });
  await expect(rail).toHaveCount(0);
  await expect(button("显示侧栏")).toBeVisible();
  await page.setViewportSize({ width: 721, height: 900 });
  await expect(rail).toBeInViewport({ ratio: 1 });
  await sidebar.click();
  await sidebar.click();
  await button("背景与外观").click();
  await button("浅色").click();
  await expect(button("常规")).toBeVisible();
  await button("雾透").click();
  await button("返回应用").click();
  await expect(sidebar).toHaveAttribute("aria-expanded", "false");
});

test("Mist keeps conversation search and settings reachable in short windows", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.addInitScript(() => localStorage.setItem("universal-code.theme", "glass"));
  await connect(page);
  await importProject(page);
  await submitRead(page);
  const button = (name: string) => page.getByRole("button", { name, exact: true });
  await button("工作台设置").click();
  await button("English").click();
  await button("Back to app").click();
  await page.setViewportSize({ width: 768, height: 432 });
  await button("Search all chats").click();
  const search = page.getByRole("searchbox", { name: "Search conversations" });
  await search.fill("JOURNEY_FILE_PROOF_2026");
  const result = page.locator(".v2-message-search-result").first();
  await expect(result).toBeInViewport({ ratio: 0.5 });
  await result.click({ trial: true });

  await page.setViewportSize({ width: 720, height: 450 });
  await button("Show sidebar").click();
  await expect(search).toHaveValue("JOURNEY_FILE_PROOF_2026");
  await expect(result).toBeInViewport({ ratio: 0.5 });
  // Use a real wheel gesture. Focusing the clipped footer can otherwise
  // scroll the whole shell and push the titlebar out of the window.
  await search.hover();
  await page.mouse.wheel(0, 600);
  await expect(button("Settings")).toBeInViewport({ ratio: 1 });
  await expect(button("Hide sidebar")).toBeInViewport({ ratio: 1 });
  await button("Settings").click();
  await expect(page.locator(".v2-settings-main")).toBeVisible();
});

test("Mist preserves both desktop sidebars when navigating from the compact viewport", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.addInitScript(() => localStorage.setItem("universal-code.theme", "glass"));
  await connect(page);
  const button = (name: string) => page.getByRole("button", { name, exact: true });
  const openFromDock = async (label: string, width = 1280) => {
    await button("收起到悬浮栏").click();
    await page.setViewportSize({ width: 84, height: 344 });
    await button(label).click();
    await page.setViewportSize({ width, height: width > 720 ? 900 : 620 });
  };
  await button("项目与对话").click();
  await openFromDock("工作台设置");
  await button("返回应用").click();
  await expect(button("项目与对话")).toHaveAttribute("aria-expanded", "true");
  await button("工作台设置").click();
  await expect(button("外观")).toBeVisible();
  await openFromDock("浏览历史记录");
  await button("工作台设置").click();
  await expect(button("外观")).toBeVisible();
  await expect(button("返回应用")).toBeVisible();
  await button("返回应用").click();
  await button("收起到悬浮栏").press("Enter");
  await page.setViewportSize({ width: 84, height: 344 });
  await button("项目与对话").press("Enter");
  await page.setViewportSize({ width: 480, height: 620 });
  await expect(button("隐藏侧栏")).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(button("显示侧栏")).toBeFocused();
  await page.setViewportSize({ width: 1280, height: 900 });
  await openFromDock("搜索全部对话", 480);
  const search = page.getByRole("searchbox", { name: "搜索对话" });
  await expect(search).toBeFocused();
  await search.fill("折纸流程");
  await search.press("End");
  await page.keyboard.press("Shift+ArrowLeft");
  await page.keyboard.press("Shift+ArrowLeft");
  await page.setViewportSize({ width: 1280, height: 900 });
  await expect(button("项目与对话")).toHaveAttribute("aria-expanded", "true");
  await expect(search).toBeFocused();
  await page.keyboard.insertText("步骤");
  await expect(search).toHaveValue("折纸步骤");
});

test("Mist keeps the compact controls reachable without newer WebView layout features", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.addInitScript(() => localStorage.setItem("universal-code.theme", "glass"));
  // Exercise the shipped stylesheet. A minifier can change a supported
  // max-width query to a range expression that WebView2 94 discards.
  await page.route("**/*.css", async (route) => {
    const response = await route.fetch();
    const body = (await response.text()).replaceAll(":has(", ":unavailable-has(")
      .replaceAll("prefers-reduced-transparency", "unknown-transparency")
      .replaceAll("prefers-contrast", "unknown-contrast")
      .replaceAll("dvh", "unknown-height-unit").replace(/\(\s*width\s*([<>])/gu, "(unknown-width$1");
    await route.fulfill({ response, body });
  });
  await connect(page);
  await expect.poll(() => page.locator(".v2-shell").evaluate(el =>
    getComputedStyle(el, "::before").backgroundImage)).toContain("mist-night");
  await expect(page.locator(".v2-glass-actions")).toHaveCSS("backdrop-filter", /blur\(/);
  await importProject(page);
  await submitRead(page);
  await openFiles(page);
  await page.getByRole("button", { name: /^README\.md/u }).click();
  const file = page.getByRole("tab", { name: "README.md", exact: true });
  await expect(file).toBeVisible();
  const button = (name: string) => page.getByRole("button", { name, exact: true });
  await button("移动悬浮栏").press("ArrowRight");
  const workbench = page.locator(".v2-shell-body");
  const rail = page.getByRole("navigation", { name: "悬浮工具栏" });
  await expect.poll(async () => {
    const box = (await workbench.boundingBox())!;
    return (await rail.boundingBox())!.x >= box.x + box.width;
  }).toBe(true);
  await button("收起到悬浮栏").click();
  // Old WebView2 does not make the folded subtree inert. The dock must
  // also hide its own explicitly visible descendants from keyboard users.
  await workbench.evaluate((element) => element.removeAttribute("inert"));
  await button("工作台设置").focus();
  await page.keyboard.press("Tab");
  expect(await workbench.evaluate((element) => element.contains(document.activeElement))).toBe(false);
  // The native window stays 84 × 344 logical pixels. Page zoom changes
  // its CSS viewport, and an overflowing titlebar can cover the first key.
  for (const [width, height] of [[84, 344], [336, 1376], [56, 229], [17, 69], [42, 172]]) {
    await page.setViewportSize({ width, height });
    for (const name of ["展开工作台", "新建对话", "浏览历史记录", "搜索全部对话", "项目与对话", "工作台设置"]) {
      await expect(button(name)).toBeInViewport({ ratio: 1 });
      const { hit, size } = await button(name).evaluate((el) => {
        const rect = el.getBoundingClientRect();
        const center = document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2);
        return { hit: el.contains(center), size: Math.min(rect.width, rect.height) };
      });
      expect(hit, name).toBe(true);
      expect(size * 84 / width, name).toBeGreaterThanOrEqual(29);
    }
  }
  await button("展开工作台").click();
  await page.setViewportSize({ width: 1280, height: 900 });
  await expect(file).toBeVisible();
});

test("Mist keeps its local image and material settings across reload without tinting other themes", async ({ page }, info) => {
  const button = (name: string) => page.getByRole("button", { name, exact: true });
  const root = page.locator("html");
  const panel = page.getByRole("region", { name: "背景和玻璃" });
  const style = panel.getByRole("combobox", { name: "Windows 玻璃样式" });
  const slider = (name: string) => panel.getByRole("slider", { name, exact: true });
  const image = () => page.locator(".v2-shell").evaluate(el => getComputedStyle(el, "::before").backgroundImage);
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
  await connect(page);
  await button("设置").click();
  await button("外观").click();
  await button("雾透").click();
  await expect(style).toHaveValue("accent");
  await expect(slider("玻璃")).toHaveValue("20");
  await expect(slider("深度")).toHaveValue("11");
  await expect(root).toHaveCSS("color-scheme", "dark");
  await expect(page.locator(".v2-shell")).toHaveCSS("background-color", "rgba(48, 52, 56, 0.2)");
  await expect(root).toHaveAttribute("data-mist-preview", "");
  await expect(panel.getByText(/浏览器预览/)).toBeVisible();
  for (const selector of [".v2-titlebar", ".v2-sidebar", ".v2-product-surface"]) {
    await expect(page.locator(selector)).toHaveCSS("backdrop-filter", "none");
    await expect(page.locator(selector)).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
  }
  await page.screenshot({ path: info.outputPath("mist-appearance.png"), animations: "disabled" });

  // Panel depth must not change the opacity of the entire window.
  const shell = page.locator(".v2-shell");
  await slider("深度").press("Home");
  await expect(slider("深度")).toHaveValue("0");
  const low = await panel.evaluate(el => getComputedStyle(el).borderTopColor);
  await slider("深度").press("End");
  await expect(slider("深度")).toHaveValue("100");
  await expect(panel).not.toHaveCSS("border-top-color", low);
  await expect(shell).toHaveCSS("background-color", "rgba(48, 52, 56, 0.2)");
  const artwork = panel.getByRole("switch", { name: "星夜壁纸" });
  await expect(artwork).toBeChecked();
  await expect.poll(image).toContain("mist-night");
  await artwork.click();
  await expect.poll(image).toBe("none");
  await artwork.click();
  expect(await shell.evaluate(el => getComputedStyle(el, "::after").content)).toBe("none");
  await slider("玻璃").press("Home");
  await expect(shell).toHaveCSS("background-color", "rgba(48, 52, 56, 0)");
  await button("重置玻璃").click();

  await style.selectOption("mica-alt");
  await button("透明").click();
  await expect(artwork).toBeDisabled();
  await expect.poll(image).toBe("none");
  await expect(style).toBeDisabled();
  await expect(root).toHaveAttribute("data-universal-code-glass-mode", "transparent");
  await panel.getByRole("button", { name: "系统", exact: true }).click();
  await expect.poll(image).toContain("mist-night");
  await expect(style).toHaveValue("mica-alt");
  await slider("玻璃").press("ArrowRight");
  await expect(slider("玻璃")).toHaveValue("21");
  await expect(slider("深度")).toHaveValue("100");

  const file = { name: "local mist.png", mimeType: "image/png",
    buffer: await page.screenshot({ clip: { x: 1, y: 1, width: 4, height: 4 } }) };
  const chooser = page.waitForEvent("filechooser");
  await button("选择图片…").click();
  await (await chooser).setFiles(file);
  await expect(panel.getByText(file.name, { exact: true })).toBeVisible();
  await expect.poll(image).toContain("blob:");
  await slider("图片不透明度").press("ArrowRight");
  await expect(slider("图片不透明度")).toHaveValue("29");
  await button("浅色").click();
  await expect(panel).toBeHidden();
  await expect(root).not.toHaveAttribute("data-mist-image");
  await expect(root).not.toHaveAttribute("data-mist-preview");
  await expect(root).toHaveCSS("color-scheme", "light");
  await expect.poll(image).toBe("none");
  await button("雾透").click();
  await expect.poll(image).toContain("blob:");
  await page.reload();
  await reconnect(page);
  await expect(panel).toBeVisible();
  await expect(style).toHaveValue("mica-alt");
  await expect(slider("玻璃")).toHaveValue("21");
  await expect(slider("深度")).toHaveValue("100");
  await expect(slider("图片不透明度")).toHaveValue("29");
  await expect.poll(image).toContain("blob:");

  await page.setViewportSize({ width: 390, height: 640 });
  await panel.scrollIntoViewIfNeeded();
  await expect.poll(() => panel.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
  await expect(style).toBeInViewport({ ratio: 1 });
  await page.screenshot({ path: info.outputPath("mist-narrow.png"), animations: "disabled" });
  await button("移除图片").click();
  await expect.poll(image).toContain("mist-night");
  await expect(slider("图片不透明度")).toBeHidden();
  await button("重置玻璃").click();
  await button("重置深度").click();
  await button("重置Windows 玻璃样式").click();
  await expect(style).toHaveValue("accent");
  await expect(slider("玻璃")).toHaveValue("20");
  await expect(slider("深度")).toHaveValue("11");
  await page.setViewportSize({ width: 1280, height: 800 });
  await button("返回应用").click();
  await button("新建对话").click();
  await expect(page.locator(".v2-composer-surface")).toHaveCSS("backdrop-filter", "none");
  await expect.poll(() => page.locator(".v2-composer-surface").evaluate(el =>
    getComputedStyle(el, "::before").backdropFilter)).toContain("blur(");
  await page.screenshot({ path: info.outputPath("mist-composer.png"), animations: "disabled" });
  await button("接入项目").click();
  const dialog = page.getByRole("dialog", { name: "创建项目" });
  await expect(dialog.getByRole("textbox", { name: "项目名称" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(button("接入项目")).toBeFocused();

  await page.emulateMedia({ contrast: "more" });
  await expect(shell).toHaveCSS("background-color", await themeColor(shell, "--universal-code-surface-solid"));
  await expect.poll(image).toBe("none");
  await expect(page.locator(".v2-glass-actions")).toHaveCSS("backdrop-filter", "none");
  expect(await backgroundAlpha(shell)).toBe(1);
  expect((await shell.evaluate(el => getComputedStyle(el).getPropertyValue("--v2-control-hover"))).trim()).not.toBe("");
});

test("settings search reopens tools and preserves the draft through a narrow domain review", async ({ page }) => {
  await connect(page);
  const button = (name: string) => page.getByRole("button", { name, exact: true });
  const draft = page.getByRole("textbox", { name: "开始新对话" });
  await draft.fill("等我调整好设置再发");
  await button("设置").click();
  const search = page.getByRole("searchbox", { name: "搜索设置" });
  for (const [term, tab] of [["PowerShell", "终端"], ["LSP", "语言服务"], ["MCP", "MCP 服务"]]) {
    await search.fill(term);
    await search.press("Enter");
    await expect(search).toHaveValue("");
    await expect(page.getByRole("tab", { name: tab, exact: true, selected: true })).toBeVisible();
  }
  await page.getByRole("tab", { selected: true }).press("End");
  await expect(page.getByRole("tab", { name: "插件", selected: true })).toBeFocused();
  for (const title of ["模型价格", "模型价格", "模型诊断"]) {
    await search.fill(title);
    await search.press("Enter");
    const dialog = page.getByRole("dialog", { name: title });
    await expect(dialog).toBeVisible();
    await expect(dialog.locator(":focus")).toHaveCount(1);
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
    await expect(button(title)).toBeFocused();
  }

  await button("网页访问").click();
  await button("编辑域名").click();
  const editor = page.getByRole("dialog", { name: "编辑域名" });
  const input = editor.getByRole("textbox");
  await expect(input).toBeFocused();
  await page.setViewportSize({ width: 380, height: 480 });
  await input.fill("*.example.org");
  await expect(editor.getByRole("alert")).toBeVisible();
  await expect(button("检查域名")).toBeDisabled();
  const domains = "docs.example.org\nHTTPS://Docs.example.org:443/";
  await input.fill(domains);
  await button("检查域名").click();
  const review = page.getByRole("dialog");
  await expect(review.getByRole("listitem")).toHaveCount(1);
  await expect(review).toBeInViewport({ ratio: 1 });
  expect(await review.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
  await expect(button("返回编辑")).toBeFocused();
  await button("返回编辑").click();
  await expect(input).toHaveValue(domains);
  await expect(input).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(button("编辑域名")).toBeFocused();

  // Selecting a result closes the compact sidebar. Its own focus restoration
  // must not steal focus back from the newly opened dialog.
  await button("显示侧栏").click();
  await search.fill("定价");
  await search.press("Enter");
  const pricing = page.getByRole("dialog", { name: "模型价格" });
  await expect(pricing.locator(":focus")).toHaveCount(1);
  const chooser = page.waitForEvent("filechooser");
  await pricing.getByRole("button", { name: "选择 JSON 文件" }).click();
  const json = '{"protocol_version":"price_snapshot.v1","id":"preview-only"}';
  await (await chooser).setFiles({ name: "prices.json", mimeType: "application/json", buffer: Buffer.from(json) });
  await expect(pricing.getByRole("textbox", { name: "价格文档" })).toHaveValue(json);
  await expect(pricing.getByRole("button", { name: "导入价格表" })).toBeEnabled();
  await page.keyboard.press("Escape");
  await expect(button("模型价格")).toBeFocused();
  await page.setViewportSize({ width: 1280, height: 720 });
  await button("返回应用").click();
  await expect(draft).toHaveValue("等我调整好设置再发");
});

test("the production conversation and rich composer work without native Array.findLast", async ({ page }) => {
  // WebView2 94 is supported but predates this method. Run the bootstrap
  // from scratch in an isolated page, before either UC or Tiptap is loaded.
  await page.addInitScript(() => {
    Reflect.deleteProperty(Array.prototype, "findLast");
    Object.defineProperty(window, "__journeyFindLastMissing", {
      value: typeof Array.prototype.findLast === "undefined",
    });
  });
  const checkBootstrap = async () => expect(await page.evaluate(() => {
    return Object.getOwnPropertyDescriptor(window, "__journeyFindLastMissing")?.value === true &&
      typeof Array.prototype.findLast === "function";
  })).toBe(true);
  await page.goto(origin());
  await reconnect(page);
  await checkBootstrap();
  await page.getByRole("button", { name: "新对话", exact: true }).click();
  const editor = page.getByRole("textbox", { name: "开始新对话" });
  await expect(editor).toHaveAttribute("contenteditable", "true");
  // Plain words survive rich-text Markdown serialization unchanged. The
  // local fixture returns a deterministic reply without invoking tools.
  const prompt = "Please confirm that the desktop compatibility check works";
  const response = "The desktop compatibility check completed.";
  await editor.fill(prompt);
  await page.getByRole("button", { name: "发送消息", exact: true }).click();
  const continuation = page.getByRole("textbox", { name: "继续对话" });
  await expect(continuation).toHaveAttribute("contenteditable", "true");
  const narrative = page.locator(".v2-narrative");
  await expect(narrative.getByText(prompt, { exact: true })).toBeVisible();
  await expect(narrative.getByText(response, { exact: true })).toBeVisible();
  const conversation = page.url();
  expect(conversation).toMatch(/#\/threads\//u);
  // A full reload repeats the missing-feature bootstrap and reads history
  // from storage rather than relying on the first rendered response.
  await page.reload();
  await reconnect(page);
  await checkBootstrap();
  await expect(page).toHaveURL(conversation);
  await expect(continuation).toHaveAttribute("contenteditable", "true");
  await expect(narrative.getByText(prompt, { exact: true })).toBeVisible();
  await expect(narrative.getByText(response, { exact: true })).toBeVisible();
});

test("a new chat keeps both model menu levels clear of the title bar as the window shrinks", async ({ page }) => {
  await connect(page);
  const trigger = page.getByRole("button", { name: /^模型路由/ });
  await trigger.click();
  const models = page.getByRole("menuitem", { name: /^模型 / });
  await models.press("ArrowRight");
  const back = page.getByRole("menuitem", { name: "返回模型设置" });
  await expect(back).toBeFocused();
  for (const [width, height] of [[1366, 768], [1280, 720], [390, 684], [320, 568]]) {
    await page.setViewportSize({ width, height });
    // In-viewport alone misses the desktop drag region intercepting the button.
    await expect.poll(() => back.evaluate((button) => {
      const rect = button.getBoundingClientRect();
      const bar = document.querySelector(".v2-titlebar")!.getBoundingClientRect();
      return rect.top >= bar.bottom && button.contains(document.elementFromPoint(
        rect.left + rect.width / 2, rect.top + rect.height / 2));
    })).toBe(true);
    await expect(page.getByRole("menuitem", { name: /模型供应商/ })).toBeInViewport({ ratio: 1 });
  }
  await back.click();
  await expect(models).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(trigger).toBeFocused();
});

test("reasoning discovery checks metadata first and keeps the selected level on a narrow screen", async ({ page }) => {
  const sent: Array<Record<string, unknown>> = [];
  page.on("request", request => {
    if (new URL(request.url()).pathname === "/api/v1/models/model-discovery" && request.method() === "POST") {
      sent.push(request.postDataJSON());
    }
  });
  await connect(page);
  await importProject(page);
  const trigger = page.getByRole("button", { name: /^模型路由/ });
  await trigger.click();
  const effort = page.getByRole("menuitem", { name: /^推理强度/ });
  await effort.press("ArrowRight");
  const check = page.getByRole("menuitem", { name: "检测可用档位" });
  await check.click();
  const probe = page.getByRole("menuitem", { name: "测试兼容性" });
  await expect(probe).toHaveAccessibleDescription(/可能计费/);
  expect(sent).toEqual([{ version: "provider_model_discovery.v1", confirm_discovery: true,
    provider_id: "anthropic", reasoning_model: "journey-model" }]);
  await page.setViewportSize({ width: 320, height: 568 });
  await probe.click();
  const high = page.getByRole("menuitemradio", { name: "高", exact: true });
  await expect(high).toBeVisible();
  expect(sent).toHaveLength(2);
  expect(sent[1]).toEqual({ ...sent[0], confirm_effort_probe: true });
  await expect(check).toBeFocused();
  await expect.poll(() => page.getByRole("menu", { name: "推理强度" }).evaluate(menu => {
    const rect = menu.getBoundingClientRect();
    return rect.top >= document.querySelector(".v2-titlebar")!.getBoundingClientRect().bottom &&
      rect.bottom <= innerHeight && rect.left >= 0 && rect.right <= innerWidth && menu.scrollWidth <= menu.clientWidth + 1;
  })).toBe(true);
  await high.click();
  await expect(trigger).toHaveAccessibleName(/推理强度：高/);
  await trigger.click();
  await effort.click();
  await expect(high).toHaveAttribute("aria-checked", "true");
  await page.keyboard.press("Escape");
  await expect(trigger).toBeFocused();
  await page.setViewportSize({ width: 1200, height: 800 });
  await page.getByRole("textbox", { name: "开始新对话" }).fill("JOURNEY_EFFORT: verify selected level");
  await page.getByRole("button", { name: "发送消息", exact: true }).click();
  await expect(page.getByText('Received effort "high" and max_tokens 19000.', { exact: true })).toBeVisible();
  await expect(trigger).toHaveAccessibleName(/推理强度：高/);
  await trigger.click();
  await effort.click();
  await page.getByRole("menuitemradio", { name: "随模型", exact: true }).click();
  await expect(trigger).not.toHaveAccessibleName(/推理强度：高/);
  await page.getByRole("textbox", { name: "继续对话" }).fill("JOURNEY_EFFORT: verify model default");
  await page.getByRole("button", { name: "发送消息", exact: true }).click();
  await expect(page.getByText('Received effort "" and max_tokens 19000.', { exact: true })).toBeVisible();
  expect(sent).toHaveLength(2);
});

test("long model IDs wrap inside their columns and keyboard focus clears the sticky provider actions", async ({ page }) => {
  await connect(page);
  await page.getByRole("button", { name: "接入模型", exact: true }).click();
  await page.getByRole("button", { name: "自定义供应商", exact: true }).click();
  await page.getByRole("tab", { name: "模型列表" }).click();
  const models = page.getByRole("textbox", { name: "模型列表" });
  await models.fill("team/DeepCoderAutocompletionProductionReviewEngineReleaseCandidate\nacme-pro");
  await page.getByRole("tab", { name: "搜索与图片" }).click();
  const images = page.getByRole("region", { name: "图片输入" });
  await expect(images.getByRole("combobox")).toHaveCount(2);
  for (const [width, height] of [[1280, 720], [390, 844], [840, 550]]) {
    await page.setViewportSize({ width, height });
    await expect.poll(() => images.evaluate((section) => {
      const [first, second] = Array.from(section.querySelectorAll("select"), el => el.getBoundingClientRect());
      return (first.right <= second.left || first.bottom <= second.top)
        && Array.from(section.querySelectorAll("label")).every(label => label.scrollWidth <= label.clientWidth + 1);
    })).toBe(true);
  }

  await page.getByRole("tab", { name: "模型列表" }).click();
  await models.fill("acme-pro\nacme-extra");
  await page.getByRole("tab", { name: "连接" }).click();
  const firstField = page.getByRole("textbox", { name: "供应商 ID" });
  const save = page.locator(".v2-provider-actions button[type=submit]");
  await firstField.focus();
  for (const [key, destination] of [["Tab", save], ["Shift+Tab", firstField]] as const) {
    for (let i = 0; i < 45; i++) {
      await page.keyboard.press(key);
      const visible = await page.locator(":focus").evaluate(el => {
        const actions = document.querySelector(".v2-provider-actions")!;
        const scroll = actions.closest(".v2-settings-scroll")!;
        const rect = (el.closest(".v2-provider-enabled") ?? el).getBoundingClientRect();
        return actions.contains(el) || (rect.top >= scroll.getBoundingClientRect().top - 1
          && rect.bottom <= actions.getBoundingClientRect().top + 1);
      });
      expect(visible, `${key} stop ${i + 1} must clear the save bar`).toBe(true);
      if (await destination.evaluate(el => el === document.activeElement)) break;
    }
    await expect(destination).toBeFocused();
  }
});

test("normal entry reads a real project file and retains the task after reload", async ({ page }, info) => {
  const timings: Timing[] = [];
  try {
    await measure(timings, "connect-to-workbench", () => connect(page));
    await expectWelcomeSpacing(page);
    await measure(timings, "keyboard-import-project", () => importProject(page));
    await measure(timings, "send-task-to-visible-file-result", () => submitRead(page));
    const taskURL = page.url();
    expect(taskURL).toMatch(/#\/threads\//u);
    const before = await readFile(join(metadata().workspace, "README.md"), "utf8");
    expect(before).toContain("JOURNEY_FILE_PROOF_2026");
    await measure(timings, "reload-and-reopen-persisted-task", async () => {
      await page.reload();
      await reconnect(page);
      await expect(page.getByText("Read README.md: JOURNEY_FILE_PROOF_2026", { exact: true })).toBeVisible();
      expect(page.url()).toBe(taskURL);
    });
    const heading = page.locator(".v2-conversation-header > .v2-chat-heading");
    const navigation = page.getByRole("navigation", { name: "任务工作区" });
    for (const colorScheme of ["dark", "light"] as const) {
      await page.emulateMedia({ colorScheme });
      await expect(page.locator("html")).toHaveAttribute("data-universal-code-theme", colorScheme);
      const titleRow = (await heading.boundingBox())!;
      const toolRow = (await navigation.boundingBox())!;
      expect(toolRow.x).toBeGreaterThanOrEqual(titleRow.x + titleRow.width);
      expect(toolRow.y + toolRow.height / 2).toBeCloseTo(titleRow.y + titleRow.height / 2, 0);
    }
    const actions = page.getByRole("button", { name: "对话操作" });
    const review = navigation.getByRole("button", { name: "审阅改动" });
    await actions.press("Shift+Tab");
    await expect(review).toBeFocused();
    await actions.press("ArrowDown");
    await expect(page.getByRole("menuitem", { name: "归档对话" })).toBeFocused();
    await page.keyboard.press("Tab");
    await expect(page.getByRole("menu", { name: "对话操作" })).toBeHidden();
    await expect(page.locator("body")).not.toBeFocused();

    await narrowConversation(page);
    const compactTitle = (await heading.boundingBox())!;
    const compactTools = (await navigation.boundingBox())!;
    expect(compactTools.x).toBeGreaterThanOrEqual(compactTitle.x + compactTitle.width);
    expect(compactTools.y).toBeLessThan(compactTitle.y + compactTitle.height);
    await navigation.getByRole("button").last().press("Tab");
    await expect(actions).toBeFocused();
    await withinViewport(page.getByRole("textbox", { name: "继续对话" }), page);
    await withinViewport(page.getByRole("button", { name: "发送消息", exact: true }), page);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1)).toBe(true);
    await info.attach("narrow-workbench", { body: await page.screenshot(), contentType: "image/png" });
    await page.getByRole("button", { name: "显示侧栏", exact: true }).click();
    const currentChat = page.locator(".v2-thread-row-shell.is-selected").first();
    await currentChat.hover();
    await currentChat.getByRole("button", { name: /聊天选项$/u }).click();
    // The menu is portaled above the narrow drawer. Its items must accept pointer input.
    await page.getByRole("menuitem", { name: "重命名", exact: true }).click();
    const rename = page.getByRole("dialog", { name: "重命名聊天" });
    await expect(rename).toBeVisible();
    await rename.getByRole("button", { name: "取消" }).click();
  } finally { await record(timings, info); }
});

test("a stopped turn checks delivery once and keeps the next draft editable", async ({ page }, info) => {
  await connect(page);
  await importProject(page);
  await submitRead(page);
  const composer = page.getByRole("textbox", { name: "继续对话", exact: true });
  const message = "搜索吧";
  const reason = "The earlier turn still has unresolved tool work; its recorded results must settle before a new turn";
  let release!: () => void;
  const held = new Promise<void>((resolve) => { release = resolve; });
  let posts = 0;
  let inspections = 0;
  page.on("request", request => {
    if (new URL(request.url()).pathname.endsWith("/turn-request") && request.method() === "GET") inspections++;
  });
  await page.route("**/api/v1/threads/*/turns", async route => {
    if (route.request().method() !== "POST") return route.continue();
    posts++;
    await held;
    await route.fulfill({ status: 412, json: { version: "api.v1", request_id: "stopped-journey",
      error: { code: "FAILED_PRECONDITION", message: reason } } });
  });
  await composer.fill(message);
  await page.getByRole("button", { name: "发送消息", exact: true }).click();
  try {
    await expect.poll(() => posts).toBe(1);
    await expect(page.getByText(message, { exact: true })).toHaveCount(1);
    await expect(composer).toHaveValue("");
    await composer.fill("先保留这条新草稿");
  } finally {
    release();
  }
  const notice = page.locator(".v2-submission-notice");
  await expect(notice).toContainText("上次操作尚未结束");
  await expect(notice.getByRole("button", { name: "重发原消息" })).toBeEnabled();
  await expect(page.getByText(reason)).toHaveCount(0);
  await expect(notice.getByRole("button", { name: "复制错误详情" })).toBeVisible();
  await expect(composer).toHaveValue("先保留这条新草稿");
  for (const width of [1280, 390]) {
    await page.setViewportSize({ width, height: 680 });
    await withinViewport(notice, page);
    await withinViewport(composer, page);
    const box = (await notice.boundingBox())!;
    expect(box.y + box.height).toBeLessThanOrEqual((await composer.boundingBox())!.y);
    expect(await notice.evaluate(node => node.scrollWidth - node.clientWidth)).toBeLessThanOrEqual(1);
    await page.screenshot({ path: info.outputPath(`stopped-${width}.png`), animations: "disabled" });
  }
  expect(posts).toBe(1);
  expect(inspections).toBe(1);
});

test("transparent Mist keeps the conversation and its queue legible over a white desktop", async ({ page }, info) => {
  await page.addInitScript(() => {
    localStorage.setItem("universal-code.theme", "glass");
    localStorage.setItem("universal-code.glass", JSON.stringify({ systemGlass: false, opacity: 20 }));
  });
  await connect(page);
  await importProject(page);
  const root = page.locator("html");
  await expect(root).toHaveAttribute("data-universal-code-glass-mode", "transparent");
  await root.evaluate(el => (el as HTMLElement).style.background = "white");
  await page.getByRole("textbox", { name: "开始新对话" }).fill("JOURNEY_STOP: Check message contrast.");
  const send = page.getByRole("button", { name: "发送消息", exact: true });
  await send.click();
  const stop = page.getByRole("button", { name: "停止当前执行", exact: true });
  try {
    await page.getByRole("textbox", { name: "继续对话", exact: true }).fill("Check pending messages");
    await send.click();
    const queue = page.getByRole("button", { name: /^待处理 1 条/u });
    await expect(queue).toBeVisible();
    await page.mouse.move(0, 0);
    for (const width of [1280, 390]) {
      await page.setViewportSize({ width, height: 844 });
      const content = page.locator(".v2-conversation-content");
      const prose = await controlPaint(content, "block");
      const bubble = await controlPaint(content.locator(".v2-user-bubble").first());
      const queued = await controlPaint(queue);
      await page.screenshot({ path: info.outputPath("mist-chat-" + width + ".png"), animations: "disabled" });
      await info.attach("mist-chat-paint-" + width, {
        body: JSON.stringify({ prose, bubble, queued }), contentType: "application/json",
      });
      expect.soft(prose.contrast, "Conversation at " + width).toBeGreaterThanOrEqual(4.5);
      expect.soft(bubble.contrast, "User bubble at " + width).toBeGreaterThanOrEqual(4.5);
      expect.soft(queued.contrast, "Queue at " + width).toBeGreaterThanOrEqual(4.5);
      expect(await content.evaluate(el => el.parentElement!.scrollWidth - el.parentElement!.clientWidth)).toBeLessThanOrEqual(1);
    }
  } finally {
    if (await stop.isVisible()) await stop.click();
  }
});

test("queued message edits retain the composer and conversation after reload", async ({ page }, info) => {
  const browserNotice = page.getByRole("button", { name: "关闭浏览器提示", exact: true });
  // Older workbenches show this optional notice in the conversation. The queue
  // journey must also work when browser viewing is opened explicitly elsewhere.
  await page.addLocatorHandler(browserNotice, async () => { await browserNotice.click(); });
  await connect(page);
  await importProject(page);
  await page.getByRole("textbox", { name: "开始新对话" }).fill("JOURNEY_STOP: Hold while I revise queued instructions.");
  await page.getByRole("button", { name: "发送消息", exact: true }).click();
  const composer = page.getByRole("textbox", { name: "继续对话", exact: true });
  await expect(composer).toBeVisible();
  for (let index = 1; index <= 5; index++) {
    await composer.fill(`Queued requirement ${index}`);
    await page.getByRole("button", { name: "发送消息", exact: true }).click();
    await expect(composer).toHaveValue("");
  }
  await expect(page.getByRole("button", { name: /^待处理 5 条/u })).toBeVisible();
  const stop = page.getByRole("button", { name: "停止当前执行", exact: true });
  if (await stop.isVisible()) await stop.click();
  await expect(stop).toBeHidden();
  if (await browserNotice.isVisible()) await browserNotice.click();
  for (let sequence = 2; sequence <= 4; sequence++) {
    await page.getByRole("button", { name: `消息 ${sequence} 的更多操作`, exact: true }).click();
    await page.getByRole("menuitem", { name: "编辑消息", exact: true }).click();
    const edit = page.getByRole("textbox", { name: `编辑消息 ${sequence}`, exact: true });
    await expect(edit).toBeFocused();
    const editor = page.locator(".v2-queue-editor").filter({ has: edit });
    await expect(editor.getByRole("button", { name: "取消编辑" })).toBeInViewport({ ratio: 1 });
    await page.getByRole("textbox", { name: `编辑消息 ${sequence}`, exact: true }).fill(`Unsent edit ${sequence}`);
  }
  await composer.fill("Keep this ordinary draft too");
  await page.reload();
  await reconnect(page);
  await expect(composer).toHaveValue("Keep this ordinary draft too");
  await composer.focus();
  for (const { width, height } of [
    { width: 1280, height: 844 }, { width: 390, height: 844 },
    { width: 1280, height: 600 }, { width: 480, height: 600 }, { width: 390, height: 500 },
  ]) {
    await page.setViewportSize({ width, height });
    await expect(composer).toHaveValue("Keep this ordinary draft too");
    await withinViewport(composer, page);
    const send = page.getByRole("button", { name: "发送消息", exact: true });
    await withinViewport(send, page);
    expect((await send.boundingBox())!.y + (await send.boundingBox())!.height).toBeLessThanOrEqual(height);
    const composerBounds = (await page.locator(".v2-shared-composer").boundingBox())!;
    expect(composerBounds.y + composerBounds.height).toBeLessThanOrEqual(height);
    expect((await page.locator(".v2-conversation-scroll").boundingBox())!.height).toBeGreaterThan(height >= 600 ? 80 : 32);
    for (let sequence = 2; sequence <= 4; sequence++) {
      const edit = page.getByRole("textbox", { name: `编辑消息 ${sequence}`, exact: true });
      await expect(edit).toHaveValue(`Unsent edit ${sequence}`);
      await edit.focus();
      await expect(edit).toBeInViewport();
      const editor = page.locator(".v2-queue-editor").filter({ has: edit });
      await expect(editor.getByRole("button", { name: "保存修改" })).toBeInViewport({ ratio: 1 });
    }
    await info.attach(`queued-edits-${width}x${height}`, { body: await page.screenshot(), contentType: "image/png" });
  }
  await page.getByRole("button", { name: /^待处理 5 条/u }).click();
  const edit = page.getByRole("textbox", { name: "编辑消息 2", exact: true });
  await edit.focus();
  await expect(edit).toBeInViewport();
  await edit.locator("..").locator("..").getByRole("button", { name: "保存修改", exact: true }).click();
  await expect(page.getByText("修改已保存。", { exact: true })).toBeVisible();
  await expect(composer).toHaveValue("Keep this ordinary draft too");
});

async function openFiles(page: Page) {
  await page.getByRole("button", { name: "工作区文件", exact: true }).click();
  await expect(page.getByRole("button", { name: "关闭文件面板", exact: true })).toBeVisible();
}

async function holdWorkspaceWrites(page: Page) {
  await page.evaluate(() => new Promise<void>((ready, reject) => {
    const open = indexedDB.open("universal-code.workspace-tabs.v3");
    open.onerror = () => reject(open.error);
    open.onsuccess = () => {
      const db = open.result;
      const transaction = db.transaction("records", "readwrite");
      const store = transaction.objectStore("records");
      let released = false;
      window.addEventListener("release-workspace-storage-test", () => { released = true; }, { once: true });
      transaction.oncomplete = () => db.close();
      transaction.onabort = () => { db.close(); reject(transaction.error); };
      const hold = () => {
        store.get("current").onsuccess = () => {
          ready();
          if (!released) hold();
        };
      };
      hold();
    };
  }));
  return () => page.evaluate(() => window.dispatchEvent(new Event("release-workspace-storage-test")));
}

async function addFileTab(page: Page) {
  await page.getByRole("button", { name: "新建或切换工作区标签" }).click();
  await page.getByRole("menuitem", { name: "新建文件标签" }).click();
}

test("execution records default to agent status and only load the optional office on request", async ({ page }, info) => {
  const officeImages: string[] = [];
  page.on("request", (request) => {
    if (/\/(?:execution-office|(?:claude|deepseek|gemini|gpt)-(?:idle|working))[^/]*\.webp$/u.test(new URL(request.url()).pathname))
      officeImages.push(request.url());
  });
  await connect(page);
  await importProject(page);
  await submitRead(page);
  await openFiles(page);
  await page.getByRole("button", { name: "新建或切换工作区标签" }).click();
  await page.getByRole("menuitem", { name: "执行记录", exact: true }).click();
  const agents = page.getByRole("region", { name: "代理状态", exact: true });
  const list = agents.getByRole("list", { name: "代理状态列表" });
  const toggle = agents.getByRole("button", { name: "模型办公室" });
  const office = agents.getByRole("region", { name: "模型办公室" });
  const search = page.getByRole("textbox", { name: "在已加载记录中查找" });
  await expect(list).toContainText("journey-model");
  await expect(list).toContainText("主代理");
  await expect(toggle).toHaveAttribute("aria-pressed", "false");
  await expect(office).toHaveCount(0);
  await search.fill("README");
  await expect(search).toBeInViewport();
  await page.screenshot({ path: info.outputPath("agent-status-default.png") });
  expect(officeImages).toEqual([]);

  await page.emulateMedia({ reducedMotion: "reduce" });
  await toggle.focus();
  await toggle.press("Space");
  await expect(toggle).toBeFocused();
  await expect(office.getByRole("figure", { name: /journey-model/u })).toBeVisible();
  await expect(list).toHaveCount(0);
  await expect(search).toHaveValue("README");
  await expect.poll(() => officeImages.length).toBeGreaterThan(0);
  await expect(office.locator("figure").first()).toHaveCSS("transition-duration", "0s");
  await page.screenshot({ path: info.outputPath("agent-status-office.png") });
  await toggle.press("Enter");
  await expect(office).toHaveCount(0);
  await expect(list).toContainText("journey-model");
  await expect(search).toHaveValue("README");
});

test("workspace tabs reveal the selection and review controls fit the narrowed dock", async ({ page }) => {
  const filename = "workspace-tab-with-a-long-descriptive-filename.ts";
  await writeFile(join(metadata().workspace, filename), "export const example = true;\n");
  await connect(page);
  await importProject(page);
  await submitRead(page);
  await openFiles(page);
  await page.getByRole("button", { name: /^README\.md/u }).click();
  const list = page.getByRole("tablist", { name: "右侧工作区标签" });
  const selected = async (name: string) => {
    await expect(list.getByRole("tab", { name, selected: true, exact: true })).toBeInViewport({ ratio: 1 });
    await expect(list.getByRole("button", { name: `关闭标签 ${name}`, exact: true })).toBeInViewport({ ratio: 1 });
  };
  for (const name of ["终端", "应用预览", "改动与交付", "执行记录"]) {
    await page.getByRole("button", { name: "新建或切换工作区标签" }).click();
    await page.getByRole("menuitem", { name, exact: true }).click();
    await selected(name);
  }

  const search = page.getByRole("textbox", { name: "在已加载记录中查找" });
  await search.fill("README");
  await list.evaluate((el) => { el.scrollLeft = 0; });
  await search.fill("README.md");
  expect(await list.evaluate((el) => el.scrollLeft)).toBe(0);

  const width = () => list.evaluate((el) => el.clientWidth);
  const initial = await width();
  await page.setViewportSize({ width: 1000, height: 720 });
  await expect.poll(width).toBeLessThan(initial);
  await selected("执行记录");
  await expect(search).toBeFocused();

  await addFileTab(page);
  await selected("文件");
  await page.getByRole("button", { name: filename }).click();
  await selected(filename);
  await list.getByRole("tab", { selected: true }).press("ArrowLeft");
  await selected("执行记录");

  await list.getByRole("tab", { selected: true }).press("ArrowLeft");
  await selected("改动与交付");
  const resize = page.getByRole("separator", { name: "调整右侧工作区宽度" });
  await resize.press("Home");
  await expect(resize).toHaveAttribute("aria-valuenow", "340");
  await page.getByRole("button", { name: "检查与交付", exact: true }).click();
  const review = page.locator(".v2-review-body");
  await expect(review.locator(".handoff-grid")).toBeVisible();
  const titles = review.locator(".standard-code-readiness-section .permission-option-grid strong");
  await expect(titles).toHaveCount(4);
  expect(await titles.evaluateAll((labels) => labels.every((el) => el.scrollWidth <= el.clientWidth))).toBe(true);
  expect(await review.evaluate((el) => el.scrollWidth)).toBe(await review.evaluate((el) => el.clientWidth));
});

test("two windows keep both tab additions when writes overlap", async ({ page, context }) => {
  await connect(page);
  await importProject(page);
  await submitRead(page);
  await openFiles(page);
  const tabs = (target: Page) => target.getByRole("tablist", { name: "右侧工作区标签" }).getByRole("tab");
  await expect(tabs(page)).toHaveCount(1);

  const other = await context.newPage();
  await other.goto(page.url());
  await reconnect(other);
  await expect(tabs(other)).toHaveCount(1);

  // Both windows request updates before the real IndexedDB store releases them.
  const release = await holdWorkspaceWrites(page);
  try {
    await Promise.all([page, other].map(async (target) => {
      await addFileTab(target);
      await expect(tabs(target)).toHaveCount(1);
    }));
  } finally {
    await release();
  }

  await expect(tabs(page)).toHaveCount(3);
  await expect(tabs(other)).toHaveCount(3);

  // Abort one real write while a second addition is queued in the same window.
  const releaseAbort = await holdWorkspaceWrites(page);
  try {
    await page.evaluate(() => {
      const put = IDBObjectStore.prototype.put;
      IDBObjectStore.prototype.put = function (this: IDBObjectStore, value: unknown, key?: IDBValidKey) {
        const request = put.call(this, value, key);
        if (this.transaction.db.name === "universal-code.workspace-tabs.v3") {
          IDBObjectStore.prototype.put = put;
          this.transaction.abort();
        }
        return request;
      };
    });
    await addFileTab(page);
    await addFileTab(page);
    await expect(tabs(page)).toHaveCount(3);
  } finally {
    await releaseAbort();
  }
  await expect(tabs(page)).toHaveCount(5);
  await expect(tabs(other)).toHaveCount(5);
  await other.reload();
  await reconnect(other);
  await expect(tabs(other)).toHaveCount(5);
});

async function editReadme(page: Page) {
  const files = page.locator(".v2-file-drawer");
  await files.getByRole("tab", { name: /^README\.md/u }).or(files.getByRole("button", { name: /^README\.md/u })).first().click();
  const editor = page.getByRole("region", { name: "编辑 README.md 的提案", exact: true });
  const edit = files.getByRole("button", { name: "编辑提案", exact: true });
  await expect(edit.or(editor)).toBeVisible();
  if (!await editor.isVisible()) await edit.click();
  await expect(editor.locator(".monaco-editor")).toBeVisible();
  // Monaco's native EditContext is a zero-size keyboard target on modern Chromium.
  await expect(editor.getByRole("textbox", { name: "Editor content", exact: true })).toBeAttached();
  return editor;
}

// Exercise the browser's real Selection and quote button; the selected text is
// partial, but the draft must contain the corresponding complete source lines.
async function checkGroupedSourceQuotes(reader: Locator, panel: Locator, draft: Locator, rows: string[]) {
  await expect(reader.locator(`[data-line="${rows.length}"]`)).toBeAttached();
  const quote = panel.getByRole("button", { name: "引用选中行", exact: true });
  const label = panel.locator(".workspace-quote-range");
  for (const seam of [4096, 8192]) {
    const acrossGrids = await reader.evaluate((el, n) => {
      const grid = (line: number) => el.querySelector(`[data-line="${line}"]`)?.closest(".explorer-source-grid");
      return Boolean(grid(n) && grid(n + 2) && grid(n) !== grid(n + 2));
    }, seam);
    expect(acrossGrids, `rows ${seam} and ${seam + 2} must straddle a grid boundary`).toBe(true);
    for (const reverse of [false, true]) {
      await test.step(`grid seam ${seam}, ${reverse ? "backward" : "forward"} selection`, async () => {
        const select = (from: number, to: number) => reader.evaluate((el, { seam, reverse, from, to }) => {
          const content = (line: number) => el.querySelector(`[data-line="${line}"] .explorer-line-content`)!;
          const left = content(seam).firstChild!;
          // A browser can represent column zero with the element itself, not its Text node.
          const right = to === 0 ? content(seam + 2) : content(seam + 2).firstChild!;
          const selection = el.ownerDocument.getSelection()!;
          if (reverse) selection.setBaseAndExtent(right, to, left, from);
          else selection.setBaseAndExtent(left, from, right, to);
        }, { seam, reverse, from, to });
        const range = (last: number) => `预览第 ${seam}–${last} 行`;
        const untouched = await draft.inputValue();
        await select(2, 3);
        await expect(label).toHaveText(range(seam + 2));
        // Start from an enabled range so a stale disabled button cannot satisfy the assertion.
        await select(rows[seam - 1].length, 0);
        await expect(quote).toBeDisabled();
        await expect(label).toBeEmpty();
        await expect(draft).toHaveValue(untouched);

        for (const [offset, last] of [[3, seam + 2], [0, seam]] as const) {
          const before = await draft.inputValue();
          await select(2, offset);
          await expect(label).toHaveText(range(last));
          await quote.click();
          await expect.poll(async () => {
            const after = await draft.inputValue();
            const added = after.slice(before.length);
            return { preservesDraft: after.startsWith(`${before}\n\n`),
              ranges: added.split("\n").filter((line) => line.startsWith("预览第 ")),
              excerpts: added.split("\n```text\n").slice(1) };
          }).toEqual({ preservesDraft: true, ranges: [range(last)], excerpts: [rows.slice(seam - 1, last).join("\n") + "\n```"] });
          await expect(panel.getByRole("status")).toContainText("尚未发送");
        }
      });
    }
  }
}

test("a large source keeps its gutter, scroll position and selection while typing", async ({ page }) => {
  const rows = Array.from({ length: 4096 }, (_, index) => index % 7 === 0 ? "" : `row ${index + 1}`);
  rows[0] = "wide text ".repeat(150);
  rows[4094] = "倒数第二行";
  rows[4095] = "last line";
  await writeFile(join(metadata().workspace, "large-source.txt"), rows.join("\n"));
  // A separate small-on-disk file keeps the existing single-grid scroll/typing case intact.
  const groupedRows = Array<string>(8200).fill(".");
  for (const seam of [4096, 8192]) {
    groupedRows[seam - 1] = `left ${seam}`;
    groupedRows[seam] = "";
    groupedRows[seam + 1] = `right ${seam + 2}`;
  }
  await writeFile(join(metadata().workspace, "grouped-source.txt"), groupedRows.join("\n"));
  await connect(page);
  await importProject(page);
  await submitRead(page);
  await openFiles(page);
  await page.getByRole("button", { name: /^large-source\.txt/u }).click();
  const reader = page.locator(".explorer-file-lines");
  const numbers = reader.locator(".explorer-line-number");
  await expect(numbers).toHaveCount(rows.length);
  const left = await numbers.first().evaluate((el) => el.getBoundingClientRect().left);
  const position = await reader.evaluate((el) => {
    el.scrollTo({ left: el.scrollWidth, top: el.scrollHeight, behavior: "instant" });
    return [el.scrollLeft, el.scrollTop];
  });
  expect(position[0]).toBeGreaterThan(0);
  expect(position[1]).toBeGreaterThan(0);
  const draft = page.getByRole("textbox", { name: "继续对话" });
  await draft.pressSequentially("draft");
  const search = page.getByRole("searchbox", { name: "搜索工作区证据" });
  await search.pressSequentially("row");
  await expect(draft).toHaveValue("draft");
  await expect(search).toHaveValue("row");
  expect(await reader.evaluate((el) => [el.scrollLeft, el.scrollTop])).toEqual(position);
  await expect(numbers.last()).toBeInViewport();
  expect(await numbers.last().evaluate((el) => el.getBoundingClientRect().left)).toBeCloseTo(left, 0);
  const lastLine = reader.locator('[data-line="4096"]');
  expect(await numbers.last().evaluate((el) => el.getBoundingClientRect().top))
    .toBeCloseTo(await lastLine.evaluate((el) => el.getBoundingClientRect().top), 0);
  const resize = page.getByRole("separator", { name: "调整右侧工作区宽度" });
  await resize.press("Home");
  await expect(resize).toHaveAttribute("aria-valuenow", (await resize.getAttribute("aria-valuemin"))!);
  const readerTop = await reader.evaluate((el) => el.getBoundingClientRect().top);
  await reader.evaluate((el) => {
    el.scrollLeft = 0;
    const start = el.querySelector('[data-line="4095"] .explorer-line-content')!.firstChild!;
    const end = el.querySelector('[data-line="4096"] .explorer-line-content')!.firstChild!;
    window.getSelection()!.setBaseAndExtent(end, 4, start, 1);
  });
  await expect(page.getByText("预览第 4095–4096 行", { exact: true })).toBeVisible();
  // Showing a range during a drag must not move the source under the pointer.
  expect(await reader.evaluate((el) => el.getBoundingClientRect().top)).toBeCloseTo(readerTop, 0);
  await page.getByRole("button", { name: "引用选中行" }).click();
  await expect(draft).toHaveValue(/倒数第二行\nlast line/u);

  // Reuse the same offline journey. Quoting only appends to its existing unsent draft.
  await page.getByRole("button", { name: "打开上级目录", exact: true }).click();
  await page.getByRole("button", { name: /^grouped-source\.txt/u }).click();
  const sentMessages = page.locator(".v2-user-markdown");
  const sentBefore = await sentMessages.count();
  await checkGroupedSourceQuotes(reader, page.getByRole("region", { name: "引用文件片段", exact: true }), draft, groupedRows);
  await expect(sentMessages).toHaveCount(sentBefore);
});

test("source lines and workspace controls stay aligned when the sidebar takes more space", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 720 });
  const source = `const label = "${"long line ".repeat(14)}";\nexport { label };\n`;
  await writeFile(join(metadata().workspace, "reader-layout.ts"), source);
  await connect(page);
  await importProject(page);
  await submitRead(page);
  await openFiles(page);
  await page.getByRole("button", { name: /^reader-layout\.ts/u }).click();
  const reader = page.locator(".explorer-file-lines");
  await expect(reader.locator(".hljs-string")).toContainText("long line");
  expect((await reader.locator(".explorer-line-content").allTextContents()).join("\n")).toBe(source);
  const gutter = reader.locator(".explorer-line-number").first();
  const left = await gutter.evaluate((el) => el.getBoundingClientRect().left);
  expect(await reader.evaluate((el) => { el.scrollLeft = el.scrollWidth; return el.scrollLeft; })).toBeGreaterThan(0);
  await expect.poll(() => gutter.evaluate((el) => el.getBoundingClientRect().left)).toBeCloseTo(left, 0);

  const resize = page.getByRole("separator", { name: "调整右侧工作区宽度" });
  const dock = page.getByRole("complementary", { name: "工作区文件" });
  const width = () => dock.evaluate((el) => Math.round(el.getBoundingClientRect().width));
  const maximum = Number(await resize.getAttribute("aria-valuemax"));
  await resize.press("End");
  await expect.poll(width).toBe(maximum);
  await page.setViewportSize({ width: 1100, height: 720 });
  await expect.poll(width).toBeLessThan(maximum);
  const constrained = await width();
  await expect(resize).toHaveAttribute("aria-valuemax", String(constrained));
  await expect(resize).toHaveAttribute("aria-valuenow", String(constrained));
  await page.setViewportSize({ width: 1280, height: 720 });
  await expect.poll(width).toBe(maximum);
  await page.setViewportSize({ width: 1100, height: 720 });
  await expect(resize).toHaveAttribute("aria-valuenow", String(constrained));
  await resize.press("ArrowRight");
  await expect.poll(width).toBe(constrained - 16);
  const sidebar = page.getByRole("separator", { name: "调整侧栏宽度" });
  await sidebar.press("End");
  await expect(sidebar).toHaveAttribute("aria-valuenow", "420");
  await page.setViewportSize({ width: 1000, height: 720 });
  await expect(resize).toBeHidden();
  await openFiles(page);
  const dialog = page.getByRole("dialog", { name: "工作区文件" });
  await expect(dialog).toBeVisible();
  await withinViewport(dialog, page);
  await expect(dialog.getByRole("button", { name: "关闭文件面板" })).toBeFocused();
});

test("long file and proposal diff keep actions visible in a laptop window", async ({ page }, info) => {
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await page.setViewportSize({ width: 1280, height: 720 });
  const original = "# Setup\n\nnpm ci\n" + "Example line\n".repeat(80);
  await writeFile(join(metadata().workspace, "review-layout.md"), original);
  await connect(page);
  await importProject(page);
  await submitRead(page);
  await openFiles(page);
  await page.getByRole("button", { name: /^review-layout\.md/u }).click();
  await expect(page.locator(".explorer-file-lines")).toContainText("npm ci");
  const resize = page.getByRole("separator", { name: "调整右侧工作区宽度" });
  await expect(resize).toHaveAttribute("aria-valuenow", "488");
  // A burst of key presses can arrive before the first IndexedDB write commits.
  const release = await holdWorkspaceWrites(page);
  try {
    for (let step = 0; step < 3; step++) await resize.press("ArrowRight");
  } finally {
    await release();
  }
  await expect(resize).toHaveAttribute("aria-valuenow", "440");
  const reader = page.locator(".explorer-file-lines");
  await expect.poll(() => reader.evaluate((el) => el.scrollHeight > el.clientHeight)).toBe(true);
  await reader.evaluate((el) => { el.scrollTop = el.scrollHeight; });
  const receivesClick = (button: Locator) => button.evaluate((el) => {
    const { x, y, width, height } = el.getBoundingClientRect();
    return el.contains(document.elementFromPoint(x + width / 2, y + height / 2));
  });
  for (const name of ["附加证据", "编辑提案"]) {
    await expect.soft.poll(() => receivesClick(page.getByRole("button", { name, exact: true })), { timeout: 2000, message: name }).toBe(true);
  }
  const sidebar = page.getByRole("separator", { name: "调整侧栏宽度" });
  await expect(sidebar).toHaveAttribute("aria-valuenow", "248");
  await sidebar.press("ArrowRight");
  await expect(sidebar).toHaveAttribute("aria-valuenow", "260");
  await sidebar.press("Enter");
  await expect(sidebar).toHaveAttribute("aria-valuenow", "248");
  await expect(page.getByRole("button", { name: "审阅改动" })).toBeInViewport();
  await page.getByRole("button", { name: "进入完整视图" }).click();
  await page.getByRole("button", { name: "编辑提案" }).click();
  const editor = page.getByRole("region", { name: "编辑 review-layout.md 的提案" });
  await editor.getByRole("textbox", { name: "Editor content" }).focus();
  await page.keyboard.press("ControlOrMeta+A");
  await page.keyboard.insertText(original.replace("npm ci", "npm install\nnpm test"));
  await expect(editor.getByText("草稿已保存在本机")).toBeVisible();
  const diff = editor.getByRole("button", { name: "差异" });
  await expect.soft.poll(() => receivesClick(diff), { timeout: 1500 }).toBe(true);
  await diff.press("Enter");
  for (const theme of ["light", "dark"] as const) {
    await page.emulateMedia({ colorScheme: theme });
    await expect(page.locator("html")).toHaveAttribute("data-universal-code-theme", theme);
    await expect(editor.locator(".line-insert").first()).toBeVisible();
    for (const kind of ["insert", "delete"]) {
      for (const part of ["line", "char"]) {
        const mark = editor.locator(`.${part}-${kind}`).first();
        await expect.soft(mark).not.toHaveCSS("background-color", "rgba(0, 0, 0, 0)", { timeout: 1000 });
      }
      const sign = editor.locator(`.${kind}-sign`).first();
      expect.soft(await sign.evaluate((el) => getComputedStyle(el, "::before").content)).not.toBe("none");
    }
    const submit = editor.getByRole("button", { name: "提交审阅" });
    await expect(submit).toBeEnabled();
    await expect.soft(submit).toBeInViewport({ ratio: 1, timeout: 1000 });
    await expect.soft.poll(() => receivesClick(submit), { timeout: 1000 }).toBe(true);
    await page.screenshot({ path: info.outputPath(`proposal-${theme}.png`), animations: "disabled" });
  }
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByRole("button", { name: "显示侧栏" })).toBeVisible();
  await openFiles(page);
  const reopen = page.getByRole("button", { name: "编辑提案", exact: true });
  await expect(reopen.or(editor)).toBeVisible();
  if (!await editor.isVisible()) await reopen.click();
  const close = editor.getByRole("button", { name: "关闭文件提案编辑器" });
  await expect(close).toBeInViewport({ ratio: 1 });
  const modes = (await editor.getByRole("group", { name: "编辑器模式" }).boundingBox())!;
  const closeBox = (await close.boundingBox())!;
  expect(closeBox.y + closeBox.height / 2).toBeCloseTo(modes.y + modes.height / 2, 0);
  expect(closeBox.x).toBeGreaterThan(modes.x + modes.width);
  await expect.poll(() => receivesClick(close)).toBe(true);
  // Narrowing and then reopening the drawer unmounts the previous diff editor.
  expect(errors).toEqual([]);
});

async function keepDraft(page: Page) {
  const dialog = page.getByRole("dialog", { name: "处理未提交的文件修改", exact: true });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole("button", { name: "继续编辑", exact: true })).toBeFocused();
  await dialog.getByRole("button", { name: "保留草稿", exact: true }).click();
  await expect(dialog).toBeHidden();
}

async function closeFilesKeepingDraft(page: Page) {
  await page.getByRole("button", { name: "关闭文件面板", exact: true }).click();
  await keepDraft(page);
  // The guard disappears before the workspace transaction commits. The toolbar
  // then moves with the dock until the closing transition finishes.
  const files = page.getByRole("button", { name: "工作区文件", exact: true });
  await expect(files).toHaveAttribute("aria-pressed", "false");
  await expect(page.locator(".v2-workbench-slot")).toBeHidden();
}

test("manual file draft survives file switches, panel close and a browser reload", async ({ page }, info) => {
  const timings: Timing[] = [];
  try {
    await connect(page);
    await importProject(page);
    await submitRead(page);
    const original = await readFile(join(metadata().workspace, "README.md"), "utf8");
    const marker = "Journey unsent local edit survives navigation";
    await measure(timings, "open-file-editor", async () => { await openFiles(page); await editReadme(page); });
    const editor = page.getByRole("region", { name: "编辑 README.md 的提案", exact: true });
    await editor.getByRole("textbox", { name: "Editor content", exact: true }).focus();
    await expect(editor.getByRole("textbox", { name: "Editor content", exact: true })).toBeFocused();
    await page.keyboard.press("ControlOrMeta+A");
    await page.keyboard.insertText(`${original}\n${marker}\n`);
    await expect(editor.locator(".view-lines")).toContainText(marker);
    await measure(timings, "switch-file-with-draft", async () => {
      await page.getByRole("button", { name: "打开上级目录", exact: true }).click();
      await keepDraft(page);
      await page.locator(".v2-file-drawer").getByRole("button", { name: /^notes\.txt/u }).click();
      await expect(page.locator(".explorer-file-lines")).toContainText("JOURNEY_CHILD_PROOF_2026");
      await page.getByRole("button", { name: "打开上级目录", exact: true }).click();
      await editReadme(page);
      await expect(editor.locator(".view-lines")).toContainText(marker);
    });
    await measure(timings, "close-and-reopen-file-draft", async () => {
      await closeFilesKeepingDraft(page);
      await openFiles(page);
      await editReadme(page);
      await expect(editor.locator(".view-lines")).toContainText(marker);
    });
    await closeFilesKeepingDraft(page);
    await page.reload();
    await reconnect(page);
    await narrowConversation(page);
    await measure(timings, "restore-file-draft-after-reload", async () => {
      await openFiles(page);
      await editReadme(page);
      await expect(editor.locator(".view-lines")).toContainText(marker);
    });
    expect(await readFile(join(metadata().workspace, "README.md"), "utf8")).toBe(original);
    await withinViewport(page.locator(".v2-file-drawer"), page);
    await withinViewport(page.getByRole("button", { name: "关闭文件面板", exact: true }), page);
    await closeFilesKeepingDraft(page);
  } finally { await record(timings, info); }
});

test("thread records return through one browser Back step per page", async ({ page }, info) => {
  await connect(page);
  await importProject(page);
  await submitRead(page);
  const conversationURL = page.url();
  await page.getByRole("button", { name: "对话操作", exact: true }).press("Enter");
  await page.getByRole("menuitem", { name: "执行记录", exact: true }).press("Enter");
  await expect(page.getByRole("tab", { name: "执行记录", exact: true })).toBeFocused();
  // The first return gives the records tab its explicit route. Reopening the
  // resource must then reuse that parent instead of duplicating its entry.
  for (let visit = 0; visit < 2; visit++) {
    await page.getByRole("button", { name: "执行记录选项", exact: true }).click();
    await page.getByRole("menuitem", { name: "运行与工具", exact: true }).click();
    await expect(page).toHaveURL(/\/runs\/[^/]+$/u);
    await page.getByRole("button", { name: "返回对话", exact: true }).click();
    await expect(page).toHaveURL(`${conversationURL}/records`);
  }
  await page.goBack();
  await expect(page).toHaveURL(conversationURL);
  await expect(page.locator(".v2-conversation-scroll").getByText("Read README.md: JOURNEY_FILE_PROOF_2026", { exact: true })).toBeVisible();
  const screenshot = info.outputPath("one-back-conversation.png");
  await page.screenshot({ path: screenshot });
  await info.attach("one-back-conversation", { path: screenshot, contentType: "image/png" });
});

test("an approved child runs continuously and the main conversation receives its summary", async ({ page }, info) => {
  const timings: Timing[] = [];
  try {
    await connect(page);
    await importProject(page);
    await page.getByRole("textbox", { name: "开始新对话" }).fill(
      "JOURNEY_CHILD: Delegate reading notes.txt to a child, run it continuously, and summarize the finished report.");
    await page.getByRole("button", { name: "发送消息", exact: true }).click();
    await expect(page.getByRole("textbox", { name: "继续对话" })).toBeVisible();
    const conversationURL = page.url();
    await page.getByRole("button", { name: "对话操作", exact: true }).click();
    await page.getByRole("menuitem", { name: "执行记录", exact: true }).click();
    await page.getByRole("button", { name: "执行记录选项", exact: true }).click();
    await page.getByRole("menuitem", { name: "运行与工具", exact: true }).click();
    await page.getByRole("button", { name: "高级诊断", exact: true }).click();
    await page.getByRole("tab", { name: "子任务与交付", exact: true }).click();
    await page.getByRole("button", { name: "批准", exact: true }).click();
    await page.getByRole("button", { name: "准入子任务", exact: true }).click();
    await expect(page.getByText(/^admitted(?: · .*)?$/u)).toBeVisible();
    await page.getByRole("tab", { name: "子智能体", exact: true }).click();
    await measure(timings, "child-continuation-to-parent-summary", async () => {
      await page.getByRole("button", { name: "连续运行并汇总", exact: true }).click();
      await expect(page.getByText("主会话已汇总", { exact: true })).toBeVisible({ timeout: 30_000 });
    });
    await expect(page.getByText("子代理已完成", { exact: true })).toBeVisible();
    await expect(page.getByText("2 轮子代理执行", { exact: true })).toBeVisible();
    await page.getByRole("link", { name: "查看主会话", exact: true }).click();
    await expect(page).toHaveURL(conversationURL);
    await expect(page.locator(".v2-conversation-scroll").getByText(
      "Child completed; main conversation summary: JOURNEY_CHILD_PROOF_2026", { exact: true })).toBeVisible();
    await expect(page.getByRole("textbox", { name: "继续对话" })).toBeEnabled();
    await info.attach("main-conversation-child-summary", { body: await page.screenshot(), contentType: "image/png" });
  } finally { await record(timings, info); }
});
