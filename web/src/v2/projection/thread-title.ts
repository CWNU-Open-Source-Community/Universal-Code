import type { ThreadView } from "../../api/types";

// The initial title mirrors the mission goal. Keep renames, search and exports
// exact. Without a cached mission only the first, unedited revision is known.
export function threadDisplayTitle(thread: Pick<ThreadView, "title" | "version">, goal?: string): string {
  const { title } = thread;
  if (title.length < 32 || (goal === undefined ? thread.version !== 1 : goal !== title)) return title;
  const line = title.split(/\r?\n/u, 1)[0].trim();
  const request = line.replace(/^(?:请|麻烦)?(?:你)?(?:帮我|给我|为我)?(?:实时)?(?:创建|制作|生成|绘制|编写|设计|实现|做|写)(?:一[个张份段幅])?\s*/u, "");
  if (request !== line) {
    // Prefer the subject of a structured creative brief to its format.
    const clauses = request.split(/[，,；;]/u, 4);
    for (const clause of clauses.slice(1).reverse()) {
      const subject = clause.trim().match(/^(?:主题|画面|场景|内容|用途)(?:是|为|[：:])\s*(.{4,})$/u);
      if (subject) return subject[1];
    }
    return request || title;
  }
  return line.replace(/^(?:please\s+)?(?:create|make|write|build|design|generate|draw)\s+(?:an?\s+)?/iu, "") || title;
}
