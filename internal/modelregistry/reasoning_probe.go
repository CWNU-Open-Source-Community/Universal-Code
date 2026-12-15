package modelregistry

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

// DetectModelCapabilities uses only registered routes, never a draft URL.
// Serialize with credential and provider changes so even a paginated catalog
// cannot resolve a new credential for the previous origin.
func (r *Registry) DetectModelCapabilities(ctx context.Context, settings RouteSettingStore, provider, model string, probe bool) (ModelDiscoveryResult, error) {
	var empty ModelDiscoveryResult
	if r == nil || ctx == nil || settings == nil || r.router == nil {
		return empty, errors.New("model discovery is unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	r.qualificationMu.Lock()
	defer r.qualificationMu.Unlock()
	ref := llm.ModelRef{Provider: provider, Model: model}
	if ctx.Err() != nil || !r.providerModelAvailable(provider, model) {
		return empty, errors.New("configured model is unavailable")
	}
	key, binding, ok := r.detectedModelKey(ref)
	if !ok {
		return empty, errors.New("configured model binding is unavailable")
	}
	row, source, err := r.router.DetectModel(ctx, ref, probe)
	if err != nil || ctx.Err() != nil {
		return empty, errors.New("could not check configured model capabilities")
	}
	result := ModelDiscoveryResult{Version: ModelDiscoveryVersion, Source: "provider_api", ReasoningSource: source, Models: []DiscoveredModel{{
		ID: model, InputTokenLimit: row.InputTokenLimit, OutputTokenLimit: row.OutputTokenLimit, ReasoningEfforts: row.ReasoningEfforts,
	}}}
	if row.ReasoningEfforts == nil && row.InputTokenLimit == 0 && row.OutputTokenLimit == 0 {
		return result, nil
	}

	// A validation response has no token limits. Missing metadata is not
	// evidence against a prior explicit answer from this same binding.
	previous, _, err := readDetectedModel(ctx, settings, key, binding, model)
	if err != nil {
		return empty, errors.New("could not read previous model discovery")
	}
	if row.ReasoningEfforts == nil {
		row.ReasoningEfforts = previous.ReasoningEfforts
	}
	if row.InputTokenLimit == 0 {
		row.InputTokenLimit = previous.InputTokenLimit
	}
	if row.OutputTokenLimit == 0 {
		row.OutputTokenLimit = previous.OutputTokenLimit
	}
	saved, err := json.Marshal(detectedModel{
		Binding: binding, Input: row.InputTokenLimit, Output: row.OutputTokenLimit, Efforts: row.ReasoningEfforts,
	})
	if err != nil || settings.SetProviderSetting(ctx, key, string(saved)) != nil {
		return empty, errors.New("could not save model discovery")
	}
	if !r.router.SetDetectedModel(ref, row) {
		return empty, errors.New("could not apply model discovery")
	}
	return result, nil
}
