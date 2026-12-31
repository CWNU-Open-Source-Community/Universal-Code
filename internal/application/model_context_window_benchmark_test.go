package application

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

// Local request-planning fixtures only. No provider or tool is invoked.
func benchmarkPlanningContext(turns int) (llm.ChatRequest, llm.ContextWindow, modelContextLayout) {
	request := llm.ChatRequest{MaxTokens: 256, Messages: []llm.Message{{Role: "system", Content: "Read the notes and report on the current project."}}}
	for i := 0; i < turns; i++ {
		id := fmt.Sprintf("call-%d", i)
		request.Messages = append(request.Messages,
			llm.Message{Role: "user", Content: fmt.Sprintf("请检查第 %d 条记录，解释原因。", i)},
			llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: id, Name: "read_note", Arguments: json.RawMessage(fmt.Sprintf(`{"index":%d}`, i))}}},
			llm.Message{Role: "user", ToolResults: []llm.ToolResult{{ToolCallID: id, Content: strings.Repeat("The note contains a reproducible build observation. 编译结果相同。\n", 32)}}},
			llm.Message{Role: "assistant", Content: "Both measurements agree; the note has been preserved for comparison."})
	}
	request.Tools = []llm.ToolSpec{{Name: "read_note", Description: "Read a single project note by index.", Parameters: json.RawMessage(`{"type":"object","properties":{"index":{"type":"integer"}}}`)}}
	layout := modelContextLayout{HistoryStart: 1, HistoryCount: len(request.Messages) - 1}
	request.Messages = append(request.Messages, llm.Message{Role: "user", Content: "总结上述记录。"})
	window := llm.ContextWindow{ProtocolVersion: llm.ContextWindowProtocolVersion, WindowTokens: 131072, SafetyMarginTokens: 128, DefaultOutputTokens: 256, MaxOutputTokens: 512, Source: "test"}
	return request, window, layout
}

func BenchmarkRequestContextPlanning(b *testing.B) {
	for _, tc := range []struct {
		name            string
		turns, inputCap int
	}{{"empty_history", 0, 65536}, {"32_turns", 32, 65536}, {"32_turns_trimmed", 32, 24000}} {
		request, window, layout := benchmarkPlanningContext(tc.turns)
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, _, err := constrainRequestToModelWindow(request, window, layout, tc.inputCap); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// These estimates and omission counts were recorded on the unmodified
// 26d6dd53 planner. Keep the complete request decision at the same budget
// boundary, including the metadata, original order and retained messages.
func TestRequestContextPlanningBudgetEquivalence(t *testing.T) {
	for _, tc := range []struct {
		turns, cap, estimate, omitted int
		insufficient                  bool
	}{
		{0, 83, 84, 0, true}, {0, 84, 84, 0, false},
		{1, 0, 84, 4, true}, {1, 100, 84, 4, false},
		{1, 1294, 1250, 1, false}, {1, 1295, 1295, 0, false},
		{32, 0, 84, 128, true}, {32, 100, 84, 128, false},
		{32, 24000, 23117, 51, false}, {32, 38835, 38791, 1, false},
		{32, 38836, 38836, 0, false}, {32, 38837, 38836, 0, false},
	} {
		t.Run(fmt.Sprintf("%d_turns_%d_cap", tc.turns, tc.cap), func(t *testing.T) {
			request, window, layout := benchmarkPlanningContext(tc.turns)
			bounded, plan, err := constrainRequestToModelWindow(request, window, layout, tc.cap)
			if plan.EstimatedInput != tc.estimate || plan.HistoryOmitted != tc.omitted {
				t.Fatalf("changed request budget: estimate=%d omitted=%d, want %d/%d", plan.EstimatedInput, plan.HistoryOmitted, tc.estimate, tc.omitted)
			}
			if tc.insufficient {
				if apperror.CodeOf(err) != apperror.CodeResourceExhausted || len(bounded.Messages) != 0 {
					t.Fatalf("expected resource exhaustion without a bounded request, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			retained := append([]llm.Message(nil), request.Messages[:layout.HistoryStart]...)
			retained = append(retained, request.Messages[layout.HistoryStart+tc.omitted:]...)
			if !reflect.DeepEqual(bounded.Messages, retained) ||
				!reflect.DeepEqual(bounded.Tools, request.Tools) ||
				bounded.MaxTokens != request.MaxTokens ||
				bounded.Metadata["context_input_estimate"] != fmt.Sprint(tc.estimate) ||
				bounded.Metadata["context_history_omitted"] != fmt.Sprint(tc.omitted) {
				t.Fatal("request content, metadata or ordering changed")
			}
		})
	}
}
