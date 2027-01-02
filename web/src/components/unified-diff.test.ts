import { parseUnifiedDiff } from "./unified-diff";

describe("parseUnifiedDiff", () => {
  it("tracks line numbers and excludes file headers from change counts", () => {
    const result = parseUnifiedDiff([
      "--- a/file.txt",
      "+++ b/file.txt",
      "@@ -4,2 +4,3 @@ section",
      " same",
      "-old",
      "+new",
      "+extra",
    ].join("\n"));

    expect(result.additions).toBe(2);
    expect(result.deletions).toBe(1);
    expect(result.lines.filter((line) => line.kind === "add")).toEqual([
      { kind: "add", marker: "+", newLine: 5, text: "new" },
      { kind: "add", marker: "+", newLine: 6, text: "extra" },
    ]);
    expect(result.lines.find((line) => line.kind === "delete")).toEqual(
      { kind: "delete", marker: "-", oldLine: 5, text: "old" },
    );
  });

  it("still summarizes bounded diffs without hunk metadata", () => {
    const result = parseUnifiedDiff("-before\n+after");
    expect(result).toMatchObject({ additions: 1, deletions: 1, hasHunk: false });
    expect(result.lines[0]?.oldLine).toBeUndefined();
  });

  it("keeps hunk metadata and counts in a summary with no rows", () => {
    const diff = "--- a/old\n+++ b/new\n@@ -1 +1 @@\n---old\n+++new\n";
    expect(parseUnifiedDiff(diff, 0)).toEqual({
      additions: 1, deletions: 1, hasHunk: true, totalLines: 5, lines: [],
    });
  });

  it("keeps physical blank rows and an unterminated final line", () => {
    expect(parseUnifiedDiff("").lines).toEqual([]);
    expect(parseUnifiedDiff("\r\n\n").lines.map((line) => line.text)).toEqual(["", ""]);
    const result = parseUnifiedDiff("@@ -4,2 +4,2 @@\r\n \r\n-\r\n+中文\r");
    expect(result.lines.slice(1)).toEqual([
      { kind: "context", marker: "", oldLine: 4, newLine: 4, text: "" },
      { kind: "delete", marker: "-", oldLine: 5, text: "" },
      { kind: "add", marker: "+", newLine: 5, text: "中文\r" },
    ]);
  });

  it.each([500, 2_000])("counts exactly %i rows at the preview boundary", (limit) => {
    const added = limit - 3;
    const header = "--- a/说明.txt\n+++ b/说明.txt\n";
    const value = header + "@@ -0,0 +1," + added + " @@\n" + "+你好, world\r\n".repeat(added);
    const full = parseUnifiedDiff(value);
    expect(full.lines).toHaveLength(limit);
    expect(full.totalLines).toBe(limit);
    expect(full.lines[limit - 1]).toMatchObject({ kind: "add", newLine: added, text: "你好, world" });

    const preview = parseUnifiedDiff(value + "@@ -1 +1 @@\n---old\n+++new\n", limit);
    expect(preview.lines).toEqual(full.lines);
    expect(preview).toMatchObject({ totalLines: limit + 3, additions: added + 1, deletions: 1 });
  });

  it("counts header-like source lines only inside hunk ranges", () => {
    const result = parseUnifiedDiff([
      "--- a/first.ts", "+++ b/first.ts", "@@ -1,2 +1,2 @@",
      "---counter;", "\\ No newline at end of file", "+++counter;", " next();",
      "--- /dev/null", "+++ b/second.ts", "@@ -0,0 +1 @@", "+++created;",
    ].join("\r\n"));

    expect(result).toMatchObject({ additions: 2, deletions: 1 });
    expect(result.lines.filter((line) => line.kind === "add")).toEqual([
      { kind: "add", marker: "+", newLine: 1, text: "++counter;" },
      { kind: "add", marker: "+", newLine: 1, text: "++created;" },
    ]);
    expect(result.lines.find((line) => line.kind === "delete")).toEqual(
      { kind: "delete", marker: "-", oldLine: 1, text: "--counter;" },
    );
    expect(result.lines.find((line) => line.kind === "context")).toEqual(
      { kind: "context", marker: "", oldLine: 2, newLine: 2, text: "next();" },
    );
    expect(result.lines.filter((line) => line.kind === "meta")).toHaveLength(5);
  });
});
