package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/modelregistry"
)

func TestAvailableModelRoutesReasoningDiscoveryRequiresUsableAdapter(t *testing.T) {
	upstream, err := llm.NewOpenAIResponsesProvider(llm.OpenAIResponsesConfig{
		Name: "custom", DefaultModel: "fixture", APIKey: "fixture", BaseURL: "https://custom.example/v1",
	})
	if err != nil {
		t.Fatal(err)
	}
	local, err := llm.NewOllamaProvider(llm.OllamaConfig{BaseURL: llm.OllamaDefaultBaseURL})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		provider llm.Provider
		disabled bool
		want     bool
	}{
		{upstream, false, true},
		{upstream, true, false},
		{local, false, false},
		{&llm.ChatGPTProvider{OpenAIResponsesProvider: upstream}, false, false},
	} {
		ref := llm.ModelRef{Provider: tc.provider.Name(), Model: "fixture"}
		router := llm.NewRouter(ref)
		router.RegisterProvider(tc.provider)
		registry := modelRouteCatalogJSONRegistry{router: router, snapshot: modelregistry.Snapshot{
			Providers: []modelregistry.ProviderAvailability{{
				Name: ref.Provider, Enabled: !tc.disabled, Status: modelregistry.ProviderAvailable, Models: []string{ref.Model},
				Harnesses: []modelregistry.HarnessAvailability{{Model: ref.Model, RootEligible: true}},
			}},
		}}
		catalog, err := application.NewThreadModelRouteService(nil, registry).Catalog(t.Context())
		if err != nil || len(catalog.Routes) != 1 {
			t.Fatalf("route catalog: %+v err=%v", catalog, err)
		}
		raw, err := json.Marshal(availableModelRouteCollectionView(catalog).Routes[0])
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		flag, present := fields["reasoning_discovery"]
		if present != tc.want || (present && string(flag) != "true") || fields["reasoning_efforts"] != nil {
			t.Fatalf("adapter %T disabled=%t: %s", tc.provider, tc.disabled, raw)
		}
	}
}

func TestThreadReasoningEffortHTTPSelectionAndReceipts(t *testing.T) {
	fixture := newAPIFixture(t)
	ref := llm.ModelRef{Provider: "deepseek", Model: "deepseek-flash"}
	provider, err := llm.NewAnthropicCompatibleProvider(llm.AnthropicCompatibleConfig{
		Name: ref.Provider, BaseURL: "https://api.deepseek.com/anthropic", APIKey: "fixture",
		DefaultModel: ref.Model, DisableThinking: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	router := llm.NewRouter(ref)
	router.RegisterProvider(provider)
	registry := modelRouteCatalogJSONRegistry{router: router, snapshot: modelregistry.Snapshot{
		ProtocolVersion: modelregistry.ProtocolVersion, Generation: 1,
		Providers: []modelregistry.ProviderAvailability{{
			Name: ref.Provider, Enabled: true, Status: modelregistry.ProviderAvailable, Models: []string{ref.Model},
			Harnesses: []modelregistry.HarnessAvailability{{Model: ref.Model, RootEligible: true}},
		}},
	}}
	api, err := New(fixture.store, Config{
		AccessToken: testAccessToken, ControlToken: testControlToken, RunCreationEnabled: true,
		SessionMessageEnabled: true, ModelControlEnabled: true,
		ModelControlController:     application.NewModelControlService(modelregistry.New(nil), fixture.store),
		ThreadModelRouteController: application.NewThreadModelRouteService(fixture.store, registry),
		AppVersion:                 "reasoning-effort-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	send := func(method, path, key string, input any) *httptest.ResponseRecorder {
		t.Helper()
		if method == http.MethodGet {
			return performSessionMessageRequest(t, api, method, path, testAccessToken, "", "", nil)
		}
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		return performSessionMessageRequest(t, api, method, path, testControlToken, key, "application/json", bytes.NewReader(raw))
	}
	var catalog AvailableModelRouteCollectionView
	decodeDataStatus(t, send(http.MethodGet, AvailableModelRoutesPath, "", nil), http.StatusOK, &catalog)
	if len(catalog.Routes) != 1 || !catalog.Routes[0].ReasoningDiscovery ||
		!slices.Equal(catalog.Routes[0].ReasoningEfforts, []string{"none", "low", "high", "max"}) {
		t.Fatalf("unexpected route catalog: %+v", catalog)
	}

	const createKey = "thread-reasoning-effort-create-0001"
	create := ThreadCreationControlRequestView{Version: domain.ThreadCreationProtocolVersion,
		WorkspaceID: fixture.workspace.ID, Goal: "Use a thread-local reasoning level", ReasoningEffort: "high"}
	assertAPIError(t, send(http.MethodPost, ThreadCollectionPath, createKey, create), http.StatusBadRequest, "INVALID_ARGUMENT")
	create.Provider, create.Model, create.ReasoningEffort = ref.Provider, ref.Model, "medium"
	assertAPIError(t, send(http.MethodPost, ThreadCollectionPath, createKey, create), http.StatusBadRequest, "INVALID_ARGUMENT")
	create.ReasoningEffort = "high"
	var first, retry ThreadCreationControlView
	decodeDataStatus(t, send(http.MethodPost, ThreadCollectionPath, createKey, create), http.StatusAccepted, &first)
	decodeDataStatus(t, send(http.MethodPost, ThreadCollectionPath, createKey, create), http.StatusAccepted, &retry)
	if first.Run.Config.ReasoningEffort != "high" || retry.Run.ID != first.Run.ID || !retry.Replayed || retry.Run.Config.ReasoningEffort != "high" {
		t.Fatal("initial selection or its replay omitted the Run effort")
	}
	create.ReasoningEffort = "max"
	assertAPIError(t, send(http.MethodPost, ThreadCollectionPath, createKey, create), http.StatusConflict, "CONFLICT")

	path := ThreadCollectionPath + "/" + first.Thread.ID + "/model-route"
	change := ThreadModelRouteControlRequestView{
		Version: domain.ThreadModelRouteControlProtocolVersion, Action: domain.ThreadModelRouteSelect,
		Provider: ref.Provider, Model: ref.Model, OperationKey: "thread-reasoning-effort-change-0001",
		RequestedBy: "test_operator", ReasoningEffort: "medium",
	}
	var view ThreadModelRouteView
	decodeDataStatus(t, send(http.MethodGet, path, "", nil), http.StatusOK, &view)
	if view.ReasoningEffort != "high" || view.AppliesTo != "current_and_next" || view.EffectiveRunID != first.Run.ID {
		t.Fatalf("initial effort not reflected in route: %+v", view)
	}
	assertAPIError(t, send(http.MethodPut, path, "", change), http.StatusBadRequest, "INVALID_ARGUMENT")
	change.ReasoningEffort = "max"
	for _, replayed := range []bool{false, true} {
		var selected ThreadModelRouteView
		decodeDataStatus(t, send(http.MethodPut, path, "", change), http.StatusOK, &selected)
		if selected.ReasoningEffort != "max" || selected.AppliesTo != "next_run" || !selected.ActiveRunUnchanged || selected.Replayed != replayed {
			t.Fatalf("same model pending effort was not atomic: %+v", selected)
		}
	}
	change.ReasoningEffort = "low"
	assertAPIError(t, send(http.MethodPut, path, "", change), http.StatusConflict, "CONFLICT")
	current, err := fixture.store.GetRun(t.Context(), first.Run.ID)
	if err != nil || current.Config.ReasoningEffort != "high" {
		t.Fatalf("pending selection changed the active Run: %q %v", current.Config.ReasoningEffort, err)
	}
	change.Action, change.Provider, change.Model, change.OperationKey = domain.ThreadModelRouteReset, "", "", "thread-reasoning-effort-reset-0001"
	assertAPIError(t, send(http.MethodPut, path, "", change), http.StatusBadRequest, "INVALID_ARGUMENT")
	change.ReasoningEffort = ""
	var reset ThreadModelRouteView
	result := send(http.MethodPut, path, "", change)
	if bytes.Contains(result.Body.Bytes(), []byte(`"reasoning_effort"`)) {
		t.Fatal("reset should omit the optional effort from the response")
	}
	decodeDataStatus(t, result, http.StatusOK, &reset)
	if reset.ReasoningEffort != "" || reset.Provider != ref.Provider || reset.Model != ref.Model || !reset.ActiveRunUnchanged {
		t.Fatalf("reset did not remove the override: %+v", reset)
	}
}
