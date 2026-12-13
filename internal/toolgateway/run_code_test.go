package toolgateway

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

func TestWorkspaceProgramSDKAndIsolation(t *testing.T) {
	calls := 0
	read := func(name ToolName, args json.RawMessage) (json.RawMessage, error) {
		calls++
		if name != WorkspaceGlobTool || string(args) != `{"pattern":"*.go"}` {
			t.Fatalf("unexpected host call %s(%s)", name, args)
		}
		return json.RawMessage(`{"paths":["a.go"]}`), nil
	}
	result, err := runWorkspaceProgram(t.Context(), `
		const found = await tools.workspace_glob({pattern:"*.go"});
		let imported = false;
		try { await import("node:fs"); imported = true; } catch (_) {}
		return [found.paths[0], typeof fetch, typeof process, typeof require, typeof tools.workspace_change,
		        typeof tools.run_code, typeof WebSocket, typeof Deno, imported, Object.keys(tools).length];`, read)
	if err != nil || calls != 1 || string(result) != `["a.go","undefined","undefined","undefined","undefined","undefined","undefined","undefined",false,4]` {
		t.Fatalf("isolated SDK result=%s reads=%d err=%v", result, calls, err)
	}
}

func TestWorkspaceProgramResourceBounds(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		code         apperror.Code
	}{
		{"loop", "while (true) {}", apperror.CodeDeadlineExceeded},
		{"promise_loop", "async function run() { for (;;) await 0; } return run();", apperror.CodeDeadlineExceeded},
		{"heap", "return 'x'.repeat(128 * 1024 * 1024);", apperror.CodeResourceExhausted},
		{"large_result", "return 'x'.repeat(25 * 1024);", apperror.CodeResourceExhausted},
		{"no_result", "let x = 1;", apperror.CodeInvalidArgument},
		{"unsettled_promise", "return await new Promise(() => {});", apperror.CodeInvalidArgument},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if _, err := runWorkspaceProgram(ctx, tc.source, nil); apperror.CodeOf(err) != tc.code {
				t.Fatalf("error=%v code=%s want=%s", err, apperror.CodeOf(err), tc.code)
			}
		})
	}
	if _, err := NormalizeAgentCodePayload(RunCodeTool, json.RawMessage(`{"code":"return true","network":true}`)); err == nil {
		t.Fatal("accepted a capability supplied by the model")
	}
	if _, err := decodeRunCode(json.RawMessage(`{"code":"` + strings.Repeat("x", maxProgramSourceBytes+1) + `"}`)); err == nil {
		t.Fatal("accepted an oversized program")
	}
	_, err := runWorkspaceProgram(t.Context(), `return await tools.workspace_read({});`, func(ToolName, json.RawMessage) (json.RawMessage, error) {
		return nil, errors.New("native read failed")
	})
	if err == nil || !strings.Contains(err.Error(), "native read failed") {
		t.Fatalf("lost native error: %v", err)
	}
}

func TestRunCodeDerivesRootCapabilityFromReads(t *testing.T) {
	scope := AgentCodeCapabilityContext{Surface: domain.ExecutionSurfaceCode, Phase: domain.ExecutionPhasePlan, Role: domain.AgentRoleRoot, Profile: domain.ProfileCode}
	catalog := AgentCodeCapabilities(scope)
	if !catalog.AllowsWorkspaceTool(RunCodeTool) {
		t.Fatal("program absent from root Code Plan reads")
	}
	for i := range catalog.Tools {
		if catalog.Tools[i].Name == WorkspaceReadTool {
			catalog.Tools[i].Available = false
		}
	}
	if catalog.AllowsWorkspaceTool(RunCodeTool) {
		t.Fatal("program granted with an unavailable read")
	}
	scope.Role = domain.AgentRoleSpecialist
	if AgentCodeCapabilities(scope).AllowsWorkspaceTool(RunCodeTool) {
		t.Fatal("program granted to a worker")
	}
	scope.Role, scope.Surface = domain.AgentRoleRoot, domain.ExecutionSurfaceCyber
	if AgentCodeCapabilities(scope).AllowsWorkspaceTool(RunCodeTool) {
		t.Fatal("program granted on a different surface")
	}
	definition, ok := SupervisorToolDefinition(RunCodeTool)
	if !ok || !strings.Contains(definition.Description, "workspace_read({version, path, start_line, end_line})") ||
		!strings.Contains(definition.Description, "total_bytes,content_sha256") ||
		!strings.Contains(definition.Description, "workspace_grep({version, query, pattern, limit, case_sensitive, cursor?, regex?})") {
		t.Fatalf("standalone program schema does not describe its SDK: %s", definition.Description)
	}
}

type programScopeExecutor struct {
	registryEvidenceExecutor
	rechecks int
	revoke   bool
}

func (e *programScopeExecutor) CheckRunCodeScope(_ context.Context, scope AgentCodeExecutionScope) error {
	e.rechecks++
	if e.revoke && e.rechecks == 2 {
		return apperror.New(apperror.CodePolicyDenied, "workspace allowance withdrawn before delivery")
	}
	return scope.Validate()
}

func TestGatewayRunCodeCapsReadsAndRechecksScope(t *testing.T) {
	call := ToolCall{Name: RunCodeTool, RunID: "run-1", MissionID: "mission-1", AgentID: "agent-1", AgentAttemptID: "root-attempt",
		SupervisorTurn: 1, SupervisorToolCallID: "program-model-call", OperationKey: "program-operation",
		SessionID: "session-1", WorkspaceID: "workspace-1", WorkspaceRoot: t.TempDir(),
		RootFingerprint: strings.Repeat("b", 64), CapabilityGeneration: strings.Repeat("c", 64),
		Surface: domain.ExecutionSurfaceCode, Phase: domain.ExecutionPhasePlan, Role: domain.AgentRoleRoot, Profile: domain.ProfileCode,
		PermissionMode: domain.RunExecutionPermissionApproval, ModeRevision: 1, PermissionRevision: 1,
		LeaseID: "lease-1", LeaseGeneration: 1, RequestedBy: "run_supervisor"}
	executor := &programScopeExecutor{}
	gateway := New(&registryChargingStore{newMemoryStore()}, nil).WithAgentCodeExecutor(executor)
	call.Payload, _ = json.Marshal(runCodePayload{Code: `for(let i=0;i<20;i++){try {await tools.workspace_list({version:"agent-code-tools.v1",path:".",limit:1});}catch(_){}} return true;`})
	out, err := gateway.Invoke(t.Context(), call)
	if apperror.CodeOf(err) != apperror.CodeResourceExhausted || out.Result != nil || len(executor.names) != maxProgramReads {
		t.Fatalf("read cap: host dispatches=%d result=%+v err=%v", len(executor.names), out.Result, err)
	}
	executor.rechecks, executor.revoke = 0, true
	call.Payload, _ = json.Marshal(runCodePayload{Code: `return await tools.workspace_list({version:"agent-code-tools.v1",path:".",limit:1});`})
	out, err = gateway.Invoke(t.Context(), call)
	if apperror.CodeOf(err) != apperror.CodePolicyDenied || out.Result != nil || executor.rechecks != 2 {
		t.Fatalf("host scope changed before delivery: result=%+v checks=%d err=%v", out.Result, executor.rechecks, err)
	}
}
