package modelregistry

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

// Discovery is a snapshot of one configured endpoint, kept separate from the
// operator's model_context_windows and never copied into a request body.
type modelCatalogLimits struct {
	endpoint, transport string
	models              map[string]llm.CatalogModel
}

func parseModelCatalogLimits(value any) (modelCatalogLimits, error) {
	var limits modelCatalogLimits
	root, ok := value.(map[string]any)
	if !ok || len(root) != 3 {
		return limits, errors.New("model_catalog_limits requires endpoint_url, transport and models")
	}
	limits.endpoint, _ = root["endpoint_url"].(string)
	limits.transport, _ = root["transport"].(string)
	if validateDefinitionURL(limits.endpoint, false, maxProviderEndpointURLBytes) != nil {
		return limits, errors.New("model catalog endpoint is invalid")
	}
	switch limits.transport {
	case ProviderTransportAnthropicMessages, ProviderTransportOpenAIChatCompletions, ProviderTransportOpenAIResponses:
	default:
		return limits, errors.New("model catalog transport is invalid")
	}
	models, ok := root["models"].([]any)
	if !ok || len(models) == 0 || len(models) > maxProviderDefinitionModels {
		return limits, errors.New("model catalog must include limits for 1–128 models")
	}
	limits.models = make(map[string]llm.CatalogModel, len(models))
	for _, raw := range models {
		entry, _ := raw.(map[string]any)
		id, _ := entry["id"].(string)
		if !validAvailabilityIdentifier(id, maxPublicModelNameBytes) {
			return limits, errors.New("model catalog identifier is invalid")
		}
		if _, duplicate := limits.models[id]; duplicate {
			return limits, errors.New("model catalog identifier is duplicated")
		}
		model := llm.CatalogModel{ID: id}
		for key, field := range entry {
			switch key {
			case "id":
			case "output_token_limit", "input_token_limit":
				number, _ := field.(json.Number)
				n, err := number.Int64()
				if err != nil || n < 1 || n > llm.MaxContextWindowTokens || (key == "output_token_limit" && n > 1_000_000) {
					return limits, errors.New("model catalog token limit is invalid")
				}
				if key == "output_token_limit" {
					model.OutputTokenLimit = int(n)
				} else {
					model.InputTokenLimit = int(n)
				}
			case "reasoning_efforts":
				levels, ok := field.([]any)
				if !ok {
					return limits, errors.New("model catalog reasoning efforts must be a list")
				}
				// An explicit empty list overrides any fallback for a known model.
				model.ReasoningEfforts = make([]string, 0, len(levels))
				for _, raw := range levels {
					level, _ := raw.(string)
					if !llm.ValidCatalogReasoningEffort(level) || slices.Contains(model.ReasoningEfforts, level) {
						return limits, errors.New("model catalog reasoning effort is invalid or duplicated")
					}
					model.ReasoningEfforts = append(model.ReasoningEfforts, level)
				}
			default:
				return limits, errors.New("model catalog limit fields are invalid")
			}
		}
		if model.InputTokenLimit == 0 && model.OutputTokenLimit == 0 && model.ReasoningEfforts == nil {
			return limits, errors.New("model catalog entry must include a token limit or reasoning efforts")
		}
		limits.models[id] = model
	}
	return limits, nil
}

func (r *providerRequestRuntime) catalogModel(endpointURL, transport, wireModel string) llm.CatalogModel {
	if r.catalogLimits.endpoint != r.endpoint || r.catalogLimits.transport != r.transport ||
		transport != r.transport || strings.TrimRight(endpointURL, "/") != strings.TrimRight(r.endpoint, "/") {
		return llm.CatalogModel{}
	}
	return r.catalogLimits.models[wireModel]
}

func (r *providerRequestRuntime) ModelReasoningEfforts(endpointURL, transport, wireModel string) ([]string, bool) {
	levels := r.catalogModel(endpointURL, transport, wireModel).ReasoningEfforts
	return slices.Clone(levels), levels != nil
}

func (r *providerRequestRuntime) ModelCatalogLimits(endpointURL, transport, wireModel string) (int, int) {
	model := r.catalogModel(endpointURL, transport, wireModel)
	return model.InputTokenLimit, model.OutputTokenLimit
}
