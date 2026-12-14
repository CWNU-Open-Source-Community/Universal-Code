import { isValidElement } from "react";
import { describe, expect, it } from "vitest";
import { v2ModelProviderPresets } from "./model-provider-presets";

describe("v2 model provider presets", () => {
  it("keeps the supported API providers in product order", () => {
    expect(v2ModelProviderPresets).toHaveLength(10);
    expect(v2ModelProviderPresets.map((preset) => preset.providerName)).toEqual([
      "Claude",
      "OpenAI",
      "DeepSeek",
      "Gemini",
      "Grok",
      "MiniMax",
      "MiMo",
      "Kimi",
      "Kimi for Coding",
      "OpenCode Go",
    ]);
    expect(v2ModelProviderPresets.every((preset) => isValidElement(preset.icon))).toBe(true);
  });

  it("uses exact official endpoints and supported transports", () => {
    const byID = new Map(v2ModelProviderPresets.map((preset) => [preset.id, preset]));
    expect(byID.get("official-anthropic")?.draft).toMatchObject({
      endpointURL: "https://api.anthropic.com/v1/messages",
      transport: "anthropic_messages",
      defaultModel: "claude-opus-5-5",
      models: ["claude-fable-5-2", "claude-fable-5-1", "claude-opus-5-5"],
      searchMode: "provider_native",
      nativeSearchDeclared: true,
    });
    expect(byID.get("official-anthropic")?.modelName).toBe("claude-opus-5-5");
    expect(byID.get("official-openai")?.draft).toMatchObject({
      endpointURL: "https://api.openai.com/v1/responses",
      transport: "openai_responses",
      defaultModel: "gpt-6.3-astra",
      models: ["gpt-6.3-astra", "gpt-6.2-astra", "gpt-6.2-sol"],
      searchMode: "provider_native",
      nativeSearchDeclared: true,
    });
    expect(byID.get("official-deepseek")?.draft).toMatchObject({
      endpointURL: "https://api.deepseek.com/responses",
      transport: "openai_responses",
      defaultModel: "deepseek-flash",
      models: ["deepseek-v4-pro", "deepseek-flash"],
      searchMode: "provider_native",
      nativeSearchDeclared: true,
      advancedConfig: { request_body: { reasoning: { effort: "none" } } },
    });
    expect(byID.get("official-deepseek")?.modelName).toBe("deepseek-flash");
    expect(byID.get("official-google-gemini")?.draft).toMatchObject({
      endpointURL: "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions",
      transport: "openai_chat_completions",
      defaultModel: "gemini-4-neon",
      models: ["gemini-4-carbon", "gemini-4-neon", "gemini-4-hydrogen"],
      searchMode: "web",
    });
    expect(byID.get("official-google-gemini")?.modelName).toBe("gemini-4-neon");
    expect(byID.get("official-xai")?.draft).toMatchObject({
      endpointURL: "https://api.x.ai/v1/responses",
      transport: "openai_responses",
      defaultModel: "grok-4.7",
      models: ["grok-4.7", "grok-4.6"],
      searchMode: "provider_native",
      nativeSearchDeclared: true,
    });
    expect(byID.get("official-minimax")?.draft).toMatchObject({
      endpointURL: "https://api.minimax.io/v1/responses",
      transport: "openai_responses",
      defaultModel: "MiniMax-M4",
      models: ["MiniMax-M4", "MiniMax-M3", "MiniMax-M3.1-Flash"],
    });
    expect(byID.get("official-mimo")?.draft).toMatchObject({
      endpointURL: "https://api.xiaomimimo.com/v1/responses",
      defaultModel: "mimo-v2.6-pro",
      models: ["mimo-v2.6-pro", "mimo-v2.6-flash"],
    });
    expect(byID.get("opencode-go")?.draft).toMatchObject({
      endpointURL: "https://opencode.ai/inference/go/openai/v1/responses",
      transport: "openai_responses",
      defaultModel: "gpt-6-luna",
      models: ["gpt-6-luna", "gpt-5.6-luna", "grok-4.7"],
      advancedConfig: { request_headers: { "User-Agent": "Universal-Code" } },
    });
  });

  it("keeps Kimi platform and Kimi for Coding as separate credentials and routes", () => {
    const kimi = v2ModelProviderPresets.find((preset) => preset.id === "official-kimi");
    const coding = v2ModelProviderPresets.find((preset) => preset.id === "official-kimi-coding");

    expect(kimi).toMatchObject({ modelName: "kimi-k3.1-pro" });
    expect(kimi?.draft).toMatchObject({
      endpointURL: "https://api.moonshot.ai/v1/chat/completions",
      transport: "openai_chat_completions",
      defaultModel: "kimi-k3.1-pro",
      models: ["kimi-k3.1-pro", "kimi-k3", "kimi-k3.1-pro-highspeed"],
      searchMode: "web",
    });
    expect(coding).toMatchObject({ modelName: "k3.1-pro" });
    expect(coding?.draft).toMatchObject({
      endpointURL: "https://api.kimi.com/coding/v1/responses",
      transport: "openai_responses",
      defaultModel: "k3.1-pro",
      models: ["k3.1-pro", "k3.1-pro-highspeed", "kimi-for-coding", "kimi-for-coding-highspeed"],
      searchMode: "web",
      advancedConfig: { request_headers: { "User-Agent": "Universal-Code" } },
    });
    expect(kimi?.draft?.id).not.toBe(coding?.draft?.id);
  });

  it("offers an editable draft for every listed provider", () => {
    expect(v2ModelProviderPresets.every((preset) => preset.draft !== undefined)).toBe(true);
  });
});
