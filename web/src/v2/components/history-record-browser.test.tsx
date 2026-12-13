import type { ReactElement } from "react";
import type { RenderOptions } from "@testing-library/react";
import { LocaleProvider } from "../../lib/locale";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render as renderComponent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { APIClient } from "../../api/client";
import * as format from "../../lib/format";
import { HistoryRecordBrowser, type HistoryRecordPosition } from "./history-record-browser";

function mount(getPage: ReturnType<typeof vi.fn>, initialPosition?: HistoryRecordPosition) {
  const onOpen = vi.fn();
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <HistoryRecordBrowser client={{ getPage } as unknown as APIClient} initialPosition={initialPosition} onOpen={onOpen} />
  </QueryClientProvider>);
  return onOpen;
}
const record = (id: string) => ({ id, status: "completed", updated_at: "2026-09-10T01:00:00Z" });
const page = (items: unknown[], next_cursor = "") => ({ items, page: { limit: 50, next_cursor } });

describe("History record browser", () => {
  it("reuses unchanged summaries while filtering and refreshes repeated IDs on the next page", async () => {
    const user = userEvent.setup();
    const session = { ...record("session-a"), title: "First draft", status: "active" };
    const getPage = vi.fn().mockResolvedValueOnce(page([session], "next"))
      .mockResolvedValueOnce(page([{ ...session, title: "Final draft", status: "archived" }]));
    const onOpen = mount(getPage);
    await user.click(screen.getByRole("button", { name: "会话记录" }));
    const row = await screen.findByRole("button", { name: "打开会话记录 session-a" });
    const search = screen.getByRole("searchbox");
    const dates = vi.spyOn(format, "formatDate");
    try {
      await user.type(search, " DrafT ");
      expect(row).toHaveTextContent("First draft");
      expect(dates).not.toHaveBeenCalled();
    } finally {
      dates.mockRestore();
    }
    await user.click(screen.getByRole("button", { name: "加载更早会话记录" }));
    await screen.findByText("Final draft");
    expect(screen.queryByText("First draft")).not.toBeInTheDocument();
    await user.clear(search);
    await user.type(search, "FINAL");
    await user.click(screen.getByRole("button", { name: "打开会话记录 session-a" }));
    expect(onOpen).toHaveBeenCalledExactlyOnceWith("session", "session-a", { search: "FINAL", scrollTop: 0, pageCount: 2 });
  });

  it("restores an older record after the history query was evicted", async () => {
    const getPage = vi.fn().mockResolvedValueOnce(page([record("run-new")], "older"))
      .mockResolvedValueOnce(page([record("run-old")], "oldest"));
    mount(getPage, { kind: "run", id: "run-old", search: "old", scrollTop: 200, pageCount: 2 });
    expect(await screen.findByRole("button", { name: "打开运行记录 run-old" })).toHaveFocus();
    expect(getPage).toHaveBeenCalledTimes(2);
    expect(getPage.mock.calls[1][2]).toBe("older");
  });

  it("stops at the previously loaded pages if an older record was removed", async () => {
    const getPage = vi.fn().mockResolvedValueOnce(page([record("run-new")], "older"))
      .mockResolvedValueOnce(page([record("run-other")], "unvisited"));
    mount(getPage, { kind: "run", id: "run-old", search: "old", scrollTop: 200, pageCount: 2 });
    await waitFor(() => expect(screen.getByRole("searchbox")).toHaveFocus());
    expect(getPage).toHaveBeenCalledTimes(2);
    expect(screen.getByRole("button", { name: "加载更早运行记录" })).toBeEnabled();
  });

  it("resumes the remaining pages after a retry without moving the user's focus", async () => {
    const user = userEvent.setup();
    let finish!: (value: ReturnType<typeof page>) => void;
    const getPage = vi.fn().mockResolvedValueOnce(page([record("run-new")], "second"))
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce(page([record("run-middle")], "third"))
      .mockImplementationOnce(() => new Promise((resolve) => { finish = resolve; }));
    mount(getPage, { kind: "run", id: "run-old", search: "old", scrollTop: 200, pageCount: 3 });
    const retry = await screen.findByRole("button", { name: "重试运行记录" });
    expect(getPage).toHaveBeenCalledTimes(2);
    await user.click(retry);
    await waitFor(() => expect(getPage).toHaveBeenCalledTimes(4));
    expect(getPage.mock.calls.map(call => call[2])).toEqual(["", "second", "second", "third"]);
    const search = screen.getByRole("searchbox");
    search.focus();
    finish(page([record("run-old")], "unvisited"));
    await screen.findByRole("button", { name: "打开运行记录 run-old" });
    expect(search).toHaveFocus();
    expect(getPage).toHaveBeenCalledTimes(4);
  });

  it("falls back to the restored search when the original record is no longer present", async () => {
    mount(vi.fn().mockResolvedValue(page([])), { kind: "run", id: "run-old", search: "old", scrollTop: 200, pageCount: 1 });
    await screen.findByText("已加载记录中没有匹配项");
    const search = screen.getByRole("searchbox", { name: "搜索运行记录" });
    expect(search).toHaveFocus();
    expect(search).toHaveValue("old");
  });

  it("keeps user focus when a slow return query finishes", async () => {
    let resolve!: (value: ReturnType<typeof page>) => void;
    const getPage = vi.fn(() => new Promise<ReturnType<typeof page>>((done) => { resolve = done; }));
    mount(getPage, { kind: "session", id: "session-b", search: "session", scrollTop: 200, pageCount: 1 });
    const search = screen.getByRole("searchbox", { name: "搜索会话记录" });
    search.focus();
    resolve(page([record("session-b")]));
    await screen.findByRole("button", { name: "打开会话记录 session-b" });
    expect(search).toHaveFocus();
  });

  it("presents a running Run as an unfinished execution record without guessing live activity or fetching each Run", async () => {
    const getPage = vi.fn().mockResolvedValue(page([{ ...record("run-open"), status: "running" }]));
    mount(getPage);
    await userEvent.setup().click(screen.getByRole("button", { name: "运行记录" }));
    const saved = await screen.findByRole("button", { name: "打开运行记录 run-open" });
    expect(saved).toHaveTextContent("未结束");
    expect(saved).not.toHaveTextContent("running");
    expect(getPage).toHaveBeenCalledExactlyOnceWith("/runs", { limit: 50 }, "", expect.any(AbortSignal));
  });

  it("reads only the selected collection and preserves search while paging to an exact Run identity", async () => {
    const user = userEvent.setup();
    const getPage = vi.fn().mockResolvedValueOnce(page([record("run-new")], "older"))
      .mockResolvedValueOnce(page([record("run-new"), record("run-old")]));
    const onOpen = mount(getPage);
    expect(getPage).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "运行记录" }));
    await screen.findByRole("button", { name: "打开运行记录 run-new" });
    expect(getPage).toHaveBeenCalledWith("/runs", { limit: 50 }, "", expect.any(AbortSignal));
    await user.type(screen.getByRole("searchbox", { name: "搜索运行记录" }), "run-old");
    expect(screen.getByText("已加载记录中没有匹配项")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "加载更早运行记录" }));
    await user.click(await screen.findByRole("button", { name: "打开运行记录 run-old" }));
    expect(onOpen).toHaveBeenCalledExactlyOnceWith("run", "run-old", { search: "run-old", scrollTop: 0, pageCount: 2 });
    expect(getPage).toHaveBeenLastCalledWith("/runs", { limit: 50 }, "older", expect.any(AbortSignal));
    expect(getPage).toHaveBeenCalledTimes(2);
    expect(screen.getByRole("searchbox")).toHaveAttribute("placeholder", "搜索已加载的运行 ID");
    expect(screen.getByRole("searchbox")).toHaveValue("run-old");
  });

  it("opens the selected Session ID even when two saved sessions share a title", async () => {
    const user = userEvent.setup();
    const getPage = vi.fn().mockResolvedValue(page([
      { ...record("session-a"), title: "Same title", status: "active" },
      { ...record("session-b"), title: "Same title", status: "archived" },
    ]));
    const onOpen = mount(getPage);
    await user.click(screen.getByRole("button", { name: "会话记录" }));
    await user.click(await screen.findByRole("button", { name: "打开会话记录 session-b" }));
    expect(screen.getByRole("button", { name: "打开会话记录 session-a" })).toHaveTextContent("未关闭");
    expect(onOpen).toHaveBeenCalledExactlyOnceWith("session", "session-b", { search: "", scrollTop: 0, pageCount: 1 });
    expect(getPage).toHaveBeenCalledExactlyOnceWith("/sessions", { limit: 50 }, "", expect.any(AbortSignal));
    expect(screen.getByRole("searchbox")).toHaveAttribute("placeholder", "搜索已加载的会话标题或 ID");
  });

  it("retains loaded records on older-page failure and retries the same cursor", async () => {
    const user = userEvent.setup();
    const getPage = vi.fn().mockResolvedValueOnce(page([record("run-kept")], "next-page"))
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce(page([record("run-next")]));
    const onOpen = mount(getPage);
    await user.click(screen.getByRole("button", { name: "运行记录" }));
    await screen.findByRole("button", { name: "打开运行记录 run-kept" });
    await user.click(screen.getByRole("button", { name: "加载更早运行记录" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("运行记录加载失败");
    expect(screen.getByRole("button", { name: "打开运行记录 run-kept" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "加载更早运行记录" })).not.toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: "重试运行记录" })).toHaveLength(1);
    expect(onOpen).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "重试运行记录" }));
    await screen.findByRole("button", { name: "打开运行记录 run-next" });
    expect(getPage.mock.calls[1].slice(0, 3)).toEqual(getPage.mock.calls[2].slice(0, 3));
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("keeps failed and pending-approval records directly visible and opens their exact IDs", async () => {
    const user = userEvent.setup();
    const getPage = vi.fn().mockResolvedValue(page([
      { ...record("run-failed"), status: "failed" }, { ...record("run-approval"), status: "waiting_approval" },
    ]));
    const onOpen = mount(getPage);
    await user.click(screen.getByRole("button", { name: "运行记录" }));
    const failed = await screen.findByRole("button", { name: "打开运行记录 run-failed" });
    const pending = screen.getByRole("button", { name: "打开运行记录 run-approval" });
    expect(failed).toHaveTextContent("failed");
    expect(pending).toHaveTextContent("等待审批");
    expect(failed.querySelector(".v2-record-status")).toHaveClass("is-failed");
    expect(pending.querySelector(".v2-record-status")).toHaveClass("is-pending");
    await user.click(pending);
    expect(onOpen).toHaveBeenCalledExactlyOnceWith("run", "run-approval", { search: "", scrollTop: 0, pageCount: 1 });
    expect(getPage).toHaveBeenCalledOnce();
  });

  it("distinguishes initial loading failure from a successful empty collection", async () => {
    const user = userEvent.setup();
    const getPage = vi.fn().mockRejectedValueOnce(new Error("offline")).mockResolvedValueOnce(page([]));
    mount(getPage);
    await user.click(screen.getByRole("button", { name: "会话记录" }));
    await screen.findByRole("alert");
    expect(screen.queryByText("暂无会话记录")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "重试会话记录" }));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("暂无会话记录"));
  });
});

function render(ui: ReactElement, options?: RenderOptions) {
  localStorage.setItem("universal-code.locale.v1", "zh-CN");
  const Wrapper = options?.wrapper;
  return renderComponent(ui, {...options, wrapper: ({children}) => <LocaleProvider>{Wrapper ? <Wrapper>{children}</Wrapper> : children}</LocaleProvider>});
}
