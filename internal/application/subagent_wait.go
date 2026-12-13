package application

import (
	"encoding/json"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func subagentWaitTarget(rounds []domain.SupervisorToolRound) string {
	for _, round := range rounds {
		for _, call := range round.Calls {
			if call.ToolName == string(toolgateway.SubagentControlTool) && call.Status == domain.SupervisorToolCompleted {
				var receipt supervisorToolResultEnvelope
				if json.Unmarshal([]byte(call.ResultJSON), &receipt) == nil && receipt.Metadata["awaiting_agent_id"] != "" {
					return receipt.Metadata["awaiting_agent_id"]
				}
			}
		}
	}
	return ""
}
