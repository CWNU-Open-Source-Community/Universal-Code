import { createContext, useMemo, type ReactNode } from "react";
import type { APIClient } from "../api/client";

// Keep explicitly opened replies available for synchronous scroll restoration.
// Bound the combined keys and text to one million UTF-16 code units per workbench.
const maxUnits = 1_000_000;
function recentReplies() {
  const saved = new Map<string, string>();
  let used = 0;
  return {
    read: (key: string) => saved.get(key),
    remember(key: string, text: string) {
      if (key.length + text.length > maxUnits) return;
      const previous = saved.get(key);
      if (previous !== undefined) {
        used -= key.length + previous.length;
        saved.delete(key);
      }
      saved.set(key, text);
      used += key.length + text.length;
      for (const [id, body] of saved) {
        if (used <= maxUnits) break;
        saved.delete(id);
        used -= id.length + body.length;
      }
    },
  };
}

export const ReplyMemory = createContext<ReturnType<typeof recentReplies> | null>(null);

export function ReplyMemoryProvider({ client, children }: { client: APIClient; children: ReactNode }) {
  const memory = useMemo(recentReplies, [client]);
  return <ReplyMemory.Provider value={memory}>{children}</ReplyMemory.Provider>;
}
