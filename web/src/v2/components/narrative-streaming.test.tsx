import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import type { APIClient } from "../../api/client";
import type { NarrativeEntry } from "../projection/narrative";
import { V2Narrative } from "./narrative";

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

const client = {} as APIClient;
const assistant = (text: string, provisional = true): NarrativeEntry => ({
  id: "reply", kind: "assistant", text, createdAt: "", provisional, runId: "run-1",
  task: { id: "input-1", inputMessageID: "input-1", runId: "run-1", state: provisional ? "running" : "completed",
    finalMessageID: provisional ? undefined : "reply" },
});

it("highlights explicit languages without interpreting code as HTML or changing copied text", async () => {
  const writeText = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  const code = 'const html = "<img src=x onerror=alert(1)>";\n';
  const view = render(<V2Narrative client={client} entries={[assistant(`\`\`\`javascript\n${code}\`\`\``, false)]} threadID="thread" />);
  await waitFor(() => expect(view.container.querySelector(".hljs-keyword")).toHaveTextContent("const"));
  expect(view.container.querySelector("pre code")).toHaveTextContent(code.trim());
  expect(view.container.querySelector("img")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Copy code" }));
  await waitFor(() => expect(writeText).toHaveBeenCalledWith(code));
  view.rerender(<V2Narrative client={client} entries={[assistant("```unknown-format\n<literal>\n```", false)]} threadID="thread" />);
  expect(view.container.querySelector("pre")).toHaveTextContent("<literal>");
  expect(view.container.querySelector(".hljs-keyword")).toBeNull();
});

it("reveals only new appends and does not replay a loaded, corrected or completed reply", () => {
  const content = (text: string, provisional = true) =>
    <V2Narrative client={client} entries={[assistant(text, provisional)]} threadID="thread-1" />;
  const view = render(content("已读取说明。"));
  const reveal = () => view.container.querySelector(".v2-stream-reveal");
  expect(reveal()).toBeNull();
  view.rerender(content("已读取说明。开始修改。"));
  const first = reveal();
  expect(first).toHaveTextContent("开始修改。");
  view.rerender(content("已读取说明。开始修改。完成检查。"));
  expect(reveal()).toHaveTextContent("完成检查。");
  expect(reveal()).not.toBe(first);
  expect(view.container.querySelectorAll(".v2-stream-reveal")).toHaveLength(1);
  view.rerender(content("已更正。"));
  expect(reveal()).toBeNull();
  view.rerender(content("已更正。最终回复。", false));
  expect(reveal()).toBeNull();
  expect(screen.getByRole("button", { name: "Copy response" })).toBeInTheDocument();
});

it("opens unchanged Markdown links with the current file action and run", () => {
  const first = vi.fn();
  const next = vi.fn();
  const content = (runId: string, onOpenFile: typeof first) =>
    <V2Narrative client={client} threadID="thread" onOpenFile={onOpenFile}
      entries={[{ kind: "assistant", id: "reply", text: "[README.md](README.md:3)", runId, provisional: false, createdAt: "" }]} />;
  const view = render(content("run-1", first));
  const link = screen.getByRole("link", { name: "README.md" });
  view.rerender(content("run-1", next));
  fireEvent.click(link);
  expect(first).not.toHaveBeenCalled();
  expect(next).toHaveBeenLastCalledWith(expect.objectContaining({ path: "README.md", runID: "run-1" }));
  view.rerender(content("run-2", next));
  fireEvent.click(screen.getByRole("link", { name: "README.md" }));
  expect(next).toHaveBeenLastCalledWith(expect.objectContaining({ path: "README.md", runID: "run-2" }));
});

it("keeps Markdown emphasis and file links intact as unfinished markup closes", () => {
  const openFile = vi.fn();
  const content = (text: string) => <V2Narrative client={client} entries={[assistant(text)]}
    threadID="thread-1" onOpenFile={openFile} />;
  const view = render(content("已有 **加粗"));
  view.rerender(content("已有 **加粗**，查看 [README.md](README.md:3)。"));
  expect(view.container.querySelector("strong")).toHaveTextContent("加粗");
  expect(view.container.querySelector("strong .v2-stream-reveal")).toBeNull();
  fireEvent.click(screen.getByRole("link", { name: "README.md" }));
  expect(openFile).toHaveBeenCalledWith(expect.objectContaining({ path: "README.md", line: 3, runID: "run-1" }));
  const link = screen.getByRole("link", { name: "README.md" });
  view.rerender(content("已有 **加粗**，查看 [README.md](README.md:3)。继续。"));
  expect(screen.getByRole("link", { name: "README.md" })).toBe(link);
  expect(link.querySelector(".v2-stream-reveal")).toBeNull();
});

it("leaves code stable during streaming and copies the original code and reply", async () => {
  const writeText = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  const content = (text: string, provisional = true) =>
    <V2Narrative client={client} entries={[assistant(text, provisional)]} threadID="thread-1" />;
  const start = "说明。\n\n```ts\nconst one = 1;\n";
  const full = start + "const two = 2;\n```\n\n完成 👩‍💻 é。";
  const view = render(content(start));
  const code = view.container.querySelector("pre");
  view.rerender(content(full));
  expect(view.container.querySelector("pre")).toBe(code);
  expect(code?.querySelector(".v2-stream-reveal")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Copy code" }));
  await waitFor(() => expect(writeText).toHaveBeenLastCalledWith("const one = 1;\nconst two = 2;\n"));
  view.rerender(content(full, false));
  fireEvent.click(screen.getByRole("button", { name: "Copy response" }));
  await waitFor(() => expect(writeText).toHaveBeenLastCalledWith(full));
});

const codeBody = "    读取 行内示例 e\u0301\n".repeat(310) + "    最后一行\n";
const savedReply = { message_id: "reply", content: "```text\n" + codeBody + "```" };
const previewText = savedReply.content.slice(0, 4095) + "…";
const previewReply = { ...assistant(previewText, false), messageIDs: ["reply"],
  previewParts: [{ messageID: "reply", start: 0, end: previewText.length }] };

it("labels the visible code until the full Markdown loads on demand, including after a retry", async () => {
  const writeText = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  const get = vi.fn().mockRejectedValueOnce(new Error("Offline")).mockResolvedValueOnce(savedReply);
  render(<V2Narrative client={{ get } as unknown as APIClient} entries={[previewReply]} threadID="thread" />);
  fireEvent.click(screen.getByRole("button", { name: "Copy visible code" }));
  expect(await screen.findByRole("button", { name: "Visible code copied" })).toBeVisible();
  expect(writeText).toHaveBeenCalledExactlyOnceWith(expect.stringMatching(/…\n$/u));
  expect(get).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "View full reply" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Showing the preview");
  expect(screen.queryByRole("button", { name: "Copy code" })).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "View full reply" }));
  fireEvent.click(await screen.findByRole("button", { name: "Copy code" }));
  await waitFor(() => expect(writeText).toHaveBeenLastCalledWith(codeBody));
  expect(screen.queryByRole("alert")).toBeNull();
});

it("discards a late expansion when switching threads with the same row identity", async () => {
  let finish!: () => void;
  const get = vi.fn(() => new Promise((resolve) => { finish = () => resolve(savedReply); }));
  const client = { get } as unknown as APIClient;
  const tree = (threadID: string) => <V2Narrative client={client} entries={[previewReply]} threadID={threadID} />;
  const view = render(tree("first"));
  fireEvent.click(screen.getByRole("button", { name: "View full reply" }));
  expect(screen.getByRole("button", { name: "Loading…" })).toBeDisabled();
  view.rerender(tree("second"));
  await act(async () => finish());
  expect(screen.getByRole("button", { name: "View full reply" })).toBeEnabled();
  expect(screen.queryByRole("button", { name: "Copy code" })).toBeNull();
});

it.each([
  ["Emoji 👩", "Emoji 👩‍💻 后文", " 后文"],
  ["Accent e", "Accent é 后文", " 后文"],
  ["Flag 🇨", "Flag 🇨🇳 新增", " 新增"],
  ["Tone 👍", "Tone 👍🏽", undefined],
  ["Ready 🙂", "Ready 🙂🌙 继续", "🌙 继续"],
  ["已有 **标题**。\n\n正文 e", "已有 **标题**。\n\n正文 e\u0301 新增", " 新增"],
  ["旧 &amp; 内容", "旧 &amp; 内容 新增", undefined],
  ["旧 \\* 内容", "旧 \\* 内容 新增", undefined],
] as const)("preserves graphemes and escaped source when appending to %s", (before, after, revealed) => {
  const content = (text: string, provisional = true) =>
    <V2Narrative client={client} entries={[assistant(text, provisional)]} threadID="thread-1" />;
  const view = render(content(before));
  view.rerender(content(after));
  expect(view.container.querySelector(".v2-stream-reveal")?.textContent).toBe(revealed);
  const streamedText = view.container.querySelector(".v2-assistant-turn > p")?.textContent;
  view.rerender(content(after, false));
  expect(view.container.querySelector(".v2-stream-reveal")).toBeNull();
  expect(view.container.querySelector(".v2-assistant-turn > p")?.textContent).toBe(streamedText);
});
