package application

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func TestSupervisorEditOrderUsesOnlyAdmittedValues(t *testing.T) {
	// Provider placement of the count before a long new_text loses the entire
	// generated prefix if replay always sorts it last.
	body := strings.Repeat("新行 <svg/>", 480)
	raw := `{"action":"propose_patch","path":"index.html","version":"agent-code-tools.v1","expected_sha256":"` + strings.Repeat("a", 64) + `","replacements":[{"old_text":"first","expected_occurrences":1,"new_text":"` + body + `"},{"expected_occurrences":2,"new_text":"x","old_text":"second"}]}`
	canonical, err := toolgateway.NormalizeAgentCodePayload(toolgateway.WorkspaceChangeTool, []byte(raw))
	if err != nil || string(canonical) == raw {
		t.Fatalf("need differently ordered approved change: %v", err)
	}
	c := llm.ToolCall{Name: "workspace_change", ID: "durable", Arguments: canonical}
	original := slices.Clone(c.Arguments)
	// Even if a proposed value differs, only the accepted fields can appear.
	proposal := llm.ToolCall{Name: c.Name, ID: "wire", Arguments: json.RawMessage(strings.Replace(raw, body, "unaccepted", 1))}
	v := make(supervisorEditViews)
	v.remember([]llm.ToolCall{proposal}, []llm.ToolCall{c})
	a := llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{c}}
	b := llm.Message{Role: "user", ToolResults: []llm.ToolResult{{ToolCallID: c.ID, Content: "confirmed"}}}
	req := llm.ChatRequest{Messages: []llm.Message{a, b, {Role: "user", Content: "input"}, a, b}}
	layout := modelContextLayout{HistoryCount: 2}
	projected := v.project(req, layout)
	got := projected.Messages[3].ToolCalls[0].Arguments
	if string(got) != raw || !bytes.Equal(projected.Messages[0].ToolCalls[0].Arguments, original) || !bytes.Equal(req.Messages[3].ToolCalls[0].Arguments, original) {
		t.Fatal("wire ordering missing or changed a historical/canonical message")
	}
	normalized, err := toolgateway.NormalizeAgentCodePayload(toolgateway.WorkspaceChangeTool, got)
	if err != nil || !bytes.Equal(normalized, original) {
		t.Fatal("reordered data is not the same edit")
	}
	got[1] = ' '
	if string(v.project(req, layout).Messages[3].ToolCalls[0].Arguments) != raw {
		t.Fatal("request mutated cached projection")
	}
	for _, test := range []string{"id", "arguments", "name", "result", "opaque", "orphan"} {
		t.Run(test, func(t *testing.T) {
			x, y := a, b
			x.ToolCalls = slices.Clone(a.ToolCalls)
			y.ToolResults = slices.Clone(b.ToolResults)
			switch test {
			case "id":
				x.ToolCalls[0].ID = "other"
				y.ToolResults[0].ToolCallID = "other"
			case "arguments":
				x.ToolCalls[0].Arguments = []byte(`{"edit":"other"}`)
			case "name":
				x.ToolCalls[0].Name = "workspace_read"
			case "result":
				y.ToolResults[0].ToolCallID = "other"
			case "opaque":
				x.Replay = &llm.ProviderReplay{}
			case "orphan":
				y.ToolResults = nil
			}
			pair := llm.ChatRequest{Messages: []llm.Message{x, y}}
			if !bytes.Equal(v.project(pair, modelContextLayout{}).Messages[0].ToolCalls[0].Arguments, x.ToolCalls[0].Arguments) {
				t.Fatal("reused unrelated projection")
			}
		})
	}
}

func TestSupervisorEditOrderKeepsIndependentReadBatchCanonicalForRecovery(t *testing.T) {
	proposed := []llm.ToolCall{
		{ID: "list", Name: "workspace_list", Arguments: json.RawMessage(`{"path":".","limit":5,"version":"agent-code-tools.v1"}`)},
		{ID: "glob", Name: "workspace_glob", Arguments: json.RawMessage(`{"pattern":"*.go","limit":5,"version":"agent-code-tools.v1"}`)},
		{ID: "grep", Name: "workspace_grep", Arguments: json.RawMessage(`{"pattern":"*.go","query":"main","case_sensitive":true,"limit":5,"version":"agent-code-tools.v1"}`)},
		{ID: "read", Name: "workspace_read", Arguments: json.RawMessage(`{"path":"main.go","start_line":1,"end_line":8,"version":"agent-code-tools.v1"}`)},
	}
	a, b := llm.Message{Role: "assistant"}, llm.Message{Role: "user"}
	for _, c := range proposed {
		raw, err := toolgateway.NormalizeAgentCodePayload(toolgateway.ToolName(c.Name), c.Arguments)
		if err != nil || bytes.Equal(raw, c.Arguments) {
			t.Fatalf("expected reordered %s: %v", c.Name, err)
		}
		c.ID, c.Arguments = "durable-"+c.ID, raw
		a.ToolCalls = append(a.ToolCalls, c)
		b.ToolResults = append(b.ToolResults, llm.ToolResult{ToolCallID: c.ID, Content: "observed"})
	}
	v := make(supervisorEditViews)
	v.remember(proposed, a.ToolCalls)
	req := llm.ChatRequest{Messages: []llm.Message{a, b}}
	wire := v.project(req, modelContextLayout{})
	for i, c := range wire.Messages[0].ToolCalls {
		raw, err := toolgateway.NormalizeAgentCodePayload(toolgateway.ToolName(c.Name), c.Arguments)
		saved := req.Messages[0].ToolCalls[i]
		if err != nil || !bytes.Equal(raw, saved.Arguments) || !bytes.Equal(c.Arguments, proposed[i].Arguments) ||
			c.ID != saved.ID || c.ID != wire.Messages[1].ToolResults[i].ToolCallID {
			t.Fatalf("lost field order, canonical payload or result pairing for %s: %v", c.Name, err)
		}
	}
	// A different workspace tool must never borrow the previous presentation.
	req.Messages[0].ToolCalls[0].Name = "workspace_glob"
	if !bytes.Equal(v.project(req, modelContextLayout{}).Messages[0].ToolCalls[0].Arguments, a.ToolCalls[0].Arguments) {
		t.Fatal("reused a projection for a different tool")
	}
}

func TestSupervisorEditOrderRejectsUnknownShapes(t *testing.T) {
	approved := json.RawMessage(`{"action":"create","path":"index.html"}`)
	for _, raw := range []string{`{}`, `[]`, `{"path":1,"path":2,"action":"x"}`, `{"path":1,"action":2,"other":0}`, `{"path":"x"}`, `{"path":`} {
		if !bytes.Equal(editObjectInModelOrder([]byte(raw), approved, true), approved) {
			t.Fatal("unexpected shape accepted")
		}
	}
	c := llm.ToolCall{Name: "workspace_read", ID: "durable", Arguments: approved}
	v := make(supervisorEditViews)
	other := c
	other.Arguments = []byte(`{"path":"x","action":"x"}`)
	v.remember([]llm.ToolCall{other}, []llm.ToolCall{c})
	if len(v) != 0 {
		t.Fatal("other tool projection changed")
	}
}

func TestSupervisorEditOrderRestoresOnlyImplicitUniqueCounts(t *testing.T) {
	raw := `{"version":"agent-code-tools.v1","action":"propose_patch","path":"index.html","expected_sha256":"` + strings.Repeat("b", 64) + `","replacements":[{"old_text":"first","new_text":"body"},{"old_text":"second","new_text":"explicit","expected_occurrences":1},{"old_text":"third","new_text":"multi","expected_occurrences":2}]}`
	canonical, err := toolgateway.NormalizeAgentCodePayload(toolgateway.WorkspaceChangeTool, []byte(raw))
	if err != nil || string(canonical) == raw {
		t.Fatalf("expected an inferred count: %v", err)
	}
	c := llm.ToolCall{ID: "accepted", Name: "workspace_change", Arguments: canonical}
	proposal := llm.ToolCall{ID: "wire", Name: c.Name, Arguments: []byte(raw)}
	views := make(supervisorEditViews)
	views.remember([]llm.ToolCall{proposal}, []llm.ToolCall{c})
	if got := string(views[c.ID].ordered); got != raw {
		t.Fatal("lost the original count placement or omitted an explicit count")
	}
	proposal.Arguments = []byte(strings.Replace(raw, `,"expected_occurrences":2`, "", 1))
	views.remember([]llm.ToolCall{proposal}, []llm.ToolCall{c})
	if !bytes.Contains(views[c.ID].ordered, []byte(`"expected_occurrences":2`)) {
		t.Fatal("omitted a multi-match count")
	}
}
