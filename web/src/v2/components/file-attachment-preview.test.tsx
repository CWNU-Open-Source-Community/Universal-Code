import { webcrypto } from "node:crypto";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { APIClient } from "../../api/client";
import type { WorkspaceFileAttachment } from "../../api/file-attachments";
import { V2FileAttachments } from "./file-input";

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

it.each([
  ["settings.json", "application/json", "text"],
  ["main.go", "application/octet-stream", "partial_text"],
] as const)("previews %s as inert original text when the attachment receipt says it is readable", async (name, mime, readability) => {
  const original = '<details>普通文本</details>\n' + (readability === "partial_text" ? "a".repeat(70000) : "");
  const bytes = new TextEncoder().encode(original);
  const digest = Buffer.from(await webcrypto.subtle.digest("SHA-256", bytes)).toString("hex");
  const receipt: WorkspaceFileAttachment = { id: "file", workspace_id: "ws", name, mime_type: mime, sha256: digest,
    byte_size: bytes.length, readability, text_bytes: Math.min(bytes.length, 65536), redacted: false };
  const get = vi.fn(async () => new Response(bytes, { headers: {
    "Content-Type": "application/octet-stream", "Content-Length": String(bytes.length),
    "ETag": `"${digest}"`, "X-Universal-Code-Content-SHA256": digest,
  } }));
  vi.stubGlobal("crypto", webcrypto); vi.stubGlobal("fetch", get);
  const queries = new QueryClient();
  render(<QueryClientProvider client={queries}><V2FileAttachments client={new APIClient("read")} attachments={[receipt]} onRestore={vi.fn()} /></QueryClientProvider>);
  expect(get).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: new RegExp(`(?:预览文件|Preview file) ${name}`) }));
  const dialog = await screen.findByRole("dialog");
  await waitFor(() => expect(dialog.querySelector("pre")?.textContent).toBe(original.slice(0, 65536)));
  expect(dialog.querySelector("details")).toBeNull();
  if (readability === "partial_text") expect(within(dialog).getByText(/可下载原文件查看完整内容|Download the original file to view the full content/)).toBeVisible();
  expect(within(dialog).queryByRole("button", { name: /放回正文|Restore to message/ })).not.toBeInTheDocument();
  expect(get).toHaveBeenCalledOnce();
  queries.clear();
});

it("does not offer a text preview merely because binary data was labelled text/plain", () => {
  const nativeOpen = vi.fn();
  vi.stubGlobal("go", { desktop: { DesktopBridge: { ChatResourceAction: nativeOpen } } });
  const receipt: WorkspaceFileAttachment = { id: "binary", workspace_id: "ws", name: "bad.txt", mime_type: "text/plain",
    sha256: "a".repeat(64), byte_size: 3, readability: "stored_only", text_bytes: 0, redacted: false, reason: "not_utf8" };
  const queries = new QueryClient();
  render(<QueryClientProvider client={queries}><V2FileAttachments client={new APIClient("read")} attachments={[receipt]} /></QueryClientProvider>);
  expect(screen.queryByRole("button", { name: /预览文件|Preview file/ })).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: /下载文件|Download file/ })).toBeEnabled();
  fireEvent.contextMenu(screen.getByText("bad.txt"));
  fireEvent.click(screen.getByRole("menuitem", { name: /打开文件|Open file/ }));
  expect(screen.getByRole("alert")).toHaveTextContent(/不是可预览的文本|cannot be previewed as text/);
  expect(nativeOpen).not.toHaveBeenCalled();
  queries.clear();
});
