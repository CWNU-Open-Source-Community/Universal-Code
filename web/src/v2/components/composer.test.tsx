import type { ReactElement } from "react";
import type { RenderOptions } from "@testing-library/react";
import { LocaleProvider, useLocale } from "../../lib/locale";
import { act, fireEvent, render as renderComponent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { APIRequestError, type APIClient } from "../../api/client";
import type { WorkspaceView } from "../../api/types";
import { V2Composer, v2ComposerNotSubmitted } from "./composer";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { V2RecoveryProvider } from "../recovery-storage";
import { useV2DraftDocument, type V2ManagedDraft } from "../draft-context";
import type { ComponentProps } from "react";
import { fullPermissionNotReadyMessage } from "../../lib/local-ui-message";

const client = {} as APIClient;
const workspaces: WorkspaceView[] = [
  { id: "workspace-1", name: "Universal-Code", created_at: "2026-08-29T00:00:00Z" },
];

type ComposerSubmit = ComponentProps<typeof V2Composer>["onSubmit"];

function renderComposer(onSubmit: ComposerSubmit = vi.fn(async () => undefined), workspaceID = "workspace-1") {
  const onWorkspaceChange = vi.fn();
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <V2Composer client={client} onSubmit={onSubmit}
    onWorkspaceChange={onWorkspaceChange} threadID="" workspaceID={workspaceID}
    workspaces={workspaces} /></QueryClientProvider>);
  return { onSubmit, onWorkspaceChange };
}

describe("V2Composer", () => {
  describe.each([true, false])("editor sizing (plain=%s)", (plain) => {
    let previousTheme: string | undefined;
    beforeEach(() => {
      previousTheme = document.documentElement.dataset.universalCodeTheme;
      document.documentElement.dataset.universalCodeTheme = "glass";
      localStorage.setItem("universal-code.composer-plain-text", String(plain));
    });
    afterEach(async () => {
      await act(async () => {
        if (previousTheme) document.documentElement.dataset.universalCodeTheme = previousTheme;
        else delete document.documentElement.dataset.universalCodeTheme;
      });
    });

    async function startManagedSubmission(mode: "glass" | "compact" = "glass") {
      const queries = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const scopeID = crypto.randomUUID();
      let draft!: V2ManagedDraft;
      let finish!: () => void;
      let fail!: (error: Error) => void;
      const submit = vi.fn<ComposerSubmit>(() => new Promise<void>((resolve, reject) => { finish = resolve; fail = reject; }));
      function Harness({ workspaceID }: { workspaceID: string }) {
        draft = useV2DraftDocument(workspaceID)!;
        return <V2Composer client={client} onSubmit={submit} onWorkspaceChange={vi.fn()}
          threadID="" workspaceID={workspaceID} workspaces={workspaces} />;
      }
      const editor = (workspaceID: string) => <QueryClientProvider client={queries}>
        <V2RecoveryProvider client={{ baseURL: "/api/v1" }} scopeID={scopeID}>
          <Harness workspaceID={workspaceID} />
        </V2RecoveryProvider>
      </QueryClientProvider>;
      if (mode === "compact") document.documentElement.dataset.universalCodeTheme = "dark";
      const view = render(editor("workspace-1"));
      const write = (text: string) => act(() => draft.changeText(text));
      const attach = () => act(() => {
        draft.document.update(draft.scope, { attachments: [
          { id: "file-a", workspace_id: "workspace-1", name: "notes.txt", sha256: "a".repeat(64),
            mime_type: "text/plain", byte_size: 4, readability: "stored_only", text_bytes: 0, redacted: false },
        ] }, draft.state.ref);
      });
      const user = userEvent.setup();
      const enlarge = () => user.click(screen.getByRole("button", { name: "放大输入框" }));
      if (mode === "compact") {
        await user.click(screen.getByRole("button", { name: "展开消息编辑器" }));
        attach();
      } else {
        write("Draft");
        await enlarge();
      }
      await user.click(screen.getByRole("button", { name: "发送消息" }));
      expect(submit).toHaveBeenCalledOnce();
      const version = submit.mock.calls[0][3]!;
      const input = screen.getByRole("textbox", { name: "开始新对话" });
      return { input, frame: input.closest(".v2-file-path-input"), write, attach, enlarge,
        expectText(text: string) {
          if (plain) expect(input).toHaveValue(text);
          else expect(input.textContent).toBe(text);
        },
        admit: () => act(() => { draft.document.settle(version.scope, version.ref); }),
        succeed: () => act(async () => finish()),
        reject: () => act(async () => fail(new Error("offline"))),
        switchTo: (workspaceID: string) => view.rerender(editor(workspaceID)),
      };
    }

    it("collapses and focuses the ordinary compact editor after a file-only draft settles", async () => {
      const send = await startManagedSubmission("compact");
      const form = send.input.closest("form");
      expect(form).toHaveAttribute("data-editor-expanded", "true");
      send.admit();
      await send.succeed();
      expect(form).toHaveAttribute("data-editor-expanded", "false");
      expect(send.input).toHaveFocus();
    });

    it("does not clear a re-opened legacy workspace with an identical draft", async () => {
      let finish!: () => void;
      const submit = vi.fn(() => new Promise<void>((resolve) => { finish = resolve; }));
      const change = vi.fn();
      const queries = new QueryClient();
      const editor = (workspaceID: string) => <QueryClientProvider client={queries}>
        <V2Composer client={client} onSubmit={submit} onWorkspaceChange={vi.fn()} onDraftChange={change}
          threadID="" workspaceID={workspaceID} workspaces={workspaces} draft="Draft" />
      </QueryClientProvider>;
      const view = render(editor("workspace-1"));
      await userEvent.setup().click(screen.getByRole("button", { name: "发送消息" }));
      view.rerender(editor("workspace-2"));
      view.rerender(editor("workspace-1"));
      await act(async () => finish());
      expect(change).not.toHaveBeenCalled();
    });

    it("restores the editor after success when admission already cleared the submitted version", async () => {
      const send = await startManagedSubmission();
      send.admit();
      send.expectText("");
      expect(send.frame).toHaveAttribute("data-large");
      await send.succeed();
      expect(send.frame).not.toHaveAttribute("data-large");
    });

    it.each(["Draft", "Another draft"])("preserves a newer draft and its editor when the original send resolves (%s)", async (text) => {
      const send = await startManagedSubmission();
      send.admit();
      send.write(text);
      const restore = screen.getByRole("button", { name: "还原输入框" });
      act(() => restore.focus());
      await send.succeed();
      send.expectText(text);
      expect(send.frame).toHaveAttribute("data-large");
      expect(restore).toHaveFocus();
    });

    it.each([true, false])("ignores late success after switching workspaces (returned=%s)", async (returned) => {
      const send = await startManagedSubmission();
      send.admit();
      send.switchTo("workspace-2");
      if (returned) send.switchTo("workspace-1");
      await send.enlarge();
      await send.succeed();
      expect(send.frame).toHaveAttribute("data-large");
    });

    it("respects an explicit resize after admission", async () => {
      const send = await startManagedSubmission();
      send.admit();
      fireEvent.click(screen.getByRole("button", { name: "还原输入框" }));
      await send.enlarge();
      await send.succeed();
      expect(send.frame).toHaveAttribute("data-large");
    });

    it("preserves the enlarged editor for a new file-only draft", async () => {
      const send = await startManagedSubmission();
      send.admit();
      send.attach();
      await send.succeed();
      send.expectText("");
      expect(send.frame).toHaveAttribute("data-large");
    });

    it("keeps the draft enlarged on failure", async () => {
      const send = await startManagedSubmission();
      await send.reject();
      send.expectText("Draft");
      expect(send.frame).toHaveAttribute("data-large");
    });

    it("resizes the glass editor in place without losing the draft", async () => {
      const onSubmit = vi.fn(async () => undefined);
      render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <V2Composer client={client} onSubmit={onSubmit} onWorkspaceChange={vi.fn()}
          threadID="" workspaceID="workspace-1" workspaces={workspaces} draft="Draft" />
      </QueryClientProvider>);
      const user = userEvent.setup();
      const input = screen.getByRole("textbox", { name: "开始新对话" });
      const frame = input.closest(".v2-file-path-input");
      await user.click(screen.getByRole("button", { name: "放大输入框" }));
      expect(frame).toHaveAttribute("data-large", "true");
      expect(input).toHaveFocus();
      if (plain) expect(input.style.height).toBe("");
      const restore = screen.getByRole("button", { name: "还原输入框" });
      act(() => restore.focus());
      await user.keyboard("{Enter}");
      expect(frame).not.toHaveAttribute("data-large");
      expect(screen.getByRole("textbox", { name: "开始新对话" })).toBe(input);
      expect(input).toHaveFocus();
      if (plain) {
        expect(input).toHaveValue("Draft");
        expect(input.style.height).not.toBe("");
      } else expect(input).toHaveTextContent("Draft");
      expect(onSubmit).not.toHaveBeenCalled();
      await user.click(screen.getByRole("button", { name: "放大输入框" }));
      await user.click(screen.getByRole("button", { name: "发送消息" }));
      expect(onSubmit).toHaveBeenCalledWith("Draft");
      expect(frame).not.toHaveAttribute("data-large");
      expect(input).toHaveFocus();
    });
  });

  it("keeps local-chat text editable but blocks late attachments and a second creation while the first is pending", async () => {
    localStorage.setItem("universal-code.composer-plain-text", "true");
    let finish!: () => void;
    const submit = vi.fn(() => new Promise<void>((resolve) => { finish = resolve; }));
    const upload = vi.fn();
    const localClient = { hasThreadControl: true, uploadWorkspaceFile: upload } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2Composer client={localClient} onSubmit={submit} onWorkspaceChange={vi.fn()} threadID=""
        workspaceID="private-chat" projectID="" allowProjectless workspaces={[]} />
    </QueryClientProvider>);
    const user = userEvent.setup();
    const input = screen.getByRole("textbox", { name: "开始新对话" });
    await user.type(input, "第一条消息");
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    expect(screen.getByRole("button", { name: "添加附件" })).toBeDisabled();
    await user.clear(input); await user.type(input, "创建期间继续写下的草稿");
    expect(screen.getByRole("button", { name: "发送消息" })).toBeDisabled();
    fireEvent.drop(input, { dataTransfer: { files: [new File(["late"], "late.txt", { type: "text/plain" })] } });
    expect(upload).not.toHaveBeenCalled();
    expect(submit).toHaveBeenCalledOnce();
    await act(async () => finish());
    expect(input).toHaveValue("创建期间继续写下的草稿");
    expect(screen.getByRole("button", { name: "添加附件" })).toBeEnabled();
  });
  it("keeps the next-message action beside the draft and focuses the editor without submitting", async () => {
    localStorage.setItem("universal-code.composer-plain-text", "true");
    const onStartNextMessage = vi.fn();
    const onSubmit = vi.fn(async () => undefined);
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2Composer client={client} onSubmit={onSubmit} onWorkspaceChange={vi.fn()} threadID=""
        workspaceID="workspace-1" workspaces={workspaces} draft="已发送的正文" onDraftChange={vi.fn()}
        onStartNextMessage={onStartNextMessage} />
    </QueryClientProvider>);
    const action = screen.getByRole("button", { name: "编写下一条" });
    expect(action.closest(".v2-composer-surface")).not.toBeNull();
    expect(action.closest(".v2-composer-footer")).toBeNull();
    await userEvent.setup().click(action);
    expect(onStartNextMessage).toHaveBeenCalledOnce();
    expect(onSubmit).not.toHaveBeenCalled();
    await waitFor(() => expect(screen.getByRole("textbox", { name: "开始新对话" })).toHaveFocus());
  });

  it("changes editor mode from the compact add menu without submitting or losing the draft", async () => {
    localStorage.setItem("universal-code.composer-plain-text", "true");
    const { onSubmit } = renderComposer();
    const user = userEvent.setup();
    await user.type(screen.getByRole("textbox", { name: "开始新对话" }), "保留草稿");
    await user.click(screen.getByRole("button", { name: "添加附件" }));
    await user.click(screen.getByRole("menuitem", { name: "切换为 Markdown 编辑" }));
    expect(screen.getByRole("textbox", { name: "开始新对话" })).toHaveTextContent("保留草稿");
    await user.click(screen.getByRole("button", { name: "添加附件" }));
    await user.click(screen.getByRole("menuitem", { name: "切换为纯文本编辑" }));
    const input = screen.getByRole("textbox", { name: "开始新对话" });
    expect(input).toHaveValue("保留草稿");
    await waitFor(() => expect(input).toHaveFocus());
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it.each([false, true])("respects a newer focus choice after switching editor mode (moved=%s)", (moved) => {
    localStorage.setItem("universal-code.composer-plain-text", "false");
    renderComposer();
    const frames: FrameRequestCallback[] = [];
    const raf = vi.spyOn(window, "requestAnimationFrame").mockImplementation((callback) => {
      frames.push(callback); return frames.length;
    });
    try {
      const toggle = screen.getByRole("button", { name: "切换为纯文本编辑" });
      act(() => toggle.focus());
      fireEvent.click(toggle);
      const workspace = screen.getByRole("combobox", { name: "选择工作区" });
      if (moved) act(() => workspace.focus());
      act(() => { for (const frame of frames.splice(0)) frame(performance.now()); });
      expect(moved ? workspace : screen.getByRole("textbox", { name: "开始新对话" })).toHaveFocus();
    } finally { raf.mockRestore(); }
  });

  it.each(["尚未提交的第三条草稿", "第一条"])("keeps a newer draft when two pending sends finish out of order (%s)", async (newer) => {
    let finishFirst!: () => void;
    let finishSecond!: () => void;
    const onSubmit = vi.fn().mockImplementationOnce(() => new Promise<void>((resolve) => { finishFirst = resolve; }))
      .mockImplementationOnce(() => new Promise<void>((resolve) => { finishSecond = resolve; }));
    renderComposer(onSubmit);
    const user = userEvent.setup();
    const input = screen.getByRole("textbox", { name: "开始新对话" });
    await user.type(input, "第一条");
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    expect(input).toBeEnabled();
    expect(screen.getByRole("button", { name: "发送消息" })).toBeDisabled();
    fireEvent.change(input, { target: { value: "第二条" } });
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    fireEvent.change(input, { target: { value: newer } });
    await act(async () => { finishSecond(); finishFirst(); });
    expect(onSubmit.mock.calls).toEqual([["第一条"], ["第二条"]]);
    expect(input).toHaveValue(newer);
  });

  it("trims and submits a ready message with Enter, then clears and refocuses", async () => {
    const user = userEvent.setup();
    const controls = renderComposer();
    const textarea = screen.getByRole("textbox", { name: "开始新对话" });

    await user.type(textarea, "  检查归档与权限流程  ");
    await user.keyboard("{Enter}");

    await waitFor(() => expect(controls.onSubmit)
      .toHaveBeenCalledWith("检查归档与权限流程"));
    expect(textarea).toHaveValue("");
    expect(textarea).toHaveFocus();
  });

  it("keeps a legacy draft when submission is explicitly deferred", async () => {
    const onSubmit = vi.fn<ComposerSubmit>(async () => v2ComposerNotSubmitted);
    renderComposer(onSubmit);
    const user = userEvent.setup();
    const textarea = screen.getByRole("textbox", { name: "开始新对话" });
    await user.type(textarea, "配置模型后仍要发送的原草稿");
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    await waitFor(() => expect(onSubmit).toHaveBeenCalledTimes(1));
    expect(textarea).toHaveValue("配置模型后仍要发送的原草稿");
  });

  it("keeps a managed draft version when submission is explicitly deferred", async () => {
    const onSubmit = vi.fn<ComposerSubmit>(async () => v2ComposerNotSubmitted);
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <V2RecoveryProvider client={{ baseURL: "/api/v1" }} scopeID="composer-deferred-draft">
        <V2Composer client={client} onSubmit={onSubmit} onWorkspaceChange={() => undefined}
          threadID="" workspaceID="workspace-managed" workspaces={[
            { id: "workspace-managed", name: "Managed", created_at: "2026-09-21T00:00:00Z" },
          ]} />
      </V2RecoveryProvider>
    </QueryClientProvider>);
    const user = userEvent.setup();
    const textarea = screen.getByRole("textbox", { name: "开始新对话" });
    await user.type(textarea, "持久草稿也不能被预检吞掉");
    await user.click(screen.getByRole("button", { name: "发送消息" }));
    await waitFor(() => expect(onSubmit).toHaveBeenCalledTimes(1));
    expect(onSubmit.mock.calls[0]?.[3]).toEqual(expect.objectContaining({
      scope: expect.objectContaining({ workspaceID: "workspace-managed" }),
      ref: expect.objectContaining({ seq: expect.any(Number) }),
    }));
    expect(textarea).toHaveValue("持久草稿也不能被预检吞掉");
  });

  it("keeps failed input visible, reports the error, and clears it on the next edit", async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn().mockRejectedValue(new Error("控制平面暂时不可用"));
    renderComposer(onSubmit);
    const textarea = screen.getByRole("textbox", { name: "开始新对话" });

    await user.type(textarea, "保留这条消息");
    await user.click(screen.getByRole("button", { name: "发送消息" }));

    expect(await screen.findByRole("alert")).toHaveTextContent("控制平面暂时不可用");
    expect(textarea).toHaveValue("保留这条消息");
    await user.type(textarea, "。");
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it.each([
    ["CANCELLED", true, "本轮已停止，输入和已完成的工作已保留。可发送新消息继续。"],
    ["FAILED_PRECONDITION", true, "本轮执行失败，输入和已完成的工作已保留。可发送新消息继续。"],
    ["CANCELLED", undefined, "Unconfirmed cancellation: retain this exact request"],
  ] as const)("uses concise text only for a confirmed failed turn (%s, %s)", async (code, turnFailed, expected) => {
    const reason = new APIRequestError("Unconfirmed cancellation: retain this exact request", code,
      499, "request-original", undefined, undefined, turnFailed);
    renderComposer(vi.fn().mockRejectedValue(reason));
    const input = screen.getByRole("textbox", { name: "开始新对话" });
    fireEvent.change(input, { target: { value: "保留原要求" } });
    fireEvent.click(screen.getByRole("button", { name: "发送消息" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(expected);
    expect(input).toHaveValue("保留原要求");
    expect(reason.message).toBe("Unconfirmed cancellation: retain this exact request");
  });

  it("keeps the safe Full recovery action visible for a sealed failed turn", async () => {
    const reason = new APIRequestError(fullPermissionNotReadyMessage, "FAILED_PRECONDITION", 412, "full-not-ready", undefined, undefined, true);
    renderComposer(vi.fn().mockRejectedValue(reason));
    const input = screen.getByRole("textbox", { name: "开始新对话" });
    fireEvent.change(input, { target: { value: "继续读取文件" } });
    fireEvent.click(screen.getByRole("button", { name: "发送消息" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(fullPermissionNotReadyMessage);
  });

  it.each([
    ["The model reached its output limit. Ask it to continue in smaller steps.", "模型单次输出达到上限"],
    ["unrelated user budget", "本轮执行失败"],
  ])("only suggests smaller steps for a confirmed output limit (%s)", async (message, expected) => {
    const reason = new APIRequestError(message, "RESOURCE_EXHAUSTED", 429, "request-output", undefined, undefined, true);
    renderComposer(vi.fn().mockRejectedValue(reason));
    fireEvent.change(screen.getByRole("textbox", { name: "开始新对话" }), { target: { value: "整理这些文件" } });
    fireEvent.click(screen.getByRole("button", { name: "发送消息" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(expected);
  });

  it("requires a workspace before enabling submission", () => {
    const missing = renderComposer(vi.fn(async () => undefined), "");
    fireEvent.change(screen.getByRole("textbox", { name: "开始新对话" }),
      { target: { value: "有效文字" } });
    expect(screen.getByRole("button", { name: "发送消息" })).toBeDisabled();
    expect(missing.onSubmit).not.toHaveBeenCalled();
  });

  it("rejects content whose UTF-8 payload exceeds 16 KiB", () => {
    renderComposer();
    const oversized = "界".repeat(5_500);
    fireEvent.change(screen.getByRole("textbox", { name: "开始新对话" }),
      { target: { value: oversized } });
    expect(screen.getByText("正文不能超过 16 KiB，可转为文本附件后继续发送。")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "发送消息" })).toBeDisabled();
  });
});

// Retain textarea coverage through the supported plain-text editing mode.
beforeEach(() => localStorage.setItem("universal-code.composer-plain-text", "true"));

it("switches composer controls and the open add menu without changing the draft or workspace name", async () => {
  function LanguageControl() {
    const { locale, setLocale } = useLocale();
    return <select aria-label="Test language" value={locale}
      onChange={(event) => setLocale(event.target.value as "zh-CN" | "en-US")}>
      <option value="zh-CN">中文</option><option value="en-US">English</option>
    </select>;
  }
  const onSubmit = vi.fn(async () => undefined);
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={queries}><LanguageControl />
    <V2Composer client={{ hasThreadControl: true } as APIClient} onSubmit={onSubmit}
      onWorkspaceChange={vi.fn()} threadID="" workspaceID="workspace-1"
      workspaces={[{ ...workspaces[0], name: "用户项目名称" }]} />
  </QueryClientProvider>);
  const user = userEvent.setup();
  const input = screen.getByRole("textbox", { name: "开始新对话" });
  expect(input).toHaveAttribute("placeholder", "输入消息…");
  await user.type(input, "保留中文草稿和代码 const value = 1;");
  await user.click(screen.getByRole("button", { name: "添加附件" }));
  expect(screen.getByRole("menuitem", { name: "添加图片或文件" })).toBeInTheDocument();

  fireEvent.change(screen.getByRole("combobox", { name: "Test language" }), { target: { value: "en-US" } });
  expect(screen.getByRole("textbox", { name: "Start a new conversation" })).toBe(input);
  expect(input).toHaveAttribute("placeholder", "Type a message…");
  expect(input).toHaveValue("保留中文草稿和代码 const value = 1;");
  expect(screen.getByRole("button", { name: "Send message" })).toBeEnabled();
  expect(screen.getByRole("combobox", { name: "Select workspace" })).toHaveDisplayValue("用户项目名称");
  expect(screen.getByRole("button", { name: "Switch to Markdown editing" })).toBeInTheDocument();
  expect(screen.getByRole("menu", { name: "Add content" })).toBeInTheDocument();
  expect(screen.getByRole("menuitem", { name: "Add images or files" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Add attachments" })).toHaveAttribute("aria-expanded", "true");
  expect(onSubmit).not.toHaveBeenCalled();

  fireEvent.change(screen.getByRole("combobox", { name: "Test language" }), { target: { value: "zh-CN" } });
  expect(screen.getByRole("textbox", { name: "开始新对话" })).toBe(input);
  expect(screen.getByRole("menuitem", { name: "添加图片或文件" })).toBeInTheDocument();
  expect(input).toHaveValue("保留中文草稿和代码 const value = 1;");
  queries.clear();
});

function render(ui: ReactElement, options?: RenderOptions) {
  window.localStorage.setItem("universal-code.locale.v1", "zh-CN");
  return renderComponent(ui, { wrapper: LocaleProvider, ...options });
}

it("offers the “/” command menu: Enter inserts the exact match, arguments reach $ARGUMENTS, unmatched sends stay blocked", async () => {
  localStorage.setItem("universal-code.composer-plain-text", "true");
  localStorage.setItem("universal-code.prompt-commands.v1", JSON.stringify({ version: 1, commands: [
    { id: "cmd-1", name: "release-check", title: "Release checklist", body: "Check $ARGUMENTS against the notes.",
      created_at: "2026-10-28T00:00:00Z", updated_at: "2026-10-28T00:00:00Z" },
  ] }));
  const onSubmit = vi.fn(async () => undefined);
  renderComposer(onSubmit);
  const input = screen.getByRole("textbox", { name: "开始新对话" });
  const user = userEvent.setup();

  await user.type(input, "/rel src/main.ts");
  const menu = screen.getByRole("menu", { name: "自定义指令" });
  expect(screen.getByRole("menuitem", { name: /release-check/ })).toBeInTheDocument();

  // Click inserts with the typed arguments.
  await user.click(screen.getByRole("menuitem", { name: /release-check/ }));
  await waitFor(() => expect(menu).not.toBeInTheDocument());
  expect(input).toHaveValue("Check src/main.ts against the notes.");

  // Enter on an exact name match inserts instead of sending a bare token.
  await user.clear(input);
  await user.type(input, "/release-check");
  await user.type(input, "{enter}");
  await waitFor(() => expect(input).toHaveValue("Check  against the notes."));
  expect(onSubmit).not.toHaveBeenCalled();

  // A bare "/" opens the menu showing all available commands.
  await user.clear(input);
  await user.type(input, "/");
  expect(screen.getByRole("menu", { name: "自定义指令" })).toBeInTheDocument();
  expect(screen.getByRole("menuitem", { name: /release-check/ })).toBeInTheDocument();

  // The command manager dialog escapes the composer form via createPortal.
  await user.click(screen.getByRole("menuitem", { name: "管理指令库…" }));
  const dialog = screen.getByRole("dialog", { name: "管理自定义指令" });
  expect(dialog).toBeInTheDocument();
  const composerForm = input.closest("form")!;
  expect(composerForm.contains(dialog)).toBe(false);
  expect(input.closest("[inert]")).not.toBeNull();
  expect(screen.getByRole("textbox", { name: "指令名" })).toHaveFocus();
  await user.tab({ shift: true });
  expect(screen.getByRole("button", { name: "关闭" })).toHaveFocus();
  await user.tab({ shift: true });
  expect(screen.getByRole("button", { name: "删除 /release-check" })).toHaveFocus();
  await user.tab();
  expect(screen.getByRole("button", { name: "关闭" })).toHaveFocus();
  await user.keyboard("{Escape}");
  expect(dialog).not.toBeInTheDocument();
  expect(input).toHaveFocus();
  await user.tab({ shift: true });
  expect(screen.getByRole("menuitem", { name: "管理指令库…" })).toHaveFocus();
  await user.keyboard("{ArrowUp}");
  expect(screen.getByRole("menuitem", { name: /release-check/ })).toHaveFocus();
  await user.keyboard("{Escape}");
  expect(input).toHaveFocus();
  await user.tab({ shift: true });
  await user.keyboard("{Enter}");
  await user.click(screen.getByRole("button", { name: "关闭" }));
  expect(input).toHaveFocus();
  expect(input).toHaveValue("/");
  expect(onSubmit).not.toHaveBeenCalled();

  // Without a confident match, Enter sends the draft as ordinary text and the
  // menu only hints that nothing matched.
  await user.clear(input);
  await user.type(input, "/nowhere");
  expect(screen.getByText("没有匹配的指令。")).toBeInTheDocument();
  await user.type(input, "{enter}");
  await waitFor(() => expect(onSubmit).toHaveBeenCalledWith("/nowhere"));
});
