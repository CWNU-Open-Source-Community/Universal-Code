package application

import (
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/contextmgr"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/skills"
)

func TestSupervisorSystemPolicySeparatesCommandRuntimeOwnership(t *testing.T) {
	messages := supervisorMessages(nil, "continue", contextmgr.Selection{},
		skills.ContextAssembly{}, skills.ExternalContextAssembly{}, domain.RunModeSnapshot{})
	if len(messages) == 0 || messages[0].Role != "system" {
		t.Fatalf("Supervisor messages do not start with system policy: %#v", messages)
	}
	for _, clause := range []string{
		"Before destructive database operations",
		"never conflate its Job ownership with a user or Debug terminal",
		"Complete accepted work and its requested checks",
		"Claim file changes only from receipts confirming a write",
	} {
		if !strings.Contains(messages[0].Content, clause) {
			t.Fatalf("Supervisor command-runtime policy is missing %q", clause)
		}
	}
	command := llm.ChatRequest{Messages: messages, Tools: []llm.ToolSpec{{Name: "command_runtime"}}}
	exposed := supervisorToolExposureRequest(command, supervisorToolExposureContext{}, 0)
	for _, clause := range []string{
		"explicitly offered command_runtime",
		"network intent shown in its current adapter schema",
		"host adapter may offer network=host without a destination allowlist",
	} {
		if strings.Contains(messages[0].Content, clause) || !strings.Contains(exposed.Messages[0].Content, clause) {
			t.Fatalf("command adapter policy does not follow its schema: %q", clause)
		}
	}
}
