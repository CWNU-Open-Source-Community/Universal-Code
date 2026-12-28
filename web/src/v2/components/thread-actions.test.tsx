import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { APIClient } from "../../api/client";
import type { ThreadView } from "../../api/types";
import { LocaleProvider } from "../../lib/locale";
import { ThreadActions } from "./thread-actions";

const thread = { id: "thread-sidebar", title: "Review result" } as ThreadView;

function show(client: Partial<APIClient>, unread = false, onReadStateChange?: (id: string, read: boolean) => void) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const invalidation = vi.spyOn(queryClient, "invalidateQueries");
  render(<QueryClientProvider client={queryClient}><LocaleProvider>
    <ThreadActions thread={thread} client={{ hasControl: true, ...client } as APIClient} onArchive={vi.fn()}
      unread={unread} onReadStateChange={onReadStateChange} />
  </LocaleProvider></QueryClientProvider>);
  return invalidation;
}

beforeEach(() => localStorage.setItem("universal-code.locale.v1", "en-US"));

it.each([false, true])("allows read-only connections to mark a chat read=%s with the keyboard", async (unread) => {
  const user = userEvent.setup();
  const change = vi.fn();
  show({ hasControl: false }, unread, change);
  const trigger = screen.getByRole("button", { name: "Review result chat options" });
  await user.click(trigger);
  const label = unread ? "Mark as read" : "Mark as unread";
  expect(screen.getByRole("menuitem", { name: label })).toHaveFocus();
  await user.keyboard("{Enter}");
  expect(change).toHaveBeenCalledWith(thread.id, unread);
  expect(screen.queryByRole("menu")).not.toBeInTheDocument();
  expect(trigger).toHaveFocus();
});

it("pins the exact chat and refreshes pinned history and current details", async () => {
  const user = userEvent.setup();
  const pinThread = vi.fn().mockResolvedValue({ ...thread, pinned: true });
  const invalidate = show({ pinThread });
  await user.click(screen.getByRole("button", { name: "Review result chat options" }));
  expect(screen.getByRole("menuitem", { name: "Pin chat" })).toHaveFocus();
  await user.click(screen.getByRole("menuitem", { name: "Pin chat" }));
  await waitFor(() => expect(pinThread).toHaveBeenCalledWith(thread.id, true));
  await waitFor(() => expect(invalidate).toHaveBeenCalledWith({ queryKey: ["v2", "threads"] }));
  expect(invalidate).toHaveBeenCalledWith({ queryKey: ["v2", "thread", thread.id] });
});

it("keeps a failed rename editable and saves a corrected title", async () => {
  const user = userEvent.setup();
  const renameThread = vi.fn().mockRejectedValueOnce(new Error("Save failed")).mockResolvedValueOnce({ ...thread, title: "Finished review" });
  show({ renameThread });
  await user.click(screen.getByRole("button", { name: "Review result chat options" }));
  await user.keyboard("{ArrowDown}{Enter}");
  const input = screen.getByRole("textbox", { name: "Chat name" });
  expect(input).toHaveFocus();
  await user.clear(input);
  await user.type(input, "Finished review");
  await user.click(screen.getByRole("button", { name: "Save" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Save failed");
  expect(input).toHaveValue("Finished review");
  await user.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(renameThread).toHaveBeenLastCalledWith(thread.id, "Finished review");
});

it.each([{ isComposing: true }, { keyCode: 229 }])(
  "keeps the rename draft and focus when Escape cancels an IME candidate (%o)", async (ime) => {
    const user = userEvent.setup();
    const renameThread = vi.fn();
    show({ renameThread });
    const opener = screen.getByRole("button", { name: "Review result chat options" });
    await user.click(opener);
    await user.click(screen.getByRole("menuitem", { name: "Rename" }));
    const input = screen.getByRole("textbox", { name: "Chat name" });
    await user.clear(input);
    await user.type(input, "設計");
    fireEvent.compositionStart(input);
    expect(fireEvent.keyDown(input, { key: "Escape", ...ime })).toBe(true);
    expect(input).toHaveValue("設計");
    expect(input).toHaveFocus();

    fireEvent.compositionEnd(input);
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(opener).toHaveFocus();
    expect(renameThread).not.toHaveBeenCalled();
  },
);
