import { APIClient } from "./client";
import type { ProviderModelDiscoveryRequestView } from "./types";

const body: ProviderModelDiscoveryRequestView = { version: "provider_model_discovery.v1",
  provider_id: "model-discovery-draft", endpoint_url: "https://api.openai.com/v1/responses",
  transport: "openai_responses", advanced_config: {}, secret: "ordinary-private-key", confirm_discovery: true };
const catalog = { version: "provider_model_discovery.v1", source: "provider_api",
  models: [{ id: "fresh-model" }], truncated: false };
const reply = (data: unknown) => new Response(JSON.stringify({ version: "api.v1", request_id: "levels", data }));

describe("Provider model discovery control", () => {
  afterEach(() => vi.unstubAllGlobals());
  it("uses the control bearer, forwards cancellation, and fetches an empty draft", async () => {
    const fetchMock = vi.fn(async () => new Response(JSON.stringify({ version: "api.v1", request_id: "catalog", data: catalog }), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    const client = new APIClient("read-token", "/api/v1", "control-token");
    const signal = new AbortController().signal;
    expect(await client.discoverProviderModels(body, signal)).toEqual(catalog);
    const [url, request] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe("/api/v1/models/model-discovery");
    expect(request.signal).toBe(signal);
    expect(request.headers).toMatchObject({ Authorization: "Bearer control-token" });
    expect(JSON.parse(String(request.body))).toEqual(body);
  });
  it("rejects echoed private keys and duplicate model IDs", async () => {
    const client = new APIClient("read-token", "/api/v1", "control-token");
    for (const models of [[{ id: body.secret }], [{ id: "valid", display_name: body.secret }], [{ id: "same" }, { id: "same" }]]) {
      vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ version: "api.v1", request_id: "catalog", data: { ...catalog, models } }), { status: 200 })));
      await expect(client.discoverProviderModels(body)).rejects.toThrow("invalid catalog");
    }
  });
  it("keeps reasoning choices scoped to the returned model, independently of token limits", async () => {
    const models = [
      { id: "custom-fast", reasoning_efforts: ["none", "low", "high"] },
      { id: "custom-deep", output_token_limit: 16384, reasoning_efforts: ["minimal", "medium", "xhigh", "max"] },
      { id: "custom-plain", output_token_limit: 2048 },
      { id: "custom-input", input_token_limit: 4096 },
      { id: "custom-unsupported", reasoning_unsupported: true },
    ];
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({
      version: "api.v1", request_id: "catalog", data: { ...catalog, models },
    }))));
    const client = new APIClient("read-token", "/api/v1", "control-token");
    expect((await client.discoverProviderModels(body)).models).toEqual(models);
  });
  it("only accepts an explicit negative when a draft model has no reasoning choices", async () => {
    const client = new APIClient("read-token", "/api/v1", "control-token");
    for (const invalid of [{ reasoning_unsupported: true, reasoning_efforts: ["low"] },
      { reasoning_unsupported: false }, { reasoning_unsupported: "true" }, { reasoning_unsupported: null }]) {
      vi.stubGlobal("fetch", vi.fn(async () => reply({ ...catalog, models: [{ id: "custom", ...invalid }] })));
      await expect(client.discoverProviderModels(body)).rejects.toThrow("invalid catalog");
    }
  });
  it("rejects empty, duplicate, unknown and unstructured reasoning choices", async () => {
    const client = new APIClient("read-token", "/api/v1", "control-token");
    for (const reasoning_efforts of [[], ["low", "low"], ["high", "other"], ["low", body.secret], [null], "high", null]) {
      vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({
        version: "api.v1", request_id: "catalog", data: { ...catalog, models: [{ id: "custom", reasoning_efforts }] },
      }))));
      await expect(client.discoverProviderModels(body)).rejects.toThrow("invalid catalog");
    }
  });
  it("does not treat provider authentication failure as a successful preset", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ version: "api.v1", request_id: "catalog", error: { code: "FAILED_PRECONDITION", message: "Provider returned HTTP 401" } }), { status: 412 })));
    await expect(new APIClient("read-token", "/api/v1", "control-token").discoverProviderModels(body)).rejects.toThrow();
  });

  const check = { version: "provider_model_discovery.v1" as const, provider_id: "deepseek",
    reasoning_model: "deepseek-flash", confirm_discovery: true as const };
  const result = { ...catalog, reasoning_source: "catalog", models: [
    { id: check.reasoning_model, reasoning_efforts: ["none", "low", "high", "max"] },
  ] };
  it("checks the configured model via the provider catalog and requires explicit confirmation for a probe", async () => {
    const unknown = { ...result, reasoning_source: "unknown", models: [{ id: check.reasoning_model }] };
    const probe = { ...result, reasoning_source: "probe" };
    const unsupported = { ...unknown, reasoning_source: "unsupported" };
    const fetchMock = vi.fn().mockResolvedValueOnce(reply(result)).mockResolvedValueOnce(reply(unknown))
      .mockResolvedValueOnce(reply(probe)).mockResolvedValueOnce(reply(unsupported));
    vi.stubGlobal("fetch", fetchMock);
    const client = new APIClient("read-token", "/api/v1", "control-token");
    const confirmed = { ...check, confirm_effort_probe: true as const };
    await expect(client.discoverProviderModels(check)).resolves.toEqual(result);
    await expect(client.discoverProviderModels(check)).resolves.toEqual(unknown);
    await expect(client.discoverProviderModels(confirmed)).resolves.toEqual(probe);
    await expect(client.discoverProviderModels(confirmed)).resolves.toEqual(unsupported);
    expect(fetchMock.mock.calls.map(([url, init]) => [url, JSON.parse(init.body)]))
      .toEqual([check, check, confirmed, confirmed].map((request) => ["/api/v1/models/model-discovery", request]));
  });

  it("blocks draft fields, credentials and unconfirmed probes on the configured-model path", async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    const client = new APIClient("read-token", "/api/v1", "control-token");
    for (const extra of [{ secret: body.secret }, { advanced_config: {} }, { endpoint_url: body.endpoint_url },
      { reasoning_model: "" }, { confirm_discovery: false }, { confirm_effort_probe: "yes" }, { prompt: "a draft" }]) {
      await expect(client.discoverProviderModels({ ...check, ...extra } as typeof check)).rejects.toThrow();
    }
    await expect(new APIClient("read-token", "/api/v1").discoverProviderModels(check)).rejects.toThrow();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("requires a single matching model, a known source, and matching evidence for detected levels", async () => {
    const client = new APIClient("read-token", "/api/v1", "control-token");
    for (const invalid of [
      { truncated: true }, { reasoning_source: "other" }, { reasoning_source: "probe" },
      { reasoning_source: "unknown" }, { reasoning_source: "unsupported" }, { reasoning_source: undefined },
      { models: [] }, { models: [{ id: check.reasoning_model }] },
      { reasoning_source: "unsupported", models: [{ id: check.reasoning_model, reasoning_unsupported: true }] },
      { models: [{ ...result.models[0], id: "other" }] },
      { models: [...result.models, { id: "other" }] }, { private_content: "unwanted" },
    ]) {
      vi.stubGlobal("fetch", vi.fn(async () => reply({ ...result, ...invalid })));
      await expect(client.discoverProviderModels(check)).rejects.toThrow("invalid catalog");
    }
  });
});
