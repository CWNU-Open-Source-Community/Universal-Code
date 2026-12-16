import { describe, expect, it } from "vitest";
import { parseThreadApprovalPreference } from "./client/responses/sessions";

const independent = {
  current_run_mode: "full", current_run_id: "run-1", current_run_synchronized: false, replayed: false,
  execution_permission: {
    thread_id: "thread-1", protocol_version: "thread_execution_permission.v2", mode: "ask", approval_mode: "ask",
    policy_version: "execution_permission_policy.v2", revision: 4, full_activation: "inactive",
    process_enabled: false, execution_authorized: false, capability_grant: false, runtime_gate_available: true, runtime: {},
  },
};

describe("Run activation on the Thread permission endpoint", () => {
  it("keeps the independently confirmed Run out of the Thread projection", () => {
    const view = parseThreadApprovalPreference({ ...independent, current_run_full_activation: "active" }, "thread-1");
    expect(view.current_run_full_activation).toBe("active");
    expect(view.execution_permission.full_activation).toBe("inactive");
    expect(parseThreadApprovalPreference(independent, "thread-1").current_run_full_activation).toBeUndefined();
  });

  it.each([
    { current_run_full_activation: "unexpected" }, { current_run_mode: "ask" },
    ...[undefined, null, 1, {}, "", "  ", "run-1 ", "run\u0000bad", "x".repeat(257)].map((current_run_id) => ({ current_run_id })),
  ])(
    "rejects inconsistent activation %o", (overrides) => {
      expect(() => parseThreadApprovalPreference({ ...independent,
        current_run_full_activation: "active", ...overrides }, "thread-1")).toThrow();
    });
});
