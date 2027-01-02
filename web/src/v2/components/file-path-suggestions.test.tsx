import { useState } from "react";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { APIClient } from "../../api/client";
import type { WorkspaceExplorerView } from "../../api/types";
import { LocaleProvider } from "../../lib/locale";
import { MarkdownInput } from "./markdown-input";
import { V2Composer } from "./composer";
import { V2RecoveryProvider } from "../recovery-storage";

const digest = "a".repeat(64);
const snapshot = (path: string, kind: "directory" | "file", names: string[] = []): WorkspaceExplorerView => ({
  protocol_version: "workspace_explorer.v1", workspace_id: "workspace", path, kind, content: kind === "file" ? "proof" : "",
  entries: names.map((name) => ({ name, path: path === "." ? name : `${path}/${name}`,
    kind: name.includes(".") ? "file" : "directory", readable: true, size_bytes: 5 })),
  redaction_count: 0, truncated: false, root_path_exposed: false, total_bytes: 0, returned_bytes: 0,
  provenance: { version: "context_provenance.v1", source_kind: kind === "file" ? "workspace_file" : "workspace_listing",
    source_ref: path, content_sha256: digest, instruction_authorized: false },
});
const directory = (path: string) => path === "." ? snapshot(path, "directory", ["src", "资料 目录"])
  : path === "src" ? snapshot(path, "directory", ["component.ts", "context.ts"])
    : path === "资料 目录" ? snapshot(path, "directory", ["说明 文.md"]) : snapshot(path, "file");
const clientWith = (explore = vi.fn(async (_id: string, path: string, _signal?: AbortSignal) => directory(path))) =>
  ({ hasEvidenceAttachment: true, workspaceExplore: explore } as unknown as APIClient);

function Harness({ plain, client, scope = "one", attach = vi.fn(), submit = vi.fn() }: {
  plain: boolean; client: APIClient; scope?: string; attach?: (file: WorkspaceExplorerView) => void; submit?: () => void;
}) {
  const [value, setValue] = useState("");
  return <><MarkdownInput value={value} onChange={setValue} onSubmit={submit} plainText={plain} scope={scope}
    label="Message" placeholder="" disabled={false} inputRef={null}
    filePaths={{ client, workspaceID: "workspace", onAttach: (file, next) => { attach(file); setValue(next); } }} />
    <output data-testid="draft">{value}</output></>;
}
function wrap(queryClient = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } })) {
  return ({ children }: { children: React.ReactNode }) => <LocaleProvider><QueryClientProvider client={queryClient}>
    {children}</QueryClientProvider></LocaleProvider>;
}
function enter(text: string, plain: boolean, caret = text.length) {
  const input = screen.getByRole("textbox");
  act(() => input.focus());
  if (plain) fireEvent.change(input, { target: { value: text, selectionStart: caret, selectionEnd: caret } });
  else fireEvent.paste(input, { clipboardData: { getData: (type: string) => type === "text/plain" ? text : "" } });
  return input;
}
beforeAll(() => Object.defineProperties(Range.prototype, {
  getClientRects: { configurable: true, value: () => [] },
  getBoundingClientRect: { configurable: true, value: () => new DOMRect() },
}));
beforeEach(() => { localStorage.clear(); localStorage.setItem("universal-code.locale.v1", "zh-CN"); });
afterEach(cleanup);

it.each([true, false])("browses directories and attaches the real snapshot with Enter/Tab in plain mode %s", async (plain) => {
  const client = clientWith(); const attach = vi.fn(); const submit = vi.fn();
  render(<Harness plain={plain} client={client} attach={attach} submit={submit} />, { wrapper: wrap() });
  const input = enter("检查 @", plain);
  await screen.findByRole("option", { name: "资料 目录/" });
  fireEvent.keyDown(input, { key: "ArrowDown" });
  fireEvent.keyDown(input, { key: "Tab" });
  await screen.findByRole("option", { name: "说明 文.md" });
  expect(screen.getByTestId("draft")).toHaveTextContent('@"资料 目录/"');
  expect(client.workspaceExplore).toHaveBeenCalledTimes(2);
  fireEvent.keyDown(input, { key: "Enter" });
  await waitFor(() => expect(attach).toHaveBeenCalledWith(expect.objectContaining({ path: "资料 目录/说明 文.md",
    provenance: expect.objectContaining({ content_sha256: digest }) })));
  expect(screen.getByTestId("draft").textContent).toBe('检查 @"资料 目录/说明 文.md" ');
  expect(submit).not.toHaveBeenCalled();
  expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
});

it.each([true, false])("continues browsing a quoted directory with an @ in plain mode %s", async (plain) => {
  const folder = "文档 @home";
  const explore = vi.fn(async (_id: string, path: string) => {
    if (path === ".") return snapshot(path, "directory", [folder]);
    if (path === folder) return snapshot(path, "directory", ["notes.md"]);
    return snapshot(path, "file");
  });
  const attach = vi.fn();
  render(<Harness plain={plain} client={clientWith(explore)} attach={attach} />, { wrapper: wrap() });
  const input = enter("查看 @", plain);
  await screen.findByRole("option", { name: folder + "/" });
  fireEvent.keyDown(input, { key: "Tab" });
  await screen.findByRole("option", { name: "notes.md" });
  expect(attach).not.toHaveBeenCalled();
  fireEvent.keyDown(input, { key: "Enter" });
  await waitFor(() => expect(attach).toHaveBeenCalledWith(expect.objectContaining({ path: folder + "/notes.md" })));
  expect(screen.getByTestId("draft").textContent).toBe('查看 @"文档 @home/notes.md" ');
});

it("filters only the requested directory, preserves surrounding text, and exposes truncation", async () => {
  const explore = vi.fn(async (_id: string, path: string, _signal?: AbortSignal, _mode?: string, name?: string) =>
    name ? snapshot(path, "directory") : { ...directory(path), truncated: true });
  render(<Harness plain client={clientWith(explore)} />, { wrapper: wrap() });
  const input = enter("前文 @src/com 后文", true, "前文 @src/com".length);
  await screen.findByRole("option", { name: "component.ts" });
  expect(screen.queryByRole("option", { name: "context.ts" })).not.toBeInTheDocument();
  expect(explore).toHaveBeenCalledWith("workspace", "src", expect.any(AbortSignal), "directory");
  expect(screen.getByText(/仅列出部分目录条目/)).toBeVisible();
  fireEvent.keyDown(input, { key: "Enter" });
  await waitFor(() => expect(screen.getByTestId("draft")).toHaveTextContent("前文 @src/component.ts 后文"));
  expect((input as HTMLTextAreaElement).selectionStart).toBe("前文 @src/component.ts ".length);
});

it("keeps rich formatting and an ordinary local undo entry", async () => {
  render(<Harness plain={false} client={clientWith()} />, { wrapper: wrap() });
  const input = enter("**重点** @src/com", false);
  await screen.findByRole("option", { name: "component.ts" });
  fireEvent.keyDown(input, { key: "Enter" });
  await waitFor(() => expect(screen.getByTestId("draft")).toHaveTextContent("**重点** @src/component.ts"));
  expect(input.querySelector("strong")).toHaveTextContent("重点");
  fireEvent.keyDown(input, { key: "z", ctrlKey: true });
  await waitFor(() => expect(screen.getByTestId("draft").textContent).not.toContain("component.ts"));
});

it.each([true, false])("keeps file-read failures and ignores closed pending selections in plain mode %s", async (plain) => {
  let finish!: (file: WorkspaceExplorerView) => void;
  const explore = vi.fn((_id: string, path: string) => path.endsWith(".ts")
    ? new Promise<WorkspaceExplorerView>((resolve) => { finish = resolve; }) : Promise.resolve(directory(path)));
  const attach = vi.fn();
  render(<Harness plain={plain} client={clientWith(explore)} attach={attach} />, { wrapper: wrap() });
  const input = enter("检查 @src/com", plain);
  await screen.findByRole("option", { name: "component.ts" });
  fireEvent.keyDown(input, { key: "Enter" });
  await screen.findByText("正在读取文件…");
  fireEvent.keyDown(input, { key: "Escape" });
  fireEvent.select(input);
  fireEvent.keyUp(input, { key: "Escape" });
  await act(async () => finish(snapshot("src/component.ts", "file")));
  expect(attach).not.toHaveBeenCalled();
  expect(screen.getByTestId("draft")).toHaveTextContent("检查 @src/com");
  expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
});

describe.each([true, false])("changing a path while its file is loading (plain: %s)", (plain) => {
  async function start() {
    const reads: { path: string; signal?: AbortSignal; finish: () => void }[] = [];
    const explore = vi.fn((_id: string, path: string, signal?: AbortSignal) => {
      if (path === "src") return Promise.resolve(snapshot(path, "directory", ["component.ts", "context.ts", "config"]));
      if (path === "src/config") return Promise.resolve(snapshot(path, "directory", ["app.json"]));
      // Deliver even cancelled reads so stale results have to be rejected by the picker.
      return new Promise<WorkspaceExplorerView>((resolve) => {
        reads.push({ path, signal, finish: () => resolve(snapshot(path, "file")) });
      });
    });
    const attach = vi.fn(); const submit = vi.fn();
    render(<Harness plain={plain} client={clientWith(explore)} attach={attach} submit={submit} />, { wrapper: wrap() });
    const input = enter("检查 @src/co", plain);
    await screen.findByRole("option", { name: "component.ts" });
    fireEvent.keyDown(input, { key: "Enter" });
    await screen.findByText("正在读取文件…");
    const second = screen.getByRole("option", { name: "context.ts" });
    return { input, second, reads, attach, submit };
  }

  it.each(["keyboard", "click"])("commits only the new file selected by %s", async (method) => {
    const { input, second, reads, attach, submit } = await start();
    fireEvent.keyDown(input, { key: "Enter" });
    expect(reads).toHaveLength(1);
    if (method === "keyboard") {
      fireEvent.keyDown(input, { key: "ArrowDown" });
      expect(second).toHaveAttribute("aria-selected", "true");
      await act(async () => { reads[0].finish(); });
      expect(attach).not.toHaveBeenCalled();
      fireEvent.keyDown(input, { key: "Tab" });
    } else fireEvent.click(second);
    expect(reads[0].signal?.aborted).toBe(true);
    expect(second).toHaveAttribute("aria-selected", "true");
    fireEvent.click(second);
    fireEvent.keyDown(input, { key: "Enter" });
    expect(reads.map((read) => read.path)).toEqual(["src/component.ts", "src/context.ts"]);
    await act(async () => { reads[1].finish(); });
    if (method === "click") await act(async () => { reads[0].finish(); });
    expect(attach).toHaveBeenCalledOnce();
    expect(attach).toHaveBeenCalledWith(expect.objectContaining({ path: "src/context.ts" }));
    expect(screen.getByTestId("draft").textContent).toBe("检查 @src/context.ts ");
    expect(input).toHaveFocus();
    expect(submit).not.toHaveBeenCalled();
  });

  it("opens a directory instead without letting the old file rewrite the draft", async () => {
    const { input, reads, attach } = await start();
    fireEvent.click(screen.getByRole("option", { name: "config/" }));
    expect(reads[0].signal?.aborted).toBe(true);
    await screen.findByRole("option", { name: "app.json" });
    await act(async () => { reads[0].finish(); });
    expect(attach).not.toHaveBeenCalled();
    expect(screen.getByTestId("draft").textContent).toBe("检查 @src/config/");
    expect(input).toHaveFocus();
  });

  it("keeps the replacement pending until Escape even if the old read finishes", async () => {
    const { input, second, reads, attach } = await start();
    expect(second).toHaveAttribute("aria-disabled", "false");
    fireEvent.click(second);
    await act(async () => { reads[0].finish(); });
    expect(screen.getByText("正在读取文件…")).toBeInTheDocument();
    expect(second).toHaveAttribute("aria-selected", "true");
    fireEvent.keyDown(input, { key: "Escape" });
    expect(reads[1].signal?.aborted).toBe(true);
    await act(async () => { reads[1].finish(); });
    expect(screen.queryByRole("listbox")).toBeNull();
    expect(attach).not.toHaveBeenCalled();
    expect(screen.getByTestId("draft").textContent).toBe("检查 @src/co");
  });
});

it.each(["switch", "edit", "mode"])("rejects a late file response after %s", async (change) => {
  let finish!: (file: WorkspaceExplorerView) => void;
  const explore = vi.fn((_id: string, path: string) => path.endsWith(".ts")
    ? new Promise<WorkspaceExplorerView>((resolve) => { finish = resolve; }) : Promise.resolve(directory(path)));
  const client = clientWith(explore); const attach = vi.fn();
  const component = (scope: string, plain = true) => <Harness plain={plain} client={client} attach={attach} scope={scope} />;
  const view = render(component("one"), { wrapper: wrap() });
  const input = enter("@src/com", true);
  await screen.findByRole("option", { name: "component.ts" });
  fireEvent.keyDown(input, { key: "Enter" });
  await screen.findByText("正在读取文件…");
  if (change === "switch") { view.rerender(component("two")); view.rerender(component("one")); }
  else if (change === "mode") view.rerender(component("one", false));
  else enter("新的草稿", true);
  await act(async () => finish(snapshot("src/component.ts", "file")));
  expect(attach).not.toHaveBeenCalled();
});

it.each([true, false])("preserves drafts on read error and does not act during IME in plain mode %s", async (plain) => {
  const client = clientWith(vi.fn(async (_id, path) => {
    if (path.endsWith(".ts")) throw new Error("文件无法读取");
    return directory(path);
  }));
  const submit = vi.fn();
  render(<Harness plain={plain} client={client} submit={submit} />, { wrapper: wrap() });
  const input = enter("@src/com", plain);
  await screen.findByRole("option", { name: "component.ts" });
  fireEvent.keyDown(input, { key: "Enter", isComposing: true });
  expect(client.workspaceExplore).toHaveBeenCalledTimes(1);
  fireEvent.compositionStart(input);
  fireEvent.keyDown(input, { key: "Enter", keyCode: 229 });
  expect(submit).not.toHaveBeenCalled();
  expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
  fireEvent.compositionEnd(input);
  if (!plain) { fireEvent.keyDown(input, { key: "a", ctrlKey: true }); enter("@src/com", false); }
  await screen.findByRole("option", { name: "component.ts" });
  fireEvent.keyDown(input, { key: "Enter" });
  await screen.findByRole("alert");
  expect(screen.getByTestId("draft")).toHaveTextContent("@src/com");
  expect(submit).not.toHaveBeenCalled();
});

it("uses the real composer's draft/reference chain and gives an open listbox Escape priority", async () => {
  localStorage.setItem("universal-code.composer-plain-text", "true");
  const submit = vi.fn(async () => undefined); const stop = vi.fn(() => true);
  render(<V2RecoveryProvider client={{ baseURL: "/api/v1" }} scopeID="path-test">
    <V2Composer client={clientWith()} workspaceID="workspace" threadID="thread" workspaces={[]}
      onSubmit={submit} onStop={stop} onWorkspaceChange={() => undefined} />
  </V2RecoveryProvider>, { wrapper: wrap() });
  const input = enter("检查 @src/com", true);
  await screen.findByRole("option", { name: "component.ts" });
  fireEvent.keyDown(input, { key: "Escape" });
  expect(stop).not.toHaveBeenCalled();
  fireEvent.keyDown(input, { key: "Escape" });
  expect(stop).toHaveBeenCalledOnce();
  enter("检查 @src/cont", true);
  await screen.findByRole("option", { name: "context.ts" });
  fireEvent.keyDown(input, { key: "Enter" });
  await screen.findByRole("button", { name: "移除引用 src/context.ts" });
  fireEvent.keyDown(input, { key: "Enter", ctrlKey: true });
  await waitFor(() => expect(submit).toHaveBeenCalledWith("检查 @src/context.ts",
    [expect.objectContaining({ path: "src/context.ts", digest })], [], expect.any(Object), []));
});

it("closes an old plain-text candidate when a restored draft replaces the value", async () => {
  const client = clientWith();
  const component = (value: string) => <MarkdownInput value={value} onChange={vi.fn()} onSubmit={vi.fn()}
    plainText scope="one" label="Message" placeholder="" disabled={false} inputRef={null}
    filePaths={{ client, workspaceID: "workspace", onAttach: vi.fn() }} />;
  const view = render(component("@src/com"), { wrapper: wrap() });
  const input = screen.getByRole("textbox") as HTMLTextAreaElement;
  act(() => { input.focus(); input.setSelectionRange(input.value.length, input.value.length); });
  fireEvent.select(input);
  await screen.findByRole("option", { name: "component.ts" });
  view.rerender(component("恢复的草稿"));
  expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
  expect(input).toHaveValue("恢复的草稿");
});

it.each([true, false])("resolves an omitted exact entry without reading before selection (plain: %s)", async (plain) => {
  const explore = vi.fn(async (_id: string, path: string, _signal?: AbortSignal, preview?: string, entry?: string) => {
    if (preview === "directory") return entry
      ? snapshot(path, "directory", entry === "zzz-final.ts" ? [entry] : [])
      : { ...snapshot(path, "directory", ["first.ts"]), truncated: true };
    return snapshot(path, "file");
  });
  const attach = vi.fn();
  render(<Harness plain={plain} client={clientWith(explore)} attach={attach} />, { wrapper: wrap() });
  const input = enter("Review @src/zzz-final.ts", plain);
  await screen.findByRole("option", { name: "zzz-final.ts" });
  expect(explore.mock.calls.map((call) => [call[1], call[3], call[4]])).toEqual([
    ["src", "directory", undefined], ["src", "directory", "zzz-final.ts"],
  ]);
  expect(attach).not.toHaveBeenCalled();
  fireEvent.keyDown(input, { key: "Enter" });
  await waitFor(() => expect(attach).toHaveBeenCalledOnce());
  expect(explore.mock.calls.at(-1)?.slice(0, 2)).toEqual(["workspace", "src/zzz-final.ts"]);
});

it("does not invent an entry or report it absent when the underlying scan was truncated", async () => {
  const explore = vi.fn(async (_id: string, path: string, _signal?: AbortSignal, _preview?: string, entry?: string) =>
    ({ ...snapshot(path, "directory", entry ? [] : ["other.ts"]), truncated: true }));
  const attach = vi.fn();
  render(<Harness plain client={clientWith(explore)} attach={attach} />, { wrapper: wrap() });
  const input = enter("Review @src/missing.ts", true);
  await screen.findByText("未能在有限的目录列表内核实此名称。");
  expect(screen.queryAllByRole("option")).toHaveLength(0);
  fireEvent.keyDown(input, { key: "Enter" });
  expect(attach).not.toHaveBeenCalled();
  expect(explore.mock.calls.every((call) => call[3] === "directory")).toBe(true);
});

it.each(["Enter", "Tab"])("does not attach a near match with %s while exact metadata is pending", async (key) => {
  let finish!: (value: WorkspaceExplorerView) => void;
  const explore = vi.fn(async (_id: string, path: string, _signal?: AbortSignal, preview?: string, entry?: string) => {
    if (entry) return new Promise<WorkspaceExplorerView>((resolve) => { finish = resolve; });
    return preview ? { ...snapshot(path, "directory", ["NOTES.md.bak"]), truncated: true } : snapshot(path, "file");
  });
  const attach = vi.fn();
  render(<Harness plain client={clientWith(explore)} attach={attach} />, { wrapper: wrap() });
  const input = enter("Review @src/notes.md", true);
  await screen.findByRole("option", { name: "NOTES.md.bak" });
  fireEvent.keyDown(input, { key });
  expect(screen.getByRole("listbox")).toBeVisible();
  expect(attach).not.toHaveBeenCalled();
  await waitFor(() => expect(typeof finish).toBe("function"));
  await act(async () => finish(snapshot("src", "directory", ["notes.md"])));
  await waitFor(() => expect(attach).toHaveBeenCalledWith(expect.objectContaining({path:"src/notes.md"})));
});

it("discards a deferred exact selection when the user dismisses the suggestions", async () => {
  let finish!: (value: WorkspaceExplorerView) => void;
  const explore = vi.fn(async (_id: string, path: string, _signal?: AbortSignal, _preview?: string, entry?: string) =>
    entry ? new Promise<WorkspaceExplorerView>((resolve) => { finish = resolve; }) :
      { ...snapshot(path, "directory", ["NOTES.md.bak"]), truncated: true });
  const attach = vi.fn();
  render(<Harness plain client={clientWith(explore)} attach={attach} />, { wrapper: wrap() });
  const input = enter("Review @src/notes.md", true);
  await screen.findByRole("option");
  fireEvent.keyDown(input, { key: "Enter" });
  await waitFor(() => expect(typeof finish).toBe("function"));
  fireEvent.keyDown(input, { key: "Escape" });
  await act(async () => finish(snapshot("src", "directory", ["notes.md"])));
  expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
  expect(attach).not.toHaveBeenCalled();
  expect(explore.mock.calls.every((call) => call[3] === "directory")).toBe(true);
});

it("requires a deliberate prefix selection when the exact spelling is outside a bounded check", async () => {
  const explore = vi.fn(async (_id: string, path: string, _signal?: AbortSignal, preview?: string, entry?: string) =>
    preview ? { ...snapshot(path, "directory", entry ? [] : ["NOTES.md.bak"]), truncated: true } : snapshot(path, "file"));
  const attach = vi.fn();
  render(<Harness plain client={clientWith(explore)} attach={attach} />, { wrapper: wrap() });
  const input = enter("Review @src/notes.md", true);
  await screen.findByRole("option");
  await waitFor(() => expect(screen.getByRole("listbox")).toHaveAttribute("aria-busy", "false"));
  fireEvent.keyDown(input, { key: "Enter" });
  await screen.findByText(/无法核实完整名称/);
  expect(attach).not.toHaveBeenCalled();
  fireEvent.keyDown(input, { key: "ArrowDown" });
  fireEvent.keyDown(input, { key: "Enter" });
  await waitFor(() => expect(attach).toHaveBeenCalledWith(expect.objectContaining({ path: "src/NOTES.md.bak" })));
});

describe.each([true, false])("exact attachment selection (plain: %s)", (plain) => {
  const name = "notes.md";
  const backup = "NOTES.md.bak";

  it.each(["Enter", "Tab"])("rechecks the same directory on %s after a new exact match appears", async (key) => {
    let created = false;
    const explore = vi.fn(async (_id: string, path: string, _signal?: AbortSignal, mode?: string) =>
      mode ? snapshot(path, "directory", created ? [backup, name] : [backup]) : snapshot(path, "file"));
    const attach = vi.fn();
    render(<Harness plain={plain} client={clientWith(explore)} attach={attach} />, { wrapper: wrap() });
    const input = enter("@src/no", plain);
    await screen.findByRole("option", { name: backup });
    created = true;
    enter(plain ? `@src/${name}` : "tes.md", plain);
    expect(screen.getByTestId("draft").textContent).toBe(`@src/${name}`);
    fireEvent.keyDown(input, { key });
    await waitFor(() => expect(attach).toHaveBeenCalledOnce());
    expect(explore.mock.calls.filter((call) => !call[3]).map((call) => call[1])).toEqual([`src/${name}`]);
  });

  it.each([false, true])("never implicitly attaches a neighbor for a reserved spelling (truncated: %s)", async (truncated) => {
    const reserved = ".universal-code-edit-note";
    const neighbor = ".Universal-code-edit-note-copy";
    const explore = vi.fn(async (_id: string, path: string, _signal?: AbortSignal, mode?: string, entry?: string) =>
      mode ? { ...snapshot(path, "directory", entry ? [] : [neighbor]), truncated: !entry && truncated } : snapshot(path, "file"));
    const attach = vi.fn(); const submit = vi.fn();
    render(<Harness plain={plain} client={clientWith(explore)} attach={attach} submit={submit} />, { wrapper: wrap() });
    const draft = `Review @src/${reserved}`;
    const input = enter(draft, plain);
    const option = await screen.findByRole("option", { name: neighbor });
    for (const key of ["Tab", "Enter"]) {
      fireEvent.keyDown(input, { key });
      expect(await screen.findByRole("alert")).toBeVisible();
      expect(option).toHaveAttribute("aria-selected", "false");
      expect(screen.getByTestId("draft").textContent).toBe(draft);
    }
    expect(explore.mock.calls.every((call) => call[3] === "directory" && !call[4])).toBe(true);
    expect(attach).not.toHaveBeenCalled(); expect(submit).not.toHaveBeenCalled();
    fireEvent.keyDown(input, { key: "ArrowDown" });
    fireEvent.keyDown(input, { key: "Enter" });
    await waitFor(() => expect(attach).toHaveBeenCalledTimes(1));
    expect(attach).toHaveBeenCalledWith(expect.objectContaining({ path: `src/${neighbor}` }));
  });

  it("defaults to the exact name even when its backup sorts first on the same page", async () => {
    const explore = vi.fn(async (_id: string, path: string, _signal?: AbortSignal, mode?: string) =>
      mode ? snapshot(path, "directory", [backup, name]) : snapshot(path, "file"));
    const attach = vi.fn();
    render(<Harness plain={plain} client={clientWith(explore)} attach={attach} />, { wrapper: wrap() });
    const input = enter(`@src/${name}`, plain);
    expect(await screen.findByRole("option", { name })).toHaveAttribute("aria-selected", "true");
    fireEvent.keyDown(input, { key: "Enter" });
    await waitFor(() => expect(attach).toHaveBeenCalledWith(expect.objectContaining({ path: `src/${name}` })));
  });

  it.each(["listed", "deferred", "settled"])("keeps a %s unavailable exact entry from selecting its backup", async (when) => {
    const offPage = when !== "listed";
    const blocked = snapshot("src", "directory", [name]).entries[0];
    blocked.readable = false; blocked.kind = "blocked";
    let finish!: () => void;
    const explore = vi.fn(async (_id: string, path: string, _signal?: AbortSignal, mode?: string, entry?: string) => {
      if (!mode) return snapshot(path, "file");
      if (entry) {
        if (when === "deferred") await new Promise<void>((resolve) => { finish = resolve; });
        return { ...snapshot(path, "directory"), entries: [blocked] };
      }
      const page = snapshot(path, "directory", [backup]);
      if (!offPage) page.entries.push(blocked);
      return { ...page, truncated: offPage };
    });
    const attach = vi.fn(); const submit = vi.fn();
    render(<Harness plain={plain} client={clientWith(explore)} attach={attach} submit={submit} />, { wrapper: wrap() });
    const input = enter(`@src/${name}`, plain);
    const option = await screen.findByRole("option", { name: backup });
    if (when === "settled") await waitFor(() => expect(screen.getByRole("listbox")).toHaveAttribute("aria-busy", "false"));
    fireEvent.keyDown(input, { key: "Tab" });
    if (when === "deferred") {
      await waitFor(() => expect(typeof finish).toBe("function"));
      await act(async () => finish());
    }
    await screen.findByRole("alert");
    expect(option).toHaveAttribute("aria-selected", "false");
    expect(screen.getByTestId("draft").textContent).toBe(`@src/${name}`);
    expect(screen.queryByRole("option", { name })).not.toBeInTheDocument();
    expect(explore.mock.calls.every((call) => call[3] === "directory")).toBe(true);
    expect(attach).not.toHaveBeenCalled(); expect(submit).not.toHaveBeenCalled();
    fireEvent.keyDown(input, { key: "ArrowDown" });
    fireEvent.keyDown(input, { key: "Enter" });
    await waitFor(() => expect(attach).toHaveBeenCalledWith(expect.objectContaining({ path: `src/${backup}` })));
  });
});

it("does not treat an arrow before any options arrive as an explicit backup choice", async () => {
  let finish!: (listing: WorkspaceExplorerView) => void;
  const explore = vi.fn((_id: string, path: string, _signal?: AbortSignal, mode?: string) => mode
    ? new Promise<WorkspaceExplorerView>((resolve) => { finish = resolve; }) : Promise.resolve(snapshot(path, "file")));
  const attach = vi.fn();
  render(<Harness plain client={clientWith(explore)} attach={attach} />, { wrapper: wrap() });
  const input = enter("@src/notes.md", true);
  await screen.findByText("正在列出目录…");
  fireEvent.keyDown(input, { key: "ArrowDown" });
  const listing = snapshot("src", "directory", ["NOTES.md.bak", "notes.md"]);
  listing.entries[1] = { ...listing.entries[1], kind: "blocked", readable: false };
  await act(async () => finish(listing));
  await screen.findByRole("option", { name: "NOTES.md.bak" });
  fireEvent.keyDown(input, { key: "Enter" });
  await screen.findByRole("alert");
  expect(attach).not.toHaveBeenCalled();
  expect(explore).toHaveBeenCalledTimes(1);
});

describe("path suggestions with cached metadata", () => {
  const backup = "notes.md.bak";
  const exactName = "notes.md";
  const page = (...names: string[]) => snapshot("src", "directory", names);
  const dirKey = ["workspace", "workspace", "directory", "src"];
  const exactKey = ["workspace", "workspace", "directory-entry", "src", exactName];

  it.each(["removed", "failed"])("preserves the draft if rechecking an exact match finds it %s", async (outcome) => {
    let changed = false;
    const explore = vi.fn(async (_id: string, path: string, _signal?: AbortSignal, mode?: string) => {
      if (!mode) return snapshot(path, "file");
      if (!changed) return page(backup, exactName);
      if (outcome === "failed") throw new Error("unavailable");
      return page(backup);
    });
    const attach = vi.fn();
    render(<Harness plain client={clientWith(explore)} attach={attach} />, { wrapper: wrap() });
    const input = enter(`@src/${exactName}`, true);
    await screen.findByRole("option", { name: exactName });
    changed = true;
    fireEvent.keyDown(input, { key: "Enter" });
    expect(await screen.findByRole("alert")).toHaveTextContent(outcome === "failed" ? /无法列出此目录/ : /无法核实完整名称/);
    expect(explore.mock.calls.every((call) => call[3] === "directory")).toBe(true);
    expect(screen.getByTestId("draft").textContent).toBe(`@src/${exactName}`);
    expect(attach).not.toHaveBeenCalled();
  });

  it("keeps Tab completion for an empty prefix on a truncated page", async () => {
    const explore = vi.fn(async (_id: string, path: string, _signal?: AbortSignal, mode?: string) =>
      mode ? { ...page(backup), truncated: true } : snapshot(path, "file"));
    const attach = vi.fn();
    render(<Harness plain client={clientWith(explore)} attach={attach} />, { wrapper: wrap() });
    const input = enter("@src/", true);
    await screen.findByRole("option", { name: backup });
    fireEvent.keyDown(input, { key: "Tab" });
    await waitFor(() => expect(attach).toHaveBeenCalledWith(expect.objectContaining({ path: `src/${backup}` })));
  });

  it.each(["Enter", "Tab"])("ignores a directory response requested before %s", async (key) => {
    const cache = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    cache.setQueryData(dirKey, page(backup));
    const requests: ((value: WorkspaceExplorerView) => void)[] = [];
    const explore = vi.fn(async (_id: string, path: string, _signal?: AbortSignal, mode?: string) =>
      mode ? new Promise<WorkspaceExplorerView>((resolve) => requests.push(resolve)) : snapshot(path, "file"));
    const attach = vi.fn();
    render(<Harness plain client={clientWith(explore)} attach={attach} />, { wrapper: wrap(cache) });
    const input = enter(`@src/${exactName}`, true);
    await screen.findByRole("option", { name: backup });
    expect(requests).toHaveLength(1);
    fireEvent.keyDown(input, { key });
    await act(async () => requests[0](page(backup)));
    await waitFor(() => expect(requests).toHaveLength(2));
    expect(explore.mock.calls.every((call) => call[3] === "directory")).toBe(true);
    await act(async () => requests[1](page(backup, exactName)));
    await waitFor(() => expect(attach).toHaveBeenCalledOnce());
    expect(explore.mock.calls.filter((call) => !call[3]).map((call) => call[1])).toEqual([`src/${exactName}`]);
  });

  it.each([
    { key: "Enter", stage: "debounce" }, { key: "Tab", stage: "debounce" },
    { key: "Enter", stage: "refresh" }, { key: "Tab", stage: "refresh" },
  ])("waits for updated exact metadata on $key during $stage", async ({ key, stage }) => {
    const cache = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 5_000 } } });
    cache.setQueryData(exactKey, page()); // Yesterday's lookup found no exact name.
    let finish!: (value: WorkspaceExplorerView) => void;
    const explore = vi.fn(async (_id: string, path: string, _signal?: AbortSignal, mode?: string, entry?: string) =>
      entry ? new Promise<WorkspaceExplorerView>((resolve) => { finish = resolve; }) :
        mode ? { ...page(backup), truncated: true } : snapshot(path, "file"));
    const attach = vi.fn();
    render(<Harness plain client={clientWith(explore)} attach={attach} />, { wrapper: wrap(cache) });
    const input = enter(`@src/${exactName}`, true);
    await screen.findByRole("option", { name: backup });
    if (stage === "refresh") await waitFor(() => expect(finish).toBeTypeOf("function"));
    else expect(finish).toBeUndefined();
    const oldLookup = finish;
    fireEvent.keyDown(input, { key });
    if (stage === "refresh") await act(async () => oldLookup(page()));
    await waitFor(() => expect(finish).not.toBe(oldLookup));
    expect(explore.mock.calls.every((call) => call[3] === "directory")).toBe(true);
    await act(async () => finish(page(exactName)));
    await waitFor(() => expect(attach).toHaveBeenCalledOnce());
    expect(attach).toHaveBeenCalledWith(expect.objectContaining({ path: `src/${exactName}` }));
    expect(explore.mock.calls.filter((call) => !call[3]).map((call) => call[1])).toEqual([`src/${exactName}`]);
  });

  it.each(["default", "arrow", "click", "disappeared"])("retains the intended %s choice across a directory refresh", async (choice) => {
    const cache = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 5_000 } } });
    cache.setQueryData(dirKey, page(backup, "notes.md.old"));
    let finish!: (value: WorkspaceExplorerView) => void;
    const explore = vi.fn(async (_id: string, path: string, _signal?: AbortSignal, mode?: string) =>
      mode ? new Promise<WorkspaceExplorerView>((resolve) => { finish = resolve; }) : snapshot(path, "file"));
    const attach = vi.fn();
    render(<Harness plain client={clientWith(explore)} attach={attach} />, { wrapper: wrap(cache) });
    const input = enter(`@src/${exactName}`, true);
    const option = await screen.findByRole("option", { name: backup });
    if (choice === "default") fireEvent.keyDown(input, { key: "Enter" });
    if (choice === "arrow" || choice === "disappeared") {
      fireEvent.keyDown(input, { key: "ArrowDown" });
      expect(option).toHaveAttribute("aria-selected", "true");
    }
    if (choice === "click") fireEvent.click(option);
    else expect(explore.mock.calls.every((call) => call[3] === "directory")).toBe(true);
    if (choice === "disappeared") {
      await act(async () => finish(page(exactName, "notes.md.old")));
      await waitFor(() => expect(option).not.toBeInTheDocument());
      fireEvent.keyDown(input, { key: "Tab" });
      await screen.findByRole("alert");
      expect(attach).not.toHaveBeenCalled();
      expect(explore.mock.calls.every((call) => call[3] === "directory")).toBe(true);
      return;
    }
    await act(async () => finish(page(exactName, "notes.md.old", backup)));
    if (choice === "arrow") {
      await screen.findByRole("option", { name: exactName });
      expect(option).toHaveAttribute("aria-selected", "true");
      fireEvent.keyDown(input, { key: "Tab" });
    }
    await waitFor(() => expect(attach).toHaveBeenCalledOnce());
    expect(attach).toHaveBeenCalledWith(expect.objectContaining({ path: `src/${choice === "default" ? exactName : backup}` }));
  });
});
