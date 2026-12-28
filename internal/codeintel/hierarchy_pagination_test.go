package codeintel

import (
	"encoding/json"
	"fmt"
	"maps"
	"testing"
	"time"
)

// Exercise the model-visible JSON, including the legacy page-local edges and
// optional links to another page of the same filtered hierarchy.
func TestHierarchyPagesReconstructCompleteGraph(t *testing.T) {
	root := testWorkspace(t)
	manager := testManager(t, root, "normal", 2*time.Second)
	server := manager.Capabilities(t.Context(), helperWorkspaceID, root)[0]
	for _, tool := range []string{ToolCallHierarchy, ToolTypeHierarchy} {
		request := semanticRequest(root, server, tool, "main.go", "", "both")
		full, err := manager.Execute(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		if len(full.Items) != 3 || len(full.Edges) != 2 {
			t.Fatalf("unexpected fixture: %d nodes %d edges", len(full.Items), len(full.Edges))
		}
		wantItems := map[string]bool{}
		wantEdges := map[GraphEdge]int{}
		for _, item := range full.Items {
			wantItems[item.ID] = true
		}
		for _, edge := range full.Edges {
			wantEdges[edge]++
		}
		for _, limit := range []int{1, 2, 3} {
			t.Run(fmt.Sprintf("%s/limit%d", tool, limit), func(t *testing.T) {
				req := request
				req.Limit = limit
				nodes, graph := map[string]bool{}, map[GraphEdge]int{}
				for {
					r, err := manager.Execute(t.Context(), req)
					if err != nil {
						t.Fatal(err)
					}
					body, err := json.Marshal(r)
					if err != nil {
						t.Fatal(err)
					}
					var page struct {
						Items []EvidenceItem `json:"items"`
						Edges []GraphEdge    `json:"edges"`
						Page  struct {
							Next  string      `json:"next_cursor"`
							Cross []GraphEdge `json:"cross_page_edges"`
						} `json:"page"`
					}
					if err := json.Unmarshal(body, &page); err != nil {
						t.Fatal(err)
					}
					onPage := map[string]bool{}
					for _, item := range page.Items {
						if nodes[item.ID] {
							t.Fatalf("duplicate item %s", item.ID)
						}
						onPage[item.ID], nodes[item.ID] = true, true
					}
					for _, edge := range page.Edges {
						if !onPage[edge.From] || !onPage[edge.To] {
							t.Fatalf("dangling page edge: %+v", edge)
						}
						graph[edge]++
					}
					for _, edge := range page.Page.Cross {
						if !onPage[edge.From] || onPage[edge.To] || !wantItems[edge.To] {
							t.Fatalf("invalid cross-page edge: %+v", edge)
						}
						graph[edge]++
					}
					if page.Page.Next == "" {
						break
					}
					req.Cursor = page.Page.Next
				}
				if !maps.Equal(nodes, wantItems) || !maps.Equal(graph, wantEdges) {
					t.Fatalf("traversal returned %d nodes / %d edges; unpaged graph has %d nodes / %d edges", len(nodes), len(graph), len(wantItems), len(wantEdges))
				}
			})
		}
	}
}
