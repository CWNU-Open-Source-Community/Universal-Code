package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/commandruntimeadapter"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/mcp"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runmutation"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func TestSupervisorToolBatchAndResultEventsAreAtomicAndReplayable(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "supervisor-tools.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	_, run := createStructuredToolTestRun(t, ctx, st, "supervisor tool persistence")
	if _, err := application.NewRunService(st).Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	turn, err := st.BeginSupervisorTurn(ctx, acquireTestRunExecutionLease(t, ctx, st, run.ID), "persist tools")
	if err != nil {
		t.Fatal(err)
	}
	secret := "s" + "k-" + strings.Repeat("q", 28)
	rawPayload := `{"title":"Provider","content":"token=` + secret + `"}`
	safePayload, err := toolgateway.NormalizeStructuredMemoryPayload(toolgateway.NoteCreateTool,
		json.RawMessage(rawPayload))
	if err != nil {
		t.Fatal(err)
	}
	operationKey := runmutation.SupervisorToolOperationKey(run.ID, turn.Checkpoint.NextTurn,
		"note_create", string(safePayload))
	callID, err := runmutation.SupervisorToolCallID(operationKey, 1)
	if err != nil {
		t.Fatal(err)
	}
	started := llm.ModelAttempt{
		Number: 1, TransportAttempt: 1, MaxAttempts: 3, Provider: "test", Model: "model",
	}
	if inserted, err := st.RecordSupervisorModelStarted(ctx, turn.Checkpoint, started); err != nil || !inserted {
		t.Fatalf("model start failed: inserted=%t err=%v", inserted, err)
	}
	completed := started
	completed.Outcome = llm.OutcomeSuccess
	response := llm.ChatResponse{
		Provider: "test", Model: "model", Usage: llm.Usage{InputTokens: 1, OutputTokens: 1, TotalTokens: 2},
		ToolCalls: []llm.ToolCall{{
			ID: callID, Name: "note_create", Arguments: json.RawMessage(rawPayload),
		}},
	}
	attribution := domain.AgentAttribution{AgentID: turn.Agent.ID,
		AgentAttemptID: turn.Checkpoint.AttemptID, Source: domain.AgentAttributionRecorded}
	if _, err := st.RecordSupervisorModelCompletedForAgent(ctx, turn.Checkpoint,
		completed, response, domain.AgentAttribution{AgentID: turn.Agent.ID,
			Source: domain.AgentAttributionOperatorRoot}); apperror.CodeOf(err) != apperror.CodeInvalidArgument {
		t.Fatalf("Supervisor accepted operator-root attribution: %v", err)
	}
	checkpoint, err := st.RecordSupervisorModelCompletedForAgent(ctx, turn.Checkpoint,
		completed, response, attribution)
	if err != nil {
		t.Fatal(err)
	}
	replayedCheckpoint, err := st.RecordSupervisorModelCompletedForAgent(ctx,
		turn.Checkpoint, completed, response, attribution)
	if err != nil || replayedCheckpoint != checkpoint {
		t.Fatalf("attributed model completion replay=%#v err=%v",
			replayedCheckpoint, err)
	}
	rounds, err := st.ListSupervisorToolRounds(ctx, checkpoint)
	if err != nil || len(rounds) != 1 || len(rounds[0].Calls) != 1 ||
		rounds[0].Calls[0].Status != domain.SupervisorToolPending ||
		rounds[0].Calls[0].AgentID != attribution.AgentID ||
		rounds[0].Calls[0].AgentAttemptID != attribution.AgentAttemptID ||
		rounds[0].Calls[0].AgentAttribution != attribution.Source ||
		rounds[0].Calls[0].StreamResponseID == "" || rounds[0].Calls[0].StreamItemID == "" ||
		rounds[0].Calls[0].StreamCallID == "" ||
		strings.Contains(rounds[0].Calls[0].PayloadJSON, secret) ||
		!strings.Contains(rounds[0].Calls[0].PayloadJSON, "[REDACTED:") {
		t.Fatalf("pending supervisor tool batch is unsafe: %#v err=%v", rounds, err)
	}
	if _, err := st.db.ExecContext(ctx, `UPDATE run_supervisor_tool_calls
		SET stream_call_id = 'changed' WHERE run_id = ? AND call_id = ?`, run.ID,
		rounds[0].Calls[0].CallID); err == nil {
		t.Fatal("SQLite allowed a reconciled stream identity to change")
	}
	result := domain.SupervisorToolResult{
		CallID: rounds[0].Calls[0].CallID, Status: domain.SupervisorToolCompleted,
		ResultJSON: `{"status":"completed"}`, CompletedAt: time.Now().UTC(),
	}
	if _, _, err := st.RecordSupervisorToolResult(ctx, checkpoint, result); apperror.CodeOf(apperror.Normalize(err)) != apperror.CodeFailedPrecondition {
		t.Fatalf("result without execution start error = %v", err)
	}
	if inserted, err := st.RecordSupervisorToolExecutionStarted(ctx, checkpoint,
		rounds[0].Calls[0].CallID); err != nil || !inserted {
		t.Fatalf("supervisor tool execution start failed: inserted=%t err=%v", inserted, err)
	}
	if inserted, err := st.RecordSupervisorToolExecutionStarted(ctx, checkpoint,
		rounds[0].Calls[0].CallID); err != nil || inserted {
		t.Fatalf("supervisor tool execution start replay failed: inserted=%t err=%v", inserted, err)
	}
	if _, err := st.db.ExecContext(ctx, `CREATE TRIGGER fail_supervisor_tool_result_event
		BEFORE INSERT ON run_events WHEN NEW.type = 'supervisor.tool_result_recorded'
		BEGIN SELECT RAISE(ABORT, 'injected supervisor tool result event failure'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.RecordSupervisorToolResult(ctx, checkpoint, result); err == nil {
		t.Fatal("expected supervisor tool result event failure")
	}
	rounds, err = st.ListSupervisorToolRounds(ctx, checkpoint)
	if err != nil || rounds[0].Calls[0].Status != domain.SupervisorToolPending || rounds[0].Complete() {
		t.Fatalf("failed result event did not roll back call state: %#v err=%v", rounds, err)
	}
	if _, err := st.db.ExecContext(ctx, `DROP TRIGGER fail_supervisor_tool_result_event`); err != nil {
		t.Fatal(err)
	}
	stored, replayed, err := st.RecordSupervisorToolResult(ctx, checkpoint, result)
	if err != nil || replayed || stored.Status != domain.SupervisorToolCompleted {
		t.Fatalf("supervisor tool result did not commit: %#v replayed=%t err=%v", stored, replayed, err)
	}
	if inserted, err := st.RecordSupervisorToolExecutionStarted(ctx, checkpoint,
		rounds[0].Calls[0].CallID); err != nil || inserted {
		t.Fatalf("completed execution start replay failed: inserted=%t err=%v", inserted, err)
	}
	if _, replayed, err := st.RecordSupervisorToolResult(ctx, checkpoint, result); err != nil || !replayed {
		t.Fatalf("supervisor tool result replay was not idempotent: replayed=%t err=%v", replayed, err)
	}
	rounds, err = st.ListSupervisorToolRounds(ctx, checkpoint)
	if err != nil || !rounds[0].Complete() {
		t.Fatalf("supervisor tool round was not completed: %#v err=%v", rounds, err)
	}
	history, err := st.ListRunSupervisorToolRoundsPage(ctx, run.ID, 0, 1)
	if err != nil || len(history) != 1 || len(history[0].Calls) != 1 ||
		history[0].AttemptID != rounds[0].AttemptID || history[0].Calls[0].CallID != result.CallID ||
		!history[0].Complete() {
		t.Fatalf("historical supervisor tool round page is inconsistent: %#v err=%v", history, err)
	}
	emptyHistory, err := st.ListRunSupervisorToolRoundsPage(ctx, run.ID, 1, 1)
	if err != nil || len(emptyHistory) != 0 {
		t.Fatalf("historical supervisor tool round offset is inconsistent: %#v err=%v", emptyHistory, err)
	}
	eventList, err := st.ListRunEvents(ctx, run.ID)
	if err != nil || countRunEventType(eventList, events.SupervisorToolBatchEvent) != 1 ||
		countRunEventType(eventList, events.SupervisorToolExecutionStartedEvent) != 1 ||
		countRunEventType(eventList, events.SupervisorToolExecutionCompletedEvent) != 1 ||
		countRunEventType(eventList, events.SupervisorToolResultEvent) != 1 ||
		countRunEventType(eventList, events.SupervisorToolCompleteEvent) != 1 {
		t.Fatalf("supervisor tool event stream is inconsistent: %#v err=%v", eventList, err)
	}
}

func TestSupervisorAgentCodeAuthorityIsDurableAndRequired(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "supervisor-agent-code.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	mission, run := createStructuredToolTestRun(t, ctx, st, "durable agent code authority")
	if _, err := application.NewRunService(st).Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	turn, err := st.BeginSupervisorTurn(ctx,
		acquireTestRunExecutionLease(t, ctx, st, run.ID), "inspect workspace")
	if err != nil {
		t.Fatal(err)
	}
	permission, err := st.GetRunExecutionPermission(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	scope := toolgateway.AgentCodeCapabilityContext{RunID: run.ID, MissionID: mission.ID,
		RootAgentID: turn.Agent.ID, WorkspaceID: mission.WorkspaceID,
		RootFingerprint: strings.Repeat("c", 64), Surface: turn.Mode.Surface,
		Phase: turn.Mode.Phase, Role: turn.Agent.Role, Profile: turn.Agent.Profile,
		PermissionMode: permission.Mode, ModeRevision: turn.Mode.Revision,
		PermissionRevision: permission.Revision}
	authority, err := toolgateway.NewAgentCodeCallAuthority(scope, run.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	authorityJSON, err := toolgateway.EncodeAgentCodeCallAuthority(authority)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := toolgateway.NormalizeAgentCodePayload(toolgateway.WorkspaceListTool,
		json.RawMessage(`{"version":"agent-code-tools.v1","path":".","limit":20}`))
	if err != nil {
		t.Fatal(err)
	}
	operationKey := runmutation.SupervisorToolOperationKey(run.ID,
		turn.Checkpoint.NextTurn, string(toolgateway.WorkspaceListTool), string(payload))
	callID, err := runmutation.SupervisorToolCallID(operationKey, 1)
	if err != nil {
		t.Fatal(err)
	}
	attempt := llm.ModelAttempt{Number: 1, TransportAttempt: 1, MaxAttempts: 1,
		Provider: "test", Model: "model"}
	if inserted, err := st.RecordSupervisorModelStarted(ctx, turn.Checkpoint, attempt); err != nil || !inserted {
		t.Fatalf("start model attempt: inserted=%t err=%v", inserted, err)
	}
	attempt.Outcome = llm.OutcomeSuccess
	checkpoint, err := st.RecordSupervisorModelCompleted(ctx, turn.Checkpoint, attempt,
		llm.ChatResponse{Provider: "test", Model: "model",
			Usage: llm.Usage{InputTokens: 1, OutputTokens: 1, TotalTokens: 2},
			ToolCalls: []llm.ToolCall{{ID: callID, Name: string(toolgateway.WorkspaceListTool),
				Arguments: payload, Authority: authorityJSON}}})
	if err != nil {
		t.Fatal(err)
	}
	rounds, err := st.ListSupervisorToolRounds(ctx, checkpoint)
	if err != nil || len(rounds) != 1 || len(rounds[0].Calls) != 1 ||
		rounds[0].Calls[0].AuthorityJSON != string(authorityJSON) {
		t.Fatalf("authority was not durable: %#v err=%v", rounds, err)
	}

	secondOperationKey := runmutation.SupervisorToolOperationKey(run.ID,
		checkpoint.NextTurn, string(toolgateway.WorkspaceReadTool),
		`{"version":"agent-code-tools.v1","path":"README.md","start_line":1,"end_line":1}`)
	secondID, _ := runmutation.SupervisorToolCallID(secondOperationKey, 2)
	if _, err := normalizeSupervisorToolCallsForStore([]llm.ToolCall{{ID: secondID,
		Name:      string(toolgateway.WorkspaceReadTool),
		Arguments: json.RawMessage(`{"version":"agent-code-tools.v1","path":"README.md","start_line":1,"end_line":1}`)}},
		run.ID, checkpoint.NextTurn, 2); err == nil {
		t.Fatal("agent code call without Go-issued authority was persisted")
	}
}

func TestSupervisorCodeIntelAuthorityIsDurableCanonicalAndRunBound(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "supervisor-code-intel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	mission, run := createStructuredToolTestRun(t, ctx, st, "durable code intel authority")
	if _, err := application.NewRunService(st).Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	turn, err := st.BeginSupervisorTurn(ctx,
		acquireTestRunExecutionLease(t, ctx, st, run.ID), "inspect code hover")
	if err != nil {
		t.Fatal(err)
	}
	permission, err := st.GetRunExecutionPermission(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	scope := toolgateway.AgentCodeCapabilityContext{RunID: run.ID, MissionID: mission.ID,
		RootAgentID: turn.Agent.ID, WorkspaceID: mission.WorkspaceID,
		RootFingerprint: strings.Repeat("c", 64), Surface: turn.Mode.Surface,
		Phase: turn.Mode.Phase, Role: turn.Agent.Role, Profile: turn.Agent.Profile,
		PermissionMode: permission.Mode, ModeRevision: turn.Mode.Revision,
		PermissionRevision: permission.Revision}
	authority, err := toolgateway.NewAgentCodeCallAuthority(scope, run.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	canonicalAuthority, err := toolgateway.EncodeAgentCodeCallAuthority(authority)
	if err != nil {
		t.Fatal(err)
	}
	authorityInput, err := json.MarshalIndent(authority, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	otherScope := scope
	otherScope.RunID = "run-code-intel-other"
	otherAuthority, err := toolgateway.NewAgentCodeCallAuthority(otherScope, run.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	otherAuthorityJSON, err := toolgateway.EncodeAgentCodeCallAuthority(otherAuthority)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := toolgateway.NormalizeSupervisorToolPayload(toolgateway.CodeHoverTool,
		mustStructuredPayload(t, toolgateway.CodeIntelPayload{
			Version: toolgateway.CodeIntelProtocolVersion, ServerID: "gopls",
			ServerGeneration: strings.Repeat("a", 64), CapabilityFingerprint: strings.Repeat("b", 64),
			Path: "main.go", Line: 1, Character: 2, Limit: 20,
		}))
	if err != nil {
		t.Fatal(err)
	}
	operationKey := runmutation.SupervisorToolOperationKey(run.ID,
		turn.Checkpoint.NextTurn, string(toolgateway.CodeHoverTool), string(payload))
	callID, err := runmutation.SupervisorToolCallID(operationKey, 1)
	if err != nil {
		t.Fatal(err)
	}
	attempt := llm.ModelAttempt{Number: 1, TransportAttempt: 1, MaxAttempts: 1,
		Provider: "test", Model: "model"}
	if inserted, err := st.RecordSupervisorModelStarted(ctx, turn.Checkpoint, attempt); err != nil || !inserted {
		t.Fatalf("start model attempt: inserted=%t err=%v", inserted, err)
	}
	attempt.Outcome = llm.OutcomeSuccess
	response := llm.ChatResponse{Provider: "test", Model: "model",
		Usage:     llm.Usage{InputTokens: 1, OutputTokens: 1, TotalTokens: 2},
		ToolCalls: []llm.ToolCall{{ID: callID, Name: string(toolgateway.CodeHoverTool), Arguments: payload}}}
	for _, rejected := range []struct {
		name      string
		authority json.RawMessage
	}{{name: "missing"}, {name: "another Run", authority: otherAuthorityJSON}} {
		response.ToolCalls[0].Authority = rejected.authority
		if _, err := st.RecordSupervisorModelCompleted(ctx, turn.Checkpoint, attempt, response); apperror.CodeOf(err) != apperror.CodeInvalidArgument {
			t.Fatalf("code hover with %s authority was accepted: %v", rejected.name, err)
		}
		if rounds, err := st.ListSupervisorToolRounds(ctx, turn.Checkpoint); err != nil || len(rounds) != 0 {
			t.Fatalf("rejected authority left durable calls: %#v err=%v", rounds, err)
		}
	}
	response.ToolCalls[0].Authority = authorityInput
	checkpoint, err := st.RecordSupervisorModelCompleted(ctx, turn.Checkpoint, attempt, response)
	if err != nil {
		t.Fatalf("code hover with exact Go-issued authority was rejected: %v", err)
	}
	rounds, err := st.ListSupervisorToolRounds(ctx, checkpoint)
	if err != nil || len(rounds) != 1 || len(rounds[0].Calls) != 1 ||
		rounds[0].Calls[0].ToolName != string(toolgateway.CodeHoverTool) ||
		rounds[0].Calls[0].CallID != callID || rounds[0].Calls[0].PayloadJSON != string(payload) ||
		rounds[0].Calls[0].AuthorityJSON != string(canonicalAuthority) {
		t.Fatalf("code hover authority and intent were not durable and canonical: %#v err=%v", rounds, err)
	}
}

func TestSupervisorCommandRuntimeAuthorityIsCanonicalAndRequired(t *testing.T) {
	runID := "run-command-runtime-authority"
	payload, err := toolgateway.NormalizeSupervisorToolPayload(
		toolgateway.CommandRuntimeTool,
		json.RawMessage(`{"version":"command-runtime.v2","action":"list"}`))
	if err != nil {
		t.Fatal(err)
	}
	operationKey := runmutation.SupervisorToolOperationKey(runID, 1,
		string(toolgateway.CommandRuntimeTool), string(payload))
	callID, err := runmutation.SupervisorToolCallID(operationKey, 1)
	if err != nil {
		t.Fatal(err)
	}
	identity := commandruntimeadapter.SandboxedWorkspace(
		"local_windows_sandbox", "windows-local-sandbox.v1", strings.Repeat("a", 64))
	authority, err := commandruntimeadapter.EncodeAuthority(
		commandruntimeadapter.NewAuthority(runID, identity))
	if err != nil {
		t.Fatal(err)
	}
	call := llm.ToolCall{ID: callID, Name: string(toolgateway.CommandRuntimeTool),
		Arguments: payload, Authority: authority}
	normalized, err := normalizeSupervisorToolCallsForStore(
		[]llm.ToolCall{call}, runID, 1, 1)
	if err != nil || len(normalized) != 1 ||
		string(normalized[0].Authority) != string(authority) {
		t.Fatalf("exact adapter authority was not canonical: %#v err=%v", normalized, err)
	}
	call.Authority = nil
	if _, err := normalizeSupervisorToolCallsForStore(
		[]llm.ToolCall{call}, runID, 1, 1); err == nil {
		t.Fatal("command runtime call without Go-issued adapter authority was persisted")
	}
	wrongAuthority, err := commandruntimeadapter.EncodeAuthority(
		commandruntimeadapter.NewAuthority("run-command-runtime-other", identity))
	if err != nil {
		t.Fatal(err)
	}
	call.Authority = wrongAuthority
	if _, err := normalizeSupervisorToolCallsForStore(
		[]llm.ToolCall{call}, runID, 1, 1); err == nil {
		t.Fatal("command runtime authority for another Run was persisted")
	}
}

func TestSupervisorBrowserActionAuthorityIsCanonicalRequiredAndAdvertised(t *testing.T) {
	runID := "run-browser-action-authority"
	scope := toolgateway.BrowserActionCapabilityContext{
		RunID: runID, MissionID: "mission-browser-action-authority",
		SessionID: "session-browser-action-authority", RootAgentID: "agent-browser-root",
		WorkspaceID: "workspace-browser-action-authority",
		Surface:     domain.ExecutionSurfaceCode, Phase: domain.ExecutionPhaseDeliver,
		Role: domain.AgentRoleRoot, Profile: domain.ProfileCode,
		PermissionMode: domain.RunExecutionPermissionFullAccess, ModeRevision: 3,
		PermissionSnapshotID: "permission-browser-action", PermissionRevision: 4,
		PermissionActivation: 5, RunAuthorizationFence: 6,
		FullCDPSessionID:            "full-cdp-browser-action",
		BrowserPermissionSnapshotID: "browser-permission-action",
		BrowserPermissionRevision:   7,
		TargetOrigin:                "http://127.0.0.1:18080",
		Ready:                       true, RuntimeAvailable: true,
	}
	authority, err := toolgateway.NewBrowserActionCallAuthority(scope)
	if err != nil {
		t.Fatal(err)
	}
	canonicalAuthority, err := toolgateway.EncodeBrowserActionCallAuthority(authority)
	if err != nil {
		t.Fatal(err)
	}
	payloads := map[toolgateway.ToolName]string{
		toolgateway.BrowserStatusTool:     `{"version":"browser_status.v1"}`,
		toolgateway.BrowserNavigateTool:   `{"version":"browser_navigate.v1","url":"http://127.0.0.1:18080/report"}`,
		toolgateway.BrowserSnapshotTool:   `{"version":"browser_snapshot.v1"}`,
		toolgateway.BrowserClickTool:      `{"version":"browser_click.v1","selector":"#submit"}`,
		toolgateway.BrowserTypeTool:       `{"version":"browser_type.v1","selector":"#search","value":"bounded input"}`,
		toolgateway.BrowserScreenshotTool: `{"version":"browser_screenshot.v1"}`,
	}
	for _, name := range toolgateway.BrowserActionToolNames() {
		t.Run(string(name), func(t *testing.T) {
			payload, payloadErr := toolgateway.NormalizeSupervisorToolPayload(name,
				json.RawMessage(payloads[name]))
			if payloadErr != nil {
				t.Fatal(payloadErr)
			}
			operationKey := runmutation.SupervisorToolOperationKey(runID, 1,
				string(name), string(payload))
			callID, callErr := runmutation.SupervisorToolCallID(operationKey, 1)
			if callErr != nil {
				t.Fatal(callErr)
			}
			nonCanonicalAuthority := append(json.RawMessage(" \n"), canonicalAuthority...)
			normalized, normalizeErr := normalizeSupervisorToolCallsForStore([]llm.ToolCall{{
				ID: callID, Name: string(name), Arguments: payload,
				Authority: nonCanonicalAuthority,
			}}, runID, 1, 1)
			if normalizeErr != nil || len(normalized) != 1 ||
				string(normalized[0].Authority) != string(canonicalAuthority) {
				t.Fatalf("browser authority was not canonical: %#v err=%v", normalized, normalizeErr)
			}
		})
	}

	payload, err := toolgateway.NormalizeSupervisorToolPayload(toolgateway.BrowserStatusTool,
		json.RawMessage(payloads[toolgateway.BrowserStatusTool]))
	if err != nil {
		t.Fatal(err)
	}
	operationKey := runmutation.SupervisorToolOperationKey(runID, 1,
		string(toolgateway.BrowserStatusTool), string(payload))
	callID, err := runmutation.SupervisorToolCallID(operationKey, 1)
	if err != nil {
		t.Fatal(err)
	}
	call := llm.ToolCall{ID: callID, Name: string(toolgateway.BrowserStatusTool), Arguments: payload}
	if _, err := normalizeSupervisorToolCallsForStore([]llm.ToolCall{call}, runID, 1, 1); err == nil {
		t.Fatal("browser action without Go-issued authority was persisted")
	}
	wrongScope := scope
	wrongScope.RunID = "run-browser-action-other"
	wrongAuthority, err := toolgateway.NewBrowserActionCallAuthority(wrongScope)
	if err != nil {
		t.Fatal(err)
	}
	call.Authority, err = toolgateway.EncodeBrowserActionCallAuthority(wrongAuthority)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := normalizeSupervisorToolCallsForStore([]llm.ToolCall{call}, runID, 1, 1); err == nil {
		t.Fatal("browser action authority for another Run was persisted")
	}
}

func TestSupervisorMCPAuthorityIsCanonicalRequiredAndRunBound(t *testing.T) {
	runID := "run-mcp-authority"
	payload, err := toolgateway.NormalizeSupervisorToolPayload(toolgateway.MCPToolCallTool,
		json.RawMessage(`{"version":"mcp-client.v1","server_id":"docs","tool_name":"lookup","capability_fingerprint":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","arguments":{"query":"status"}}`))
	if err != nil {
		t.Fatal(err)
	}
	operationKey := runmutation.SupervisorToolOperationKey(runID, 1,
		string(toolgateway.MCPToolCallTool), string(payload))
	callID, err := runmutation.SupervisorToolCallID(operationKey, 1)
	if err != nil {
		t.Fatal(err)
	}
	authority := mcp.SupervisorCallAuthority{Version: mcp.SupervisorCallAuthorityVersion,
		RunID: runID, MissionID: "mission-mcp-authority", WorkspaceID: "workspace-mcp-authority",
		PermissionSnapshotID: "permission-mcp-authority", PermissionRevision: 2,
		PermissionMode:       domain.RunExecutionPermissionFullAccess,
		PermissionGeneration: 3, RunAuthorizationFence: 4}
	canonical, err := mcp.EncodeSupervisorCallAuthority(authority)
	if err != nil {
		t.Fatal(err)
	}
	call := llm.ToolCall{ID: callID, Name: string(toolgateway.MCPToolCallTool), Arguments: payload,
		Authority: append(json.RawMessage(" \n"), canonical...)}
	normalized, err := normalizeSupervisorToolCallsForStore([]llm.ToolCall{call}, runID, 1, 1)
	if err != nil || len(normalized) != 1 || string(normalized[0].Authority) != string(canonical) {
		t.Fatalf("MCP authority was not canonical: %#v err=%v", normalized, err)
	}
	for name, raw := range map[string]json.RawMessage{
		"missing":   nil,
		"malformed": json.RawMessage(`{"version":1}`),
	} {
		t.Run(name, func(t *testing.T) {
			call.Authority = raw
			if _, err := normalizeSupervisorToolCallsForStore(
				[]llm.ToolCall{call}, runID, 1, 1); err == nil {
				t.Fatalf("%s MCP authority was persisted", name)
			}
		})
	}
	wrong := authority
	wrong.RunID = "run-mcp-other"
	call.Authority, err = mcp.EncodeSupervisorCallAuthority(wrong)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := normalizeSupervisorToolCallsForStore(
		[]llm.ToolCall{call}, runID, 1, 1); err == nil {
		t.Fatal("MCP authority for another Run was persisted")
	}
}

func TestConcurrentSupervisorToolResultReplayConvergesAcrossStores(t *testing.T) {
	path := filepath.Join(t.TempDir(), "supervisor-tool-result-concurrency.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	ctx := context.Background()
	_, run := createStructuredToolTestRun(t, ctx, st, "concurrent supervisor tool result")
	if _, err := application.NewRunService(st).Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	turn, err := st.BeginSupervisorTurn(ctx, acquireTestRunExecutionLease(t, ctx, st, run.ID), "persist one concurrent result")
	if err != nil {
		t.Fatal(err)
	}
	payload, err := toolgateway.NormalizeStructuredMemoryPayload(toolgateway.WorkItemCreateTool,
		json.RawMessage(`{"title":"Convergent result"}`))
	if err != nil {
		t.Fatal(err)
	}
	operationKey := runmutation.SupervisorToolOperationKey(run.ID, turn.Checkpoint.NextTurn,
		string(toolgateway.WorkItemCreateTool), string(payload))
	callID, err := runmutation.SupervisorToolCallID(operationKey, 1)
	if err != nil {
		t.Fatal(err)
	}
	attempt := llm.ModelAttempt{
		Number: 1, TransportAttempt: 1, MaxAttempts: 3, Provider: "test", Model: "model",
	}
	if inserted, err := st.RecordSupervisorModelStarted(ctx, turn.Checkpoint, attempt); err != nil || !inserted {
		t.Fatalf("model start failed: inserted=%t err=%v", inserted, err)
	}
	attempt.Outcome = llm.OutcomeSuccess
	checkpoint, err := st.RecordSupervisorModelCompleted(ctx, turn.Checkpoint, attempt, llm.ChatResponse{
		Provider: "test", Model: "model", Usage: llm.Usage{InputTokens: 1, OutputTokens: 1, TotalTokens: 2},
		ToolCalls: []llm.ToolCall{{ID: callID, Name: string(toolgateway.WorkItemCreateTool), Arguments: payload}},
	})
	if err != nil {
		t.Fatal(err)
	}
	result := domain.SupervisorToolResult{
		CallID: callID, Status: domain.SupervisorToolCompleted,
		ResultJSON: `{"status":"completed"}`, CompletedAt: time.Now().UTC(),
	}
	if inserted, err := st.RecordSupervisorToolExecutionStarted(ctx, checkpoint,
		callID); err != nil || !inserted {
		t.Fatalf("supervisor tool execution start failed: inserted=%t err=%v", inserted, err)
	}
	type recordResult struct {
		replayed bool
		err      error
	}
	results := make(chan recordResult, 2)
	stores := []*SQLiteStore{st, other}
	var ready sync.WaitGroup
	ready.Add(len(stores))
	start := make(chan struct{})
	for _, current := range stores {
		current := current
		go func() {
			ready.Done()
			<-start
			_, replayed, err := current.RecordSupervisorToolResult(ctx, checkpoint, result)
			results <- recordResult{replayed: replayed, err: err}
		}()
	}
	ready.Wait()
	close(start)
	replayed := 0
	for range stores {
		outcome := <-results
		if outcome.err != nil {
			t.Fatalf("concurrent result recording failed: %v", outcome.err)
		}
		if outcome.replayed {
			replayed++
		}
	}
	if replayed != 1 {
		t.Fatalf("expected exactly one durable result replay, got %d", replayed)
	}
	rounds, err := st.ListSupervisorToolRounds(ctx, checkpoint)
	if err != nil || len(rounds) != 1 || !rounds[0].Complete() {
		t.Fatalf("concurrent result did not complete one round: %#v err=%v", rounds, err)
	}
	eventList, err := st.ListRunEvents(ctx, run.ID)
	if err != nil || countRunEventType(eventList, events.SupervisorToolResultEvent) != 1 ||
		countRunEventType(eventList, events.SupervisorToolExecutionStartedEvent) != 1 ||
		countRunEventType(eventList, events.SupervisorToolExecutionCompletedEvent) != 1 ||
		countRunEventType(eventList, events.SupervisorToolCompleteEvent) != 1 {
		t.Fatalf("concurrent result duplicated events: %#v err=%v", eventList, err)
	}
}

func TestSupervisorToolBatchStoreRejectsUnknownPayloadFieldsBeforePersistence(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "supervisor-tool-strict-store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	_, run := createStructuredToolTestRun(t, ctx, st, "strict supervisor tool Store boundary")
	if _, err := application.NewRunService(st).Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	turn, err := st.BeginSupervisorTurn(ctx, acquireTestRunExecutionLease(t, ctx, st, run.ID), "reject unknown tool fields")
	if err != nil {
		t.Fatal(err)
	}
	attempt := llm.ModelAttempt{
		Number: 1, TransportAttempt: 1, MaxAttempts: 3, Provider: "test", Model: "model",
	}
	if inserted, err := st.RecordSupervisorModelStarted(ctx, turn.Checkpoint, attempt); err != nil || !inserted {
		t.Fatalf("model start failed: inserted=%t err=%v", inserted, err)
	}
	attempt.Outcome = llm.OutcomeSuccess
	_, err = st.RecordSupervisorModelCompleted(ctx, turn.Checkpoint, attempt, llm.ChatResponse{
		Provider: "test", Model: "model", Usage: llm.Usage{InputTokens: 1, OutputTokens: 1, TotalTokens: 2},
		ToolCalls: []llm.ToolCall{{
			ID: "untrusted-provider-id", Name: string(toolgateway.NoteCreateTool),
			Arguments: json.RawMessage(`{"title":"Strict","content":"memory","unknown":true}`),
		}},
	})
	if apperror.CodeOf(err) != apperror.CodeInvalidArgument {
		t.Fatalf("unknown field crossed the Store boundary: code=%s err=%v", apperror.CodeOf(err), err)
	}
	rounds, listErr := st.ListSupervisorToolRounds(ctx, turn.Checkpoint)
	if listErr != nil || len(rounds) != 0 {
		t.Fatalf("rejected payload created a tool round: %#v err=%v", rounds, listErr)
	}
	eventList, listErr := st.ListRunEvents(ctx, run.ID)
	if listErr != nil || countRunEventType(eventList, events.ModelCompletedEvent) != 0 ||
		countRunEventType(eventList, events.SupervisorToolBatchEvent) != 0 {
		t.Fatalf("rejected payload left terminal events: %#v err=%v", eventList, listErr)
	}
	checkpoint, found, getErr := st.GetSupervisorCheckpoint(ctx, run.ID)
	if getErr != nil || !found || checkpoint.TotalTokens != 0 || checkpoint.Phase != domain.SupervisorTurnStarted {
		t.Fatalf("rejected payload changed the checkpoint: %#v found=%t err=%v", checkpoint, found, getErr)
	}
}

func TestSQLiteUpgradesSchemaV15ToSupervisorToolLoopWithoutLosingStructuredNote(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v15.db")
	st := openHistoricalTestDatabase(t, filepath.Join(t.TempDir(), "seed.db"), 177)

	ctx := context.Background()
	_, run := createStructuredToolTestRun(t, ctx, st, "preserve v15")
	note, err := application.NewNoteService(st).Create(ctx, application.CreateNoteRequest{
		RunID: run.ID, Title: "Preserved", Content: "v15 note",
	})
	if err != nil {
		t.Fatal(err)
	}
	st = historicalTestDatabaseFromSeed(t, st, path, 15)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	loaded, err := st.GetNote(ctx, note.ID)
	if err != nil || loaded.Content != "v15 note" {
		t.Fatalf("v15 Note was not preserved: %#v err=%v", loaded, err)
	}
	version, err := st.SchemaVersion(ctx)
	if err != nil || version != LatestSchemaVersion {
		t.Fatalf("v15 database did not upgrade to latest: version=%d err=%v", version, err)
	}
}
