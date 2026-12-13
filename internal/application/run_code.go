package application

import (
	"context"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func (e *AgentCodeToolExecutor) CheckRunCodeScope(ctx context.Context, scope toolgateway.AgentCodeExecutionScope) error {
	return e.validateScope(ctx, scope, toolgateway.RunCodeTool)
}
