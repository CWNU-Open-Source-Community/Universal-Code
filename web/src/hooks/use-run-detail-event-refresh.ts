import { useEffect, useRef } from "react";
import { useQueryClient } from "@tanstack/react-query";
import type { RunEventStreamView } from "../api/types";

const runDetailRefreshDelayMs = 100;

// A desktop poll returns a batch; SSE updates can also share one React commit.
// Choose the newest relevant frame, not necessarily the last token in the batch.
export function latestRunStateFrame(frames: readonly RunEventStreamView[], runID: string) {
  return frames.findLast((frame) => frame.run_id === runID && frame.event.type !== "model.delta");
}

export function useRunDetailEventRefresh(
  runID: string,
  latestFrame: RunEventStreamView | undefined,
): void {
  const queryClient = useQueryClient();
  const refreshTimer = useRef<number | null>(null);

  useEffect(() => {
    if (!runID || !latestFrame || latestFrame.event.type === "model.delta" ||
      refreshTimer.current !== null) {
      return;
    }
    refreshTimer.current = window.setTimeout(() => {
      refreshTimer.current = null;
      void queryClient.invalidateQueries({ queryKey: ["run", runID], exact: true });
    }, runDetailRefreshDelayMs);
  }, [latestFrame, queryClient, runID]);

  useEffect(() => () => {
    if (refreshTimer.current !== null) {
      window.clearTimeout(refreshTimer.current);
      refreshTimer.current = null;
    }
  }, [runID]);
}
