import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { HealthView } from "../api/types";
import { closeDesktopUserTerminal, getDesktopUserTerminal, loadDesktopBootstrap } from "../lib/desktop-bridge";
import { useConnectionStore } from "../state/connection";
import { desktopBootstrap } from "../test/desktop-bootstrap";
import { getThreadWorkspaceState, resetWorkspaceTabsMemoryCache, setWorkspaceTerminalSession,
  useThreadWorkspaceState, workspaceTabsStorageKey } from "../v2/workspace-tabs";
import { UserTerminalPanel } from "./user-terminal-panel";

// jsdom has no terminal canvas. Keep the real panel, workspace store and RPC preflight.
vi.mock("../lib/open-user-terminal", () => ({ openUserTerminal: vi.fn() }));

const threadID = "restored-thread";
const runID = "current-run";
const native = {
  StartUserTerminal: vi.fn(), GetUserTerminal: vi.fn(), CloseUserTerminal: vi.fn(),
  ReadUserTerminal: vi.fn(), ResizeUserTerminal: vi.fn(), WriteUserTerminal: vi.fn(),
};

function RestoredPanel() {
  const state = useThreadWorkspaceState(threadID);
  return <UserTerminalPanel runID={runID} sessionID={state.terminalSessionID} recoverable={state.hadTerminalSession}
    onSession={(id, previous) => setWorkspaceTerminalSession(threadID, id, previous)} />;
}

function restore(sessionID: string) {
  // Get the real scoped record, then seed a saved value without going through today's writer.
  setWorkspaceTerminalSession(threadID, "original-id");
  const record = JSON.parse(localStorage.getItem(workspaceTabsStorageKey)!);
  const [key] = Object.keys(record.threads);
  record.threads[key].terminalSessionID = sessionID;
  delete record.threads[key].hadTerminalSession;
  localStorage.setItem(workspaceTabsStorageKey, JSON.stringify(record));
  resetWorkspaceTabsMemoryCache();
  return render(<RestoredPanel />);
}

describe("restoring desktop terminal identity", () => {
  beforeEach(async () => {
    vi.resetAllMocks();
    useConnectionStore.setState({ health: { data_store_id: "terminal-test-store" } as HealthView });
    window.go = { desktop: { DesktopBridge: {
      Bootstrap: vi.fn().mockResolvedValue({
        ...desktopBootstrap, control_token: "control-token-0123456789abcdefghijkl", read_only_default: false,
        process_execution_enabled: true, shell_execution_enabled: true, user_terminal_enabled: true,
      }),
      InstallSkillPackage: vi.fn(), PreviewSkillPackage: vi.fn(), SelectSkillPackage: vi.fn(), ...native,
    } } };
    await loadDesktopBootstrap();
  });

  afterEach(() => {
    cleanup();
    useConnectionStore.setState({ health: null });
    delete window.go;
  });

  it.each([
    ["embedded space", "term inal"],
    ["padded ID", " terminal "],
    ["control character", "term\u007final"],
    ["over 256 code units", "x".repeat(257)],
  ])("offers an explicit restart for a saved ID with %s", async (_, id) => {
    await expect(getDesktopUserTerminal(id)).rejects.toThrow();
    await expect(closeDesktopUserTerminal(id)).rejects.toThrow();
    restore(id);

    const restart = await screen.findByRole("button", { name: "Restart" });
    expect(restart).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Reconnect" })).toBeNull();
    expect(screen.queryByRole("button", { name: "End terminal" })).toBeNull();
    expect(getThreadWorkspaceState(threadID)).toMatchObject({ terminalSessionID: "", hadTerminalSession: true });
    for (const rpc of Object.values(native)) expect(rpc).not.toHaveBeenCalled();
  });

  it("keeps Start for a workspace with no terminal history", async () => {
    restore("");
    expect(await screen.findByRole("button", { name: "Start" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Restart" })).toBeNull();
    expect(getThreadWorkspaceState(threadID).hadTerminalSession).toBe(false);
    for (const rpc of Object.values(native)) expect(rpc).not.toHaveBeenCalled();
  });

  it("starts a fresh session only on explicit Restart, without replacing another PTY", async () => {
    const fresh = { protocol_version: "desktop_user_terminal.v1", session_id: "fresh", run_id: runID,
      state: "running", backend: "test", columns: 80, rows: 24, output_base_cursor: 0, output_next_cursor: 0,
      exit_code: 0, user_owned: true, agent_input_default: false, job_assigned_at_creation: true,
      kill_on_job_close: true, persistent: true, process_local: true, raw_output_persisted: false };
    native.StartUserTerminal.mockResolvedValueOnce(fresh);
    native.GetUserTerminal.mockResolvedValue(fresh);
    native.ReadUserTerminal.mockResolvedValue({ protocol_version: fresh.protocol_version, session_id: "fresh",
      base_cursor: 0, next_cursor: 0, data_base64: "", data_bytes: 0, dropped: false, state: "running" });
    restore(" corrupt ");

    const restart = await screen.findByRole("button", { name: "Restart" });
    expect(native.StartUserTerminal).not.toHaveBeenCalled();
    fireEvent.click(restart);
    expect(await screen.findByText("Terminal connected")).toBeVisible();
    expect(native.StartUserTerminal).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
      run_id: runID, replace_existing: false, confirm_debug_boundary: true,
    }));
    expect(getThreadWorkspaceState(threadID).terminalSessionID).toBe("fresh");
    expect(native.CloseUserTerminal).not.toHaveBeenCalled();
    expect(native.WriteUserTerminal).not.toHaveBeenCalled();
  });

  it("retains a valid ID until the native lookup confirms that this terminal is missing", async () => {
    const id = "界" + "x".repeat(255);
    native.GetUserTerminal
      .mockRejectedValueOnce(new Error("bridge offline"))
      .mockRejectedValueOnce({ code: "NOT_FOUND", message: "desktop user terminal is disabled" })
      .mockRejectedValueOnce({ code: "NOT_FOUND", message: "desktop terminal session was not found" });
    restore(id);

    for (const message of ["bridge offline", "desktop user terminal is disabled"]) {
      expect(await screen.findByText(message)).toBeVisible();
      expect(getThreadWorkspaceState(threadID).terminalSessionID).toBe(id);
      expect(screen.queryByRole("button", { name: "Restart" })).toBeNull();
      fireEvent.click(screen.getByRole("button", { name: "Reconnect" }));
    }
    expect(await screen.findByRole("button", { name: "Restart" })).toBeEnabled();
    expect(native.GetUserTerminal.mock.calls).toEqual([[id], [id], [id]]);
    expect(getThreadWorkspaceState(threadID)).toMatchObject({ terminalSessionID: "", hadTerminalSession: true });
    expect(native.StartUserTerminal).not.toHaveBeenCalled();
    expect(native.CloseUserTerminal).not.toHaveBeenCalled();
    expect(native.WriteUserTerminal).not.toHaveBeenCalled();
  });
});
