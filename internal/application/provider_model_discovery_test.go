package application

import (
	"context"
	"fmt"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/credential"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/modelregistry"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

type discoveryMutationCredential struct {
	credential.Store
	onGet func()
}

func (s discoveryMutationCredential) Get(ctx context.Context, id string) (string, bool, error) {
	s.onGet()
	return s.Store.Get(ctx, id)
}

func TestProviderModelDiscoveryDraftKeyNotPersistedAndStoredKeyBound(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer ordinary-private-key" {
			t.Error("wrong frozen credential")
		}
		fmt.Fprint(w, `{"data":[{"id":"fresh-model"}]}`)
	}))
	defer srv.Close()
	store := newProviderDefinitionMemoryStore()
	registry := modelregistry.New(nil)
	svc, err := NewProviderDefinitionService(store, registry)
	if err != nil {
		t.Fatal(err)
	}
	creds := credential.NewMemoryStore()
	svc.WithModelDiscoveryCredentials(creds)
	r := ProviderModelDiscoveryRequest{Version: modelregistry.ModelDiscoveryVersion, ProviderID: "custom-acme", EndpointURL: srv.URL + "/v1/chat/completions", Transport: modelregistry.ProviderTransportOpenAIChatCompletions, Secret: "ordinary-private-key", ConfirmDiscovery: true}
	result, err := svc.DiscoverModels(t.Context(), r)
	if err != nil || len(result.Models) != 1 {
		t.Fatalf("empty draft catalog %v %v", result, err)
	}
	if configured, _ := creds.Configured(t.Context(), r.ProviderID); configured {
		t.Fatal("transient key was persisted")
	}
	listed, _ := svc.List(t.Context())
	if listed.Revision != 0 || len(listed.Providers) != 0 {
		t.Fatal("discovery saved a Provider")
	}
	d := customProviderDefinition(r.ProviderID)
	d.EndpointURL = r.EndpointURL
	d.Transport = r.Transport
	created, err := svc.Upsert(t.Context(), ProviderDefinitionUpsertRequest{Version: ProviderDefinitionControlProtocolVersion, Definition: d, Confirm: true})
	if err != nil {
		t.Fatal(err)
	}
	_ = creds.Put(t.Context(), r.ProviderID, r.Secret)
	r.Secret = ""
	r.ExpectedDefinitionRevision = created.Definition.Revision
	if _, err = svc.DiscoverModels(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	r.EndpointURL = srv.URL + "/other/responses"
	if _, err = svc.DiscoverModels(t.Context(), r); err == nil || calls.Load() != 2 {
		t.Fatalf("changed endpoint sent stored key: %v calls%d", err, calls.Load())
	}
	r.EndpointURL = d.EndpointURL
	svc.WithModelDiscoveryCredentials(discoveryMutationCredential{Store: creds, onGet: func() {
		updated := created.Definition
		updated.EndpointURL = srv.URL + "/changed/responses"
		_, e := svc.Upsert(t.Context(), ProviderDefinitionUpsertRequest{Version: ProviderDefinitionControlProtocolVersion, Definition: updated, ExpectedCollectionRevision: created.Collection.Revision, Confirm: true})
		if e != nil {
			t.Fatal(e)
		}
	}})
	if _, err = svc.DiscoverModels(t.Context(), r); err == nil || calls.Load() != 2 {
		t.Fatalf("endpoint/key interleaving dispatched HTTP: %v calls%d", err, calls.Load())
	}
}

func TestConfiguredDiscoveryRejectsDraftAndBindsExactModel(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" {
			t.Error("unconfirmed probe reached the provider")
		}
		fmt.Fprint(w, `{"data":[{"id":"code-model","max_output_tokens":25000,"reasoning_efforts":["medium","high"]},{"id":"fast-model","reasoning_efforts":["low"]}]}`)
	}))
	defer srv.Close()
	d := customProviderDefinition("test-route")
	d.EndpointURL = srv.URL + "/v1"
	registry := modelregistry.New(nil)
	svc, err := NewProviderDefinitionService(newProviderDefinitionMemoryStore(), registry)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Upsert(t.Context(), ProviderDefinitionUpsertRequest{Version: ProviderDefinitionControlProtocolVersion, Definition: d, Confirm: true}); err != nil {
		t.Fatal(err)
	}
	valid := ProviderModelDiscoveryRequest{Version: modelregistry.ModelDiscoveryVersion, ProviderID: d.ID, ReasoningModel: d.DefaultModel, ConfirmDiscovery: true}
	for _, mutate := range []func(*ProviderModelDiscoveryRequest){
		func(r *ProviderModelDiscoveryRequest) { r.EndpointURL = srv.URL + "/other" },
		func(r *ProviderModelDiscoveryRequest) { r.Transport = d.Transport },
		func(r *ProviderModelDiscoveryRequest) { r.Secret = "not-a-real-key" },
		func(r *ProviderModelDiscoveryRequest) { r.ExpectedDefinitionRevision = 1 },
		func(r *ProviderModelDiscoveryRequest) { r.AdvancedConfig = []byte("{}") },
		func(r *ProviderModelDiscoveryRequest) { r.ConfirmDiscovery = false },
		func(r *ProviderModelDiscoveryRequest) { r.ReasoningModel = "not-registered" },
		func(r *ProviderModelDiscoveryRequest) { r.ReasoningModel = ""; r.ConfirmEffortProbe = true },
	} {
		req := valid
		mutate(&req)
		if _, err := svc.DiscoverModels(t.Context(), req); err == nil {
			t.Error("mixed or unconfirmed discovery accepted")
		}
	}
	if requests.Load() != 0 {
		t.Fatal("invalid requests reached upstream")
	}
	reply, err := svc.DiscoverModels(t.Context(), valid)
	if err != nil || len(reply.Models) != 1 || reply.Models[0].ID != d.DefaultModel ||
		len(reply.Models[0].ReasoningEfforts) != 2 || reply.ReasoningSource != "catalog" || requests.Load() != 1 {
		t.Fatalf("unexpected discovery %+v %v", reply, err)
	}
}
