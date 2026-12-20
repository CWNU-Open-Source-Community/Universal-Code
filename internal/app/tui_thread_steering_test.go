package app

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

func TestTUIObservedCorrectionAndExactWithdrawal(t *testing.T) {
	a, provider, db := newExecContinueTestApp(t)
	ctx := t.Context()
	runs := application.NewRunService(db)
	_, run, err := runs.Create(ctx, application.CreateRunRequest{Goal: "narrow handoff", Profile: "review", WorkspaceID: "exec-ws", ModelRoute: provider.Name() + "/model", Interactive: true})
	if err != nil {
		t.Fatal(err)
	}
	run, err = runs.Start(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := db.AcquireRunExecutionLease(ctx, domain.AcquireRunExecutionLeaseRequest{RunID: run.ID, OwnerID: "tui-observed-turn", TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	step, err := db.BeginSupervisorTurn(ctx, lease.Lease, "old instruction")
	if err != nil {
		t.Fatal(err)
	}
	service := a.newTUIThreadTurns()
	threadID, sid, rid, aid := domain.InitialThreadID(run.ID), run.SessionID, run.ID, step.Checkpoint.AttemptID
	submit := func(attempt, body, key string) (domain.OperatorSteeringMessage, error) {
		return service.SubmitCurrentThreadSteering(ctx, threadID, sid, rid, attempt, body, key)
	}
	const body = "Skip installation; run only tests"
	const key = "tui-correct-old-turn-001"
	if msg, err := submit("an-earlier-attempt", body, key); !errors.Is(err, domain.ErrCurrentSteeringTargetChanged) || msg.ID != "" {
		t.Fatalf("stale attempt accepted: %v %v", msg.ID, err)
	}
	if _, found, err := db.InspectOperatorSteeringOperation(ctx, sid, key); err != nil || found {
		t.Fatalf("stale attempt wrote a message %v %v", found, err)
	}
	var fillerIDs []string
	for i := 0; i < domain.MaxPendingOperatorSteering; i++ {
		r, err := db.EnqueueOperatorSteering(ctx, domain.EnqueueOperatorSteeringRequest{RunID: rid, SessionID: sid, Content: "queue filler", OperationKey: fmt.Sprintf("tui-fill-queue-slot-%02d", i), RequestedBy: tuiSteeringActor})
		if err != nil {
			t.Fatal(err)
		}
		fillerIDs = append(fillerIDs, r.Message.ID)
	}
	if _, err := submit(aid, body, key); !errors.Is(err, domain.ErrCurrentSteeringNotAccepted) {
		t.Fatalf("full queue was not a definite refusal: %v", err)
	}
	if _, seen, err := db.InspectOperatorSteeringOperation(ctx, sid, key); err != nil || seen {
		t.Fatalf("queue refusal created a receipt: %v %v", seen, err)
	}
	for _, id := range fillerIDs {
		if _, err := service.RetractThreadSteering(ctx, threadID, sid, rid, id, "withdraw-"+id); err != nil {
			t.Fatalf("free queue slot (%s): %v", id, err)
		}
	}
	q, err := submit(aid, body, key)
	if err != nil || q.ID == "" || q.TargetAttemptID != aid || q.DeliveryMode != domain.OperatorSteeringCurrentTurn {
		t.Fatalf("correct receipt=%v err=%v", q, err)
	}
	if msg, err := submit("another-attempt", body, key); err == nil || msg.ID != "" {
		t.Fatalf("different target replayed %v %v", msg.ID, err)
	}
	if _, found, err := service.InspectCurrentThreadSteering(ctx, threadID, sid, rid, aid, "changed text", key); err == nil || found {
		t.Fatal("key alone confirmed different content")
	}
	if _, found, err := service.InspectCurrentThreadSteering(ctx, threadID, sid, rid, aid, body, "unknown-operation"); err != nil || found {
		t.Fatal("missing operation treated as sent")
	}
	for _, wrong := range [][3]string{{"wrong-thread", sid, rid}, {threadID, "wrong-session", rid}, {threadID, sid, "wrong-run"}} {
		if _, err := service.RetractThreadSteering(ctx, wrong[0], wrong[1], wrong[2], q.ID, "wrong-scope-retract"); err == nil {
			t.Fatalf("withdrawal accepted wrong scope=%v", wrong)
		}
	}
	if _, err := service.RetractThreadSteering(ctx, threadID, sid, rid, q.ID, "tui-cancel-queued-001"); err != nil {
		t.Fatal(err)
	}
	if latest, ours, err := service.InspectThreadRetraction(ctx, threadID, sid, rid, q.ID, "another-withdrawal"); err != nil || ours || latest.Status != domain.OperatorSteeringCancelled {
		t.Fatalf("another operation claimed cancellation=%v %v %v", latest.Status, ours, err)
	}
	if latest, ours, err := service.InspectThreadRetraction(ctx, threadID, sid, rid, q.ID, "tui-cancel-queued-001"); err != nil || !ours || latest.Status != domain.OperatorSteeringCancelled {
		t.Fatalf("exact receipt lost=%v %v %v", latest.Status, ours, err)
	}
	if recovered, found, err := service.InspectCurrentThreadSteering(ctx, threadID, sid, rid, aid, body, key); err != nil || !found || recovered.ID != q.ID || recovered.Status != domain.OperatorSteeringCancelled {
		t.Fatal("original receipt lost after withdrawal")
	}
	// An unknown or expired context cannot be upgraded to a receipt.
	dead, stop := context.WithCancel(ctx)
	stop()
	if _, ours, err := service.InspectThreadRetraction(dead, threadID, sid, rid, q.ID, "tui-cancel-queued-001"); err == nil || ours {
		t.Fatal("unreadable withdrawal reported confirmed")
	}
	consumed, err := submit(aid, "retain this correction", "tui-correct-frozen-002")
	if err != nil {
		t.Fatal(err)
	}
	claimed, _, err := db.ClaimSupervisorMidTurnSteering(ctx, step.Checkpoint)
	if err != nil || len(claimed) != 1 || claimed[0].ID != consumed.ID {
		t.Fatalf("withdrawn correction leaked to model boundary=%v err=%v", claimed, err)
	}
	latest, err := service.RetractThreadSteering(ctx, threadID, sid, rid, consumed.ID, "tui-cancel-frozen-002")
	if err == nil || !latest.Prepared || latest.Status != domain.OperatorSteeringPending {
		t.Fatalf("model-owned correction retracted %v %v", latest, err)
	}
	other, err := db.EnqueueOperatorSteering(ctx, domain.EnqueueOperatorSteeringRequest{RunID: rid, SessionID: sid, Content: "other caller", RequestedBy: "another_caller", OperationKey: "other-caller-message"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.RetractThreadSteering(ctx, threadID, sid, rid, other.Message.ID, "tui-cancel-other-001"); err == nil {
		t.Fatal("withdrew another source")
	}
	if after, err := db.GetOperatorSteering(ctx, other.Message.ID); err != nil || after.Status != domain.OperatorSteeringPending {
		t.Fatalf("affected foreign item=%v, err=%v", after, err)
	}
}
