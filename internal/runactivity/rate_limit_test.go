package runactivity

import (
	"fmt"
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

func TestBudgetFailureRequiresSealedOriginAndMatchingCode(t *testing.T) {
	for _, tc := range []struct{ source, code, stage, title string }{
		{"thread_turn", "RESOURCE_EXHAUSTED", "run_turn_limit", "已达到任务轮数上限"},
		{"thread_turn", "RESOURCE_EXHAUSTED", "run_token_limit", "已达到任务 Token 上限"},
		{"thread_turn", "RESOURCE_EXHAUSTED", "run_tool_call_limit", "已达到任务工具调用次数上限"},
		{"thread_turn", "DEADLINE_EXCEEDED", "run_time_limit", "已达到任务执行时限"},
		{"thread_turn", "RESOURCE_EXHAUSTED", "", "本轮执行失败"},
		{"thread_turn", "RESOURCE_EXHAUSTED", "run_time_limit", "本轮执行失败"},
		{"model_gateway", "RESOURCE_EXHAUSTED", "run_turn_limit", "本轮执行失败"},
	} {
		p, err := Build("test", []events.Event{{RunID: "test", Sequence: 1, Type: events.ThreadTurnFailedEvent, Source: tc.source, PayloadJSON: fmt.Sprintf(`{"error_code":%q,"failure_stage":%q,"reason":"run_turn_limit"}`, tc.code, tc.stage)}}, false)
		if err != nil || len(p.Items) != 1 || p.Items[0].Status != "failed" || p.Items[0].Title != tc.title {
			t.Fatalf("source=%s code=%s stage=%s items=%#v err=%v", tc.source, tc.code, tc.stage, p.Items, err)
		}
	}
}
