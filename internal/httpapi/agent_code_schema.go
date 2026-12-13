package httpapi

import "github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"

func agentCodeCapabilityNames() []string {
	definitions := toolgateway.AgentCodeToolDefinitions()
	names := make([]string, 0, len(definitions))
	for _, tool := range definitions {
		names = append(names, string(tool.Name))
	}
	return names
}
