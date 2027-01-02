import { createRef } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { APIClient } from "../api/client";
import type { SupervisorToolRoundView, ThreadDetailView } from "../api/types";
import { V2TaskReview } from "../v2/components/task-review";
import { FileEditDraftProvider } from "./file-edit-drafts";
import { RunWorkspace } from "./run-workspace";

vi.mock("../hooks/use-run-event-stream", () => ({ useRunEventStream: () => ({ frames: [], status: "waiting" }) }));
vi.mock("../hooks/use-public-model-stream", () => ({ usePublicModelStream: () => ({ snapshot: null }) }));
vi.mock("../v2/components/task-overview", () => ({ TaskOverview: () => null }));

const run = { id: "run-a", status: "running", config: { model_route: "test" } };
const detail = { thread: { id: "thread-a", title: "Task" }, active_run: run, last_run: run,
  runs: [{ ordinal: 1, run }] } as unknown as ThreadDetailView;

function toolRound(turn: number, attempt_id: string, round: number, tool_name: string, pending = false): SupervisorToolRoundView {
  const created_at = "2026-09-01T00:00:00Z";
  return { run_id: run.id, turn, attempt_id, round, model_attempt: round, created_at,
    calls: [{ call_id: `${turn}-${attempt_id}-${round}`, position: 1, model_attempt: round, created_at,
      tool_name, status: pending ? "pending" : "completed", detail_available: false }] };
}
const page = (items: SupervisorToolRoundView[], next_cursor?: string) => ({ items, page: { limit: 100, next_cursor } });

function mount(view: string, getPage: ReturnType<typeof vi.fn>) {
  const client = { getPage, get: async () => ({ run, mission: { goal: "Task", profile: "code" },
    mode: { surface: "code" } }) } as unknown as APIClient;
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={queries}><FileEditDraftProvider>
    {view === "run" ? <RunWorkspace client={client} runID={run.id} initialTab="tools" />
      : <V2TaskReview client={client} detail={detail} embedded working onClose={vi.fn()}
          onRequestChange={vi.fn()} returnFocusRef={createRef()} />}
  </FileEditDraftProvider></QueryClientProvider>);
  if (view === "review") {
    fireEvent.click(screen.getByRole("button", { name: "Records and recovery" }));
    fireEvent.click(screen.getByRole("button", { name: "Execution records" }));
  }
}

describe.each([
  { view: "run", more: "Load more", retry: "Retry tool rounds" },
  { view: "review", more: "Load earlier execution records", retry: "Reload execution records" },
])("$view tool rounds", ({ view, more, retry }) => {
  it("retries an initial failure from the first page", async () => {
    const getPage = vi.fn().mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce(page([toolRound(1, "a", 1, "workspace_read")]));
    mount(view, getPage);
    const button = await screen.findByText(retry, { selector: "button" });
    expect(screen.getByRole("alert")).toBeInTheDocument();
    fireEvent.click(button);
    await screen.findByText(/workspace_read/);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(getPage.mock.calls.map((call) => call[2])).toEqual(["", ""]);
  });

  it("keeps open calls and retries the failed page before continuing past a live overlap", async () => {
    const head = toolRound(2, "b", 2, "workspace_read");
    const getPage = vi.fn()
      .mockResolvedValueOnce(page([head, toolRound(2, "b", 1, "workspace_list", true)], "older"))
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce(page([toolRound(2, "b", 1, "workspace_list"), toolRound(2, "a", 1, "workspace_read")], "oldest"))
      .mockResolvedValueOnce(page([toolRound(1, "a", 1, "workspace_search")]));
    mount(view, getPage);
    const call = (await screen.findByText(/workspace_list/)).closest("summary")!;
    expect(call).toHaveTextContent("pending");
    fireEvent.click(call);
    fireEvent.click(screen.getByRole("button", { name: more }));
    await screen.findByRole("alert");
    expect(call.closest("details")).toBeInTheDocument();
    expect(call.closest("details")).toHaveAttribute("open");
    expect(screen.queryByRole("button", { name: more })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: retry }));
    await waitFor(() => expect(call).toHaveTextContent("completed"));
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: more }));
    await screen.findByText(/workspace_search/);
    expect(getPage.mock.calls.map((entry) => entry[2])).toEqual(["", "older", "older", "oldest"]);
    expect(screen.queryByRole("button", { name: more })).not.toBeInTheDocument();
    const calls = screen.getAllByText(/workspace_/).map((label) => label.closest("summary"));
    expect(calls).toHaveLength(4);
    expect(calls[0]).toHaveTextContent("workspace_read");
    expect(calls[1]).toBe(call);
    expect(calls[2]).toHaveTextContent("workspace_read");
    expect(calls[3]).toHaveTextContent("workspace_search");
  });
});
