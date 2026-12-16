package application

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/artifact"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/fileedit"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func TestSpecialistEditReceiptBoundsDiffAndKeepsReviewBinding(t *testing.T) {
	for _, tc := range []struct {
		name, diff string
		excerpt    bool
	}{
		{"legacy", "<strong>ok</strong>", false},
		{"escape-heavy", strings.Repeat("<>&", 28000), false},
		{"long-line-patch", "xx" + strings.Repeat("云", 60000), true},
		{"control-heavy", strings.Repeat("\x01", 24000), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := toolgateway.WorkspaceApplyPayload{Version: toolgateway.AgentCodeRegistryVersion, EditID: "edit-1", ExpectedAction: "propose_patch", ExpectedOriginalSHA256: strings.Repeat("a", 64), ExpectedProposedSHA256: strings.Repeat("b", 64)}
			value := specialistEditPreview{Preview: fileedit.Preview{ID: args.EditID, Status: fileedit.StatusProposed, Operation: fileedit.OperationReplace, OriginalHash: args.ExpectedOriginalSHA256, ProposedHash: args.ExpectedProposedSHA256, Diff: tc.diff}, ApplyArguments: &args}
			raw, err := value.receipt()
			if err != nil || len(raw) > toolgateway.MaxResultStdoutBytes {
				t.Fatalf("gateway bytes=%d err=%v", len(raw), err)
			}
			var inner specialistEditPreview
			if json.Unmarshal(raw, &inner) != nil || inner.ApplyArguments == nil || *inner.ApplyArguments != args || inner.DiffTruncated != tc.excerpt || inner.Status != fileedit.StatusProposed {
				t.Fatal("invalid proposal")
			}
			if tc.excerpt {
				if !utf8.ValidString(inner.Diff) || !strings.HasPrefix(tc.diff, inner.Diff) || inner.DiffSHA256 != artifact.Hash(tc.diff) || inner.DiffBytes != len(tc.diff) {
					t.Fatal("inexact excerpt")
				}
			} else if inner.Diff != tc.diff {
				t.Fatal("lost diff within budget")
			}
			if tc.name == "legacy" {
				legacy, _ := json.Marshal(struct {
					fileedit.Preview
					Apply toolgateway.WorkspaceApplyPayload `json:"apply_arguments"`
				}{value.Preview, args})
				if string(raw) != string(legacy) {
					t.Fatal("small receipt bytes changed")
				}
			}
			op := map[string]string{"content": strings.Repeat("<>", 42500)}
			outer, err := marshalSpecialistReceipt(map[string]any{"status": "completed", "operation": op, "result": json.RawMessage(raw)}, domain.MaxSupervisorToolResultBytes)
			if err != nil || len(outer) > domain.MaxSupervisorToolResultBytes || !json.Valid(outer) {
				t.Fatalf("durable bytes=%d %v", len(outer), err)
			}
			c := domain.SpecialistToolCall{Name: "workspace_change", CallID: "proposal-1", Status: domain.SupervisorToolCompleted, ResultJSON: string(outer)}
			msg := specialistToolProviderResult(c)
			var env struct {
				Result    specialistEditPreview
				SHA       string `json:"result_sha256"`
				Truncated bool
			}
			if len(msg) > llm.MaxProviderToolResultSize || json.Unmarshal([]byte(msg), &env) != nil || env.SHA != artifact.Hash(string(outer)) || !env.Truncated || env.Result.ApplyArguments == nil || *env.Result.ApplyArguments != args || env.Result.Status != fileedit.StatusProposed {
				t.Fatalf("provider lost hash or proposal at %d bytes", len(msg))
			}
			for _, state := range []domain.SupervisorToolCallStatus{domain.SupervisorToolFailed, domain.SupervisorToolDenied} {
				c.Status = state
				var rejected map[string]any
				if json.Unmarshal([]byte(specialistToolProviderResult(c)), &rejected) != nil || rejected["result"] != nil {
					t.Fatal("failed call became a proposal")
				}
			}
		})
	}
}
