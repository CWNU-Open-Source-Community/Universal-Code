import { onlineManager, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { APIClient } from "../../api/client";
import type { WorkspaceExplorerView } from "../../api/types";
import { WorkspaceExplorer } from "../../components/workspace-explorer";

afterEach(() => { cleanup(); onlineManager.setOnline(true); });

function snapshot(path: string, content: string, overrides: Partial<WorkspaceExplorerView> = {}): WorkspaceExplorerView {
  const bytes = new TextEncoder().encode(content).length;
  return { protocol_version: "workspace_explorer.v1", workspace_id: "work", path, kind: "file", entries: [],
    content, total_bytes: bytes, returned_bytes: bytes, truncated: false, redaction_count: 0, root_path_exposed: false,
    provenance: { version: "context_provenance.v1", source_kind: "workspace_file", source_ref: path,
      content_sha256: "a".repeat(64), instruction_authorized: false }, ...overrides };
}

function setup(file: WorkspaceExplorerView, initialLine?: number) {
  const workspaceExplore = vi.fn().mockResolvedValue(file);
  const client = { workspaceExplore } as unknown as APIClient;
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  const explorer = (line?: number, active = true, previewDelivery?: string) => <QueryClientProvider client={queries}>
    <WorkspaceExplorer client={client} workspaceID="work" runID="run" initialPath={file.path} initialLine={line}
      active={active} previewDelivery={previewDelivery} />
  </QueryClientProvider>;
  const view = render(explorer(initialLine));
  return { workspaceExplore, view, explorer };
}

it.each([["page.HTML", "html"], ["test.htm", "html"], ["art/chart.svg", "svg"]])(
  "opens %s in a fresh opaque sandbox and sends the existing snapshot once", async (path, format) => {
    const content = '<svg id="untrusted"></svg><script>parent.document.title="untrusted"</script>';
    const { workspaceExplore, view } = setup(snapshot(path, content));
    const frame = await screen.findByTitle(`Preview ${path}`) as HTMLIFrameElement;
    expect(frame).toHaveAttribute("src", "/static-preview.html");
    expect(frame).toHaveAttribute("sandbox", "allow-scripts");
    expect(frame).toHaveAttribute("referrerpolicy", "no-referrer");
    expect(frame).not.toHaveAttribute("srcdoc");
    expect(view.container.querySelector("#untrusted, script")).toBeNull();
    expect(screen.getByRole("button", { name: "Preview", pressed: true })).toBeVisible();
    const send = vi.spyOn(frame.contentWindow!, "postMessage").mockImplementation(() => {});
    fireEvent.load(frame);
    expect(send).toHaveBeenCalledExactlyOnceWith({ type: "uc-static-preview", format, content }, "*");
    fireEvent.click(screen.getByRole("button", { name: "Source" }));
    expect(view.container.querySelector("iframe")).toBeNull();
    expect(view.container.querySelector(".explorer-file-lines")).toHaveTextContent(content);
    fireEvent.click(screen.getByRole("button", { name: "Preview" }));
    expect(screen.getByTitle(`Preview ${path}`)).not.toBe(frame);
    expect(workspaceExplore).toHaveBeenCalledExactlyOnceWith("work", path, expect.any(AbortSignal), "static");
  });

it.each([{ truncated: true }, { total_bytes: 1000 }, { redaction_count: 1 }])(
  "keeps incomplete or redacted %j on source without running a frame", async (overrides) => {
    const { view } = setup(snapshot("page.html", "<h1>Partial</h1>", overrides));
    expect(await screen.findByRole("button", { name: "Preview" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Source", pressed: true })).toBeVisible();
    expect(view.container.querySelector("iframe")).toBeNull();
    expect(screen.getByText(/only the source/iu)).toBeVisible();
  });

it("keeps cached code unmounted while an offline reactivation waits for authorization", async () => {
  const { workspaceExplore, view, explorer } = setup(snapshot("demo.html", "cached"));
  await screen.findByTitle("Preview demo.html");
  view.rerender(explorer(undefined, false));
  act(() => onlineManager.setOnline(false));
  view.rerender(explorer());
  expect(screen.queryByTitle("Preview demo.html")).toBeNull();
  expect(screen.getByRole("status")).toHaveTextContent("Preview paused");
  expect(workspaceExplore).toHaveBeenCalledOnce();
  workspaceExplore.mockRejectedValueOnce(new Error("no longer authorized"));
  act(() => onlineManager.setOnline(true));
  expect(await screen.findByText("Unable to read Workspace files", { selector: '[role="alert"]' })).toBeVisible();
  expect(workspaceExplore).toHaveBeenCalledTimes(2);
  expect(screen.queryByTitle("Preview demo.html")).toBeNull();
});

it("reads the latest delivery after an older read finishes instead of running its stale response", async () => {
  const { workspaceExplore, view, explorer } = setup(snapshot("demo.svg", "initial"));
  await screen.findByTitle("Preview demo.svg");
  let resolveOld!: (result: WorkspaceExplorerView) => void;
  let resolveNew!: (result: WorkspaceExplorerView) => void;
  workspaceExplore.mockReturnValueOnce(new Promise<WorkspaceExplorerView>((resolve) => { resolveOld = resolve; }))
    .mockReturnValueOnce(new Promise<WorkspaceExplorerView>((resolve) => { resolveNew = resolve; }));
  fireEvent.click(screen.getByRole("button", { name: "Reload file" }));
  await waitFor(() => expect(screen.queryByTitle("Preview demo.svg")).toBeNull());
  view.rerender(explorer(undefined, true, "delivery-2"));
  await act(async () => resolveOld(snapshot("demo.svg", "stale")));
  await waitFor(() => expect(workspaceExplore).toHaveBeenCalledTimes(3));
  expect(screen.queryByTitle("Preview demo.svg")).toBeNull();
  await act(async () => resolveNew(snapshot("demo.svg", "latest")));
  const frame = await screen.findByTitle("Preview demo.svg") as HTMLIFrameElement;
  const send = vi.spyOn(frame.contentWindow!, "postMessage").mockImplementation(() => {});
  fireEvent.load(frame);
  expect(send).toHaveBeenCalledExactlyOnceWith({ type: "uc-static-preview", format: "svg", content: "latest" }, "*");
});

it("preserves citations and fetches a fresh bounded snapshot on reload", async () => {
  const { workspaceExplore, view, explorer } = setup(snapshot("page.html", "first\nsecond"), 2);
  expect(await screen.findByText("Positioned at line 2")).toBeVisible();
  expect(view.container.querySelector("iframe")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Preview" }));
  const first = screen.getByTitle("Preview page.html");
  workspaceExplore.mockResolvedValueOnce(snapshot("page.html", "changed"));
  fireEvent.click(screen.getByRole("button", { name: "Reload file" }));
  await waitFor(() => expect(screen.getByTitle("Preview page.html")).not.toBe(first));
  expect(workspaceExplore).toHaveBeenCalledTimes(2);
  view.rerender(explorer(1));
  expect(await screen.findByText("Positioned at line 1")).toBeVisible();
  expect(screen.getByText("changed")).toBeVisible();
});

it("does not accept readiness from unrelated windows or leave focus inside a newly loaded file", async () => {
  setup(snapshot("test.html", "<input autofocus>"));
  const frame = await screen.findByTitle("Preview test.html") as HTMLIFrameElement;
  const search = screen.getByRole("searchbox");
  search.focus();
  fireEvent.load(frame);
  const ready = (source: Window | null) => act(() => {
    window.dispatchEvent(new MessageEvent("message", { data: { type: "uc-static-preview-ready" }, origin: "null", source }));
  });
  ready(window);
  expect(screen.getByText("Loading preview…")).toBeInTheDocument();
  frame.focus();
  ready(frame.contentWindow);
  expect(screen.queryByText("Loading preview…")).toBeNull();
  expect(search).toHaveFocus();
});
