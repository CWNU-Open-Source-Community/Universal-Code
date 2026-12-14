import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, vi } from "vitest";
import { readV2Route, useV2Navigation } from "./navigation";

afterEach(() => {
  window.history.replaceState({}, "", "/");
  vi.restoreAllMocks();
});

it.each(["mcp", "lsp", "plugins", "terminal", "verification", "model-pricing", "model-diagnostics", "task-web", "keyboard"])(
  "keeps the originating conversation when following a %s settings shortcut", (section) => {
    expect(readV2Route("#/threads/thread-42/settings/" + section)).toEqual({
      kind: "thread", threadID: "thread-42", section: section === "keyboard" ? "shortcuts" : section,
    });
  },
);

it("restores task/settings identity and rejects malformed links without guessing another task", () => {
  expect(readV2Route("#/threads/thread-42/messages/event-8")).toEqual({ kind: "thread", threadID: "thread-42", messageID: "event-8" });
  expect(readV2Route("#/threads/thread-42/messages/%2fother")).toEqual({ kind: "invalid" });
  expect(readV2Route("#/threads/thread-42/settings/models")).toEqual({ kind: "thread", threadID: "thread-42", section: "models" });
  expect(readV2Route("#/threads/thread-42/settings/advanced-models")).toEqual({
    kind: "thread", threadID: "thread-42", section: "advanced-models",
  });
  expect(readV2Route("#/new")).toEqual({ kind: "new" });
  expect(readV2Route("#/new/settings/task-configuration")).toEqual({ kind: "new", section: "task-configuration" });
  expect(readV2Route("#/new/settings/configuration")).toEqual({ kind: "new", section: "configuration" });
  expect(readV2Route("#/new/settings/environment")).toEqual({ kind: "new", section: "environment" });
  expect(readV2Route("#/threads/thread-42/settings/environment")).toEqual({ kind: "thread", threadID: "thread-42", section: "environment" });
  expect(readV2Route("#/new/settings/usage")).toEqual({ kind: "new", section: "usage" });
  expect(readV2Route("#/threads/thread-42/settings/configuration")).toEqual({ kind: "thread", threadID: "thread-42", section: "configuration" });
  for (const hash of ["#/threads/%ZZ", "#/threads/../../another", "#/threads/%2fother", "#/threads/task/settings/unknown"]) {
    expect(readV2Route(hash)).toEqual({ kind: "invalid" });
  }
});

const resourceRoutes = [
  ["#/history", { kind: "history" }],
  ["#/threads/thread-source/records", { kind: "thread", threadID: "thread-source", panel: "records" }],
  ["#/runs/run-history", { kind: "run", resourceID: "run-history" }],
  ["#/sessions/session-history", { kind: "session", resourceID: "session-history" }],
  ["#/automations", { kind: "automations" }],
  ["#/automations/runs/run-scheduled", { kind: "automations", resourceID: "run-scheduled" }],
  ["#/threads/thread-source/runs/run-history", { kind: "run", threadID: "thread-source", resourceID: "run-history" }],
  ["#/threads/thread-source/sessions/session-history", { kind: "session", threadID: "thread-source", resourceID: "session-history" }],
  ["#/threads/thread-source/automations", { kind: "automations", threadID: "thread-source" }],
  ["#/threads/thread-source/automations/runs/run-scheduled", { kind: "automations", threadID: "thread-source", resourceID: "run-scheduled" }],
  ["#/threads/thread-source/messages/message-source", { kind: "thread", threadID: "thread-source", messageID: "message-source" }],
] as const;

it.each(resourceRoutes)("restores and serializes the explicit source %s", (hash, route) => {
  window.history.replaceState({}, "", "#/new");
  const { result } = renderHook(() => useV2Navigation());
  expect(readV2Route(hash)).toEqual(route);
  act(() => result.current.navigate(route));
  expect(window.location.hash).toBe(hash);
  expect(window.history.state).toEqual({ v2NavigationIndex: 1, v2PreviousHash: "#/new" });
});

it.each(resourceRoutes)("returns settings to %s without browser history or losing resource identity", (hash, route) => {
  window.history.replaceState({ v2NavigationIndex: 7 }, "", `${hash}/settings/models`);
  const historyBack = vi.spyOn(window.history, "back");
  const { result, unmount } = renderHook(() => useV2Navigation());
  expect(result.current.route).toEqual({ ...route, section: "models" });
  act(() => result.current.back());
  expect(historyBack).not.toHaveBeenCalled();
  expect(window.location.hash).toBe(hash);
  unmount();
  const refreshed = renderHook(() => useV2Navigation());
  expect(refreshed.result.current.route).toEqual(route);
});

it.each(["context", "checkpoints", "tools", "ui-evidence"] as const)("retains the exact Run's %s pane through settings", async (pane) => {
  const { result } = renderHook(() => useV2Navigation());
  act(() => result.current.navigate({ kind: "run", threadID: "thread-source", resourceID: "run-history", pane }));
  const source = `#/threads/thread-source/runs/run-history/${pane}`;
  expect(window.location.hash).toBe(source);
  expect(readV2Route(source)).toEqual(result.current.route);
  act(() => result.current.navigate({ ...result.current.route, section: "connections" }));
  act(() => result.current.back());
  await waitFor(() => expect(window.location.hash).toBe(source));
  expect(readV2Route(window.location.hash).resourceID).toBe("run-history");
});

it.each([
  ["#/runs/run-1", "#/history"],
  ["#/sessions/session-1", "#/history"],
  ["#/threads/task/runs/run-1", "#/threads/task/records"],
  ["#/threads/task/sessions/session-1", "#/threads/task/records"],
  ["#/automations/runs/run-1", "#/new"],
  ["#/threads/task/automations/runs/run-1", "#/threads/task"],
  ["#/threads/task/records", "#/threads/task"],
] as const)("returns %s to its explicit destination %s", (source, target) => {
  window.history.replaceState({ v2NavigationIndex: 4 }, "", source);
  const historyBack = vi.spyOn(window.history, "back");
  const { result } = renderHook(() => useV2Navigation());
  act(() => result.current.back());
  expect(historyBack).not.toHaveBeenCalled();
  expect(window.location.hash).toBe(target);
});

it("rejects malformed resources, unexpected panes and old Inspector addresses", () => {
  for (const hash of ["#/runs/run-1/unknown", "#/runs/run-1/%2fcontext", "#/runs/run-1/",
    "#/sessions/session-1/context", "#/automations/runs/run-1/checkpoints", "#/automations/runs/",
    "#/runs/%2frun/context", "#/runs/run-1/context/context", "#/sessions/%ZZ", "#/threads/task/history",
    "#/threads/thread-source/runs/%2fother", "#/new/inspector", "#/threads/task/inspector",
    "#/new/inspector/runs/run-1", "#/threads/task/inspector/sessions/session-1", "#/new/settings/inspector",
    "#/threads/task/settings/inspector", "#/history/settings/unknown"]) {
    expect(readV2Route(hash)).toEqual({ kind: "invalid" });
  }
  for (const path of ["/legacy", "/legacy/", "/legacy/threads/task", "/legacy/runs/run-direct",
    "/legacy/sessions/session-direct", "/legacy/runs/%2fother", "/legacy/sessions/%ZZ"]) {
    expect(readV2Route("", path)).toEqual({ kind: "invalid" });
    expect(readV2Route("#/threads/current", path)).toEqual({ kind: "invalid" });
  }
});

it.each([
  ["run", false], ["session", false], ["run", true], ["session", true],
] as const)("returns %s through history with one click per page, including settings/remount: %s", async (kind, withSettings) => {
  window.history.replaceState({ v2NavigationIndex: 0 }, "", "#/threads/original");
  let view = renderHook(() => useV2Navigation());
  act(() => view.result.current.navigate({ kind: "history" }));
  act(() => view.result.current.navigate({ kind, resourceID: "resource-one" }));
  const resourceHash = window.location.hash;
  if (withSettings) {
    act(() => view.result.current.navigate({ ...view.result.current.route, section: "models" }));
    act(() => view.result.current.navigate({ ...view.result.current.route, section: "appearance" }, true));
    view.unmount();
    view = renderHook(() => useV2Navigation());
    act(() => view.result.current.back());
    await waitFor(() => expect(window.location.hash).toBe(resourceHash));
  }
  act(() => view.result.current.back());
  await waitFor(() => expect(window.location.hash).toBe("#/history"));
  expect(window.history.state.v2NavigationIndex).toBe(1);
  act(() => view.result.current.back());
  await waitFor(() => expect(window.location.hash).toBe("#/threads/original"));
  expect(view.result.current.canGoBack).toBe(false);
});

it.each(["run", "session"] as const)("returns a thread %s through its existing records entry without duplicate Back steps", async (kind) => {
  window.history.replaceState({ v2NavigationIndex: 0 }, "", "#/threads/original");
  const view = renderHook(() => useV2Navigation());
  act(() => view.result.current.navigate({ kind: "thread", threadID: "original", panel: "records" }));
  act(() => view.result.current.navigate({ kind, threadID: "original", resourceID: "resource-one" }));
  act(() => view.result.current.back());
  await waitFor(() => expect(window.location.hash).toBe("#/threads/original/records"));
  expect(window.history.state.v2NavigationIndex).toBe(1);
  act(() => window.history.back());
  await waitFor(() => expect(window.location.hash).toBe("#/threads/original"));
  expect(view.result.current.canGoBack).toBe(false);
});

it("returns the records panel to its existing conversation entry", async () => {
  window.history.replaceState({ v2NavigationIndex: 0 }, "", "#/threads/original");
  const view = renderHook(() => useV2Navigation());
  act(() => view.result.current.navigate({ kind: "thread", threadID: "original", panel: "records" }));
  act(() => view.result.current.back());
  await waitFor(() => expect(window.location.hash).toBe("#/threads/original"));
  expect(window.history.state.v2NavigationIndex).toBe(0);
  expect(view.result.current.canGoBack).toBe(false);
});

it.each([
  { kind: "thread" as const, threadID: "original", section: "models" as const },
  { kind: "automations" as const, threadID: "original" },
])("returns $kind to its existing conversation entry", async (route) => {
  window.history.replaceState({ v2NavigationIndex: 0 }, "", "#/threads/original");
  const view = renderHook(() => useV2Navigation());
  act(() => view.result.current.navigate(route));
  act(() => view.result.current.back());
  await waitFor(() => expect(window.location.hash).toBe("#/threads/original"));
  expect(window.history.state.v2NavigationIndex).toBe(0);
  expect(view.result.current.canGoBack).toBe(false);
});

it.each(["run", "session"] as const)("does not back into an unrelated page when returning from %s", (kind) => {
  window.history.replaceState({}, "", "#/automations");
  const { result } = renderHook(() => useV2Navigation());
  act(() => result.current.navigate({ kind, resourceID: "resource-one" }));
  const historyBack = vi.spyOn(window.history, "back");
  act(() => result.current.back());
  expect(historyBack).not.toHaveBeenCalled();
  expect(window.location.hash).toBe("#/history");
});

it.each(["run", "session"] as const)("returns a direct %s link to history without leaving the app", (kind) => {
  window.history.replaceState({}, "", `#/${kind}s/resource-direct`);
  const { result } = renderHook(() => useV2Navigation());
  const historyBack = vi.spyOn(window.history, "back");
  act(() => result.current.back());
  expect(historyBack).not.toHaveBeenCalled();
  expect(window.location.hash).toBe("#/history");
});

it("does not guess the predecessor of an external hash link", async () => {
  window.history.replaceState({}, "", "#/history");
  const { result } = renderHook(() => useV2Navigation());
  act(() => { window.location.hash = "#/runs/external"; });
  await waitFor(() => expect(result.current.route.resourceID).toBe("external"));
  const historyBack = vi.spyOn(window.history, "back");
  act(() => result.current.back());
  expect(historyBack).not.toHaveBeenCalled();
  expect(window.location.hash).toBe("#/history");
});
