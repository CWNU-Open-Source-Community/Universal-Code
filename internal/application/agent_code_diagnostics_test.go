package application_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/codeintel"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/fileedit"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/tools"
)

type diagnosticsDeniedPolicy struct{ policy.Checker }

func (p diagnosticsDeniedPolicy) CheckToolCall(call tools.Call) policy.Decision {
	if call.Name == "code_diagnostics" {
		return policy.Decision{Allowed: false, Reason: "disabled for this run"}
	}
	return p.Checker.CheckToolCall(call)
}

func TestAgentCodeApplyDiagnosticDelta(t *testing.T) {
	executable := buildApplyDiagnosticsServer(t)
	for _, tc := range []struct {
		name, mode, status, reason string
		git                        bool
	}{
		{name: "added resolved and persisting", mode: "delta", status: "current"},
		{name: "unversioned baseline", mode: "push-unversioned", status: "unavailable", reason: "baseline_document_version_not_reported"},
		{name: "old baseline", mode: "push-old", status: "unavailable", reason: "baseline_document_version_not_reported"},
		{name: "truncated baseline", mode: "delta-many", status: "unavailable", reason: "baseline_incomplete"},
		{name: "truncated current", mode: "delta-many-current", status: "unavailable", reason: "current_diagnostics_incomplete"},
		{name: "inline comparison limit", mode: "delta-large", status: "unavailable", reason: "inline_summary_limit"},
		{name: "Git dirty state refresh", mode: "delta", status: "current", git: true},
		{name: "changed server capabilities", mode: "delta-capability-change", status: "unavailable", reason: "server_changed", git: true},
		{name: "baseline timeout", mode: "baseline-timeout", status: "unavailable", reason: "baseline_diagnostics_timeout"},
		{name: "baseline crash", mode: "baseline-crash", status: "unavailable", reason: "baseline_diagnostics_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAgentCodeReplaceFixture(t, true)
			if tc.git {
				gitCmd := exec.Command("git", "init", "-q", f.root)
				hideSubprocessWindow(gitCmd)
				if output, err := gitCmd.CombinedOutput(); err != nil {
					t.Fatalf("git init: %s, %v", output, err)
				}
			}
			manager := newApplyDiagnosticsManager(t, executable, f.scope.WorkspaceID, tc.mode)
			if _, err := manager.InitializeServer(t.Context(), f.scope.WorkspaceID, f.root, "apply-lsp"); err != nil {
				t.Fatal(err)
			}
			f.executor.WithCodeIntel(manager)
			applied, err := f.execute(t, toolgateway.WorkspaceChangeTool, mustAgentCodePayload(t, f.payload("broken\n")), "delta-proposal-0001")
			if err != nil {
				t.Fatal(err)
			}
			var proposal replaceProposalResult
			if err := json.Unmarshal([]byte(applied.JSON), &proposal); err != nil {
				t.Fatal(err)
			}
			feedback := decodeAppliedDiagnosticDelta(t, applied.JSON)
			if feedback.Delta.Status != tc.status || feedback.Delta.Reason != tc.reason {
				t.Fatalf("incorrect diagnostic delta: %s", applied.JSON)
			}
			f.assertFile(t, "broken\n")
			if tc.status != "current" {
				if feedback.Delta.Added != nil || feedback.Delta.Resolved != nil || feedback.Delta.Persisting != nil {
					t.Fatalf("incomparable diagnostics produced a delta: %s", applied.JSON)
				}
				return
			}
			assertDiagnosticMessages(t, feedback.Delta.Added, "new type error")
			assertDiagnosticMessages(t, feedback.Delta.Resolved, "old type error")
			assertDiagnosticMessages(t, feedback.Delta.Persisting, "existing type error")
			if feedback.Delta.Baseline == nil || feedback.Result == nil ||
				feedback.Delta.Baseline.DocumentSHA256 != fileedit.HashText("before\n") {
				t.Fatalf("delta lost its two version bindings: %s", applied.JSON)
			}
			if sameGeneration := feedback.Delta.Baseline.ServerGeneration == feedback.Result.Provenance.ServerGeneration; sameGeneration == tc.git || (!tc.git && feedback.Delta.Baseline.DocumentVersion >= feedback.Result.Provenance.DocumentVersion) {
				t.Fatalf("incorrect version or server generation after write: %s", applied.JSON)
			}
			replayed, err := f.execute(t, toolgateway.WorkspaceApplyTool, mustAgentCodePayload(t, proposal.ApplyArguments), "delta-apply-0001")
			if err != nil {
				t.Fatal(err)
			}
			if delta := decodeAppliedDiagnosticDelta(t, replayed.JSON).Delta; delta.Status != "unavailable" || delta.Reason != "apply_replayed" || delta.Added != nil {
				t.Fatalf("replay invented a new comparison: %s", replayed.JSON)
			}
			payload := f.payload("fixed\n")
			payload["expected_sha256"] = fileedit.HashText("broken\n")
			fixed, err := f.execute(t, toolgateway.WorkspaceChangeTool, mustAgentCodePayload(t, payload), "delta-repair-proposal-0001")
			if err != nil {
				t.Fatal(err)
			}
			delta := decodeAppliedDiagnosticDelta(t, fixed.JSON).Delta
			if delta.Status != "current" || len(delta.Added) != 0 {
				t.Fatalf("repair did not compare its immediate original version: %s", fixed.JSON)
			}
			assertDiagnosticMessages(t, delta.Resolved, "new type error")
			assertDiagnosticMessages(t, delta.Persisting, "existing type error")
		})
	}
}

type appliedDiagnosticDeltaResult struct {
	Result *codeintel.Result `json:"result"`
	Delta  struct {
		Status, Reason              string
		Baseline                    *codeintel.Provenance `json:"baseline_provenance"`
		Added, Resolved, Persisting []codeintel.EvidenceItem
	} `json:"delta"`
}

func decodeAppliedDiagnosticDelta(t *testing.T, raw string) appliedDiagnosticDeltaResult {
	t.Helper()
	var result struct {
		Diagnostics appliedDiagnosticDeltaResult `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		t.Fatal(err)
	}
	return result.Diagnostics
}

func assertDiagnosticMessages(t *testing.T, items []codeintel.EvidenceItem, messages ...string) {
	t.Helper()
	if len(items) != len(messages) {
		t.Fatalf("diagnostic messages: got %+v, want %v", items, messages)
	}
	for index, message := range messages {
		if items[index].Detail != message {
			t.Fatalf("diagnostic messages: got %+v, want %v", items, messages)
		}
	}
}

func TestAgentCodeApplyDiagnosticFeedbackKeepsSuccessfulWrite(t *testing.T) {
	executable := buildApplyDiagnosticsServer(t)
	for _, tc := range []struct{ mode, want, reason string }{
		{"normal", "current", ""},
		{"push-current", "partial", ""},
		{"push-unversioned", "pending", "document_version_not_reported"},
		{"push-old", "pending", "document_version_not_reported"},
		{"pending", "pending", "document_version_not_reported"},
		{"empty-response", "pending", "document_version_not_reported"},
		{"timeout", "timeout", "diagnostics_timeout"},
		{"crash", "unavailable", "diagnostics_unavailable"},
		{"disabled", "unavailable", "diagnostics_policy_denied"},
		{"uninitialized", "unavailable", "no_ready_diagnostics_server"},
		{"absent", "unavailable", "no_semantic_backend"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			f := newAgentCodeReplaceFixture(t, true)
			if tc.mode != "absent" {
				manager := newApplyDiagnosticsManager(t, executable, f.scope.WorkspaceID, tc.mode)
				if tc.mode != "uninitialized" {
					if _, err := manager.InitializeServer(t.Context(), f.scope.WorkspaceID, f.root, "apply-lsp"); err != nil {
						t.Fatal(err)
					}
				}
				if tc.mode == "disabled" {
					f.executor = application.NewAgentCodeToolExecutor(f.state, diagnosticsDeniedPolicy{policy.NewDefaultChecker()}).WithExecutionPermissionCapabilities(f.capabilities)
				}
				f.executor.WithCodeIntel(manager)
			}
			applied, err := f.execute(t, toolgateway.WorkspaceChangeTool, mustAgentCodePayload(t, f.payload("broken\n")), "feedback-proposal-0001")
			if err != nil {
				t.Fatalf("diagnostics changed 1-step write success: %v", err)
			}
			var result struct {
				Status      string `json:"status"`
				FileWritten bool   `json:"file_written"`
				Diagnostics struct {
					Status, Reason, Path, Coverage string
					SHA256                         string `json:"document_sha256"`
					Result                         *codeintel.Result
				} `json:"diagnostics"`
			}
			if err := json.Unmarshal([]byte(applied.JSON), &result); err != nil {
				t.Fatal(err)
			}
			feedback := result.Diagnostics
			if result.Status != "applied" || !result.FileWritten || feedback.Status != tc.want || feedback.Reason != tc.reason || feedback.Path != "target.txt" || feedback.SHA256 != fileedit.HashText("broken\n") || feedback.Coverage != "single_document_single_server" {
				t.Fatalf("incorrect write or diagnostic feedback: %s", applied.JSON)
			}
			f.assertFile(t, "broken\n")
			if tc.want == "current" || tc.want == "partial" {
				if feedback.Result == nil || feedback.Result.Provenance.DocumentSHA256 != feedback.SHA256 || feedback.Result.Provenance.DocumentVersion < 1 || len(feedback.Result.Items) != 1 || feedback.Result.Items[0].Detail != "new type error" {
					t.Fatalf("diagnostics not bound to new bytes: %s", applied.JSON)
				}
			} else if feedback.Result != nil {
				t.Fatalf("unconfirmed feedback carried diagnostics: %s", applied.JSON)
			}
			if tc.mode == "normal" {
				payload := f.payload("fixed\n")
				payload["expected_sha256"] = fileedit.HashText("broken\n")
				fixed, err := f.execute(t, toolgateway.WorkspaceChangeTool, mustAgentCodePayload(t, payload), "feedback-repair-proposal-0001")
				if err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal([]byte(fixed.JSON), &result); err != nil {
					t.Fatal(err)
				}
				if result.Diagnostics.Status != "current" || result.Diagnostics.Result == nil || len(result.Diagnostics.Result.Items) != 0 || result.Diagnostics.SHA256 != fileedit.HashText("fixed\n") {
					t.Fatalf("old diagnostic survived repair: %s", fixed.JSON)
				}
			}
		})
	}
}

// Build once per test, outside the production diagnostic deadline. Using the
// entire application test binary as a language server makes a restart depend
// on the size of every unrelated test and its linked dependencies.
func buildApplyDiagnosticsServer(t *testing.T) string {
	t.Helper()
	executable := filepath.Join(t.TempDir(), "apply-lsp")
	if runtime.GOOS == "windows" {
		executable += ".exe"
	}
	cmd := exec.CommandContext(t.Context(), "go", "build", "-buildvcs=false", "-o", executable, "./testdata/applydiagnostics")
	hideSubprocessWindow(cmd)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build diagnostics fixture: %v\n%s", err, output)
	}
	return executable
}

func newApplyDiagnosticsManager(t *testing.T, executable, workspaceID, mode string) *codeintel.Manager {
	t.Helper()
	file, err := os.Open(executable)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.New()
	_, err = io.Copy(hash, file)
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	manager, err := codeintel.NewManager([]codeintel.ServerDescriptor{{ProtocolVersion: codeintel.ProtocolVersion,
		ID: "apply-lsp", Name: "Apply diagnostics test", WorkspaceID: workspaceID,
		Languages:  []codeintel.Language{{ID: "plaintext", Extensions: []string{".txt"}}},
		Executable: executable, ExecutableSHA256: hex.EncodeToString(hash.Sum(nil)),
		Arguments:            []string{mode, strconv.Itoa(codeintel.MaxMessageBytes)},
		RequestTimeoutMillis: 3000, ReviewedBy: "test", ReviewedAt: time.Now().UTC(),
		Source: codeintel.Source{Kind: "operator_config", Label: "test-config.json", SHA256: strings.Repeat("d", 64)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.Close(context.Background()) })
	return manager
}
