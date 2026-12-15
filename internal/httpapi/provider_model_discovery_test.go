package httpapi

import (
	"encoding/json"
	"fmt"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/modelregistry"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestProviderModelDiscoveryHTTPControlGateAndNoPersistence(t *testing.T) {
	f := newAPIFixture(t)
	definitions, err := application.NewProviderDefinitionService(f.store, f.api.modelRegistry)
	if err != nil {
		t.Fatal(err)
	}
	api, err := New(f.store, Config{AccessToken: testAccessToken, ControlToken: testControlToken, ProviderDefinitionEnabled: true, ProviderDefinitionController: definitions})
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"data":[{"id":"fresh-model"}]}`)
	}))
	defer srv.Close()
	r := application.ProviderModelDiscoveryRequest{Version: modelregistry.ModelDiscoveryVersion, ProviderID: "model-discovery-draft", EndpointURL: srv.URL + "/v1/responses", Transport: modelregistry.ProviderTransportOpenAIResponses, AdvancedConfig: json.RawMessage(`{}`), ConfirmDiscovery: true}
	body, _ := json.Marshal(r)
	response := performSessionMessageRequest(t, api, http.MethodPost, ProviderModelDiscoveryPath, testAccessToken, "", "application/json", strings.NewReader(string(body)))
	assertAPIError(t, response, http.StatusUnauthorized, "POLICY_DENIED")
	if calls.Load() != 0 {
		t.Fatal("read bearer caused discovery request")
	}
	response = performSessionMessageRequest(t, api, http.MethodGet, ProviderModelDiscoveryPath, testControlToken, "", "", nil)
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET accepted: %d", response.Code)
	}
	response = performSessionMessageRequest(t, api, http.MethodPost, ProviderModelDiscoveryPath, testControlToken, "", "application/json", strings.NewReader(string(body)))
	var result modelregistry.ModelDiscoveryResult
	decodeDataStatus(t, response, http.StatusOK, &result)
	if len(result.Models) != 1 || calls.Load() != 1 {
		t.Fatalf("unexpected catalog %v calls%d", result, calls.Load())
	}
	collection, err := definitions.List(t.Context())
	if err != nil || len(collection.Providers) != 0 || collection.Revision != 0 {
		t.Fatalf("discovery mutated definitions: %v %v", collection, err)
	}
	duplicate := strings.TrimSuffix(string(body), "}") + `,"confirm_discovery":true}`
	response = performSessionMessageRequest(t, api, http.MethodPost, ProviderModelDiscoveryPath, testControlToken, "", "application/json", strings.NewReader(duplicate))
	if response.Code != http.StatusBadRequest || calls.Load() != 1 {
		t.Fatalf("duplicate request dispatched: %d calls%d", response.Code, calls.Load())
	}
}

func TestConfiguredDiscoveryHTTPRequiresControlAndExplicitConfirmation(t *testing.T) {
	f := newAPIFixture(t)
	registry := modelregistry.New(nil)
	svc, err := application.NewProviderDefinitionService(f.store, registry)
	if err != nil {
		t.Fatal(err)
	}
	api, err := New(f.store, Config{AccessToken: testAccessToken, ControlToken: testControlToken, ProviderDefinitionEnabled: true, ProviderDefinitionController: svc})
	if err != nil {
		t.Fatal(err)
	}
	var probes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probes.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/v1/responses" {
			t.Error("wrong probe endpoint")
		}
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":{"param":"reasoning.effort","allowed_values":["low","high"],"message":"private diagnostic"}}`)
	}))
	defer srv.Close()
	d := modelregistry.ProviderDefinition{Version: modelregistry.ProviderDefinitionVersion, ID: "test-detect", DisplayName: "Local fixture",
		EndpointURL: srv.URL + "/v1", DefaultModel: "demo", Models: []string{"demo"}, Transport: modelregistry.ProviderTransportOpenAIResponses, SearchMode: modelregistry.ProviderSearchModeDisabled, NativeWebSearchCapability: modelregistry.NativeWebSearchUnsupported, Enabled: true}
	if _, err := svc.Upsert(t.Context(), application.ProviderDefinitionUpsertRequest{Version: application.ProviderDefinitionControlProtocolVersion, Definition: d, Confirm: true}); err != nil {
		t.Fatal(err)
	}
	payload := `{"version":"provider_model_discovery.v1","provider_id":"test-detect","reasoning_model":"demo","confirm_discovery":true,"confirm_effort_probe":true}`
	send := func(token, body string) *httptest.ResponseRecorder {
		return performSessionMessageRequest(t, api, http.MethodPost, ProviderModelDiscoveryPath, token, "", "application/json", strings.NewReader(body))
	}
	assertAPIError(t, send(testAccessToken, payload), http.StatusUnauthorized, "POLICY_DENIED")
	if response := send(testControlToken, strings.Replace(payload, "true", "false", 1)); response.Code != http.StatusBadRequest {
		t.Errorf("unconfirmed request returned %d", response.Code)
	}
	if probes.Load() != 0 {
		t.Fatal("unauthorized validation POST")
	}
	response := send(testControlToken, payload)
	var reply modelregistry.ModelDiscoveryResult
	decodeDataStatus(t, response, http.StatusOK, &reply)
	if reply.ReasoningSource != "probe" || len(reply.Models) != 1 || len(reply.Models[0].ReasoningEfforts) != 2 || probes.Load() != 1 || strings.Contains(response.Body.String(), "private diagnostic") {
		t.Fatalf("unexpected probe reply %+v", reply)
	}
}
