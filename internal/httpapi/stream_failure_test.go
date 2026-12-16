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
	failure.FailureStage = domain.ThreadFailurePaymentRequired
	if threadRequestObservationView(domain.ThreadRequestObservation{Failure: failure}).FailureStage != domain.ThreadFailurePaymentRequired {
		t.Fatal("missing payment failure stage")
	}
	payment := threadRunRecoveryView(domain.ThreadRunRecovery{FailureStage: failure.FailureStage, ErrorCode: "failed_precondition"})
	if !strings.Contains(payment.Detail, "HTTP 402") {
		t.Fatal("missing payment recovery detail")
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
