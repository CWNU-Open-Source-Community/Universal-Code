import type { QueryClient } from "@tanstack/react-query";
import type { ApprovalQueueItemView, ApprovalQueueView } from "../api/types";

export const v2QueryKeys = {
  threads: (status: "active" | "archived" = "active") => ["v2", "threads", status] as const,
  pinnedThreads: (executionFilter: string) => ["v2", "threads", "active", "pinned", executionFilter] as const,
  threadSearch: (status: "active" | "archived", title: string) =>
    ["v2", "threads", status, { q: title }] as const,
  thread: (threadID: string) => ["v2", "thread", threadID] as const,
  execution: (threadID: string) => ["v2", "thread", threadID, "execution"] as const,
  transcript: (threadID: string) => ["v2", "thread", threadID, "transcript"] as const,
  permission: (threadID: string) => ["v2", "thread", threadID, "permission"] as const,
  searchReadiness: (threadID: string) => ["v2", "thread", threadID, "search-readiness"] as const,
  approvals: (runID: string) => ["v2", "run", runID, "approvals"] as const,
  workspaces: ["v2", "workspaces"] as const,
  historyRecords: ["v2", "history", "records"] as const,
  usage: (period: string, utcOffsetMinutes: number, threadID = "") => ["v2", "usage", period, utcOffsetMinutes, threadID] as const,
};

export function removeDecidedApproval(client: QueryClient, runID: string, matches: (item: ApprovalQueueItemView) => boolean, resumed = false) {
  client.setQueryData<ApprovalQueueView>(v2QueryKeys.approvals(runID), (queue) => {
    if (queue?.run_id !== runID) return undefined;
    const items = queue.items.filter((item) => (!resumed && item.status !== "pending") || !matches(item));
    return items.length < queue.items.length ? { ...queue, items } : undefined;
  });
}
