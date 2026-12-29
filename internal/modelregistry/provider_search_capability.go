package modelregistry

import (
	"net/url"
	"strings"
)

// A DeepSeek-hosted search declaration is usable on Responses or the official
// Anthropic-compatible Messages route. Capability still depends on the mapped
// model, credentials, and an observed hosted tool result, not on the host alone.
func ProviderNativeWebSearchKnownUnsupported(definition ProviderDefinition) bool {
	endpoint, err := url.Parse(strings.TrimSpace(definition.EndpointURL))
	if err != nil {
		return false
	}
	if !strings.EqualFold(strings.TrimSuffix(endpoint.Hostname(), "."), "api.deepseek.com") || definition.Transport == ProviderTransportOpenAIResponses {
		return false
	}
	if definition.Transport != ProviderTransportAnthropicMessages || !strings.EqualFold(endpoint.Scheme, "https") ||
		(endpoint.Port() != "" && endpoint.Port() != "443") || endpoint.User != nil ||
		endpoint.RawQuery != "" || endpoint.ForceQuery || endpoint.Fragment != "" {
		return true
	}
	// The adapter accepts an Anthropic base, a versioned base, or the full API URL.
	switch strings.TrimRight(endpoint.EscapedPath(), "/") {
	case "/anthropic", "/anthropic/v1", "/anthropic/v1/messages":
		return false
	}
	return true
}
