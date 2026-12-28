package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

func TestThreadPlanHTTPConfirmAndReadOriginalRequestWithoutExecution(t *testing.T) {
	testThreadPlanHTTPConfirmation(t, true)
}

func TestThreadPlanHTTPConfirmationProviderFailureIsNotAccepted(t *testing.T) {
	testThreadPlanHTTPConfirmation(t, false)
}

func testThreadPlanHTTPConfirmation(t *testing.T, supplyCorrection bool) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "thread-plan-http.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_, run, err := application.NewRunService(st).Create(t.Context(), application.CreateRunRequest{Goal: "Plan and execute same Thread", Profile: "review", Surface: "code", Phase: "plan", ModelRoute: "http-plan/model", Interactive: true, Budget: domain.Budget{MaxTurns: 8, MaxToolCalls: 8}})
	if err != nil {
		t.Fatal(err)
	}
	provider := &httpPlanProvider{responses: []*llm.ChatResponse{
		{Provider: "http-plan", Model: "model", ToolCalls: []llm.ToolCall{{ID: "thread-http-propose", Name: "plan_delivery_propose", Arguments: json.RawMessage(httpPlanDeliveryPayload)}}, Usage: llm.Usage{InputTokens: 2, OutputTokens: 2, TotalTokens: 4}},
		{Provider: "http-plan", Model: "model", Text: httpRootWaitResponse(t), Usage: llm.Usage{InputTokens: 2, OutputTokens: 2, TotalTokens: 4}},
		{Provider: "http-plan", Model: "model", Text: `{"version":"root_lifecycle.v1","action":"continue","message":"Proceed within selected scope"}`, Usage: llm.Usage{InputTokens: 2, OutputTokens: 2, TotalTokens: 4}},
	}}
	// An explicit continue is not a completed reply. The selected delivery
	// gets one opportunity to choose a real action; only finish ends this turn.
	if supplyCorrection {
		provider.responses = append(provider.responses, &llm.ChatResponse{Provider: "http-plan", Model: "model", Text: `{"version":"root_lifecycle.v1","action":"finish","message":"This reply ends the current turn only.","summary":"Current reply complete."}`, Usage: llm.Usage{InputTokens: 2, OutputTokens: 2, TotalTokens: 4}})
	}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	lifecycle := application.NewRunLifecycleControlService(st)
	execution := application.NewRunExecutionHandoffService(st, router, policy.NewDefaultChecker())
	turns := application.NewThreadTurnService(st, lifecycle, execution)
	api, err := New(st, Config{AccessToken: testAccessToken, ControlToken: testControlToken, RunCreationEnabled: true, SessionMessageEnabled: true, RunLifecycleEnabled: true, RunExecutionEnabled: true, PlanDeliveryControlEnabled: true, PlanDeliveryController: application.NewPlanDeliveryControlService(st), RunLifecycleController: lifecycle, RunExecutionController: execution, ThreadTurnController: turns})
	if err != nil {
		t.Fatal(err)
	}
	threadID := domain.InitialThreadID(run.ID)
	path := ThreadCollectionPath + "/" + threadID + "/plan"
	before, _ := st.ListRunEvents(t.Context(), run.ID)
	get := performSessionMessageRequest(t, api, http.MethodGet, path+"?action=confirm&run_id="+run.ID, testAccessToken, "thread-http-original-confirmation", "", nil)
	var view ThreadPlanControlView
	decodeDataStatus(t, get, http.StatusOK, &view)
	if view.State != "not_received" || view.RunID != run.ID || view.ThreadID != threadID || view.ModelCalled || view.ExecutionStarted {
		t.Fatalf("unseen view=%+v", view)
	}
	after, _ := st.ListRunEvents(t.Context(), run.ID)
	if len(after) != len(before) || provider.chatCalls != 0 {
		t.Fatalf("unseen GET changed events or called model: %d -> %d events, %d calls", len(before), len(after), provider.chatCalls)
	}
	if _, err := turns.Execute(t.Context(), application.ExecuteThreadTurnRequest{Version: domain.ThreadMessageProtocolVersion, ThreadID: threadID, Content: "Prepare a bounded plan", OperationKey: "thread-http-plan-first-message", RequestedBy: "http_thread_operator"}); err != nil {
		t.Fatal(err)
	}
	proposals, err := st.ListPlanDeliveryProposals(t.Context(), run.ID, 2)
	if err != nil || len(proposals) != 1 {
		t.Fatalf("proposals=%v %v", proposals, err)
	}
	body, _ := json.Marshal(ThreadPlanControlRequestView{Version: application.PlanDeliveryControlProtocolVersion, Action: "confirm", RunID: run.ID, ProposalID: proposals[0].ID, Direction: 1, ManualAcceptance: "on_demand", Content: "Confirm this plan and execute the current scope."})
	denied := performSessionMessageRequest(t, api, http.MethodPost, path, testAccessToken, "thread-http-original-confirmation", "application/json", bytes.NewReader(body))
	assertAPIError(t, denied, http.StatusUnauthorized, "POLICY_DENIED")
	if provider.chatCalls != 2 {
		t.Fatalf("control-token denial should leave only the proposal and wait calls, got %d", provider.chatCalls)
	}
	if _, selected, err := st.GetPlanDeliverySelectionByRun(t.Context(), run.ID); err != nil || selected {
		t.Fatalf("denied confirmation selected a plan: selected=%t err=%v", selected, err)
	}
	post := performSessionMessageRequest(t, api, http.MethodPost, path, testControlToken, "thread-http-original-confirmation", "application/json", bytes.NewReader(body))
	wantState := "failed"
	if supplyCorrection {
		wantState = "completed"
		decodeDataStatus(t, post, http.StatusAccepted, &view)
		if view.State != wantState || view.TurnRequest == nil || view.TurnRequest.ThreadID != threadID || !view.ModelCalled || !view.ExecutionStarted || view.CapabilityGrant {
			t.Fatalf("confirmed=%+v", view)
		}
	} else {
		assertAPIError(t, post, http.StatusPreconditionFailed, "FAILED_PRECONDITION")
	}
	if provider.chatCalls != 4 {
		t.Fatalf("expected proposal, wait, continue and one correction; got %d calls", provider.chatCalls)
	}

	before, err = st.ListRunEvents(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	var observed ThreadPlanControlView
	get = performSessionMessageRequest(t, api, http.MethodGet, path+"?action=confirm&run_id="+run.ID, testAccessToken, "thread-http-original-confirmation", "", nil)
	decodeDataStatus(t, get, http.StatusOK, &observed)
	if observed.State != wantState || observed.SelectionID == "" || observed.ProposalID != proposals[0].ID || observed.TurnRequest == nil || observed.TurnRequest.MessageID == "" || !observed.TurnRequest.Settled || observed.ModelCalled || observed.ToolCalled || observed.ExecutionStarted {
		t.Fatalf("original request receipt=%+v", observed)
	}
	if (observed.TurnRequest.TurnFailure == nil) != supplyCorrection {
		t.Fatalf("wrong failure receipt: %+v", observed.TurnRequest)
	}
	replay := performSessionMessageRequest(t, api, http.MethodPost, path, testControlToken, "thread-http-original-confirmation", "application/json", bytes.NewReader(body))
	if supplyCorrection {
		var replayed ThreadPlanControlView
		decodeDataStatus(t, replay, http.StatusAccepted, &replayed)
		// A POST replay returns the original execution flags. Count actual
		// provider calls and durable events below to rule out a second execution.
		if replayed.State != wantState || replayed.SelectionID != observed.SelectionID || replayed.TurnRequest == nil || replayed.TurnRequest.MessageID != observed.TurnRequest.MessageID || replayed.ModelCalled != view.ModelCalled || replayed.ExecutionStarted != view.ExecutionStarted || replayed.ToolCalled != view.ToolCalled {
			t.Fatalf("replayed confirmation=%+v", replayed)
		}
	} else {
		assertAPIError(t, replay, http.StatusPreconditionFailed, "FAILED_PRECONDITION")
	}
	after, err = st.ListRunEvents(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) || provider.chatCalls != 4 {
		t.Fatalf("read or replay caused effects: %d -> %d events, %d model calls", len(before), len(after), provider.chatCalls)
	}
	invalid := performSessionMessageRequest(t, api, http.MethodGet, path+"?action=confirm&run_id="+run.ID+"&content=replace", testAccessToken, "thread-http-original-confirmation", "", nil)
	assertAPIError(t, invalid, http.StatusBadRequest, "INVALID_ARGUMENT")
}
