package toolgateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestWorkspaceInputFeedbackMatchesUTF8Limits(t *testing.T) {
	for _, tc := range []struct {
		name  ToolName
		field string
		limit int
		args  map[string]string
		want  []string
	}{
		{RunCodeTool, "code", maxProgramSourceBytes, map[string]string{}, []string{"read-only", "cannot create or edit files", "16384 UTF-8 bytes"}},
		{WorkspaceChangeTool, "content", MaxFileWritePayloadBytes, map[string]string{
			"version": AgentCodeRegistryVersion, "action": "create", "path": "private-name", "expected_sha256": "missing",
		}, []string{"action='create'", "expected_sha256='missing'", "262144 UTF-8 bytes"}},
	} {
		t.Run(string(tc.name), func(t *testing.T) {
			def, ok := SupervisorToolDefinition(tc.name)
			var schema struct {
				MaxBytes   int `json:"x-maxBytes"`
				Properties map[string]struct {
					MaxBytes    int    `json:"x-maxBytes"`
					Description string `json:"description"`
				} `json:"properties"`
			}
			if !ok || json.Unmarshal(def.InputSchema, &schema) != nil {
				t.Fatal("missing input schema")
			}
			field := schema.Properties[tc.field]
			limit := fmt.Sprintf("%d UTF-8 bytes", tc.limit)
			maxBytes, bodyBytes, hintField := field.MaxBytes, tc.limit, tc.field
			if tc.name == WorkspaceChangeTool {
				maxBytes, hintField = schema.MaxBytes, "encoded arguments"
				tc.args[tc.field] = ""
				empty, _ := json.Marshal(tc.args)
				bodyBytes -= len(empty)
			}
			if maxBytes != tc.limit || !strings.Contains(field.Description, limit) {
				t.Fatalf("inaccurate byte limit in schema: %+v", field)
			}
			for _, part := range tc.want {
				if !strings.Contains(def.Description, part) {
					t.Fatalf("tool description missing %q", part)
				}
			}
			tc.args[tc.field] = strings.Repeat("文", bodyBytes/3) + strings.Repeat("x", bodyBytes%3)
			encoded, _ := json.Marshal(tc.args)
			if _, err := NormalizeSupervisorToolPayload(tc.name, encoded); err != nil {
				t.Fatalf("rejected exactly %d bytes: %v", tc.limit, err)
			}
			tc.args[tc.field] += "x"
			encoded, _ = json.Marshal(tc.args)
			_, err := NormalizeSupervisorToolPayload(tc.name, encoded)
			hint := ToolInputFeedback(fmt.Errorf("private wrapper: %w", err))
			if err == nil || !strings.Contains(hint, limit) || !strings.Contains(hint, hintField) ||
				strings.Contains(hint, "文") || strings.Contains(hint, "private") {
				t.Fatalf("unsafe or missing byte-limit hint: %q", hint)
			}
		})
	}
}

func TestToolInputFeedbackExcludesArbitraryErrors(t *testing.T) {
	if hint := ToolInputFeedback(errors.New("unknown field private-name")); hint != "" {
		t.Fatalf("ordinary error disclosed: %q", hint)
	}
	_, err := NormalizeSupervisorToolPayload(WorkspaceChangeTool, json.RawMessage(`{"action":"private-name","content":"secret"}`))
	if err == nil || ToolInputFeedback(err) != "" {
		t.Fatalf("untrusted action escaped the gateway: %v", err)
	}
}
