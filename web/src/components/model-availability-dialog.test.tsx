import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { APIClient } from "../api/client";
import { ModelAvailabilitySettings } from "./model-availability-dialog";

function mockHarness(model: string) {
  return {
    protocol_version: "model_harness.v1", model, transport_protocol: "mock",
    tool_strategy: "native", json_strategy: "native",
    qualification_status: "trusted_builtin", tool_calls_qualified: true,
    tool_results_qualified: true, strict_json_qualified: true,
    streaming_qualified: true, root_eligible: true,
    structured_json_eligible: true, qualified_at: "", expires_at: "",
  };
}

function requiredHarness(model: string) {
  return {
    ...mockHarness(model), transport_protocol: "anthropic_messages",
    json_strategy: "prompt", qualification_status: "qualification_required",
    tool_calls_qualified: false, tool_results_qualified: false,
    strict_json_qualified: false, streaming_qualified: false,
    root_eligible: false, structured_json_eligible: false,
  };
}

function openAIHarness(model: string) {
  return {
    ...requiredHarness(model), transport_protocol: "openai_chat_completions",
    json_strategy: "native",
  };
}

describe("ModelAvailabilitySettings", () => {
  it.each([true, false])("keeps focus in diagnostics through a failed load and retry (providers present: %s)", async (hasProviders) => {
    const user = userEvent.setup();
    let fail!: (error: Error) => void;
    const providers = hasProviders ? [{ name: "demo", models: ["one"], status: "available", harnesses: [] }] : [];
    const modelAvailability = vi.fn().mockReturnValueOnce(new Promise((_resolve, reject) => { fail = reject; }))
      .mockResolvedValue({ providers, routes: [] });
    const client = { modelAvailability } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ModelAvailabilitySettings client={client} initialPanel="diagnostics" />
    </QueryClientProvider>);
    expect(screen.getByRole("dialog")).toHaveTextContent("Loading models…");
    expect(screen.queryByText("Add a provider first.")).not.toBeInTheDocument();
    fail(new Error("Offline"));
    expect(await screen.findByRole("alert")).toHaveTextContent("Offline");
    await user.click(screen.getByRole("button", { name: "Retry" }));
    if (hasProviders) expect(await screen.findByRole("searchbox")).toHaveFocus();
    else {
      expect(await screen.findByText("Add a provider first.")).toBeVisible();
      expect(screen.getByRole("button", { name: "Close" })).toHaveFocus();
    }
    await user.keyboard("{Escape}");
    expect(screen.getByRole("button", { name: "Model diagnostics" })).toHaveFocus();
  });

  it("uses the same fallback as a new conversation, then saves and reloads a model containing a slash", async () => {
    const user = userEvent.setup();
    const first = { provider_id: "team", provider_name: "Team", model: "one", selectable: true };
    const second = { ...first, model: "family/version" };
    const blocked = { ...first, model: "unqualified", selectable: false, default_for_routes: ["code"] };
    const availableModelRoutes = vi.fn().mockResolvedValueOnce({ routes: [blocked, first, second] })
      .mockResolvedValue({ routes: [first, { ...second, default_for_routes: ["code"] }] });
    const selectModelRoute = vi.fn().mockResolvedValue({});
    const modelAvailability = vi.fn();
    const client = { hasModelControl: true, availableModelRoutes, selectModelRoute, modelAvailability } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient()}><ModelAvailabilitySettings client={client} /></QueryClientProvider>);
    const selector = await screen.findByRole("combobox", { name: "Default model for new conversations" });
    expect(selector).toHaveValue("team/one");
    expect(screen.queryByRole("option", { name: /unqualified/u })).not.toBeInTheDocument();
    expect(modelAvailability).not.toHaveBeenCalled();
    await user.selectOptions(selector, "team/family/version");
    expect(selectModelRoute).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Save default model for new conversations" }));
    await waitFor(() => expect(selectModelRoute).toHaveBeenCalledWith("code", {
      version: "model_route_control.v1", provider: "team", model: "family/version",
    }));
    await waitFor(() => expect(availableModelRoutes).toHaveBeenCalledTimes(2));
    expect(screen.queryByRole("button", { name: "Save default model for new conversations" })).not.toBeInTheDocument();
    expect(selector).toHaveValue("team/family/version");
  });

  it("renders the named provider read-only without configuration secrets", async () => {
    const user = userEvent.setup();
    const client = { modelAvailability: vi.fn().mockResolvedValue({
      protocol_version: "model_availability.v2", generation: 1,
      providers: [{ name: "team", status: "available", models: ["one"],
        harnesses: [mockHarness("one")], credential_source: "none", network_required: false, configuration_error: false }],
      routes: [{ name: "code", provider: "team", model: "one", available: true, harness_ready: true }],
    }) } as unknown as APIClient;
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { container } = render(<QueryClientProvider client={queryClient}>
      <ModelAvailabilitySettings client={client} />
    </QueryClientProvider>);
    expect(await screen.findByText("team / one")).toBeVisible();
    expect(screen.queryByRole("combobox")).not.toBeInTheDocument();
    expect(container.querySelector("details")).toBeNull();
    await user.click(screen.getByText("Model diagnostics"));
    expect(screen.getByText("one")).toBeVisible();
    expect(container.textContent).not.toContain("api_key");
    expect(container.textContent).not.toContain("base_url");
  });

  it("shows the one usable model without a dead picker or the internal mock in diagnostics", async () => {
    const user = userEvent.setup();
    const real = { provider_id: "official-deepseek", provider_name: "DeepSeek", model: "deepseek-v4-flash", selectable: true };
    const selectModelRoute = vi.fn();
    const client = { hasModelControl: true, selectModelRoute,
      availableModelRoutes: vi.fn().mockResolvedValue({ routes: [real, { ...real, model: "deepseek-v4-pro", selectable: false }] }),
      modelAvailability: vi.fn().mockResolvedValue({
        providers: [
          { name: "chatgpt", display_name: "ChatGPT", credential_source: "chatgpt_oauth", enabled: false,
            status: "not_configured", models: [], harnesses: [] },
          { name: "mock", transport: "mock", status: "available", models: ["mock-code"], harnesses: [] },
          { name: "team", display_name: "Team", status: "available", models: ["mock-code"], harnesses: [] },
        ],
        routes: [{ name: "code", provider: "mock", model: "mock-code", available: true, harness_ready: true }],
      }) } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient()}><ModelAvailabilitySettings client={client} /></QueryClientProvider>);
    expect(await screen.findByText("DeepSeek V4 Flash")).toBeVisible();
    expect(screen.queryByRole("combobox")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Model diagnostics" }));
    expect(await screen.findByRole("button", { name: "Diagnose team/mock-code" })).toBeVisible();
    expect(screen.queryByText("ChatGPT")).not.toBeInTheDocument();
    await user.selectOptions(screen.getByRole("combobox", { name: "Diagnostic scope" }), "all");
    expect(screen.getByText("ChatGPT")).toBeVisible();
    expect(screen.queryByText("No model configured")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Diagnose chatgpt/u })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Diagnose mock/mock-code" })).not.toBeInTheDocument();
    expect(selectModelRoute).not.toHaveBeenCalled();
  });

  it("reports a catalog error with retry instead of offering a stale registry route", async () => {
    const user = userEvent.setup();
    const availableModelRoutes = vi.fn().mockRejectedValueOnce(new Error("Catalog offline"))
      .mockResolvedValue({ routes: [] });
    const client = { hasModelControl: true, availableModelRoutes, modelAvailability: vi.fn() } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ModelAvailabilitySettings client={client} />
    </QueryClientProvider>);
    expect(await screen.findByRole("alert")).toHaveTextContent("Catalog offline");
    await user.click(screen.getByRole("button", { name: "Reload" }));
    expect(await screen.findByText("No available models")).toBeVisible();
    expect(client.modelAvailability).not.toHaveBeenCalled();
  });

  it("shows disabled providers without model calls or billing prompts", async () => {
    const user = userEvent.setup();
    const client = { hasModelControl: true, availableModelRoutes: vi.fn().mockResolvedValue({ routes: [] }),
      modelAvailability: vi.fn().mockResolvedValue({
        providers: [{ name: "team", enabled: false, status: "not_configured", models: ["one"], harnesses: [] }],
        routes: [],
      }) } as unknown as APIClient;
    render(<QueryClientProvider client={new QueryClient()}><ModelAvailabilitySettings client={client} /></QueryClientProvider>);
    const diagnostics = screen.getByRole("button", { name: "Model diagnostics" });
    await waitFor(() => expect(diagnostics).toBeEnabled());
    await user.click(diagnostics);
    expect(screen.getByText("team · Disabled")).toBeVisible();
    expect(screen.queryByRole("button", { name: /team\/one/u })).not.toBeInTheDocument();
    expect(screen.queryByText(/Charges may apply/u)).not.toBeInTheDocument();
  });

  it("keeps diagnostics and route selection behind explicit model control", async () => {
    const user = userEvent.setup();
    const diagnoseProvider = vi.fn().mockResolvedValue({
      protocol_version: "provider_diagnostic.v1", provider: "mock", model: "mock-code",
      status: "reachable", outcome: "success", failure_reason: "none", retryable: false,
      network_request_attempted: false, model_called: true, tool_called: false,
      response_content_returned: false, duration_ms: 2,
    });
    const selectModelRoute = vi.fn().mockResolvedValue({
      name: "code", provider: "mock", model: "mock-fast", available: true,
      harness_ready: true,
    });
    const client = {
      hasModelControl: true, diagnoseProvider, selectModelRoute,
      availableModelRoutes: vi.fn().mockResolvedValue({ routes: ["mock-code", "mock-fast"]
        .map((model) => ({ model, provider_id: "mock", selectable: true })) }),
      modelAvailability: vi.fn().mockResolvedValue({
        protocol_version: "model_availability.v2", generation: 1,
        providers: [{ name: "mock", kind: "local", status: "available",
          models: ["mock-code", "mock-fast"], credential_source: "none",
          network_required: false, configuration_error: false,
          harnesses: [mockHarness("mock-code"), mockHarness("mock-fast")] }],
        routes: [{ name: "code", provider: "mock", model: "mock-code", available: true,
          harness_ready: true }],
      }),
    } as unknown as APIClient;
    const queryClient = new QueryClient({ defaultOptions: {
      queries: { retry: false }, mutations: { retry: false },
    } });
    render(<QueryClientProvider client={queryClient}>
      <ModelAvailabilitySettings client={client} />
    </QueryClientProvider>);
    const diagnostics = screen.getByRole("button", { name: "Model diagnostics" });
    await waitFor(() => expect(diagnostics).toBeEnabled());
    await user.click(diagnostics);
    expect(screen.getByRole("button", { name: "Diagnose mock/mock-code" })).toBeInTheDocument();
    await user.type(screen.getByRole("searchbox"), "fast");
    expect(screen.queryByRole("button", { name: "Diagnose mock/mock-code" })).not.toBeInTheDocument();
    expect(diagnoseProvider).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Diagnose mock/mock-fast" }));
    await waitFor(() => expect(diagnoseProvider).toHaveBeenCalledWith({
      version: "provider_diagnostic.v1", provider: "mock", model: "mock-fast",
      confirm_diagnostic: true,
    }));
    expect(await screen.findByText(/Connected · 2 ms/u)).toBeInTheDocument();
    await user.keyboard("{Escape}");
    await waitFor(() => expect(diagnostics).toHaveFocus());
    await user.selectOptions(screen.getByLabelText("Default model for new conversations"), "mock/mock-fast");
    await user.click(screen.getByRole("button", { name: "Save default model for new conversations" }));
    await waitFor(() => expect(selectModelRoute).toHaveBeenCalledWith("code", {
      version: "model_route_control.v1", provider: "mock", model: "mock-fast",
    }));
  });

  it("keeps Harness qualification separate and explicitly confirmed", async () => {
    const user = userEvent.setup();
    const qualifyModelHarness = vi.fn().mockResolvedValue({
      protocol_version: "model_harness_qualification.v1", provider: "mimo",
      model: "model-secondary", status: "qualified", outcome: "success",
      failure_reason: "none", retryable: false,
      network_request_attempted: true, model_calls: 2, synthetic_tool_calls: 1,
      tool_executed: false, response_content_returned: false, duration_ms: 8,
      harness: { ...mockHarness("model-secondary"), transport_protocol: "anthropic_messages",
        json_strategy: "prompt", qualification_status: "verified",
        qualified_at: "2026-07-25T00:00:00Z", expires_at: "2026-08-01T00:00:00Z" },
    });
    const client = {
      hasModelControl: true, availableModelRoutes: vi.fn().mockResolvedValue({ routes: [] }), qualifyModelHarness,
      modelAvailability: vi.fn().mockResolvedValue({
        protocol_version: "model_availability.v2", generation: 1,
        providers: [{ name: "mimo", kind: "anthropic_compatible", status: "available",
          models: ["model-primary", "model-secondary"], credential_source: "system",
          network_required: true, configuration_error: false,
          harnesses: [mockHarness("model-primary"), requiredHarness("model-secondary")] }],
        routes: [{ name: "code", provider: "mimo", model: "model-secondary", available: true,
          harness_ready: false }],
      }),
    } as unknown as APIClient;
    const queryClient = new QueryClient({ defaultOptions: {
      queries: { retry: false }, mutations: { retry: false },
    } });
    render(<QueryClientProvider client={queryClient}>
      <ModelAvailabilitySettings client={client} />
    </QueryClientProvider>);
    const diagnostics = screen.getByRole("button", { name: "Model diagnostics" });
    await waitFor(() => expect(diagnostics).toBeEnabled());
    await user.click(diagnostics);
    expect(screen.getByRole("button", { name: "Check mimo/model-primary compatibility" }))
      .toBeDisabled();
    await user.click(screen.getByRole("button", { name: "Check mimo/model-secondary compatibility" }));
    await waitFor(() => expect(qualifyModelHarness).toHaveBeenCalledWith({
      version: "model_harness_qualification.v1", provider: "mimo", model: "model-secondary",
      confirm_qualification: true,
    }));
    expect(await screen.findByText(/2 model calls/u)).toBeInTheDocument();
  });

  it.each([
    { reason: "authentication", status: 401, observed: "auth_failed", label: /Authentication failed.*HTTP 401/ },
    { reason: "network", status: 500, observed: "network_failed", label: /Provider returned HTTP 500/ },
    { reason: "network", status: undefined, observed: "network_failed", label: /Network connection failed/ },
    { reason: "rate_limit", status: 429, observed: "rate_limit", label: /Rate limited.*HTTP 429/ },
    { reason: "capacity", status: 503, observed: "capacity", label: /capacity.*HTTP 503/ },
    { reason: "protocol_incompatible", status: 400, observed: "protocol_mismatch",
      label: /This model uses OpenAI Responses.*HTTP 400/ },
  ])("shows the billing warning and one $reason result for HTTP $status", async ({ reason, status, observed, label }) => {
    const user = userEvent.setup();
    const outcome = reason === "network" ? "retryable" : reason === "rate_limit" ? "rate_limited" : "permanent";
    const diagnoseProvider = vi.fn().mockResolvedValue({
      protocol_version: "provider_diagnostic.v1", provider: "openai",
      model: "gpt-4.1-mini", status: "unreachable", outcome, qualification_status: observed,
      failure_reason: reason, upstream_http_status: status, retryable: outcome !== "permanent",
      ...(observed === "protocol_mismatch" ? { suggested_transport: "openai_responses" } : {}),
      network_request_attempted: true, model_called: true, tool_called: false,
      response_content_returned: false, duration_ms: 3,
    });
    const client = {
      hasModelControl: true, availableModelRoutes: vi.fn().mockResolvedValue({ routes: [] }), diagnoseProvider,
      modelAvailability: vi.fn().mockResolvedValue({
        protocol_version: "model_availability.v2", generation: 2,
        providers: [{ name: "openai", kind: "openai_compatible", status: "available",
          models: ["gpt-4.1-mini"], credential_source: "environment",
          network_required: true, configuration_error: false,
          harnesses: [{ ...openAIHarness("gpt-4.1-mini"), latest_qualification_status: "network_failed" }] }],
        routes: [{ name: "code", provider: "openai", model: "gpt-4.1-mini",
          available: true, harness_ready: false }],
      }),
    } as unknown as APIClient;
    const queryClient = new QueryClient({ defaultOptions: {
      queries: { retry: false }, mutations: { retry: false },
    } });
    render(<QueryClientProvider client={queryClient}>
      <ModelAvailabilitySettings client={client} />
    </QueryClientProvider>);
    const diagnostics = screen.getByRole("button", { name: "Model diagnostics" });
    await waitFor(() => expect(diagnostics).toBeEnabled());
    await user.click(diagnostics);
    expect(screen.queryByText(/openai_chat_completions|JSON native|qualification_required/u)).not.toBeInTheDocument();
    expect(screen.getByText(/Charges may apply/u)).toBeVisible();
    expect(screen.getByText(/Last connection check failed/)).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Diagnose openai/gpt-4.1-mini" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(label);
    expect(screen.queryByText(/Last connection check failed/)).not.toBeInTheDocument();
    if (status) expect(screen.queryByText(/Network connection failed/)).not.toBeInTheDocument();
  });

  it("allows a content-free diagnostic for a known unconfigured Provider", async () => {
    const user = userEvent.setup();
    const diagnoseProvider = vi.fn().mockResolvedValue({
      protocol_version: "provider_diagnostic.v1", provider: "openai",
      model: "gpt-4.1-mini", status: "unreachable", outcome: "permanent",
      failure_reason: "not_configured", retryable: false,
      network_request_attempted: false, model_called: false, tool_called: false,
      response_content_returned: false, duration_ms: 0,
    });
    const qualifyModelHarness = vi.fn().mockResolvedValue({
      protocol_version: "model_harness_qualification.v1", provider: "openai",
      model: "gpt-4.1-mini", status: "unreachable", outcome: "permanent",
      failure_reason: "not_configured", retryable: false,
      network_request_attempted: false, model_calls: 0, synthetic_tool_calls: 0,
      tool_executed: false, response_content_returned: false, duration_ms: 0,
      harness: openAIHarness("gpt-4.1-mini"),
    });
    const client = {
      hasModelControl: true, availableModelRoutes: vi.fn().mockResolvedValue({ routes: [] }), diagnoseProvider, qualifyModelHarness,
      modelAvailability: vi.fn().mockResolvedValue({
        protocol_version: "model_availability.v2", generation: 2,
        providers: [{ name: "openai", kind: "openai_compatible",
          status: "not_configured", models: ["gpt-4.1-mini"],
          credential_source: "none", network_required: true,
          configuration_error: false, harnesses: [openAIHarness("gpt-4.1-mini")] }],
        routes: [{ name: "code", provider: "mock", model: "mock-code",
          available: true, harness_ready: true }],
      }),
    } as unknown as APIClient;
    const queryClient = new QueryClient({ defaultOptions: {
      queries: { retry: false }, mutations: { retry: false },
    } });
    render(<QueryClientProvider client={queryClient}>
      <ModelAvailabilitySettings client={client} />
    </QueryClientProvider>);
    const diagnostics = screen.getByRole("button", { name: "Model diagnostics" });
    await waitFor(() => expect(diagnostics).toBeEnabled());
    await user.click(diagnostics);
    expect(await screen.findByText("Add a provider first.")).toBeVisible();
    expect(diagnoseProvider).not.toHaveBeenCalled();
    await user.selectOptions(screen.getByRole("combobox", { name: "Diagnostic scope" }), "all");
    await user.click(screen.getByRole("button", {
      name: "Diagnose openai/gpt-4.1-mini",
    }));
    await waitFor(() => expect(screen.getAllByText(/Not configured/u)).toHaveLength(2));
    expect(diagnoseProvider).toHaveBeenCalledWith({ version: "provider_diagnostic.v1",
      provider: "openai", model: "gpt-4.1-mini", confirm_diagnostic: true });
    await user.click(screen.getByRole("button", {
      name: "Check openai/gpt-4.1-mini compatibility",
    }));
    await waitFor(() => expect(qualifyModelHarness).toHaveBeenCalledWith({
      version: "model_harness_qualification.v1", provider: "openai",
      model: "gpt-4.1-mini", confirm_qualification: true,
    }));
  });
});
