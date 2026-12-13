package application_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/tools"
)

type programReadPolicy struct{ policy.Checker }

func (p programReadPolicy) CheckToolCall(call tools.Call) policy.Decision {
	if call.Name == "workspace_read" && strings.Contains(call.Args["payload"], "private.txt") {
		return policy.Decision{Reason: "the test workspace policy denies private.txt", Risk: "low"}
	}
	return p.Checker.CheckToolCall(call)
}

func TestCodeChatRunCodeConditionalReadsUseGatewayAndBudget(t *testing.T) {
	ctx := t.Context()
	st, run, root, input := toolBoundaryFixture(t, domain.Budget{MaxTurns: 6, MaxToolCalls: 8})
	if err := os.WriteFile(filepath.Join(root, "private.txt"), []byte("unread-private-marker"), 0o600); err != nil {
		t.Fatal(err)
	}
	const program = `
		const version = "agent-code-tools.v1";
		const dir = await tools.workspace_list({version,path:".",limit:12});
		const glob = await tools.workspace_glob({version,pattern:"*.md",limit:5});
		if (!dir.items.some(item => item.path === glob.paths[0])) return "missing";
		const search = await tools.workspace_grep({version,pattern:glob.paths[0],query:"original",case_sensitive:true,limit:3});
		const match = search.matches[0];
		const file = await tools.workspace_read({version,path:match.path,start_line:match.line,end_line:match.line});
		return {path:file.path,content:file.content.trim()};`
	const protectedProgram = `try { return (await tools.workspace_read({version:"agent-code-tools.v1",path:"private.txt",start_line:1,end_line:1})).content; } catch (error) { return error.message; }`
	const budgetProgram = `try { await tools.workspace_list({version:"agent-code-tools.v1",path:".",limit:1}); } catch (_) {} return "survived budget";`
	call := func(id, code string) *llm.ChatResponse {
		raw, err := json.Marshal(map[string]string{"code": code})
		if err != nil {
			t.Fatal(err)
		}
		return toolResponse(id, "run_code", string(raw))
	}
	provider := &scriptedToolProvider{responses: []*llm.ChatResponse{
		call("conditional", program),
		call("protected", protectedProgram),
		call("budget", budgetProgram),
		textResponse(rootActionResponse(domain.RootActionFinish, "Inspected available source.", "Workspace investigation", "")),
	}}
	turns := toolBoundaryServiceWithPolicy(st, st, provider, programReadPolicy{policy.NewDefaultChecker()})
	input.Content = "Find the original line, check the restricted read, then report."
	if _, err := turns.Execute(ctx, input); err != nil {
		t.Fatal(err)
	}
	requests := provider.Requests()
	if len(requests) != 4 || !slices.ContainsFunc(requests[0].Tools, func(spec llm.ToolSpec) bool { return spec.Name == "run_code" }) {
		t.Fatalf("expected root to see and use run_code in four model calls, got %d", len(requests))
	}
	rounds, err := st.ListRunSupervisorToolRoundsPage(ctx, run.ID, 0, 10)
	if err != nil || len(rounds) != 3 {
		t.Fatalf("rounds=%+v err=%v", rounds, err)
	}
	type programResult struct {
		Result json.RawMessage `json:"result"`
		Calls  int             `json:"tool_calls"`
	}
	results := make(map[string]programResult)
	for i, round := range rounds {
		if len(round.Calls) != 1 {
			t.Fatalf("round %d: %+v", i, round)
		}
		c := round.Calls[0]
		if c.AuthorityJSON == "" || c.AuthorityJSON == "{}" {
			t.Fatal("missing durable workspace authority")
		}
		var entry struct {
			Stdout   string            `json:"stdout"`
			Metadata map[string]string `json:"metadata"`
		}
		if err := json.Unmarshal([]byte(c.ResultJSON), &entry); err != nil {
			t.Fatal(err)
		}
		var args struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal([]byte(c.PayloadJSON), &args); err != nil {
			t.Fatal(err)
		}
		if args.Code == budgetProgram {
			if c.Status != domain.SupervisorToolFailed || !strings.Contains(strings.ToLower(c.ResultJSON), "budget") {
				t.Fatalf("nested Run budget was ignored: %s", c.ResultJSON)
			}
			continue
		}
		var value programResult
		if err := json.Unmarshal([]byte(entry.Stdout), &value); err != nil {
			t.Fatalf("missing program result: %s", c.ResultJSON)
		}
		if !strings.Contains(entry.Metadata["program_reads"], "invocation_id") {
			t.Fatalf("missing nested receipt: %+v", entry.Metadata)
		}
		results[args.Code] = value
	}
	if len(results) != 2 || results[program].Calls != 4 || string(results[program].Result) != `{"path":"README.md","content":"original text"}` ||
		results[protectedProgram].Calls != 1 || !strings.Contains(string(results[protectedProgram].Result), "denies private.txt") {
		t.Fatalf("program results=%+v", results)
	}
	transcript, _ := json.Marshal(requests)
	if strings.Contains(string(transcript), "unread-private-marker") {
		t.Fatal("protected file reached the provider")
	}
	ev, err := st.ListRunEvents(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	var charged []string
	for _, event := range ev {
		if event.Type == events.ToolBudgetChargedEvent {
			var charge struct {
				Tool string `json:"tool_name"`
			}
			if err := json.Unmarshal([]byte(event.PayloadJSON), &charge); err != nil {
				t.Fatal(err)
			}
			charged = append(charged, charge.Tool)
		}
	}
	want := []string{"run_code", "workspace_list", "workspace_glob", "workspace_grep", "workspace_read", "run_code", "workspace_read", "run_code"}
	if !slices.Equal(charged, want) {
		t.Fatalf("charged=%v want=%v", charged, want)
	}
	if _, err := turns.Execute(ctx, input); err != nil || len(provider.Requests()) != 4 {
		t.Fatalf("completed program replay: %v", err)
	}
	usage, err := st.GetToolCallUsage(ctx, run.ID)
	if err != nil || usage.Consumed != 8 {
		t.Fatalf("usage=%+v err=%v", usage, err)
	}
}
