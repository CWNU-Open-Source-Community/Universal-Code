package httpapi

import "cyberagent-workbench/internal/toolgateway"

func agentCodeCapabilityNames() []string {
	definitions := toolgateway.AgentCodeToolDefinitions()
	names := make([]string, 0, len(definitions))
	for _, tool := range definitions {
		names = append(names, string(tool.Name))
	}
	return names
}
