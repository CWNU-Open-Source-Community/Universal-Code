package application_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/modelregistry"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runmutation"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

func TestInitialExplicitModelRouteCreatesPreferenceAndSurvivesIntoSuccessor(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "initial-thread-model-route.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	workspace := store.WorkspaceRecord{ID: "workspace-initial-thread-model-route",
		Name: "initial thread model route", RootPath: t.TempDir(), CreatedAt: time.Now().UTC()}
	if err := st.SaveWorkspace(ctx, workspace); err != nil {
		t.Fatal(err)
	}
	created, err := application.NewControlledRunCreationService(st).Create(ctx,
		application.ControlledRunCreationRequest{
			Version: domain.RunCreationProtocolVersion, Goal: "retain the initially selected model",
			WorkspaceID: workspace.ID, Profile: "code",
			ModelRoute:   "selected-provider/selected-model",
			OperationKey: "initial-thread-model-route-create-0001",
			RequestedBy:  "route_test_operator",
		})
	if err != nil {
		t.Fatal(err)
	}
	threadRecord, err := st.GetThreadByRun(ctx, created.Run.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Older requests have no effort field. Replaying them must still match
	// the historical creation digest exactly.
	receipt, found, err := st.GetRunCreationOperation(ctx,
		runmutation.RunCreationOperationDigest("initial-thread-model-route-create-0001"))
	legacy := domain.ControlledCreationFingerprint(created.Mission.Goal, workspace.ID, "code",
		string(created.Mode.Surface), string(created.Mode.Phase), created.Mission.Scope.NetworkMode,
		created.Mission.Scope.AllowedTargets, created.Run.Config.ModelRoute, "route_test_operator",
		created.Run.Config.CreationBudget(), created.Mission.Scope)
	if err != nil || !found || receipt.RequestFingerprint != legacy {
		t.Fatalf("omitted effort changed the creation digest: found=%t err=%v", found, err)
	}
	preference, found, err := st.GetThreadModelRoutePreference(ctx, threadRecord.ID)
	if err != nil || !found || !preference.Selected ||
		preference.Provider != "selected-provider" || preference.Model != "selected-model" {
		t.Fatalf("initial route preference=%+v found=%t err=%v", preference, found, err)
	}
	if _, err := application.NewRunService(st).Cancel(ctx, created.Run.ID); err != nil {
		t.Fatal(err)
	}
	successor, err := application.NewThreadService(st).
		WithModelRouteRegistry(newMutableThreadModelRouteRegistry()).Submit(ctx,
		application.SubmitThreadMessageRequest{
			Version: domain.ThreadMessageProtocolVersion, ThreadID: threadRecord.ID,
			Content:      "continue on the initially selected model",
			OperationKey: "initial-thread-model-route-successor-0001",
			RequestedBy:  "route_test_operator",
		})
	if err != nil {
		t.Fatal(err)
	}
	if !successor.SuccessorCreated ||
		successor.Run.Config.ModelRoute != "selected-provider/selected-model" ||
		successor.Session.Route != successor.Run.Config.ModelRoute {
		t.Fatalf("successor did not retain initial route: %+v", successor)
	}
}

type mutableThreadModelRouteRegistry struct {
	mu       sync.RWMutex
	router   *llm.Router
	snapshot modelregistry.Snapshot
}

type effortWireRequest struct {
	Thinking map[string]string `json:"thinking"`
	Output   map[string]string `json:"output_config"`
}

type effortModelTransport struct {
	requests []effortWireRequest
}

func (transport *effortModelTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	var body effortWireRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return nil, err
	}
	transport.requests = append(transport.requests, body)
	w := httptest.NewRecorder()
	w.Header().Set("Content-Type", "text/event-stream")
	answer := rootActionResponse(domain.RootActionWait, "Ready for the next instruction.", "", "operator boundary")
	boundaryAnthropicEvent(w, map[string]any{"type": "message_start", "message": map[string]any{
		"id": "msg_fixture", "model": "deepseek-flash", "usage": map[string]int{"input_tokens": 2, "output_tokens": 0}}})
	boundaryAnthropicEvent(w, map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]string{"type": "text", "text": ""}})
	boundaryAnthropicEvent(w, map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]string{"type": "text_delta", "text": answer}})
	boundaryAnthropicEvent(w, map[string]any{"type": "content_block_stop", "index": 0})
	boundaryAnthropicEvent(w, map[string]any{"type": "message_delta", "delta": map[string]string{"stop_reason": "end_turn"}, "usage": map[string]int{"output_tokens": 3}})
	boundaryAnthropicEvent(w, map[string]any{"type": "message_stop"})
	return w.Result(), nil
}

func TestThreadReasoningEffortSameModelAppliesOnNextMessage(t *testing.T) {
	ctx := t.Context()
	st := openRunCreationStore(t, filepath.Join(t.TempDir(), "thread-effort.db"))
	ws := saveRunCreationWorkspace(t, st)
	ref := llm.ModelRef{Provider: "deepseek", Model: "deepseek-flash"}
	transport := &effortModelTransport{}
	provider, err := llm.NewAnthropicCompatibleProvider(llm.AnthropicCompatibleConfig{
		Name: ref.Provider, DefaultModel: ref.Model, APIKey: "fixture", BaseURL: "https://api.deepseek.com/anthropic",
		DisableThinking: true, HTTPClient: &http.Client{Transport: transport},
	})
	if err != nil {
		t.Fatal(err)
	}
	router := llm.NewRouter(ref)
	router.RegisterProvider(provider)
	now := time.Now().UTC()
	if err := router.SetHarnessQualification(ref, llm.HarnessQualification{
		ProtocolVersion: llm.ModelHarnessProtocolVersion, BindingDigest: provider.DescribeModelHarness(ref.Model).BindingDigest,
		ToolCallsQualified: true, ToolResultsQualified: true, StrictJSONQualified: true, StreamingQualified: true,
		QualifiedAt: now, ExpiresAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	registry := &mutableThreadModelRouteRegistry{router: router, snapshot: modelregistry.Snapshot{
		ProtocolVersion: modelregistry.ProtocolVersion, Generation: 1, Providers: []modelregistry.ProviderAvailability{{
			Name: ref.Provider, Enabled: true, Status: modelregistry.ProviderAvailable, Models: []string{ref.Model},
			Harnesses: []modelregistry.HarnessAvailability{{Model: ref.Model, RootEligible: true}},
		}},
	}}
	created, err := application.NewControlledRunCreationService(st).Create(ctx, application.ControlledRunCreationRequest{
		Version: domain.RunCreationProtocolVersion, WorkspaceID: ws.ID, Goal: "Test effort changes", Profile: "review",
		ModelRoute: ref.Provider + "/" + ref.Model, ReasoningEffort: "low", OperationKey: "create-thread-effort-0001",
		RequestedBy: "operator",
	})
	if err != nil {
		t.Fatal(err)
	}
	threadID := domain.InitialThreadID(created.Run.ID)
	routes := application.NewThreadModelRouteService(st, registry)
	turns := application.NewThreadTurnService(st, application.NewRunLifecycleControlService(st),
		application.NewRunExecutionHandoffService(st, router, policy.NewDefaultChecker())).WithModelRouteRegistry(registry)
	execute := func(key string) application.SubmitThreadMessageResult {
		t.Helper()
		result, err := turns.Execute(ctx, application.ExecuteThreadTurnRequest{Version: domain.ThreadMessageProtocolVersion,
			ThreadID: threadID, Content: "Run this step", OperationKey: key, RequestedBy: "operator"})
		if err != nil || !result.ModelCalled {
			t.Fatalf("turn %s: model=%t err=%v", key, result.ModelCalled, err)
		}
		return result.Submission
	}
	first := execute("thread-effort-first-0001")
	if first.Run.ID != created.Run.ID || len(transport.requests) != 1 || transport.requests[0].Output["effort"] != "low" {
		t.Fatalf("first request did not use initial effort: %+v", transport.requests)
	}
	change := application.ChangeThreadModelRouteRequest{Version: domain.ThreadModelRouteControlProtocolVersion,
		ThreadID: threadID, Action: domain.ThreadModelRouteSelect, Provider: ref.Provider, Model: ref.Model,
		ReasoningEffort: "max", OperationKey: "thread-effort-select-0001", RequestedBy: "operator"}
	if _, err := routes.Change(ctx, change); err != nil {
		t.Fatal(err)
	}
	next := execute("thread-effort-next-0001")
	if !next.SuccessorCreated || next.PredecessorRunID != first.Run.ID || next.Run.Config.ReasoningEffort != "max" ||
		len(transport.requests) != 2 || transport.requests[1].Output["effort"] != "max" || transport.requests[1].Thinking["type"] != "enabled" {
		t.Fatalf("effort change failed to reach the same model's successor: %+v", transport.requests)
	}
	change.Action, change.Provider, change.Model, change.ReasoningEffort, change.OperationKey = domain.ThreadModelRouteReset, "", "", "", "thread-effort-reset-0001"
	if _, err := routes.Change(ctx, change); err != nil {
		t.Fatal(err)
	}
	reset := execute("thread-effort-default-0001")
	if !reset.SuccessorCreated || reset.PredecessorRunID != next.Run.ID || reset.Run.Config.ReasoningEffort != "" ||
		len(transport.requests) != 3 || transport.requests[2].Output != nil || transport.requests[2].Thinking["type"] != "disabled" {
		t.Fatalf("reset failed to restore provider defaults: %+v", transport.requests)
	}
}

func newMutableThreadModelRouteRegistry() *mutableThreadModelRouteRegistry {
	router := llm.NewRouter(llm.ModelRef{Provider: "global-provider", Model: "global-model"})
	router.SetRoute("code", llm.ModelRef{Provider: "global-provider", Model: "global-model"})
	return &mutableThreadModelRouteRegistry{
		router: router,
		snapshot: modelregistry.Snapshot{
			ProtocolVersion: modelregistry.ProtocolVersion,
			Generation:      1,
			Providers: []modelregistry.ProviderAvailability{{
				Name: "selected-provider", DisplayName: "Selected Provider",
				Kind:   modelregistry.ProviderKindOpenAICompatible,
				Status: modelregistry.ProviderAvailable, Models: []string{"selected-model"},
				CredentialSource: "test", NetworkRequired: true, Enabled: true,
				Harnesses: []modelregistry.HarnessAvailability{{
					ProtocolVersion: modelregistry.HarnessQualificationProtocolVersion,
					Model:           "selected-model", RootEligible: true,
					LatestQualificationStatus: modelregistry.QualificationStatusAvailable,
				}},
			}},
			Routes: []modelregistry.RouteAvailability{{
				Name: "code", Provider: "global-provider", Model: "global-model",
				Available: true, HarnessReady: true,
			}},
		},
	}
}

func (r *mutableThreadModelRouteRegistry) Snapshot() modelregistry.Snapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.snapshot
}

func (r *mutableThreadModelRouteRegistry) Router() *llm.Router { return r.router }

func (r *mutableThreadModelRouteRegistry) makeSelectedRouteIneligible() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.snapshot.Generation++
	r.snapshot.Providers[0].Enabled = false
	r.snapshot.Providers[0].Status = modelregistry.ProviderNotConfigured
}

func TestThreadModelRouteSelectionAndResetMaterializeOnlyIntoSuccessors(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "thread-model-route.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	runs := application.NewRunService(st)
	mission, predecessor, err := runs.Create(ctx, application.CreateRunRequest{
		Goal: "route a durable Thread", Profile: "code",
		Budget: domain.Budget{MaxTurns: 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	threadRecord, err := st.GetThreadByRun(ctx, predecessor.ID)
	if err != nil {
		t.Fatal(err)
	}
	registry := newMutableThreadModelRouteRegistry()
	routes := application.NewThreadModelRouteService(st, registry)
	selected, err := routes.Change(ctx, application.ChangeThreadModelRouteRequest{
		Version: domain.ThreadModelRouteControlProtocolVersion, ThreadID: threadRecord.ID,
		Action: domain.ThreadModelRouteSelect, Provider: "selected-provider",
		Model: "selected-model", OperationKey: "select-successor-route-0001",
		RequestedBy: "route_test_operator",
	})
	if err != nil {
		t.Fatal(err)
	}
	if selected.AppliesTo != "next_run" || !selected.ActiveRunUnchanged ||
		predecessor.Config.ModelRoute != "code" {
		t.Fatalf("selection mutated the current Run or reported the wrong boundary: %+v run=%+v",
			selected, predecessor)
	}
	replayed, err := st.ChangeThreadModelRoutePreference(ctx, domain.ThreadModelRouteMutation{
		Version: domain.ThreadModelRouteControlProtocolVersion, ThreadID: threadRecord.ID,
		Action: domain.ThreadModelRouteSelect, Provider: "selected-provider", Model: "selected-model",
		OperationKey: "select-successor-route-0001", RequestedBy: "route_test_operator", At: time.Now().UTC(),
		RequestFingerprint: runmutation.Fingerprint("thread_model_route_request.v1", threadRecord.ID,
			string(domain.ThreadModelRouteSelect), "selected-provider", "selected-model", "route_test_operator"),
	})
	if err != nil || !replayed.Replayed {
		t.Fatalf("a route without an effort must keep its original request fingerprint: %v", err)
	}
	predecessor, err = runs.Start(ctx, predecessor.ID)
	if err == nil {
		predecessor, err = runs.Complete(ctx, predecessor.ID)
	}
	if err != nil {
		t.Fatal(err)
	}

	threads := application.NewThreadService(st).WithModelRouteRegistry(registry)
	selectedSuccessor, err := threads.Submit(ctx, application.SubmitThreadMessageRequest{
		Version: domain.ThreadMessageProtocolVersion, ThreadID: threadRecord.ID,
		Content:      "continue with the selected model",
		OperationKey: "selected-route-successor-message-0001",
		RequestedBy:  "route_test_operator",
	})
	if err != nil {
		t.Fatal(err)
	}
	const selectedRoute = "selected-provider/selected-model"
	if !selectedSuccessor.SuccessorCreated ||
		selectedSuccessor.PredecessorRunID != predecessor.ID ||
		selectedSuccessor.Run.Config.ModelRoute != selectedRoute ||
		selectedSuccessor.Session.Route != selectedRoute {
		t.Fatalf("selected route was not atomically bound to successor Run and Session: %+v",
			selectedSuccessor)
	}
	selectedSuccessor.Run, err = runs.Cancel(ctx, selectedSuccessor.Run.ID)
	if err != nil {
		t.Fatal(err)
	}

	reset, err := routes.Change(ctx, application.ChangeThreadModelRouteRequest{
		Version: domain.ThreadModelRouteControlProtocolVersion, ThreadID: threadRecord.ID,
		Action: domain.ThreadModelRouteReset, OperationKey: "reset-successor-route-0001",
		RequestedBy: "route_test_operator",
	})
	if err != nil {
		t.Fatal(err)
	}
	if reset.Provider != "global-provider" || reset.Model != "global-model" ||
		reset.Source != "default" {
		t.Fatalf("reset did not resolve the Mission profile's global route: %+v", reset)
	}
	defaultSuccessor, err := threads.Submit(ctx, application.SubmitThreadMessageRequest{
		Version: domain.ThreadMessageProtocolVersion, ThreadID: threadRecord.ID,
		Content:      "continue with the profile default",
		OperationKey: "reset-route-successor-message-0001",
		RequestedBy:  "route_test_operator",
	})
	if err != nil {
		t.Fatal(err)
	}
	resolved := registry.Router().Resolve(defaultSuccessor.Run.Config.ModelRoute)
	if !defaultSuccessor.SuccessorCreated ||
		defaultSuccessor.PredecessorRunID != selectedSuccessor.Run.ID ||
		defaultSuccessor.Run.Config.ModelRoute != string(mission.Profile) ||
		defaultSuccessor.Session.Route != string(mission.Profile) ||
		resolved != (llm.ModelRef{Provider: "global-provider", Model: "global-model"}) {
		t.Fatalf("reset tombstone did not restore the Mission profile/global route: result=%+v resolved=%+v",
			defaultSuccessor, resolved)
	}
}

func TestThreadSuccessorFailsClosedWhenSelectedRouteBecomesIneligible(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "thread-model-route-ineligible.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	runs := application.NewRunService(st)
	_, predecessor, err := runs.Create(ctx, application.CreateRunRequest{
		Goal: "fail closed after Registry drift", Profile: "code",
		Budget: domain.Budget{MaxTurns: 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	threadRecord, err := st.GetThreadByRun(ctx, predecessor.ID)
	if err != nil {
		t.Fatal(err)
	}
	registry := newMutableThreadModelRouteRegistry()
	if _, err := application.NewThreadModelRouteService(st, registry).Change(ctx,
		application.ChangeThreadModelRouteRequest{
			Version: domain.ThreadModelRouteControlProtocolVersion, ThreadID: threadRecord.ID,
			Action: domain.ThreadModelRouteSelect, Provider: "selected-provider",
			Model: "selected-model", OperationKey: "select-before-registry-drift-0001",
			RequestedBy: "route_test_operator",
		}); err != nil {
		t.Fatal(err)
	}
	predecessor, err = runs.Cancel(ctx, predecessor.ID)
	if err != nil {
		t.Fatal(err)
	}
	registry.makeSelectedRouteIneligible()

	_, err = application.NewThreadService(st).WithModelRouteRegistry(registry).Submit(ctx,
		application.SubmitThreadMessageRequest{
			Version: domain.ThreadMessageProtocolVersion, ThreadID: threadRecord.ID,
			Content:      "must not create an ineligible successor",
			OperationKey: "ineligible-route-successor-message-0001",
			RequestedBy:  "route_test_operator",
		})
	if apperror.CodeOf(err) != apperror.CodeFailedPrecondition {
		t.Fatalf("ineligible selected route did not fail closed: %v", err)
	}
	after, getErr := st.GetThread(ctx, threadRecord.ID)
	bindings, listErr := st.ListThreadRuns(ctx, threadRecord.ID)
	if getErr != nil || listErr != nil || after.ActiveRunID != "" ||
		after.LastRunID != predecessor.ID || len(bindings) != 1 {
		t.Fatalf("failed successor changed durable Thread state: thread=%+v bindings=%+v getErr=%v listErr=%v",
			after, bindings, getErr, listErr)
	}
}

func TestThreadModelRouteCatalogNormalizesHarnessUnavailableReasons(t *testing.T) {
	registry := &mutableThreadModelRouteRegistry{
		router: llm.NewDefaultRouter(),
		snapshot: modelregistry.Snapshot{
			ProtocolVersion: modelregistry.ProtocolVersion,
			Generation:      7,
			Providers: []modelregistry.ProviderAvailability{
				{
					Name: "official-deepseek", DisplayName: "DeepSeek",
					Kind:   modelregistry.ProviderKindAnthropicCompatible,
					Status: modelregistry.ProviderAvailable, Models: []string{
						"deepseek-v4-flash", "deepseek-v4-pro",
					},
					CredentialSource: "system", NetworkRequired: true, Enabled: true,
					Harnesses: []modelregistry.HarnessAvailability{{
						ProtocolVersion:     modelregistry.HarnessQualificationProtocolVersion,
						Model:               "deepseek-v4-flash",
						QualificationStatus: llm.HarnessQualificationRequired,
					}},
				},
				{
					Name: "temporarily-unavailable", DisplayName: "Unavailable Provider",
					Kind: modelregistry.ProviderKindLocal, Status: "unavailable",
					Models: []string{"local-model"}, CredentialSource: "none",
					Enabled: true, Harnesses: []modelregistry.HarnessAvailability{{
						ProtocolVersion: modelregistry.HarnessQualificationProtocolVersion,
						Model:           "local-model", RootEligible: true,
						LatestQualificationStatus: modelregistry.QualificationStatusAvailable,
					}},
				},
			},
		},
	}

	catalog, err := application.NewThreadModelRouteService(nil, registry).Catalog(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	reasons := make(map[string]string, len(catalog.Routes))
	for _, route := range catalog.Routes {
		reasons[route.ProviderID+"/"+route.Model] = route.UnavailableReason
	}
	for route, want := range map[string]string{
		"official-deepseek/deepseek-v4-flash": "harness_qualification_required",
		"official-deepseek/deepseek-v4-pro":   "harness_qualification_required",
		"temporarily-unavailable/local-model": "provider_unavailable",
	} {
		if got := reasons[route]; got != want {
			t.Errorf("route %s unavailable reason=%q, want %q", route, got, want)
		}
	}
}
