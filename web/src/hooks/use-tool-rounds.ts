import { useMemo } from "react";
import { useInfiniteQuery } from "@tanstack/react-query";
import type { APIClient } from "../api/client";
import type { SupervisorToolRoundView } from "../api/types";

export function useToolRounds(client: APIClient, runID: string, scope: "tools" | "review-tool-rounds", enabled = true) {
  const query = useInfiniteQuery({
    queryKey: ["run", runID, scope],
    queryFn: ({ signal, pageParam }) => client.getPage<SupervisorToolRoundView>(
      `/runs/${encodeURIComponent(runID)}/tool-rounds`, { limit: 100 }, pageParam, signal),
    initialPageParam: "",
    getNextPageParam: (last) => last.page.next_cursor || undefined,
    enabled: Boolean(runID) && enabled,
  });
  const rounds = useMemo(() => {
    // New rounds can shift older pages. Keep each row's position but use its latest call state.
    const byKey = new Map<string, SupervisorToolRoundView>();
    for (const page of query.data?.pages ?? []) {
      for (const round of page.items) {
        const key = JSON.stringify([round.run_id, round.turn, round.attempt_id, round.round, round.model_attempt]);
        byKey.set(key, round);
      }
    }
    return [...byKey];
  }, [query.data]);
  const retry = () => void (query.isFetchNextPageError ? query.fetchNextPage() : query.refetch());
  return { query, rounds, retry };
}
