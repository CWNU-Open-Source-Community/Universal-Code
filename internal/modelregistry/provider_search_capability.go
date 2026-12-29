package modelregistry

import (
	"net/url"
	"strings"
)

// A DeepSeek-hosted search declaration is usable on Responses or the official
// Anthropic-compatible Messages route. Capability still depends on the mapped
// model, credentials, and an observed hosted tool result, not on the host alone.
func ProviderNativeWebSearchKnownUnsupported(definition ProviderDefinition) bool {
	raw := strings.TrimSpace(definition.EndpointURL)
	endpoint, err := url.Parse(raw)
	if err != nil || !isDeepSeekAPIHost(endpoint) || definition.Transport == ProviderTransportOpenAIResponses {
		return false
	}
	return !deepSeekMessagesSearchEndpoint(definition.Transport, raw, endpoint)
}

// IsDeepSeekMessagesSearchRoute distinguishes the official server tool from a
// generic Anthropic-compatible gateway without trusting the provider's label.
func IsDeepSeekMessagesSearchRoute(definition ProviderDefinition) bool {
	raw := strings.TrimSpace(definition.EndpointURL)
	endpoint, err := url.Parse(raw)
	return err == nil && isDeepSeekAPIHost(endpoint) && deepSeekMessagesSearchEndpoint(definition.Transport, raw, endpoint)
}

func isDeepSeekAPIHost(endpoint *url.URL) bool {
	return strings.EqualFold(strings.TrimSuffix(endpoint.Hostname(), "."), "api.deepseek.com")
}

func deepSeekMessagesSearchEndpoint(transport string, raw string, endpoint *url.URL) bool {
	if transport != ProviderTransportAnthropicMessages || !strings.EqualFold(endpoint.Scheme, "https") ||
		(endpoint.Port() != "" && endpoint.Port() != "443") || strings.HasSuffix(endpoint.Host, ":") ||
		endpoint.User != nil || strings.ContainsAny(raw, "?#") {
		return false
	}
	// Inspect the operator's escaped path, not a cleaned or decoded path. The
	// settings UI must reject the same spellings before saving the original URL.
	switch strings.TrimRight(endpoint.EscapedPath(), "/") {
	case "/anthropic", "/anthropic/v1", "/anthropic/v1/messages":
		return true
	}
	return false
}
