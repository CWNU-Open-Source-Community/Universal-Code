package modelregistry

import (
	"net/url"
	"strings"
)

// The hosted-search adapter supports the official DeepSeek Responses
// transport. The adapter checks the mapped model and actual tool output.
// Other transports remain unavailable until their own adapters support it.
func ProviderNativeWebSearchKnownUnsupported(definition ProviderDefinition) bool {
	endpoint, err := url.Parse(strings.TrimSpace(definition.EndpointURL))
	if err != nil {
		return false
	}
	return definition.Transport != ProviderTransportOpenAIResponses &&
		strings.EqualFold(strings.TrimSuffix(endpoint.Hostname(), "."), "api.deepseek.com")
}
