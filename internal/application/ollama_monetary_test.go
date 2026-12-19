package application_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/pricing"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

// Test both settlement routes. In the restart case, only the provider's terminal
// receipt exists when the process closes; no in-memory Usage reaches settlement.
func TestOllamaZeroAccounting(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		stream, tool, restart, legacy bool
	}{
		{name: "chat"},
		{name: "stream_after_restart", stream: true, restart: true},
		{name: "chat_with_metered_tool", tool: true},
		{name: "unreported_legacy_after_restart", restart: true, legacy: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), "usage.db")
			st, err := store.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = st.Close() }()
			_, run, err := application.NewRunService(st).Create(ctx, application.CreateRunRequest{
				Goal: "local accounting", Profile: "code", ModelRoute: "ollama/model",
				Budget: domain.Budget{MaxTurns: 2, MaxCostUSD: 1},
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = application.NewRunService(st).Start(ctx, run.ID); err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			const toolMicros int64 = 7
			prices := pricing.Snapshot{ProtocolVersion: pricing.ProtocolVersion, ID: "test-ollama-zero", Source: pricing.SourceOperatorImport,
				Currency: pricing.CurrencyUSD, ImportedBy: "test", ImportedAt: now, ValidFrom: now.Add(-time.Minute), ValidUntil: now.Add(time.Hour),
				Entries: []pricing.Entry{{Provider: "ollama", Model: "model", InputPerMillionMicros: 1_000_000, OutputPerMillionMicros: 2_000_000, ToolCallMicros: toolMicros}}}
			prices.Fingerprint = pricing.Fingerprint(prices)
			if _, _, err = st.ImportPriceSnapshot(ctx, prices); err != nil {
				t.Fatal(err)
			}
			lease, err := st.AcquireRunExecutionLease(ctx, domain.AcquireRunExecutionLeaseRequest{RunID: run.ID, OwnerID: "test", TTL: time.Minute})
			if err != nil {
				t.Fatal(err)
			}
			turn, err := st.BeginSupervisorTurn(ctx, lease.Lease, "hello")
			if err != nil {
				t.Fatal(err)
			}
			req := llm.ChatRequest{Model: "model", MaxTokens: 32, Messages: []llm.Message{{Role: "user", Content: "hi"}}}
			if tc.tool {
				req.Tools = []llm.ToolSpec{{Name: "workspace_list", Parameters: json.RawMessage(`{"type":"object"}`)}}
			}
			call := llm.ModelAttempt{Number: 1, MaxAttempts: 1, Provider: "ollama", Model: req.Model, SupervisorAttemptID: turn.Checkpoint.AttemptID}
			service := application.NewMonetaryBudgetService(st)
			res, err := service.ReserveModelCall(ctx, run, domain.MonetaryScopeRoot, call, req)
			if err != nil || res.ReservedMicros <= toolMicros {
				t.Fatalf("reserve: %+v %v", res, err)
			}
			if _, err = st.RecordSupervisorModelStarted(ctx, turn.Checkpoint, call); err != nil {
				t.Fatal(err)
			}
			response := llm.ChatResponse{Text: "legacy"}
			if !tc.legacy {
				response = localOllamaZeroResponse(t, req, tc.stream)
			}
			if tc.tool && len(response.ToolCalls) != 1 {
				t.Fatalf("want one metered tool, got %v", response.ToolCalls)
			}
			var got domain.MonetaryUsage
			if tc.restart {
				call.Outcome = llm.OutcomeSuccess
				if _, err = st.RecordSupervisorModelCompleted(ctx, turn.Checkpoint, call, response); err != nil {
					t.Fatal(err)
				}
				if err = st.Close(); err != nil {
					t.Fatal(err)
				}
				reopened, openErr := store.Open(path)
				if openErr != nil {
					t.Fatal(openErr)
				}
				st = reopened
				got, err = st.GetMonetaryUsage(ctx, run.ID)
			} else {
				got, err = service.SettleModelCall(ctx, run.ID, domain.MonetaryScopeRoot, call, response.Usage, len(response.ToolCalls))
			}
			want, unknown := toolMicros*int64(len(response.ToolCalls)), int64(0)
			if tc.legacy {
				want, unknown = res.ReservedMicros, 1
			}
			if err != nil || got.SettledMicros != want || got.ReleasedMicros != res.ReservedMicros-want || got.UnpricedCalls != unknown {
				t.Fatalf("settled %+v; want charged=%d released=%d unknown=%d err=%v", got, want, res.ReservedMicros-want, unknown, err)
			}
		})
	}
}

func localOllamaZeroResponse(t *testing.T, req llm.ChatRequest, stream bool) llm.ChatResponse {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_, _ = io.WriteString(w, `{"models":[{"name":"model","model":"model","capabilities":["completion","tools"]}]}`)
		case "/api/chat":
			var wire struct {
				Stream bool `json:"stream"`
			}
			if err := json.NewDecoder(r.Body).Decode(&wire); err != nil || wire.Stream != stream {
				t.Error("unexpected chat request")
				return
			}
			if stream {
				w.Header().Set("Content-Type", "application/x-ndjson")
			}
			message := map[string]any{"role": "assistant", "content": "ok"}
			if len(req.Tools) > 0 {
				message["tool_calls"] = []any{map[string]any{"function": map[string]any{"name": req.Tools[0].Name, "arguments": map[string]any{}}}}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"model": "model", "done": true, "message": message, "prompt_eval_count": 0, "eval_count": 0})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	p, err := llm.NewOllamaProvider(llm.OllamaConfig{BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.ListModels(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !stream {
		r, err := p.Chat(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		return *r
	}
	chunks, err := p.StreamChat(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	var r llm.ChatResponse
	done := false
	for c := range chunks {
		if c.Err != nil {
			t.Fatal(c.Err)
		}
		r.Text += c.Text
		if c.Done && c.Usage != nil {
			r.Usage, r.ToolCalls, r.Model, r.Provider, r.FinishReason, done = *c.Usage, c.ToolCalls, c.Model, c.Provider, c.FinishReason, true
		}
	}
	if !done {
		t.Fatal("missing terminal usage")
	}
	return r
}
