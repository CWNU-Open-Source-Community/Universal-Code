import { describe, expect, it } from "vitest";
import {
  inheritedProviderModelPolicy, providerModelGroups, providerModelPolicyError,
  providerPolicyControlsError, withProviderCatalogLimits, withProviderModelPolicy,
} from "./provider-model-policy";

describe("provider model planning policies", () => {
  it("uses one exact wire-model policy for mapped aliases without changing unrelated configuration", () => {
    const config = { model_mapping: { fast: "wire-fast", other: "wire-fast" },
      model_context_windows: { untouched: { window_tokens: 60000, default_output_tokens: 100, max_output_tokens: 200 } },
      model_capabilities: { fast: { vision: "supported" } }, extension: { keep: true } };
    expect(providerModelGroups(["fast", "other", "wire-fast"], config)).toEqual([
      { wireModel: "wire-fast", aliases: ["fast", "other", "wire-fast"] },
    ]);
    const policy = { window_tokens: 100000, default_output_tokens: 8000, max_output_tokens: 32000 };
    const updated = withProviderModelPolicy(config, "wire-fast", policy);
    expect(updated).toEqual({ ...config, model_context_windows: { ...config.model_context_windows, "wire-fast": policy } });
    expect(withProviderModelPolicy(updated, "wire-fast", null)).toEqual(config);
    expect(withProviderModelPolicy({ model_context_windows: { "wire-fast": policy } }, "wire-fast", null)).toEqual({});
  });

  it("does not silently rewrite malformed handwritten mappings or policies", () => {
    expect(providerPolicyControlsError({ model_mapping: { alias: 42 } })).toBeTruthy();
    expect(providerPolicyControlsError({ model_context_windows: [] })).toBeTruthy();
    expect(providerModelPolicyError({ model_context_windows: {} })).toBeTruthy();
    expect(providerModelPolicyError({ model_context_windows: { x: { window_tokens: 10000, default_output_tokens: 100, max_output_tokens: 1000, future: true } } })).toContain("未知字段");
  });

  it("treats prototype-like model IDs as ordinary keys", () => {
    const policy = { window_tokens: 32768, default_output_tokens: 1024, max_output_tokens: 4096 };
    const updated = withProviderModelPolicy({}, "__proto__", policy);
    expect(Object.hasOwn(updated.model_context_windows as object, "__proto__")).toBe(true);
    expect(JSON.parse(JSON.stringify(updated))).toEqual({ model_context_windows: { ["__proto__"]: policy } });
    expect(withProviderModelPolicy(updated, "__proto__", null)).toEqual({});
  });

  it.each([
    [4095, 100, 1000], [2097153, 100, 1000], [32768, 0, 4096], [32768, 4097, 4096],
    [32768, 100, 31744], [2097152, 100, 1000001], [32768, 1.5, 4096],
  ])("rejects invalid planning limits window=%s default=%s max=%s", (window, output, max) => {
    expect(providerModelPolicyError({ model_context_windows: { test: {
      window_tokens: window, default_output_tokens: output, max_output_tokens: max,
    } } })).toBeTruthy();
  });

  it("accepts the exact safety and adapter boundaries", () => {
    expect(providerModelPolicyError({ model_context_windows: { test: {
      window_tokens: 32768, default_output_tokens: 1, max_output_tokens: 31743,
    } } })).toBeUndefined();
    expect(providerModelPolicyError({ model_context_windows: { test: {
      window_tokens: 2097152, default_output_tokens: 1000000, max_output_tokens: 1000000,
    } } })).toBeUndefined();
  });

  it.each(["gpt-6-astra", "gpt-6.1-sol", "gpt-6-luna", "gpt-6.3-astra", "gpt-6.2-astra", "gpt-6.2-sol"])("shows runtime-aligned local defaults only for exact official OpenAI model %s", (model) => {
    const known = inheritedProviderModelPolicy("https://api.openai.com/v1/responses", "openai_responses", model, {});
    expect(known).toEqual({ source: "known", policy: { window_tokens: 272000, default_output_tokens: 16384, max_output_tokens: 128000 } });
    for (const endpoint of ["https://gateway.example/v1/responses", "https://api.openai.com.evil.example/v1/responses",
      "https://api.openai.com:8443/v1/responses", "https://api.openai.com/other", "http://api.openai.com/v1/responses",
      "https://api.openai.com/other/../v1/responses", "https://api.openai.com/responses"]) {
      expect(inheritedProviderModelPolicy(endpoint, "openai_responses", model, {}).source).toBe("fallback");
    }
    expect(inheritedProviderModelPolicy("https://api.openai.com/v1/responses", "openai_responses", `${model}-future`, {}).source).toBe("fallback");
  });

  it.each([
    [{}, 65536], [{ thinking: { type: "disabled" } }, 8192], [{ reasoning_effort: "max" }, 131072],
    [{ thinking: { type: "disabled" }, reasoning_effort: "max" }, 131072], [{ reasoning_effort: "none" }, 8192],
  ])("mirrors DeepSeek option precedence %j", (body, output) => {
    const result = inheritedProviderModelPolicy("https://api.deepseek.com/v1/chat/completions", "openai_chat_completions", "deepseek-v4-flash", { request_body: body });
    expect(result).toEqual({ source: "known", policy: { window_tokens: 1000000, default_output_tokens: output, max_output_tokens: 393216 } });
  });

  it.each([["gemini-4-carbon", 512000], ["gemini-4-neon", 512000], ["gemini-4-hydrogen", 1000000]])(
    "caps the exact official Gemini endpoint for %s", (model, window) => {
      for (const endpoint of ["https://generativelanguage.googleapis.com/v1beta/openai/chat/completions",
        "https://generativelanguage.googleapis.com/v1beta/openai",
        "https://generativelanguage.googleapis.com/v1beta/openai/"]) {
        expect(inheritedProviderModelPolicy(endpoint, "openai_chat_completions", model, {})).toEqual({
          source: "known", policy: { window_tokens: window, default_output_tokens: 8192, max_output_tokens: 65536 },
        });
      }
      for (const endpoint of ["https://gateway.example/v1beta/openai/chat/completions",
        "https://generativelanguage.googleapis.com.example.org/v1beta/openai/chat/completions",
        "https://generativelanguage.googleapis.com:8443/v1beta/openai/chat/completions",
        "http://generativelanguage.googleapis.com/v1beta/openai/chat/completions",
        "https://generativelanguage.googleapis.com/v1beta/models/gemini-4-neon:generateContent"]) {
        expect(inheritedProviderModelPolicy(endpoint, "openai_chat_completions", model, {}).source).toBe("fallback");
      }
      expect(inheritedProviderModelPolicy("https://generativelanguage.googleapis.com/v1beta/openai/chat/completions", "openai_responses", model, {}).source).toBe("fallback");
      expect(inheritedProviderModelPolicy("https://generativelanguage.googleapis.com/v1beta/openai/chat/completions", "openai_chat_completions", `${model}-future`, {}).source).toBe("fallback");
    });

  it("keeps the DeepSeek Responses default separate from the available output", () => {
    const inherited = inheritedProviderModelPolicy("https://api.deepseek.com/responses", "openai_responses", "deepseek-flash", {
      request_body: { reasoning: { effort: "none" } },
    });
    expect(inherited).toEqual({ source: "known", policy: { window_tokens: 1000000, default_output_tokens: 8192, max_output_tokens: 393216 } });
  });

  it("imports only active wire models and never reuses limits across endpoints or transports", () => {
    const base = { model_mapping: { fast: "wire" }, extension: { keep: true } };
    const endpoint = "https://acme.example/v1";
    const protocol = "openai_chat_completions";
    const limit = { id: "wire", input_token_limit: 200000, output_token_limit: 64000 };
    const config = withProviderCatalogLimits(base, endpoint, protocol, ["fast"], [
      { ...limit, display_name: "Remote" }, { id: "fast", output_token_limit: 2 }, { id: "unselected", output_token_limit: 1000 },
    ]);
    expect(config).toEqual({ ...base, model_catalog_limits: { endpoint_url: endpoint, transport: protocol, models: [limit] } });
    expect(inheritedProviderModelPolicy(endpoint, protocol, "wire", config)).toMatchObject({
      source: "catalog", policy: { window_tokens: 200000, max_output_tokens: 64000 },
    });
    expect(inheritedProviderModelPolicy(endpoint, protocol, "fast", config).source).toBe("fallback");
    expect(inheritedProviderModelPolicy(endpoint, "openai_responses", "wire", config).source).toBe("fallback");
    expect(inheritedProviderModelPolicy("https://other.example/v1", protocol, "wire", config).source).toBe("fallback");
    expect(withProviderCatalogLimits(config, endpoint, protocol, [], [])).toEqual(base);
  });

  it("uses a smaller discovered output, preserves local input caps and ignores missing or invalid output", () => {
    const endpoint = "https://api.openai.com/v1";
    const transport = "openai_responses";
    const id = "gpt-6-astra";
    const config = withProviderCatalogLimits({}, endpoint, transport, [id], [{ id, input_token_limit: 1050000, output_token_limit: 256 }]);
    expect(inheritedProviderModelPolicy(endpoint, transport, id, config)).toMatchObject({
      source: "catalog", policy: { window_tokens: 272000, default_output_tokens: 256, max_output_tokens: 256 },
    });
    for (const output_token_limit of [undefined, NaN, -1, 0, 0.5, 1000001]) {
      const refreshed = withProviderCatalogLimits(config, endpoint, transport, [id], [{ id, input_token_limit: 1050000, output_token_limit }]);
      expect(refreshed).toEqual({ model_catalog_limits: { endpoint_url: endpoint, transport, models: [{ id, input_token_limit: 1050000 }] } });
      expect(inheritedProviderModelPolicy(endpoint, transport, id, refreshed)).toMatchObject({
        source: "known", policy: { window_tokens: 272000, default_output_tokens: 16384, max_output_tokens: 128000 },
      });
    }
    const malformed = { model_catalog_limits: { other: true } };
    expect(providerModelPolicyError(malformed)).toContain("model_catalog_limits");
    expect(withProviderCatalogLimits(malformed, endpoint, transport, [id], [{ id, output_token_limit: 8192 }])).toEqual(malformed);
  });

  it("applies smaller context limits even if the catalog omits output capacity", () => {
    const endpoint = "https://api.deepseek.com/anthropic";
    const transport = "anthropic_messages";
    const known = "deepseek-flash";
    const config = withProviderCatalogLimits({}, endpoint, transport, [known, "other"], [
      { id: known, input_token_limit: 16384 }, { id: "other", input_token_limit: 16384 },
    ]);
    expect(providerModelPolicyError(config)).toBeUndefined();
    expect(inheritedProviderModelPolicy(endpoint, transport, known, config)).toMatchObject({
      source: "known", reportedInput: 16384, reportedOutput: 393216,
      policy: { window_tokens: 16384, default_output_tokens: 15359, max_output_tokens: 15359 },
    });
    expect(inheritedProviderModelPolicy(endpoint, transport, "other", config)).toMatchObject({
      source: "fallback", reportedInput: 16384, policy: { window_tokens: 16384, default_output_tokens: 1024, max_output_tokens: 4096 },
    });
  });

  it("stores effort-only declarations independently and rejects invalid handwritten efforts", () => {
    const endpoint = "https://acme.example/v1";
    const transport = "openai_responses";
    const model = { id: "reasoner", reasoning_efforts: ["low", "high"] };
    const config = withProviderCatalogLimits({}, endpoint, transport, [model.id], [model]);
    expect(config).toEqual({ model_catalog_limits: { endpoint_url: endpoint, transport, models: [model] } });
    expect(inheritedProviderModelPolicy(endpoint, transport, model.id, config).source).toBe("fallback");
    expect(providerModelPolicyError(config)).toBeUndefined();
    const rejected = withProviderCatalogLimits(config, endpoint, transport, [model.id], [{ id: model.id, reasoning_unsupported: true }]);
    expect(rejected).toEqual({ model_catalog_limits: { endpoint_url: endpoint, transport, models: [{ id: model.id, reasoning_efforts: [] }] } });
    expect(providerModelPolicyError(rejected)).toBeUndefined();
    expect(withProviderCatalogLimits(rejected, endpoint, transport, [model.id], [{ id: model.id }])).toEqual({});
    for (const reasoning_efforts of [null, "low", ["low", "low"], ["low", "future"], [""]]) {
      const invalid = { model_catalog_limits: { endpoint_url: endpoint, transport, models: [{ ...model, reasoning_efforts }] } };
      expect(providerModelPolicyError(invalid)).toContain("model_catalog_limits");
    }
  });

  it("keeps unrecognized metadata and unsupported DeepSeek transports conservative", () => {
    for (const [endpoint, transport, model, config] of [
      ["https://api.deepseek.com/other/responses", "openai_responses", "deepseek-v4-flash", {}],
      ["https://api.deepseek.com/v1/chat/completions", "openai_chat_completions", "deepseek-v4-flash", { request_body: { reasoning_effort: "future" } }],
      ["https://generativelanguage.googleapis.com/v1beta/openai/chat/completions", "openai_chat_completions", "gemini-4", {}],
    ] as const) {
      expect(inheritedProviderModelPolicy(endpoint, transport, model, config)).toEqual({ source: "fallback", policy: {
        window_tokens: 32768, default_output_tokens: 1024, max_output_tokens: 4096,
      } });
    }
  });
});
