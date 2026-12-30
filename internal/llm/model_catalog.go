package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/redact"
)

// CatalogModel describes remote catalog data, not qualified model capabilities.
type CatalogModel struct {
	ID                 string
	DisplayName        string
	InputTokenLimit    int
	OutputTokenLimit   int
	ReasoningEfforts   []string // nil: unknown, empty: explicitly unsupported
	ExclusiveTransport string   `json:"-"` // advisory only, never authorizes a route
}

type ModelCatalog struct {
	Models    []CatalogModel
	Truncated bool
}

// ModelCatalogRequest is shared by configured providers and transient drafts.
// Runtime supplies validated headers and resolves credentials for each page.
type ModelCatalogRequest struct {
	Provider, EndpointURL, Transport, APIKey string
	Runtime                                  HTTPProviderRuntime
	HTTPClient                               *http.Client
	MaxModels                                int
}

// FetchModelCatalog owns the catalog wire protocol for both discovery and CLI
// listing. Errors never become configured default models or upstream text.
func FetchModelCatalog(ctx context.Context, o ModelCatalogRequest) (ModelCatalog, error) {
	result := ModelCatalog{Models: []CatalogModel{}}
	if ctx == nil {
		return result, errors.New("model catalog context is required")
	}
	endpoint, google, anthropic, err := modelCatalogEndpoint(o.EndpointURL, o.Transport)
	if err != nil {
		return result, NewProviderError(OutcomePermanent, o.Provider, "model catalog endpoint is invalid", nil)
	}
	client, err := providerHTTPClient(o.HTTPClient)
	if err != nil {
		return result, err
	}
	limit := o.MaxModels
	if limit <= 0 || limit > 4096 {
		limit = 512
	}
	// The discovery budget bounds the whole pagination operation. Keep the
	// caller context separate so our timeout is not exposed as their cancel.
	lookupCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	seenModels, seenCursors := map[string]int{}, map[string]bool{}
	cursor := ""
	for page := 0; page < 8; page++ {
		if lookupCtx.Err() != nil {
			return result, openAITransportError(ctx, o.Provider)
		}
		secret, err := providerRequestCredential(lookupCtx, o.Provider, o.APIKey, o.Runtime, o.EndpointURL)
		if lookupCtx.Err() != nil {
			return result, openAITransportError(ctx, o.Provider)
		}
		if err != nil {
			return result, credentialFailure(ctx, NewProviderError(OutcomePermanent, o.Provider,
				"model catalog credential is unavailable", nil))
		}
		q := url.Values{}
		switch {
		case google:
			q.Set("pageSize", "100")
			if cursor != "" {
				q.Set("pageToken", cursor)
			}
		case anthropic:
			q.Set("limit", "100")
			if cursor != "" {
				q.Set("after_id", cursor)
			}
		case cursor != "":
			q.Set("after", cursor)
		}
		endpoint.RawQuery = q.Encode()
		req, err := http.NewRequestWithContext(lookupCtx, http.MethodGet, endpoint.String(), nil)
		if err != nil {
			return result, NewProviderError(OutcomePermanent, o.Provider, "model catalog request is invalid", nil)
		}
		req.Header.Set("Accept", "application/json")
		if secret != "" {
			switch {
			case google:
				req.Header.Set("x-goog-api-key", secret)
			case anthropic:
				req.Header.Set("x-api-key", secret)
				req.Header.Set("Authorization", "Bearer "+secret)
			default:
				req.Header.Set("Authorization", "Bearer "+secret)
			}
		}
		if anthropic {
			req.Header.Set("anthropic-version", AnthropicVersion)
		}
		if applyProviderRequestHeaders(o.Runtime, secret, req.Header) != nil {
			return result, NewProviderError(OutcomePermanent, o.Provider, "model catalog headers are invalid", nil)
		}
		response, err := client.Do(req)
		if err != nil {
			return result, openAITransportError(ctx, o.Provider)
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
		_ = response.Body.Close()
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			failure := openAIHTTPError(o.Provider, response.StatusCode, response.Header.Get("Retry-After"), nil)
			failure.Message = fmt.Sprintf("model catalog returned HTTP %d", response.StatusCode)
			return result, failure
		}
		if readErr != nil {
			if lookupCtx.Err() != nil {
				return result, openAITransportError(ctx, o.Provider)
			}
			return result, providerHTTPReadError(ctx, o.Provider, "could not read model catalog", readErr)
		}
		if len(body) > 1<<20 {
			return result, openAIProtocolError(o.Provider, "model catalog response exceeds its byte limit")
		}
		models, next, more, err := parseModelCatalogPage(body, google, secret)
		if err != nil {
			return result, openAIProtocolError(o.Provider, "returned an invalid model catalog")
		}
		for _, model := range models {
			if i, seen := seenModels[model.ID]; seen {
				// Preserve existing first-row metadata, but an exclusive endpoint
				// recommendation requires agreement across every row and page.
				if result.Models[i].ExclusiveTransport != model.ExclusiveTransport {
					result.Models[i].ExclusiveTransport = ""
				}
				continue
			}
			if len(result.Models) == limit {
				result.Truncated = true
				return result, nil
			}
			seenModels[model.ID] = len(result.Models)
			result.Models = append(result.Models, model)
		}
		if !more {
			return result, nil
		}
		if !safeCatalogText(next, 2048, secret, true) || next == "" || seenCursors[next] {
			return result, openAIProtocolError(o.Provider, "model catalog pagination is invalid")
		}
		seenCursors[next], cursor = true, next
	}
	result.Truncated = true
	return result, nil
}

func modelCatalogEndpoint(baseURL, transport string) (*url.URL, bool, bool, error) {
	switch transport {
	case HarnessTransportOpenAIChatCompletions, HarnessTransportOpenAIResponses, HarnessTransportAnthropicMessages:
	default:
		return nil, false, false, errors.New("unsupported catalog transport")
	}
	normalized, err := normalizeProviderBaseURL(baseURL, "catalog")
	if err != nil {
		return nil, false, false, err
	}
	u, _ := url.Parse(normalized)
	official := u.Scheme == "https" && (u.Port() == "" || u.Port() == "443")
	host := strings.TrimSuffix(u.Hostname(), ".")
	google := official && strings.EqualFold(host, "generativelanguage.googleapis.com")
	deepseek := official && strings.EqualFold(host, "api.deepseek.com")
	anthropic := transport == HarnessTransportAnthropicMessages && !google && !deepseek
	path := strings.TrimRight(u.Path, "/")
	switch {
	case deepseek:
		u.Path = "/models"
	case google && (path == "/v1beta" || strings.HasPrefix(path, "/v1beta/")):
		u.Path = "/v1beta/models"
	default:
		explicitEndpoint := false
		for _, suffix := range []string{"/chat/completions", "/responses", "/messages"} {
			if strings.HasSuffix(path, suffix) {
				path = strings.TrimSuffix(path, suffix)
				explicitEndpoint = true
				break
			}
		}
		if !explicitEndpoint && !strings.HasSuffix(path, "/v1") {
			path += "/v1"
		}
		u.Path = path + "/models"
	}
	u.RawPath = ""
	return u, google, anthropic, nil
}

func listProviderCatalog(ctx context.Context, o ModelCatalogRequest) ([]ModelInfo, error) {
	o.MaxModels = 4096
	catalog, err := FetchModelCatalog(ctx, o)
	if err != nil {
		return nil, err
	}
	if catalog.Truncated {
		return nil, openAIProtocolError(o.Provider, "model catalog exceeds its listing limit")
	}
	models := make([]ModelInfo, 0, len(catalog.Models))
	for _, model := range catalog.Models {
		display := model.DisplayName
		if display == "" {
			display = model.ID
		}
		models = append(models, ModelInfo{ID: model.ID, DisplayName: display,
			Provider: o.Provider, Capabilities: []string{}})
	}
	return models, nil
}

// Capacity metadata is optional. Ignore malformed or out-of-range fields
// individually so they cannot discard a valid model (or its entire page).
func catalogLimit(maximum int, fields ...json.RawMessage) int {
	for _, raw := range fields {
		if n, err := strconv.Atoi(string(raw)); err == nil && n > 0 && n <= maximum {
			return n
		}
	}
	return 0
}

// ValidCatalogReasoningEffort excludes the empty local selection, which
// means the provider default and is never an advertised effort level.
func ValidCatalogReasoningEffort(value string) bool {
	return value != "" && domain.ValidReasoningEffort(value)
}

type catalogEffortFields struct {
	Effort                    json.RawMessage `json:"effort"`
	SupportedReasoningEfforts json.RawMessage `json:"supported_reasoning_efforts"`
	ReasoningEfforts          json.RawMessage `json:"reasoning_efforts"`
	Capabilities              json.RawMessage `json:"capabilities"`
}

// Only explicit per-level declarations are actionable. A reasoning flag,
// default value or parameter name alone does not identify supported levels.
func (fields catalogEffortFields) supportedEfforts() []string {
	var effort struct {
		Levels    json.RawMessage `json:"supported_levels"`
		Supported *bool           `json:"supported"`
	}
	if len(fields.Effort) > 0 {
		if json.Unmarshal(fields.Effort, &effort) != nil {
			effort.Levels = nil
		} else if effort.Supported != nil && !*effort.Supported {
			return []string{}
		}
	}
	// A negative declaration overrides even a conflicting list of levels.
	var capabilities struct {
		Effort map[string]json.RawMessage `json:"effort"`
	}
	if len(fields.Capabilities) > 0 && json.Unmarshal(fields.Capabilities, &capabilities) == nil {
		if enabled, found := capabilities.Effort["supported"]; found {
			switch string(enabled) {
			case "false":
				return []string{}
			case "true":
			default:
				capabilities.Effort = nil
			}
		}
	}
	var result []string
	for _, raw := range []json.RawMessage{effort.Levels, fields.SupportedReasoningEfforts, fields.ReasoningEfforts} {
		var entries []json.RawMessage
		if len(raw) == 0 || json.Unmarshal(raw, &entries) != nil {
			continue
		}
		for _, item := range entries {
			var level string
			if json.Unmarshal(item, &level) != nil {
				var option struct {
					Effort    string `json:"effort"`
					Supported *bool  `json:"supported"`
				}
				if json.Unmarshal(item, &option) != nil || (option.Supported != nil && !*option.Supported) {
					continue
				}
				level = option.Effort
			}
			if ValidCatalogReasoningEffort(level) && !slices.Contains(result, level) {
				result = append(result, level)
			}
		}
		if len(result) > 0 {
			return result
		}
	}
	// Anthropic exposes capabilities.effort.<level>.supported flags.
	for _, level := range []string{"low", "medium", "high", "xhigh", "max"} {
		var option struct {
			Supported bool `json:"supported"`
		}
		if raw := capabilities.Effort[level]; len(raw) > 0 && json.Unmarshal(raw, &option) == nil && option.Supported {
			result = append(result, level)
		}
	}
	return result
}

// A catalog may list non-generation operations along with model endpoints.
// Unknown, ambiguous or incomplete declarations never select a protocol.
func catalogGenerationTransport(raw json.RawMessage) string {
	var endpoints []string
	if len(raw) == 0 || json.Unmarshal(raw, &endpoints) != nil {
		return ""
	}
	only := ""
	for _, name := range endpoints {
		switch name {
		case "openai-response":
			only = HarnessTransportOpenAIResponses
		case "openai-response-compact", "openai-alpha-search":
			// Neither endpoint serves chat requests.
		default:
			return ""
		}
	}
	return only
}

func parseModelCatalogPage(body []byte, google bool, secret string) ([]CatalogModel, string, bool, error) {
	var page struct {
		Data []struct {
			catalogEffortFields
			ID            string          `json:"id"`
			DisplayName   string          `json:"display_name"`
			Name          string          `json:"name"`
			ContextWindow json.RawMessage `json:"context_window"`
			ContextLength json.RawMessage `json:"context_length"`
			MaxInput      json.RawMessage `json:"max_input_tokens"`
			InputLimit    json.RawMessage `json:"input_token_limit"`
			MaxOutput     json.RawMessage `json:"max_output_tokens"`
			OutputLimit   json.RawMessage `json:"output_token_limit"`
			MaxCompletion json.RawMessage `json:"max_completion_tokens"`
			MaxTokens     json.RawMessage `json:"max_tokens"`
			TopProvider   json.RawMessage `json:"top_provider"`
			EndpointTypes json.RawMessage `json:"supported_endpoint_types"`
		} `json:"data"`
		Models []struct {
			catalogEffortFields
			Name        string          `json:"name"`
			DisplayName string          `json:"displayName"`
			Input       json.RawMessage `json:"inputTokenLimit"`
			Output      json.RawMessage `json:"outputTokenLimit"`
			Methods     []string        `json:"supportedGenerationMethods"`
		} `json:"models"`
		Error   json.RawMessage `json:"error"`
		HasMore bool            `json:"has_more"`
		LastID  string          `json:"last_id"`
		Next    string          `json:"nextPageToken"`
	}
	if !utf8.Valid(body) || json.Unmarshal(body, &page) != nil ||
		(len(page.Error) > 0 && string(page.Error) != "null") ||
		(google && page.Models == nil) || (!google && page.Data == nil) {
		return nil, "", false, errors.New("invalid catalog")
	}
	models := []CatalogModel{}
	add := func(id, display string, input, output int, efforts catalogEffortFields, endpointTypes json.RawMessage) {
		if id == "" || !safeCatalogText(id, 256, secret, true) {
			return
		}
		model := CatalogModel{ID: id, InputTokenLimit: input, OutputTokenLimit: output, ReasoningEfforts: efforts.supportedEfforts()}
		model.ExclusiveTransport = catalogGenerationTransport(endpointTypes)
		if safeCatalogText(display, 256, secret, false) {
			model.DisplayName = display
		}
		models = append(models, model)
	}
	if google {
		for _, model := range page.Models {
			for _, method := range model.Methods {
				if method == "generateContent" {
					add(strings.TrimPrefix(model.Name, "models/"), model.DisplayName,
						catalogLimit(MaxContextWindowTokens, model.Input), catalogLimit(1_000_000, model.Output), model.catalogEffortFields, nil)
					break
				}
			}
		}
		return models, page.Next, page.Next != "", nil
	}
	for _, model := range page.Data {
		var top struct {
			ContextLength json.RawMessage `json:"context_length"`
			MaxCompletion json.RawMessage `json:"max_completion_tokens"`
		}
		if len(model.TopProvider) > 0 {
			_ = json.Unmarshal(model.TopProvider, &top)
		}
		if model.DisplayName == "" {
			model.DisplayName = model.Name
		}
		// DeepSeek reports a combined context_window and max_output_tokens.
		// Anthropic reports max_input_tokens and max_tokens. A total window
		// bounds input planning and must never be used as an output limit.
		add(model.ID, model.DisplayName,
			catalogLimit(MaxContextWindowTokens, model.ContextWindow, model.ContextLength, top.ContextLength, model.MaxInput, model.InputLimit),
			catalogLimit(1_000_000, model.MaxOutput, model.OutputLimit, model.MaxCompletion, top.MaxCompletion, model.MaxTokens), model.catalogEffortFields, model.EndpointTypes)
	}
	return models, page.LastID, page.HasMore, nil
}

func safeCatalogText(value string, maximum int, secret string, cursor bool) bool {
	if !utf8.ValidString(value) || len(value) > maximum || strings.TrimSpace(value) != value ||
		redact.String(value) != value || (secret != "" && strings.Contains(value, secret)) {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) || (cursor && unicode.IsSpace(r)) {
			return false
		}
	}
	return true
}
