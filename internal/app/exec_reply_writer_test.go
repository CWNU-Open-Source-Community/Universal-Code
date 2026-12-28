package app

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

type unavailableExecReplySink struct{ cause error }

func (w unavailableExecReplySink) Write([]byte) (int, error) { return 0, w.cause }

func TestExecReplySinkFailureDoesNotUndoOrRetryTurn(t *testing.T) {
	for _, mode := range []string{"plain", "--json", "--stream"} {
		t.Run(mode, func(t *testing.T) {
			a, provider, st := newExecTestApp(t)
			cause := errors.New("reply sink has no space")
			failed := unavailableExecReplySink{cause: cause}
			args := []string{"exec", "--workspace", "exec-ws", "--route", provider.Name() + "/model", "Report once"}
			if mode != "plain" {
				args = append(args, mode)
			}
			if mode == "--stream" {
				a.errOut = failed
				a.out = io.Discard
			} else {
				a.out = failed
			}
			err := a.dispatch(t.Context(), args)
			if !errors.Is(err, cause) || !strings.Contains(err.Error(), "write final exec reply") {
				t.Fatalf("error = %v", err)
			}
			runs, listErr := st.ListRuns(t.Context(), domain.RunFilter{})
			if listErr != nil || len(runs) != 1 {
				t.Fatalf("runs=%v err=%v", len(runs), listErr)
			}
			msgs, listErr := st.ListOperatorSteering(t.Context(), runs[0].ID, 10)
			if listErr != nil || len(msgs) != 1 || msgs[0].Status != domain.OperatorSteeringCommitted || len(provider.requests) != 1 {
				t.Fatalf("operator messages=%v model calls=%d err=%v", msgs, len(provider.requests), listErr)
			}
			if !strings.Contains(err.Error(), runs[0].ID) {
				t.Fatal("missing recoverable Run ID")
			}
		})
	}
}

func TestExecReplySinkFailureRetainsStopReason(t *testing.T) {
	a, provider, _ := newExecTestApp(t)
	provider.response = `{"version":"root_lifecycle.v1","action":"wait","message":"Paused reply","reason":"Operator input needed"}`
	a.out = unavailableExecReplySink{cause: errors.New("output device not found")}
	err := a.dispatch(t.Context(), []string{"exec", "--workspace", "exec-ws", "--route", provider.Name() + "/model", "Wait"})
	if err == nil || apperror.ExitCode(err) != 1 || !strings.Contains(err.Error(), "stop_reason=root_wait") || !strings.Contains(err.Error(), "write final exec reply") {
		t.Fatalf("stop or sink failure missing: %v", err)
	}
}

func TestExecTurnOutcomeNeverMasksCancellation(t *testing.T) {
	err := execTurnOutcome(application.OneShotResult{}, context.Canceled, io.ErrClosedPipe)
	if !errors.Is(err, context.Canceled) || apperror.ExitCode(err) != 7 {
		t.Fatalf("cancelled exec returned %v (exit %d)", err, apperror.ExitCode(err))
	}
}
