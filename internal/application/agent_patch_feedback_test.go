package application

import (
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func TestAgentPatchConflictIdentifiesStepWithoutSource(t *testing.T) {
	edits := []toolgateway.WorkspaceReplacement{
		{OldText: "secret-a", NewText: "secret-b", ExpectedOccurrences: 1},
		{OldText: "secret-b", NewText: "secret-c", ExpectedOccurrences: 1},
	}
	partial, err := applyWorkspaceReplacements("secret-a secret-b", edits)
	if partial != "" || apperror.CodeOf(err) != apperror.CodeConflict || !strings.Contains(err.Error(), "2 of 2") || !strings.Contains(err.Error(), "found 2") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("partial proposal or poor conflict feedback: %q, %v", partial, err)
	}
	got, err := applyWorkspaceReplacements("secret-a", edits)
	if err != nil || got != "secret-c" {
		t.Fatalf("sequential exact replacements: %v", err)
	}
}

func TestAgentPatchBatchConflictsUseOnlyTheDraftBeforeFailure(t *testing.T) {
	edits := []toolgateway.WorkspaceReplacement{
		{OldText: "old", NewText: "secret", ExpectedOccurrences: 1},
		{OldText: "bad", NewText: "new", ExpectedOccurrences: 1},
		{OldText: "secret", NewText: "private", ExpectedOccurrences: 1},
		{OldText: "x", NewText: "y", ExpectedOccurrences: 1},
		{OldText: "absent", NewText: "private", ExpectedOccurrences: 2},
		{OldText: "private", NewText: "y", ExpectedOccurrences: 1},
	}
	partial, err := applyWorkspaceReplacements("old\r\nxx", edits)
	if partial != "" || apperror.CodeOf(err) != apperror.CodeConflict {
		t.Fatalf("expected atomic conflict, got %q %v", partial, err)
	}
	msg := err.Error()
	for _, want := range []string{"2 of 6", "No changes were written", "#4 2/1, #5 0/2, #6 0/1", "dependent edits"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("missing %q in %q", want, msg)
		}
	}
	for _, forbidden := range []string{"#3", "secret", "private", "absent", "bad"} {
		if strings.Contains(msg, forbidden) {
			t.Fatalf("unexpected diagnostic %q", msg)
		}
	}
}

func TestAgentPatchBatchIdentifiesOnlyMatchedDraftPrefix(t *testing.T) {
	edits := []toolgateway.WorkspaceReplacement{
		{OldText: "private-a", NewText: "private-b", ExpectedOccurrences: 1},
		{OldText: "private-b", NewText: "private-c", ExpectedOccurrences: 1},
		{OldText: "missing", NewText: "private-d", ExpectedOccurrences: 1},
	}
	for _, initial := range []string{"private-a", "unrelated"} {
		got, err := applyWorkspaceReplacements(initial, edits)
		if got != "" || apperror.CodeOf(err) != apperror.CodeConflict {
			t.Fatalf("unexpected partial edit or result: %q %v", got, err)
		}
		msg := err.Error()
		if !strings.Contains(msg, "No changes were written") || strings.Contains(msg, "private") ||
			strings.Contains(msg, "missing") || strings.Contains(msg, "stands alone") != (initial == "private-a") {
			t.Fatalf("incorrect conflict guidance: %s", msg)
		}
		if initial == "private-a" && !strings.Contains(msg, "Draft matched through edit 2.") {
			t.Fatalf("missing draft progress: %s", msg)
		}
	}
}

func TestAgentPatchBatchDiagnosticIsBounded(t *testing.T) {
	edits := make([]toolgateway.WorkspaceReplacement, 64)
	for i := range edits {
		edits[i] = toolgateway.WorkspaceReplacement{OldText: "missing", ExpectedOccurrences: 1}
	}
	if hint := workspacePatchBatchHint("text", edits, 0); strings.Count(hint, "#") != 4 {
		t.Fatalf("unexpected hint %q", hint)
	}
	if hint := workspacePatchBatchHint(strings.Repeat("x", 3<<20), edits, 0); strings.Count(hint, "#") != 2 {
		t.Fatalf("scan budget not respected: %q", hint)
	}
}

func TestAgentPatchConflictScopeIsDiagnosticOnly(t *testing.T) {
	for _, tc := range []struct {
		name, text, old, next, hint string
	}{
		{"attribute", `<item id="secret-a" status="private">`, `<item id="secret-a">`, `<item id="secret-b">`, "1 trailing"},
		{"leading runes", "private value secret-a", "甲😀secret-a", "甲😀secret-b", "2 leading"},
		{"trailing runes", "private value secret-a", "secret-a😀乙", "secret-b😀乙", "2 trailing"},
		{"duplicate", "private secret-a and secret-a", "secret-a!", "secret-b!", ""},
		{"overlap", "private zzzz", "zzz!", "x!", ""},
		{"ambiguous sides", "private 1secret-a and secret-a2", "1secret-a2", "1secret-b2", ""},
		{"changed suffix", "private secret-", "secret-a", "secret-b", ""},
		{"no match", "private", "secret-a!", "secret-b!", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edit := toolgateway.WorkspaceReplacement{OldText: tc.old, NewText: tc.next, ExpectedOccurrences: 1}
			partial, err := applyWorkspaceReplacements(tc.text, []toolgateway.WorkspaceReplacement{edit})
			if partial != "" || apperror.CodeOf(err) != apperror.CodeConflict || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "private") {
				t.Fatalf("source disclosure or inexact write: %q %v", partial, err)
			}
			if tc.hint == "" && strings.Contains(err.Error(), "Omitting") || tc.hint != "" && !strings.Contains(err.Error(), tc.hint) {
				t.Fatalf("unexpected conflict diagnostic: %v", err)
			}
			edit.ExpectedOccurrences = 2
			if v := workspacePatchContextHint(tc.text, edit); v != "" {
				t.Fatalf("ambiguous cardinality received a suggestion: %q", v)
			}
		})
	}
}

func TestAgentPatchContextUsesSequentialDraft(t *testing.T) {
	edits := []toolgateway.WorkspaceReplacement{
		{OldText: "next", NewText: "secret-a", ExpectedOccurrences: 1},
		{OldText: "secret-a!", NewText: "secret-b!", ExpectedOccurrences: 1},
	}
	if partial, err := applyWorkspaceReplacements("next?", edits); partial != "" || apperror.CodeOf(err) != apperror.CodeConflict || !strings.Contains(err.Error(), "1 trailing") {
		t.Fatalf("earlier replacement leaked or draft mismatch lost: %q %v", partial, err)
	}
	edits[1].OldText, edits[1].NewText = "secret-a", "secret-b"
	if text, err := applyWorkspaceReplacements("next?", edits); err != nil || text != "secret-b?" {
		t.Fatalf("exact corrected patch failed: %q %v", text, err)
	}
}
