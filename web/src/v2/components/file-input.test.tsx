import type { ReactElement } from "react";
import type { RenderOptions } from "@testing-library/react";
import { LocaleProvider } from "../../lib/locale";
import { File as NodeFile } from "node:buffer";
import { webcrypto } from "node:crypto";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render as renderComponent, screen, waitFor, within } from "@testing-library/react";
import { useState, type PropsWithChildren } from "react";
import type { APIClient } from "../../api/client";
import type { WorkspaceFileAttachment } from "../../api/file-attachments";
import { v2AttachmentImportKey, v2AttachmentReferenceKey } from "../attachment-keys";
import { getV2DraftDocument, v2DraftScope } from "../draft-context";
import { useV2RecoveryStore, V2RecoveryProvider } from "../recovery-storage";
import { V2Composer } from "./composer";
import { useV2FileInput, V2FileAttachments } from "./file-input";

const workspaceID = "workspace-upload-ui";
const fixtureFile = () => new File(["Read the attached requirements.\n"], "需求.txt", { type: "text/plain" });
const digest = async (file: File) => [...new Uint8Array(await crypto.subtle.digest("SHA-256", await file.arrayBuffer()))]
  .map((byte) => byte.toString(16).padStart(2, "0")).join("");
async function metadata(file: File, workspace = workspaceID): Promise<WorkspaceFileAttachment> {
  const sha256 = await digest(file);
  return { id: `file-${sha256.slice(0, 12)}`, workspace_id: workspace, name: file.name, sha256, byte_size: file.size,
    mime_type: file.type || "application/octet-stream", readability: file.type === "text/plain" ? "text" : "stored_only",
    text_bytes: file.type === "text/plain" ? file.size : 0, redacted: false };
}
function fixture() {
  return { baseURL: "/api/v1", hasThreadControl: true, hasModelControl: true,
    availableModelRoutes: vi.fn(async () => ({ routes: [{ provider_id: "fixture", model: "vision", selectable: true, default_for_routes: ["code"],
      vision_capability: { state: "supported", source: "operator_declared" } }] })),
    uploadWorkspaceFile: vi.fn(async (workspace: string, file: File, _operationKey: string) => metadata(file, workspace)),
    inspectWorkspaceFileUpload: vi.fn(), downloadWorkspaceFile: vi.fn(),
    uploadWorkspaceImage: vi.fn(async (workspace: string, file: File) => ({ id: "image-uploaded", workspace_id: workspace,
      name: file.name, mime_type: "image/png" as const, sha256: await digest(file), byte_size: file.size, width: 1, height: 1 })),
    downloadWorkspaceImage: vi.fn(async () => new Blob(["verified image"], { type: "image/png" })),
  };
}
function mount(client: ReturnType<typeof fixture>, persistent = false, selectedWorkspace = workspaceID) {
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  const submit = vi.fn(async (..._args: unknown[]) => {});
  const wrapper = ({ children }: PropsWithChildren) => <QueryClientProvider client={queries}>
    <V2RecoveryProvider client={client} scopeID={persistent ? "file-input-ui" : undefined}>{children}</V2RecoveryProvider>
  </QueryClientProvider>;
  const component = (workspace: string, unavailableReason?: string) => <V2Composer client={client as unknown as APIClient} workspaceID={workspace}
    threadID="" workspaces={[]} onWorkspaceChange={() => {}} onSubmit={submit} fileReferenceUnavailableReason={unavailableReason} />;
  const page = render(component(selectedWorkspace), { wrapper });
  return { ...page, queries, submit, changeWorkspace: (workspace: string) => page.rerender(component(workspace)),
    changeAvailability: (reason?: string) => page.rerender(component(selectedWorkspace, reason)) };
}
const choose = (file: File) => fireEvent.change(screen.getByLabelText("选择图片或文件"), { target: { files: [file] } });

beforeEach(() => {
  localStorage.clear();
  vi.stubGlobal("File", NodeFile);
  vi.stubGlobal("crypto", webcrypto);
  vi.stubGlobal("URL", Object.assign(URL, { createObjectURL: vi.fn(() => "blob:file-ui"), revokeObjectURL: vi.fn() }));
});
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

it("pastes mixed image/file items exactly once and submits a file-only message after removing the image", async () => {
  const client = fixture();
  const page = mount(client);
  const file = fixtureFile();
  const image = new File([new Uint8Array([0x89, 80, 78, 71, 13, 10, 26, 10, 0])], "截图.png", { type: "" });
  const expected = await metadata(file);
  fireEvent.paste(screen.getByRole("textbox", { name: "开始新对话" }), { clipboardData: { files: [], items: [
    { kind: "file", getAsFile: () => image }, { kind: "string", getAsFile: () => null }, { kind: "file", getAsFile: () => file },
  ] } });
  await screen.findByRole("button", { name: "移除文件 需求.txt" });
  expect(client.uploadWorkspaceImage).toHaveBeenCalledTimes(1);
  expect(client.uploadWorkspaceFile).toHaveBeenCalledTimes(1);
  expect(client.uploadWorkspaceFile).toHaveBeenCalledWith(workspaceID, file, expect.stringMatching(/^v2-file-upload-/));
  expect(client.uploadWorkspaceImage.mock.calls[0][1].type).toBe("image/png");
  expect(new Uint8Array(await client.uploadWorkspaceImage.mock.calls[0][1].arrayBuffer())).toEqual(new Uint8Array(await image.arrayBuffer()));
  fireEvent.click(screen.getByRole("button", { name: "移除图片 截图.png" }));
  await waitFor(() => expect(screen.getByRole("button", { name: "发送消息" })).toBeEnabled());
  fireEvent.click(screen.getByRole("button", { name: "发送消息" }));
  expect(page.submit).toHaveBeenCalledWith("", [], [], undefined, [expected]);
  await waitFor(() => expect(screen.queryByRole("button", { name: "移除文件 需求.txt" })).not.toBeInTheDocument());
  page.queries.clear();
});

it("restores an unknown upload after remount, inspects its exact original key without POST, and retains the recovered draft", async () => {
  const client = fixture();
  const file = fixtureFile();
  const expected = await metadata(file);
  client.uploadWorkspaceFile.mockRejectedValueOnce(new Error("upload response lost"));
  const first = mount(client, true);
  choose(file);
  await screen.findByRole("button", { name: "核对原上传" });
  await waitFor(() => expect(screen.getByRole("button", { name: "核对原上传" })).toBeEnabled());
  const key = client.uploadWorkspaceFile.mock.calls[0][2];
  expect(screen.getByRole("button", { name: "发送消息" })).toBeDisabled();
  first.unmount(); first.queries.clear();
  client.inspectWorkspaceFileUpload.mockResolvedValue({ state: "stored", attachment: expected });
  const reopened = mount(client, true);
  expect(client.uploadWorkspaceFile).toHaveBeenCalledTimes(1);
  expect(client.inspectWorkspaceFileUpload).not.toHaveBeenCalled();
  fireEvent.click(await screen.findByRole("button", { name: "核对原上传" }));
  await screen.findByRole("button", { name: "移除文件 需求.txt" });
  expect(client.inspectWorkspaceFileUpload).toHaveBeenCalledWith(workspaceID, key);
  expect(client.uploadWorkspaceFile).toHaveBeenCalledTimes(1);
  expect(screen.queryByRole("button", { name: "核对原上传" })).not.toBeInTheDocument();
  reopened.unmount(); reopened.queries.clear();
  const third = mount(client, true);
  await screen.findByRole("button", { name: "移除文件 需求.txt" });
  expect(screen.getByText(`${file.size} B`)).toBeInTheDocument();
  expect(client.uploadWorkspaceFile).toHaveBeenCalledTimes(1);
  third.queries.clear();
});

it("does not resurrect an upload after its original page closes and the recovered pending item is explicitly dismissed", async () => {
  const client = fixture();
  const file = fixtureFile();
  const expected = await metadata(file);
  let complete!: (attachment: WorkspaceFileAttachment) => void;
  client.uploadWorkspaceFile.mockImplementationOnce(() => new Promise<WorkspaceFileAttachment>((resolve) => { complete = resolve; }));
  const first = mount(client, true);
  choose(file);
  await waitFor(() => expect(client.uploadWorkspaceFile).toHaveBeenCalledTimes(1));
  first.unmount(); first.queries.clear();
  const reopened = mount(client, true);
  fireEvent.click(await screen.findByRole("button", { name: "不加入本条消息" }));
  expect(screen.queryByRole("button", { name: "核对原上传" })).not.toBeInTheDocument();
  await act(async () => complete(expected));
  reopened.unmount(); reopened.queries.clear();
  const third = mount(client, true);
  expect(screen.queryByRole("button", { name: "移除文件 需求.txt" })).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "核对原上传" })).not.toBeInTheDocument();
  expect(client.uploadWorkspaceFile).toHaveBeenCalledTimes(1);
  expect(third.submit).not.toHaveBeenCalled();
  third.queries.clear();
});

it("keeps a late upload in its original workspace while the same composer edits another workspace", async () => {
  const client = fixture();
  const file = fixtureFile();
  const expected = await metadata(file);
  let complete!: (attachment: WorkspaceFileAttachment) => void;
  client.uploadWorkspaceFile.mockImplementationOnce(() => new Promise<WorkspaceFileAttachment>((resolve) => { complete = resolve; }));
  const page = mount(client, true);
  choose(file);
  await waitFor(() => expect(client.uploadWorkspaceFile).toHaveBeenCalledTimes(1));
  page.changeWorkspace("workspace-other");
  fireEvent.change(screen.getByRole("textbox", { name: "开始新对话" }), { target: { value: "另一个项目的新要求" } });
  await act(async () => complete(expected));
  expect(screen.queryByRole("button", { name: "移除文件 需求.txt" })).not.toBeInTheDocument();
  expect(screen.getByRole("textbox", { name: "开始新对话" })).toHaveValue("另一个项目的新要求");
  page.changeWorkspace(workspaceID);
  await screen.findByRole("button", { name: "移除文件 需求.txt" });
  expect(screen.getByRole("textbox", { name: "开始新对话" })).toHaveValue("");
  expect(client.uploadWorkspaceFile).toHaveBeenCalledTimes(1);
  expect(page.submit).not.toHaveBeenCalled();
  page.queries.clear();
});

it("treats an existing draft with no attachments field as empty instead of importing stale query cache files", async () => {
  const client = fixture();
  const expected = await metadata(fixtureFile());
  const queries = new QueryClient();
  queries.setQueryData(v2AttachmentReferenceKey(workspaceID, "thread-old-draft"), [expected]);
  function Probe() {
    const store = useV2RecoveryStore()!;
    useState(() => getV2DraftDocument(store).update(v2DraftScope(workspaceID, "thread-old-draft"), { text: "旧版本草稿", files: [], images: [] }, null));
    return <Selected />;
  }
  function Selected() {
    const selected = useV2FileInput({ client: client as unknown as APIClient, workspaceID, threadID: "thread-old-draft", disabled: false });
    return <V2FileAttachments client={client as unknown as APIClient} attachments={selected.attachments} onRemove={() => {}} />;
  }
  render(<QueryClientProvider client={queries}><V2RecoveryProvider client={client} scopeID="old-draft-files"><Probe /></V2RecoveryProvider></QueryClientProvider>);
  expect(screen.queryByRole("button", { name: "移除文件 需求.txt" })).not.toBeInTheDocument();
  expect(client.uploadWorkspaceFile).not.toHaveBeenCalled();
  queries.clear();
});

it("shows file identity without interpreting receipt status and keeps exact download, removal, and pending controls", async () => {
  const client = fixture();
  const base = await metadata(fixtureFile());
  const text: WorkspaceFileAttachment = { ...base, id: "file-text", name: "需求.txt", byte_size: 0, text_bytes: 0 };
  const partial: WorkspaceFileAttachment = { ...base, id: "file-partial", name: "日志.txt", byte_size: 2048,
    readability: "partial_text", redacted: true };
  const archive: WorkspaceFileAttachment = { ...base, id: "file-archive", name: "项目资料与截图备份归档文件.zip",
    byte_size: 1572864, mime_type: "application/zip", readability: "stored_only", text_bytes: 0,
    reason: "internal extraction receipt" };
  const original = new Blob(["original archive bytes"], { type: "application/octet-stream" });
  let complete!: (blob: Blob) => void;
  client.downloadWorkspaceFile.mockImplementationOnce(() => new Promise<Blob>((resolve) => { complete = resolve; }));
  const saved: { name: string; href: string }[] = [];
  vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
    saved.push({ name: this.download, href: this.href });
  });
  const remove = vi.fn();
  render(<V2FileAttachments client={client as unknown as APIClient} attachments={[text, partial, archive]}
    onRemove={remove} pendingIDs={[text.id]} />);
  for (const file of [text, partial, archive]) expect(screen.getByTitle(file.name)).toHaveTextContent(file.name);
  for (const size of ["0 B", "2.0 KiB", "1.5 MiB"]) expect(screen.getByText(size)).toBeInTheDocument();
  expect(screen.queryByText(/解析|文本可读取|模型可见|尚不能读取|internal extraction receipt/)).not.toBeInTheDocument();
  expect(screen.getByText("随原消息提交")).toBeInTheDocument();
  const lockedRemove = screen.getByRole("button", { name: `移除文件 ${text.name}` });
  expect(lockedRemove).toBeDisabled();
  fireEvent.click(lockedRemove);
  expect(remove).not.toHaveBeenCalled();
  const download = screen.getByRole("button", { name: `下载文件 ${archive.name}` });
  fireEvent.click(download);
  expect(download).toBeDisabled();
  expect(client.downloadWorkspaceFile).toHaveBeenCalledExactlyOnceWith(archive);
  await act(async () => complete(original));
  expect(URL.createObjectURL).toHaveBeenCalledWith(original);
  expect(saved).toEqual([{ name: archive.name, href: "blob:file-ui" }]);
  expect(download).toBeEnabled();
  fireEvent.click(screen.getByRole("button", { name: `移除文件 ${archive.name}` }));
  expect(remove).toHaveBeenCalledExactlyOnceWith(archive.id);
});

it("keeps a failed download visible on a message attachment without inventing a parsing result", async () => {
  const client = fixture();
  const file = await metadata(fixtureFile());
  client.downloadWorkspaceFile.mockRejectedValueOnce(new Error("附件下载连接中断"));
  render(<V2FileAttachments client={client as unknown as APIClient} attachments={[file]} />);
  expect(screen.queryByRole("button", { name: `移除文件 ${file.name}` })).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: `下载文件 ${file.name}` }));
  expect(await screen.findByRole("alert")).toHaveTextContent("附件下载连接中断");
  expect(screen.getByTitle(file.name)).toBeInTheDocument();
  expect(screen.getByRole("button", { name: `下载文件 ${file.name}` })).toBeEnabled();
  expect(client.downloadWorkspaceFile).toHaveBeenCalledExactlyOnceWith(file);
  expect(URL.createObjectURL).not.toHaveBeenCalled();
});

it("queues uploaded attachments while project file references are unavailable, then permits the next text-only input", async () => {
  const client = fixture();
  const page = mount(client);
  const file = fixtureFile();
  const expected = await metadata(file);
  choose(file);
  await screen.findByRole("button", { name: `移除文件 ${file.name}` });
  const textbox = screen.getByRole("textbox", { name: "开始新对话" });
  const send = screen.getByRole("button", { name: "发送消息" });
  const busyReason = "当前正在执行，文件操作需等待本轮结束。";
  page.changeAvailability(busyReason);
  fireEvent.change(textbox, { target: { value: "请依据附件补充下一步" } });
  expect(textbox).toBeEnabled();
  expect(textbox).toHaveValue("请依据附件补充下一步");
  expect(screen.getByTitle(file.name)).toBeInTheDocument();
  expect(screen.queryByText(/当前也暂不能提交附件/)).not.toBeInTheDocument();
  expect(send).toBeEnabled();
  fireEvent.click(send);
  expect(page.submit).toHaveBeenCalledExactlyOnceWith("请依据附件补充下一步", [], [], undefined, [expected]);
  await waitFor(() => expect(screen.queryByTitle(file.name)).not.toBeInTheDocument());

  page.changeAvailability(busyReason);
  fireEvent.change(textbox, { target: { value: "补充一句：保留原始文件" } });
  expect(send).toBeEnabled();
  fireEvent.click(send);
  expect(page.submit).toHaveBeenNthCalledWith(2, "补充一句：保留原始文件");
  await waitFor(() => expect(textbox).toHaveValue(""));
  expect(client.uploadWorkspaceFile).toHaveBeenCalledTimes(1);
  page.queries.clear();
});

// Retain textarea coverage through the supported plain-text editing mode.
beforeEach(() => localStorage.setItem("universal-code.composer-plain-text", "true"));

function render(ui: ReactElement, options?: RenderOptions) {
  window.localStorage.setItem("universal-code.locale.v1", "zh-CN");
  const Wrapper = options?.wrapper;
  return renderComponent(ui, { ...options, wrapper: ({ children }) => <LocaleProvider>
    {Wrapper ? <Wrapper>{children}</Wrapper> : children}
  </LocaleProvider> });
}

it.each(["malformed JSON", "unrecognized payload"])("blocks sending until a %s file upload record is explicitly discarded", async (damage) => {
  const client = fixture();
  client.uploadWorkspaceFile.mockRejectedValueOnce(new Error("response lost"));
  const first = mount(client, true);
  choose(fixtureFile());
  await waitFor(() => expect(screen.getByRole("button", { name: "核对原上传" })).toBeEnabled());
  first.unmount(); first.queries.clear();
  const key = Object.keys(localStorage).find((key) => decodeURIComponent(key).includes("file-upload:"))!;
  const record = JSON.parse(localStorage.getItem(key)!);
  const damaged = damage === "malformed JSON" ? "{" : JSON.stringify({ ...record, value: { ...record.value, version: "unknown" } });
  localStorage.setItem(key, damaged);
  const foreign = key.replace(encodeURIComponent(workspaceID), "another-workspace");
  localStorage.setItem(foreign, damaged);
  const reopened = mount(client, true);
  const input = screen.getByRole("textbox", { name: "开始新对话" });
  fireEvent.change(input, { target: { value: "保留完整附件" } });
  const send = screen.getByRole("button", { name: "发送消息" });
  expect(send).toBeDisabled();
  choose(fixtureFile());
  expect(localStorage.getItem(key)).toBe(damaged);
  expect(client.inspectWorkspaceFileUpload).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "丢弃文件上传记录" }));
  await waitFor(() => expect(send).toBeEnabled());
  expect(input).toHaveValue("保留完整附件");
  expect(localStorage.getItem(key)).toBeNull();
  expect(localStorage.getItem(foreign)).toBe(damaged);
  expect(client.uploadWorkspaceFile).toHaveBeenCalledTimes(1);
  expect(reopened.submit).not.toHaveBeenCalled();
  reopened.queries.clear();
});

it("keeps a valid pending receipt visible alongside damaged records without replaying their uploads", async () => {
  const client = fixture();
  client.uploadWorkspaceFile.mockRejectedValueOnce(new Error("lost"));
  const first = mount(client, true);
  choose(fixtureFile());
  await waitFor(() => expect(screen.getByRole("button", { name: "核对原上传" })).toBeEnabled());
  first.unmount(); first.queries.clear();
  const key = Object.keys(localStorage).find((key) => decodeURIComponent(key).includes("file-upload:"))!;
  const bytes = localStorage.getItem(key)!;
  for (const suffix of ["-1", "-2"]) localStorage.setItem(key + suffix, bytes);
  const next = mount(client, true);
  const inspect = screen.getByRole("button", { name: "核对原上传" });
  expect(inspect).toBeDisabled();
  const discard = () => screen.getAllByRole("button", { name: "丢弃文件上传记录" });
  expect(discard()).toHaveLength(2);
  fireEvent.click(discard()[0]);
  expect(discard()).toHaveLength(1);
  expect(inspect).toBeDisabled();
  fireEvent.click(discard()[0]);
  await waitFor(() => expect(inspect).toBeEnabled());
  expect(localStorage.getItem(key)).toBe(bytes);
  expect(client.uploadWorkspaceFile).toHaveBeenCalledTimes(1);
  expect(client.inspectWorkspaceFileUpload).not.toHaveBeenCalled();
  next.queries.clear();
});

it.each(["removed", "repaired", "repaired before the storage event", "temporarily unreadable"] as const)("rechecks a rejected receipt across windows: %s", async (action) => {
  const client = fixture();
  client.uploadWorkspaceFile.mockRejectedValueOnce(new Error("response lost"));
  const first = mount(client, true);
  choose(fixtureFile());
  await waitFor(() => expect(screen.getByRole("button", { name: "核对原上传" })).toBeEnabled());
  first.unmount(); first.queries.clear();

  const key = Object.keys(localStorage).find((key) => decodeURIComponent(key).includes("file-upload:"))!;
  const original = localStorage.getItem(key)!;
  const record = JSON.parse(original);
  localStorage.setItem(key, JSON.stringify({ ...record, value: { ...record.value, sha256: "damaged" } }));
  const page = mount(client, true);
  const discard = await screen.findByRole("button", { name: "丢弃文件上传记录" });
  const send = screen.getByRole("button", { name: "发送消息" });
  fireEvent.change(screen.getByRole("textbox", { name: "开始新对话" }), { target: { value: "保留原始文件" } });
  expect(send).toBeDisabled();
  if (action === "removed") localStorage.removeItem(key);
  else localStorage.setItem(key, original);
  if (action === "temporarily unreadable") {
    const read = Storage.prototype.getItem;
    const failure = vi.spyOn(Storage.prototype, "getItem").mockImplementation(function (this: Storage, storedKey) {
      if (storedKey === key) throw new DOMException("Storage is temporarily unavailable", "SecurityError");
      return read.call(this, storedKey);
    });
    fireEvent.click(discard);
    expect(screen.queryByRole("button", { name: "丢弃文件上传记录" })).not.toBeInTheDocument();
    expect(send).toBeDisabled();
    failure.mockRestore();
  }
  if (action === "repaired before the storage event") fireEvent.click(discard);
  else act(() => { window.dispatchEvent(new StorageEvent("storage", { key, storageArea: localStorage })); });
  await waitFor(() => expect(screen.queryByRole("button", { name: "丢弃文件上传记录" })).not.toBeInTheDocument());
  if (action === "removed") expect(send).toBeEnabled();
  else {
    expect(localStorage.getItem(key)).toBe(original);
    expect(screen.getByRole("button", { name: "核对原上传" })).toBeEnabled();
    expect(send).toBeDisabled();
  }
  expect(page.submit).not.toHaveBeenCalled();
  expect(client.inspectWorkspaceFileUpload).not.toHaveBeenCalled();
  expect(client.uploadWorkspaceFile).toHaveBeenCalledTimes(1);
  page.queries.clear();
});

const notifyStorage = (key: string) => act(() => { window.dispatchEvent(new StorageEvent("storage", { key, storageArea: localStorage })); });

async function mountWithPendingFile() {
  const client = fixture(), file = fixtureFile();
  client.uploadWorkspaceFile.mockRejectedValueOnce(new Error("response lost"));
  const page = mount(client, true);
  choose(file);
  await waitFor(() => expect(screen.getByRole("button", { name: "核对原上传" })).toBeEnabled());
  const key = Object.keys(localStorage).find((key) => decodeURIComponent(key).includes("file-upload:"))!;
  return { client, file, page, key };
}

it("never submits text alone when a valid upload receipt becomes readable during a refresh", async () => {
  const { client, file, page, key } = await mountWithPendingFile();
  const original = localStorage.getItem(key);
  const message = "请连同附件一起发送";
  fireEvent.change(screen.getByRole("textbox"), { target: { value: message } });
  const read = Storage.prototype.getItem;
  let denied = false;
  vi.spyOn(Storage.prototype, "getItem").mockImplementation(function (this: Storage, storedKey) {
    if (storedKey === key && !denied) { denied = true; throw new DOMException("temporarily unavailable", "SecurityError"); }
    return read.call(this, storedKey);
  });
  notifyStorage(key);
  expect(denied).toBe(true);
  expect(localStorage.getItem(key)).toBe(original);
  await act(async () => { fireEvent.submit(screen.getByRole("form", { name: "消息编辑器" })); });
  expect(page.submit).not.toHaveBeenCalled();
  expect(screen.getByRole("button", { name: "发送消息" })).toBeDisabled();

  const attachment = await metadata(file);
  client.inspectWorkspaceFileUpload.mockResolvedValue({ state: "stored", attachment });
  fireEvent.click(screen.getByRole("button", { name: "核对原上传" }));
  await screen.findByRole("button", { name: `移除文件 ${file.name}` });
  await act(async () => { fireEvent.click(screen.getByRole("button", { name: "发送消息" })); });
  expect(page.submit).toHaveBeenCalledExactlyOnceWith(message, [], [], expect.anything(), [attachment]);
  expect(client.inspectWorkspaceFileUpload).toHaveBeenCalledExactlyOnceWith(workspaceID, client.uploadWorkspaceFile.mock.calls[0][2]);
  expect(client.uploadWorkspaceFile).toHaveBeenCalledTimes(1);
  page.queries.clear();
});

function nativeBridge() {
  const paste = vi.fn().mockResolvedValue({ version: "desktop_clipboard_files.v1", workspace_id: workspaceID,
    status: "empty", batch_complete: true, images: [], attachments: [], rejected: [] });
  const inspect = vi.fn();
  vi.stubGlobal("go", { desktop: { DesktopBridge: { Bootstrap: vi.fn(), InstallSkillPackage: vi.fn(), SelectSkillPackage: vi.fn(),
    PreviewSkillPackage: vi.fn(), PasteClipboardFiles: paste, InspectClipboardFiles: inspect } } });
  return { paste, inspect };
}

const busyRejection = /上一批附件仍在保存，本次文件未加入/u;
const nativeFilesMarker = { files: [], items: [], types: ["Files"], getData: () => "" };
function nativeFileGesture(afterKeydown?: () => void) {
  const input = screen.getByRole("textbox");
  fireEvent.keyDown(input, { key: "v", ctrlKey: true });
  afterKeydown?.();
  fireEvent.paste(input, { clipboardData: nativeFilesMarker });
}
function rejectNativeGesture(queries: QueryClient, workspace = workspaceID) {
  // Start ready; another import becomes busy between keydown and the DOM marker.
  let pending = false;
  queries.setQueryData(v2AttachmentImportKey(workspace, ""), { pending: () => pending });
  nativeFileGesture(() => { pending = true; });
  pending = false;
  expect(screen.getByRole("alert")).toHaveTextContent(busyRejection);
}
const nativeReceipt = (...attachments: WorkspaceFileAttachment[]) => ({
  version: "desktop_clipboard_files.v1", workspace_id: workspaceID, status: "processed",
  batch_complete: true, images: [], attachments, rejected: [],
});
const nativeFile = (name: string) => metadata(new File([name], name, { type: "text/plain" }));

it("clears only the earlier rejection once a native retry has added its files", async () => {
  const { paste, inspect } = nativeBridge(), client = fixture(), page = mount(client, true);
  const first = nativeReceipt(await nativeFile("first.txt")), second = nativeReceipt(await nativeFile("second.txt"));
  let finishFirst!: (receipt: typeof first) => void, finishRetry!: (receipt: typeof second) => void;
  paste.mockImplementationOnce(() => new Promise((resolve) => { finishFirst = resolve; }))
    .mockImplementationOnce(() => new Promise((resolve) => { finishRetry = resolve; }));
  nativeFileGesture();
  nativeFileGesture();
  expect(screen.getByRole("alert")).toHaveTextContent(busyRejection);
  expect(paste).toHaveBeenCalledTimes(1);

  await act(async () => finishFirst(first));
  expect(screen.getByRole("button", { name: "移除文件 first.txt" })).toBeInTheDocument();
  expect(screen.getByRole("alert")).toHaveTextContent(busyRejection);
  nativeFileGesture();
  expect(screen.getByRole("alert")).toHaveTextContent(busyRejection);
  await act(async () => finishRetry(second));

  expect(screen.getAllByRole("button", { name: /^移除文件 /u })).toHaveLength(2);
  expect(screen.getByRole("button", { name: "移除文件 first.txt" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "移除文件 second.txt" })).toBeInTheDocument();
  expect(paste).toHaveBeenCalledTimes(2);
  expect(inspect).not.toHaveBeenCalled();
  expect(client.uploadWorkspaceFile).not.toHaveBeenCalled();
  expect(client.uploadWorkspaceImage).not.toHaveBeenCalled();
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  page.queries.clear();
});

it.each([false, true])("never restores a peer-added, then removed, receipt on a late native reply (extra file: %s)", async (extra) => {
  const { paste, inspect } = nativeBridge(), client = fixture(), first = mount(client, true);
  const seen = await nativeFile("removed.txt"), fresh = await nativeFile("fresh.txt");
  const receipt = nativeReceipt(...(extra ? [seen, fresh] : [seen]));
  let finish!: (value: typeof receipt) => void;
  paste.mockImplementationOnce(() => new Promise((resolve) => { finish = resolve; }));
  inspect.mockResolvedValue({ ...nativeReceipt(seen), status: "partial", batch_complete: false });

  rejectNativeGesture(first.queries);
  nativeFileGesture();
  const peer = mount(client, true), a = within(first.container), b = within(peer.container);
  fireEvent.click(await b.findByRole("button", { name: "加入已保存的附件" }));
  fireEvent.click(await b.findByRole("button", { name: "移除文件 removed.txt" }));
  expect(b.queryByRole("button", { name: "移除文件 removed.txt" })).not.toBeInTheDocument();
  expect(a.getByRole("alert")).toHaveTextContent(busyRejection);

  await act(async () => finish(receipt));
  expect(a.queryByRole("button", { name: "移除文件 removed.txt" })).not.toBeInTheDocument();
  expect(b.queryByRole("button", { name: "移除文件 removed.txt" })).not.toBeInTheDocument();
  if (extra) {
    expect(a.getByRole("button", { name: "移除文件 fresh.txt" })).toBeInTheDocument();
    expect(a.queryByRole("alert")).not.toBeInTheDocument();
  } else {
    expect(a.getByRole("alert")).toHaveTextContent(busyRejection);
  }
  expect(paste).toHaveBeenCalledTimes(1);
  expect(inspect).toHaveBeenCalledExactlyOnceWith(paste.mock.calls[0][0]);
  expect(client.uploadWorkspaceFile).not.toHaveBeenCalled();
  first.queries.clear(); peer.queries.clear();
});

it("does not clear the busy warning if every native receipt is already in the draft", async () => {
  const { paste } = nativeBridge(), page = mount(fixture(), true);
  paste.mockResolvedValue(nativeReceipt(await nativeFile("already-in-draft.txt")));
  await act(async () => nativeFileGesture());
  rejectNativeGesture(page.queries);
  await act(async () => nativeFileGesture());
  expect(screen.getAllByRole("button", { name: /^移除文件 /u })).toHaveLength(1);
  expect(screen.getByRole("alert")).toHaveTextContent(busyRejection);
  expect(paste).toHaveBeenCalledTimes(2);
  page.queries.clear();
});

it.each(["same", "other"])("does not clear a newer rejection in the %s workspace when a native retry finishes", async (scope) => {
  const { paste } = nativeBridge(), client = fixture(), page = mount(client, true);
  const receipt = nativeReceipt(await nativeFile("original.txt"));
  let finish!: (value: typeof receipt) => void;
  paste.mockImplementationOnce(() => new Promise((resolve) => { finish = resolve; }));
  rejectNativeGesture(page.queries);
  nativeFileGesture();
  if (scope === "other") {
    page.changeWorkspace("workspace-other");
    rejectNativeGesture(page.queries, "workspace-other");
  } else nativeFileGesture(); // Identical message, but from a newer rejected gesture.
  expect(screen.getByRole("alert")).toHaveTextContent(busyRejection);
  await act(async () => finish(receipt));
  expect(screen.getByRole("alert")).toHaveTextContent(busyRejection);
  if (scope === "other") {
    expect(screen.queryByRole("button", { name: "移除文件 original.txt" })).not.toBeInTheDocument();
    page.changeWorkspace(workspaceID);
  }
  expect(screen.getByRole("button", { name: "移除文件 original.txt" })).toBeInTheDocument();
  expect(paste).toHaveBeenCalledTimes(1);
  expect(client.uploadWorkspaceFile).not.toHaveBeenCalled();
  page.queries.clear();
});

it.each(["empty Files marker", "text-only fallback", "bridge error", "rejected file", "wrong workspace receipt"])(
  "keeps admission feedback when a native retry adds nothing: %s", async (outcome) => {
    const { paste } = nativeBridge(), client = fixture(), page = mount(client, true);
    rejectNativeGesture(page.queries);
    expect(paste).not.toHaveBeenCalled();
    if (outcome === "bridge error") paste.mockRejectedValueOnce(new Error("Clipboard read failed"));
    if (outcome === "wrong workspace receipt") paste.mockResolvedValueOnce({
      ...nativeReceipt(await nativeFile("foreign.txt")), workspace_id: "workspace-other",
    });
    if (outcome === "rejected file") paste.mockResolvedValueOnce({ ...nativeReceipt(),
      rejected: [{ name: "large.txt", code: "TOO_LARGE", message: "File exceeds the limit" }] });
    if (outcome === "text-only fallback") {
      const input = screen.getByRole("textbox");
      fireEvent.keyDown(input, { key: "v", ctrlKey: true });
      expect(fireEvent.paste(input, { clipboardData: { ...nativeFilesMarker, types: ["text/plain"], getData: () => "text" } })).toBe(true);
    } else nativeFileGesture();
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)); });
    expect(paste).toHaveBeenCalledTimes(1);
    if (outcome === "wrong workspace receipt") expect(screen.getByText(/原生粘贴结果无法可靠核对/u)).toBeInTheDocument();
    if (outcome === "bridge error") expect(screen.getByText("Clipboard read failed")).toBeInTheDocument();
    if (outcome === "rejected file") expect(screen.getByText("large.txt：File exceeds the limit")).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent(busyRejection);
    expect(screen.queryByRole("button", { name: /^移除文件 /u })).not.toBeInTheDocument();
    expect(client.uploadWorkspaceFile).not.toHaveBeenCalled();
    page.queries.clear();
  },
);

it("keeps the rejection and the saved native receipt when the draft has no room for the retry", async () => {
  const { paste } = nativeBridge(), client = fixture(), page = mount(client, true);
  const full = nativeReceipt(...await Promise.all(["1.txt", "2.txt", "3.txt", "4.txt"].map(nativeFile)));
  paste.mockResolvedValueOnce(full).mockResolvedValueOnce(nativeReceipt(await nativeFile("extra.txt")));
  await act(async () => nativeFileGesture());
  expect(screen.getAllByRole("button", { name: /^移除文件 /u })).toHaveLength(4);
  rejectNativeGesture(page.queries);
  await act(async () => nativeFileGesture());
  expect(screen.getByRole("alert")).toHaveTextContent(busyRejection);
  expect(screen.getByText(/附件数量超过上限/u)).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "加入已保存的附件" })).toBeEnabled();
  expect(screen.queryByRole("button", { name: "移除文件 extra.txt" })).not.toBeInTheDocument();
  expect(paste).toHaveBeenCalledTimes(2);
  page.queries.clear();
});

it.each(["draft", "receipt"])("keeps the busy rejection if the native retry cannot persist its %s", async (write) => {
  const { paste } = nativeBridge(), client = fixture(), page = mount(client, true);
  paste.mockResolvedValueOnce(nativeReceipt(await nativeFile("retry.txt")));
  rejectNativeGesture(page.queries);
  const setItem = Storage.prototype.setItem;
  let denied = false;
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(function (this: Storage, key, bytes) {
    if (decodeURIComponent(key).includes(write === "draft" ? "draft-document:" : "native-clipboard:")) {
      const record = JSON.parse(bytes).value;
      if (write === "draft" ? record?.version === "v2_draft_document.v1" :
        record?.version === "v2_native_clipboard_recovery.v1" && record.added === true) {
        denied = true; throw new DOMException("disk full", "QuotaExceededError");
      }
    }
    setItem.call(this, key, bytes);
  });
  await act(async () => nativeFileGesture());
  expect(denied).toBe(true);
  expect(screen.getByText(busyRejection)).toBeInTheDocument();
  expect(screen.getAllByText(/无法保存本机恢复数据/u).length).toBeGreaterThan(0);
  expect(screen.getByRole("button", { name: "加入已保存的附件" })).toBeEnabled();
  expect(paste).toHaveBeenCalledTimes(1);
  page.queries.clear();
});

it("does not clear feedback or overwrite a native journal damaged while the retry was in flight", async () => {
  const { paste } = nativeBridge(), client = fixture(), page = mount(client, true);
  const receipt = nativeReceipt(await nativeFile("unconfirmed.txt"));
  let finish!: (value: typeof receipt) => void;
  paste.mockImplementationOnce(() => new Promise((resolve) => { finish = resolve; }));
  rejectNativeGesture(page.queries);
  nativeFileGesture();
  const key = Object.keys(localStorage).find((key) => decodeURIComponent(key).includes("native-clipboard:"))!;
  localStorage.setItem(key, "{"); notifyStorage(key);
  await act(async () => finish(receipt));
  expect(screen.getByRole("alert")).toHaveTextContent(busyRejection);
  expect(localStorage.getItem(key)).toBe("{");
  expect(screen.queryByRole("button", { name: "移除文件 unconfirmed.txt" })).not.toBeInTheDocument();
  expect(paste).toHaveBeenCalledTimes(1);
  page.queries.clear();
});

it("reports a keyboard paste advertising native files, but not unconfirmed text or explicit plain-text paste", async () => {
  const { paste } = nativeBridge(), client = fixture(), page = mount(client, true, "");
  const input = screen.getByRole("textbox");
  const text = { files: [], items: [], types: ["text/plain"], getData: () => "keep this text" };
  const marked = { ...text, types: ["Files", "text/plain"] };

  fireEvent.keyDown(input, { key: "v", ctrlKey: true });
  expect(fireEvent.paste(input, { clipboardData: text })).toBe(true);
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)); });
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  fireEvent.keyDown(input, { key: "v", metaKey: true, shiftKey: true });
  expect(fireEvent.paste(input, { clipboardData: { ...marked, files: [fixtureFile()] } })).toBe(true);
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();

  fireEvent.keyDown(input, { key: "v", metaKey: true });
  expect(fireEvent.paste(input, { clipboardData: marked })).toBe(true);
  expect(screen.getByRole("alert")).toHaveTextContent("先选择项目");
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)); });
  expect(paste).not.toHaveBeenCalled();
  expect(client.uploadWorkspaceFile).not.toHaveBeenCalled();
  page.queries.clear();
});

it("does not revive a DOM file gesture after discarding a damaged record; a fresh paste imports exactly once", async () => {
  const { paste } = nativeBridge(), { client, key, page } = await mountWithPendingFile();
  const input = screen.getByRole("textbox");
  const file = new File(["new bytes"], "new-file.txt", { type: "text/plain" });
  const data = { files: [file], items: [], types: ["Files"], getData: () => "" };
  localStorage.setItem(key, "{"); notifyStorage(key);
  fireEvent.keyDown(input, { key: "v", ctrlKey: true });
  fireEvent.click(screen.getByRole("button", { name: "丢弃文件上传记录" }));
  fireEvent.paste(input, { clipboardData: data });
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)); });
  expect(client.uploadWorkspaceFile).toHaveBeenCalledTimes(1); // original upload only
  expect(paste).not.toHaveBeenCalled();

  fireEvent.keyDown(input, { key: "v", ctrlKey: true });
  fireEvent.paste(input, { clipboardData: data });
  await screen.findByRole("button", { name: "移除文件 new-file.txt" });
  expect(client.uploadWorkspaceFile).toHaveBeenCalledTimes(2);
  expect(paste).not.toHaveBeenCalled();
  page.queries.clear();
});

it.each(["DOM Files without File objects", "keyboard fallback", "paste menu"] as const)(
  "does not start native clipboard import with a damaged file journal: %s", async (route) => {
    const { paste } = nativeBridge();
    const { client, page, key } = await mountWithPendingFile();
    localStorage.setItem(key, "{"); notifyStorage(key);
    const discard = screen.getByRole("button", { name: "丢弃文件上传记录" });
    const pasteOnce = async () => {
      const input = screen.getByRole("textbox");
      if (route === "DOM Files without File objects") await act(async () => {
        fireEvent.paste(input, { clipboardData: { files: [], items: [], types: ["Files"] } });
      });
      if (route === "keyboard fallback") {
        fireEvent.keyDown(input, { key: "v", ctrlKey: true });
        await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)); });
      }
      if (route === "paste menu") {
        fireEvent.click(screen.getByRole("button", { name: "添加附件" }));
        await act(async () => { fireEvent.click(screen.getByRole("menuitem", { name: "粘贴文件" })); });
        // A disabled menu item leaves the menu open.
        if (screen.queryByRole("menu")) fireEvent.keyDown(screen.getByRole("menu"), { key: "Escape" });
      }
    };
    await pasteOnce();
    expect(paste).not.toHaveBeenCalled();
    expect(Object.keys(localStorage).filter((key) => decodeURIComponent(key).includes("native-clipboard:"))).toHaveLength(0);
    expect(localStorage.getItem(key)).toBe("{");
    fireEvent.click(discard);
    await pasteOnce();
    expect(paste).toHaveBeenCalledExactlyOnceWith({ version: "desktop_clipboard_files.v1", workspace_id: workspaceID,
      operation_key: expect.stringMatching(/^native-paste-/) });
    expect(client.uploadWorkspaceFile).toHaveBeenCalledTimes(1);
    page.queries.clear();
  },
);

it("checks file admission at both ends of a deferred keyboard paste", async () => {
  const { paste } = nativeBridge(), { key, page } = await mountWithPendingFile();
  const original = localStorage.getItem(key)!, input = screen.getByRole("textbox");
  const changeRecord = (bytes: string) => { localStorage.setItem(key, bytes); notifyStorage(key); };
  const nextTask = () => act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)); });

  changeRecord("{");
  fireEvent.keyDown(input, { key: "v", ctrlKey: true });
  changeRecord(original);
  await nextTask();
  expect(paste).not.toHaveBeenCalled();

  fireEvent.keyDown(input, { key: "v", ctrlKey: true });
  changeRecord("{");
  await nextTask();
  expect(paste).not.toHaveBeenCalled();
  page.queries.clear();
});

it("keeps an existing native receipt recoverable while a damaged upload blocks new imports", async () => {
  const { paste, inspect } = nativeBridge(), { key, file, page } = await mountWithPendingFile();
  localStorage.setItem(key, "{"); notifyStorage(key);
  const operationKey = "native-paste-already-stored", attachment = await metadata(file);
  const nativeKey = key.slice(0, key.lastIndexOf(":") + 1) + encodeURIComponent(`native-clipboard:${JSON.stringify([workspaceID, ""])}:${operationKey}`);
  localStorage.setItem(nativeKey, JSON.stringify({ version: "v2_recovery.v1", value: {
    version: "v2_native_clipboard_recovery.v1", workspaceID, threadID: "", operationKey, createdAt: new Date(0).toISOString(),
    result: { version: "desktop_clipboard_files.v1", workspace_id: workspaceID, status: "processed",
      batch_complete: true, images: [], attachments: [attachment], rejected: [] },
  } }));
  notifyStorage(nativeKey);
  fireEvent.click(screen.getByRole("button", { name: "加入已保存的附件" }));
  await screen.findByRole("button", { name: `移除文件 ${file.name}` });
  expect(localStorage.getItem(nativeKey)).toBeNull();
  expect(localStorage.getItem(key)).toBe("{");
  expect(screen.getByRole("button", { name: "发送消息" })).toBeDisabled();
  expect(paste).not.toHaveBeenCalled();
  expect(inspect).not.toHaveBeenCalled();
  page.queries.clear();
});

it("rechecks current upload bytes before sending or importing without waiting for a storage event", async () => {
  const { paste } = nativeBridge(), { client, key, page } = await mountWithPendingFile();
  const original = localStorage.getItem(key)!;
  fireEvent.click(screen.getByRole("button", { name: "不加入本条消息" }));
  fireEvent.change(screen.getByRole("textbox"), { target: { value: "请勿漏发" } });
  expect(screen.getByRole("button", { name: "发送消息" })).toBeEnabled();

  localStorage.setItem(key, original); // another window has not delivered its event yet
  await act(async () => { fireEvent.submit(screen.getByRole("form", { name: "消息编辑器" })); });
  expect(page.submit).not.toHaveBeenCalled();
  expect(screen.getByRole("button", { name: "核对原上传" })).toBeEnabled();
  localStorage.setItem(key, "{");
  fireEvent.paste(screen.getByRole("textbox"), { clipboardData: { files: [], items: [], types: ["Files"] } });
  expect(paste).not.toHaveBeenCalled();
  expect(screen.getByRole("button", { name: "丢弃文件上传记录" })).toBeEnabled();
  expect(localStorage.getItem(key)).toBe("{");
  expect(client.uploadWorkspaceFile).toHaveBeenCalledTimes(1);
  page.queries.clear();
});

it("can retry a denied read without discarding bytes or waiting for another window", async () => {
  const { client, key, page } = await mountWithPendingFile();
  fireEvent.change(screen.getByRole("textbox"), { target: { value: "仍待核对" } });
  const original = localStorage.getItem(key)!, read = Storage.prototype.getItem;
  const failure = vi.spyOn(Storage.prototype, "getItem").mockImplementation(function (this: Storage, name) {
    if (name === key) throw new DOMException("temporarily unavailable", "SecurityError");
    return read.call(this, name);
  });
  notifyStorage(key);
  await act(async () => { fireEvent.submit(screen.getByRole("form", { name: "消息编辑器" })); });
  expect(page.submit).not.toHaveBeenCalled();
  expect(screen.queryByRole("button", { name: "丢弃文件上传记录" })).not.toBeInTheDocument();
  failure.mockRestore();
  fireEvent.click(screen.getByRole("button", { name: "重新读取文件上传记录" }));
  expect(screen.getByRole("button", { name: "核对原上传" })).toBeEnabled();
  expect(screen.getByRole("button", { name: "发送消息" })).toBeDisabled();
  expect(localStorage.getItem(key)).toBe(original);
  expect(client.uploadWorkspaceFile).toHaveBeenCalledTimes(1);
  page.queries.clear();
});
