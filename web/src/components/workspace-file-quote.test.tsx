import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import DOMPurify from "dompurify";
import userEvent from "@testing-library/user-event";
import type { APIClient } from "../api/client";
import type { WorkspaceExplorerView } from "../api/types";
import { WorkspaceExplorer } from "./workspace-explorer";
import type { WorkspaceQuoteResult } from "./workspace-file-quote";

const content = "before\n  selected start\n\n```inside the file\nselected end\nafter";
function snapshot(path = "src/example.ts", digest = "a".repeat(64)): WorkspaceExplorerView {
  return { protocol_version: "workspace_explorer.v1", workspace_id: "actual-worktree", path, kind: "file", entries: [],
    content, returned_bytes: content.length, total_bytes: 500, truncated: true, redaction_count: 1, root_path_exposed: false,
    provenance: { version: "context_provenance.v1", source_kind: "workspace_file", source_ref: path,
      content_sha256: digest, instruction_authorized: false } };
}
function jsonSnapshot(content: string) {
  const bytes = new TextEncoder().encode(content).length;
  return { ...snapshot("values.json"), content, returned_bytes: bytes, total_bytes: bytes, truncated: false, redaction_count: 0 };
}
function setup(outcome: WorkspaceQuoteResult = "added", file = snapshot(), initialLine?: number) {
  const client = { workspaceExplore: vi.fn().mockResolvedValue(file) } as unknown as APIClient;
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  const quote = vi.fn((_content: string) => outcome);
  const returned = vi.fn();
  const component = (runID = "actual-run", path = file.path) => <QueryClientProvider client={queryClient}>
    <p>Outside the file</p>
    <WorkspaceExplorer client={client} workspaceID="actual-worktree" runID={runID} initialPath={path} initialLine={initialLine}
      onQuote={quote} onReturnToDraft={returned} />
  </QueryClientProvider>;
  return { ...render(component()), client, queryClient, quote, returned, component };
}
function firstText(container: HTMLElement, line: number) {
  const content = container.querySelector(`[data-line="${line}"] .explorer-line-content`)!;
  return document.createTreeWalker(content, NodeFilter.SHOW_TEXT).nextNode()!;
}
function select(container: HTMLElement, first: number, firstOffset: number, last: number, lastOffset: number) {
  const start = firstText(container, first);
  const end = firstText(container, last);
  act(() => {
    const range = document.createRange(); range.setStart(start, firstOffset); range.setEnd(end, lastOffset);
    const selection = document.getSelection()!; selection.removeAllRanges(); selection.addRange(range);
    document.dispatchEvent(new Event("selectionchange"));
  });
}
afterEach(() => { document.getSelection()?.removeAllRanges(); });

it("defers late syntax highlighting until the user releases the source selection", async () => {
  let release!: () => void;
  const pending = new Promise<void>((resolve) => { release = resolve; });
  vi.doMock("./workspace-highlight", async () => {
    await pending;
    return vi.importActual("./workspace-highlight");
  });
  try {
    const { container } = setup("added", { ...snapshot(), content: "const value = 42;" });
    await screen.findByRole("button", { name: "Quote selected lines" });
    select(container, 1, 6, 1, 11);
    await act(async () => { release(); await import("./workspace-highlight"); });
    expect(document.getSelection()?.toString()).toBe("value");
    expect(container.querySelector(".hljs-keyword")).toBeNull();
    act(() => {
      document.getSelection()!.removeAllRanges();
      document.dispatchEvent(new Event("selectionchange"));
    });
    await waitFor(() => expect(container.querySelector(".hljs-keyword")).toHaveTextContent("const"));
  } finally {
    vi.doUnmock("./workspace-highlight");
  }
});

it("leaves unknown languages and oversized sources as plain text", async () => {
  const { highlightSourceLines } = await import("./workspace-highlight");
  const source = "const label = 'hello';";
  expect(highlightSourceLines(source, "plaintext")).toBeUndefined();
  expect(highlightSourceLines(source.padEnd(50_001), "typescript")).toBeUndefined();
});

it("keeps a long string colored when its literal span tags are source text", async () => {
  const content = JSON.stringify("中文 🚀 " + "<span>".repeat(8193));
  const { container } = setup("added", jsonSnapshot(content));
  await waitFor(() => expect(container.querySelector(".hljs-string")?.textContent).toBe(content));
});

it("skips building a dense token tree while keeping the original lines, highlight and quote", async () => {
  const highlight = vi.spyOn(await import("./workspace-highlight"), "highlightSourceLines");
  const purifier: { sanitize(source: string, config: { RETURN_DOM_FRAGMENT: true }): DocumentFragment | null } = DOMPurify;
  const sanitize = vi.spyOn(purifier, "sanitize").mockReturnValue(null);
  const lines = ["[", '"English 中文 🚀",', "", "0,".repeat(8192) + "1", "]", ""];
  const content = lines.join("\r\n");
  const { container, quote } = setup("added", jsonSnapshot(content), 4);
  await waitFor(() => expect(highlight).toHaveBeenCalled());
  expect(sanitize.mock.calls.length).toBe(0);
  const rows = container.querySelectorAll(".explorer-line-content");
  expect(Array.from(rows, row => row.textContent).join("\n")).toBe(content);
  expect(container.querySelector(".explorer-line-content span")).toBeNull();
  expect(container.querySelector(".explorer-line-number.is-highlighted")).toHaveTextContent("4");
  expect(rows[3].parentElement).toHaveClass("is-highlighted");
  select(container, 2, 1, 4, 3);
  fireEvent.click(screen.getByRole("button", { name: "Quote selected lines" }));
  expect(quote.mock.calls[0][0]).toContain(lines.slice(1, 4).join("\r\n"));
});

it("renders the original source as text when the sanitizer returns no fragment", async () => {
  // Limit the spy to DOMPurify's fragment overload; its other return types depend on the options.
  const purifier: { sanitize(source: string, config: { RETURN_DOM_FRAGMENT: true }): DocumentFragment | null } = DOMPurify;
  const sanitize = vi.spyOn(purifier, "sanitize").mockReturnValue(null);
  const content = 'const label = "<b>literal</b>";\r\n';
  const { container } = setup("added", { ...snapshot(), content });
  await waitFor(() => expect(sanitize).toHaveBeenCalled());
  const rows = container.querySelectorAll(".explorer-line-content");
  expect(Array.from(rows, row => row.textContent).join("\n")).toBe(content);
  expect(container.querySelector(".explorer-line-content b, .explorer-line-content span")).toBeNull();
});

it("keeps multiline syntax and quotes from a nested token to the next line's column zero", async () => {
  const lines = ["/* Start", "   End */", 'const label = "<img src=x onerror=alert(1)>";', "  return label;", "const next = 2;", ""];
  const content = lines.join("\r\n");
  const { container, quote } = setup("added", { ...snapshot("src/example.tsx"), content,
    truncated: false, redaction_count: 0, returned_bytes: content.length, total_bytes: content.length });
  const line = (n: number) => container.querySelector(`[data-line="${n}"] .explorer-line-content`)!;
  await waitFor(() => expect(line(2)?.querySelector(".hljs-comment")).toHaveTextContent("End */"));
  expect(Array.from(container.querySelectorAll(".explorer-line-content"), (node) => node.textContent).join("\n")).toBe(content);
  expect(container.querySelector("img")).toBeNull();
  act(() => {
    const range = document.createRange();
    range.setStart(line(3).querySelector(".hljs-string")!.firstChild!, 2);
    range.setEnd(line(5).querySelector(".hljs-keyword")!.firstChild!, 0);
    document.getSelection()!.addRange(range);
    document.dispatchEvent(new Event("selectionchange"));
  });
  fireEvent.click(screen.getByRole("button", { name: "Quote selected lines" }));
  expect(quote.mock.calls[0][0]).toContain("Preview lines 3–4");
  expect(quote.mock.calls[0][0]).toContain(lines.slice(2, 4).join("\r\n"));
  expect(quote.mock.calls[0][0]).not.toContain("const next");
});

it("quotes the full selected source lines with exact provenance, blank lines, safe fences, and no send", async () => {
  const { container, quote, returned, client } = setup();
  const user = userEvent.setup();
  const button = await screen.findByRole("button", { name: "Quote selected lines" });
  expect(button).toBeDisabled();
  select(container, 2, 4, 5, 3);
  expect(screen.getByText("Preview lines 2–5")).toBeVisible();
  await user.click(button);
  expect(quote).toHaveBeenCalledOnce();
  const excerpt = quote.mock.calls[0][0];
  for (const part of ['File excerpt: "src/example.ts"', "Preview lines 2–5", "Source workspace: actual-worktree", "Source run: actual-run",
    "a".repeat(64), "truncated", "redacted", "````text\n  selected start\n\n```inside the file\nselected end\n````"]) {
    expect(excerpt).toContain(part);
  }
  expect(excerpt).not.toContain("before"); expect(excerpt).not.toContain("after");
  expect(screen.getByRole("status")).toHaveTextContent("Not sent");
  fireEvent.click(button); // A second click cannot duplicate an already consumed selection.
  expect(quote).toHaveBeenCalledOnce();
  expect(client.workspaceExplore).toHaveBeenCalledTimes(1);
  await user.click(screen.getByRole("button", { name: "Return to chat draft" }));
  expect(returned).toHaveBeenCalledOnce();
});

it("excludes an end boundary at the next line's column zero and rejects selections crossing outside the source", async () => {
  const { container, quote } = setup();
  const button = await screen.findByRole("button", { name: "Quote selected lines" });
  select(container, 2, 0, 5, 0);
  fireEvent.click(button);
  expect(quote.mock.calls[0][0]).toContain("Preview lines 2–4");
  expect(quote.mock.calls[0][0]).not.toContain("selected end");
  act(() => {
    const range = document.createRange();
    range.setStart(screen.getByText("Outside the file").firstChild!, 1);
    range.setEnd(firstText(container, 2), 3);
    document.getSelection()!.addRange(range);
    document.dispatchEvent(new Event("selectionchange"));
  });
  expect(button).toBeDisabled();
});

it("resolves column-zero element boundaries without testing each source row for intersection", async () => {
  const lines = Array.from({ length: 180 }, (_, i) => "row " + (i + 1));
  lines[81] = lines[84] = "";
  const { container, quote } = setup("added", { ...snapshot("wide.txt"), content: lines.join("\n") });
  const button = await screen.findByRole("button", { name: "Quote selected lines" });
  const rows = container.querySelectorAll(".explorer-line-content");
  const intersections = vi.spyOn(Range.prototype, "intersectsNode");
  try {
    act(() => {
      const selection = document.getSelection()!;
      selection.setBaseAndExtent(rows[85], 0, rows[80], rows[80].childNodes.length);
      document.dispatchEvent(new Event("selectionchange"));
    });
    expect(screen.getByText("Preview lines 83–84")).toBeVisible();
    expect(intersections.mock.calls.length).toBeLessThan(30);
    fireEvent.click(button);
    expect(quote.mock.calls[0][0]).toContain("row 83\nrow 84");
  } finally {
    intersections.mockRestore();
  }
});

it("does not quote a selection consisting only of empty lines and adjacent boundaries", async () => {
  const { container, quote } = setup("added", snapshot("plain.txt"));
  const button = await screen.findByRole("button", { name: "Quote selected lines" });
  select(container, 2, firstText(container, 2).textContent!.length, 4, 0);
  expect(button).toBeDisabled();
  expect(quote).not.toHaveBeenCalled();
});

it("excludes just the CRLF separators from either edge of a source selection", async () => {
  const content = "left\r\n\r\n\r\nright\r\n \r\nx\ry\r\nend\r";
  const { container, quote } = setup("added", { ...snapshot("plain.txt"), content });
  const button = await screen.findByRole("button", { name: "Quote selected lines" });
  select(container, 1, 4, 4, 0);
  expect(button).toBeDisabled();
  select(container, 2, 0, 3, 1);
  expect(button).toBeDisabled();
  select(container, 1, 4, 4, 1);
  expect(screen.getByText("Preview lines 4–4")).toBeVisible();
  select(container, 1, 1, 3, 1);
  expect(screen.getByText("Preview lines 1–1")).toBeVisible();

  // Spaces and standalone carriage returns are source text.
  select(container, 5, 0, 5, 1);
  expect(screen.getByText("Preview lines 5–5")).toBeVisible();
  select(container, 6, 1, 6, 2);
  expect(screen.getByText("Preview lines 6–6")).toBeVisible();
  select(container, 7, 3, 7, 4);
  expect(screen.getByText("Preview lines 7–7")).toBeVisible();
  select(container, 1, 2, 4, 1);
  fireEvent.click(button);
  expect(quote.mock.calls[0][0]).toContain("left\r\n\r\n\r\nright");
});

it.each(["file", "run", "snapshot"] as const)("discards the old range when the %s identity changes, even if the displayed text is identical", async (change) => {
  const { container, component, client, queryClient, rerender, quote } = setup();
  await screen.findByRole("button", { name: "Quote selected lines" });
  select(container, 2, 0, 5, 3);
  if (change === "file") {
    vi.mocked(client.workspaceExplore).mockResolvedValue(snapshot("src/other.ts"));
    rerender(component("actual-run", "src/other.ts"));
    await waitFor(() => expect(client.workspaceExplore).toHaveBeenLastCalledWith("actual-worktree", "src/other.ts", expect.any(AbortSignal)));
  } else if (change === "run") rerender(component("other-run"));
  else act(() => { queryClient.setQueryData(["workspace", "actual-worktree", "explore", "src/example.ts"], snapshot(undefined, "b".repeat(64))); });
  await waitFor(() => expect(screen.getByRole("button", { name: "Quote selected lines" })).toBeDisabled());
  expect(quote).not.toHaveBeenCalled();
});

it.each(["unsaved", "blocked"] as const)("reports a %s draft without claiming persistence or silently losing the excerpt", async (outcome) => {
  const { container, quote } = setup(outcome);
  const button = await screen.findByRole("button", { name: "Quote selected lines" });
  select(container, 2, 0, 2, 5);
  fireEvent.click(button);
  expect(screen.getByRole("alert")).toHaveTextContent(outcome === "unsaved" ? "local saving failed" : "Could not append");
  fireEvent.click(button);
  expect(quote).toHaveBeenCalledTimes(outcome === "unsaved" ? 1 : 2);
});
