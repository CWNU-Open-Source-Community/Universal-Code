package modelregistry

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func TestDetectModelCapabilitiesBoundAndPersistent(t *testing.T) {
	var gets, posts atomic.Int32
	const key = "test-private-credential"
	const model = "remote-model"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("wrong bound credential")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/models":
			gets.Add(1)
			fmt.Fprint(w, `{"data":[{"id":"acme-code","effort":{"supported_levels":["max"]}},{"id":"remote-model","context_window":75000,"max_output_tokens":19000}]}`)
		case "POST /v1/chat/completions":
			n := posts.Add(1)
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body["model"] != model {
				t.Error("probe ignored mapped model")
			}
			if n == 2 {
				if body["reasoning_effort"] != "medium" {
					t.Error("detected effort missing on subsequent inference")
				}
				fmt.Fprint(w, `{"id":"msg-1","model":"remote-model","choices":[{"index":0,"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
				return
			}
			raw, _ := json.Marshal(body["messages"])
			if body["max_tokens"] != float64(1) || string(raw) != `[{"content":"Reply OK.","role":"user"}]` || body["tools"] != nil || body["stream"] != true || r.Header.Get("Accept") != "text/event-stream" || body["reasoning_effort"] != "__check_effort__" {
				t.Error("excess data in compatibility check")
			}
			w.WriteHeader(400)
			if n == 1 {
				fmt.Fprint(w, `{"error":{"param":"reasoning_effort","supported_values":["low","medium"],"message":"test-private-credential"}}`)
			} else {
				fmt.Fprint(w, `{"error":{"param":"reasoning_effort","code":"unsupported_parameter"}}`)
			}
		default:
			t.Error("unbound request")
			http.Error(w, "unexpected", 500)
		}
	}))
	defer srv.Close()
	def := validCustomDefinition(srv.URL + "/v1")
	def.AdvancedConfig = json.RawMessage(`{"model_mapping":{"acme-code":"remote-model"}}`)
	original := providerDefinitionSetting(t, def, 1)
	settings := routeSettings{ProviderDefinitionsSettingKey: original}
	load := func() *Registry {
		t.Helper()
		r, err := newRegistry(nil, func(_ context.Context, id string) (string, bool, error) { return key, id == def.ID, nil })
		if err != nil {
			t.Fatal(err)
		}
		if err := r.LoadRouteSettings(t.Context(), settings); err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := load()
	ref := llm.ModelRef{Provider: def.ID, Model: def.DefaultModel}
	check := func(active bool, source string) {
		t.Helper()
		reply, err := r.DetectModelCapabilities(t.Context(), settings, ref.Provider, ref.Model, active)
		if err != nil || len(reply.Models) != 1 || reply.Models[0].ID != ref.Model || reply.ReasoningSource != source || reply.Truncated {
			t.Fatalf("detect %v: %+v %v", active, reply, err)
		}
	}
	if _, err := r.DetectModelCapabilities(t.Context(), settings, ref.Provider, "unconfigured", true); err == nil {
		t.Fatal("checked unconfigured model")
	}
	// A hint from an older client can contain an unrecognized level.
	// It must not be merged with fresh, valid limits or block discovery.
	cacheKey, binding, ok := r.detectedModelKey(ref)
	if !ok {
		t.Fatal("missing discovery key")
	}
	settings[cacheKey] = fmt.Sprintf(`{"binding":%q,"efforts":["unrecognized"]}`, binding)
	check(false, "unknown")
	if gets.Load() != 1 || posts.Load() != 0 || len(r.Router().ReasoningEfforts(ref)) > 0 {
		t.Fatal("catalog guessed efforts or triggered inference")
	}
	check(true, "probe")
	if gets.Load() != 1 || posts.Load() != 1 {
		t.Fatal("expected one synthetic validation request")
	}
	for k, v := range settings {
		if strings.Contains(v, key) || strings.Contains(k, key) || strings.Contains(v, "__check_effort__") {
			t.Error("persisted raw probe data")
		}
	}
	if settings[ProviderDefinitionsSettingKey] != original {
		t.Error("discovery rewrote provider definition")
	}
	r = load()
	if gets.Load() != 1 || posts.Load() != 1 || !slices.Equal(r.Router().ReasoningEfforts(ref), []string{"low", "medium"}) ||
		len(r.Router().ReasoningEfforts(llm.ModelRef{Provider: def.ID, Model: "acme-fast"})) != 0 {
		t.Fatal("detected levels did not survive restart, leaked to another model, or caused automatic requests")
	}
	if w := r.Router().ContextWindow(ref); w.MaxOutputTokens != 19000 || w.WindowTokens != 75000 {
		t.Errorf("lost discovered window: %+v", w)
	}
	if _, err := r.Router().ChatModelRef(t.Context(), ref, llm.ChatRequest{ReasoningEffort: "medium", Messages: []llm.Message{{Role: "user", Content: "hello"}}}); err != nil {
		t.Fatal(err)
	}
	settings[credentialRevisionSettingKey(def.ID)] = "2"
	if len(load().Router().ReasoningEfforts(ref)) != 0 {
		t.Fatal("credential revision retained previous capabilities")
	}
	delete(settings, credentialRevisionSettingKey(def.ID))
	other := def
	other.EndpointURL = srv.URL + "/different/v1"
	settings[ProviderDefinitionsSettingKey] = providerDefinitionSetting(t, other, 1)
	if len(load().Router().ReasoningEfforts(ref)) != 0 {
		t.Fatal("changed endpoint retained previous capabilities")
	}
	settings[ProviderDefinitionsSettingKey] = original
	check(true, "unsupported")
	if len(load().Router().ReasoningEfforts(ref)) != 0 || posts.Load() != 3 {
		t.Fatal("explicit rejection did not override previous detections")
	}
}

func TestDetectedModelAliasesShareLimitsAndRevocation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			fmt.Fprint(w, `{"data":[{"id":"remote","max_output_tokens":19000,"supported_reasoning_efforts":["high"]}]}`)
			return
		}
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":{"param":"reasoning_effort","code":"unsupported_parameter"}}`)
	}))
	defer srv.Close()
	for _, reverse := range []bool{true, false} {
		t.Run(fmt.Sprintf("reverse-%t", reverse), func(t *testing.T) {
			d := validCustomDefinition(srv.URL + "/v1")
			d.AdvancedConfig = json.RawMessage(`{"model_mapping":{"acme-code":"remote","acme-fast":"remote"}}`)
			settings := routeSettings{ProviderDefinitionsSettingKey: providerDefinitionSetting(t, d, 1)}
			load := func() *Registry {
				t.Helper()
				r := New(nil)
				if err := r.LoadRouteSettings(t.Context(), settings); err != nil {
					t.Fatal(err)
				}
				return r
			}
			first, second := d.Models[0], d.Models[1]
			if reverse {
				first, second = second, first
			}
			r := load()
			if _, err := r.DetectModelCapabilities(t.Context(), settings, d.ID, first, false); err != nil {
				t.Fatal(err)
			}
			if got := r.Router().ReasoningEfforts(llm.ModelRef{Provider: d.ID, Model: second}); !slices.Equal(got, []string{"high"}) {
				t.Errorf("alias missed initial declaration: %v", got)
			}
			if _, err := r.DetectModelCapabilities(t.Context(), settings, d.ID, second, true); err != nil {
				t.Fatal(err)
			}
			for _, registry := range []*Registry{r, load()} {
				for _, model := range d.Models {
					ref := llm.ModelRef{Provider: d.ID, Model: model}
					if w := registry.Router().ContextWindow(ref); w.MaxOutputTokens != 19000 {
						t.Errorf("lost max output on %q: %+v", model, w)
					}
					if len(registry.Router().ReasoningEfforts(ref)) != 0 {
						t.Errorf("stale effort on %q", model)
					}
				}
			}
		})
	}
}
