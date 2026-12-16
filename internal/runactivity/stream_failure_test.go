package runactivity

import (
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
)

func TestModelReplayLimitActivity(t *testing.T) {
	checkModelFailureActivity(t, "replay_limit", "1 MiB")
}

func TestModelPaymentRequiredActivity(t *testing.T) {
	checkModelFailureActivity(t, "payment_required", "HTTP 402")
}

func checkModelFailureActivity(t *testing.T, stage, want string) {
	t.Helper()
	turn := event(1, events.ThreadTurnFailedEvent, `{"error_code":"FAILED_PRECONDITION","failure_stage":"`+stage+`","reason":"private-detail"}`, time.Now().UTC())
	approval := event(1, events.RunExecutionHandoffCompletedEvent, `{"requested_by":"approval_continuation","status":"failed","error_code":"failed_precondition","failure_stage":"`+stage+`","reason":"private-detail"}`, time.Now().UTC())
	approval.Source = "run_execution_handoff"
	for _, e := range []events.Event{turn, approval} {
		p, err := Build("run-1", []events.Event{e}, false)
		if err != nil || len(p.Items) != 1 {
			t.Fatalf("missing failure item: %v", err)
		}
		item := p.Items[0]
		if item.Status != "failed" || !strings.Contains(item.Detail, want) || strings.Contains(item.Detail, "private-detail") ||
			strings.Contains(item.Title, "审批") != (e.Type == events.RunExecutionHandoffCompletedEvent) {
			t.Fatalf("wrong failure detail: %s", item.Detail)
		}
	}
}
