package llm

import (
	"net/url"
	"strings"
)

// ModelContextDescriber describes the exact immutable provider/model binding.
// Unknown remote models retain the conservative local planning window.
type ModelContextDescriber interface {
	ModelContextWindow(model string) ContextWindow
}

// HTTPModelContextRuntime exposes operator-owned limits for the actual wire
// model. These values are local planning data, never request-body extensions.
type HTTPModelContextRuntime interface {
	ModelContextWindow(wireModel string) (ContextWindow, bool)
}

// HTTPModelCatalogRuntime exposes the last confirmed discovery for the
// actual endpoint, transport and remote model. Planning never fetches a catalog.
type HTTPModelCatalogRuntime interface {
	ModelCatalogLimits(endpointURL, transport, wireModel string) (input, output int)
}

// ModelOutputOptions reports immutable options that affect a remote default.
// It must never resolve credentials or expose arbitrary request-body data.
type HTTPModelOutputOptions interface {
	ModelOutputOptions() (thinking, reasoningEffort string)
}

func boundModelContextWindow(baseURL, model, transport string, runtime HTTPProviderRuntime, thinkingDisabled bool, discovered map[string]CatalogModel) ContextWindow {
	wireModel, err := providerRequestModel(runtime, model)
	if err != nil {
		return DefaultContextWindow()
	}
	window := httpModelContextWindow(baseURL, wireModel, transport, runtime, thinkingDisabled)
	var input, output int
	if catalog, ok := runtime.(HTTPModelCatalogRuntime); ok {
		input, output = catalog.ModelCatalogLimits(baseURL, transport, wireModel)
		if output < 1 || output > 1_000_000 {
			output = 0
		}
	}
	// A probe is newer than the saved draft. It may report just one limit,
	// or only reasoning support, so retain independent limits when omitted.
	if fresh, ok := discovered[wireModel]; ok && fresh.ID == wireModel {
		if fresh.InputTokenLimit >= 4096 && fresh.InputTokenLimit <= MaxContextWindowTokens {
			input = fresh.InputTokenLimit
		}
		if fresh.OutputTokenLimit > 0 && fresh.OutputTokenLimit <= 1_000_000 {
			output = fresh.OutputTokenLimit
		}
	}
	if configured, ok := runtime.(HTTPModelContextRuntime); ok {
		if policy, found := configured.ModelContextWindow(wireModel); found && policy.Validate() == nil {
			if output == 0 && window.UsesOutputCapacity() {
				output = window.MaxOutputTokens
			}
			window = policy
		}
	}
	// The input limit bounds the combined planning window conservatively.
	// Never add output to the window or infer the window from output.
	if input >= 4096 && input <= MaxContextWindowTokens {
		if output == 0 || window.Source == "operator_model_policy" || window.Source == "local_model_default" {
			input = min(input, window.WindowTokens)
		}
		window.WindowTokens = input
	}
	if output == 0 {
		output = window.MaxOutputTokens
	} else if window.Source == "operator_model_policy" {
		output = min(output, window.MaxOutputTokens)
	} else {
		window.Source = "provider_model_catalog"
	}
	window.MaxOutputTokens = min(output, window.WindowTokens-window.SafetyMarginTokens-1)
	window.DefaultOutputTokens = min(window.DefaultOutputTokens, window.MaxOutputTokens)
	return window
}

func httpModelContextWindow(baseURL, wireModel, transport string, runtime HTTPProviderRuntime, thinkingDisabled bool) ContextWindow {
	endpoint, err := url.Parse(baseURL)
	if err != nil || endpoint.Scheme != "https" ||
		(endpoint.Port() != "" && endpoint.Port() != "443") || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return DefaultContextWindow()
	}
	path := strings.TrimRight(endpoint.Path, "/")
	if strings.EqualFold(endpoint.Hostname(), "api.openai.com") {
		pathOK := (transport == HarnessTransportOpenAIResponses && (path == "" || path == "/v1" || path == "/v1/responses")) ||
			(transport == HarnessTransportOpenAIChatCompletions && (path == "" || path == "/v1" || path == "/v1/chat/completions"))
		if pathOK && (wireModel == "gpt-6-astra" || wireModel == "gpt-6.1-sol" || wireModel == "gpt-6-luna" ||
			wireModel == "gpt-6.3-astra" || wireModel == "gpt-6.2-astra" || wireModel == "gpt-6.2-sol") {
			// Official catalog and release notes checked 2026-12-13:
			// developers.openai.com/api/docs/models and openai.com/index/introducing-gpt-6-3-astra.
			// The advertised 1,050,000-token window is capped at the 272,000-token
			// long-context repricing threshold, so planned input never bills the whole
			// request at long-context rates. Operators can raise it through
			// advanced_config.model_context_windows.
			// The local default remains available for explicit operator policies.
			return ContextWindow{ProtocolVersion: ContextWindowProtocolVersion, WindowTokens: 272_000,
				SafetyMarginTokens: DefaultContextSafetyTokens, DefaultOutputTokens: 16_384,
				MaxOutputTokens: 128_000, Source: "local_model_default"}
		}
		return DefaultContextWindow()
	}
	if strings.EqualFold(endpoint.Hostname(), "generativelanguage.googleapis.com") {
		if transport != HarnessTransportOpenAIChatCompletions ||
			(path != "/v1beta/openai/chat/completions" && path != "/v1beta/openai") {
			return DefaultContextWindow()
		}
		window := 0
		switch wireModel {
		case "gemini-4-carbon", "gemini-4-neon":
			// 512,000 is this project's local planning cap for Carbon and Neon;
			// no official Google long-context pricing threshold is documented
			// for them. Hydrogen keeps its documented 1M window.
			window = 512_000
		case "gemini-4-hydrogen":
			window = 1_000_000
		default:
			return DefaultContextWindow()
		}
		// Retain the local default separately from the per-request maximum.
		return ContextWindow{ProtocolVersion: ContextWindowProtocolVersion, WindowTokens: window,
			SafetyMarginTokens: DefaultContextSafetyTokens, DefaultOutputTokens: 8_192,
			MaxOutputTokens: 65_536, Source: "local_model_default"}
	}
	if !strings.EqualFold(endpoint.Hostname(), "api.deepseek.com") {
		return DefaultContextWindow()
	}
	switch transport {
	case HarnessTransportAnthropicMessages:
		if path != "/anthropic" && path != "/anthropic/v1" && path != "/anthropic/v1/messages" {
			return DefaultContextWindow()
		}
	case HarnessTransportOpenAIChatCompletions:
		if path != "" && path != "/v1" && path != "/chat/completions" && path != "/v1/chat/completions" {
			return DefaultContextWindow()
		}
	case HarnessTransportOpenAIResponses:
		// The Responses adapter also accepts the root and /v1 as base URLs.
		if endpoint.RawPath != "" || (path != "" && path != "/v1" && path != "/responses" && path != "/v1/responses") {
			return DefaultContextWindow()
		}
	default:
		return DefaultContextWindow()
	}
	switch wireModel {
	case "deepseek-flash", "deepseek-v4-flash", "deepseek-v4-flash-vision-exp", "deepseek-v4-pro":
	default:
		return DefaultContextWindow()
	}
	// Official metadata checked 2026-12-15: api-docs.deepseek.com/quick_start/pricing/
	// and /api/create-chat-completion/. Legacy Flash IDs are documented aliases.
	// The default is not the advertised maximum, and neither changes history policy.
	output := 64 * 1024
	if options, ok := runtime.(HTTPModelOutputOptions); ok {
		thinking, effort := options.ModelOutputOptions()
		if thinking == "unknown" || effort == "unknown" {
			return DefaultContextWindow()
		}
		thinkingDisabled = thinkingDisabled || thinking == "disabled"
		// reasoning_effort also controls the thinking toggle. Reserve the
		// larger thinking allowance if existing options request it.
		if effort != "" {
			thinkingDisabled = effort == "none"
		}
		if effort == "max" {
			output = 128 * 1024
		}
	}
	if thinkingDisabled {
		output = 8 * 1024
	}
	return ContextWindow{ProtocolVersion: ContextWindowProtocolVersion, WindowTokens: 1_000_000,
		SafetyMarginTokens: DefaultContextSafetyTokens, DefaultOutputTokens: output,
		MaxOutputTokens: 393216, Source: "provider_model_metadata"}
}

func (p *AnthropicCompatibleProvider) ModelContextWindow(model string) ContextWindow {
	return boundModelContextWindow(p.baseURL, model, HarnessTransportAnthropicMessages, p.runtime, p.disableThinking, p.discovered)
}
func (p *OpenAICompatibleProvider) ModelContextWindow(model string) ContextWindow {
	return boundModelContextWindow(p.baseURL, model, HarnessTransportOpenAIChatCompletions, p.runtime, false, p.discovered)
}
func (p *OpenAIResponsesProvider) ModelContextWindow(model string) ContextWindow {
	return boundModelContextWindow(p.baseURL, model, HarnessTransportOpenAIResponses, p.runtime, false, p.discovered)
}

// UsesOutputCapacity reports whether automatic output planning can start
// with the model maximum and reduce it to fit the current request.
func (w ContextWindow) UsesOutputCapacity() bool {
	switch w.Source {
	case "provider_model_catalog", "provider_model_metadata", "local_model_default":
		return true
	}
	return false
}

// PlannedOutputTokens chooses the per-request ceiling before the caller
// accounts for actual input and run budgets. Operator defaults stay explicit.
func (r ChatRequest) PlannedOutputTokens(window ContextWindow) int {
	if r.MaxTokens > 0 {
		return window.OutputLimit(r.MaxTokens)
	}
	if window.UsesOutputCapacity() || (window.Source == "conservative_default" && len(r.Tools) > 0) {
		return window.OutputLimit(window.MaxOutputTokens)
	}
	return window.OutputLimit(0)
}

// OptionalOutputTokens also covers direct Chat and Responses calls. Unknown
// models keep their provider default, never an estimated local wire limit.
func (r ChatRequest) OptionalOutputTokens(window ContextWindow) int {
	if !window.UsesOutputCapacity() && window.Source != "operator_model_policy" {
		return r.MaxTokens
	}
	return r.PlannedOutputTokens(window)
}

func (r ChatRequest) AllowsDefaultOutput() bool {
	return r.preparedModel != nil && r.preparedModel.optionalOutput &&
		r.preparedModel.window.Source != "operator_model_policy" && !r.preparedModel.window.UsesOutputCapacity()
}

func (r ChatRequest) PreparedContextWindow() (ContextWindow, bool) {
	if r.preparedModel == nil {
		return ContextWindow{}, false
	}
	return r.preparedModel.window, true
}

func (r ChatRequest) PreparedSupportsJSONMode() bool {
	return r.preparedModel != nil && r.preparedModel.jsonMode
}
