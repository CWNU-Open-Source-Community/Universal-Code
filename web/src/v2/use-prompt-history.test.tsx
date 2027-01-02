import { act, renderHook, waitFor } from "@testing-library/react";
import { useLayoutEffect, useState } from "react";
import type { APIClient } from "../api/client";
import type { ThreadTranscriptItemView } from "../api/types";
import { newPromptHistoryIndex, readPromptHistoryThrough, usePromptHistory } from "./use-prompt-history";

const t = (_zh: string, en: string) => en;
function item(id: string, order: number, patch: Partial<ThreadTranscriptItemView> = {}): ThreadTranscriptItemView {
  return { id, run_id: `run-${order}`, run_ordinal: order, sequence: 1, source: "operator", kind: "operator_input",
    activity_type: "message", detail: `preview ${id}`, title: "Message", durable: true, provisional: false,
    created_at: `2026-10-22T00:00:${String(order).padStart(2, "0")}Z`, ...patch } as ThreadTranscriptItemView;
}
const page = (items: ThreadTranscriptItemView[], next_cursor = "") => ({ items, page: { limit: 100, next_cursor }, requestID: "1" });
const clientOf = (getPage: unknown, get = vi.fn()) => ({ getPage, get }) as unknown as APIClient;

it("reads all pages newest first across runs and excludes unsent, internal, stream and empty inputs", async () => {
  const getPage = vi.fn((_path, _query, cursor) => Promise.resolve(cursor ? page([item("old", 1)]) : page([
    item("new", 2), item("new", 2), item("pending", 3, { status: "pending" }), item("cancelled", 4, { status: "cancelled" }),
    item("internal", 5, { detail: "Continue mission at turn 2 using only the structured tools offered by Go when needed: hidden" }),
    item("assistant", 6, { source: "model", kind: "model_update" }), item("live", 7, { provisional: true }),
    item("empty", 8, { detail: "" }), item("undurable", 9, { durable: false }),
  ], "older")));
  const index = newPromptHistoryIndex(), signal = new AbortController().signal;
  const read = (n: number) => readPromptHistoryThrough(clientOf(getPage), "thread-a", signal, t, index, n);
  expect(await read(0)).toBe("new");
  expect(getPage.mock.calls.map((args) => args[2])).toEqual([""]);
  expect(await read(1)).toBe("old");
  expect(await read(2)).toBeUndefined();
  expect(await read(0)).toBe("new");
  expect(getPage.mock.calls.map((args) => args[2])).toEqual(["", "older"]);
});

it("reads and cancels pages on WebView2 without AbortSignal.throwIfAborted", async () => {
  const controller = new AbortController();
  Object.defineProperties(controller.signal, { throwIfAborted: { value: undefined }, reason: { value: undefined } });
  const getPage = vi.fn().mockResolvedValueOnce(page([item("new", 2)], "older"))
    .mockImplementationOnce(async () => {
      controller.abort();
      return page([item("old", 1)]);
    });
  const index = newPromptHistoryIndex();
  const read = (n: number) => readPromptHistoryThrough(clientOf(getPage), "thread", controller.signal, t, index, n);
  expect(await read(0)).toBe("new");
  await expect(read(1)).rejects.toMatchObject({ name: "AbortError" });
  expect(index.ids).toEqual(["new"]);
  expect(index.cursor).toBe("older");
});

it.each(["repeated", "truncated"])("retains confirmed prompts without treating %s history as complete", async (reason) => {
  const getPage = vi.fn(async () => ({ ...page([item("one", 1)], "same"),
    ...(reason === "truncated" ? { page: { limit: 100, truncated: true } } : {}) }));
  const index = newPromptHistoryIndex(), signal = new AbortController().signal;
  const read = (n: number) => readPromptHistoryThrough(clientOf(getPage), "thread-a", signal, t, index, n);
  expect(await read(0)).toBe("one");
  await expect(read(1)).rejects.toThrow(/history/);
  expect(await read(0)).toBe("one");
  expect(index.ids).toEqual(["one"]);
});

it.each(["C", "B"])("can retry the same frontier after a transient %s cycle without adopting that page", async (badNext) => {
  const getPage = vi.fn()
    .mockResolvedValueOnce(page([item("new", 5)], "B"))
    .mockResolvedValueOnce(page([], "C"))
    .mockResolvedValueOnce(page([item("unverified", 4)], badNext))
    .mockResolvedValueOnce(page([], "D"))
    .mockResolvedValueOnce(page([item("old", 2)]));
  const index = newPromptHistoryIndex(), signal = new AbortController().signal;
  const read = (n: number) => readPromptHistoryThrough(clientOf(getPage), "thread", signal, t, index, n);
  expect(await read(0)).toBe("new");
  await expect(read(1)).rejects.toThrow(/repeated/);
  expect(index.ids).toEqual(["new"]);
  expect(await read(0)).toBe("new");
  expect(await read(1)).toBe("old");
  expect(index.ids).toEqual(["new", "old"]);
  expect(getPage.mock.calls.map((args) => args[2])).toEqual(["", "B", "C", "C", "D"]);
});

it("orders by the durable cursor even across a clock change and retries only the failed older page", async () => {
  const getPage = vi.fn().mockResolvedValueOnce(page([
    item("recent", 3, {created_at:"2000-01-01T00:00:00Z"}), item("second", 2),
  ], "older")).mockRejectedValueOnce(new Error("disconnected")).mockResolvedValueOnce(page([item("second", 2), item("old", 1)]));
  const index = newPromptHistoryIndex(), signal = new AbortController().signal;
  const read = (n: number) => readPromptHistoryThrough(clientOf(getPage), "a", signal, t, index, n);
  expect(await read(0)).toBe("recent");
  expect(await read(1)).toBe("second");
  await expect(read(2)).rejects.toThrow("disconnected");
  expect(await read(2)).toBe("old");
  expect(getPage.mock.calls.map((args) => args[2])).toEqual(["", "older", "older"]);
  expect(index.ids).toEqual(["recent", "second", "old"]);
});

function harness(client: APIClient) {
  return renderHook(({ scope = "a", blocked = false, boundary = true }) => {
    const [value, setValue] = useState("");
    const history = usePromptHistory({ client, threadID: scope, scope, blocked, value,
      apply: (next, expected) => setValue((current) => current === expected ? next : current), atBoundary: () => boundary });
    return { history, value, edit: (text: string) => { history.cancel(); setValue(text); } };
  }, { initialProps: { scope: "a", blocked: false, boundary: true } });
}

it("fetches full bodies only as recalled, walks older/newer, and returns to the original empty draft", async () => {
  const full = "完整正文\n" + "长消息".repeat(2000);
  const get = vi.fn(async (path: string) => ({ message_id: path.split("/").at(-1), content: path.endsWith("new") ? full : "Older" }));
  const ui = harness(clientOf(vi.fn(async () => page([item("old", 1), item("new", 2)])), get));
  act(() => { expect(ui.result.current.history.navigate("older")).toBe(true); });
  await waitFor(() => expect(ui.result.current.value).toBe(full));
  expect(get).toHaveBeenCalledTimes(1);
  act(() => { ui.result.current.history.navigate("older"); });
  await waitFor(() => expect(ui.result.current.value).toBe("Older"));
  act(() => { ui.result.current.history.navigate("newer"); });
  await waitFor(() => expect(ui.result.current.value).toBe(full));
  expect(get).toHaveBeenCalledTimes(2);
  act(() => { ui.result.current.history.navigate("newer"); });
  expect(ui.result.current.value).toBe(""); expect(ui.result.current.history.notice).toBeNull();
});

it("keeps cached prompts when reversing direction and ignores an older body that arrives after a retry", async () => {
  let finish!: (body: unknown) => void;
  const get = vi.fn()
    .mockResolvedValueOnce({ message_id: "new", content: "Newest" })
    .mockResolvedValueOnce({ message_id: "middle", content: "Middle" })
    .mockImplementationOnce(() => new Promise((resolve) => { finish = resolve; }))
    .mockResolvedValueOnce({ message_id: "old", content: "Oldest" });
  const getPage = vi.fn(async () => page([item("old", 1), item("middle", 2), item("new", 3)]));
  const ui = harness(clientOf(getPage, get));
  const step = async (direction: "older" | "newer", expected: string) => {
    await act(async () => { expect(ui.result.current.history.navigate(direction)).toBe(true); });
    expect(ui.result.current.value).toBe(expected);
  };
  await step("older", "Newest");
  await step("older", "Middle");
  await step("older", "Middle"); // The request for the oldest body is still pending.
  expect(get).toHaveBeenCalledTimes(3);
  await step("newer", "Newest");
  expect(get.mock.calls[2][2].aborted).toBe(true);
  await step("older", "Middle");
  await step("older", "Oldest");
  await act(async () => { finish({ message_id: "old", content: "Stale body" }); });
  expect(ui.result.current.value).toBe("Oldest");
  await step("newer", "Middle");
  await step("older", "Oldest");
  expect(getPage).toHaveBeenCalledOnce();
  expect(get).toHaveBeenCalledTimes(4);
});

it.each(["edit", "scope", "attachment", "selection", "cancel"])("does not apply a late body after %s changes", async (change) => {
  let finish!: (body: unknown) => void;
  const get = vi.fn(() => new Promise((resolve) => { finish = resolve; }));
  const ui = harness(clientOf(vi.fn(async () => page([item("one", 1)])), get));
  act(() => { ui.result.current.history.navigate("older"); });
  await waitFor(() => expect(get).toHaveBeenCalledOnce());
  if (change === "edit") act(() => ui.result.current.edit("手工编辑或引用的草稿"));
  else if (change === "scope") ui.rerender({ scope: "b", blocked: false, boundary: true });
  else if (change === "attachment") ui.rerender({ scope: "a", blocked: true, boundary: true });
  else if (change === "selection") ui.rerender({ scope: "a", blocked: false, boundary: false });
  else act(() => { ui.result.current.history.navigate("newer"); });
  await act(async () => finish({ message_id: "one", content: "Must not replace the draft" }));
  expect(ui.result.current.value).toBe(change === "edit" ? "手工编辑或引用的草稿" : "");
  expect(ui.result.current.history.notice).toBeNull();
});

it("keeps the session when a render's passive effect settles after the next step", async () => {
  const get = vi.fn(async (path: string) => ({ message_id: path.split("/").at(-1),
    content: path.endsWith("new") ? "Newest" : "Older" }));
  const client = clientOf(vi.fn(async () => page([item("old", 1), item("new", 2)])), get);
  const ui = renderHook(() => {
    const [value, setValue] = useState("");
    const history = usePromptHistory({ client, threadID: "a", scope: "a", blocked: false, value,
      apply: (next, expected) => setValue((current) => current === expected ? next : current), atBoundary: () => true });
    // The layout phase runs before passive effects: stepping forward here makes
    // the older render's effect settle after the session already advanced.
    useLayoutEffect(() => { if (value === "Older") history.navigate("newer"); }, [value]);
    return { history, value };
  });
  act(() => { ui.result.current.history.navigate("older"); });
  await waitFor(() => expect(ui.result.current.value).toBe("Newest"));
  act(() => { ui.result.current.history.navigate("older"); });
  await waitFor(() => expect(ui.result.current.value).toBe("Newest"));
  act(() => { expect(ui.result.current.history.navigate("newer")).toBe(true); });
  expect(ui.result.current.value).toBe("");
});

it("does not let a settled effect cancel the replacement session", async () => {
  const get = vi.fn(async (path: string) => ({ message_id: path.split("/").at(-1),
    content: path.endsWith("new") ? "Newest" : "Older" }));
  const client = clientOf(vi.fn(async () => page([item("old", 1), item("new", 2)])), get);
  const phase = { current: 0 };
  const ui = renderHook(() => {
    const [value, setValue] = useState("");
    const history = usePromptHistory({ client, threadID: "a", scope: "a", blocked: false, value,
      apply: (next, expected) => setValue((current) => current === expected ? next : current), atBoundary: () => true });
    useLayoutEffect(() => {
      if (value === "Older" && phase.current === 0) { phase.current = 1; setValue("typed"); }
      else if (value === "typed" && phase.current === 1) { phase.current = 2; history.cancel(); setValue(""); }
      else if (value === "" && phase.current === 2) { phase.current = 3; history.navigate("older"); }
    }, [value]);
    return { history, value };
  });
  act(() => { ui.result.current.history.navigate("older"); });
  await waitFor(() => expect(ui.result.current.value).toBe("Newest"));
  act(() => { ui.result.current.history.navigate("older"); });
  await waitFor(() => expect(phase.current).toBe(3));
  await waitFor(() => expect(ui.result.current.value).toBe("Newest"));
  act(() => { expect(ui.result.current.history.navigate("newer")).toBe(true); });
  expect(ui.result.current.value).toBe("");
});

it("keeps the draft after a failed read and retries without using preview text", async () => {
  const get = vi.fn().mockRejectedValueOnce(new Error("offline")).mockResolvedValue({ message_id: "one", content: "Full input" });
  const ui = harness(clientOf(vi.fn(async () => page([item("one", 1)])), get));
  act(() => { ui.result.current.history.navigate("older"); });
  await waitFor(() => expect(ui.result.current.history.notice?.error).toBe(true));
  expect(ui.result.current.value).toBe("");
  act(() => { ui.result.current.history.navigate("older"); });
  await waitFor(() => expect(ui.result.current.value).toBe("Full input"));
  act(() => ui.result.current.edit("Edited"));
  act(() => { expect(ui.result.current.history.navigate("newer")).toBe(false); });
  expect(ui.result.current.value).toBe("Edited");
});
