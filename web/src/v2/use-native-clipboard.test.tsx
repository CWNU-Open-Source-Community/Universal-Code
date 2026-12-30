import type { ReactElement } from "react";
import type { RenderOptions } from "@testing-library/react";
import { LocaleProvider } from "../lib/locale";
import { act, fireEvent, render as renderComponent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { V2RecoveryProvider } from "./recovery-storage";
import { useNativeClipboard } from "./use-native-clipboard";

const file = { id: "attachment-one", workspace_id: "workspace-a", name: "requirements.md", mime_type: "text/markdown", sha256: "a".repeat(64),
  byte_size: 7, readability: "text" as const, text_sha256: "b".repeat(64), text_bytes: 7, redacted: false };
const result = (extra: Record<string, unknown> = {}) => ({ version: "desktop_clipboard_files.v1", workspace_id: "workspace-a", status: "processed",
  batch_complete: true, images: [], attachments: [file], rejected: [], ...extra });
function native() {
  const paste = vi.fn().mockResolvedValue(result()), inspect = vi.fn().mockResolvedValue(result({ status: "partial", batch_complete: false }));
  window.go = { desktop: { DesktopBridge: { Bootstrap: vi.fn(), InstallSkillPackage: vi.fn(), SelectSkillPackage: vi.fn(), PreviewSkillPackage: vi.fn(), PasteClipboardFiles: paste, InspectClipboardFiles: inspect } } };
  return { paste, inspect };
}
function deferred<T>() { let resolve!: (value: T) => void; let reject!: (error: Error) => void; const promise = new Promise<T>((a, b) => { resolve = a; reject = b; }); return { promise, resolve, reject }; }
type TestImport = (images: unknown[], files: unknown[]) => boolean;
function Harness({ workspaceID = "workspace-a", onImported = vi.fn(() => true), captureImport, onSettled }: {
  workspaceID?: string; onImported?: TestImport; captureImport?: () => TestImport; onSettled?: (added: boolean) => void;
}) {
  const input = useNativeClipboard({ workspaceID, threadID: "thread-a", onImported, captureImport });
  return <><button onClick={() => void input.onPasteFallback().then(onSettled)} disabled={input.busy}>粘贴文件</button><span>{input.pending ? "存在待核对" : "没有待核对"}</span>{input.notice}</>;
}
const app = (workspaceID = "workspace-a", onImported: TestImport = vi.fn(() => true), onSettled?: (added: boolean) => void) => <V2RecoveryProvider client={{ baseURL: "http://native-test/api/v1" }} scopeID="clipboard-db"><Harness workspaceID={workspaceID} onImported={onImported} onSettled={onSettled} /></V2RecoveryProvider>;
const savedRecords = () => Object.keys(localStorage).filter((key) => decodeURIComponent(key).includes("native-clipboard:")).map((key) => ({ key, value: JSON.parse(localStorage.getItem(key)!).value }));
beforeEach(() => localStorage.clear());
afterEach(() => { delete window.go; vi.restoreAllMocks(); });

it("persists the original intent before one explicit paste and adds the exact receipts", async () => {
  const { paste, inspect } = native(); const pending = deferred<unknown>(); paste.mockReturnValue(pending.promise);
  const imported = vi.fn(); render(app("workspace-a", imported));
  fireEvent.click(screen.getByText("粘贴文件"));
  expect(paste).toHaveBeenCalledTimes(1); expect(savedRecords()).toHaveLength(1);
  expect(savedRecords()[0].value.operationKey).toBe(paste.mock.calls[0][0].operation_key);
  await act(async () => pending.resolve(result()));
  expect(imported).toHaveBeenCalledExactlyOnceWith([], [file]);
  expect(savedRecords()).toHaveLength(0); expect(inspect).not.toHaveBeenCalled();
});

it("after a lost reply and reopen only inspects the original key and explicitly adds partial receipts", async () => {
  const { paste, inspect } = native(); paste.mockRejectedValue(new Error("粘贴响应丢失"));
  const first = render(app()); fireEvent.click(screen.getByText("粘贴文件"));
  await screen.findByText("粘贴响应丢失"); const original = paste.mock.calls[0][0]; first.unmount();
  const imported = vi.fn(); render(app("workspace-a", imported));
  await screen.findByText("加入已保存的附件");
  expect(inspect).toHaveBeenCalledExactlyOnceWith(original); expect(paste).toHaveBeenCalledTimes(1); expect(imported).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText("加入已保存的附件"));
  expect(imported).toHaveBeenCalledExactlyOnceWith([], [file]);
  expect(screen.getByText("已加入找到的附件，原批次是否完整仍待确认。核对附件列表后，可点击“结束本次粘贴核对”。")).toBeInTheDocument();
  expect(savedRecords()).toHaveLength(1);
  fireEvent.click(screen.getByText("结束本次粘贴核对"));
  expect(savedRecords()).toHaveLength(0); expect(paste).toHaveBeenCalledTimes(1);
});

it("keeps a late result and callback on its original workspace without leaking busy or error to another", async () => {
  const { paste } = native(); const pending = deferred<unknown>(); paste.mockReturnValue(pending.promise);
  const firstImported = vi.fn(() => { throw new Error("原草稿容量已满"); }), secondImported = vi.fn();
  const page = render(app("workspace-a", firstImported)); fireEvent.click(screen.getByText("粘贴文件"));
  page.rerender(app("workspace-b", secondImported)); expect(screen.getByText("粘贴文件")).toBeEnabled();
  await act(async () => pending.resolve(result()));
  expect(firstImported).toHaveBeenCalledExactlyOnceWith([], [file]); expect(secondImported).not.toHaveBeenCalled();
  expect(screen.queryByText("原草稿容量已满")).not.toBeInTheDocument();
  expect(savedRecords()[0].value.workspaceID).toBe("workspace-a");
  page.rerender(app("workspace-a", firstImported)); await screen.findByText("加入已保存的附件");
});

it("retains saved receipts after draft capacity failure and retries addition without another paste", async () => {
  const { paste, inspect } = native(); const imported = vi.fn().mockImplementationOnce(() => { throw new Error("附件数量超过上限"); });
  render(app("workspace-a", imported)); fireEvent.click(screen.getByText("粘贴文件"));
  await screen.findByText("附件数量超过上限");
  expect(savedRecords()[0].value.result.attachments).toEqual([file]);
  fireEvent.click(screen.getByText("加入已保存的附件"));
  expect(imported).toHaveBeenCalledTimes(2); expect(paste).toHaveBeenCalledTimes(1); expect(inspect).not.toHaveBeenCalled();
  expect(savedRecords()).toHaveLength(0);
});

it("does not access the native clipboard when local intent persistence fails", async () => {
  const { paste } = native(); render(app());
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("disk full"); });
  fireEvent.click(screen.getByText("粘贴文件"));
  await screen.findByText(/无法保存本机恢复数据/);
  expect(paste).not.toHaveBeenCalled();
});

it("preserves invalid recovery records and does not replace them with a new native request", async () => {
  const { paste, inspect } = native(); paste.mockRejectedValue(new Error("lost"));
  const page = render(app()); fireEvent.click(screen.getByText("粘贴文件")); await screen.findByText("lost"); page.unmount();
  const entry = savedRecords()[0]; const broken = JSON.stringify({ version: "v2_recovery.v1", value: { ...entry.value, workspaceID: "wrong-workspace" } }); localStorage.setItem(entry.key, broken);
  render(app()); fireEvent.click(screen.getByText("粘贴文件"));
  await waitFor(() => expect(screen.getByText(/本机恢复记录格式异常/)).toBeInTheDocument());
  expect(localStorage.getItem(entry.key)).toBe(broken); expect(paste).toHaveBeenCalledTimes(1); expect(inspect).not.toHaveBeenCalled();
});

it("an empty file-list response leaves ordinary text paste untouched and clears only its intent", async () => {
  const { paste } = native(); paste.mockResolvedValue(result({ status: "empty", images: [], attachments: [] }));
  const imported = vi.fn(); render(app("workspace-a", imported)); fireEvent.click(screen.getByText("粘贴文件"));
  await waitFor(() => expect(savedRecords()).toHaveLength(0)); expect(imported).not.toHaveBeenCalled();
});

it("captures the original draft callback before journaling and awaiting the native reply", async () => {
  const { paste } = native(); const pending = deferred<unknown>(); paste.mockReturnValue(pending.promise);
  const captured = vi.fn(), current = vi.fn();
  const capture = vi.fn(() => { expect(savedRecords()).toHaveLength(0); expect(paste).not.toHaveBeenCalled(); return captured; });
  render(<V2RecoveryProvider client={{ baseURL: "http://native-test/api/v1" }} scopeID="clipboard-db"><Harness onImported={current} captureImport={capture} /></V2RecoveryProvider>);
  fireEvent.click(screen.getByText("粘贴文件")); expect(capture).toHaveBeenCalledTimes(1);
  await act(async () => pending.resolve(result()));
  expect(captured).toHaveBeenCalledExactlyOnceWith([], [file]); expect(current).not.toHaveBeenCalled();
});

it("a late observation does not reset another window's already-added receipt marker", async () => {
  const { paste, inspect } = native(); paste.mockRejectedValue(new Error("lost"));
  const first = render(app()); fireEvent.click(screen.getByText("粘贴文件")); await screen.findByText("lost"); first.unmount();
  const pending = deferred<unknown>(); inspect.mockReturnValue(pending.promise); render(app());
  await waitFor(() => expect(inspect).toHaveBeenCalledTimes(1));
  const entry = savedRecords()[0];
  localStorage.setItem(entry.key, JSON.stringify({ version: "v2_recovery.v1", value: { ...entry.value, result: result({ status: "partial", batch_complete: false }), observation: true, added: true } }));
  await act(async () => pending.resolve(result({ status: "partial", batch_complete: false })));
  expect(savedRecords()[0].value.added).toBe(true);
  expect(screen.queryByText("加入已保存的附件")).not.toBeInTheDocument();
  expect(screen.getByText("已加入找到的附件，原批次是否完整仍待确认。核对附件列表后，可点击“结束本次粘贴核对”。")).toBeInTheDocument();
});

const anotherFile = { ...file, id: "attachment-two", name: "notes.md", sha256: "c".repeat(64) };
async function peerAddsPartial(imported = vi.fn(() => true)) {
  const { paste, inspect } = native(), reply = deferred<unknown>(), settled = vi.fn();
  paste.mockReturnValue(reply.promise);
  render(app("workspace-a", imported, settled));
  fireEvent.click(screen.getByText("粘贴文件"));
  const peerImported = vi.fn(() => true), peer = render(app("workspace-a", peerImported));
  fireEvent.click(await within(peer.container).findByText("加入已保存的附件"));
  expect(peerImported).toHaveBeenCalledExactlyOnceWith([], [file]);
  expect(savedRecords()[0].value.added).toBe(true);
  expect(inspect).toHaveBeenCalledExactlyOnceWith(paste.mock.calls[0][0]);
  return { paste, inspect, reply, imported, settled, peer };
}

it("a late original reply does not reapply a peer-acknowledged receipt or signal a new addition", async () => {
  const { reply, imported, settled } = await peerAddsPartial();
  await act(async () => reply.resolve(result()));
  expect(imported).not.toHaveBeenCalled();
  expect(settled).toHaveBeenCalledExactlyOnceWith(false);
  expect(savedRecords()).toHaveLength(0);
});

it("keeps only the unacknowledged final files recoverable when the original draft cannot accept them", async () => {
  const imported = vi.fn((): boolean => { throw new Error("draft is full"); });
  const { paste, inspect, reply, settled } = await peerAddsPartial(imported);
  await act(async () => reply.resolve(result({ attachments: [file, anotherFile] })));
  expect(imported).toHaveBeenCalledExactlyOnceWith([], [anotherFile]);
  expect(settled).toHaveBeenCalledExactlyOnceWith(false);
  const retry = vi.fn(() => true), next = render(app("workspace-a", retry));
  fireEvent.click(await within(next.container).findByText("加入已保存的附件"));
  expect(retry).toHaveBeenCalledExactlyOnceWith([], [anotherFile]);
  expect(savedRecords()).toHaveLength(0);
  expect(paste).toHaveBeenCalledTimes(1);
  expect(inspect).toHaveBeenCalledTimes(1);
});

it("does not discard an unadded partial receipt when the late final result contradicts it", async () => {
  const { paste } = native(), reply = deferred<unknown>(), imported = vi.fn(() => true), settled = vi.fn();
  paste.mockReturnValue(reply.promise);
  render(app("workspace-a", imported, settled));
  fireEvent.click(screen.getByText("粘贴文件"));
  const peerImported = vi.fn(() => true), peer = render(app("workspace-a", peerImported));
  await within(peer.container).findByText("加入已保存的附件");
  const observed = savedRecords()[0];
  await act(async () => reply.resolve(result({ status: "empty", attachments: [] })));
  expect(imported).not.toHaveBeenCalled();
  expect(settled).toHaveBeenCalledExactlyOnceWith(false);
  expect(savedRecords()).toEqual([observed]);
  fireEvent.click(within(peer.container).getByText("加入已保存的附件"));
  expect(peerImported).toHaveBeenCalledExactlyOnceWith([], [file]);
});

it("does not mark a newly observed image as added just because a peer previously added a file with the same ID", async () => {
  const { paste, inspect, reply, imported, settled } = await peerAddsPartial();
  const image = { id: file.id, workspace_id: "workspace-a", name: "chart.png", sha256: "d".repeat(64), byte_size: 9,
    mime_type: "image/png", width: 1, height: 1 };
  inspect.mockResolvedValue(result({ status: "partial", batch_complete: false, images: [image] }));
  const peerImported = vi.fn(() => true), third = render(app("workspace-a", peerImported));
  const page = within(third.container);
  fireEvent.click(await page.findByText("加入已保存的附件"));
  expect(peerImported).toHaveBeenCalledExactlyOnceWith([image], []);
  await act(async () => reply.resolve(result({ images: [image] })));
  expect(imported).not.toHaveBeenCalled();
  expect(settled).toHaveBeenCalledExactlyOnceWith(false);
  expect(savedRecords()).toHaveLength(0);
  expect(paste).toHaveBeenCalledTimes(1);
  expect(inspect).toHaveBeenCalledTimes(2);
});

it("a stale Finish button cannot discard an unseen final receipt after the original draft rejects it", async () => {
  const original = vi.fn((): boolean => { throw new Error("draft is full"); });
  const { reply, peer } = await peerAddsPartial(original);
  const display = within(peer.container), finish = display.getByText("结束本次粘贴核对");
  await act(async () => reply.resolve(result({ attachments: [file, anotherFile] })));
  const saved = savedRecords();
  expect(saved).toHaveLength(1);
  fireEvent.click(finish);
  expect(savedRecords()).toEqual(saved);
  expect(display.getByText("加入已保存的附件")).toBeEnabled();
  expect(display.getByText("notes.md")).toBeInTheDocument();
  expect(display.queryByText("requirements.md")).not.toBeInTheDocument();
});

it("does not report success if the journal was dismissed while the draft callback ran", async () => {
  native();
  const settled = vi.fn(), imported = vi.fn(() => {
    localStorage.removeItem(savedRecords()[0].key);
    return true;
  });
  render(app("workspace-a", imported, settled));
  await act(async () => fireEvent.click(screen.getByText("粘贴文件")));
  expect(imported).toHaveBeenCalledExactlyOnceWith([], [file]);
  expect(settled).toHaveBeenCalledExactlyOnceWith(false);
  expect(savedRecords()).toHaveLength(0);
});

it("does not apply a receipt or repair bytes with an invalid partial acknowledgement", async () => {
  const { reply, imported, settled } = await peerAddsPartial();
  const entry = savedRecords()[0];
  const damaged = JSON.stringify({ version: "v2_recovery.v1", value: { ...entry.value, addedIDs: ["file:not-in-this-receipt"] } });
  localStorage.setItem(entry.key, damaged);
  await act(async () => reply.resolve(result({ attachments: [file, anotherFile] })));
  expect(imported).not.toHaveBeenCalled();
  expect(settled).toHaveBeenCalledExactlyOnceWith(false);
  expect(localStorage.getItem(entry.key)).toBe(damaged);
});

it("applies both the observed-but-unadded file and the new one when a full reply confirms both", async () => {
  const { paste } = native(), reply = deferred<unknown>(), imported = vi.fn(() => true), settled = vi.fn();
  paste.mockReturnValue(reply.promise);
  render(app("workspace-a", imported, settled));
  fireEvent.click(screen.getByText("粘贴文件"));
  const peer = render(app());
  await within(peer.container).findByText("加入已保存的附件");
  await act(async () => reply.resolve(result({ attachments: [file, anotherFile] })));
  expect(imported).toHaveBeenCalledExactlyOnceWith([], [file, anotherFile]);
  expect(settled).toHaveBeenCalledExactlyOnceWith(true);
  expect(savedRecords()).toHaveLength(0);
});

it.each(["removed", "replaced"])("does not revive a %s journal entry on late completion", async (change) => {
  const { paste } = native(), reply = deferred<unknown>(), imported = vi.fn(() => true), settled = vi.fn();
  paste.mockReturnValue(reply.promise);
  render(app("workspace-a", imported, settled));
  fireEvent.click(screen.getByText("粘贴文件"));
  const original = savedRecords()[0];
  if (change === "removed") localStorage.removeItem(original.key);
  else localStorage.setItem(original.key, JSON.stringify({ version: "v2_recovery.v1", value: { ...original.value, createdAt: new Date(0).toISOString() } }));
  const before = localStorage.getItem(original.key);
  await act(async () => reply.resolve(result()));
  expect(settled).toHaveBeenCalledExactlyOnceWith(false);
  expect(imported).not.toHaveBeenCalled();
  expect(localStorage.getItem(original.key)).toBe(before);
});

const partial = (attachments: unknown[], images: unknown[] = []) => result({ status: "partial", batch_complete: false, images, attachments });

it.each([
  [false, false], [false, true], [true, false], [true, true],
])("unions disjoint inspections after a lost reply (B arrives first: %s; first file already added: %s)", async (reverse, earlyAdd) => {
  const { paste, inspect } = native(), reads = [deferred<unknown>(), deferred<unknown>()], imported = vi.fn(() => true);
  const fresh = { ...file, id: "attachment-three", name: "fresh.md" };
  paste.mockRejectedValueOnce(new Error("lost reply")).mockResolvedValueOnce(result({ attachments: [fresh] }));
  inspect.mockReturnValueOnce(reads[0].promise).mockReturnValueOnce(reads[1].promise);
  const origin = render(app());
  fireEvent.click(within(origin.container).getByText("粘贴文件"));
  await within(origin.container).findByText("lost reply");
  origin.unmount();

  const pages = reads.map(() => within(render(app("workspace-a", imported)).container));
  expect(inspect.mock.calls).toEqual([paste.mock.calls[0], paste.mock.calls[0]]);
  const first = reverse ? 1 : 0, second = 1 - first, files = [file, anotherFile];
  await act(async () => reads[first].resolve(partial([files[first]])));
  if (earlyAdd) fireEvent.click(pages[first].getByText("加入已保存的附件"));
  const stale = pages[first].getByText(earlyAdd ? "结束本次粘贴核对" : "加入已保存的附件");
  await act(async () => reads[second].resolve(partial([files[second]])));
  const [saved] = savedRecords();
  expect(saved.value.result.attachments).toEqual([files[first], files[second]]);
  expect(saved.value.addedIDs).toEqual(earlyAdd ? [`file:${files[first].id}`] : undefined);
  fireEvent.click(stale); // Neither an old Finish nor an old Add covers the new file.
  expect(savedRecords()).toEqual([saved]);
  fireEvent.click(pages[second].getByText("加入已保存的附件"));
  expect(imported.mock.calls).toEqual(earlyAdd ? [[[], [files[first]]], [[], [files[second]]]] : [[[], [files[first], files[second]]]]);
  expect(savedRecords()[0].value.result.batch_complete).toBe(false);
  fireEvent.click(pages[second].getByText("结束本次粘贴核对"));
  expect(savedRecords()).toHaveLength(0);
  await act(async () => fireEvent.click(pages[second].getByText("粘贴文件")));
  expect(imported).toHaveBeenLastCalledWith([], [fresh]);
  expect(paste).toHaveBeenCalledTimes(2);
  expect(paste.mock.calls[1][0].operation_key).not.toBe(paste.mock.calls[0][0].operation_key);
});

it("keeps disjoint image/file receipts with the same ID and rejects a final missing the known file", async () => {
  const { inspect, reply, imported, settled } = await peerAddsPartial();
  const image = { id: file.id, workspace_id: "workspace-a", name: "chart.png", sha256: "d".repeat(64), byte_size: 9,
    mime_type: "image/png", width: 1, height: 1 };
  inspect.mockResolvedValueOnce(partial([], [image]));
  const add = vi.fn(() => true), page = within(render(app("workspace-a", add)).container);
  await waitFor(() => expect(page.getByText("粘贴文件")).toBeEnabled());
  const [union] = savedRecords();
  expect(union.value.result).toEqual(partial([file], [image]));
  expect(union.value.addedIDs).toEqual([`file:${file.id}`]);
  await act(async () => reply.resolve(result({ attachments: [], images: [image] })));
  expect(imported).not.toHaveBeenCalled();
  expect(settled).toHaveBeenCalledExactlyOnceWith(false);
  expect(savedRecords()).toEqual([union]);
  fireEvent.click(page.getByText("加入已保存的附件"));
  expect(add).toHaveBeenCalledExactlyOnceWith([image], []);
});

it.each(["partial", "final"])("does not replace acknowledged immutable file metadata in a %s receipt", async (kind) => {
  const { inspect, reply, imported } = await peerAddsPartial();
  const before = savedRecords(), conflicting = [{ ...file, name: "renamed.md" }, anotherFile];
  if (kind === "partial") {
    inspect.mockResolvedValueOnce(partial(conflicting));
    const page = within(render(app()).container);
    await waitFor(() => expect(page.getByText("粘贴文件")).toBeEnabled());
  } else await act(async () => reply.resolve(result({ attachments: conflicting })));
  expect(savedRecords()).toEqual(before);
  expect(imported).not.toHaveBeenCalled();
});

it("deduplicates matching metadata irrespective of property order, without storing an impossible union", async () => {
  const { inspect } = await peerAddsPartial();
  const duplicate = Object.fromEntries(Object.entries(file).reverse());
  inspect.mockResolvedValueOnce(partial([anotherFile, duplicate]));
  const added = vi.fn(() => true), first = within(render(app("workspace-a", added)).container);
  await waitFor(() => expect(first.getByText("粘贴文件")).toBeEnabled());
  const [saved] = savedRecords();
  expect(saved.value.result.attachments).toEqual([file, anotherFile]);
  expect(saved.value.addedIDs).toEqual([`file:${file.id}`]);
  inspect.mockResolvedValueOnce(partial([1, 2, 3].map((n) => ({ ...file, id: `new-${n}` }))));
  const second = within(render(app()).container);
  await waitFor(() => expect(second.getByText("粘贴文件")).toBeEnabled());
  expect(savedRecords()).toEqual([saved]); // A single native paste has at most four slots.
  fireEvent.click(first.getByText("加入已保存的附件"));
  expect(added).toHaveBeenCalledExactlyOnceWith([], [anotherFile]);
});

function render(ui: ReactElement, options?: RenderOptions) {
 localStorage.setItem("universal-code.locale.v1", "zh-CN");
 const Wrapper=options?.wrapper;
 return renderComponent(ui, {...options, wrapper: ({children}) => <LocaleProvider>{Wrapper ? <Wrapper>{children}</Wrapper> : children}</LocaleProvider>});
}
