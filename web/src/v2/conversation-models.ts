import { useQuery } from "@tanstack/react-query";
import type { APIClient } from "../api/client";

export function useConversationModels(client: APIClient, enabled: boolean) {
  const catalog = useQuery({
    queryKey: ["v2", "models", "available-routes"],
    queryFn: ({ signal }) => client.availableModelRoutes(signal),
    enabled: enabled && Boolean(client.hasModelControl),
    staleTime: 30_000,
  });
  // Match thread creation. The registry can still name an internal or outdated code route.
  const selectable = catalog.data?.routes.filter((route) => route.selectable) ?? [];
  const defaultModel = selectable.find((route) => route.default_for_routes?.includes("code")) ?? selectable[0];
  return { catalog, selectable, defaultModel };
}

const modelVariantNames: Record<string, string> = {
  flash: "Flash", pro: "Pro", chat: "Chat", reasoner: "Reasoner", coder: "Coder",
  thinking: "Thinking", instruct: "Instruct", mini: "Mini", nano: "Nano",
  terra: "Terra", sol: "Sol", luna: "Luna", astra: "Astra", codex: "Codex",
};

export function modelDisplayName(model: string): string {
  const basename = model.split("/").filter(Boolean).at(-1) || model;
  const variants = (parts: string[]) => parts.map((part) => modelVariantNames[part.toLowerCase()] ?? part).join(" ");
  if (basename.toLowerCase() === "deepseek-flash") return "DeepSeek Flash";
  const deepseek = /^deepseek-([vr]\d+(?:\.\d+)?)((?:-[a-z0-9.]+)*)$/iu.exec(basename);
  if (deepseek) return ["DeepSeek", deepseek[1].toUpperCase(), variants(deepseek[2].split("-").filter(Boolean))].filter(Boolean).join(" ");
  const gpt = /^gpt-(\d+(?:\.\d+)?o?)((?:-[a-z0-9.]+)*)$/iu.exec(basename);
  if (gpt) return [`GPT-${gpt[1]}`, variants(gpt[2].split("-").filter(Boolean))].filter(Boolean).join(" ");
  const claude = /^claude-(sonnet|opus|haiku|fable)-(\d{1,2})(?:-(\d{1,2}))?((?:-[a-z0-9.]+)*)$/iu.exec(basename);
  if (claude) {
    const suffix = claude[4].split("-").filter(Boolean);
    // Only the known Claude snapshot position may omit a valid calendar date.
    // Keep all remaining variant tokens, including unrecognized/custom ones.
    if (/^20\d{6}$/u.test(suffix[0] ?? "")) {
      const stamp = suffix[0];
      const year = Number(stamp.slice(0, 4)), month = Number(stamp.slice(4, 6)), day = Number(stamp.slice(6, 8));
      const date = new Date(Date.UTC(year, month - 1, day));
      if (date.getUTCFullYear() === year && date.getUTCMonth() === month - 1 && date.getUTCDate() === day) suffix.shift();
    }
    const family = claude[1][0].toUpperCase() + claude[1].slice(1).toLowerCase();
    return ["Claude", family, `${claude[2]}${claude[3] ? `.${claude[3]}` : ""}`, variants(suffix)].filter(Boolean).join(" ");
  }
  return basename;
}
