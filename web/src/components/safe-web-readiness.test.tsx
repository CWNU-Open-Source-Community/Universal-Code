import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import type { APIClient } from "../api/client";
import { SafeWebReadinessPanel } from "./safe-web-readiness";

function mount(safeWebReadiness: ReturnType<typeof vi.fn>) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const client = { safeWebReadiness } as unknown as APIClient;
  render(<QueryClientProvider client={queryClient}><SafeWebReadinessPanel client={client} /></QueryClientProvider>);
}

it("rechecks blocked evidence and displays readiness only after the service confirms it", async () => {
  const user = userEvent.setup();
  const read = vi.fn().mockResolvedValueOnce({ ready: false, blocking_reason: "review_missing" })
    .mockResolvedValueOnce({ ready: true });
  mount(read);
  expect(await screen.findByText(/The isolation check is awaiting review/)).toBeInTheDocument();
  expect(screen.getByRole("region", { name: "Chrome isolation" })).toBeVisible();
  expect(screen.queryByText(/Isolation checks passed/)).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Refresh status" }));
  expect(await screen.findByText(/Isolation checks passed/)).toBeInTheDocument();
  expect(read).toHaveBeenCalledTimes(2);
  expect(read).toHaveBeenLastCalledWith("chrome", expect.any(AbortSignal));
});

it("offers a read-only retry when service diagnostics fail", async () => {
  const user = userEvent.setup();
  const read = vi.fn().mockRejectedValueOnce(new Error("service offline"))
    .mockResolvedValueOnce({ ready: false, blocking_reason: "evidence_expired" });
  mount(read);
  await screen.findByText("service offline");
  await user.click(screen.getByRole("button", { name: "Refresh status" }));
  await waitFor(() => expect(read).toHaveBeenCalledTimes(2));
  expect(await screen.findByText(/The isolation check has expired/)).toBeVisible();
  expect(screen.queryByText("service offline")).toBeNull();
});

it.each([
  ["review_not_accepted", "The isolation check was not approved."],
  ["evidence_missing", "No isolation check is on record."],
  ["evidence_not_passed", "Isolation checks failed."],
])("identifies %s without displaying a backend status key", async (reason, message) => {
  mount(vi.fn().mockResolvedValue({ ready: false, blocking_reason: reason }));
  expect(await screen.findByText(message)).toBeVisible();
  expect(screen.queryByText(reason)).toBeNull();
});
