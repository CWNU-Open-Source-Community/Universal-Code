package application

import (
	"slices"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

// Each browser definition is usable on its own. In a root request, give
// their common policy once, beside the other host instructions. Only move
// the exact trusted constant, never a tool-supplied string.
func shareAgentBrowserGuidance(request *llm.ChatRequest, textOnly bool) string {
	const prefix = toolgateway.AgentBrowserSharedGuidance + " "
	var tools []llm.ToolSpec
	for i, spec := range request.Tools {
		if !toolgateway.IsBrowserActionTool(toolgateway.ToolName(spec.Name)) ||
			!strings.HasPrefix(spec.Description, prefix+spec.Name+" ") {
			continue
		}
		if tools == nil {
			tools = slices.Clone(request.Tools)
		}
		tools[i].Description = strings.TrimPrefix(spec.Description, prefix)
		if textOnly && spec.Name == string(toolgateway.BrowserScreenshotTool) {
			tools[i].Description = "This model receives no pixels. Use browser_snapshot for checks. Capture only when the user requests an image. " + tools[i].Description
		}
	}
	if tools == nil {
		return ""
	}
	request.Tools = tools
	return toolgateway.AgentBrowserSharedGuidance
}
