package application

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/commandruntimeadapter"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func TestAgentCommandFeedbackMatchesOfferedAdapter(t *testing.T) {
	host := toolgateway.CommandRuntimeDefinitionForAdapter(commandruntimeadapter.HostUnsandboxed("fixture"))
	native := llm.ToolSpec{Name: string(host.Name), Parameters: host.InputSchema}
	sandbox := feedbackToolSpec(t, toolgateway.CommandRuntimeTool)
	for _, tc := range []struct {
		name  string
		spec  llm.ToolSpec
		input string
		want  string
	}{
		{"mixed forms", native, `{"command":"private-script","version":"private-value"}`, "command string"},
		{"advanced run", native, `{"action":"run","commands":["private-script"]}`, "command string"},
		{"existing job", native, `{"action":"read","job_id":"private-id","command":"private-script"}`, "original job_id"},
		{"missing job", native, `{"action":"wait"}`, "current argument schema"},
		{"sandbox", sandbox, `{"command":"private-script"}`, ""},
		{"unknown schema", llm.ToolSpec{Name: native.Name, Parameters: json.RawMessage(`{"type":"object"}`)}, `{"command":"private-script"}`, "current argument schema"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := []llm.ToolCall{{ID: "private-id", Name: native.Name, Arguments: json.RawMessage(tc.input)}}
			got := supervisorToolFeedbackReason(calls, []llm.ToolSpec{tc.spec}, nil, errors.New("private-error"))
			if !strings.Contains(got, tc.want) || strings.Contains(got, "private-") || strings.Contains(got, "command string") != (tc.want == "command string") || !strings.Contains(got, "No tools in this batch were executed") {
				t.Fatalf("wrong command guidance: %s", got)
			}
		})
	}
}
