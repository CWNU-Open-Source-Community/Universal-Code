package application

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func TestSupervisorGroupedReceiptPreservesEveryFittedRow(t *testing.T) {
	calls := actualBoundaryCalls(t)
	for i := len(calls) - 2; i < len(calls); i++ {
		calls[i].Turn++
		calls[i].AttemptID = "second-attempt"
	}
	plan, err := minimalSupervisorBoundaryReceipt(calls, "session", "attempt")
	if err != nil {
		t.Fatal(err)
	}
	before, _ := json.Marshal(plan)
	const capacity = 200000
	plain, baseline, err := supervisorBoundaryReceiptContentAndTokens(plan, capacity, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	plan.groupAfterFit = true
	compact, cost, err := supervisorBoundaryReceiptContentAndTokens(plan, capacity, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(compact, supervisorBoundaryReceiptPrefix+groupedReceiptHint) || cost >= baseline || cost != supervisorBoundaryReceiptTokens(plan, compact) ||
		boundaryCompleteContracts(t, compact, calls) != 3 || !reflect.DeepEqual(retainedBoundaryFileEffects(plain), retainedBoundaryFileEffects(compact)) {
		t.Fatal("fitted view did not conserve cost, historical effects or complete approval contracts")
	}
	t.Logf("boundary: %d -> %d bytes, %d -> %d estimated tokens", len(plain), len(compact), baseline, cost)
	rows := strings.Split(strings.TrimPrefix(compact, supervisorBoundaryReceiptPrefix+groupedReceiptHint), "\n")
	want := strings.Split(strings.TrimPrefix(plain, supervisorBoundaryReceiptPrefix), "\n")
	if len(rows) != len(want) {
		t.Fatal("lost receipts")
	}
	var previous map[string]any
	headers := 0
	for i, line := range rows {
		if i >= len(calls) {
			if line != want[i] {
				t.Fatal("coverage changed")
			}
			continue
		}
		var got, original map[string]any
		if json.Unmarshal([]byte(line), &got) != nil || json.Unmarshal([]byte(want[i]), &original) != nil {
			t.Fatal("invalid receipt")
		}
		if got["run_id"] != nil {
			headers++
		}
		for _, k := range []string{"run_id", "turn", "attempt_id"} {
			if _, has := got[k]; !has {
				got[k] = previous[k]
			}
		}
		got["result_sha256"] = got["original_result"].(map[string]any)["expected_sha256"]
		if !reflect.DeepEqual(got, original) {
			t.Fatalf("receipt %d could not be restored", i)
		}
		previous = got
	}
	plan.groupAfterFit = false
	after, _ := json.Marshal(plan)
	if headers != 2 || string(after) != string(before) {
		t.Fatal("lost turn identity or mutated stored evidence")
	}
}

func TestSupervisorGroupedReceiptRejectsAmbiguity(t *testing.T) {
	plan, err := minimalSupervisorBoundaryReceipt(actualBoundaryCalls(t), "session", "attempt")
	if err != nil {
		t.Fatal(err)
	}
	folded := plan
	folded.SummaryLines = []string{"omitted"}
	if groupedBoundaryView(folded, plan.Entries) != "" {
		t.Fatal("folded receipts must keep their own coverage")
	}
	plan.Entries[0]["result_sha256"] = "different"
	if groupedBoundaryView(plan, plan.Entries) != "" {
		t.Fatal("absorbed conflicting digest")
	}
	if supervisorPublicToolHistory([]llm.Message{{Role: "assistant", Replay: &llm.ProviderReplay{}}}) {
		t.Fatal("opaque replay should retain prior history")
	}
}
