import { skipToken, useQuery, type QueryClient } from "@tanstack/react-query";
import { useMemo } from "react";
import { fileAttachmentIdentities } from "../api/file-attachments";
import { imageIdentities } from "../api/image-attachments";
import type { QueuedMessages } from "../api/queued-messages";
import type { ThreadTranscriptItemView } from "../api/types";
import type { V2TurnInput } from "./use-thread-turn";
import type { NarrativeEntry } from "./projection/narrative";

// Local rendering evidence is scoped to the pending operation, including
// across a view change. Never write it to the request or the recovery journal.
type PendingInputEvidence = { runID: string; messageID: string } |
  { runID: string; ordinal: number; sequence: number };

type PendingInputs = Record<string, PendingInputEvidence>;
const pendingInputsKey = (threadID: string) => ["v2", "pending-inputs", threadID] as const;

export function setPendingInputEvidence(queries: QueryClient, input: V2TurnInput, evidence?: PendingInputEvidence) {
  queries.setQueryData<PendingInputs>(pendingInputsKey(input.threadID), (current) => {
    if (evidence) return { ...current, [input.operationKey]: evidence };
    if (!current?.[input.operationKey]) return current;
    const next = { ...current };
    delete next[input.operationKey];
    return next;
  });
}

type OptimisticInput = Pick<V2TurnInput, "images" | "attachments" | "createdAt" | "deliveryMode"> & { id: string; text: string };

function attachmentKey({ images, attachments }: Pick<V2TurnInput, "images" | "attachments">) {
  return JSON.stringify([imageIdentities(images), fileAttachmentIdentities(attachments)]);
}

export function usePendingInputs(threadID: string, inputs: OptimisticInput[], entries: NarrativeEntry[],
  sources: Map<string, ThreadTranscriptItemView>, queue?: QueuedMessages) {
  const { data } = useQuery<PendingInputs>({ queryKey: pendingInputsKey(threadID), queryFn: skipToken });
  return useMemo(() => pendingInputs(inputs, data, entries, sources, queue), [inputs, data, entries, sources, queue]);
}

// Only retire the provisional bubble. Distinct saved events always stay distinct.
function pendingInputs(inputs: OptimisticInput[], evidence: PendingInputs | undefined,
  entries: NarrativeEntry[], sources: Map<string, ThreadTranscriptItemView>, queue?: QueuedMessages): NarrativeEntry[] {
  if (!inputs.length) return [];
  const remaining = new Set(inputs);
  const admitted = new Map<string, Map<string, OptimisticInput>>();
  const unmatched = new Map<string, OptimisticInput[]>();
  for (const input of inputs) {
    const known = evidence?.[input.id];
    if (known && "messageID" in known) {
      const run = admitted.get(known.runID) ?? new Map<string, OptimisticInput>();
      run.set(known.messageID, input);
      admitted.set(known.runID, run);
    } else if (known || input.id.startsWith("v2-thread-create-turn-")) {
      const group = unmatched.get(input.text) ?? [];
      group.push(input);
      unmatched.set(input.text, group);
    }
  }
  const queued = new Map(queue?.items.map((item) => [item.id, item]));
  for (const entry of entries) {
    if (!remaining.size) break;
    if (entry.kind !== "user" || entry.provisional) continue;
    const source = sources.get(entry.id);
    if (!source?.durable || source.provisional || source.kind !== "operator_input") continue;
    const id = source.source_ref || source.canonical_id;
    const confirmed = admitted.get(source.run_id)?.get(id);
    if (confirmed) {
      remaining.delete(confirmed);
      continue;
    }
    if (!unmatched.size || entry.status === "cancelled" || entry.promotedFromMessageID) continue;
    // The queue has the full body for the exact message, even if the transcript
    // shows only its 4,096-code-point preview. Never infer equality by prefix.
    const original = source.run_id === queue?.run_id ? queued.get(id) : undefined;
    if (original && (original.revision !== 0 || original.content_redacted)) continue;
    // Avoid serializing every historical body and attachment list on each send.
    const text = original?.content ?? entry.text;
    const candidates = unmatched.get(text);
    if (!candidates || (!original && text.endsWith("…") && Array.from(text).length === 4096)) continue;
    const match = candidates.find((input) => {
      if (!remaining.has(input) || (input.deliveryMode ?? "next_turn") !== (entry.deliveryMode ?? "next_turn")) return false;
      const before = evidence?.[input.id];
      // Older pages can arrive after Send. Compare durable positions, never
      // the browser clock. Only creation can start without a transcript.
      const newer = before ? "sequence" in before && (source.run_ordinal > before.ordinal ||
        source.run_id === before.runID && source.sequence > before.sequence)
        : source.run_ordinal === 1 && (!original || original.sequence === 1);
      return newer && attachmentKey(input) === attachmentKey(original ?? entry);
    });
    if (match) remaining.delete(match);
  }
  return [...remaining].map((input) => ({ id: input.id, kind: "user", text: input.text,
    images: input.images, attachments: input.attachments, createdAt: input.createdAt, provisional: true }));
}
