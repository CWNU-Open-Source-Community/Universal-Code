package application

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func TestWorkspaceReadFeedbackUsesObservedLinesNotCallCounts(t *testing.T) {
	initial := recordedWorkspacePages(t)[2]
	alter := func(from, to int, changes map[string]any) domain.SupervisorToolCall {
		copy := initial
		copy.CallID += "-later"
		var e supervisorToolResultEnvelope
		_ = json.Unmarshal([]byte(copy.ResultJSON), &e)
		var page map[string]any
		_ = json.Unmarshal([]byte(e.Stdout), &page)
		lines := strings.Split(page["content"].(string), "\n")
		page["content"] = strings.Join(lines[from-1:to], "\n")
		page["start_line"], page["end_line"] = from, to
		for key, value := range changes {
			page[key] = value
			if text, ok := value.(string); ok {
				e.Metadata[key] = text
			}
		}
		body, _ := json.Marshal(page)
		e.Stdout = string(body)
		raw, err := marshalSupervisorToolResultEnvelope(e)
		if err != nil {
			t.Fatal(err)
		}
		copy.ResultJSON = string(raw)
		return copy
	}
	for _, tc := range []struct {
		name     string
		call     domain.SupervisorToolCall
		repeated int
	}{
		{"exact_read", alter(1, 60, nil), 1},
		{"subset_read", alter(1, 10, nil), 1},
		{"nested_read", alter(20, 40, nil), 1},
		{"changed_file", alter(1, 10, map[string]any{"content_sha256": strings.Repeat("d", 64)}), 0},
		{"other_workspace", alter(1, 10, map[string]any{"workspace_id": "other"}), 0},
		{"other_root", alter(1, 10, map[string]any{"root_fingerprint": strings.Repeat("e", 64)}), 0},
		{"different_body", alter(1, 1, map[string]any{"content": "different observed line"}), 0},
		{"redacted_body", alter(1, 10, map[string]any{"redaction_count": 1}), 0},
		{"incomplete_page", alter(1, 10, map[string]any{"content": "one line only"}), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := tc.call.ResultJSON
			rounds := []domain.SupervisorToolRound{{Calls: []domain.SupervisorToolCall{tc.call}}}
			if got := repeatedWorkspaceReadCount([]domain.SupervisorToolCall{initial}, rounds); got != tc.repeated {
				t.Fatalf("repeats=%d want=%d", got, tc.repeated)
			}
			if tc.call.ResultJSON != before {
				t.Fatal("feedback mutated the sealed receipt")
			}
		})
	}
	// A genuine newly seen part is progress even with the same file hash.
	first, next := alter(1, 10, nil), alter(8, 20, nil)
	if repeatedWorkspaceReadCount([]domain.SupervisorToolCall{first}, []domain.SupervisorToolRound{{Calls: []domain.SupervisorToolCall{next}}}) != 0 {
		t.Fatal("new visible lines were treated as a duplicate")
	}
	for _, status := range []domain.SupervisorToolCallStatus{domain.SupervisorToolPending, domain.SupervisorToolFailed, domain.SupervisorToolDenied, domain.SupervisorToolCallStatus("not_dispatched")} {
		invalid := initial
		invalid.Status = status
		if repeatedWorkspaceReadCount([]domain.SupervisorToolCall{initial}, []domain.SupervisorToolRound{{Calls: []domain.SupervisorToolCall{invalid}}}) != 0 {
			t.Fatalf("%s counted as an observation", status)
		}
	}
}

func TestWorkspaceReadFeedbackPreservesNativePairsAndBoundary(t *testing.T) {
	calls := recordedWorkspacePages(t)
	rounds := []domain.SupervisorToolRound{{Calls: []domain.SupervisorToolCall{calls[1], calls[1]}}}
	request := llm.ChatRequest{
		Tools: []llm.ToolSpec{{Name: "workspace_read"}},
		Messages: []llm.Message{
			{Role: "assistant", Replay: new(llm.ProviderReplay), ToolCalls: []llm.ToolCall{{ID: "one", Name: "workspace_read"}}},
			{Role: "user", ToolResults: []llm.ToolResult{{ToolCallID: "one", Content: "public test result"}}},
		},
	}
	s := &AgentRunner{}
	feedback, err := s.workspaceReadFeedback(t.Context(), domain.SupervisorCheckpoint{}, true, rounds)
	if err != nil {
		t.Fatal(err)
	}
	for _, transport := range []string{llm.HarnessTransportAnthropicMessages, llm.HarnessTransportOpenAIChatCompletions,
		llm.HarnessTransportOpenAIResponses, llm.HarnessTransportOllamaChat, llm.HarnessTransportProviderContract} {
		t.Run(transport, func(t *testing.T) {
			request.Metadata = map[string]string{"harness_transport": transport}
			got := supervisorRuntimeFacts(request, llm.DefaultContextWindow(), 0, 0, nil, feedback)
			wantCount, wantRole := 3, "system"
			if transport == llm.HarnessTransportAnthropicMessages {
				wantCount, wantRole = 2, "user"
			}
			if len(got.Messages) != wantCount || got.Messages[wantCount-1].Role != wantRole ||
				!strings.Contains(got.Messages[wantCount-1].Content, "1 workspace_read") {
				t.Fatal("read feedback changed the tool conversation boundary")
			}
			if !reflect.DeepEqual(got.Tools, request.Tools) || !reflect.DeepEqual(got.Messages[0], request.Messages[0]) ||
				got.Messages[0].Replay != request.Messages[0].Replay || !reflect.DeepEqual(got.Messages[1].ToolResults, request.Messages[1].ToolResults) ||
				request.Messages[1].Content != "" {
				t.Fatal("advice changed native replay, tool result bytes or tools")
			}
		})
	}
	request.Tools = nil
	feedback, err = s.workspaceReadFeedback(t.Context(), domain.SupervisorCheckpoint{}, false, rounds)
	got := supervisorRuntimeFacts(request, llm.DefaultContextWindow(), 0, 0, nil, feedback)
	if err != nil || !reflect.DeepEqual(request, got) {
		t.Fatal("tool-free boundary was given conflicting tool advice")
	}
}

func TestSupervisorProjectsOnlyChangedStandardCodeStateAfterTools(t *testing.T) {
	machine := &standardCodeSupervisorTurn{snapshot: domain.StandardCodeSupervisorSnapshot{State: domain.StandardCodeSupervisorInspect, Version: 1}}
	machine.initialStateRole = supervisorHostStateRole(llm.HarnessTransportAnthropicMessages)
	machine.initialStateText = machine.runtimeState()
	messages := supervisorInitialStandardCodeState([]llm.Message{
		{Role: "system", Content: machine.Guidance()}, {Role: "user", Content: "Read the example."},
	}, machine)
	if len(messages) != 3 || !strings.Contains(messages[2].Content, machine.initialStateText) || messages[2].Role != "user" || messages[1].Content != "Read the example." {
		t.Fatal("the starting state is not bound to the original input")
	}
	request := llm.ChatRequest{Metadata: map[string]string{"harness_transport": llm.HarnessTransportAnthropicMessages},
		Messages: append(messages, llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "one", Name: "workspace_read"}}},
			llm.Message{Role: "user", ToolResults: []llm.ToolResult{{ToolCallID: "one", Content: "first line"}}})}
	if got := supervisorRuntimeFacts(request, llm.DefaultContextWindow(), 0, 1, machine, ""); !reflect.DeepEqual(got, request) {
		t.Fatal("an unchanged Standard Code state added a request-local item")
	}
	machine.snapshot.Version = 2
	machine.snapshot.CommandsUsed++
	got := supervisorRuntimeFacts(request, llm.DefaultContextWindow(), 0, 1, machine, "")
	last := len(got.Messages) - 1
	if machine.Guidance() != messages[0].Content || !reflect.DeepEqual(got.Messages[:last], request.Messages[:last]) ||
		!strings.Contains(got.Messages[last].Content, machine.runtimeState()) || !reflect.DeepEqual(got.Messages[last].ToolResults, request.Messages[last].ToolResults) {
		t.Fatal("the changed state replaced instructions, changed a result, or failed to reach the current step")
	}
}

func TestWorkspaceReadFeedbackOnlyForLatestRepeats(t *testing.T) {
	calls := recordedWorkspacePages(t)
	runner := &AgentRunner{}
	var rounds []domain.SupervisorToolRound
	for i, call := range []domain.SupervisorToolCall{calls[0], calls[0], calls[1], calls[0], {ToolName: "run_tests", Status: domain.SupervisorToolCompleted}} {
		rounds = append(rounds, domain.SupervisorToolRound{Calls: []domain.SupervisorToolCall{call}})
		feedback, err := runner.workspaceReadFeedback(t.Context(), domain.SupervisorCheckpoint{}, true, rounds)
		if err != nil {
			t.Fatal(err)
		}
		if i == 1 || i == 3 {
			if !strings.Contains(feedback, "1 workspace_read") || !strings.Contains(feedback, "content_from") {
				t.Fatalf("batch %d lost the current advisory: %q", i+1, feedback)
			}
		} else if feedback != "" {
			t.Fatalf("batch %d repeated stale advice", i+1)
		}
	}
}

func TestRepeatedPatchConflictFeedback(t *testing.T) {
	var standalone supervisorSegmentContinuation
	patch := toolgateway.WorkspaceChangePayload{
		Version: toolgateway.AgentCodeRegistryVersion, Action: "propose_patch", Path: "private.txt", ExpectedSHA256: strings.Repeat("a", 64),
		Replacements: []toolgateway.WorkspaceReplacement{
			{OldText: "private-a", NewText: "private-b", ExpectedOccurrences: 1},
			{OldText: "private-b", NewText: "private-c", ExpectedOccurrences: 1},
		},
	}
	conflict := func(round int, source string) domain.SupervisorToolCall {
		t.Helper()
		_, err := applyWorkspaceReplacements(source, patch.Replacements)
		if apperror.CodeOf(err) != apperror.CodeConflict {
			t.Fatal("expected an atomic patch conflict")
		}
		c := segmentReceiptCall(t, round, 1, "")
		c.ToolName, c.Status, c.ErrorCode = "workspace_change", domain.SupervisorToolFailed, string(apperror.CodeConflict)
		c.PayloadJSON = stringMustMarshal(patch)
		c.AuthorityJSON = `{"workspace_id":"same","permission_revision":1}`
		c.ResultJSON = stringMustMarshal(map[string]string{
			"version": supervisorToolResultVersion, "tool": c.ToolName, "status": string(c.Status), "code": c.ErrorCode,
			"message": err.Error() + " private diagnostic",
		})
		return c
	}
	const source = "private-a private-b"
	first, latest := conflict(1, source), conflict(3, source)
	read := segmentReceiptCall(t, 2, 1, "")
	read.ToolName = "workspace_read"
	rounds := []domain.SupervisorToolRound{coverageTestRound(t, 1, first), coverageTestRound(t, 2, read), coverageTestRound(t, 3, latest)}
	before := stringMustMarshal(rounds)
	got := standalone.repeatedPatchConflictFeedback(rounds)
	if !strings.Contains(got, "edit 2") || !strings.Contains(got, "through edit 1 if it stands alone") ||
		!strings.Contains(got, "re-read the failing anchor and current hash") || strings.Contains(got, "private") || stringMustMarshal(rounds) != before {
		t.Fatalf("missing, unsafe or mutating retry hint: %q", got)
	}
	initial := []domain.SupervisorToolRound{coverageTestRound(t, 1, conflict(1, "")), coverageTestRound(t, 2, conflict(2, ""))}
	if got := standalone.repeatedPatchConflictFeedback(initial); !strings.Contains(got, "edit 1") || !strings.Contains(got, "re-read") || strings.Contains(got, "prefix") {
		t.Fatalf("first anchor has no matched prefix: %q", got)
	}
	if standalone.repeatedPatchConflictFeedback(rounds[1:]) != "" || standalone.repeatedPatchConflictFeedback(rounds[:2]) != "" ||
		standalone.repeatedPatchConflictFeedback([]domain.SupervisorToolRound{coverageTestRound(t, 1, first, latest)}) != "" {
		t.Fatal("an invisible, stale or same-batch failure triggered a retry hint")
	}
	var carried supervisorSegmentContinuation
	carried.lastConflict.observe(&first)
	carried.lastConflict.observe(&read)
	if carried.repeatedPatchConflictFeedback(rounds[1:]) != "" {
		t.Fatal("dropped prefix still influenced retry advice")
	}
	carried.messages = []llm.Message{{Role: "user", Content: "continued"}}
	if carried.repeatedPatchConflictFeedback(rounds[1:]) != got {
		t.Fatal("read-only calls broke the carried conflict pair")
	}
	for name, change := range map[string]func(*domain.SupervisorToolCall){
		"file": func(c *domain.SupervisorToolCall) {
			c.PayloadJSON = strings.Replace(c.PayloadJSON, "private.txt", "other.txt", 1)
		},
		"hash": func(c *domain.SupervisorToolCall) {
			c.PayloadJSON = strings.Replace(c.PayloadJSON, patch.ExpectedSHA256, strings.Repeat("b", 64), 1)
		},
		"edit": func(c *domain.SupervisorToolCall) {
			c.PayloadJSON = strings.Replace(c.PayloadJSON, "private-c", "other", 1)
		},
		"authority": func(c *domain.SupervisorToolCall) {
			c.AuthorityJSON = `{"workspace_id":"same","permission_revision":2}`
		},
		"attempt": func(c *domain.SupervisorToolCall) { c.AttemptID = "other" },
		"agent":   func(c *domain.SupervisorToolCall) { c.AgentID = "another" },
		"replay":  func(c *domain.SupervisorToolCall) { c.CallID = first.CallID },
		"success": func(c *domain.SupervisorToolCall) { c.Status = domain.SupervisorToolCompleted },
		"denied":  func(c *domain.SupervisorToolCall) { c.Status = domain.SupervisorToolDenied },
		"other conflict": func(c *domain.SupervisorToolCall) {
			c.ResultJSON = strings.Replace(c.ResultJSON, "workspace patch replacement", "workspace patch source changed", 1)
		},
		"wrong count": func(c *domain.SupervisorToolCall) {
			c.ResultJSON = strings.Replace(c.ResultJSON, "expected 1", "expected 7", 1)
		},
		"noncanonical": func(c *domain.SupervisorToolCall) { c.PayloadJSON += " " },
	} {
		t.Run(name, func(t *testing.T) {
			pair := []domain.SupervisorToolRound{coverageTestRound(t, 1, first), coverageTestRound(t, 3, latest)}
			change(&pair[1].Calls[0])
			if got := standalone.repeatedPatchConflictFeedback(pair); got != "" {
				t.Fatalf("different or invalid retry: %q", got)
			}
			// Only the verified cross-segment case spans distinct attempts.
			if name != "attempt" && carried.repeatedPatchConflictFeedback(pair[1:]) != "" {
				t.Fatal("unrelated carried conflict influenced a new edit")
			}
			if name == "other conflict" || name == "wrong count" || name == "noncanonical" {
				change(&pair[0].Calls[0])
				if got := standalone.repeatedPatchConflictFeedback(pair); got != "" {
					t.Fatalf("matching invalid pair: %q", got)
				}
			}
		})
	}
	rounds[1].Calls[0].ToolName = "workspace_apply"
	carried.lastConflict.observe(&rounds[1].Calls[0])
	if carried.repeatedPatchConflictFeedback(rounds[2:]) != "" {
		t.Fatal("carried a conflict across an intervening write")
	}
	if got := standalone.repeatedPatchConflictFeedback(rounds); got != "" {
		t.Fatalf("intervening write ignored: %q", got)
	}
}
