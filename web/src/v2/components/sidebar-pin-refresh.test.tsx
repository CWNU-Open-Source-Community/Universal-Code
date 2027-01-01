import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { APIClient } from "../../api/client";
import type { ThreadView } from "../../api/types";
import { LocaleProvider } from "../../lib/locale";
import { V2Sidebar } from "./sidebar";

const project = { id: "workspace", name: "Project", created_at: "2026-08-29T00:00:00Z" };
const chat: ThreadView = {
  id: "chat", title: "Project notes", protocol_version: "thread.v1", status: "active",
  workspace_id: project.id, project_workspace_id: project.id, mission_id: "mission",
  active_run_id: "run", last_run_id: "run", composer_state: "ready", version: 1,
  created_at: project.created_at, updated_at: project.created_at,
};

function sidebar(client?: APIClient) {
  localStorage.setItem("universal-code.locale.v1", "zh-CN");
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const order = vi.fn();
  const view = (threads: ThreadView[], executionFilter: "" | "running" = "") =>
    <QueryClientProvider client={queries}><LocaleProvider>
      <V2Sidebar threads={threads} workspaces={[project]} client={client} selectedThreadID={chat.id}
        searchOpen={false} onSearchOpen={vi.fn()} onNewConversation={vi.fn()} onOpenModels={vi.fn()}
        onSelectThread={vi.fn()} onOpenSettings={vi.fn()} onArchive={vi.fn()}
        executionFilter={executionFilter} onVisibleChatOrder={order} />
    </LocaleProvider></QueryClientProvider>;
  const pins = (...pages: ThreadView[][]) => queries.setQueryData(["v2", "threads", "active", "pinned", ""], {
    pages: pages.map((items) => ({ items, page: {} })), pageParams: pages.map((_, i) => String(i)),
  });
  return { view, pins, order };
}

it.each([
  ["pin", "main"], ["pin", "pins"], ["unpin", "main"], ["unpin", "pins"],
])("keeps one selectable row during %s when %s refreshes first", (action, first) => {
  const { view, pins, order } = sidebar();
  const before = { ...chat, pinned: action === "unpin" };
  const after = { ...chat, version: 2, pinned: !before.pinned };
  pins(before.pinned ? [before] : []);
  const { rerender } = render(view([before]));
  const assertOne = () => {
    expect(screen.getByRole("button", { name: chat.title })).toHaveAttribute("aria-current", "page");
    expect(screen.getByLabelText("对话列表状态")).toHaveTextContent("1 条对话");
    expect(order).toHaveBeenLastCalledWith([chat.id]);
  };
  assertOne();
  if (first === "pins") pins(after.pinned ? [after] : []);
  rerender(view([first === "main" ? after : before]));
  assertOne();
  if (first === "main") pins(after.pinned ? [after] : []);
  rerender(view([after]));
  assertOne();
  expect(Boolean(screen.queryByLabelText("置顶聊天"))).toBe(after.pinned);
});

it("retains pin page order, prefers a newer unpin and forgets rows outside the loaded lists", () => {
  const { view, pins, order } = sidebar();
  const first = { ...chat, id: "first", pinned: true };
  const second = { ...chat, id: "second", pinned: true };
  pins([first, { ...chat, pinned: true }], [first, second]);
  const { rerender } = render(view([{ ...chat, version: 2, pinned: false }]));
  expect(order).toHaveBeenLastCalledWith([first.id, second.id, chat.id]);
  expect(screen.getByLabelText("对话列表状态")).toHaveTextContent("3 条对话");
  rerender(view([], "running"));
  expect(order).toHaveBeenLastCalledWith([]);
  pins([]);
  rerender(view([]));
  expect(order).toHaveBeenLastCalledWith([]);
  expect(screen.queryByLabelText("置顶聊天")).not.toBeInTheDocument();
});

it("keeps a main-list pin openable when the pin refresh fails and deduplicates its retry", async () => {
  const pinned = { ...chat, pinned: true };
  const getPage = vi.fn().mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValueOnce({ items: [pinned], page: {} });
  const { view, pins, order } = sidebar({ getPage } as unknown as APIClient);
  pins([]);
  render(view([pinned]));
  const retry = await screen.findByRole("button", { name: "重试" });
  expect(screen.getByRole("button", { name: chat.title })).toBeInTheDocument();
  expect(order).toHaveBeenLastCalledWith([chat.id]);
  fireEvent.click(retry);
  await waitFor(() => expect(retry).not.toBeInTheDocument());
  expect(order).toHaveBeenLastCalledWith([chat.id]);
  expect(screen.getByLabelText("对话列表状态")).toHaveTextContent("1 条对话");
});
