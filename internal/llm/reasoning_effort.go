package llm

import (
	"errors"
	"maps"
	"net/url"
	"slices"
	"strings"
)

// ReasoningEfforts describes the actual binding without resolving credentials.
// A provider name or a model name alone does not establish wire compatibility.
func (r *Router) ReasoningEfforts(ref ModelRef) []string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	p, ok := r.providers[ref.Provider].(interface{ reasoningBinding() reasoningBinding })
	r.mu.RUnlock()
	if !ok {
		return nil
	}
	return p.reasoningBinding().levels(ref.Model)
}

// Both discovery and inference must use the actual adapter's base URL and
// transport. A saved catalog can be stale or attached to a different adapter.
type reasoningBinding struct {
	runtime                      HTTPProviderRuntime
	discovered                   map[string]CatalogModel
	baseURL, transport, endpoint string
}

func (p *AnthropicCompatibleProvider) reasoningBinding() reasoningBinding {
	return reasoningBinding{runtime: p.runtime, discovered: p.discovered, baseURL: p.baseURL,
		transport: HarnessTransportAnthropicMessages, endpoint: p.endpoint("/v1/messages")}
}

func (p *OpenAICompatibleProvider) reasoningBinding() reasoningBinding {
	return reasoningBinding{runtime: p.runtime, discovered: p.discovered, baseURL: p.baseURL,
		transport: HarnessTransportOpenAIChatCompletions, endpoint: p.endpoint("/v1/chat/completions")}
}

func (p *OpenAIResponsesProvider) reasoningBinding() reasoningBinding {
	return reasoningBinding{runtime: p.runtime, discovered: p.discovered, baseURL: p.baseURL,
		transport: HarnessTransportOpenAIResponses, endpoint: p.responsesEndpoint()}
}

func (b reasoningBinding) levels(model string) []string {
	wireModel, err := providerRequestModel(b.runtime, model)
	if err != nil {
		return nil
	}
	return b.policy(wireModel).levels
}

type reasoningPolicy struct {
	host, path string
	levels     []string
}

// Discovered capabilities are tied to this provider generation and wire model.
// A non-nil empty set is an explicit rejection and must suppress older defaults.
func (b reasoningBinding) policy(wireModel string) reasoningPolicy {
	if levels := b.discovered[wireModel].ReasoningEfforts; levels != nil {
		return declaredReasoningPolicy(b.endpoint, wireModel, levels)
	}
	source, ok := b.runtime.(interface {
		ModelReasoningEfforts(endpointURL, transport, wireModel string) ([]string, bool)
	})
	if ok {
		if levels, present := source.ModelReasoningEfforts(b.baseURL, b.transport, wireModel); present {
			return declaredReasoningPolicy(b.endpoint, wireModel, levels)
		}
	}
	return reasoningPolicyFor(b.endpoint, wireModel)
}

func declaredReasoningPolicy(endpoint, wireModel string, levels []string) reasoningPolicy {
	u, err := url.Parse(endpoint)
	if err != nil || len(levels) == 0 || u.User != nil || u.RawPath != "" ||
		strings.ContainsAny(endpoint, "?#") {
		return reasoningPolicy{}
	}
	p := reasoningPolicy{host: strings.ToLower(u.Hostname())}
	for _, level := range levels {
		if !ValidCatalogReasoningEffort(level) || slices.Contains(p.levels, level) {
			return reasoningPolicy{}
		}
		p.levels = append(p.levels, level)
	}
	switch {
	case strings.HasSuffix(u.Path, "/responses"):
		p.path = "/responses"
	case strings.HasSuffix(u.Path, "/chat/completions"):
		p.path = "/v1/chat/completions"
	case strings.HasSuffix(u.Path, "/v1/messages"):
		p.path = "/v1/messages"
	default:
		return reasoningPolicy{}
	}
	if p.host == "api.deepseek.com" {
		// Only these transports can preserve the required private tool history.
		if u.Scheme != "https" || (u.Port() != "" && u.Port() != "443") ||
			(u.Path != "/anthropic/v1/messages" && u.Path != "/v1/responses" && u.Path != "/responses") {
			return reasoningPolicy{}
		}
		p.path = u.Path
		// Messages disables thinking separately. Responses sends "none"
		// through the same effort parameter and must respect its exact enum.
		if p.path == "/anthropic/v1/messages" && !slices.Contains(p.levels, "none") {
			p.levels = append([]string{"none"}, p.levels...)
		}
	}
	return p.forToolCalling(wireModel)
}

func (p reasoningPolicy) forToolCalling(wireModel string) reasoningPolicy {
	if len(p.levels) == 0 {
		return reasoningPolicy{}
	}
	// The route picker is used by a tool-calling agent. Some models only
	// support tools over Responses, or with reasoning disabled over Chat.
	if p.host == "api.openai.com" && p.path == "/v1/chat/completions" {
		switch wireModel {
		case "gpt-6.1-terra", "gpt-6.1-sol":
			return reasoningPolicy{}
		case "gpt-6-luna":
			if !slices.Contains(p.levels, "none") {
				return reasoningPolicy{}
			}
			p.levels = []string{"none"}
		}
	}
	return p
}

// Match the final request URL and wire model, including documented model_mapping
// aliases. Unknown endpoints and custom model IDs keep their own settings.
func reasoningPolicyFor(endpoint, wireModel string) reasoningPolicy {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawPath != "" ||
		(u.Port() != "" && u.Port() != "443") || strings.ContainsAny(endpoint, "?#") {
		return reasoningPolicy{}
	}
	p := reasoningPolicy{host: strings.ToLower(u.Hostname()), path: u.Path}
	switch p.host {
	case "api.deepseek.com":
		// https://api-docs.deepseek.com/guides/thinking_mode/
		// Chat Completions requires reasoning_content even for prior, tool-free
		// assistant turns. That history is unavailable on this adapter.
		switch p.path {
		case "/anthropic/v1/messages", "/v1/responses", "/responses":
			switch wireModel {
			case "deepseek-flash", "deepseek-v4-flash", "deepseek-v4-flash-vision-exp", "deepseek-v4-pro":
				p.levels = []string{"none", "low", "high", "max"}
			}
		}
	case "api.openai.com":
		// https://developers.openai.com/api/docs/guides/reasoning
		if p.path != "/v1/chat/completions" && p.path != "/v1/responses" {
			return reasoningPolicy{}
		}
		switch wireModel {
		case "gpt-6.3-astra", "gpt-6.2-astra", "gpt-6.2-sol", "gpt-6-astra", "gpt-6.1-sol":
			p.levels = []string{"low", "medium", "high", "xhigh", "max"}
		case "gpt-6-luna", "gpt-6.1-terra":
			p.levels = []string{"none", "low", "medium", "high", "xhigh", "max"}
		case "gpt-5.5", "gpt-5.4", "gpt-5.4-mini", "gpt-5.4-nano", "gpt-5.2":
			p.levels = []string{"none", "low", "medium", "high", "xhigh"}
		case "gpt-5", "gpt-5-mini", "gpt-5-nano":
			p.levels = []string{"minimal", "low", "medium", "high"}
		}
	case "api.anthropic.com":
		// https://platform.claude.com/docs/en/build-with-claude/effort
		if p.path != "/v1/messages" {
			return reasoningPolicy{}
		}
		switch wireModel {
		case "claude-fable-5-2", "claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5",
			"claude-opus-5", "claude-sonnet-5", "claude-opus-4-8", "claude-opus-4-7":
			p.levels = []string{"low", "medium", "high", "xhigh", "max"}
		case "claude-opus-4-6", "claude-sonnet-4-6":
			p.levels = []string{"low", "medium", "high", "max"}
		}
	}
	return p.forToolCalling(wireModel)
}

// Apply after runtime customization so a per-Run choice can supersede the
// configured default without changing provider settings or sibling options.
func (p reasoningPolicy) apply(body map[string]any, effort string) error {
	if !slices.Contains(p.levels, effort) {
		return errors.New("unsupported reasoning effort for model endpoint")
	}
	if p.host == "api.openai.com" && effort != "none" {
		for _, key := range []string{"temperature", "top_p", "logprobs", "top_logprobs"} {
			delete(body, key)
		}
	}
	switch p.path {
	case "/v1/responses", "/responses":
		setEffortOption(body, "reasoning", effort)
	case "/v1/chat/completions":
		body["reasoning_effort"] = effort
	case "/anthropic/v1/messages", "/v1/messages":
		if effort == "none" {
			body["thinking"] = map[string]any{"type": "disabled"}
			setEffortOption(body, "output_config", "")
			break
		}
		switch p.host {
		case "api.deepseek.com":
			body["thinking"] = map[string]any{"type": "enabled"}
		case "api.anthropic.com":
			delete(body, "temperature")
			body["thinking"] = map[string]any{"type": "adaptive"}
		}
		setEffortOption(body, "output_config", effort)
	}
	return nil
}

func setEffortOption(body map[string]any, key, effort string) {
	previous, _ := body[key].(map[string]any)
	options := maps.Clone(previous)
	if effort != "" {
		if options == nil {
			options = make(map[string]any)
		}
		options["effort"] = effort
	} else {
		delete(options, "effort")
	}
	if len(options) > 0 {
		body[key] = options
	} else {
		delete(body, key)
	}
}
