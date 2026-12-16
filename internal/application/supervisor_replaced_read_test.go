package application

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

func replacedReadPair(t *testing.T) (domain.SupervisorToolCall, domain.SupervisorToolCall) {
	t.Helper()
	body := strings.Repeat("old-body", 5500)
	before, after := session.ContentSHA256(body), session.ContentSHA256("after")
	root, gen := strings.Repeat("c", 64), strings.Repeat("d", 64)
	makeCall := func(round int, tool, payload, stdout string) domain.SupervisorToolCall {
		c := segmentReceiptCall(t, round, 1, stdout)
		c.ToolName = tool
		c.PayloadJSON = payload
		data, err := marshalSupervisorToolResultEnvelope(supervisorToolResultEnvelope{Version: supervisorToolResultVersion, Tool: tool, Status: "completed", Stdout: stdout, Metadata: map[string]string{"workspace_id": "workspace", "root_fingerprint": root, "capability_generation": gen}})
		if err != nil {
			t.Fatal(err)
		}
		c.ResultJSON = string(data)
		return c
	}
	r := makeCall(1, "workspace_read", `{"version":"agent-code-tools.v1","path":"demo.txt"}`, `{"protocol_version":"agent-code-tools.v1","workspace_id":"workspace","root_fingerprint":"`+root+`","path":"demo.txt","encoding":"utf-8","newline":"none","content":"`+body+`","content_sha256":"`+before+`","start_line":1,"end_line":1,"total_lines":1,"total_bytes":44000,"redaction_count":0,"truncated":false}`)
	w := makeCall(2, "workspace_change", `{"version":"agent-code-tools.v1","action":"replace","path":"demo.txt","content":"after","expected_sha256":"`+before+`"}`, `{"version":"agent-code-tools.v1","status":"applied","edit_id":"edit-test","operation":"replace","file_written":true,"replayed":false,"review_required":false,"path":"demo.txt","original_sha256":"`+before+`","proposed_sha256":"`+after+`"}`)
	return r, w
}

func TestSupervisorReplacedReadOnlyAfterExactWrite(t *testing.T) {
	r, w := replacedReadPair(t)
	for _, tc := range []string{"valid", "authority", "approval", "failed", "replayed", "same batch", "scope", "generation", "workspace", "run", "attempt", "other path", "wrong hash", "stale input", "redacted", "reversed input order"} {
		t.Run(tc, func(t *testing.T) {
			read, write := r, w
			switch tc {
			case "authority":
				read.AuthorityJSON = `{"permission_revision":2}`
			case "approval":
				write.ResultJSON = strings.ReplaceAll(write.ResultJSON, `review_required\":false`, `review_required\":true`)
			case "failed":
				write.Status = domain.SupervisorToolFailed
			case "replayed":
				write.ResultJSON = strings.ReplaceAll(write.ResultJSON, `replayed\":false`, `replayed\":true`)
			case "same batch":
				write.Round = read.Round
			case "scope":
				write.ResultJSON = strings.ReplaceAll(write.ResultJSON, strings.Repeat("c", 64), strings.Repeat("b", 64))
			case "generation":
				write.ResultJSON = strings.ReplaceAll(write.ResultJSON, strings.Repeat("d", 64), strings.Repeat("b", 64))
			case "workspace":
				write.ResultJSON = strings.ReplaceAll(write.ResultJSON, `"workspace"`, `"another"`)
			case "run":
				write.RunID = "different"
			case "attempt":
				read.AttemptID = "different"
			case "other path":
				read.ResultJSON = strings.ReplaceAll(read.ResultJSON, "demo.txt", "unrelated.txt")
			case "wrong hash":
				write.ResultJSON = strings.ReplaceAll(write.ResultJSON, session.ContentSHA256(strings.Repeat("old-body", 5500)), strings.Repeat("a", 64))
			case "stale input":
				write.PayloadJSON = strings.ReplaceAll(write.PayloadJSON, "demo.txt", "elsewhere.txt")
			case "redacted":
				read.ResultJSON = strings.ReplaceAll(read.ResultJSON, `redaction_count\":0`, `redaction_count\":1`)
			case "reversed input order":
				if got := supervisorReplacedReads([]domain.SupervisorToolCall{write, read}); !got[1] || got[0] {
					t.Fatal(got)
				}
				return
			}
			got := supervisorReplacedReads([]domain.SupervisorToolCall{read, write})
			if got[0] != (tc == "valid") || got[1] {
				t.Fatal(got)
			}
		})
	}
}

func TestSupervisorSchedulingContextReplacedPageInMixedBatch(t *testing.T) {
	r, w := replacedReadPair(t)
	peer := segmentReceiptCall(t, 1, 2, `{"evidence":"keep"}`)
	rounds := []domain.SupervisorToolRound{{Calls: []domain.SupervisorToolCall{r, peer}}, {Calls: []domain.SupervisorToolCall{w}}}
	tools := []llm.ToolSpec{{Name: "history_read"}}
	request := llm.ChatRequest{Tools: tools}
	for _, round := range rounds {
		a, b := llm.Message{Role: "assistant"}, llm.Message{Role: "user"}
		for _, c := range round.Calls {
			a.ToolCalls = append(a.ToolCalls, llm.ToolCall{ID: c.CallID, Name: c.ToolName, Arguments: json.RawMessage(c.PayloadJSON)})
			content, err := supervisorToolContextResult(c)
			if err != nil {
				t.Fatal(err)
			}
			b.ToolResults = append(b.ToolResults, llm.ToolResult{ToolCallID: c.CallID, Content: content})
		}
		request.Messages = append(request.Messages, a, b)
	}
	const source = "old-body"
	boundary := supervisorSegmentBoundaryState{Reached: true, MaxRoundsReached: true}
	projected := supervisorSchedulingContext(request, boundary, rounds, "session")
	if len(projected.Messages) != 4 || !reflect.DeepEqual(projected.Messages[2:], request.Messages[2:]) || !reflect.DeepEqual(projected.Messages[0], request.Messages[0]) || !reflect.DeepEqual(projected.Messages[1].ToolResults[1], request.Messages[1].ToolResults[1]) {
		t.Fatal("changed another call or lost an adjacent pair")
	}
	text := projected.Messages[1].ToolResults[0].Content
	for _, k := range []string{"version_replaced_later", "content_omitted", domain.SupervisorToolResultReference(r).SourceID, session.ContentSHA256(r.ResultJSON), "demo.txt", "content_sha256"} {
		if !strings.Contains(text, k) {
			t.Fatalf("missing %s", k)
		}
	}
	if strings.Contains(text, source) || !strings.Contains(request.Messages[1].ToolResults[0].Content, source) {
		t.Fatal("incorrect projection or mutated source")
	}
	request.Messages[1].ToolResults[0].Content += " other evidence"
	if !reflect.DeepEqual(request, supervisorSchedulingContext(request, boundary, rounds, "session")) {
		t.Fatal("discarded unexpected result")
	}
	plan, err := minimalSupervisorBoundaryReceipt([]domain.SupervisorToolCall{r, w}, "session", "attempt")
	if err != nil {
		t.Fatal(err)
	}
	for _, recall := range []bool{false, true} {
		req := llm.ChatRequest{Messages: []llm.Message{toolBoundaryEvidenceMessage(plan.SessionID, plan.AttemptID, plan.Content)}}
		if recall {
			req.Tools = tools
		}
		fit, err := fitSupervisorBoundaryReceiptRequest(req, plan, 200000, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		got := fit.Metadata["context_boundary_receipt_content"]
		if strings.Contains(got, source) == recall || !strings.Contains(got, session.ContentSHA256(r.ResultJSON)) || !strings.Contains(got, "demo.txt") || strings.Contains(got, "version_replaced_later") != recall {
			t.Fatalf("stale-page projection (history_read=%t): bytes=%d", recall, len(got))
		}
		t.Logf("history_read=%t carried bytes=%d", recall, len(got))
	}
}
