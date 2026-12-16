package application

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/projectconfig"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/projectprep"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runner"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func TestAgentProjectTestInputReturnsSafeFeedback(t *testing.T) {
	ctx := t.Context()
	f := newCommandApprovalFixture(t, domain.RunExecutionPermissionAsk, false)
	if err := os.WriteFile(filepath.Join(f.root, "private-name.html"), []byte("sensitive-content"), 0600); err != nil {
		t.Fatal(err)
	}
	permission, err := f.st.GetRunExecutionPermission(ctx, f.turn.Run.ID)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := f.supervisor.supervisorCommandRuntimeTools(ctx, f.turn.Run.ID, permission.Mode)
	if err != nil || len(runtime.Authority) == 0 {
		t.Fatalf("no command authority %v", err)
	}
	def, ok := toolgateway.SupervisorToolDefinition(toolgateway.RunTestsTool)
	if !ok {
		t.Fatal("missing test definition")
	}
	offered := []llm.ToolSpec{{Name: "run_tests", Parameters: def.InputSchema}}
	prepare := func(target string) []llm.ToolCall {
		raw, _ := json.Marshal(toolgateway.RunTestsInput{Version: toolgateway.RunTestsVersion, Target: target, TimeoutMilliseconds: 1500})
		calls, err := prepareSupervisorToolCalls([]llm.ToolCall{{ID: "test", Name: "run_tests", Arguments: raw}}, f.turn.Run.ID, f.turn.Checkpoint.NextTurn, 1, f.turn.Mode.Surface, f.turn.Mode.Phase, permission.Mode, false, false, supervisorToolOptions{CommandRuntime: runtime})
		if err != nil {
			t.Fatal(err)
		}
		return calls
	}
	for _, tc := range []struct{ target, hint string }{{"private-name.html", "existing project directory"}, {"missing-folder", "existing project directory"}, {".", "no project test was detected"}} {
		calls := prepare(tc.target)
		bound, err := f.supervisor.bindCommandRuntimeCalls(ctx, calls)
		var rejected *supervisorToolCallRejection
		if !errors.As(err, &rejected) || rejected.index != 0 || len(bound) > 0 {
			t.Fatalf("unclassified %s: %v", tc.target, err)
		}
		hint := supervisorToolFeedbackReason(calls, offered, nil, err)
		if !strings.Contains(hint, tc.hint) || strings.Contains(hint, "private-name") || strings.Contains(hint, "sensitive-content") {
			t.Errorf("unsafe or incomplete feedback: %s", hint)
		}
	}
	// A directory where a manifest is required is a deterministic unreadable
	// input, including under an elevated Windows or Unix test account.
	if err := os.Mkdir(filepath.Join(f.root, "package.json"), 0700); err != nil {
		t.Fatal(err)
	}
	var discoveryRejection *supervisorToolCallRejection
	if _, err := f.supervisor.bindCommandRuntimeCalls(ctx, prepare(".")); err == nil || errors.Is(err, errNoDetectedProjectTest) || errors.As(err, &discoveryRejection) {
		t.Fatalf("failed manifest inspection treated as recoverable input: %v", err)
	}
	jobs, err := f.st.ListCommandRuntimeJobs(ctx, runner.CommandRuntimeListFilter{RunID: f.turn.Run.ID, Limit: 5})
	if err != nil || len(jobs) != 0 {
		t.Fatalf("unadmitted test reached runtime: %d %v", len(jobs), err)
	}
	calls := prepare(".")
	calls[0].Authority = nil
	_, err = f.supervisor.bindCommandRuntimeCalls(ctx, calls)
	var rejected *supervisorToolCallRejection
	if err == nil || errors.As(err, &rejected) {
		t.Fatal("broken authority treated as recoverable input")
	}
}

func TestAgentProjectTestInputChecksConfiguredTargetBeforeLaunching(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "page.html"), []byte("not a project"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := projectconfig.Effective{Protocol: projectconfig.ProtocolVersion, TestCommandID: "test.go", ExcludePaths: []string{"private/**"}}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	run := domain.Run{Config: domain.RunConfig{ProjectConfig: raw, ProjectConfigFingerprint: cfg.Fingerprint()}}
	for _, target := range []string{"page.html", "page.html/child", "missing"} {
		if _, err := PrepareProjectCommand(run, "test", target, root); !errors.Is(err, projectprep.ErrTargetNotDirectory) {
			t.Errorf("configured test target %s: %v", target, err)
		}
	}
	for _, check := range [][2]string{{"private/missing", root}, {"missing", filepath.Join(root, "offline")}} {
		if _, err := PrepareProjectCommand(run, "test", check[0], check[1]); err == nil || errors.Is(err, projectprep.ErrTargetNotDirectory) {
			t.Errorf("policy or root error classified as bad user target: %v", err)
		}
	}
}
