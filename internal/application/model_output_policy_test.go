package application

import (
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"testing"
)

func TestSupervisorBudgetPreservesExplicitOutputLimit(t *testing.T) {
	for _, budget := range []domain.Budget{{}, {MaxTokens: 100000}, {MaxTokens: 200}} {
		request, err := supervisorRequestWithinBudget(llm.ChatRequest{MaxTokens: 128}, budget, domain.SupervisorCheckpoint{TotalTokens: 50}, false)
		if err != nil {
			t.Fatal(err)
		}
		if request.MaxTokens != 128 {
			t.Errorf("budget %+v overwrote explicit output with %d", budget, request.MaxTokens)
		}
	}
}

func TestModelOutputReserveDoesNotBecomeOptionalWireLimit(t *testing.T) {
	p, err := llm.NewOpenAICompatibleProvider(llm.OpenAICompatibleConfig{Name: "test", BaseURL: "https://example.invalid/v1", APIKey: "synthetic", DefaultModel: "model"})
	if err != nil {
		t.Fatal(err)
	}
	ref := llm.ModelRef{Provider: "test", Model: "model"}
	router := llm.NewRouter(ref)
	router.RegisterProvider(p)
	req, err := router.PrepareModelRequest(ref, llm.ChatRequest{Messages: []llm.Message{{Role: "user", Content: "hello"}}, Tools: []llm.ToolSpec{{Name: "echo", Parameters: []byte(`{"type":"object"}`)}}})
	if err != nil {
		t.Fatal(err)
	}
	w, _ := req.PreparedContextWindow()
	got, plan, err := constrainRequestToModelWindow(req, w, modelContextLayout{})
	if err != nil {
		t.Fatal(err)
	}
	if got.MaxTokens != 0 || plan.OutputReserveTokens != 4096 || got.Metadata["context_output_mode"] != "provider_default" {
		t.Fatalf("local reserve escaped to wire: %+v %+v", got, plan)
	}
	req.MaxTokens = 128
	got, plan, err = constrainRequestToModelWindow(req, w, modelContextLayout{})
	if err != nil || got.MaxTokens != 128 || plan.OutputReserveTokens != 128 {
		t.Fatalf("explicit cap lost: %+v %+v %v", got, plan, err)
	}
}

func TestOutputMetadataPreservesHistoryBudget(t *testing.T) {
	base := llm.DefaultContextWindow()
	w := base
	w.WindowTokens = 1_000_000
	w.DefaultOutputTokens = 8192
	w.MaxOutputTokens = 393216
	for _, source := range []string{"provider_model_metadata", "provider_model_catalog", "operator_model_policy"} {
		w.Source = source
		if supervisorMemoryBudget(w) != supervisorMemoryBudget(base) {
			t.Fatalf("new metadata inflated history: %d vs %d", supervisorMemoryBudget(w), supervisorMemoryBudget(base))
		}
	}
}

func TestLocalOpenAIDefaultPreservesHistoryBudget(t *testing.T) {
	for _, model := range []string{"gpt-6-astra", "gpt-6.1-sol", "gpt-6-luna"} {
		t.Run(model, func(t *testing.T) {
			provider, err := llm.NewOpenAICompatibleProvider(llm.OpenAICompatibleConfig{
				Name: "official-openai", BaseURL: "https://api.openai.com/v1", APIKey: "synthetic", DefaultModel: model,
			})
			if err != nil {
				t.Fatal(err)
			}
			window := provider.ModelContextWindow(model)
			if window.Source != "local_model_default" || window.WindowTokens != 272_000 ||
				window.DefaultOutputTokens != 16_384 || window.MaxOutputTokens != 128_000 {
				t.Fatalf("fixture lost the actual local OpenAI policy: %+v", window)
			}
			if got, baseline := supervisorMemoryBudget(window), supervisorMemoryBudget(llm.DefaultContextWindow()); got != baseline {
				t.Fatalf("local model default inflated history budget: got=%d baseline=%d", got, baseline)
			}
		})
	}
}

func TestSupervisorOutputCapacityAccountsForInputAndRemainingTokens(t *testing.T) {
	request := llm.ChatRequest{MaxTokens: 12000, Messages: []llm.Message{{Role: "user", Content: "test input"}}}
	w := llm.DefaultContextWindow()
	w.Source = "provider_model_catalog"
	input := estimateModelRequestTokens(request)
	w.WindowTokens = w.SafetyMarginTokens + input + 4500
	if got := fitSupervisorOutput(request, w, domain.Budget{}, domain.SupervisorCheckpoint{}); got.MaxTokens != 4500 {
		t.Errorf("context headroom ignored: %d", got.MaxTokens)
	}
	budget := domain.Budget{MaxTokens: int64(input) + 2000}
	cp := domain.SupervisorCheckpoint{TotalTokens: 900}
	if got := fitSupervisorOutput(request, w, budget, cp); got.MaxTokens != 1100 {
		t.Errorf("token usage ignored: %d", got.MaxTokens)
	}
	request.MaxTokens = 127
	if got := fitSupervisorOutput(request, w, budget, cp); got.MaxTokens != 127 {
		t.Errorf("explicit lower limit overridden: %d", got.MaxTokens)
	}
}

func TestFileReplanRequiresFreshUndispatchedTruncation(t *testing.T) {
	turn := domain.SupervisorTurn{Checkpoint: domain.SupervisorCheckpoint{AttemptID: "same-turn"}}
	request := llm.ChatRequest{Tools: []llm.ToolSpec{{Name: "workspace_change"}}}
	call := modelCallResult{FileCallTruncated: true, FailureRecorded: true, Attempt: llm.ModelAttempt{
		SupervisorAttemptID: turn.Checkpoint.AttemptID, TransportAttempt: 1, MaxAttempts: 3, FailureReason: llm.ProviderFailureOutputLimit}}
	if !call.canReplanFile(turn, request, 0) {
		t.Fatal("eligible truncation not replanned")
	}
	for _, change := range []func(*modelCallResult){
		func(c *modelCallResult) { c.FailureRecorded = false },
		func(c *modelCallResult) { c.FileCallTruncated = false },
		func(c *modelCallResult) { c.Attempt.SupervisorAttemptID = "prior-turn" },
		func(c *modelCallResult) { c.Attempt.TransportAttempt = 2 },
		func(c *modelCallResult) { c.Attempt.MaxAttempts = 1 },
		func(c *modelCallResult) { c.Attempt.FailureReason = llm.ProviderFailureContextLimit },
	} {
		bad := call
		change(&bad)
		if bad.canReplanFile(turn, request, 0) {
			t.Error("replanned an ineligible failure")
		}
	}
	if call.canReplanFile(turn, llm.ChatRequest{}, 0) || call.canReplanFile(turn, request, 1) {
		t.Error("replanned without file tool or during a protocol repair")
	}
	turn.Run.Budget.MaxTokens = 1
	if call.canReplanFile(turn, request, 0) {
		t.Error("replanned beyond remaining tokens")
	}
	turn.Run.Budget = domain.Budget{TimeoutSeconds: 1}
	turn.Checkpoint.ExecutionMillis = 1000
	if call.canReplanFile(turn, request, 0) {
		t.Error("replanned despite deadline")
	}
}

func TestFileRecoveryFitsFinalInputForAllWindowSources(t *testing.T) {
	for _, source := range []string{"provider_model_catalog", "conservative_default", "operator_model_policy"} {
		t.Run(source, func(t *testing.T) {
			window := llm.DefaultContextWindow()
			window.Source = source
			request := llm.ChatRequest{MaxTokens: 3100, Messages: []llm.Message{{Role: "user", Content: "original request"}}}
			cp := domain.SupervisorCheckpoint{TotalTokens: 3000}
			budget := domain.Budget{MaxTokens: cp.TotalTokens + int64(estimateModelRequestTokens(request)) + 1}
			request.Messages = append(request.Messages, llm.Message{Role: "system", Content: outputRecoveryGuidance})
			if _, err := fitDispatchOutput(request, window, budget, cp, true); err == nil {
				t.Fatal("replanning exceeded token budget")
			}
			budget.MaxTokens = cp.TotalTokens + int64(estimateModelRequestTokens(request)) + 100
			if got, err := fitDispatchOutput(request, window, budget, cp, true); err != nil || got.MaxTokens != 100 {
				t.Fatalf("limit=%d err=%v", got.MaxTokens, err)
			}
			request.MaxTokens = 40
			if got, err := fitDispatchOutput(request, window, budget, cp, true); err != nil || got.MaxTokens != 40 {
				t.Fatalf("overrode explicit limit: %d %v", got.MaxTokens, err)
			}
		})
	}
}
