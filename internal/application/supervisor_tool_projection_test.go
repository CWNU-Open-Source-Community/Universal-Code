package application

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspace"
)

func TestSupervisorAppliedEditAvoidsReplayingDiff(t *testing.T) {
	for _, tool := range []string{"workspace_change", "workspace_apply"} {
		t.Run(tool, func(t *testing.T) {
			diff := strings.Repeat("+<path d='M0 0 L1 1'/>\n", 1200)
			data := map[string]any{"version": workspace.AgentCodeToolsProtocolVersion, "status": "applied", "review_required": false, "file_written": true,
				"edit_id": "edit-test", "operation": "replace", "path": "index.html", "proposed_sha256": strings.Repeat("a", 64),
				"diff": diff, "apply_arguments": map[string]string{"edit_id": "edit-test"}, "diagnostics": map[string]int{"errors": 2}}
			original, _ := json.Marshal(data)
			envelope := supervisorToolResultEnvelope{Version: supervisorToolResultVersion, Tool: tool, Status: "completed", Stdout: string(original),
				Metadata: map[string]string{"artifact_stdout_id": "artifact", "operation": "replace",
					"artifact_stdout_sha256": strings.Repeat("b", 64), "root_fingerprint": strings.Repeat("c", 64), "capability_generation": strings.Repeat("d", 64)}}
			durable, err := marshalSupervisorToolResultEnvelope(envelope)
			if err != nil {
				t.Fatal(err)
			}
			call := domain.SupervisorToolCall{ToolName: tool, Status: domain.SupervisorToolCompleted, ResultJSON: string(durable)}
			first, err := supervisorToolContextResult(call)
			if err != nil {
				t.Fatal(err)
			}
			next, err := supervisorToolContextResult(call)
			if err != nil || first != next || len(first)*20 >= len(durable) || call.ResultJSON != string(durable) {
				t.Fatalf("unstable or bloated receipt %d / %d", len(first), len(durable))
			}
			var model supervisorToolResultEnvelope
			if json.Unmarshal([]byte(first), &model) != nil || model.Metadata["artifact_stdout_id"] != "artifact" {
				t.Fatal("missing audit reference")
			}
			for _, key := range []string{"artifact_stdout_sha256", "root_fingerprint", "capability_generation"} {
				if model.Metadata[key] != "" || !strings.Contains(call.ResultJSON, envelope.Metadata[key]) {
					t.Fatalf("%s leaked into model view or was removed from audit evidence", key)
				}
			}
			var applied map[string]any
			if json.Unmarshal([]byte(model.Stdout), &applied) != nil || applied["diff"] != nil || applied["diff_omitted"] != true || applied["proposed_sha256"] != data["proposed_sha256"] ||
				applied["apply_arguments"] == nil || applied["diagnostics"] == nil || applied["path"] != "index.html" || applied["edit_id"] != "edit-test" {
				t.Fatal("bad write receipt")
			}
			for _, field := range []string{"review_required", "file_written", "version", "status"} {
				changed := data[field]
				delete(data, field)
				partial, _ := json.Marshal(data)
				data[field] = changed
				envelope.Stdout = string(partial)
				encoded, err := marshalSupervisorToolResultEnvelope(envelope)
				if err != nil {
					t.Fatal(err)
				}
				call.ResultJSON = string(encoded)
				if got, err := supervisorToolContextResult(call); err != nil || got != call.ResultJSON {
					t.Fatalf("modified unconfirmed edit missing %s", field)
				}
			}
		})
	}
}

func TestSupervisorWorkspaceSearchContextKeepsPagesAndReferences(t *testing.T) {
	for tool, entries := range map[string]string{
		"workspace_list": `"items":[{"path":"big","size_bytes":9007199254740993}]`,
		"workspace_glob": `"paths":["assets/a&b.svg"]`,
		"workspace_grep": `"matches":[{"path":"index.html","line":11,"snippet":"\u003cg\u003e\\u003c \u0026"}]`,
	} {
		t.Run(tool, func(t *testing.T) {
			env := supervisorToolResultEnvelope{
				Version: supervisorToolResultVersion, Tool: tool, Status: "completed",
				Metadata: map[string]string{
					"registry": workspace.AgentCodeToolsProtocolVersion, "root_fingerprint": "root",
					"workspace_id": "ws", "truncated": "true", "artifact_stdout_id": "artifact",
					"artifact_stdout_sha256": strings.Repeat("f", 64), "capability_generation": strings.Repeat("a", 64),
					"untrusted_output": "true", "result_count": "1",
				},
				Stdout: `{"protocol_version":"agent-code-tools.v1","workspace_id":"ws","root_fingerprint":"root","truncated":true,"next_cursor":"cursor","future":9007199254740993,` + entries + `}`,
			}
			raw, err := marshalSupervisorToolResultEnvelope(env)
			if err != nil {
				t.Fatal(err)
			}
			call := domain.SupervisorToolCall{ToolName: tool, Status: domain.SupervisorToolCompleted, ResultJSON: string(raw)}
			got, err := supervisorToolContextResult(call)
			if err != nil || len(got) >= len(raw) || call.ResultJSON != string(raw) {
				t.Fatalf("search result bytes %d / %d, error %v", len(got), len(raw), err)
			}
			var view supervisorToolResultEnvelope
			if err := json.Unmarshal([]byte(got), &view); err != nil {
				t.Fatal(err)
			}
			decode := func(text string) any {
				d := json.NewDecoder(strings.NewReader(text))
				d.UseNumber()
				var v any
				if err := d.Decode(&v); err != nil {
					t.Fatal(err)
				}
				return v
			}
			if !reflect.DeepEqual(decode(env.Stdout), decode(view.Stdout)) ||
				view.Metadata["artifact_stdout_id"] != "artifact" || view.Metadata["untrusted_output"] != "true" ||
				view.Metadata["result_count"] != "1" || view.Metadata["artifact_stdout_sha256"] != "" ||
				view.Metadata["capability_generation"] != "" || strings.Count(got, "root_fingerprint") != 1 {
				t.Fatalf("lost search evidence or retained duplicate metadata: %s", got)
			}
			if tool == "workspace_grep" && !strings.Contains(view.Stdout, `<g>\\u003c &`) {
				t.Fatalf("snippet escaped twice: %s", view.Stdout)
			}
			for _, change := range []func(*supervisorToolResultEnvelope){
				func(e *supervisorToolResultEnvelope) { e.Metadata["root_fingerprint"] = "other" },
				func(e *supervisorToolResultEnvelope) { e.Metadata["workspace_id"] = "other" },
				func(e *supervisorToolResultEnvelope) { e.Metadata["truncated"] = "false" },
				func(e *supervisorToolResultEnvelope) { e.Truncated = true },
				func(e *supervisorToolResultEnvelope) { e.Status = "failed" },
				func(e *supervisorToolResultEnvelope) { e.Stdout += "{}" },
			} {
				var e supervisorToolResultEnvelope
				if err := json.Unmarshal(raw, &e); err != nil {
					t.Fatal(err)
				}
				change(&e)
				b, err := marshalSupervisorToolResultEnvelope(e)
				if err != nil {
					t.Fatal(err)
				}
				call.ResultJSON = string(b)
				if v, err := supervisorToolContextResult(call); err != nil || v != call.ResultJSON {
					t.Fatalf("ambiguous result was rewritten: %s %v", v, err)
				}
			}
		})
	}
}
