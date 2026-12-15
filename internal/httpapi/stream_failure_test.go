package httpapi

import (
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

func TestThreadModelReplayLimitViews(t *testing.T) {
	failure := &domain.ThreadTurnFailure{FailureStage: domain.ThreadFailureReplayLimit, ErrorCode: "private-code"}
	v := threadRequestObservationView(domain.ThreadRequestObservation{Failure: failure})
	if v.FailureStage != domain.ThreadFailureReplayLimit || v.ErrorCode != "turn_failed" {
		t.Fatal("missing public failure stage")
	}
	failure.FailureStage = "private-code"
	if threadRequestObservationView(domain.ThreadRequestObservation{Failure: failure}).FailureStage != "" {
		t.Fatal("unknown stage escaped")
	}
	recovered := threadRunRecoveryView(domain.ThreadRunRecovery{FailureStage: domain.ThreadFailureReplayLimit, ErrorCode: "failed_precondition"})
	if !strings.Contains(recovered.Detail, "1 MiB") {
		t.Fatal("missing local replay limit")
	}
}
