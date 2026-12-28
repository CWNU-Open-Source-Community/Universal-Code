package runactivity

import (
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"strings"
	"testing"
)

func TestRateLimitTimelineSeparatesRetryFromStopped(t *testing.T) {
	p, err := Build("test", []events.Event{
		{RunID: "test", Sequence: 1, Type: events.ModelFailedEvent, Source: "model_gateway", PayloadJSON: `{"outcome":"rate_limited","retry_planned":true,"retry_after_millis":7000}`},
		{RunID: "test", Sequence: 2, Type: events.ThreadTurnFailedEvent, Source: "thread_turn", PayloadJSON: `{"error_code":"RESOURCE_EXHAUSTED","failure_stage":"provider_rate_limit","retry_after_millis":60000}`},
	}, false)
	if err != nil || len(p.Items) != 2 {
		t.Fatalf("items=%#v err=%v", p, err)
	}
	if !strings.Contains(p.Items[0].Title, "等待重试") || !strings.Contains(p.Items[0].Detail, "7s") || !strings.Contains(p.Items[1].Detail, "1m0s") || !strings.Contains(p.Items[1].Detail, "不会自动重试") {
		t.Fatal(p.Items)
	}
}
