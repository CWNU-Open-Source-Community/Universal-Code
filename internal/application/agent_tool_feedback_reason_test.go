package application

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func feedbackToolSpec(t *testing.T, name toolgateway.ToolName) llm.ToolSpec {
	t.Helper()
	d, ok := toolgateway.SupervisorToolDefinition(name)
	if !ok {
		t.Fatal("missing registered tool", name)
	}
	return llm.ToolSpec{Name: string(name), Parameters: d.InputSchema}
}

func TestSupervisorToolFeedbackReasonIdentifiesRejectedMember(t *testing.T) {
	offered := []llm.ToolSpec{feedbackToolSpec(t, toolgateway.NoteCreateTool)}
	for _, tc := range []struct {
		name, tool, args, want string
	}{
		{"missing", "note_create", `{"title":"private-title"}`, "Missing required field content"},
		{"type", "note_create", `{"title":42,"content":"private-content"}`, "title must be a string"},
		{"extra", "note_create", `{"title":"private-title","content":"private-note","private-key":1}`, "outside the offered schema"},
		{"duplicate", "note_create", `{"title":"private-sibling","content":"private-data"}`, "duplicate"},
		{"unknown", "private_tool_name", `{"private-key":"private-value"}`, "unknown or unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := []llm.ToolCall{
				{ID: "private-sibling", Name: "note_create", Arguments: json.RawMessage(`{"title":"private-sibling","content":"private-data"}`)},
				{ID: "private-id", Name: tc.tool, Arguments: json.RawMessage(tc.args)},
			}
			prepared, err := prepareSupervisorToolCalls(calls, "run", 1, 1, domain.ExecutionSurfaceCode,
				domain.ExecutionPhaseDeliver, domain.RunExecutionPermissionAsk, false, false)
			var rejected *supervisorToolCallRejection
			if len(prepared) != 0 || !errors.As(err, &rejected) || rejected.index != 1 {
				t.Fatalf("wrong preparation rejection: %v", err)
			}
			diagnostic := llm.NewToolRequestRejection(calls, offered)
			reason := supervisorToolFeedbackReason(calls, offered, diagnostic, fmt.Errorf("private-error: %w", err))
			if !strings.Contains(reason, "No tools in this batch were executed") || !strings.Contains(reason, "Call 2") ||
				!strings.Contains(reason, tc.want) || strings.Contains(reason, "private") ||
				strings.Contains(reason, "note_create") != (tc.tool == "note_create") {
				t.Fatalf("unsafe or unhelpful feedback: %q", reason)
			}
		})
	}
}

func TestSupervisorToolFeedbackReasonNeverQuotesInputOrDynamicKeys(t *testing.T) {
	for _, tc := range []struct {
		name       toolgateway.ToolName
		args, want string
	}{
		{toolgateway.WorkspaceReadTool, `{"version":"agent-code-tools.v1","path":"private/path","start_line":"one","end_line":9}`, "start_line must be an integer"},
		{toolgateway.WorkspaceReadTool, `{"version":"agent-code-tools.v1","path":"private/path","start_line":3,"end_line":2003}`, "separate calls in one response"},
		{toolgateway.WorkspaceChangeTool, `{"version":"agent-code-tools.v1","action":"propose_patch","path":"private/path","expected_sha256":"missing","replacements":[{"old_text":"private-before","new_text":"private-after"}]}`, "whole-file content_sha256"},
		{toolgateway.WorkspaceChangeTool, `{"version":"agent-code-tools.v1","action":"propose_patch","path":"private/path","expected_sha256":"missing","content":"private-body"}`, "omit content"},
		{toolgateway.WorkspaceChangeTool, `{"version":"agent-code-tools.v1","action":"propose_patch","path":"private/path","replacements":[]}`, "1 to 64 ordered replacements"},
		{toolgateway.WorkspaceGrepTool, `{"version":"agent-code-tools.v1","query":"private","pattern":"**","limit":1,"case_sensitive":1}`, "case_sensitive must be a boolean"},
		{toolgateway.WorkspaceChangeTool, `{"version":"agent-code-tools.v1","action":"create","expected_sha256":"missing","path":"private/path","content":"API_TOKEN=private-credential-value"}`, "secret-like"},
	} {
		offered := []llm.ToolSpec{feedbackToolSpec(t, tc.name)}
		calls := []llm.ToolCall{{ID: "private-id", Name: string(tc.name), Arguments: json.RawMessage(tc.args)}}
		_, err := toolgateway.NormalizeSupervisorToolPayload(tc.name, calls[0].Arguments)
		if err == nil {
			t.Fatal("invalid arguments accepted", tc.name)
		}
		reason := supervisorToolFeedbackReason(calls, offered, llm.NewToolRequestRejection(calls, offered), rejectSupervisorToolCall(0, err))
		if strings.Contains(reason, "private") || strings.Contains(reason, "API_TOKEN") || !strings.Contains(reason, tc.want) {
			t.Fatalf("unsafe or missing field hint for %s: %q", tc.name, reason)
		}
	}
	offered := []llm.ToolSpec{{Name: "note_create", Parameters: json.RawMessage(`{"required":["private-key"]}`)}}
	calls := []llm.ToolCall{{ID: "private-id", Name: "note_create", Arguments: json.RawMessage(`{}`)}}
	reason := supervisorToolFeedbackReason(calls, offered, nil, errors.New("private error"))
	if strings.Contains(reason, "private") || !strings.Contains(reason, "schema") {
		t.Fatalf("dynamic schema exposed an untrusted field name: %q", reason)
	}
}

func TestSupervisorToolFeedbackReasonManagedBrowserActions(t *testing.T) {
	for _, tc := range []struct {
		name toolgateway.ToolName
		want string
	}{
		{toolgateway.BrowserKeyTool, "Enter, Tab, Escape"},
		{toolgateway.BrowserClickTool, "latest snapshot_id"},
	} {
		d, ok := toolgateway.AgentBrowserToolDefinition(tc.name)
		if !ok {
			t.Fatal(tc.name)
		}
		call := llm.ToolCall{Name: string(tc.name), Arguments: json.RawMessage(`{"key":"private-key", "element_ref":"private-ref"}`)}
		reason := func(schema json.RawMessage) string {
			spec := llm.ToolSpec{Name: call.Name, Parameters: schema}
			return supervisorToolFeedbackReason([]llm.ToolCall{call}, []llm.ToolSpec{spec}, nil, errors.New("private-error"))
		}
		got := reason(d.InputSchema)
		if !strings.Contains(got, tc.want) || !strings.Contains(got, ".v2") || strings.Contains(got, "private") ||
			(tc.name == toolgateway.BrowserKeyTool && !strings.Contains(got, "Space requires a focused offline workspace preview")) {
			t.Fatalf("missing safe repair advice for %s: %s", tc.name, got)
		}
		foreign := reason(json.RawMessage(`{"properties":{"key":{"enum":["private"]}}}`))
		if strings.Contains(foreign, tc.want) || strings.Contains(foreign, "private") || strings.Contains(foreign, ".v2") {
			t.Fatalf("used managed advice or untrusted schema: %s", foreign)
		}
	}
}

func TestSupervisorToolFeedbackReasonRunCodeUsesOfferedAlternatives(t *testing.T) {
	run := feedbackToolSpec(t, toolgateway.RunCodeTool)
	change := feedbackToolSpec(t, toolgateway.WorkspaceChangeTool)
	args := json.RawMessage(`{"code":"private-program-` + strings.Repeat("界", 5500) + `"}`)
	calls := []llm.ToolCall{{ID: "private-id", Name: run.Name, Arguments: args}}
	_, err := toolgateway.NormalizeSupervisorToolPayload(toolgateway.RunCodeTool, args)
	if err == nil {
		t.Fatal("oversized UTF-8 program accepted")
	}
	for _, offered := range [][]llm.ToolSpec{{run}, {run, change}} {
		diagnostic := llm.NewToolRequestRejection(calls, offered)
		reason := supervisorToolFeedbackReason(calls, offered, diagnostic, rejectSupervisorToolCall(0, err))
		if strings.Contains(reason, "private") || !strings.Contains(reason, "16384 UTF-8 bytes") ||
			!strings.Contains(reason, "read-only") || !strings.Contains(reason, "run_code") {
			t.Fatalf("unsafe or missing source limit: %q", reason)
		}
		for _, text := range []string{"workspace_change", "action='create'", "expected_sha256='missing'", fmt.Sprintf("%d UTF-8 bytes", toolgateway.MaxFileWritePayloadBytes)} {
			if strings.Contains(reason, text) != (len(offered) == 2) {
				t.Fatalf("write guidance does not match the offer: %q", reason)
			}
		}
	}
}

func TestSupervisorToolFeedbackReasonRespectsVersionAndBatchBoundaries(t *testing.T) {
	d, _ := toolgateway.AgentBrowserToolDefinition(toolgateway.BrowserSnapshotTool)
	offered := []llm.ToolSpec{{Name: string(d.Name), Parameters: d.InputSchema}}
	calls := []llm.ToolCall{{ID: "private-id", Name: string(d.Name), Arguments: json.RawMessage(`{"version":"private-version"}`)}}
	diagnostic := llm.NewToolRequestRejection(calls, offered)
	unsafe := errors.New(strings.Repeat("private-error ignored ", 1000))
	reason := supervisorToolFeedbackReason(calls, offered, diagnostic, rejectSupervisorToolCall(0, unsafe))
	if strings.Contains(reason, "private") || !strings.Contains(reason, `version="browser_snapshot.v2"`) ||
		utf8.RuneCountInString(reason) > domain.MaxSupervisorToolFeedbackReasonChars {
		t.Fatalf("wrong version hint: %q", reason)
	}
	tooMany := make([]llm.ToolCall, domain.MaxSupervisorToolCallsPerRound+1)
	reason = supervisorToolFeedbackReason(tooMany, offered, diagnostic, rejectSupervisorToolCall(-1, unsafe))
	if strings.Contains(reason, "browser_snapshot") || strings.Contains(reason, "private") ||
		!strings.Contains(reason, fmt.Sprintf("%d calls", domain.MaxSupervisorToolCallsPerRound)) {
		t.Fatalf("stale or missing batch feedback: %q", reason)
	}
}

func TestSpecialistToolFeedbackReasonUsesCurrentChildCatalog(t *testing.T) {
	var offered []llm.ToolSpec
	for _, def := range toolgateway.SpecialistNativeToolDefinitions(true) {
		offered = append(offered, llm.ToolSpec{Name: string(def.Name), Parameters: def.InputSchema})
	}
	for _, tc := range []struct{ name, args, want string }{
		{domain.SpecialistResultReadName, `{}`, "call_id"},
		{"git_commit", `{"message":42}`, "message must be a string"},
		{"verify", `{"private-key":"private-path"}`, "outside the offered schema"},
		{"workspace_change", `{"version":"agent-code-tools.v1","action":"create","expected_sha256":"missing","content":"private"}`, "Missing required field path"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := []llm.ToolCall{{ID: "private-id", Name: tc.name, Arguments: json.RawMessage(tc.args)}}
			_, err := toolgateway.NormalizeSpecialistNativePayload(tc.name, calls[0].Arguments)
			if err == nil {
				t.Fatal("invalid child arguments accepted")
			}
			failure := &domain.SpecialistToolRejection{Index: 0, Err: fmt.Errorf("private-error: %w", err)}
			reason := specialistToolFeedbackReason(calls, offered, llm.NewToolRequestRejection(calls, offered), failure)
			if !strings.Contains(reason, tc.name) || !strings.Contains(reason, tc.want) ||
				strings.Contains(reason, "unavailable") || strings.Contains(reason, "private") {
				t.Fatalf("wrong child feedback: %q", reason)
			}
			if reason := specialistToolFeedbackReason(calls, nil, nil, failure); strings.Contains(reason, tc.name) ||
				!strings.Contains(reason, "unavailable") {
				t.Fatalf("unoffered child tool disclosed: %q", reason)
			}
		})
	}
}

func TestSpecialistToolFeedbackReasonLimitsAndUntrustedNames(t *testing.T) {
	calls := make([]llm.ToolCall, domain.MaxSpecialistToolCalls+1)
	failure := &domain.SpecialistToolRejection{Index: -1, Err: errors.New("private-error")}
	reason := specialistToolFeedbackReason(calls, nil, nil, failure)
	if !strings.Contains(reason, fmt.Sprintf("%d calls", domain.MaxSpecialistToolCalls)) || strings.Contains(reason, "private") {
		t.Fatalf("incorrect child batch limit: %q", reason)
	}
	// Borrow a registered schema to trigger version feedback for an unknown
	// name. The host must suppress the entire misleading correction.
	calls = []llm.ToolCall{{ID: "private-id", Name: "private_tool", Arguments: json.RawMessage(`{}`)}}
	snapshot, _ := toolgateway.AgentBrowserToolDefinition(toolgateway.BrowserSnapshotTool)
	offered := []llm.ToolSpec{{Name: "private_tool", Parameters: snapshot.InputSchema}}
	diagnostic := llm.NewToolRequestRejection(calls, offered)
	if !strings.Contains(diagnostic.VersionRepairFeedback(), "private_tool") {
		t.Fatal("fixture did not trigger an untrusted version hint")
	}
	failure.Index = 0
	reason = specialistToolFeedbackReason(calls, offered, diagnostic, failure)
	if strings.Contains(reason, "private") || strings.Contains(reason, "browser_snapshot") || !strings.Contains(reason, "unknown or unavailable") {
		t.Fatalf("unknown child tool disclosed: %q", reason)
	}
}
