package application

import (
	"context"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

const PlanDeliveryControlProtocolVersion = "plan_delivery_control.v1"

type PlanDeliveryControlStore interface {
	PlanDeliverySelectionStore
	RunStore
	DeliveryCheckpointStore
	TransitionPlanDeliveryWorkItem(context.Context, domain.PlanDeliveryWorkItemTransition) (domain.WorkItem, bool, error)
}

type PlanDeliveryControlService struct {
	store     PlanDeliveryControlStore
	selection *PlanDeliveryService
	runs      *RunService
}

type ControlPlanDirectionRequest struct {
	ThreadID         string
	Version          string
	RunID            string
	ProposalID       string
	Direction        int
	ManualAcceptance domain.PlanDeliveryManualAcceptance
	OperationKey     string
	RequestedBy      string
}

type ControlPlanDirectionResult struct {
	Selection domain.PlanDeliverySelection
	WorkItems []domain.WorkItem
	Replayed  bool
}

type ControlPlanDeliveryTransitionRequest struct {
	ThreadID     string
	Version      string
	RunID        string
	OperationKey string
	RequestedBy  string
}

type ControlPlanDeliveryTransitionResult struct {
	SelectionID string
	AppliedMode domain.RunModeSnapshot
	CurrentMode domain.RunModeSnapshot
	Replayed    bool
}

type ControlPlanModeTransitionRequest struct {
	ThreadID     string
	Version      string
	RunID        string
	OperationKey string
	RequestedBy  string
}

type ControlPlanModeTransitionResult struct {
	AppliedMode domain.RunModeSnapshot
	CurrentMode domain.RunModeSnapshot
	Replayed    bool
}

func NewPlanDeliveryControlService(store PlanDeliveryControlStore) *PlanDeliveryControlService {
	return &PlanDeliveryControlService{store: store,
		selection: NewPlanDeliveryService(store), runs: NewRunService(store)}
}

func (s *PlanDeliveryControlService) EnterPlan(ctx context.Context,
	request ControlPlanModeTransitionRequest,
) (ControlPlanModeTransitionResult, error) {
	if s == nil || s.store == nil || s.runs == nil {
		return ControlPlanModeTransitionResult{}, apperror.New(
			apperror.CodeFailedPrecondition, "Plan/Delivery control store is required")
	}
	if err := validatePlanDeliveryControlIdentity(request.Version, request.RunID); err != nil {
		return ControlPlanModeTransitionResult{}, err
	}
	changed, err := s.runs.ChangePhase(ctx, ChangeRunPhaseRequest{
		ThreadID: request.ThreadID,
		RunID:    request.RunID, Phase: string(domain.ExecutionPhasePlan),
		OperationKey: request.OperationKey, RequestedBy: request.RequestedBy,
		Reason: "operator enabled Plan mode from the composer",
	})
	if err != nil {
		return ControlPlanModeTransitionResult{}, err
	}
	current, err := s.store.GetRunMode(ctx, request.RunID)
	if err != nil {
		return ControlPlanModeTransitionResult{}, apperror.Normalize(err)
	}
	return ControlPlanModeTransitionResult{AppliedMode: changed.Mode,
		CurrentMode: current, Replayed: changed.Replayed}, nil
}

func (s *PlanDeliveryControlService) SelectDirection(ctx context.Context,
	request ControlPlanDirectionRequest,
) (ControlPlanDirectionResult, error) {
	if s == nil || s.store == nil || s.selection == nil {
		return ControlPlanDirectionResult{}, apperror.New(apperror.CodeFailedPrecondition,
			"Plan/Delivery control store is required")
	}
	if err := validatePlanDeliveryControlIdentity(request.Version, request.RunID); err != nil {
		return ControlPlanDirectionResult{}, err
	}
	proposal, err := s.selection.GetProposal(ctx, request.ProposalID)
	if err != nil {
		return ControlPlanDirectionResult{}, err
	}
	if proposal.RunID != request.RunID {
		return ControlPlanDirectionResult{}, apperror.New(apperror.CodeFailedPrecondition,
			"Plan proposal does not belong to the requested Run")
	}
	result, err := s.selection.Select(ctx, SelectPlanDeliveryDirectionRequest{
		ThreadID:   request.ThreadID,
		ProposalID: proposal.ID, Direction: request.Direction,
		ManualAcceptance: request.ManualAcceptance,
		OperationKey:     request.OperationKey, RequestedBy: request.RequestedBy,
	})
	if err != nil {
		return ControlPlanDirectionResult{}, err
	}
	return ControlPlanDirectionResult{Selection: result.Selection,
		WorkItems: result.WorkItems, Replayed: result.Replayed}, nil
}

func (s *PlanDeliveryControlService) EnterDelivery(ctx context.Context,
	request ControlPlanDeliveryTransitionRequest,
) (ControlPlanDeliveryTransitionResult, error) {
	if s == nil || s.store == nil || s.selection == nil || s.runs == nil {
		return ControlPlanDeliveryTransitionResult{}, apperror.New(
			apperror.CodeFailedPrecondition, "Plan/Delivery control store is required")
	}
	if err := validatePlanDeliveryControlIdentity(request.Version, request.RunID); err != nil {
		return ControlPlanDeliveryTransitionResult{}, err
	}
	selection, found, err := s.selection.SelectionForRun(ctx, request.RunID)
	if err != nil {
		return ControlPlanDeliveryTransitionResult{}, err
	}
	if !found || selection.RunID != request.RunID {
		return ControlPlanDeliveryTransitionResult{}, apperror.New(
			apperror.CodeFailedPrecondition,
			"Plan direction must be selected before entering Deliver")
	}
	currentBefore, err := s.store.GetRunMode(ctx, request.RunID)
	if err != nil {
		return ControlPlanDeliveryTransitionResult{}, apperror.Normalize(err)
	}
	if currentBefore.Phase == domain.ExecutionPhasePlan {
		proposal, proposalErr := s.selection.GetProposal(ctx, selection.ProposalID)
		if proposalErr != nil {
			return ControlPlanDeliveryTransitionResult{}, proposalErr
		}
		if proposal.RunID != request.RunID || proposal.ModeRevision != currentBefore.Revision {
			return ControlPlanDeliveryTransitionResult{}, apperror.New(
				apperror.CodeFailedPrecondition,
				"Plan direction must belong to the current Plan revision")
		}
	}
	changed, err := s.runs.ChangePhase(ctx, ChangeRunPhaseRequest{
		ThreadID: request.ThreadID, PlanProposalID: selection.ProposalID,
		RunID: request.RunID, Phase: string(domain.ExecutionPhaseDeliver),
		OperationKey: request.OperationKey, RequestedBy: request.RequestedBy,
		Reason: "operator accepted selected Plan direction",
	})
	if err != nil {
		return ControlPlanDeliveryTransitionResult{}, err
	}
	current, err := s.store.GetRunMode(ctx, request.RunID)
	if err != nil {
		return ControlPlanDeliveryTransitionResult{}, apperror.Normalize(err)
	}
	return ControlPlanDeliveryTransitionResult{SelectionID: selection.ID,
		AppliedMode: changed.Mode, CurrentMode: current, Replayed: changed.Replayed}, nil
}

func validatePlanDeliveryControlIdentity(version string, runID string) error {
	if version != PlanDeliveryControlProtocolVersion {
		return apperror.New(apperror.CodeInvalidArgument,
			"unsupported Plan/Delivery control version")
	}
	if runID != strings.TrimSpace(runID) || !domain.ValidAgentID(runID) ||
		strings.ContainsRune(runID, 0) {
		return apperror.New(apperror.CodeInvalidArgument,
			"Plan/Delivery control Run id is invalid")
	}
	return nil
}
