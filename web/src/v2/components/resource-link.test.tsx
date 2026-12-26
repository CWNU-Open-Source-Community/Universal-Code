import type { ReactElement } from "react";
import type { RenderOptions } from "@testing-library/react";
import { LocaleProvider } from "../../lib/locale";
import { act, cleanup, fireEvent, render as renderComponent, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { APIClient } from "../../api/client";
import type { NarrativeEntry } from "../projection/narrative";
import { installDesktopNavigationGuard } from "../../lib/desktop-navigation";
import { parseProjectFileLink, webURL } from "../../lib/chat-resources";
import { V2Narrative } from "./narrative";
import { V2FileAttachments } from "./file-input";
import type { WorkspaceFileAttachment } from "../../api/file-attachments";

function native() {
  const bridge = {
    Bootstrap: vi.fn(async () => ({})), InstallSkillPackage: vi.fn(async () => ({})), SelectSkillPackage: vi.fn(async () => ({})), PreviewSkillPackage: vi.fn(async () => ({})),
    OpenExternalURL: vi.fn(async () => undefined), ChatResourceAction: vi.fn(async () => "done"),
    ReadChatResource: vi.fn(async () => ({ version: "desktop_chat_resource.v1", name: "report.md", path: "D:/project/report.md", relative_path: "report.md", mime_type: "text/markdown", data_base64: btoa("# done") })),
    PreviewExternalURL: vi.fn(async (url: string) => ({ url, title: "SignPath Foundation", description: "Free code signing", image: "" })),
    SaveExternalURL: vi.fn(async () => "done"),
  };
  window.go = { desktop: { DesktopBridge: bridge } }; return bridge;
}
function messages(content: string, openFile = vi.fn()) {
  const entries: NarrativeEntry[] = [
    { kind: "user", id: "question", text: content, createdAt: "", provisional: false },
    { kind: "assistant", id: "answer", text: content, createdAt: "", runId: "historical-run", provisional: false },
  ];
  const query = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={query}><div className="v2-shell"><V2Narrative client={{} as APIClient} entries={entries} threadID="thread" workspaceID="workspace" onOpenFile={openFile} /></div></QueryClientProvider>);
  return openFile;
}
afterEach(() => { cleanup(); delete window.go; vi.restoreAllMocks(); vi.unstubAllGlobals(); });

it("opens a delivered file in its recorded run with literal percent and hash characters", async () => {
  const openFile = vi.fn();
  const path = "reports/预算 50% #1.md";
  const query = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={query}><V2Narrative client={{} as APIClient} threadID="thread" workspaceID="workspace" onOpenFile={openFile}
    entries={[{ kind: "files", id: "delivered", runId: "historical-run", createdAt: "", files: [path] }]} /></QueryClientProvider>);
  fireEvent.click(screen.getByRole("link", { name: /预算 50% #1/ }));
  await waitFor(() => expect(openFile).toHaveBeenCalledWith(expect.objectContaining({ path, runID: "historical-run" })));
});

it("keeps both delivery views behind the recorded Run's desktop authorization", async () => {
  const bridge = native();
  bridge.ReadChatResource.mockRejectedValue(new Error("File must be inside this workspace"));
  const open = vi.fn();
  render(<QueryClientProvider client={new QueryClient()}>
    <V2Narrative client={{} as APIClient} threadID="thread" workspaceID="workspace" onOpenFile={open}
      entries={[{ kind: "files", id: "delivered", runId: "historical-run", createdAt: "", files: ["site/index.html"] }]} />
  </QueryClientProvider>);
  const link = screen.getByRole("link", { name: "site/index.html" });
  const source = screen.getByRole("button", { name: "查看源码" });
  expect(source).toHaveAccessibleDescription("site/index.html");
  for (const trigger of [link, source]) {
    fireEvent.click(trigger);
    expect(await screen.findByRole("alert")).toHaveTextContent("此路径不在这条消息的工作区内");
    expect(bridge.ReadChatResource).toHaveBeenLastCalledWith(expect.objectContaining({
      workspace_id: "workspace", run_id: "historical-run", path: "site/index.html",
    }));
  }
  expect(bridge.ReadChatResource).toHaveBeenCalledTimes(2);
  expect(open).not.toHaveBeenCalled();
  expect(document.querySelector("iframe")).toBeNull();
});

it("does not offer a workspace preview for a delivery outside the workspace", () => {
  render(<QueryClientProvider client={new QueryClient()}>
    <V2Narrative client={{} as APIClient} threadID="thread" onOpenFile={vi.fn()}
      entries={[{ kind: "files", id: "delivered", runId: "run", createdAt: "", files: ["../private.html"] }]} />
  </QueryClientProvider>);
  expect(screen.getByText("private.html")).toBeVisible();
  expect(screen.queryByRole("link")).toBeNull();
  expect(screen.queryByRole("button", { name: "查看源码" })).toBeNull();
});

it("keeps delivery hover and focus local while retaining the keyboard file menu", () => {
  const bridge = native();
  render(<QueryClientProvider client={new QueryClient()}>
    <V2Narrative client={{} as APIClient} threadID="thread" workspaceID="workspace" onOpenFile={vi.fn()}
      entries={[{ kind: "files", id: "files", runId: "run", createdAt: "", files: ["notes/report.md"] }]} />
  </QueryClientProvider>);
  const link = screen.getByRole("link", { name: "notes/report.md" });
  expect(link).not.toHaveAttribute("title");
  vi.useFakeTimers();
  try {
    fireEvent.mouseEnter(link);
    fireEvent.focus(link);
    act(() => vi.advanceTimersByTime(500));
    expect(screen.queryByRole("tooltip")).toBeNull();
    expect(bridge.ReadChatResource).not.toHaveBeenCalled();
  } finally { vi.useRealTimers(); }
  fireEvent.keyDown(link, { shiftKey: true, key: "F10" });
  expect(screen.getByRole("menuitem", { name: "打开文件" })).toBeVisible();
});

it.each(["demo.html", "report.SVG"])("opens %s through the Run-bound explorer after native authorization", async (path) => {
  const bridge = native();
  bridge.ReadChatResource.mockResolvedValue({ version: "desktop_chat_resource.v1", name: path, relative_path: path,
    path: `D:/project/${path}`, mime_type: "text/html", data_base64: btoa("<script></script>") });
  const openFile = messages(`[查看成品](./${path})`);
  fireEvent.click(screen.getAllByRole("link", { name: "查看成品" })[1]);
  await waitFor(() => expect(openFile).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ path, runID: "historical-run" })));
  expect(bridge.ReadChatResource).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ path, run_id: "historical-run", workspace_id: "workspace" }));
  expect(bridge.ChatResourceAction).not.toHaveBeenCalled();
  expect(bridge.OpenExternalURL).not.toHaveBeenCalled();
});

it("requires the desktop bridge to authorize an absolute HTML path", async () => {
  const bridge = native();
  bridge.ReadChatResource.mockRejectedValueOnce(new Error("File must be inside this workspace"));
  const openFile = messages("[查看成品](file:///D:/private/demo.html)");
  fireEvent.click(screen.getAllByRole("link", { name: "查看成品" })[1]);
  expect(await screen.findByRole("alert")).toHaveTextContent("此路径不在这条消息的工作区内");
  expect(openFile).not.toHaveBeenCalled();
});

it("opens both user and Agent web links through the desktop browser while retaining navigation protection", async () => {
  const bridge = native(), remove = installDesktopNavigationGuard();
  try {
    messages("[签名服务](https://signpath.org/)");
    for (const link of screen.getAllByRole("link", { name: "签名服务" })) fireEvent.click(link);
    await waitFor(() => expect(bridge.OpenExternalURL).toHaveBeenCalledTimes(2));
    expect(bridge.OpenExternalURL).toHaveBeenCalledWith("https://signpath.org/");
    expect(window.open("https://example.com/")).toBeNull();
  } finally { remove(); }
});

it.each([
  { href: "docs/C%23/guide.md#L7", path: "docs/C#/guide.md", line: 7 },
  { href: "docs/notes%23L2", path: "docs/notes#L2", line: undefined },
  { href: "docs/notes%23L2#L9-L11", path: "docs/notes#L2", line: 9 },
  { href: "docs/notes#L2", path: "docs/notes", line: 2 },
])("opens the exact Markdown file and line for $href in both chat roles", async ({ href, path, line }) => {
  const bridge = native();
  bridge.ReadChatResource.mockResolvedValue({ version: "desktop_chat_resource.v1", name: path.split("/").pop()!,
    relative_path: path, path: `D:/project/${path}`, mime_type: "text/plain", data_base64: btoa("notes") });
  const open = messages(`[Project notes](${href})`);
  const links = screen.getAllByRole("link", { name: "Project notes" });
  expect(links).toHaveLength(2);
  for (const [index, link] of links.entries()) {
    fireEvent.click(link);
    const runID = index === 0 ? undefined : "historical-run";
    await waitFor(() => expect(open).toHaveBeenCalledTimes(index + 1));
    expect(bridge.ReadChatResource).toHaveBeenNthCalledWith(index + 1, expect.objectContaining({ workspace_id: "workspace", path, run_id: runID }));
    expect(open).toHaveBeenNthCalledWith(index + 1, expect.objectContaining({ path, line, runID }));
  }
});

it("keeps opaque filenames separate from explicit source locations", () => {
  expect(parseProjectFileLink("docs/50%25%20%23%E4%BE%8B.md:8:3")).toEqual({ path: "docs/50% #例.md", line: 8 });
  expect(parseProjectFileLink("docs/notes%2523L2")).toEqual({ path: "docs/notes%23L2", line: undefined });
  expect(parseProjectFileLink("docs/notes#L%32")).toEqual({ path: "docs/notes", line: 2 });
  expect(parseProjectFileLink("docs/notes.md#chapter")).toBeNull();
});

it("keeps root-level file:line links working under the desktop guard and resolves the exact run", async () => {
  const bridge = native(), remove = installDesktopNavigationGuard();
  try {
    const open = messages("[查看报告](report.md:42)");
    fireEvent.click(screen.getAllByRole("link", { name: "查看报告" })[1]);
    await waitFor(() => expect(open).toHaveBeenCalledWith(expect.objectContaining({ path: "report.md", line: 42, runID: "historical-run" })));
    expect(bridge.ReadChatResource).toHaveBeenCalledWith(expect.objectContaining({ workspace_id: "workspace", run_id: "historical-run", path: "report.md" }));
    expect(bridge.OpenExternalURL).not.toHaveBeenCalled();
  } finally { remove(); }
});

it.each([
  ["click", "report.PDF"],
  ["menu", "slides.pptx"],
  ["click", "archive.zip"],
  ["menu", "archive.7z"],
])("opens %s %s in the native app without requiring preview bytes", async (entry, path) => {
  const bridge = native();
  bridge.ReadChatResource.mockRejectedValue(new Error("File actions support files up to 5 MiB"));
  const open = messages(`[打开交付文件](${path})`);
  const links = screen.getAllByRole("link", { name: "打开交付文件" });
  for (const link of links) {
    if (entry === "menu") {
      fireEvent.contextMenu(link);
      fireEvent.click(screen.getByRole("menuitem", { name: "打开文件" }));
    } else fireEvent.click(link);
  }
  await waitFor(() => expect(bridge.ChatResourceAction).toHaveBeenCalledTimes(2));
  expect(bridge.ChatResourceAction).toHaveBeenCalledWith({ version: "desktop_chat_resource.v1", workspace_id: "workspace", run_id: undefined, path, action: "open" });
  expect(bridge.ChatResourceAction).toHaveBeenCalledWith({ version: "desktop_chat_resource.v1", workspace_id: "workspace", run_id: "historical-run", path, action: "open" });
  expect(bridge.ReadChatResource).not.toHaveBeenCalled();
  expect(open).not.toHaveBeenCalled();
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
});

it.each(["click", "menu"])("reports native document opening failures from %s without falling back to the text viewer", async (entry) => {
  const bridge = native();
  bridge.ChatResourceAction.mockRejectedValue(new Error("Could not launch PDF viewer"));
  const open = messages("[报告](report.pdf)");
  const link = screen.getAllByRole("link", { name: "报告" })[1];
  if (entry === "menu") {
    fireEvent.contextMenu(link);
    fireEvent.click(screen.getByRole("menuitem", { name: "打开文件" }));
  } else fireEvent.click(link);
  expect(await screen.findByRole("alert")).toHaveTextContent("Could not launch PDF viewer");
  expect(open).not.toHaveBeenCalled();
  expect(bridge.ReadChatResource).not.toHaveBeenCalled();
});

it.each(["notes.txt", "result.png", "unknown.bin"])("retains bounded preview reads for %s", async (path) => {
  const bridge = native();
  bridge.ReadChatResource.mockRejectedValue(new Error("File actions support files up to 5 MiB"));
  const open = messages(`[查看文件](${path})`);
  fireEvent.click(screen.getAllByRole("link", { name: "查看文件" })[1]);
  expect(await screen.findByRole("alert")).toHaveTextContent("File actions support files up to 5 MiB");
  expect(bridge.ReadChatResource).toHaveBeenCalledWith({ version: "desktop_chat_resource.v1", workspace_id: "workspace", run_id: "historical-run", path });
  expect(bridge.ChatResourceAction).not.toHaveBeenCalled();
  expect(open).not.toHaveBeenCalled();
});

it("preserves descriptive Markdown labels and shortens bare URLs and inline file paths", () => {
  messages("[前端 CI 已通过](https://github.com/org/repo/pull/405)\n\nhttps://github.com/org/repo/pull/405\n\n`web/src/styles.css:598`\n\n`1.0`\n\n```sh\ncat web/src/styles.css\n```");
  expect(screen.getAllByRole("link", { name: "前端 CI 已通过" })).toHaveLength(2);
  expect(screen.getAllByRole("link", { name: "PR #405" })).toHaveLength(2);
  expect(screen.getAllByRole("link", { name: "styles.css (line 598)" })).toHaveLength(2);
  expect(document.querySelector("pre a")).toBeNull();
  expect(screen.queryByRole("link", { name: "1.0" })).not.toBeInTheDocument();
});

it("keeps an absolute code example distinct from the delivered relative file link", async () => {
  const bridge = native();
  const example = "/home/xxx/clawd/ws-demo/pelican-bicycle.html";
  messages(`[pelican-bicycle.html](pelican-bicycle.html)\n\n我之所以没给你形如 \`${example}\` 的绝对路径，是因为它只是示例。`);
  const links = screen.getAllByRole("link", { name: "pelican-bicycle.html" });
  expect(links).toHaveLength(2);
  for (const code of screen.getAllByText(example, { exact: true })) {
    expect(code.tagName).toBe("CODE");
    expect(code.closest("a")).toBeNull();
  }
  fireEvent.contextMenu(links[1]);
  fireEvent.click(screen.getByRole("menuitem", { name: "在资源管理器中显示" }));
  await waitFor(() => expect(bridge.ChatResourceAction).toHaveBeenCalledWith({ version: "desktop_chat_resource.v1", workspace_id: "workspace", run_id: "historical-run", path: "pelican-bicycle.html", action: "reveal" }));
  expect(bridge.ChatResourceAction).toHaveBeenCalledTimes(1);
});

it("opens and reveals the plain delivered filename before its Chinese parenthetical details", async () => {
  const bridge = native();
  bridge.ReadChatResource.mockResolvedValue({ version: "desktop_chat_resource.v1", name: "pelican-bicycle.html",
    path: "D:/project/pelican-bicycle.html", relative_path: "pelican-bicycle.html", mime_type: "text/html", data_base64: btoa("<!doctype html><title>Pelican</title>") });
  const sentence = "页面已完成并写入工作区： pelican-bicycle.html（341 行，包含 SVG 和交互）。";
  const open = messages(sentence);
  const links = screen.getAllByRole("link", { name: "pelican-bicycle.html" });
  expect(links).toHaveLength(2);
  expect(links[1]).toHaveClass("v2-file-link");
  expect(links[1].closest("p")).toHaveTextContent(sentence);
  fireEvent.click(links[1]);
  await waitFor(() => expect(open).toHaveBeenCalledWith(expect.objectContaining({ path: "pelican-bicycle.html", runID: "historical-run" })));
  expect(bridge.ReadChatResource).toHaveBeenCalledWith({ version: "desktop_chat_resource.v1", workspace_id: "workspace", run_id: "historical-run", path: "pelican-bicycle.html" });
  fireEvent.contextMenu(links[1]);
  fireEvent.click(screen.getByRole("menuitem", { name: "在资源管理器中显示" }));
  await waitFor(() => expect(bridge.ChatResourceAction).toHaveBeenCalledWith({ version: "desktop_chat_resource.v1", workspace_id: "workspace", run_id: "historical-run", path: "pelican-bicycle.html", action: "reveal" }));
  expect(bridge.OpenExternalURL).not.toHaveBeenCalled();
});

it("recognizes prose file punctuation without turning domains, versions or API names into files", () => {
  messages("交付：pelican-bicycle.html（341 行）。另见 (src/index.ts:42), README.md。网站 example.com、nodejs.org、example.dev；版本 v1.2.3、1.0；API React.createElement。\n\n```text\npelican-bicycle.html（341 行）\n```");
  expect(screen.getAllByRole("link", { name: "pelican-bicycle.html" })).toHaveLength(2);
  expect(screen.getAllByRole("link", { name: "index.ts (line 42)" })).toHaveLength(2);
  expect(screen.getAllByRole("link", { name: "README.md" })).toHaveLength(2);
  expect(document.querySelector("pre a")).toBeNull();
  expect(document.querySelectorAll(".v2-file-link")).toHaveLength(6);
});

it("keeps external prose paths complete and refuses workspace escapes without redirecting by basename", async () => {
  const bridge = native();
  bridge.ChatResourceAction.mockRejectedValueOnce(new Error("File must be inside this workspace"));
  const external = "/home/xxx/clawd/ws-demo/pelican-bicycle.html";
  const windows = "D:\\other\\pelican-bicycle.html";
  const open = messages(`示例：${external}（绝对路径）。另一台机器：${windows}。越界：../pelican-bicycle.html。代码示例：\`${external}\`。`);
  expect(screen.queryByRole("link", { name: "pelican-bicycle.html" })).not.toBeInTheDocument();
  expect(screen.queryByRole("link", { name: "../pelican-bicycle.html" })).not.toBeInTheDocument();
  const windowsLinks = screen.getAllByRole("link", { name: windows });
  expect(windowsLinks).toHaveLength(2);
  expect(windowsLinks[1]).toHaveAttribute("title", "D:/other/pelican-bicycle.html");
  const links = screen.getAllByRole("link", { name: external });
  expect(links).toHaveLength(2);
  fireEvent.contextMenu(links[1]);
  fireEvent.click(screen.getByRole("menuitem", { name: "在资源管理器中显示" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("此路径不在这条消息的工作区内");
  expect(bridge.ChatResourceAction).toHaveBeenCalledWith(expect.objectContaining({ path: external, action: "reveal" }));
  expect(bridge.ChatResourceAction).toHaveBeenCalledTimes(1);
  expect(bridge.ReadChatResource).not.toHaveBeenCalled();
  expect(open).not.toHaveBeenCalled();
});

it.each(["C:/project/pelican-bicycle.html", "C:\\project\\pelican-bicycle.html", "/Users/me/project/pelican-bicycle.html"])("preserves absolute inline code literally: %s", (path) => {
  native(); messages(`说明中的 \`${path}\`。`);
  expect(screen.queryByRole("link")).not.toBeInTheDocument();
  for (const code of screen.getAllByText(path, { exact: true })) expect(code.tagName).toBe("CODE");
});

it("retains complete bare absolute paths and author labels on explicit Markdown links", () => {
  native();
  messages("/home/other/pelican-bicycle.html\n\n[作者的文件标签](/home/other/pelican-bicycle.html)");
  expect(screen.getAllByRole("link", { name: "/home/other/pelican-bicycle.html" })).toHaveLength(2);
  expect(screen.getAllByRole("link", { name: "作者的文件标签" })).toHaveLength(2);
  expect(screen.queryByRole("link", { name: "pelican-bicycle.html" })).not.toBeInTheDocument();
});

it("shows a localized, dismissible workspace error outside the message paragraph", async () => {
  const bridge = native();
  bridge.ChatResourceAction.mockRejectedValueOnce(new Error("File must be inside this workspace"));
  messages("前文[查看文件](/home/other/pelican-bicycle.html)后文。");
  const link = screen.getAllByRole("link", { name: "查看文件" })[1];
  const paragraph = link.closest("p")!;
  const originalText = paragraph.textContent;
  fireEvent.contextMenu(link);
  fireEvent.click(screen.getByRole("menuitem", { name: "在资源管理器中显示" }));
  const notice = await screen.findByRole("alert");
  expect(notice).toHaveTextContent("此路径不在这条消息的工作区内");
  expect(notice).not.toHaveTextContent("File must be inside");
  expect(notice).toHaveClass("v2-resource-notice");
  expect(paragraph).not.toContainElement(notice);
  expect(paragraph.textContent).toBe(originalText);
  expect(bridge.ChatResourceAction).toHaveBeenCalledWith(expect.objectContaining({ run_id: "historical-run", path: "/home/other/pelican-bicycle.html", action: "reveal" }));
  fireEvent.click(screen.getByRole("button", { name: "关闭" }));
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  expect(link).toHaveFocus();
});

it("renders generated images from the historical workspace and opens their copyable viewer", async () => {
  const bridge = native();
  bridge.ReadChatResource.mockResolvedValue({ version: "desktop_chat_resource.v1", name: "result.png", path: "D:/project/result.png", relative_path: "result.png", mime_type: "image/png", data_base64: "aW1hZ2U=" });
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 12, height: 8, close: vi.fn() })));
  vi.stubGlobal("URL", class extends URL { static createObjectURL() { return "blob:generated-image"; } static revokeObjectURL() {} });
  messages("![生成的图片](result.png)");
  await waitFor(() => expect(screen.getAllByRole("img", { name: "生成的图片" })).toHaveLength(2));
  const images = screen.getAllByRole("img", { name: "生成的图片" });
  expect(images[1]).toHaveAttribute("src", "data:image/png;base64,aW1hZ2U=");
  fireEvent.click(images[1]);
  await screen.findByRole("dialog", { name: "图片预览 result.png" });
  expect(screen.getByRole("button", { name: "复制图片" })).toBeEnabled();
  expect(bridge.ReadChatResource).toHaveBeenCalledWith(expect.objectContaining({ workspace_id: "workspace", run_id: "historical-run", path: "result.png" }));
});

it("loads a hover preview on demand and offers browser, copy and save operations", async () => {
  const bridge = native(); messages("[SignPath](https://signpath.org/)");
  expect(bridge.PreviewExternalURL).not.toHaveBeenCalled();
  const link = screen.getAllByRole("link", { name: "SignPath" })[0]; fireEvent.mouseEnter(link);
  await screen.findByText("SignPath Foundation");
  expect(screen.getByRole("dialog", { name: "链接预览" })).toHaveTextContent("signpath.org");
  fireEvent.contextMenu(link, { clientX: 500, clientY: 700 });
  expect(screen.getByRole("menuitem", { name: "复制链接" })).toBeInTheDocument();
  expect(screen.getByRole("menuitem", { name: "链接另存为…" })).toBeInTheDocument();
  fireEvent.click(screen.getByRole("menuitem", { name: "在浏览器中打开" }));
  await waitFor(() => expect(bridge.OpenExternalURL).toHaveBeenCalledWith("https://signpath.org/"));
});

it("supports keyboard file menus and propagates native failures instead of claiming a copy", async () => {
  const bridge = native(); bridge.ChatResourceAction.mockRejectedValueOnce(new Error("Clipboard busy"));
  messages("[报告](report.md)");
  const link = screen.getAllByRole("link", { name: "报告" })[1];
  link.focus(); fireEvent.keyDown(link, { shiftKey: true, key: "F10" });
  expect(screen.getByRole("menuitem", { name: "打开方式…" })).toBeInTheDocument();
  expect(screen.getByRole("menuitem", { name: "复制文件内容" })).toBeInTheDocument();
  fireEvent.click(screen.getByRole("menuitem", { name: "复制文件" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Clipboard busy");
  expect(bridge.ChatResourceAction).toHaveBeenCalledWith(expect.objectContaining({ workspace_id: "workspace", run_id: "historical-run", path: "report.md", action: "copy_file" }));
  expect(screen.queryByText("已复制文件")).not.toBeInTheDocument();
});

it("shows the native size-limit message when copying file contents fails", async () => {
  const bridge = native();
  const message = "File actions support files up to 5 MiB";
  // Wails converts the formatter's JSON string into Error(message.error).
  bridge.ChatResourceAction.mockRejectedValueOnce(new Error(message));
  messages("[large.bin](large.bin)");
  fireEvent.contextMenu(screen.getAllByRole("link", { name: "large.bin" })[0]);
  fireEvent.click(screen.getByRole("menuitem", { name: "复制文件内容" }));
  expect(await screen.findByRole("alert")).toHaveTextContent(message);
  expect(bridge.ChatResourceAction).toHaveBeenCalledWith(expect.objectContaining({ path: "large.bin", action: "copy_content" }));
  expect(screen.queryByText("[object Object]")).not.toBeInTheDocument();
  expect(screen.queryByText("已复制文件内容")).not.toBeInTheDocument();
});

it("keeps the selected link action focused while the assistant continues streaming", () => {
  native();
  const query = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const content = (suffix: string) => <QueryClientProvider client={query}>
    <V2Narrative client={{} as APIClient} entries={[{
      kind: "assistant", id: "answer", text: `[报告](report.md)\n\n${suffix}`,
      createdAt: "", runId: "run", provisional: true,
    }]} threadID="thread" workspaceID="workspace" />
  </QueryClientProvider>;
  const view = render(content("正在检查。"));
  const link = screen.getByRole("link", { name: "报告" });
  fireEvent.keyDown(link, { shiftKey: true, key: "F10" });
  const first = screen.getByRole("menuitem", { name: "打开文件" });
  expect(first).toHaveFocus();
  fireEvent.keyDown(first, { key: "ArrowDown" });
  const selected = screen.getByRole("menuitem", { name: "在资源管理器中显示" });
  expect(selected).toHaveFocus();
  view.rerender(content("正在检查。已读取项目说明。"));
  expect(selected).toHaveFocus();
  fireEvent.keyDown(selected, { key: "Escape" });
  expect(screen.queryByRole("menu")).not.toBeInTheDocument();
  expect(link).toHaveFocus();
});

it("keeps a tall preview above its link in a short window so the link remains clickable", async () => {
  native(); vi.stubGlobal("innerHeight", 600);
  vi.spyOn(HTMLElement.prototype, "scrollHeight", "get").mockReturnValue(518);
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
    return this.getAttribute("role") === "dialog"
      ? { x: 20, y: 0, left: 20, right: 400, top: 0, bottom: 520, width: 380, height: 520, toJSON: () => ({}) }
      : { x: 20, y: 420, left: 20, right: 200, top: 420, bottom: 440, width: 180, height: 20, toJSON: () => ({}) };
  });
  messages("[SignPath](https://signpath.org/)");
  fireEvent.mouseEnter(screen.getAllByRole("link", { name: "SignPath" })[0]);
  const preview = await screen.findByRole("dialog", { name: "链接预览" });
  expect(preview).toHaveStyle({ top: "12px", maxHeight: "400px" });
  fireEvent.scroll(preview);
  expect(preview).toBeInTheDocument();
  fireEvent.scroll(document);
  expect(screen.queryByRole("dialog", { name: "链接预览" })).not.toBeInTheDocument();
});

it("copies a sent file using its stored attachment identity", async () => {
  const bridge = native();
  const file: WorkspaceFileAttachment = { id: "saved-file", workspace_id: "workspace", name: "notes.md", mime_type: "text/markdown", byte_size: 6, sha256: "a".repeat(64), readability: "text", text_bytes: 6, redacted: false };
  render(<V2FileAttachments client={{} as APIClient} attachments={[file]} />);
  fireEvent.click(screen.getByRole("button", { name: "复制文件 notes.md" }));
  await screen.findByText("已复制文件，可粘贴到输入框");
  expect(bridge.ChatResourceAction).toHaveBeenCalledWith({ version: "desktop_chat_resource.v1", workspace_id: "workspace", attachment_id: "saved-file", action: "copy_file" });
});

it("rejects executable URL schemes and preserves absolute local paths for native workspace validation", () => {
  for (const url of ["javascript:alert(1)", "data:text/html,test", "https://name:password@example.com", "https://example.com\\@evil.test/"]) expect(webURL(url)).toBeNull();
  expect(parseProjectFileLink("file:///D:/project/report.md#L12")).toEqual({ path: "D:/project/report.md", line: 12 });
  expect(parseProjectFileLink("/home/me/project/report.md:8")).toEqual({ path: "/home/me/project/report.md", line: 8 });
  expect(parseProjectFileLink("../outside.txt")).toBeNull();
  expect(parseProjectFileLink("vscode://open-file")).toBeNull();
});

it("keeps web links with line suffixes out of workspace file parsing", () => {
  expect(parseProjectFileLink("https://example.com/report.md:12")).toBeNull();
  expect(parseProjectFileLink("mailto:user@example.com:12")).toBeNull();
  expect(parseProjectFileLink("src/report.md:12")).toEqual({ path: "src/report.md", line: 12 });
  expect(parseProjectFileLink("C:/project/report.md:12")).toEqual({ path: "C:/project/report.md", line: 12 });
});

function render(ui: ReactElement, options?: RenderOptions) {
 localStorage.setItem("universal-code.locale.v1", "zh-CN");
 const Wrapper=options?.wrapper;
 return renderComponent(ui, {...options, wrapper: ({children}) => <LocaleProvider>{Wrapper ? <Wrapper>{children}</Wrapper> : children}</LocaleProvider>});
}
