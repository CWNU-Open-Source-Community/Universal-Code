package application_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/fileedit"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/projectconfig"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func TestRootPlanCallsWorkspaceGrepWithBodyRegex(t *testing.T) {
	st := openHistoryRecallStore(t, filepath.Join(t.TempDir(), "plan-regex.db"))
	defer st.Close()
	root, seed := createHistoryRecallRun(t, st, "plan-regex", "")
	if err := os.WriteFile(filepath.Join(root, "sample.go"), []byte("func Load7\nfunc load9\nfunc Match\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "outside.txt"), []byte("func load1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	mission, err := st.GetMission(t.Context(), seed.MissionID)
	if err != nil {
		t.Fatal(err)
	}
	_, run, err := application.NewRunService(st).Create(t.Context(), application.CreateRunRequest{
		Goal: "Locate matching declarations before planning", Profile: "code", Surface: "code", Phase: "plan", WorkspaceID: mission.WorkspaceID,
		ModelRoute: "tool-loop/model", Interactive: true, Budget: domain.Budget{MaxTurns: 4, MaxToolCalls: 8},
	})
	if err != nil {
		t.Fatal(err)
	}
	p := newGeneratedProtocolProvider()
	observed := false
	p.normal = func(_ context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
		if !hasToolResults(req) {
			if !hasToolSpec(req, "workspace_grep") || hasToolSpec(req, "workspace_change") {
				t.Fatal("Plan did not expose the read-only search surface")
			}
			return toolResponse("decls", "workspace_grep", `{"version":"agent-code-tools.v1","query":"^func load[0-9]+$","regex":true,"pattern":"**/*.go","limit":20,"case_sensitive":false}`), nil
		}
		var result struct {
			Matches []struct {
				Path string `json:"path"`
				Line int    `json:"line"`
			} `json:"matches"`
		}
		receipt := lastBoardReceipt(t, req)
		if err := json.Unmarshal([]byte(receipt.Stdout), &result); err != nil || len(result.Matches) != 2 || result.Matches[0].Path != "sample.go" || result.Matches[1].Line != 2 {
			t.Fatalf("model grep receipt = %+v, %v", receipt, err)
		}
		observed = true
		return textResponse(rootActionResponse(domain.RootActionWait, "I found two declarations.", "", "Awaiting plan confirmation")), nil
	}
	turns, _ := generatedThreadServices(st, p, nil)
	submitHistoryRecall(t, turns, run.ID, "regex-model-plan", "Find all matching declarations, then wait for confirmation.")
	if !observed {
		t.Fatal("root model did not receive grep matches")
	}
}

func TestAgentCodeUsesPinnedProjectExclusions(t *testing.T) {
	f := newAgentCodeReplaceFixtureForPermission(t, domain.RunExecutionPermissionFull,
		&projectconfig.Effective{Protocol: projectconfig.ProtocolVersion, ExcludePaths: []string{"secrets/**"}})
	for _, dir := range []string{"secrets", ".universal-code"} {
		if err := os.Mkdir(filepath.Join(f.root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(f.root, "secrets", "hidden.txt"), []byte("excluded evidence\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Editing the live config does not widen or replace the active Run snapshot.
	if err := os.WriteFile(filepath.Join(f.root, ".universal-code", "config.yaml"), []byte("protocol: project_config.v1\nexclude_paths: [target.txt]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	version := toolgateway.AgentCodeRegistryVersion
	for _, test := range []struct {
		name    string
		tool    toolgateway.ToolName
		payload any
	}{
		{"read", toolgateway.WorkspaceReadTool, toolgateway.WorkspaceReadPayload{Version: version, Path: "secrets/hidden.txt", StartLine: 1, EndLine: 10}},
		{"list", toolgateway.WorkspaceListTool, toolgateway.WorkspaceListPayload{Version: version, Path: "secrets", Limit: 10}},
		{"create", toolgateway.WorkspaceChangeTool, toolgateway.WorkspaceChangePayload{Version: version, Action: "create", Path: "secrets/new.txt", ExpectedSHA256: "missing", Content: "new\n"}},
		{"replace", toolgateway.WorkspaceChangeTool, toolgateway.WorkspaceChangePayload{Version: version, Action: "replace", Path: "secrets/hidden.txt", ExpectedSHA256: fileedit.HashText("excluded evidence\n"), Content: "new\n"}},
		{"move", toolgateway.WorkspaceChangeTool, toolgateway.WorkspaceChangePayload{Version: version, Action: "move", Path: "target.txt", ExpectedSHA256: fileedit.HashText("before\n"), DestinationPath: "secrets/moved.txt", DestinationExpectedSHA256: "missing"}},
		{"delete", toolgateway.WorkspaceDeleteTool, toolgateway.WorkspaceDeletePayload{Version: version, Action: "propose", Path: "secrets/hidden.txt", ExpectedSHA256: fileedit.HashText("excluded evidence\n")}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := f.execute(t, test.tool, mustAgentCodePayload(t, test.payload), "project-excluded-"+test.name+"-0001")
			if apperror.CodeOf(err) != apperror.CodePolicyDenied {
				t.Fatalf("excluded operation: %v", err)
			}
		})
	}
	for _, tool := range []toolgateway.ToolName{toolgateway.WorkspaceGlobTool, toolgateway.WorkspaceGrepTool} {
		input := map[string]any{"version": version, "pattern": "**", "limit": 20}
		if tool == toolgateway.WorkspaceGrepTool {
			input["query"] = "evidence"
			input["case_sensitive"] = true
		}
		result, err := f.execute(t, tool, mustAgentCodePayload(t, input), "project-filter-"+string(tool)+"-0001")
		if err != nil || strings.Contains(result.JSON, "hidden.txt") {
			t.Fatalf("excluded search result = %s, %v", result.JSON, err)
		}
	}
	if _, err := application.NewFileEditProposalService(f.state, policy.NewDefaultChecker()).IssueSource(t.Context(), f.scope.RunID, "secrets/hidden.txt"); apperror.CodeOf(err) != apperror.CodePolicyDenied {
		t.Fatalf("editor issued excluded source: %v", err)
	}
	// An ordinary edit still uses the existing review/apply path.
	proposal := f.propose(t, "allowed\n", "project-allowed-replace-0001")
	if !proposal.ApplyAuthorized {
		t.Fatal("allowed file became unavailable")
	}
}
