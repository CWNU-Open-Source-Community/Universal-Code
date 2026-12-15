package modelregistry

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

// The provider binding includes definition revision and normalized request policy.
// Store only validated fields, never an endpoint, credential, or response body.
type detectedModel struct {
	Binding string   `json:"binding"`
	Input   int      `json:"input,omitempty"`
	Output  int      `json:"output,omitempty"`
	Efforts []string `json:"efforts"` // [] denotes an explicit rejection, null means unknown
}

func (r *Registry) detectedModelKey(ref llm.ModelRef) (string, string, bool) {
	key, digest := r.router.DiscoveryBinding(ref)
	if key == "" || digest == "" {
		return "", "", false
	}
	return "model_discovery.v1." + key, fmt.Sprintf("%d/%s", r.credentialRevision(ref.Provider), digest), true
}

// Missing, stale or unreadable discovery hints do not block normal startup.
// Each model must still qualify for the workload independently.
func (r *Registry) loadDetectedModels(ctx context.Context, reader RouteSettingReader) {
	r.mu.RLock()
	providers := append([]ProviderAvailability(nil), r.providers...)
	r.mu.RUnlock()
	loaded := make(map[string]bool)
	for _, p := range providers {
		if p.Status != ProviderAvailable {
			continue
		}
		for _, model := range p.Models {
			ref := llm.ModelRef{Provider: p.Name, Model: model}
			key, binding, ok := r.detectedModelKey(ref)
			if !ok || loaded[key] {
				continue
			}
			loaded[key] = true
			entry, found, err := readDetectedModel(ctx, reader, key, binding, model)
			if err != nil || !found {
				continue
			}
			r.router.SetDetectedModel(ref, entry)
		}
	}
}

func readDetectedModel(ctx context.Context, reader RouteSettingReader, key, binding, model string) (llm.CatalogModel, bool, error) {
	raw, found, err := reader.GetProviderSetting(ctx, key)
	if err != nil || !found || len(raw) > 1024 {
		return llm.CatalogModel{}, false, err
	}
	var entry detectedModel
	if json.Unmarshal([]byte(raw), &entry) != nil || entry.Binding != binding {
		return llm.CatalogModel{}, false, nil
	}
	row := llm.CatalogModel{
		ID: model, InputTokenLimit: entry.Input, OutputTokenLimit: entry.Output, ReasoningEfforts: entry.Efforts,
	}
	// Invalid hints cannot fill in missing fields from a fresh response.
	if !row.ValidDetection() {
		return llm.CatalogModel{}, false, nil
	}
	return row, true, nil
}
