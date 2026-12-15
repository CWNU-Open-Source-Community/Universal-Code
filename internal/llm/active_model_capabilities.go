package llm

import (
	"errors"
	"maps"
	"slices"
)

// SupportsReasoningDiscovery describes working adapters only. Listing a
// route never resolves a credential or sends an HTTP request.
func (r *Router) SupportsReasoningDiscovery(ref ModelRef) bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, err := boundModelTarget(r.providers[ref.Provider], ref)
	return err == nil
}

// DiscoveryBinding returns a stable key for local aliases of one wire model
// and a fingerprint for its current endpoint, transport and runtime settings.
// Built-ins with a changed endpoint must not inherit older observations.
func (r *Router) DiscoveryBinding(ref ModelRef) (key, binding string) {
	if r == nil {
		return "", ""
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	target, err := boundModelTarget(r.providers[ref.Provider], ref)
	if err != nil {
		return "", ""
	}
	return harnessBindingDigest(ref.Provider, target.wire), providerHarnessBinding(target.Runtime, ref.Provider, target.Transport, target.endpoint, target.wire)
}

// Catalog and probe requests use the same origin, credential resolver, model
// mapping and transport as inference. The caller cannot supply a new URL.
type modelTarget struct {
	ModelCatalogRequest
	endpoint  string
	wire      string
	previous  map[string]CatalogModel
	anthropic *AnthropicCompatibleProvider
}

func boundModelTarget(provider Provider, ref ModelRef) (modelTarget, error) {
	target := modelTarget{ModelCatalogRequest: ModelCatalogRequest{Provider: ref.Provider}}
	switch p := provider.(type) {
	case *AnthropicCompatibleProvider:
		target.EndpointURL, target.APIKey, target.Runtime, target.HTTPClient = p.baseURL, p.apiKey, p.runtime, p.client
		target.Transport, target.endpoint, target.previous = HarnessTransportAnthropicMessages, p.endpoint("/v1/messages"), p.discovered
		target.anthropic = p
	case *OpenAICompatibleProvider:
		target.EndpointURL, target.APIKey, target.Runtime, target.HTTPClient = p.baseURL, p.apiKey, p.runtime, p.client
		target.Transport, target.endpoint, target.previous = HarnessTransportOpenAIChatCompletions, p.endpoint("/v1/chat/completions"), p.discovered
	case *OpenAIResponsesProvider:
		target.EndpointURL, target.APIKey, target.Runtime, target.HTTPClient = p.baseURL, p.apiKey, p.runtime, p.client
		target.Transport, target.endpoint, target.previous = HarnessTransportOpenAIResponses, p.responsesEndpoint(), p.discovered
	default:
		return modelTarget{}, errors.New("model transport does not support effort detection")
	}
	wire, err := providerRequestModel(target.Runtime, ref.Model)
	if err != nil || wire == "" {
		return modelTarget{}, errors.New("model mapping is unavailable")
	}
	target.wire = wire
	return target, nil
}

// ValidDetection reports whether a model has usable, bounded discovery hints.
func (m CatalogModel) ValidDetection() bool {
	if m.ID == "" || m.InputTokenLimit < 0 || m.InputTokenLimit > MaxContextWindowTokens ||
		m.OutputTokenLimit < 0 || m.OutputTokenLimit > 1_000_000 ||
		(m.ReasoningEfforts == nil && m.OutputTokenLimit == 0 && m.InputTokenLimit == 0) {
		return false
	}
	for i, level := range m.ReasoningEfforts {
		if !ValidCatalogReasoningEffort(level) || slices.Contains(m.ReasoningEfforts[:i], level) {
			return false
		}
	}
	return true
}

// SetDetectedModel installs a new immutable adapter snapshot. Keep previously
// captured providers valid for in-flight requests. No qualification is granted.
// The registry serializes this operation with provider and credential changes.
func (r *Router) SetDetectedModel(ref ModelRef, m CatalogModel) bool {
	if r == nil || m.ID != ref.Model || !m.ValidDetection() {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	provider := r.providers[ref.Provider]
	target, err := boundModelTarget(provider, ref)
	if err != nil {
		return false
	}
	entries := maps.Clone(target.previous)
	if entries == nil {
		entries = make(map[string]CatalogModel)
	}
	m.ID, m.DisplayName = target.wire, ""
	m.ReasoningEfforts = slices.Clone(m.ReasoningEfforts)
	entries[target.wire] = m
	switch p := provider.(type) {
	case *AnthropicCompatibleProvider:
		next := *p
		next.discovered = entries
		r.providers[ref.Provider] = &next
	case *OpenAICompatibleProvider:
		next := *p
		next.discovered = entries
		r.providers[ref.Provider] = &next
	case *OpenAIResponsesProvider:
		next := *p
		next.discovered = entries
		r.providers[ref.Provider] = &next
	}
	return true
}
