package httpapi

import (
	"context"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
)

type ThreadExecutionController interface {
	ExecutionState(context.Context, string) (application.ThreadExecutionState, error)
	Interrupt(context.Context, string, string) (application.ThreadExecutionState, error)
}

type ThreadExecutionSnapshotController interface {
	ExecutionStates(context.Context, []string) (map[string]application.ThreadExecutionState, error)
}

type ThreadInterruptRequestView struct {
	Version     string `json:"version"`
	ExecutionID string `json:"execution_id"`
}
