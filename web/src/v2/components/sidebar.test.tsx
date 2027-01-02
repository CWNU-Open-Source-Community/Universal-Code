import type { ReactElement } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render as renderComponent, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ThreadView, WorkspaceView } from "../../api/types";
import { LocaleProvider, useLocale } from "../../lib/locale";
import { V2SettingsSidebar, V2Sidebar } from "./sidebar";

function render(ui: ReactElement) {
  return renderComponent(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <LocaleProvider>{ui}</LocaleProvider></QueryClientProvider>);
}

beforeEach(() => localStorage.setItem("universal-code.locale.v1", "zh-CN"));

function LocaleSwitch() {
  const { locale, setLocale } = useLocale();
  return <button onClick={() => setLocale(locale === "zh-CN" ? "en-US" : "zh-CN")} type="button">Switch test language</button>;
}

const workspace: WorkspaceView = {
  id: "workspace-1", name: "Universal-Code", created_at: "2026-08-29T00:00:00Z",
};
const thread: ThreadView = {
  id: "thread-1", protocol_version: "thread.v1", workspace_id: workspace.id,
  mission_id: "mission-1", title: "Permission audit", status: "active",
  active_run_id: "run-1", last_run_id: "run-1", version: 3,
  composer_state: "ready", created_at: "2026-08-29T00:00:00Z",
  updated_at: "2026-08-29T00:00:00Z",
};

it("keeps the topic first before and after selection and exposes the full original title", () => {
  const title = "请帮我创建一个网页，内容是一张精细的路线图，主题是周末去海边骑车，带有途经地标和补给点";
  const threads = [{ ...thread, title, version: 1 }, { ...thread, id: "second" }];
  const sidebar = (selectedThreadID: string) => <V2Sidebar threads={threads} workspaces={[workspace]} selectedThreadID={selectedThreadID}
    searchOpen={false} onSearchOpen={vi.fn()} onNewConversation={vi.fn()} onOpenModels={vi.fn()}
    onSelectThread={vi.fn()} onOpenSettings={vi.fn()} onArchive={vi.fn()} />;
  const { rerender } = render(sidebar(thread.id));
  const topic = screen.getByTitle(title);
  expect(topic).toHaveTextContent("周末去海边骑车");
  expect(topic.closest("button")).toHaveAttribute("aria-current", "page");
  rerender(<QueryClientProvider client={new QueryClient()}><LocaleProvider>{sidebar("second")}</LocaleProvider></QueryClientProvider>);
  expect(screen.getByTitle(title)).toHaveTextContent("周末去海边骑车");
  expect(screen.getByTitle(title).closest("button")).not.toHaveAttribute("aria-current");
});

it("hides filters for a new account but keeps a way back from an empty filtered list", () => {
  const change = vi.fn();
  const sidebar = (executionFilter: "" | "running") => <V2Sidebar threads={[]} workspaces={[]} selectedThreadID=""
    searchOpen={false} onSearchOpen={vi.fn()} onNewConversation={vi.fn()} onOpenModels={vi.fn()}
    onSelectThread={vi.fn()} onOpenSettings={vi.fn()} onArchive={vi.fn()}
    executionFilter={executionFilter} onExecutionFilterChange={change} />;
  const first = render(sidebar(""));
  expect(screen.queryByRole("group", { name: "按执行状态筛选" })).not.toBeInTheDocument();
  first.unmount();
  render(sidebar("running"));
  fireEvent.click(screen.getByRole("button", { name: "全部" }));
  expect(change).toHaveBeenCalledWith("");
});

it("shows the same accessible unread marker for pinned and ordinary chats alongside execution status", () => {
  const pinned = { ...thread, id: "pinned-chat", title: "Pinned result", pinned: true, execution_state: "completed" as const };
  render(<V2Sidebar threads={[thread, pinned]} workspaces={[workspace]} selectedThreadID={thread.id}
    searchOpen={false} onSearchOpen={vi.fn()} onNewConversation={vi.fn()} onOpenModels={vi.fn()}
    onSelectThread={vi.fn()} onOpenSettings={vi.fn()} onArchive={vi.fn()}
    unreadThreadIDs={new Set([thread.id, pinned.id])} onReadStateChange={vi.fn()} />);
  for (const item of [thread, pinned]) {
    const row = screen.getByRole("button", { name: item.title });
    expect(row).toHaveAccessibleDescription(expect.stringContaining("未读"));
    expect(row.querySelector(".v2-thread-unread")).toBeInTheDocument();
  }
  expect(screen.getByRole("button", { name: pinned.title })).toHaveAccessibleDescription("已完成 未读");
});

describe("sidebar project moves", () => {
  const destination = { ...workspace, id: "workspace-2", name: "Empty project" };
  const movable: ThreadView = { ...thread, project_workspace_id: workspace.id,
    project_assignment_version: 1, execution_state: "idle" };
  const props = { onArchive: vi.fn(), onNewConversation: vi.fn(), onOpenModels: vi.fn(),
    onOpenSettings: vi.fn(), onSearchOpen: vi.fn(), onSelectThread: vi.fn(),
    searchOpen: false, selectedThreadID: thread.id, workspaces: [workspace, destination],
    onNewInProject: vi.fn() };

  it("reports only rendered chats in pinned, project and local order as groups collapse", async () => {
    const onVisibleChatOrder = vi.fn();
    const pinned = { ...movable, id: "pinned", title: "Pinned", pinned: true };
    const second = { ...movable, id: "second-project", title: "Second project chat", project_workspace_id: destination.id };
    const local = { ...movable, id: "local", title: "Local chat", project_workspace_id: "" };
    const user = userEvent.setup();
    render(<V2Sidebar {...props} threads={[local, second, movable, pinned]} onVisibleChatOrder={onVisibleChatOrder} />);
    expect(onVisibleChatOrder).toHaveBeenLastCalledWith([pinned.id, movable.id, second.id, local.id]);
    await user.click(screen.getByRole("button", { name: workspace.name }));
    expect(onVisibleChatOrder).toHaveBeenLastCalledWith([pinned.id, second.id, local.id]);
    await user.click(screen.getByRole("button", { name: "项目" }));
    expect(onVisibleChatOrder).toHaveBeenLastCalledWith([pinned.id, local.id]);
    await user.click(screen.getByRole("button", { name: "项目" }));
    await user.click(screen.getByRole("button", { name: workspace.name }));
    expect(onVisibleChatOrder).toHaveBeenLastCalledWith([pinned.id, movable.id, second.id, local.id]);
  });

  it("collapses projects without hiding local chats and can expand all projects again", async () => {
    const user = userEvent.setup();
    render(<V2Sidebar {...props} threads={[movable, { ...movable, id: "local", title: "本地草稿", project_workspace_id: "" }]} />);
    await user.click(screen.getByRole("button", { name: "Universal-Code" }));
    expect(screen.queryByRole("button", { name: thread.title })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "本地草稿" })).toBeInTheDocument();
    await user.click(screen.getByLabelText("项目选项"));
    await user.click(screen.getByRole("button", { name: "展开所有项目" }));
    expect(screen.getByRole("button", { name: thread.title })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "项目" }));
    expect(screen.queryByRole("region", { name: "项目 Universal-Code" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "本地草稿" })).toBeInTheDocument();
  });

  it("drops a known chat into an empty project without changing selection optimistically", () => {
    const onMoveThread = vi.fn();
    render(<V2Sidebar {...props} threads={[movable]} onMoveThread={onMoveThread} />);
    const row = screen.getByRole("button", { name: thread.title });
    const target = screen.getByRole("region", { name: "项目 Empty project" });
    const data = new Map<string, string>();
    const dataTransfer = { setData: (key: string, value: string) => data.set(key, value), getData: (key: string) => data.get(key) ?? "" };
    fireEvent.dragStart(row, { dataTransfer });
    fireEvent.dragOver(target, { dataTransfer });
    expect(target).toHaveClass("is-drop-target");
    fireEvent.drop(target, { dataTransfer });
    expect(onMoveThread).toHaveBeenCalledWith(movable, destination.id);
    expect(within(screen.getByRole("region", { name: "项目 Universal-Code" })).getByRole("button", { name: thread.title })).toHaveAttribute("aria-current", "page");
    fireEvent.drop(target, { dataTransfer });
    expect(onMoveThread).toHaveBeenCalledOnce();
  });

  it("does not revisit hidden pins or unrelated workspaces when toggling a group in search", () => {
    const hiddenID = vi.fn();
    const pinned = { ...movable, pinned: true, get id() { hiddenID(); return "hidden-pin"; } };
    const unused = { ...destination, get id() { hiddenID(); return destination.id; } };
    render(<V2Sidebar {...props} searchOpen onNewInProject={undefined}
      threads={[pinned, movable]} workspaces={[unused, workspace]} />);
    hiddenID.mockClear();
    fireEvent.click(screen.getByRole("button", { name: workspace.name }));
    expect(screen.queryByRole("button", { name: movable.title })).not.toBeInTheDocument();
    expect(hiddenID).not.toHaveBeenCalled();
  });

  it("resolves a pin-only drag and prefers a refreshed main-list record for the same ID", () => {
    const onMoveThread = vi.fn();
    const pinned = { ...movable, pinned: true };
    const refreshed = { ...movable, project_workspace_id: destination.id, project_assignment_version: 2 };
    const queryClient = new QueryClient();
    queryClient.setQueryData(["v2", "threads", "active", "pinned", ""], {
      pages: [{ items: [pinned], page: {} }], pageParams: [""],
    });
    const view = (threads: ThreadView[]) => <V2Sidebar {...props} threads={threads} onMoveThread={onMoveThread} />;
    const { rerender } = renderComponent(view([]), { wrapper: ({ children }) =>
      <QueryClientProvider client={queryClient}><LocaleProvider>{children}</LocaleProvider></QueryClientProvider> });
    const row = screen.getByRole("button", { name: pinned.title });
    const target = screen.getByRole("region", { name: "项目 Empty project" });
    const dataTransfer = { setData: vi.fn(), getData: () => pinned.id };
    fireEvent.dragStart(row, { dataTransfer });
    fireEvent.drop(target, { dataTransfer });
    expect(onMoveThread).toHaveBeenCalledExactlyOnceWith(pinned, destination.id);

    onMoveThread.mockClear();
    fireEvent.dragStart(row, { dataTransfer });
    rerender(view([refreshed]));
    fireEvent.drop(target, { dataTransfer });
    expect(onMoveThread).not.toHaveBeenCalled();
    fireEvent.drop(screen.getByRole("region", { name: "项目 本地聊天" }), { dataTransfer });
    expect(onMoveThread).toHaveBeenCalledExactlyOnceWith(refreshed, "");
  });

  it("supports the keyboard project picker and groups local chats separately from their execution folder", async () => {
    const user = userEvent.setup();
    const onMoveThread = vi.fn();
    const local = { ...movable, project_workspace_id: "" };
    render(<V2Sidebar {...props} threads={[local]} onMoveThread={onMoveThread} />);
    expect(within(screen.getByRole("region", { name: "项目 本地聊天" })).getByRole("button", { name: thread.title })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "移动 Permission audit 到项目" }));
    await user.selectOptions(screen.getByRole("combobox", { name: "目标项目" }), destination.id);
    await user.click(screen.getByRole("button", { name: "移动" }));
    expect(onMoveThread).toHaveBeenCalledWith(local, destination.id);
  });

  it("can explicitly move an unlisted project chat to local without mistaking its execution folder for membership", async () => {
    const user = userEvent.setup();
    const onMoveThread = vi.fn();
    const unlisted = { ...movable, project_workspace_id: "unlisted" };
    render(<V2Sidebar {...props} threads={[unlisted]} onMoveThread={onMoveThread} />);
    const open = screen.getByRole("button", { name: "移动 Permission audit 到项目" });
    await user.click(open);
    const picker = screen.getByRole("combobox", { name: "目标项目" });
    expect(picker).toHaveValue("unlisted");
    await user.selectOptions(picker, "");
    expect(screen.getByText("移出项目后保留当前工作目录。")).toBeVisible();
    await user.click(screen.getByRole("button", { name: "取消" }));
    expect(onMoveThread).not.toHaveBeenCalled();
    await user.click(open);
    expect(screen.getByRole("combobox")).toHaveValue("unlisted");
    await user.selectOptions(screen.getByRole("combobox"), "");
    await user.click(screen.getByRole("button", { name: "移动" }));
    expect(onMoveThread).toHaveBeenCalledExactlyOnceWith(unlisted, "");
  });

  it("does not submit a destination that disappeared during a catalogue refresh", async () => {
    const user = userEvent.setup();
    const onMoveThread = vi.fn();
    const view = (workspaces: typeof props.workspaces) =>
      <V2Sidebar {...props} workspaces={workspaces} threads={[movable]} onMoveThread={onMoveThread} />;
    const queryClient = new QueryClient();
    const { rerender } = renderComponent(view([workspace, destination]), { wrapper: ({ children }) =>
      <QueryClientProvider client={queryClient}><LocaleProvider>{children}</LocaleProvider></QueryClientProvider> });
    await user.click(screen.getByRole("button", { name: "移动 Permission audit 到项目" }));
    const picker = screen.getByRole("combobox", { name: "目标项目" });
    await user.selectOptions(picker, destination.id);
    rerender(view([workspace]));
    expect(picker).toHaveValue(workspace.id);
    expect(screen.getByRole("button", { name: "移动" })).toBeDisabled();
    expect(onMoveThread).not.toHaveBeenCalled();
  });

  it("does not let running chats or foreign drag data move projects", () => {
    const onMoveThread = vi.fn();
    render(<V2Sidebar {...props} threads={[{ ...movable, execution_state: "running" }]} onMoveThread={onMoveThread} />);
    expect(screen.getByRole("button", { name: thread.title })).toHaveAttribute("draggable", "false");
    expect(screen.getByRole("button", { name: "移动 Permission audit 到项目" })).toBeDisabled();
    fireEvent.drop(screen.getByRole("region", { name: "项目 Empty project" }), { dataTransfer: { getData: () => thread.id } });
    expect(onMoveThread).not.toHaveBeenCalled();
  });
});

describe("V2Sidebar archive menu", () => {
  it("keeps identically named projects separate by identity and states search coverage", async () => {
    const second = { ...workspace, id: "workspace-2" };
    const user = userEvent.setup();
    const onSelectThread = vi.fn();
    const onLoadMore = vi.fn();
    const onSearchChange = vi.fn();
    render(<V2Sidebar onArchive={vi.fn()} onNewConversation={vi.fn()} onOpenModels={vi.fn()}
      onOpenSettings={vi.fn()} onSearchOpen={vi.fn()} onSelectThread={onSelectThread}
      onLoadMore={onLoadMore} onSearchChange={onSearchChange} hasMore searchOpen selectedThreadID="" workspaces={[workspace, second]}
      threads={[thread, { ...thread, id: "thread-2", workspace_id: second.id }]} />);
    const first = screen.getByRole("region", { name: `项目 ${workspace.name} · ${workspace.id}` });
    const other = screen.getByRole("region", { name: `项目 ${workspace.name} · ${second.id}` });
    await user.click(within(other).getByRole("button", { name: thread.title }));
    expect(onSelectThread).toHaveBeenCalledWith("thread-2");
    expect(within(first).getByRole("button", { name: thread.title })).toBeInTheDocument();
    expect(screen.getByRole("searchbox")).toHaveAttribute("placeholder", "搜索标题与消息正文…");
    expect(screen.getByRole("status")).toHaveTextContent("2 条对话");
    fireEvent.change(screen.getByRole("searchbox", { name: "搜索对话" }), { target: { value: "missing" } });
    expect(onSearchChange).toHaveBeenCalledWith("missing");
    expect(within(first).getByRole("button", { name: thread.title })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "加载更早对话" }));
    expect(onLoadMore).toHaveBeenCalledOnce();
  });
  it("passes the exact selected Thread to the archive confirmation owner", async () => {
    const user = userEvent.setup();
    const onArchive = vi.fn();
    render(<V2Sidebar onArchive={onArchive} onNewConversation={vi.fn()}
      onOpenModels={vi.fn()} onOpenSettings={vi.fn()} onSearchOpen={vi.fn()} onSelectThread={vi.fn()}
      searchOpen={false} selectedThreadID={thread.id} threads={[thread]}
      workspaces={[workspace]} />);

    await user.click(screen.getByRole("button", { name: "Permission audit 聊天选项" }));
    await user.click(screen.getByRole("menuitem", { name: "归档 Permission audit" }));

    expect(onArchive).toHaveBeenCalledTimes(1);
    expect(onArchive).toHaveBeenCalledWith(thread);
  });
});

describe("V2Sidebar execution status", () => {
  const props = { onArchive: vi.fn(), onNewConversation: vi.fn(), onOpenModels: vi.fn(),
    onOpenSettings: vi.fn(), onSearchOpen: vi.fn(), onSelectThread: vi.fn(),
    searchOpen: false, selectedThreadID: thread.id, workspaces: [workspace] };

  it.each([
    ["idle", "空闲"], ["running", "执行中"], ["stopping", "正在停止"], ["stop_failed", "停止失败"],
    ["waiting_approval", "等待审批"], ["paused", "已暂停"], ["completed", "已完成"],
    ["failed", "执行失败"], ["cancelled", "已取消"], ["unknown", "状态未知"],
  ])("describes Go execution state %s independently of composer readiness", (state, label) => {
    render(<V2Sidebar {...props} threads={[{ ...thread, execution_state: state } as ThreadView]} />);
    const row = screen.getByRole("button", { name: thread.title });
    expect(row).toHaveTextContent(label);
    expect(row).toHaveAccessibleDescription(state === "unknown" ? "执行状态未知，请刷新列表重试" : label);
    expect(row).toHaveAttribute("aria-current", "page");
  });

  it.each([[undefined], ["unsupported"], [["idle"]], [{ toString: "idle" }]])("treats missing or invalid state %j as unknown", (state) => {
    render(<V2Sidebar {...props} threads={[{ ...thread, execution_state: state } as ThreadView]} />);
    const row = screen.getByRole("button", { name: thread.title });
    expect(row).toHaveTextContent("状态未知");
    expect(row).not.toHaveTextContent("空闲");
  });

  it("does not display stale idle status after a list read failure and retries the failed operation", async () => {
    const onRetry = vi.fn();
    const onLoadMore = vi.fn();
    render(<V2Sidebar {...props} threads={[{ ...thread, execution_state: "idle" } as ThreadView]}
      hasMore loadFailed onRetry={onRetry} onLoadMore={onLoadMore} />);
    const row = screen.getByRole("button", { name: thread.title });
    expect(row).toHaveTextContent("状态未知");
    expect(row).toHaveAccessibleDescription("本次列表读取失败，执行状态未知");
    expect(row).not.toHaveTextContent("空闲");
    await userEvent.setup().click(screen.getByRole("button", { name: "重试加载对话" }));
    expect(onRetry).toHaveBeenCalledOnce();
    expect(onLoadMore).not.toHaveBeenCalled();
  });

  it.each([false, true])("reports capped result sets without claiming pagination is complete (search=%s)", (searching) => {
    render(<V2Sidebar {...props} threads={[thread]} truncated appliedSearch={searching ? "audit" : ""} />);
    const status = screen.getByRole("status", { name: "对话列表状态" });
    expect(status).toHaveTextContent("结果达到读取上限");
    expect(status).not.toHaveTextContent("全部匹配结果已加载");
    expect(status).not.toHaveTextContent("当前列表已加载完毕");
  });
});

describe("V2 model navigation", () => {
  it("places a dedicated model entry immediately after new conversation", async () => {
    const user = userEvent.setup();
    const onOpenModels = vi.fn();
    render(<V2Sidebar onArchive={vi.fn()} onNewConversation={vi.fn()}
      onOpenModels={onOpenModels} onOpenSettings={vi.fn()} onSearchOpen={vi.fn()}
      onSelectThread={vi.fn()} searchOpen={false} selectedThreadID="" threads={[]}
      workspaces={[]} />);

    const navigation = screen.getByRole("navigation", { name: "对话导航" });
    const actions = within(navigation).getAllByRole("button");
    expect(actions.map((button) => button.textContent)).toEqual([
      expect.stringContaining("新对话"),
      "接入模型",
    ]);
    await user.click(within(navigation).getByRole("button", { name: "接入模型" }));
    expect(onOpenModels).toHaveBeenCalledOnce();
  });

  it("groups app, model, tool and task preferences without duplicate destinations", async () => {
    const user = userEvent.setup();
    const onSelect = vi.fn();
    render(<V2SettingsSidebar onBack={vi.fn()} onSelect={onSelect} section="models" />);

    const navigation = screen.getByRole("navigation", { name: "设置分类" });
    const labels = within(navigation).getAllByRole("button").map((button) => button.textContent);
    expect(labels).toEqual(["常规", "外观", "快捷键", "用量统计", "模型", "网页访问", "扩展", "技能",
      "执行环境", "连接概览", "任务配置", "任务权限"]);
    expect(screen.getByRole("button", { name: "关于" })).toBeVisible();
    expect(labels).not.toContain("智能伙伴");
    const models = within(navigation).getByRole("button", { name: "模型" });
    expect(models).toHaveAttribute("aria-current", "page");
    await user.click(models);
    expect(onSelect).toHaveBeenCalledWith("models");
  });
});

it("opens the dedicated configuration section from Settings", async () => {
  const onSelect = vi.fn();
  render(<V2SettingsSidebar section="configuration" onSelect={onSelect} onBack={vi.fn()} />);
  const entry = screen.getByRole("button", { name: "网页访问" });
  expect(entry).toHaveAttribute("aria-current", "page");
  await userEvent.click(entry);
  expect(onSelect).toHaveBeenCalledExactlyOnceWith("configuration");
});

it("updates both navigation sidebars at runtime and searches the translated settings labels", async () => {
  const user = userEvent.setup();
  const onSelect = vi.fn();
  render(<><LocaleSwitch /><V2Sidebar onArchive={vi.fn()} onNewConversation={vi.fn()}
    onOpenModels={vi.fn()} onOpenSettings={vi.fn()} onSearchOpen={vi.fn()} onSelectThread={vi.fn()}
    searchOpen selectedThreadID={thread.id} threads={[{ ...thread, title: "新对话检查", execution_state: "running" }]}
    workspaces={[{ ...workspace, name: "我的新对话项目" }]} />
    <V2SettingsSidebar section="models" onBack={vi.fn()} onSelect={onSelect} /></>);

  expect(screen.getByRole("navigation", { name: "对话导航" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "新对话检查" })).toHaveAccessibleDescription("执行中");
  await user.click(screen.getByRole("button", { name: "Switch test language" }));

  const navigation = screen.getByRole("navigation", { name: "Conversation navigation" });
  expect(within(navigation).getByRole("button", { name: "New conversation" })).toBeInTheDocument();
  expect(screen.queryByRole("navigation", { name: "对话导航" })).not.toBeInTheDocument();
  const project = screen.getByRole("region", { name: "Project 我的新对话项目" });
  expect(within(project).getByText("我的新对话项目")).toBeInTheDocument();
  expect(within(project).getByRole("button", { name: "新对话检查" })).toHaveAccessibleDescription("Running");
  expect(screen.getByRole("status", { name: "Conversation list status" })).toHaveTextContent("1 conversation");
  expect(screen.getByRole("searchbox", { name: "Search conversations" })).toHaveAttribute("placeholder", "Search titles and message text…");

  const settings = screen.getByRole("navigation", { name: "Settings categories" });
  expect(within(settings).getByRole("button", { name: "Models" })).toHaveAttribute("aria-current", "page");
  await user.type(screen.getByRole("searchbox", { name: "Search settings" }), "MODELS");
  expect(within(settings).getAllByRole("button")).toHaveLength(1);
  await user.click(within(settings).getByRole("button", { name: "Models" }));
  expect(onSelect).toHaveBeenCalledExactlyOnceWith("models");
  await user.type(screen.getByRole("searchbox", { name: "Search settings" }), "xxxx");
  expect(within(settings).getByRole("status")).toHaveTextContent("No matching settings");

  await user.clear(screen.getByRole("searchbox", { name: "Search settings" }));
  expect(within(settings).queryByRole("status")).toBeNull();
  await user.click(screen.getByRole("button", { name: "Switch test language" }));
  expect(screen.getByRole("navigation", { name: "设置分类" })).toBeInTheDocument();
  expect(screen.getByRole("region", { name: "项目 我的新对话项目" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "新对话检查" })).toHaveAccessibleDescription("执行中");
});


it.each([["PowerShell", "terminal"], ["MCP", "mcp"], ["LSP", "lsp"], ["插件", "plugins"], ["Docker", "environment"],
  ["域名", "configuration"], ["浏览器", "browser"], ["间距", "records"], ["定价", "model-pricing"], ["诊断", "model-diagnostics"]])(
  "opens the destination for %s and restores the categories", async (input, expected) => {
    const user = userEvent.setup();
    const onSelect = vi.fn();
    render(<V2SettingsSidebar section="general" onSelect={onSelect} onBack={vi.fn()} />);
    const search = screen.getByRole("searchbox", { name: "搜索设置" });
    await user.type(search, input);
    await user.keyboard("{Enter}");
    expect(onSelect).toHaveBeenCalledExactlyOnceWith(expected);
    expect(search).toHaveValue("");
    expect(screen.getByRole("button", { name: "常规" })).toBeVisible();
  },
);

it("keeps keyboard focus when the clicked search result leaves the sidebar", async () => {
  const user = userEvent.setup();
  const onSelect = vi.fn();
  render(<V2SettingsSidebar section="general" onSelect={onSelect} onBack={vi.fn()} />);
  const search = screen.getByRole("searchbox", { name: "搜索设置" });
  await user.type(search, "PowerShell");
  await user.click(screen.getByRole("button", { name: "内置终端" }));
  expect(onSelect).toHaveBeenCalledExactlyOnceWith("terminal");
  expect(search).toHaveFocus();
  expect(search).toHaveValue("");
});
