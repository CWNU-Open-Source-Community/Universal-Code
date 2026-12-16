package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
)

// DetectModel fetches metadata only for an already configured route. A
// separately confirmed compatibility check sends one synthetic validation
// request instead. Neither path includes conversation state or tools.
func (r *Router) DetectModel(ctx context.Context, ref ModelRef, probe bool) (CatalogModel, string, error) {
	r.mu.RLock()
	target, err := boundModelTarget(r.providers[ref.Provider], ref)
	r.mu.RUnlock()
	if err != nil {
		return CatalogModel{}, "", err
	}
	m := CatalogModel{ID: ref.Model}
	source := "catalog"
	if probe {
		source = "probe"
		m.ReasoningEfforts, err = target.probeEfforts(ctx)
	} else {
		var catalog ModelCatalog
		catalog, err = FetchModelCatalog(ctx, target.ModelCatalogRequest)
		var providerErr *ProviderError
		if errors.As(err, &providerErr) && (providerErr.StatusCode == 404 || providerErr.StatusCode == 405 || providerErr.StatusCode == 501) {
			return m, "unknown", nil
		}
		for _, row := range catalog.Models {
			if row.ID == target.wire {
				m.InputTokenLimit, m.OutputTokenLimit = row.InputTokenLimit, row.OutputTokenLimit
				m.ReasoningEfforts = row.ReasoningEfforts
				if !catalog.Truncated {
					m.ExclusiveTransport = row.ExclusiveTransport
				}
				break
			}
		}
	}
	if err != nil {
		return CatalogModel{}, "", err
	}
	switch {
	case m.ReasoningEfforts == nil:
		source = "unknown"
	case len(m.ReasoningEfforts) == 0:
		source = "unsupported"
	case len(declaredReasoningPolicy(target.endpoint, target.wire, m.ReasoningEfforts).levels) == 0:
		// A correct model-level claim may still be unusable for this
		// transport's multi-turn tool history.
		m.ReasoningEfforts = []string{}
		source = "unsupported"
	}
	return m, source, nil
}

func (t modelTarget) probeEfforts(ctx context.Context) ([]string, error) {
	// Invalid by design. A successful response may mean that the gateway
	// silently ignored the option; only an explicit field validation counts.
	const sentinel = "__check_effort__"
	const prompt = "Reply OK."
	field := "reasoning_effort"
	body := map[string]any{"model": t.wire, "stream": true}
	if t.Transport == HarnessTransportOpenAIResponses {
		field = "reasoning.effort"
		body["input"], body["max_output_tokens"] = prompt, 16
		body["reasoning"] = map[string]string{"effort": sentinel}
	} else {
		body["messages"] = []map[string]string{{"role": "user", "content": prompt}}
		if openAIChatUsesCompletionTokens(t.endpoint) {
			body["max_completion_tokens"] = 1
		} else {
			body["max_tokens"] = 1
		}
		if t.anthropic != nil {
			field = "output_config.effort"
			body["output_config"] = map[string]string{"effort": sentinel}
		} else {
			body["reasoning_effort"] = sentinel
		}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	secret, err := providerRequestCredential(ctx, t.Provider, t.APIKey, t.Runtime, t.EndpointURL)
	if err != nil {
		return nil, err
	}
	if t.anthropic != nil {
		err = t.anthropic.addHeaders(req, secret, "text/event-stream")
	} else {
		err = applyOpenAIRequestHeaders(req, true, secret, t.Runtime)
	}
	if err != nil {
		return nil, err
	}
	// The inference client already rejects redirects, including same-host
	// redirects. Never follow a request with an account credential.
	resp, err := t.HTTPClient.Do(req)
	if err != nil {
		return nil, errors.New("effort probe failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil, nil
	}
	if resp.StatusCode != 400 && resp.StatusCode != 422 {
		return nil, errors.New("effort probe was rejected")
	}
	const limit = 16 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit {
		return nil, errors.New("invalid effort probe response")
	}
	return effortValidation(data, field), nil
}

// Only accept known enum values from validation errors about the exact
// requested parameter. Never expose an error body or a reflected credential.
func effortValidation(data []byte, field string) []string {
	var response struct {
		Error struct {
			Param     string   `json:"param"`
			Code      string   `json:"code"`
			Message   string   `json:"message"`
			Supported []string `json:"supported_values"`
			Allowed   []string `json:"allowed_values"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &response) != nil {
		return nil
	}
	e := response.Error
	msg := strings.ToLower(e.Message)
	if e.Param != field && (e.Param != "" || !(strings.HasPrefix(msg, field+":") ||
		strings.Contains(msg, "for '"+field+"'") || strings.Contains(msg, "for \""+field+"\""))) {
		return nil
	}
	if e.Param == field && (e.Code == "unsupported_parameter" || e.Code == "unknown_parameter") {
		return []string{}
	}
	levels := e.Supported
	if len(levels) == 0 {
		levels = e.Allowed
	}
	if len(levels) == 0 {
		for _, marker := range []string{"supported values are:", "supported values:", "allowed values:", "must be one of:"} {
			if _, list, ok := strings.Cut(msg, marker); ok {
				list = strings.Trim(strings.TrimSpace(list), "[]. ")
				for _, token := range strings.Split(strings.ReplaceAll(strings.ReplaceAll(list, ", and ", ", "), ", or ", ", "), ",") {
					levels = append(levels, strings.Trim(strings.TrimSpace(token), "'\"`"))
				}
				break
			}
		}
	}
	for i, level := range levels {
		if !ValidCatalogReasoningEffort(level) || slices.Contains(levels[:i], level) {
			return nil
		}
	}
	if len(levels) == 0 {
		return nil
	}
	return levels
}
