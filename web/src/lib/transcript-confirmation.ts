import type { ThreadTranscriptItemView } from "../api/types";
import { compareTimestamps } from "./compare-timestamps";

// Go's RFC3339Nano range: a complete clock with a zone and up to nine
// fractional digits. JS Date.parse also accepts date-only strings and can
// silently normalize a non-existent day, neither of which confirms a reply.
const timestamp = /^(\d{4})-(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])[Tt](?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d{1,9})?(?:[Zz]|[+-](?:[01]\d|2[0-3]):[0-5]\d)$/;
const monthDays = [31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31];

export function isConfirmationTimestamp(value: string): boolean {
  const parts = timestamp.exec(value);
  if (!parts) return false;
  const year = Number(parts[1]), month = Number(parts[2]), day = Number(parts[3]);
  const leap = year % 4 === 0 && (year % 100 !== 0 || year % 400 === 0);
  return day <= monthDays[month - 1] + (month === 2 && leap ? 1 : 0);
}

export function confirmsAtOrAfter(savedAt: string, startedAt: string): boolean {
  return isConfirmationTimestamp(savedAt) && isConfirmationTimestamp(startedAt) &&
    compareTimestamps(savedAt, startedAt) >= 0;
}

// A regular progress message carries a one-based tool round. A branch can
// copy older assistant text into a new run without a round; its source_ref
// identifies that historical copy. Neither is the new run's saved root body.
export function isSavedRootMessage(item: ThreadTranscriptItemView): boolean {
  return item.source === "model" && item.durable && !item.provisional &&
    item.kind === "model_update" && item.activity_type === "message" && item.stage === "result" &&
    item.tool_round == null && !item.source_ref?.startsWith("branch-assistant:");
}
