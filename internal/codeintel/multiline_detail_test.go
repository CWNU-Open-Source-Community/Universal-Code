package codeintel

import (
	"strings"
	"testing"
)

func TestManagerPreservesMultilineEvidenceDetails(t *testing.T) {
	root := testWorkspace(t)
	manager := testManager(t, root, "normal", DefaultRequestTimeout)
	server := manager.Capabilities(t.Context(), helperWorkspaceID, root)[0]
	for _, tc := range []struct{ tool, direction, detail string }{
		{ToolDocumentSymbols, "", "entry point\npackage main"},
		{ToolSignatureHelp, "", "Evaluate a value.\n\nReturns its printable form."},
		{ToolDiagnostics, "", "expected two arguments\r\n\tfound one; token=[REDACTED:secret]"},
		{ToolCallHierarchy, "both", "semantic node\npackage main"},
		{ToolTypeHierarchy, "both", "semantic node\npackage main"},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			result, err := manager.Execute(t.Context(), semanticRequest(root, server, tc.tool, "main.go", "", tc.direction))
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Items) == 0 {
				t.Fatal("no semantic evidence returned")
			}
			for _, item := range result.Items {
				if item.Detail != tc.detail {
					t.Errorf("detail = %q, want %q", item.Detail, tc.detail)
				}
			}
			if tc.tool == ToolSignatureHelp && !strings.Contains(result.Content, tc.detail) {
				t.Errorf("active signature content lost its documentation: %q", result.Content)
			}
		})
	}
}

func TestEvidenceDetailTextBoundaries(t *testing.T) {
	base := EvidenceItem{Kind: "signature", Path: "main.go", Name: "Main", Detail: "first\nsecond"}
	base.ID = evidenceItemID(base)
	if err := base.validate(); err != nil {
		t.Fatalf("valid detail: %v", err)
	}
	for _, tc := range []struct {
		name string
		edit func(*EvidenceItem)
	}{
		{"control in detail", func(i *EvidenceItem) { i.Detail = "first\asecond" }},
		{"unredacted detail", func(i *EvidenceItem) { i.Detail = "first\ntoken=diagnostic-super-secret-value" }},
		{"oversize UTF-8 detail", func(i *EvidenceItem) { i.Detail = strings.Repeat("界", MaxMarkdownBytes/3+1) }},
		{"multiline name", func(i *EvidenceItem) { i.Name = "two\nlines" }},
		{"multiline code", func(i *EvidenceItem) { i.Code = "two\nlines" }},
		{"multiline metadata", func(i *EvidenceItem) { i.Metadata = map[string]string{"kind": "two\nlines"} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := base
			tc.edit(&item)
			item.ID = evidenceItemID(item)
			if err := item.validate(); err == nil {
				t.Fatal("invalid evidence accepted")
			}
		})
	}
}
