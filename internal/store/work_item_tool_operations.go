package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runmutation"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

// Bind a run-memory operation to the live actor and the exact model call that
// was charged. Worker sessions belong to the child, not to the parent Run.
func requireChargedMemorySessionTx(ctx context.Context, tx *sql.Tx, call toolgateway.ToolCall) (string, error) {
	var missionID string
	err := tx.QueryRowContext(ctx, `SELECT r.mission_id FROM run_tool_calls c
		JOIN runs r ON r.id=c.run_id JOIN missions m ON m.id=r.mission_id
		JOIN sessions s ON s.id=c.session_id AND COALESCE(s.workspace_id,'')=COALESCE(m.workspace_id,'')
		WHERE c.id=? AND c.run_id=? AND c.session_id=? AND c.workspace_id=? AND COALESCE(m.workspace_id,'')=?
		AND c.tool_name=? AND c.action_class='run_memory' AND r.status='running' AND s.status='active'`,
		call.InvocationID, call.RunID, call.SessionID, call.WorkspaceID, call.WorkspaceID, call.Name).Scan(&missionID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", apperror.New(apperror.CodePolicyDenied, "memory tool call does not belong to this active Run and workspace")
	}
	return missionID, err
}

func requireRootMemoryCallTx(ctx context.Context, tx *sql.Tx, call toolgateway.ToolCall) error {
	if call.RequestedBy != "run_supervisor" || call.SpecialistToolCallID != "" || call.AgentID == "" {
		return apperror.New(apperror.CodePolicyDenied, "a recorded root model call is required")
	}
	run, _, err := requireActiveSupervisorAttemptTx(ctx, tx, domain.SupervisorCheckpoint{RunID: call.RunID,
		AttemptID: call.AgentAttemptID, NextTurn: call.SupervisorTurn, LeaseID: call.LeaseID, LeaseGeneration: call.LeaseGeneration})
	if err != nil {
		return err
	}
	root, found, err := getRootAgentTx(ctx, tx, run.ID)
	if err != nil {
		return err
	}
	if !found || root.ID != call.AgentID || root.ActiveAttemptID != call.AgentAttemptID || root.SessionID != call.SessionID || run.SessionID != call.SessionID {
		return apperror.New(apperror.CodePolicyDenied, "memory tool caller differs from the active root agent")
	}
	source, started, err := getSupervisorApprovalCallTx(ctx, tx, call.RunID, call.SupervisorToolCallID)
	if err != nil {
		return err
	}
	if !started || source.Status != domain.SupervisorToolPending || source.AgentID != call.AgentID ||
		source.AgentAttemptID != call.AgentAttemptID || source.Turn != call.SupervisorTurn ||
		source.ToolName != string(call.Name) || source.PayloadJSON != string(call.Payload) ||
		call.OperationKey != runmutation.SupervisorToolOperationKey(call.RunID, source.Turn, source.ToolName, source.PayloadJSON) {
		return apperror.New(apperror.CodeConflict, "memory tool call differs from the recorded root request")
	}
	return nil
}

func requireWorkItemToolCallTx(ctx context.Context, tx *sql.Tx, call toolgateway.ToolCall) (string, error) {
	if !toolgateway.IsWorkItemTool(call.Name) {
		return "", apperror.New(apperror.CodeInvalidArgument, "unsupported work item tool")
	}
	missionID, err := requireChargedMemorySessionTx(ctx, tx, call)
	if err != nil {
		return "", err
	}
	if call.RequestedBy != "specialist_runner" {
		return missionID, requireRootMemoryCallTx(ctx, tx, call)
	}
	ref := domain.AgentAttemptRef{RunID: call.RunID, AgentID: call.AgentID, AttemptID: call.AgentAttemptID}
	stored, err := getSpecialistToolCallTx(ctx, tx, ref, call.SpecialistToolCallID)
	if err != nil {
		return "", err
	}
	pin, err := toolgateway.DecodeWorkerMemoryAuthority(json.RawMessage(stored.AuthorityJSON), call.Name)
	if err != nil {
		return "", err
	}
	var matchesBinding bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM specialist_tool_bindings WHERE
		agent_attempt_id=? AND worker_profile_json=? AND brief_fingerprint=?)`,
		ref.AttemptID, pin.WorkerProfileJSON, pin.BriefFingerprint).Scan(&matchesBinding)
	if err != nil {
		return "", err
	}
	root, found, err := getRootAgentTx(ctx, tx, call.RunID)
	if err != nil {
		return "", err
	}
	if !found || !matchesBinding || root.Terminal() || pin.ParentAgentID != root.ID || call.RootAgentID != root.ID ||
		call.OperationKey != domain.SpecialistToolApprovalID(ref, call.SpecialistToolCallID) ||
		call.Role != domain.AgentRoleSpecialist || pin.RunID != ref.RunID || pin.AgentID != ref.AgentID ||
		pin.AttemptID != ref.AttemptID || pin.SessionID != call.SessionID || pin.WorkspaceID != call.WorkspaceID ||
		pin.PermissionSnapshotID != call.PermissionSnapshotID || pin.PermissionRevision != call.PermissionRevision ||
		pin.PermissionMode != call.PermissionMode || pin.PermissionGeneration != call.PermissionGeneration ||
		pin.PermissionRuntimeEpoch != call.PermissionRuntimeEpoch || pin.RunAuthorizationFence != call.RunAuthorizationFence {
		return "", apperror.New(apperror.CodePolicyDenied, "work item caller differs from its delegated worker")
	}
	if err := validateSpecialistApprovalPermissionTx(ctx, tx, ref.RunID, stored.AuthorityJSON); err != nil {
		return "", err
	}
	_, err = validateSpecialistToolSourceTx(ctx, tx, domain.SpecialistToolSource{Ref: ref,
		CallID: call.SpecialistToolCallID, SessionID: call.SessionID, WorkspaceID: call.WorkspaceID, Name: string(call.Name),
		PayloadJSON: string(call.Payload), AuthorityJSON: stored.AuthorityJSON, ChargeID: call.InvocationID,
		LeaseID: call.LeaseID, LeaseGeneration: call.LeaseGeneration, RequireStarted: true})
	return missionID, err
}

func (s *SQLiteStore) ValidateWorkItemToolCall(ctx context.Context, call toolgateway.ToolCall) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := requireWorkItemToolCallTx(ctx, tx, call); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLiteStore) ApplyWorkItemToolTransition(ctx context.Context, call toolgateway.ToolCall, itemID string,
	prepare func(domain.WorkItem, string) (domain.WorkItem, events.Event, error),
) (toolgateway.WorkItemTransitionResult, error) {
	var result toolgateway.WorkItemTransitionResult
	if call.Name != toolgateway.WorkItemTransitionTool || call.OperationKey == "" {
		return result, apperror.New(apperror.CodeInvalidArgument, "a work item transition operation is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	missionID, err := requireWorkItemToolCallTx(ctx, tx, call)
	if err != nil {
		return result, err
	}
	item, err := getWorkItemTx(ctx, tx, itemID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (item.RunID != call.RunID || item.OwnerAgentID != call.AgentID)) {
		return result, apperror.New(apperror.CodeNotFound, "no work item with this ID is assigned to you in this Run")
	}
	if err != nil {
		return result, err
	}
	key := runmutation.OperationKeyDigest(string(call.Name), call.RunID, call.OperationKey)
	intent := runmutation.Fingerprint("work_item_transition.v1", call.RunID, call.SessionID, call.WorkspaceID, call.AgentID, item.ID, string(call.Payload))
	var storedIntent string
	err = tx.QueryRowContext(ctx, `SELECT request_fingerprint,work_item_id,status,version FROM work_item_transition_operations
		WHERE operation_key_digest=?`, key).Scan(&storedIntent, &result.WorkItemID, &result.Status, &result.Version)
	if err == nil {
		if storedIntent != intent {
			return toolgateway.WorkItemTransitionResult{}, apperror.New(apperror.CodeConflict, "work item operation key already has different intent")
		}
		return result, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return result, err
	}
	updated, event, err := prepare(item, missionID)
	if err != nil {
		return result, err
	}
	if updated.Version != item.Version {
		if err := updateWorkItemTx(ctx, tx, updated, item.Version, event); err != nil {
			return result, err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO work_item_transition_operations
		(operation_key_digest,request_fingerprint,invocation_id,work_item_id,status,version) VALUES (?,?,?,?,?,?)`,
		key, intent, call.InvocationID, item.ID, updated.Status, updated.Version)
	if err != nil {
		return result, err
	}
	result.WorkItemID, result.Status, result.Version = item.ID, updated.Status, updated.Version
	return result, tx.Commit()
}
