import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen } from "@testing-library/react";
import type { APIClient } from "../../api/client";
import { PermissionSettings } from "./permission-settings";

vi.mock("./browser-network-control", () => ({ V2BrowserNetworkSettings: () => null }));

it("pauses polling on hidden permission tabs without dropping the host draft", async () => {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
  try {
    const permission = { approval_mode: "ask", full_activation: "active", runtime_gate_available: true };
    const providerSearchReadiness = vi.fn().mockResolvedValue({ state: "ready", search_policy: "web" });
    const getFullCDPSession = vi.fn().mockResolvedValue({ session: { state: "none" } });
    const listThreadApplicationServices = vi.fn().mockResolvedValue({ thread_id: "thread", services: [] });
    const getThreadCommandServicePolicy = vi.fn().mockResolvedValue({ thread_id: "thread", policy: "auto" });
    const client = {
      hasControl: true, hasFullCDPSessionControl: true, hasBrowserCDPPermissionControl: true, hasFullCDPDebug: true,
      providerSearchReadiness, getFullCDPSession, getThreadCommandServicePolicy, listThreadApplicationServices,
      getThreadExecutionPermission: vi.fn().mockResolvedValue({ current_run_id: "run", current_run_mode: "full",
        current_run_synchronized: true, execution_permission: permission }),
      get: vi.fn().mockResolvedValue({ run: { status: "paused" }, execution_permission: permission,
        browser_cdp_permission: { mode: "full_debug" }, mode: { scope: { web_access_mode: "rules" } } }),
    } as unknown as APIClient;
    const queries = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={queries}>
      <PermissionSettings client={client} threadID="thread" workspaces={[]} initialTab="web" onOpenModelSettings={vi.fn()} />
    </QueryClientProvider>);
    const host = await screen.findByRole("textbox", { name: "Add allowed HTTPS hosts" });
    fireEvent.change(host, { target: { value: "docs.example.org" } });
    fireEvent.click(screen.getByRole("tab", { name: "Browser" }));
    await screen.findByRole("button", { name: "Start session" });
    fireEvent.click(screen.getByRole("tab", { name: "Dev services" }));
    await screen.findByText("Not enabled");
    fireEvent.click(screen.getByRole("tab", { name: "Approvals" }));
    await act(async () => { await vi.advanceTimersByTimeAsync(6000); });
    expect(providerSearchReadiness).toHaveBeenCalledOnce();
    expect(getFullCDPSession).toHaveBeenCalledOnce();
    expect(listThreadApplicationServices).toHaveBeenCalledOnce();
    expect(getThreadCommandServicePolicy).toHaveBeenCalledOnce();
    fireEvent.click(screen.getByRole("tab", { name: "Web and search" }));
    expect(host).toBeVisible();
    expect(host).toHaveValue("docs.example.org");
    await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
    expect(providerSearchReadiness.mock.calls.length).toBeGreaterThan(1);
  } finally {
    vi.useRealTimers();
  }
});
