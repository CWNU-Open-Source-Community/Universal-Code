package application

import (
	"context"

	"cyberagent-workbench/internal/toolgateway"
)

func (e *AgentCodeToolExecutor) CheckRunCodeScope(ctx context.Context, scope toolgateway.AgentCodeExecutionScope) error {
	return e.validateScope(ctx, scope, toolgateway.RunCodeTool)
}
