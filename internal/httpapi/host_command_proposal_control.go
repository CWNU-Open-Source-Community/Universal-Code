package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runner"
)

const (
	HostCommandProposalCollectionPathTemplate = "/api/v1/runs/{run_id}/host-command-proposals"
	HostCommandProposalDetailPathTemplate     = "/api/v1/runs/{run_id}/host-command-proposals/{proposal_id}"
	HostCommandProposalResumePathTemplate     = "/api/v1/runs/{run_id}/host-command-proposals/{proposal_id}/resume"
)

type HostCommandProposalController interface {
	List(context.Context, string, int) ([]application.HostCommandProposalView, error)
	Get(context.Context, string) (application.HostCommandProposalView, error)
}

type RiskEscalationResumeController interface {
	ResumeRiskEscalation(context.Context, application.ResumeRiskEscalationRequest) (
		application.ResumeRiskEscalationResult, error)
}

type HostCommandProposalReviewView struct {
	ID                           string `json:"id"`
	Decision                     string `json:"decision"`
	ReviewedBy                   string `json:"reviewed_by"`
	Reason                       string `json:"reason"`
	SingleUseExecutionAuthorized bool   `json:"single_use_execution_authorized"`
	CapabilityGrant              bool   `json:"capability_grant"`
	CreatedAt                    string `json:"created_at"`
}

type HostCommandProposalResultView struct {
	ID                    string `json:"id"`
	Status                string `json:"status"`
	SourceKind            string `json:"source_kind"`
	SourceRef             string `json:"source_ref"`
	ContentSHA256         string `json:"content_sha256"`
	InstructionAuthorized bool   `json:"instruction_authorized"`
	RawOutputPersisted    bool   `json:"raw_output_persisted"`
	AutomaticRetryAllowed bool   `json:"automatic_retry_allowed"`
	CreatedAt             string `json:"created_at"`
}

type HostCommandExecutionReceiptView struct {
	RequestID               string `json:"request_id"`
	Backend                 string `json:"backend"`
	ExitCode                int    `json:"exit_code"`
	StdoutObservedBytes     int64  `json:"stdout_observed_bytes"`
	StdoutCapturedBytes     int    `json:"stdout_captured_bytes"`
	StdoutPrefixSHA256      string `json:"stdout_prefix_sha256"`
	StdoutTruncated         bool   `json:"stdout_truncated"`
	StderrObservedBytes     int64  `json:"stderr_observed_bytes"`
	StderrCapturedBytes     int    `json:"stderr_captured_bytes"`
	StderrPrefixSHA256      string `json:"stderr_prefix_sha256"`
	StderrTruncated         bool   `json:"stderr_truncated"`
	StartedAt               string `json:"started_at"`
	CompletedAt             string `json:"completed_at"`
	TimedOut                bool   `json:"timed_out"`
	Cancelled               bool   `json:"cancelled"`
	OutputLimitExceeded     bool   `json:"output_limit_exceeded"`
	TreeReaped              bool   `json:"tree_reaped"`
	NonSandboxed            bool   `json:"non_sandboxed"`
	RestrictedToken         bool   `json:"restricted_token"`
	LowIntegrityToken       bool   `json:"low_integrity_token"`
	JobAssignedAtCreation   bool   `json:"job_assigned_at_creation"`
	KillOnJobClose          bool   `json:"kill_on_job_close"`
	ActiveProcessLimit      int    `json:"active_process_limit"`
	JobMemoryLimit          int64  `json:"job_memory_limit"`
	StdinClosed             bool   `json:"stdin_closed"`
	EnvironmentInherited    bool   `json:"environment_inherited"`
	NetworkRequested        bool   `json:"network_requested"`
	PersistentProcess       bool   `json:"persistent_process"`
	ProductExecutionEnabled bool   `json:"product_execution_enabled"`
}

type HostCommandProposalView struct {
	Continuation               *application.ApprovalContinuationResult `json:"continuation,omitempty"`
	ID                         string                                  `json:"id"`
	ProtocolVersion            string                                  `json:"protocol_version"`
	PolicyVersion              string                                  `json:"policy_version"`
	RunID                      string                                  `json:"run_id"`
	MissionID                  string                                  `json:"mission_id"`
	SessionID                  string                                  `json:"session_id"`
	WorkspaceID                string                                  `json:"workspace_id"`
	ExecutablePath             string                                  `json:"executable_path"`
	ExecutableSHA256           string                                  `json:"executable_sha256"`
	Argv                       []string                                `json:"argv"`
	WorkingDirectory           string                                  `json:"working_directory"`
	EnvironmentPolicy          string                                  `json:"environment_policy"`
	EnvironmentKeys            []string                                `json:"environment_keys"`
	EnvironmentSHA256          string                                  `json:"environment_sha256"`
	NetworkIntent              string                                  `json:"network_intent"`
	TimeoutMilliseconds        int64                                   `json:"timeout_milliseconds"`
	Purpose                    string                                  `json:"purpose"`
	SpecFingerprint            string                                  `json:"spec_fingerprint"`
	PermissionMode             string                                  `json:"permission_mode"`
	PermissionRevision         int64                                   `json:"permission_revision"`
	OperatorReviewRequired     bool                                    `json:"operator_review_required"`
	NonSandboxed               bool                                    `json:"non_sandboxed"`
	AutomaticRetryAllowed      bool                                    `json:"automatic_retry_allowed"`
	InstructionAuthorized      bool                                    `json:"instruction_authorized"`
	ExecutionAuthorized        bool                                    `json:"execution_authorized"`
	CapabilityGrant            bool                                    `json:"capability_grant"`
	Fingerprint                string                                  `json:"fingerprint"`
	CreatedAt                  string                                  `json:"created_at"`
	Review                     *HostCommandProposalReviewView          `json:"review,omitempty"`
	Result                     *HostCommandProposalResultView          `json:"result,omitempty"`
	Receipt                    *HostCommandExecutionReceiptView        `json:"receipt,omitempty"`
	ReviewReplayed             bool                                    `json:"review_replayed,omitempty"`
	ExecutionReplayed          bool                                    `json:"execution_replayed,omitempty"`
	UntrustedEvidence          string                                  `json:"untrusted_evidence,omitempty"`
	SavedOutput                *HostCommandSavedOutputView             `json:"saved_output,omitempty"`
	EvidenceInstructionTrust   bool                                    `json:"evidence_instruction_authorized"`
	State                      string                                  `json:"state,omitempty"`
	SupervisorTurn             int                                     `json:"supervisor_turn,omitempty"`
	SupervisorToolCallID       string                                  `json:"supervisor_tool_call_id,omitempty"`
	ToolInvocationID           string                                  `json:"tool_invocation_id,omitempty"`
	ModeSnapshotID             string                                  `json:"mode_snapshot_id,omitempty"`
	ModeRevision               int64                                   `json:"mode_revision,omitempty"`
	InteractionSnapshotID      string                                  `json:"interaction_snapshot_id,omitempty"`
	InteractionRevision        int64                                   `json:"interaction_revision,omitempty"`
	ExecutionProfileSnapshotID string                                  `json:"execution_profile_snapshot_id,omitempty"`
	ExecutionProfileRevision   int64                                   `json:"execution_profile_revision,omitempty"`
	PermissionSnapshotID       string                                  `json:"permission_snapshot_id,omitempty"`
	WorkspaceRootFingerprint   string                                  `json:"workspace_root_fingerprint,omitempty"`
	CapabilityGeneration       string                                  `json:"capability_generation,omitempty"`
	ScopeFingerprint           string                                  `json:"scope_fingerprint,omitempty"`
	RiskKinds                  []string                                `json:"risk_kinds,omitempty"`
	NetworkTargets             []string                                `json:"network_targets,omitempty"`
	NetworkPurpose             string                                  `json:"network_purpose,omitempty"`
	CredentialKinds            []string                                `json:"credential_kinds,omitempty"`
	HostPaths                  []string                                `json:"host_paths,omitempty"`
	PolicyCode                 string                                  `json:"policy_code,omitempty"`
	PolicyReason               string                                  `json:"policy_reason,omitempty"`
	RequestedTool              string                                  `json:"requested_tool,omitempty"`
	OtherRiskReason            string                                  `json:"other_risk_reason,omitempty"`
	MaxOutputBytes             int64                                   `json:"max_output_bytes,omitempty"`
	ActiveProcessLimit         int                                     `json:"active_process_limit,omitempty"`
	ProcessMemoryBytes         int64                                   `json:"process_memory_bytes,omitempty"`
	ApprovalID                 string                                  `json:"approval_id,omitempty"`
	ApprovalStatus             string                                  `json:"approval_status,omitempty"`
	GrantID                    string                                  `json:"grant_id,omitempty"`
	GrantGeneration            int64                                   `json:"grant_generation,omitempty"`
	GrantMaxUses               int                                     `json:"grant_max_uses,omitempty"`
	GrantUsesRemaining         *int                                    `json:"grant_uses_remaining,omitempty"`
	GrantExpiresAt             string                                  `json:"grant_expires_at,omitempty"`
	GrantConsumptionID         string                                  `json:"grant_consumption_id,omitempty"`
	InvalidationReason         string                                  `json:"invalidation_reason,omitempty"`
	Uncertain                  bool                                    `json:"uncertain,omitempty"`
}

type hostCommandProposalRoute int

const (
	hostCommandProposalCollection hostCommandProposalRoute = iota + 1
	hostCommandProposalDetail
	hostCommandProposalResume
)

func matchHostCommandProposalPath(requestPath string) (
	runID string, proposalID string, route hostCommandProposalRoute, matched bool,
) {
	const prefix = "/api/v1/runs/"
	if !strings.HasPrefix(requestPath, prefix) {
		return "", "", 0, false
	}
	segments := strings.Split(strings.TrimPrefix(requestPath, prefix), "/")
	if len(segments) == 2 && segments[0] != "" &&
		segments[1] == "host-command-proposals" {
		return segments[0], "", hostCommandProposalCollection, true
	}
	if len(segments) == 3 && segments[0] != "" &&
		segments[1] == "host-command-proposals" && segments[2] != "" {
		return segments[0], segments[2], hostCommandProposalDetail, true
	}
	if len(segments) == 4 && segments[0] != "" &&
		segments[1] == "host-command-proposals" && segments[2] != "" &&
		segments[3] == "resume" {
		return segments[0], segments[2], hostCommandProposalResume, true
	}
	return "", "", 0, false
}

func (a *API) serveHostCommandProposal(writer http.ResponseWriter,
	request *http.Request, requestID string, runID string, proposalID string,
	route hostCommandProposalRoute,
) {

	if err := validatePathIdentity(runID); err != nil {
		a.writeError(writer, requestID, err, 0)
		return
	}
	if proposalID != "" {
		if err := validatePathIdentity(proposalID); err != nil {
			a.writeError(writer, requestID, err, 0)
			return
		}
	}
	if route == hostCommandProposalResume {
		a.serveHostCommandProposalResume(writer, request, requestID, runID, proposalID)
		return
	}
	if !a.authorized(request, a.tokenHash) {
		writer.Header().Set("WWW-Authenticate", `Bearer realm="Universal-Code API"`)
		a.writeError(writer, requestID, apperror.New(apperror.CodePolicyDenied,
			"valid bearer authorization is required"), http.StatusUnauthorized)
		return
	}
	if request.Method != http.MethodGet {
		writer.Header().Set("Allow", http.MethodGet)
		a.writeError(writer, requestID, apperror.New(apperror.CodeInvalidArgument,
			"host command proposal read endpoint only supports GET"),
			http.StatusMethodNotAllowed)
		return
	}
	if request.ContentLength != 0 || len(request.TransferEncoding) != 0 {
		a.writeError(writer, requestID, apperror.New(apperror.CodeInvalidArgument,
			"host command proposal reads cannot contain a body"), 0)
		return
	}
	if route == hostCommandProposalCollection {
		a.serveHostCommandProposalList(writer, request, requestID, runID)
		return
	}
	if err := rejectQuery(request.URL.Query()); err != nil {
		a.writeError(writer, requestID, err, 0)
		return
	}
	view, err := a.hostCommandProposalController.Get(request.Context(), proposalID)
	if err != nil {
		a.writeError(writer, requestID, err, 0)
		return
	}
	if view.RunID() != runID {
		a.writeError(writer, requestID, apperror.New(apperror.CodeNotFound,
			"host command proposal was not found for this Run"), 0)
		return
	}
	a.writeSuccess(writer, requestID,
		hostCommandProposalView(view, false, false, view.SavedEvidence), nil)
}

func (a *API) serveHostCommandProposalList(writer http.ResponseWriter,
	request *http.Request, requestID string, runID string,
) {
	values := request.URL.Query()
	if err := validateSingleQueryValues(values, "limit"); err != nil {
		a.writeError(writer, requestID, err, 0)
		return
	}
	pageRequest, err := parsePage(values, request.URL.Path)
	if err != nil {
		a.writeError(writer, requestID, err, 0)
		return
	}
	views, err := a.hostCommandProposalController.List(
		request.Context(), runID, pageRequest.Limit)
	if err != nil {
		a.writeError(writer, requestID, err, 0)
		return
	}
	response := make([]HostCommandProposalView, 0, len(views))
	for _, view := range views {
		if view.RunID() != runID {
			a.writeError(writer, requestID, apperror.New(apperror.CodeInternal,
				"host command proposal list crossed its Run boundary"), 0)
			return
		}
		response = append(response,
			hostCommandProposalView(view, false, false, ""))
	}
	a.writeSuccess(writer, requestID, response, &Page{Limit: pageRequest.Limit})
}

func (a *API) serveHostCommandProposalResume(writer http.ResponseWriter,
	request *http.Request, requestID string, runID string, proposalID string,
) {
	if !a.authorized(request, a.controlTokenHash) {
		writer.Header().Set("WWW-Authenticate", `Bearer realm="Universal-Code Control API"`)
		a.writeError(writer, requestID, apperror.New(apperror.CodePolicyDenied,
			"valid control bearer authorization is required"), http.StatusUnauthorized)
		return
	}
	if request.Method != http.MethodPost {
		writer.Header().Set("Allow", http.MethodPost)
		a.writeError(writer, requestID, apperror.New(apperror.CodeInvalidArgument,
			"historical command resume only supports POST"), http.StatusMethodNotAllowed)
		return
	}
	if request.ContentLength != 0 || len(request.TransferEncoding) != 0 {
		a.writeError(writer, requestID, apperror.New(apperror.CodeInvalidArgument, "historical command resume cannot contain execution or approval parameters"), 0)
		return
	}
	if err := rejectQuery(request.URL.Query()); err != nil {
		a.writeError(writer, requestID, err, 0)
		return
	}
	current, err := a.hostCommandProposalController.Get(request.Context(), proposalID)
	if err != nil {
		a.writeError(writer, requestID, err, 0)
		return
	}
	if current.RunID() != runID || current.ID() != proposalID {
		a.writeError(writer, requestID, apperror.New(apperror.CodeNotFound, "historical command was not found for this Run"), 0)
		return
	}
	if !a.runExecutionEnabled {
		a.writeError(writer, requestID, apperror.New(apperror.CodeFailedPrecondition, "Run continuation is unavailable"), 0)
		return
	}
	response := hostCommandProposalView(current, true, true, current.SavedEvidence)
	if current.RiskEscalation != nil {
		controller, ok := any(a.runExecutionController).(RiskEscalationResumeController)
		if !ok {
			a.writeError(writer, requestID, apperror.New(apperror.CodeFailedPrecondition, "historical risk continuation is unavailable"), 0)
			return
		}
		if _, err := controller.ResumeRiskEscalation(request.Context(), application.ResumeRiskEscalationRequest{
			Version: application.RiskEscalationResumeProtocolVersion, RunID: runID, ProposalID: proposalID,
		}); err != nil {
			a.writeError(writer, requestID, err, 0)
			return
		}
	} else {
		if current.Result == nil && (current.Review == nil || current.Review.Decision != runner.HostCommandReviewDeny) {
			a.writeError(writer, requestID, apperror.New(apperror.CodeFailedPrecondition, "historical command has no saved result or denial"), 0)
			return
		}
		response.Continuation = a.resumeReviewedProposal(request.Context(), runID, "host_command", proposalID)
		if response.Continuation == nil {
			a.writeError(writer, requestID, apperror.New(apperror.CodeFailedPrecondition, "historical command continuation is unavailable"), 0)
			return
		}
	}
	a.writeSuccessStatus(writer, requestID, response, nil, http.StatusAccepted)
}
func hostCommandProposalView(view application.HostCommandProposalView,
	reviewReplayed bool, executionReplayed bool, evidence string,
) HostCommandProposalView {
	if view.RiskEscalation != nil {
		return riskEscalationProposalView(view, reviewReplayed,
			executionReplayed, evidence)
	}
	proposal := view.Proposal
	spec := proposal.Spec
	result := HostCommandProposalView{
		ID: proposal.ID, ProtocolVersion: proposal.ProtocolVersion,
		PolicyVersion: proposal.PolicyVersion, RunID: proposal.RunID,
		MissionID: proposal.MissionID, SessionID: proposal.SessionID,
		WorkspaceID:    proposal.WorkspaceID,
		ExecutablePath: spec.ExecutablePath, ExecutableSHA256: spec.ExecutableSHA256,
		Argv: append([]string(nil), spec.Argv...), WorkingDirectory: spec.WorkingDirectory,
		EnvironmentPolicy: spec.EnvironmentPolicy,
		EnvironmentKeys:   append([]string(nil), spec.EnvironmentKeys...),
		EnvironmentSHA256: spec.EnvironmentSHA256,
		NetworkIntent:     string(spec.NetworkIntent), TimeoutMilliseconds: spec.TimeoutMilliseconds,
		Purpose: spec.Purpose, SpecFingerprint: spec.Fingerprint,
		PermissionMode:         string(proposal.PermissionMode),
		PermissionRevision:     proposal.PermissionRevision,
		OperatorReviewRequired: true, NonSandboxed: true,
		AutomaticRetryAllowed: false,
		InstructionAuthorized: proposal.InstructionAuthorized,
		ExecutionAuthorized:   proposal.ExecutionAuthorized,
		CapabilityGrant:       proposal.CapabilityGrant, Fingerprint: proposal.Fingerprint,
		CreatedAt:      proposal.CreatedAt.Format(time.RFC3339Nano),
		ReviewReplayed: reviewReplayed, ExecutionReplayed: executionReplayed, Uncertain: view.Uncertain,
		UntrustedEvidence: evidence, EvidenceInstructionTrust: false,
	}
	if view.Review != nil {
		result.Review = &HostCommandProposalReviewView{
			ID: view.Review.ID, Decision: string(view.Review.Decision),
			ReviewedBy: view.Review.ReviewedBy, Reason: view.Review.Reason,
			SingleUseExecutionAuthorized: view.Review.SingleUseExecutionAuthorized,
			CapabilityGrant:              view.Review.CapabilityGrant,
			CreatedAt:                    view.Review.CreatedAt.Format(time.RFC3339Nano),
		}
	}
	if view.Result != nil {
		result.Result = &HostCommandProposalResultView{
			ID: view.Result.ID, Status: view.Result.Status,
			SourceKind: view.Result.SourceKind, SourceRef: view.Result.SourceRef,
			ContentSHA256:         view.Result.ContentSHA256,
			InstructionAuthorized: view.Result.InstructionAuthorized,
			RawOutputPersisted:    view.Result.RawOutputPersisted,
			AutomaticRetryAllowed: view.Result.AutomaticRetryAllowed,
			CreatedAt:             view.Result.CreatedAt.Format(time.RFC3339Nano),
		}
	}
	if view.Receipt != nil {
		result.Receipt = hostCommandExecutionReceiptView(view.Receipt)
	}
	// Collection/replay projections remain metadata-only. Detail reads and the
	// actual execution response carry saved evidence and may expose sealed streams.
	if evidence != "" {
		result.SavedOutput = hostCommandSavedOutputView(view)
	}
	return result
}

func riskEscalationProposalView(view application.HostCommandProposalView,
	reviewReplayed bool, executionReplayed bool, evidence string,
) HostCommandProposalView {
	proposal := *view.RiskEscalation
	spec := proposal.Spec
	kinds := make([]string, len(proposal.Scope.Kinds))
	for index, kind := range proposal.Scope.Kinds {
		kinds[index] = string(kind)
	}
	state := "waiting_approval"
	approvalID, approvalStatus := "", ""
	operatorReviewRequired := true
	executionAuthorized := false
	if view.Approval != nil {
		approvalID = view.Approval.ID
		approvalStatus = string(view.Approval.Status)
		operatorReviewRequired = view.Approval.Status == "pending"
		executionAuthorized = view.Approval.Status == "approved"
		switch view.Approval.Status {
		case "denied":
			state = "denied"
		case "approved":
			state = "approved"
		}
	}
	result := HostCommandProposalView{
		ID: proposal.ID, ProtocolVersion: proposal.ProtocolVersion,
		PolicyVersion: proposal.PolicyVersion, RunID: proposal.RunID,
		MissionID: proposal.MissionID, SessionID: proposal.SessionID,
		WorkspaceID: proposal.WorkspaceID, ExecutablePath: spec.ExecutablePath,
		ExecutableSHA256: spec.ExecutableSHA256, Argv: append([]string(nil), spec.Argv...),
		WorkingDirectory: spec.WorkingDirectory, EnvironmentPolicy: spec.EnvironmentPolicy,
		EnvironmentKeys:   append([]string(nil), spec.EnvironmentKeys...),
		EnvironmentSHA256: spec.EnvironmentSHA256, NetworkIntent: string(spec.NetworkIntent),
		TimeoutMilliseconds: spec.TimeoutMilliseconds, Purpose: spec.Purpose,
		SpecFingerprint: spec.Fingerprint, PermissionMode: string(proposal.PermissionMode),
		PermissionRevision:     proposal.PermissionRevision,
		OperatorReviewRequired: operatorReviewRequired, NonSandboxed: true,
		AutomaticRetryAllowed: false, InstructionAuthorized: false,
		ExecutionAuthorized: executionAuthorized, CapabilityGrant: view.Grant != nil,
		Fingerprint:    proposal.Fingerprint,
		CreatedAt:      proposal.CreatedAt.Format(time.RFC3339Nano),
		ReviewReplayed: reviewReplayed, ExecutionReplayed: executionReplayed,
		UntrustedEvidence: evidence, EvidenceInstructionTrust: false,
		State: state, SupervisorTurn: proposal.SupervisorTurn,
		SupervisorToolCallID: proposal.SupervisorToolCallID,
		ToolInvocationID:     proposal.ToolInvocationID,
		ModeSnapshotID:       proposal.ModeSnapshotID, ModeRevision: proposal.ModeRevision,
		InteractionSnapshotID:      proposal.InteractionSnapshotID,
		InteractionRevision:        proposal.InteractionRevision,
		ExecutionProfileSnapshotID: proposal.ExecutionProfileSnapshotID,
		ExecutionProfileRevision:   proposal.ExecutionProfileRevision,
		PermissionSnapshotID:       proposal.PermissionSnapshotID,
		WorkspaceRootFingerprint:   proposal.WorkspaceRootFingerprint,
		CapabilityGeneration:       proposal.CapabilityGeneration,
		ScopeFingerprint:           proposal.Scope.Fingerprint, RiskKinds: kinds,
		NetworkTargets:  append([]string(nil), proposal.Scope.NetworkTargets...),
		NetworkPurpose:  proposal.Scope.NetworkPurpose,
		CredentialKinds: append([]string(nil), proposal.Scope.CredentialKinds...),
		HostPaths:       append([]string(nil), proposal.Scope.HostPaths...),
		PolicyCode:      proposal.Scope.PolicyCode, PolicyReason: proposal.Scope.PolicyReason,
		RequestedTool:      proposal.Scope.RequestedTool,
		OtherRiskReason:    proposal.Scope.OtherReason,
		MaxOutputBytes:     proposal.ResourceBudget.MaxOutputBytes,
		ActiveProcessLimit: proposal.ResourceBudget.ActiveProcessLimit,
		ProcessMemoryBytes: proposal.ResourceBudget.ProcessMemoryBytes,
		ApprovalID:         approvalID, ApprovalStatus: approvalStatus, Uncertain: view.Uncertain,
	}
	if view.Approval != nil && view.Approval.Status != "pending" {
		decision := "approve"
		if view.Approval.Status == "denied" {
			decision = "deny"
		}
		result.Review = &HostCommandProposalReviewView{ID: view.Approval.ID,
			Decision: decision, ReviewedBy: view.Approval.ReviewedBy,
			Reason:                       view.Approval.DecisionReason,
			SingleUseExecutionAuthorized: view.Approval.Status == "approved" && view.Grant == nil,
			CapabilityGrant:              view.Grant != nil,
			CreatedAt:                    view.Approval.UpdatedAt.Format(time.RFC3339Nano)}
	}
	if view.Grant != nil {
		result.GrantID = view.Grant.ID
		result.GrantGeneration = view.Grant.Generation
		result.GrantMaxUses = view.Grant.MaxUses
		usesRemaining := view.Grant.UsesRemaining
		result.GrantUsesRemaining = &usesRemaining
		if view.Grant.ExpiresAt != nil {
			result.GrantExpiresAt = view.Grant.ExpiresAt.Format(time.RFC3339Nano)
		}
	}
	if view.GrantConsumption != nil {
		result.GrantConsumptionID = view.GrantConsumption.ID
	}
	if view.Invalidation != nil {
		result.State = "invalidated"
		result.InvalidationReason = view.Invalidation.ReasonCode
	}
	if view.RiskResult != nil {
		result.State = view.RiskResult.Status
		result.Result = &HostCommandProposalResultView{ID: view.RiskResult.ID,
			Status: view.RiskResult.Status, SourceKind: view.RiskResult.SourceKind,
			SourceRef:             view.RiskResult.SourceRef,
			ContentSHA256:         view.RiskResult.ContentSHA256,
			InstructionAuthorized: false, RawOutputPersisted: false,
			AutomaticRetryAllowed: false,
			CreatedAt:             view.RiskResult.CreatedAt.Format(time.RFC3339Nano)}
	}
	if view.Receipt != nil {
		result.Receipt = hostCommandExecutionReceiptView(view.Receipt)
	}
	return result
}

func hostCommandExecutionReceiptView(
	receipt *runner.HostExecutionReceipt,
) *HostCommandExecutionReceiptView {
	if receipt == nil {
		return nil
	}
	return &HostCommandExecutionReceiptView{
		RequestID: receipt.RequestID, Backend: receipt.Backend,
		ExitCode:            receipt.ExitCode,
		StdoutObservedBytes: receipt.StdoutObservedBytes,
		StdoutCapturedBytes: receipt.StdoutCapturedBytes,
		StdoutPrefixSHA256:  receipt.StdoutPrefixSHA256,
		StdoutTruncated:     receipt.StdoutTruncated,
		StderrObservedBytes: receipt.StderrObservedBytes,
		StderrCapturedBytes: receipt.StderrCapturedBytes,
		StderrPrefixSHA256:  receipt.StderrPrefixSHA256,
		StderrTruncated:     receipt.StderrTruncated,
		StartedAt:           receipt.StartedAt.Format(time.RFC3339Nano),
		CompletedAt:         receipt.CompletedAt.Format(time.RFC3339Nano),
		TimedOut:            receipt.TimedOut, Cancelled: receipt.Cancelled,
		OutputLimitExceeded: receipt.OutputLimitExceeded,
		TreeReaped:          receipt.TreeReaped, NonSandboxed: receipt.NonSandboxed,
		RestrictedToken:         receipt.RestrictedToken,
		LowIntegrityToken:       receipt.LowIntegrityToken,
		JobAssignedAtCreation:   receipt.JobAssignedAtCreation,
		KillOnJobClose:          receipt.KillOnJobClose,
		ActiveProcessLimit:      receipt.ActiveProcessLimit,
		JobMemoryLimit:          receipt.JobMemoryLimit,
		StdinClosed:             receipt.StdinClosed,
		EnvironmentInherited:    receipt.EnvironmentInherited,
		NetworkRequested:        receipt.NetworkRequested,
		PersistentProcess:       receipt.PersistentProcess,
		ProductExecutionEnabled: receipt.ProductExecutionEnabled,
	}
}
