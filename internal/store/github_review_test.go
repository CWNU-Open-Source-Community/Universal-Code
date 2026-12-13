package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/approval"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/githubreview"
)

func TestGitHubReviewListJSONBound(t *testing.T) {
	remaining, err := addGitHubReviewListJSONBytes(maxGitHubReviewListJSONBytes-1, 1)
	if err != nil || remaining != maxGitHubReviewListJSONBytes {
		t.Fatalf("exact aggregate bound: total=%d err=%v", remaining, err)
	}
	if _, err := addGitHubReviewListJSONBytes(remaining, 1); apperror.CodeOf(err) != apperror.CodeResourceExhausted {
		t.Fatalf("overflow code=%s want=%s err=%v", apperror.CodeOf(err),
			apperror.CodeResourceExhausted, err)
	}
}

func TestGitHubReviewLedgerPersistsMetadataWithoutCredentialAndFencesWrites(t *testing.T) {
	ctx := context.Background()
	state, err := Open(filepath.Join(t.TempDir(), "github-review.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	if version, err := state.SchemaVersion(ctx); err != nil || version != LatestSchemaVersion {
		t.Fatalf("schema version=%d want=%d err=%v", version, LatestSchemaVersion, err)
	}
	now := time.Now().UTC().Add(-time.Minute)
	workspace := WorkspaceRecord{ID: "ws-github-review", Name: "github-review",
		RootPath: t.TempDir(), CreatedAt: now}
	if err := state.SaveWorkspace(ctx, workspace); err != nil {
		t.Fatal(err)
	}
	_, run, err := application.NewRunService(state).Create(ctx, application.CreateRunRequest{
		Goal: "review PR", Profile: "code", WorkspaceID: workspace.ID,
		Budget: domain.Budget{MaxTurns: 5, MaxToolCalls: 20}})
	if err != nil {
		t.Fatal(err)
	}
	repository, _ := githubreview.ParseRepository("acme/widget")
	connection := githubreview.Connection{ProtocolVersion: githubreview.ConnectionProtocolVersion,
		ID: "github-acme-widget", Repository: repository,
		Credential: githubreview.CredentialReference{Name: "github-review-token",
			Kind: githubreview.AuthFineGrainedPAT}, Network: githubreview.DefaultNetworkScope(),
		Enabled: true, Generation: 1, CreatedAt: now, UpdatedAt: now}
	storedConnection, replayed, err := state.PutGitHubReviewConnection(ctx, connection, 0)
	if err != nil || replayed || storedConnection.Generation != 1 {
		t.Fatalf("create GitHub review connection: %v replayed=%t %#v", err, replayed, storedConnection)
	}
	if _, replayed, err := state.PutGitHubReviewConnection(ctx, connection, 0); err != nil || !replayed {
		t.Fatalf("idempotent GitHub review connection: %v replayed=%t", err, replayed)
	}
	connection.Enabled = false
	connection.Generation = 2
	connection.UpdatedAt = now.Add(time.Minute)
	if _, replayed, err := state.PutGitHubReviewConnection(ctx, connection, 1); err != nil || replayed {
		t.Fatalf("update GitHub review connection: %v replayed=%t", err, replayed)
	}

	base, head, merge := strings.Repeat("1", 40), strings.Repeat("2", 40), strings.Repeat("3", 40)
	capability := githubreview.CapabilitySnapshot{ProtocolVersion: githubreview.CapabilityProtocolVersion,
		Generation: strings.Repeat("a", 64), APIHost: "api.github.com",
		APIVersion: githubreview.RESTAPIVersion, AccountLogin: "octocat",
		Repository: repository, Credential: connection.Credential,
		Permissions: map[string]string{"metadata": "read", "pull_requests": "write"},
		Read:        true, Reply: true, Resolve: true, Review: true,
		RequestReviewer: true, CapturedAt: now}
	snapshot := githubreview.Snapshot{ProtocolVersion: githubreview.SnapshotProtocolVersion,
		Identity: githubreview.PullRequestIdentity{Repository: repository, Number: 7,
			NodeID: "PR_7", State: "open", BaseRef: "main", BaseSHA: base,
			HeadRef: "feature", HeadSHA: head, MergeBaseSHA: merge, UpdatedAt: now},
		Capability: capability, Title: githubreview.SanitizeRemoteText("title", 1024),
		Body: githubreview.SanitizeRemoteText("body", 1024), Author: "octocat",
		RequestedReviewers: []string{}, Files: []githubreview.ChangedFile{},
		Reviews: []githubreview.Review{}, Threads: []githubreview.ReviewThread{},
		LooseComments: []githubreview.Comment{}, CheckSuites: []githubreview.CheckSuite{},
		CheckRuns: []githubreview.CheckRun{}, Jobs: []githubreview.WorkflowJob{},
		Artifacts: []githubreview.ArtifactMetadata{}, Pagination: []githubreview.PageEvidence{},
		State: githubreview.EvidenceVerified, Omissions: []string{}, FetchedAt: now}
	snapshot.Finalize()
	if _, replayed, err := state.SaveGitHubReviewSnapshot(ctx, connection.ID, snapshot); err != nil || replayed {
		t.Fatalf("save GitHub review snapshot: %v replayed=%t", err, replayed)
	}
	if _, replayed, err := state.SaveGitHubReviewSnapshot(ctx, connection.ID, snapshot); err != nil || !replayed {
		t.Fatalf("replay GitHub review snapshot: %v replayed=%t", err, replayed)
	}
	graph := githubreview.EvidenceGraph{ProtocolVersion: githubreview.EvidenceProtocolVersion,
		SnapshotID: snapshot.ID, SnapshotFingerprint: snapshot.Fingerprint,
		Local: githubreview.LocalBinding{RepositorySHA256: strings.Repeat("4", 64),
			HeadSHA: head, MergeBaseSHA: merge, IndexSHA256: strings.Repeat("5", 64),
			WorktreeSHA256: strings.Repeat("6", 64), StatusSHA256: strings.Repeat("7", 64),
			FileSHA256: map[string]string{}, CapturedAt: now},
		Git: githubreview.GitEvidence{ProtocolVersion: "git-review-diff-evidence.v1",
			DiffSHA256: strings.Repeat("8", 64), CallChainSHA256: strings.Repeat("9", 64),
			ChangedFiles: []string{}, HunkIDs: []string{}, Omissions: []string{}, Complete: true},
		State: githubreview.EvidenceVerified, Mappings: []githubreview.PositionMapping{},
		Omissions: []string{}, Fingerprint: strings.Repeat("a", 64), CreatedAt: now}
	recordID := func(runID string) string {
		return "ghg-" + githubreview.Fingerprint("github-review-evidence-record",
			runID, workspace.ID, graph.Fingerprint)[:32]
	}
	firstEvidence := githubreview.EvidenceRecord{ID: recordID(run.ID), RunID: run.ID,
		WorkspaceID: workspace.ID, Graph: graph}
	if _, replayed, err := state.SaveGitHubReviewEvidence(ctx, firstEvidence); err != nil || replayed {
		t.Fatalf("save first Run evidence: %v replayed=%t", err, replayed)
	}
	_, secondRun, err := application.NewRunService(state).Create(ctx, application.CreateRunRequest{
		Goal: "review the same PR again", Profile: "code", WorkspaceID: workspace.ID,
		Budget: domain.Budget{MaxTurns: 5, MaxToolCalls: 20}})
	if err != nil {
		t.Fatal(err)
	}
	secondEvidence := githubreview.EvidenceRecord{ID: recordID(secondRun.ID), RunID: secondRun.ID,
		WorkspaceID: workspace.ID, Graph: graph}
	if _, replayed, err := state.SaveGitHubReviewEvidence(ctx, secondEvidence); err != nil || replayed {
		t.Fatalf("save second Run evidence: %v replayed=%t", err, replayed)
	}
	if listed, err := state.ListGitHubReviewEvidence(ctx, secondRun.ID, 10); err != nil ||
		len(listed) != 1 || listed[0].RunID != secondRun.ID || listed[0].ID == firstEvidence.ID {
		t.Fatalf("evidence was not isolated by Run: %v %#v", err, listed)
	}

	spec := githubreview.WriteSpec{ProtocolVersion: githubreview.WriteProtocolVersion,
		Operation: githubreview.WriteReply, Identity: snapshot.Identity,
		Credential: connection.Credential, CapabilityGeneration: capability.Generation,
		TargetID: "thread_7", Body: "fixed", Reviewers: []string{},
		LocalChangeSummary: "one hunk", ValidationSummary: "focused checks passed"}
	preview, err := githubreview.NewWritePreview(spec, now)
	if err != nil {
		t.Fatal(err)
	}
	record := githubreview.WriteRecord{ID: preview.ID,
		ProtocolVersion:     githubreview.WriteProtocolVersion,
		OperationKeySHA256:  githubreview.Fingerprint("operation-key", "write-1"),
		RequestFingerprint:  githubreview.Fingerprint("request", preview.ID),
		ApprovalFingerprint: preview.ApprovalFingerprint,
		RunID:               run.ID, SessionID: run.SessionID, WorkspaceID: workspace.ID,
		ConnectionID: connection.ID, Preview: preview, Spec: spec,
		Status: githubreview.OperationProposed, CreatedAt: now}
	// A stored body may include a marker example that new writes must reject.
	quoted := record
	quoted.Spec.Body = "Discussion: <!-- prayu-github-review:example -->"
	quoted.Preview.BodySummary = quoted.Spec.Body
	quoted.Preview.BodySHA256 = githubreview.Fingerprint("body", quoted.Spec.Body)
	quoted.Preview.ID = "ghw-5425386a70430d17f653b8be819f70e3"
	quoted.Preview.IdempotencyMarker = "universal-code-5425386a70430d17f653b8be819f70e3"
	quoted.Preview.ApprovalFingerprint = "2b62a22d02a474e943cd55cf592b7021d69a8cc95f33e57d0dc422096934cc12"
	quoted.ID, quoted.ApprovalFingerprint = quoted.Preview.ID, quoted.Preview.ApprovalFingerprint
	quoted.RequestFingerprint = githubreview.Fingerprint("request", quoted.ID)
	if err := validateGitHubReviewWriteRecord(quoted, false); err != nil {
		t.Fatalf("previously allowed review text blocked ledger reads: %v", err)
	}
	if err := validateGitHubReviewWriteRecord(quoted, true); err == nil {
		t.Fatal("reserved marker was admitted for a new write")
	}
	created, replayed, err := state.CreateGitHubReviewWrite(ctx, record)
	if err != nil || replayed || created.Status != githubreview.OperationProposed {
		t.Fatalf("create GitHub review write: %v replayed=%t %#v", err, replayed, created)
	}
	driftedSpec := spec
	driftedSpec.ValidationSummary = "different reviewed validation"
	driftedPreview, err := githubreview.NewWritePreview(driftedSpec, now)
	if err != nil {
		t.Fatal(err)
	}
	driftedRecord := record
	driftedRecord.Spec = driftedSpec
	driftedRecord.Preview = driftedPreview
	driftedRecord.ApprovalFingerprint = driftedPreview.ApprovalFingerprint
	if _, _, err := state.CreateGitHubReviewWrite(ctx, driftedRecord); apperror.CodeOf(err) != apperror.CodeConflict {
		t.Fatalf("operation key accepted a changed approval summary: %v", err)
	}
	approvalRecord, err := state.EnsureApproval(ctx, approval.Proposal{
		IdempotencyKey: approval.ProposalIdempotencyKey("github.review", record.ID),
		ProposalID:     record.ID, SessionID: run.SessionID, WorkspaceID: workspace.ID,
		ToolName: githubreview.ApprovalToolName, ActionClass: githubreview.ApprovalActionClass, Mode: "per_call",
		Status: approval.StatusPending, RequestFingerprint: preview.ApprovalFingerprint,
		RequestedBy: "operator", CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	decision, err := state.DecideApproval(ctx, approval.DecisionRequest{
		ProposalID:     record.ID,
		IdempotencyKey: approval.ReviewIdempotencyKey("github.review", record.ID, approval.ActionApprove),
		Action:         approval.ActionApprove, ReviewedBy: "operator"})
	if err != nil || decision.Approval.Status != approval.StatusApproved {
		t.Fatalf("approve GitHub review write: %v %#v", err, decision)
	}
	started, replayed, err := state.StartGitHubReviewWrite(ctx, record.ID,
		approvalRecord.ID, preview.ApprovalFingerprint, now.Add(time.Minute))
	if err != nil || replayed || started.Status != githubreview.OperationRunning {
		t.Fatalf("start GitHub review write: %v replayed=%t %#v", err, replayed, started)
	}
	if _, replayed, err := state.StartGitHubReviewWrite(ctx, record.ID,
		approvalRecord.ID, preview.ApprovalFingerprint, now.Add(time.Minute)); err != nil || !replayed {
		t.Fatalf("concurrent GitHub review start was not fenced: %v replayed=%t", err, replayed)
	}
	receipt := githubreview.WriteReceipt{ProtocolVersion: githubreview.ReceiptProtocolVersion,
		ID:        "ghr-" + githubreview.Fingerprint("receipt", preview.ID)[:32],
		PreviewID: preview.ID, Operation: preview.Operation,
		Status: githubreview.ReceiptSucceeded, Identity: preview.Identity,
		TargetID: preview.TargetID, ResultID: "comment_8",
		IdempotencyMarker: preview.IdempotencyMarker,
		StartedAt:         started.StartedAt, CompletedAt: now.Add(2 * time.Minute)}
	completed, replayed, err := state.CompleteGitHubReviewWrite(ctx, record.ID,
		receipt, receipt.CompletedAt)
	if err != nil || replayed || completed.Status != githubreview.OperationSucceeded {
		t.Fatalf("complete GitHub review write: %v replayed=%t %#v", err, replayed, completed)
	}
	if _, replayed, err := state.CompleteGitHubReviewWrite(ctx, record.ID,
		receipt, receipt.CompletedAt); err != nil || !replayed {
		t.Fatalf("terminal GitHub review receipt was not replayed: %v replayed=%t", err, replayed)
	}

	var connectionJSON, snapshotJSON, specJSON string
	if err := state.db.QueryRow(`SELECT network_json FROM github_review_connections WHERE id = ?`,
		connection.ID).Scan(&connectionJSON); err != nil {
		t.Fatal(err)
	}
	if err := state.db.QueryRow(`SELECT snapshot_json FROM github_review_snapshots WHERE id = ?`,
		snapshot.ID).Scan(&snapshotJSON); err != nil {
		t.Fatal(err)
	}
	if err := state.db.QueryRow(`SELECT spec_json FROM github_review_write_operations WHERE id = ?`,
		record.ID).Scan(&specJSON); err != nil {
		t.Fatal(err)
	}
	for _, stored := range []string{connectionJSON, snapshotJSON, specJSON} {
		if strings.Contains(stored, "github_pat_") || strings.Contains(stored, "ghu_") {
			t.Fatal("GitHub review ledger persisted a credential value")
		}
	}
}
