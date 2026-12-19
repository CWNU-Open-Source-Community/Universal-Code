package codeintel

import (
	"slices"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspaceidentity"
)

func TestHierarchyCursorBoundToProjectedEdges(t *testing.T) {
	items := []EvidenceItem{{ID: "a", Path: "a.go"}, {ID: "b", Path: "b.go"}, {ID: "c", Path: "other.go"}}
	out := GraphEdge{"a", "b", "calls"}
	reverse := GraphEdge{"b", "a", "calls"}
	excluded := GraphEdge{"a", "c", "calls"}
	// Applying a read scope before pagination drops the other file and its
	// inbound edge rather than publishing its ID as a link to another page.
	visible, edges := filterProjectEvidence(items, []GraphEdge{out, excluded}, workspaceidentity.PathPolicy{}, func(path string) bool { return path != "other.go" })
	_, local, page, err := paginateEvidence(visible, edges, "", 1, "query")
	if err != nil || len(local) != 0 || page.Total != 2 || !slices.Equal(page.CrossPageEdges, []GraphEdge{out}) || page.NextCursor == "" {
		t.Fatalf("filtered first page: %+v, local edges: %v, err: %v", page, local, err)
	}
	_, local, last, err := paginateEvidence(visible, edges, page.NextCursor, 1, "query")
	if err != nil || len(local) != 0 || len(last.CrossPageEdges) != 0 || last.NextCursor != "" {
		t.Fatalf("filtered last page: %+v, %v", last, err)
	}
	// Same two nodes, different directed relationship. The two pages would
	// otherwise splice evidence from incompatible versions of the graph.
	for _, changed := range [][]GraphEdge{nil, {reverse}, {out, reverse}} {
		if _, _, _, err := paginateEvidence(visible, changed, page.NextCursor, 1, "query"); apperror.CodeOf(err) != apperror.CodeConflict {
			t.Fatalf("changed edges %v accepted with old cursor: %v", changed, err)
		}
	}
}

func TestHierarchyCrossPageEdgeValidation(t *testing.T) {
	item := EvidenceItem{Name: "Caller", Kind: "call_hierarchy", Path: "main.go"}
	item.ID = evidenceItemID(item)
	digest := digestStrings("query")
	link := GraphEdge{From: item.ID, To: digest, Relationship: "calls"}
	result := Result{ProtocolVersion: ProtocolVersion, Tool: ToolCallHierarchy, State: EvidenceCurrent, EvidenceLevel: "semantic_language_server",
		Provenance: Provenance{ProtocolVersion: ProtocolVersion, WorkspaceID: "workspace", RootFingerprint: digest, DirtyDigest: digest, ServerID: "server", ServerGeneration: digest, CapabilityFingerprint: digest, QueryFingerprint: digest},
		Items:      []EvidenceItem{item}, Page: Page{Limit: 1, Returned: 1, Total: 2, CrossPageEdges: []GraphEdge{link}}}
	if err := result.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*Result){
		"fully local":        func(r *Result) { r.Page.CrossPageEdges[0].To = item.ID },
		"missing source":     func(r *Result) { r.Page.CrossPageEdges[0].From = digest },
		"invalid target ID":  func(r *Result) { r.Page.CrossPageEdges[0].To = "other" },
		"duplicate":          func(r *Result) { r.Page.CrossPageEdges = append(r.Page.CrossPageEdges, link) },
		"wrong tool":         func(r *Result) { r.Tool = ToolReferences },
		"wrong relationship": func(r *Result) { r.Tool = ToolTypeHierarchy },
		"complete page":      func(r *Result) { r.Page.Total = 1 },
		"combined bound": func(r *Result) {
			r.Edges = make([]GraphEdge, MaxHierarchyEdges)
			for i := range r.Edges {
				r.Edges[i] = GraphEdge{item.ID, item.ID, "calls"}
			}
		},
		"ordinary dangling edge": func(r *Result) { r.Edges = []GraphEdge{link}; r.Page.CrossPageEdges = nil },
	} {
		t.Run(name, func(t *testing.T) {
			r := result
			r.Page.CrossPageEdges = slices.Clone(result.Page.CrossPageEdges)
			edit(&r)
			if r.Validate() == nil {
				t.Fatal("invalid graph accepted")
			}
		})
	}
}
