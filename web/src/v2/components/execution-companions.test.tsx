import { act, cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { chatPreferencesKey, saveChatPreferences } from "../chat-preferences";
import type { ExecutionCompanion } from "./execution-companion-activity";
import { ExecutionCompanions } from "./execution-companions";

afterEach(() => { cleanup(); vi.restoreAllMocks(); localStorage.removeItem(chatPreferencesKey); });

const actors: ExecutionCompanion[] = [
  { id: "root", role: "root", family: "gpt", model: "gpt-5", state: "working" },
  { id: "worker-a-same", role: "specialist", family: "gpt", model: "gpt-5", state: "waiting" },
  { id: "worker-b-same", role: "specialist", family: "gpt", model: "gpt-5", state: "paused" },
  { id: "worker-c", role: "specialist", family: "unknown", model: "", state: "unknown" },
  { id: "worker-d", role: "specialist", family: "unknown", model: "vendor/custom", state: "interrupted" },
];

describe("execution agent appearance", () => {
  it("lists every agent and preserves same-model identities, missing models and live state updates", async () => {
    const view = render(<ExecutionCompanions companions={actors} />);
    const list = () => screen.getByRole("list", { name: "Agent status list" });
    const rows = () => within(list()).getAllByRole("listitem");
    expect(rows()).toHaveLength(5);
    const statuses = ["Working", "Waiting", "Paused", "Unknown", "Interrupted"];
    actors.forEach((actor, index) => {
      const row = within(list()).getByTitle(actor.id).closest("li");
      expect(row).toHaveTextContent(actor.id);
      expect(row).toHaveTextContent(actor.model || "Unknown model");
      expect(row).toHaveTextContent(statuses[index]);
    });
    const reprioritized = actors.map((actor, index) => ({ ...actor, state: index === 4 ? "working" as const : "completed" as const }));
    view.rerender(<ExecutionCompanions companions={reprioritized} />);
    expect(rows()[0]).toHaveTextContent("worker-d");
    view.rerender(<ExecutionCompanions companions={actors.map(s => ({ ...s, state: "completed" }))} />);
    expect(within(list()).getAllByText("Completed")).toHaveLength(5);
    const toggle = screen.getByRole("button", { name: "Model office" });
    await userEvent.click(toggle);
    expect(screen.getAllByRole("figure")).toHaveLength(5);
    await userEvent.click(toggle);
    expect(screen.queryByRole("figure")).not.toBeInTheDocument();
    expect(rows()).toHaveLength(5);
  });

  it("never opts in from malformed or legacy data and retains unrelated preferences", async () => {
    localStorage.setItem(chatPreferencesKey, JSON.stringify({ modelOffice: "true", send: "multiline", shortcuts: { search: "Mod+J" } }));
    render(<ExecutionCompanions companions={[]} />);
    const toggle = screen.getByRole("button", { name: "Model office" });
    expect(toggle).toHaveAttribute("aria-pressed", "false");
    expect(screen.getByText("No models recorded")).toBeVisible();
    await userEvent.click(toggle);
    expect(JSON.parse(localStorage.getItem(chatPreferencesKey)!)).toEqual({ modelOffice: true, send: "multiline", shortcuts: { search: "Mod+J" } });
    act(() => saveChatPreferences({ send: "modifier" }));
    expect(toggle).toHaveAttribute("aria-pressed", "true");
    act(() => {
      localStorage.removeItem(chatPreferencesKey);
      window.dispatchEvent(new StorageEvent("storage", { key: chatPreferencesKey }));
    });
    expect(toggle).toHaveAttribute("aria-pressed", "false");
  });

  it("keeps a storage failure usable and does not claim the view was saved", async () => {
    render(<ExecutionCompanions companions={actors} />);
    const set = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("Storage unavailable"); });
    const toggle = screen.getByRole("button", { name: "Model office" });
    await userEvent.click(toggle);
    expect(toggle).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("status")).toHaveTextContent("could not be saved");
    expect(localStorage.getItem(chatPreferencesKey)).toBeNull();
    set.mockRestore();
    await userEvent.click(toggle);
    expect(toggle).toHaveAttribute("aria-pressed", "false");
    expect(screen.queryByRole("status")).toBeNull();
    expect(screen.getByRole("list", { name: "Agent status list" })).toBeVisible();
  });
});
