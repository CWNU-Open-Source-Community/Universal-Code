package llm

import "testing"

type outputCatalogRuntime struct {
	HTTPProviderRuntime
	saved  CatalogModel
	policy ContextWindow
}

func (r outputCatalogRuntime) MapModel(string) (string, error) { return r.saved.ID, nil }
func (r outputCatalogRuntime) ModelCatalogLimits(_, _, _ string) (int, int) {
	return r.saved.InputTokenLimit, r.saved.OutputTokenLimit
}
func (r outputCatalogRuntime) ModelContextWindow(string) (ContextWindow, bool) {
	return r.policy, r.policy.Source != ""
}

func TestModelOutputPolicyPrefersFreshMappedCatalogLimits(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		detected              CatalogModel
		override              bool
		wantInput, wantOutput int
	}{
		{"larger", CatalogModel{ID: "wire", InputTokenLimit: 150000, OutputTokenLimit: 48000}, false, 150000, 48000},
		{"smaller", CatalogModel{ID: "wire", OutputTokenLimit: 128}, false, 100000, 128},
		{"operator", CatalogModel{ID: "wire", InputTokenLimit: 150000, OutputTokenLimit: 48000}, true, 90000, 32000},
		{"other model", CatalogModel{ID: "alias", OutputTokenLimit: 48000}, false, 100000, 8192},
		{"invalid", CatalogModel{ID: "wire", OutputTokenLimit: 1000001}, false, 100000, 8192},
		{"effort only", CatalogModel{ID: "wire", ReasoningEfforts: []string{"high"}}, false, 100000, 8192},
		{"context only", CatalogModel{ID: "wire", InputTokenLimit: 4096}, false, 4096, 3071},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runtime := outputCatalogRuntime{saved: CatalogModel{ID: "wire", InputTokenLimit: 100000, OutputTokenLimit: 8192}}
			if tc.override {
				runtime.policy = ContextWindow{ProtocolVersion: ContextWindowProtocolVersion, WindowTokens: 90000, SafetyMarginTokens: 1024, DefaultOutputTokens: 5000, MaxOutputTokens: 32000, Source: "operator_model_policy"}
			}
			fresh := map[string]CatalogModel{tc.detected.ID: tc.detected}
			for _, p := range []ModelContextDescriber{
				&OpenAICompatibleProvider{runtime: runtime, discovered: fresh},
				&OpenAIResponsesProvider{runtime: runtime, discovered: fresh},
				&AnthropicCompatibleProvider{runtime: runtime, discovered: fresh},
			} {
				w := p.ModelContextWindow("alias")
				wantDefault := tc.wantOutput
				if tc.override {
					wantDefault = runtime.policy.DefaultOutputTokens
				}
				if w.Validate() != nil || w.WindowTokens != tc.wantInput || w.MaxOutputTokens != tc.wantOutput || (ChatRequest{}).PlannedOutputTokens(w) != wantDefault {
					t.Errorf("%T output planning: %+v", p, w)
				}
			}
		})
	}
}

func TestModelOutputPolicyContextOnlyTightensKnownCapacity(t *testing.T) {
	for _, tc := range []struct{ input, wantWindow, wantOutput int }{{16384, 16384, 15359}, {1048576, 1000000, 393216}} {
		p := &AnthropicCompatibleProvider{baseURL: "https://api.deepseek.com/anthropic", disableThinking: true, discovered: map[string]CatalogModel{
			"deepseek-flash": {ID: "deepseek-flash", InputTokenLimit: tc.input},
		}}
		w := p.ModelContextWindow("deepseek-flash")
		if w.Validate() != nil || w.WindowTokens != tc.wantWindow || w.Source != "provider_model_metadata" || (ChatRequest{}).PlannedOutputTokens(w) != tc.wantOutput {
			t.Errorf("context %d: %+v", tc.input, w)
		}
	}
}
