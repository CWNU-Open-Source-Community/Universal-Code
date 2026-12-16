package application_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/pricing"
)

func TestAgentLoopDiscardsDisputedUsageBeforeDispatch(t *testing.T) {
	for _, repeat := range []bool{false, true} {
		t.Run(fmt.Sprintf("repeat-%v", repeat), func(t *testing.T) {
			ctx := t.Context()
			st, run, root, input := toolBoundaryFixtureForRoute(t, domain.Budget{MaxTurns: 10, MaxToolCalls: 10, MaxCostUSD: 10}, "deepseek/deepseek-flash", nil)
			now := time.Now().UTC()
			cachePrice := int64(500_000)
			price := pricing.Snapshot{
				ProtocolVersion: pricing.ProtocolVersion, ID: "local-stream-price", Currency: pricing.CurrencyUSD,
				Source: pricing.SourceOperatorImport, ImportedBy: "application_test", ImportedAt: now,
				ValidFrom: now.Add(-time.Minute), ValidUntil: now.Add(time.Hour),
				Entries: []pricing.Entry{{Provider: "deepseek", Model: "deepseek-flash",
					InputPerMillionMicros: 1_000_000, OutputPerMillionMicros: 2_000_000, CacheReadPerMillionMicros: &cachePrice}},
			}
			price.Fingerprint = pricing.Fingerprint(price)
			if _, replayed, err := st.ImportPriceSnapshot(ctx, price); err != nil || replayed {
				t.Fatalf("install local prices: replayed=%v err=%v", replayed, err)
			}
			input.Content = "Write verified.html"
			target := filepath.Join(root, "verified.html")
			var requests atomic.Int32
			fake := kimiSupervisorTransport(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				req, err := io.ReadAll(r.Body)
				if err != nil {
					return nil, err
				}
				n := requests.Add(1)
				if n > 3 || bytes.Contains(req, []byte("NEVER-EXECUTE")) {
					return nil, fmt.Errorf("unsafe request %d", n)
				}
				if repeat || n <= 2 {
					if _, e := os.Stat(target); !os.IsNotExist(e) {
						t.Errorf("disputed call ran: %v", e)
					}
				}
				w := httptest.NewRecorder()
				w.Header().Set("Content-Type", "text/event-stream")
				event := func(m map[string]any) { boundaryAnthropicEvent(w, m) }
				usage := map[string]any{"input_tokens": 256, "cache_read_input_tokens": 128, "cache_creation_input_tokens": 0, "output_tokens": 0}
				event(map[string]any{"type": "message_start", "message": map[string]any{"id": fmt.Sprintf("msg-%d", n), "model": "deepseek-flash", "usage": usage}})
				stop := "tool_use"
				usage["output_tokens"] = 55
				if n == 3 && !repeat {
					event(map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
					event(map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": rootActionResponse(domain.RootActionFinish, "Created verified.html.", "", "")}})
					stop = "end_turn"
				} else {
					content := "accepted"
					if n == 1 || repeat {
						usage["input_tokens"] = 128
						usage["cache_read_input_tokens"] = 256
						content = "NEVER-EXECUTE"
					}
					args := `{"version":"agent-code-tools.v1","action":"create","path":"verified.html","expected_sha256":"missing","content":"` + content + `"}`
					event(map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "tool_use", "name": "workspace_change", "id": fmt.Sprintf("edit-%d", n), "input": map[string]any{}}})
					event(map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "input_json_delta", "partial_json": args}})
				}
				event(map[string]any{"type": "content_block_stop", "index": 0})
				event(map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stop}, "usage": usage})
				event(map[string]any{"type": "message_stop"})
				return w.Result(), nil
			})
			svc := flashStreamThreadWithHandoff(t, st, st, run, fake, true)
			_, turnErr := svc.Execute(ctx, input)
			thread, err := st.GetThread(ctx, input.ThreadID)
			if err != nil {
				t.Fatal(err)
			}
			rounds, err := st.ListRunSupervisorToolRoundsPage(ctx, thread.LastRunID, 0, 24)
			if err != nil {
				t.Fatal(err)
			}
			events, err := st.ListRunEvents(ctx, thread.LastRunID)
			if err != nil {
				t.Fatal(err)
			}
			missed := 0
			for _, e := range events {
				if e.Type != "model.failed" {
					continue
				}
				missed++
				if !strings.Contains(e.PayloadJSON, `"usage_unknown":true`) || !strings.Contains(e.PayloadJSON, "input_tokens decreased") || strings.Contains(e.PayloadJSON, "NEVER-EXECUTE") {
					t.Fatal("missing safe diagnostic or unknown receipt")
				}
			}
			money, err := st.GetMonetaryUsage(ctx, thread.LastRunID)
			if err != nil {
				t.Fatal(err)
			}
			checkStreamReservations(t, events, money, missed)
			body, fileErr := os.ReadFile(target)
			if repeat {
				if turnErr == nil || missed != 3 || requests.Load() != 3 || len(rounds) > 0 || !os.IsNotExist(fileErr) {
					t.Fatalf("unbounded retry or effects: requests=%d missed=%d rounds=%d err=%v", requests.Load(), missed, len(rounds), turnErr)
				}
			} else if turnErr != nil || requests.Load() != 3 || missed != 1 || len(rounds) != 1 || len(rounds[0].Calls) != 1 || string(body) != "accepted" {
				t.Fatalf("retry did not dispatch exactly one new proposal: requests=%d missed=%d rounds=%d file=%v err=%v", requests.Load(), missed, len(rounds), fileErr, turnErr)
			}
		})
	}
}

// Every transport attempt owns a different reservation. A disputed receipt
// keeps that reservation's upper bound while a valid one pays metered usage.
func checkStreamReservations(t *testing.T, history []events.Event, usage domain.MonetaryUsage, disputed int) {
	t.Helper()
	var ordered []string
	reservations := map[string]int64{}
	settled := map[string]bool{}
	var total int64
	for _, event := range history {
		switch event.Type {
		case events.MonetaryBudgetReservedEvent, events.MonetaryBudgetSettledEvent:
		case events.MonetaryBudgetReleasedEvent:
			t.Fatal("dispatched request released independently of settlement")
		default:
			continue
		}
		var entry struct {
			Reserved int64  `json:"reserved_micros"`
			Settled  int64  `json:"settled_micros"`
			Released int64  `json:"released_micros"`
			Status   string `json:"pricing_status"`
		}
		if err := json.Unmarshal([]byte(event.PayloadJSON), &entry); err != nil {
			t.Fatal(err)
		}
		id := event.SubjectID
		if event.Type == events.MonetaryBudgetReservedEvent {
			if id == "" || entry.Reserved <= 0 || reservations[id] != 0 {
				t.Fatalf("invalid reservation %q", id)
			}
			reservations[id] = entry.Reserved
			ordered = append(ordered, id)
			continue
		}
		pos := slices.Index(ordered, id)
		if pos < 0 || settled[id] || entry.Released+entry.Settled != reservations[id] {
			t.Fatalf("unbalanced or duplicate settlement %q", id)
		}
		settled[id] = true
		total += entry.Settled
		if pos < disputed {
			if entry.Status != domain.MonetaryPricingUsageUnknown || entry.Released != 0 {
				t.Fatalf("disputed call %d lost its upper bound: %+v", pos, entry)
			}
		} else if entry.Status != domain.MonetaryPricingPriced || entry.Settled != 256+128/2+55*2 {
			t.Fatalf("normal call %d not metered separately: %+v", pos, entry)
		}
	}
	if len(ordered) != 3 || len(settled) != 3 || !usage.Tracked || usage.UnpricedCalls != int64(disputed) || usage.SettledMicros != total || usage.ReservedMicros != total+usage.ReleasedMicros {
		t.Fatalf("ledger mismatch: reserved=%d settled=%d usage=%+v", len(ordered), len(settled), usage)
	}
}
