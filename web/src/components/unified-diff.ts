export type UnifiedDiffLineKind = "add" | "delete" | "context" | "hunk" | "meta";

export type UnifiedDiffLine = {
  kind: UnifiedDiffLineKind;
  marker: string;
  oldLine?: number;
  newLine?: number;
  text: string;
};

export type UnifiedDiff = {
  additions: number;
  deletions: number;
  totalLines: number;
  hasHunk: boolean;
  lines: UnifiedDiffLine[];
};

const hunkPattern = /^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@(.*)$/;

// The limit only bounds retained rows. Counts always cover the complete diff.
export function parseUnifiedDiff(value: string, lineLimit = Infinity): UnifiedDiff {
  let additions = 0;
  let deletions = 0;
  let oldLine: number | undefined;
  let newLine: number | undefined;
  let oldRemaining = 0;
  let newRemaining = 0;
  const lines: UnifiedDiffLine[] = [];
  let totalLines = 0;
  let hasHunk = false;

  // A final LF terminates its row. Only a CR immediately before an LF belongs
  // to the terminator, so an unterminated last line keeps any trailing CR.
  for (let start = 0; start < value.length;) {
    const lf = value.indexOf("\n", start);
    const end = lf < 0 ? value.length : lf;
    const rawLine = value.slice(start, lf > start && value[lf - 1] === "\r" ? lf - 1 : end);
    start = end + 1;
    const retain = totalLines < lineLimit;
    totalLines += 1;

    // Within the hunk ranges, --- and +++ are removed/added source text.
    if (oldRemaining > 0 || newRemaining > 0) {
      if (rawLine.startsWith("-") && oldRemaining > 0) {
        deletions += 1;
        if (retain) lines.push({ kind: "delete", marker: "-", oldLine, text: rawLine.slice(1) });
        oldLine! += 1;
        oldRemaining -= 1;
        continue;
      }
      if (rawLine.startsWith("+") && newRemaining > 0) {
        additions += 1;
        if (retain) lines.push({ kind: "add", marker: "+", newLine, text: rawLine.slice(1) });
        newLine! += 1;
        newRemaining -= 1;
        continue;
      }
      if (rawLine.startsWith(" ") && oldRemaining > 0 && newRemaining > 0) {
        if (retain) lines.push({ kind: "context", marker: "", oldLine, newLine, text: rawLine.slice(1) });
        oldLine! += 1;
        newLine! += 1;
        oldRemaining -= 1;
        newRemaining -= 1;
        continue;
      }
      if (rawLine.startsWith("\\ No newline")) {
        if (retain) lines.push({ kind: "meta", marker: "", text: rawLine });
        continue;
      }
    }
    oldRemaining = 0;
    newRemaining = 0;
    oldLine = undefined;
    newLine = undefined;
    const hunk = hunkPattern.exec(rawLine);
    if (hunk) {
      hasHunk = true;
      oldLine = Number(hunk[1]);
      oldRemaining = Number(hunk[2] ?? 1);
      newLine = Number(hunk[3]);
      newRemaining = Number(hunk[4] ?? 1);
      if (retain) lines.push({ kind: "hunk", marker: "@@", text: rawLine });
      continue;
    }
    if (rawLine.startsWith("+++") || rawLine.startsWith("---") ||
      rawLine.startsWith("diff ") || rawLine.startsWith("index ") ||
      rawLine.startsWith("\\ No newline")) {
      if (retain) lines.push({ kind: "meta", marker: "", text: rawLine });
      continue;
    }
    if (rawLine.startsWith("+")) {
      additions += 1;
      if (retain) lines.push({ kind: "add", marker: "+", newLine, text: rawLine.slice(1) });
      continue;
    }
    if (rawLine.startsWith("-")) {
      deletions += 1;
      if (retain) lines.push({ kind: "delete", marker: "-", oldLine, text: rawLine.slice(1) });
      continue;
    }
    if (rawLine.startsWith(" ")) {
      if (retain) lines.push({ kind: "context", marker: "", oldLine, newLine, text: rawLine.slice(1) });
      continue;
    }
    if (retain) lines.push({ kind: "meta", marker: "", text: rawLine });
  }

  return { additions, deletions, totalLines, hasHunk, lines };
}
