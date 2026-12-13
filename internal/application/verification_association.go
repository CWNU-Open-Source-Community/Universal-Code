package application

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/idgen"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/redact"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runmutation"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/verification"
)

type VerificationCoverageStore interface {
	GetRun(context.Context, string) (domain.Run, error)
	GetMission(context.Context, string) (domain.Mission, error)
	GetRunMode(context.Context, string) (domain.RunModeSnapshot, error)
	GetSession(context.Context, string) (session.Session, error)
	GetWorkspaceInfo(context.Context, string) (session.WorkspaceInfo, error)
	ListVerificationPlans(context.Context, string, int) ([]verification.Plan, error)
	ListVerificationPlanEvidenceAssociations(context.Context, string, int) (
		[]verification.PlanEvidenceAssociation, error)
	ListVerificationPlanCoverageCounts(context.Context, string, []string) (
		[]verification.PlanItemCoverageCount, error)
}

type VerificationAssociationStore interface {
	VerificationCoverageStore
	GetVerificationPlan(context.Context, string) (verification.Plan, error)
	GetVerificationEvidence(context.Context, string) (verification.Evidence, error)
	GetVerificationPlanEvidenceAssociationByOperation(context.Context, string) (
		verification.PlanEvidenceAssociation, bool, error)
	RecordVerificationPlanEvidenceAssociation(context.Context,
		verification.PlanEvidenceAssociation) (verification.PlanEvidenceAssociation, bool, error)
}

type VerificationCoverageDetailStore interface {
	VerificationCoverageStore
	GetVerificationPlan(context.Context, string) (verification.Plan, error)
	GetVerificationPlanItemCoverageSnapshot(context.Context, string, string, int, int64) (
		verification.PlanItemCoverageCount, bool, error)
	CountVerificationPlanItemAssociationsThroughAnchor(context.Context,
		string, string, int, int64, int64, string) (int, bool, error)
	ListVerificationPlanItemEvidenceAssociations(context.Context,
		string, string, int, int, int64, int64, string) (
		[]verification.PlanEvidenceAssociation, error)
}

type VerificationCoverageDetailService struct {
	store VerificationCoverageDetailStore
}

type VerificationAssociationService struct {
	store VerificationAssociationStore
	now   func() time.Time
}

type RecordVerificationAssociationRequest struct {
	Version         string
	RunID           string
	PlanID          string
	PlanItemOrdinal int
	EvidenceID      string
	OperationKey    string
	AssociatedBy    string
}

type RecordVerificationAssociationResult struct {
	Association verification.PlanEvidenceAssociation
	Replayed    bool
}

type VerificationPlanItemCoverage struct {
	Ordinal                        int
	ItemSHA256                     string
	AssociatedEvidenceCount        int
	PassCount                      int
	FailCount                      int
	UnknownCount                   int
	LatestAssociationEventSequence int64
}

type VerificationPlanCoverage struct {
	PlanID                  string
	PlanSHA256              string
	ItemCount               int
	ObservedItemCount       int
	AssociatedEvidenceCount int
	Items                   []VerificationPlanItemCoverage
}

type VerificationPlanCoverageInventory struct {
	ProtocolVersion         string
	RunID                   string
	SessionID               string
	WorkspaceID             string
	Plans                   []VerificationPlanCoverage
	PlanCount               int
	PlanItemCount           int
	ObservedPlanItemCount   int
	AssociatedEvidenceCount int
	Associations            []verification.PlanEvidenceAssociationReference
	PlansTruncated          bool
	AssociationsTruncated   bool
	MetadataOnly            bool
	ReadOnly                bool
	ResultInferred          bool
	CommandExecuted         bool
	ModelAssertion          bool
	RecordRewritten         bool
	Approval                bool
	AuthorityGranted        bool
}

type VerificationPlanItemCoverageDetail struct {
	ProtocolVersion                string
	RunID                          string
	SessionID                      string
	WorkspaceID                    string
	PlanID                         string
	PlanSHA256                     string
	PlanItemOrdinal                int
	PlanItemSHA256                 string
	AssociatedEvidenceCount        int
	PassCount                      int
	FailCount                      int
	UnknownCount                   int
	LatestAssociationEventSequence int64
	Associations                   []verification.PlanEvidenceAssociationReference
	AssociationsTruncated          bool
	MetadataOnly                   bool
	ReadOnly                       bool
	PrivatePlanBodyIncluded        bool
	PrivateEvidenceBodiesIncluded  bool
	OperatorIdentityIncluded       bool
	ResultInferred                 bool
	CommandExecuted                bool
	ModelAssertion                 bool
	RecordRewritten                bool
	Approval                       bool
	AuthorityGranted               bool
	SnapshotHighWaterEventSequence int64
	NextPageBeforeEventSequence    int64
	NextPageBeforeAssociationID    string
	NextPageConsumed               int
}

type VerificationCoveragePageAnchor struct {
	SnapshotHighWaterEventSequence int64
	BeforeEventSequence            int64
	BeforeAssociationID            string
	Consumed                       int
}

func NewVerificationAssociationService(store VerificationAssociationStore) *VerificationAssociationService {
	return &VerificationAssociationService{store: store,
		now: func() time.Time { return time.Now().UTC() }}
}

func NewVerificationCoverageDetailService(
	store VerificationCoverageDetailStore,
) *VerificationCoverageDetailService {
	return &VerificationCoverageDetailService{store: store}
}

func (s *VerificationCoverageDetailService) Detail(ctx context.Context, runID string,
	planID string, ordinal int,
) (VerificationPlanItemCoverageDetail, error) {
	return s.DetailPage(ctx, runID, planID, ordinal, verification.MaxCoverageAssociations,
		VerificationCoveragePageAnchor{})
}

func (s *VerificationCoverageDetailService) DetailPage(ctx context.Context, runID string,
	planID string, ordinal int, limit int, anchor VerificationCoveragePageAnchor,
) (VerificationPlanItemCoverageDetail, error) {
	if s == nil || s.store == nil {
		return VerificationPlanItemCoverageDetail{}, apperror.New(
			apperror.CodeFailedPrecondition, "verification coverage detail store is required")
	}
	if planID != strings.TrimSpace(planID) || !domain.ValidAgentID(planID) ||
		ordinal < 1 || ordinal > verification.MaxPlanItems || limit < 1 ||
		limit > verification.MaxCoverageAssociations || !validVerificationCoveragePageAnchor(anchor) {
		return VerificationPlanItemCoverageDetail{}, apperror.New(
			apperror.CodeInvalidArgument, "verification coverage detail binding is invalid")
	}
	run, mission, linkedSession, _, err := loadVerificationCoverageBinding(ctx, s.store, runID)
	if err != nil {
		return VerificationPlanItemCoverageDetail{}, err
	}
	plan, err := s.store.GetVerificationPlan(ctx, planID)
	if err != nil {
		return VerificationPlanItemCoverageDetail{}, apperror.Normalize(err)
	}
	if err := plan.Validate(); err != nil || plan.RunID != run.ID ||
		plan.SessionID != linkedSession.ID || plan.WorkspaceID != mission.WorkspaceID ||
		ordinal > len(plan.Items) {
		return VerificationPlanItemCoverageDetail{}, apperror.New(apperror.CodeConflict,
			"verification coverage detail escaped its exact plan binding")
	}
	item := plan.Items[ordinal-1]
	if item.Ordinal != ordinal {
		return VerificationPlanItemCoverageDetail{}, apperror.New(apperror.CodeConflict,
			"verification coverage detail plan ordinal is inconsistent")
	}
	result := VerificationPlanItemCoverageDetail{
		ProtocolVersion: verification.PlanItemCoverageProtocolVersion,
		RunID:           run.ID, SessionID: linkedSession.ID, WorkspaceID: mission.WorkspaceID,
		PlanID: plan.ID, PlanSHA256: plan.PlanSHA256, PlanItemOrdinal: item.Ordinal,
		PlanItemSHA256: item.ItemSHA256, Associations: []verification.PlanEvidenceAssociationReference{},
		MetadataOnly: true, ReadOnly: true,
	}
	counts, err := s.store.ListVerificationPlanCoverageCounts(ctx, run.ID, []string{plan.ID})
	if err != nil {
		return VerificationPlanItemCoverageDetail{}, apperror.Normalize(err)
	}
	currentCountFound := false
	var currentCount verification.PlanItemCoverageCount
	seenCounts := make(map[int]struct{}, len(counts))
	for _, count := range counts {
		if err := count.Validate(); err != nil || count.PlanID != plan.ID ||
			count.PlanItemOrdinal < 1 || count.PlanItemOrdinal > len(plan.Items) ||
			plan.Items[count.PlanItemOrdinal-1].ItemSHA256 != count.PlanItemSHA256 {
			return VerificationPlanItemCoverageDetail{}, apperror.New(apperror.CodeConflict,
				"verification coverage detail count is invalid")
		}
		if _, duplicated := seenCounts[count.PlanItemOrdinal]; duplicated {
			return VerificationPlanItemCoverageDetail{}, apperror.New(apperror.CodeConflict,
				"verification coverage detail count is duplicated")
		}
		seenCounts[count.PlanItemOrdinal] = struct{}{}
		if count.PlanItemOrdinal != ordinal {
			continue
		}
		currentCountFound = true
		currentCount = count
	}
	highWater := anchor.SnapshotHighWaterEventSequence
	if anchor.Consumed == 0 && currentCountFound {
		highWater = currentCount.LatestAssociationEventSequence
	}
	if anchor.Consumed > 0 && (!currentCountFound ||
		currentCount.LatestAssociationEventSequence < highWater) {
		return VerificationPlanItemCoverageDetail{}, apperror.New(apperror.CodeConflict,
			"verification coverage snapshot high-water is unavailable")
	}
	snapshot, snapshotFound, err := s.store.GetVerificationPlanItemCoverageSnapshot(ctx,
		run.ID, plan.ID, ordinal, highWater)
	if err != nil {
		return VerificationPlanItemCoverageDetail{}, apperror.Normalize(err)
	}
	if snapshotFound && (snapshot.Validate() != nil || snapshot.PlanID != plan.ID ||
		snapshot.PlanItemOrdinal != ordinal || snapshot.PlanItemSHA256 != item.ItemSHA256 ||
		snapshot.LatestAssociationEventSequence != highWater) {
		return VerificationPlanItemCoverageDetail{}, apperror.New(apperror.CodeConflict,
			"verification coverage snapshot is invalid")
	}
	if (highWater == 0 && snapshotFound) || (highWater > 0 && !snapshotFound) ||
		(anchor.Consumed == 0 && (snapshotFound != currentCountFound ||
			(snapshotFound && !sameVerificationCoverageCount(snapshot, currentCount)))) {
		return VerificationPlanItemCoverageDetail{}, apperror.New(apperror.CodeConflict,
			"verification coverage snapshot diverged from its initial aggregate")
	}
	if snapshotFound {
		result.AssociatedEvidenceCount = snapshot.AssociatedEvidenceCount
		result.PassCount = snapshot.PassCount
		result.FailCount = snapshot.FailCount
		result.UnknownCount = snapshot.UnknownCount
		result.LatestAssociationEventSequence = snapshot.LatestAssociationEventSequence
	}
	result.SnapshotHighWaterEventSequence = highWater
	if anchor.Consumed > 0 {
		position, found, err := s.store.CountVerificationPlanItemAssociationsThroughAnchor(ctx,
			run.ID, plan.ID, ordinal, highWater, anchor.BeforeEventSequence,
			anchor.BeforeAssociationID)
		if err != nil {
			return VerificationPlanItemCoverageDetail{}, apperror.Normalize(err)
		}
		if !found || position != anchor.Consumed || position >= result.AssociatedEvidenceCount {
			return VerificationPlanItemCoverageDetail{}, apperror.New(apperror.CodeConflict,
				"verification coverage page anchor does not match its snapshot position")
		}
	}
	pageCapacity := limit
	if remainingWindow := verification.MaxCoveragePageWindow - anchor.Consumed; pageCapacity > remainingWindow {
		pageCapacity = remainingWindow
	}
	associations, err := s.store.ListVerificationPlanItemEvidenceAssociations(ctx, run.ID,
		plan.ID, ordinal, pageCapacity+1, highWater, anchor.BeforeEventSequence,
		anchor.BeforeAssociationID)
	if err != nil {
		return VerificationPlanItemCoverageDetail{}, apperror.Normalize(err)
	}
	actualMore := len(associations) > pageCapacity
	if actualMore {
		associations = associations[:pageCapacity]
	}
	remaining := result.AssociatedEvidenceCount - anchor.Consumed
	if remaining < 0 {
		return VerificationPlanItemCoverageDetail{}, apperror.New(apperror.CodeConflict,
			"verification coverage page consumed count exceeds its snapshot")
	}
	expectedReturned := remaining
	if expectedReturned > pageCapacity {
		expectedReturned = pageCapacity
	}
	expectedMore := remaining > pageCapacity
	result.AssociationsTruncated = expectedMore
	if len(associations) != expectedReturned || actualMore != expectedMore {
		return VerificationPlanItemCoverageDetail{}, apperror.New(apperror.CodeConflict,
			"verification coverage detail association count is inconsistent")
	}
	result.Associations = make([]verification.PlanEvidenceAssociationReference, len(associations))
	seenAssociations := make(map[string]struct{}, len(associations))
	seenEvidence := make(map[string]struct{}, len(associations))
	previousSequence := int64(^uint64(0) >> 1)
	previousID := ""
	returnedPass, returnedFail, returnedUnknown := 0, 0, 0
	for index, association := range associations {
		if err := association.Validate(); err != nil || association.RunID != run.ID ||
			association.SessionID != linkedSession.ID || association.WorkspaceID != mission.WorkspaceID ||
			association.PlanID != plan.ID || association.PlanItemOrdinal != ordinal ||
			association.PlanItemSHA256 != item.ItemSHA256 ||
			association.EventSequence > highWater ||
			(anchor.Consumed > 0 && !verificationAssociationTupleBefore(association.EventSequence,
				association.ID, anchor.BeforeEventSequence, anchor.BeforeAssociationID)) ||
			(index > 0 && !verificationAssociationTupleBefore(association.EventSequence,
				association.ID, previousSequence, previousID)) {
			return VerificationPlanItemCoverageDetail{}, apperror.New(apperror.CodeConflict,
				"verification coverage detail association is invalid")
		}
		if _, duplicated := seenAssociations[association.ID]; duplicated {
			return VerificationPlanItemCoverageDetail{}, apperror.New(apperror.CodeConflict,
				"verification coverage detail association is duplicated")
		}
		if _, duplicated := seenEvidence[association.EvidenceID]; duplicated {
			return VerificationPlanItemCoverageDetail{}, apperror.New(apperror.CodeConflict,
				"verification coverage detail evidence is duplicated")
		}
		seenAssociations[association.ID] = struct{}{}
		seenEvidence[association.EvidenceID] = struct{}{}
		previousSequence = association.EventSequence
		previousID = association.ID
		switch association.EvidenceOutcome {
		case verification.OutcomePass:
			returnedPass++
		case verification.OutcomeFail:
			returnedFail++
		case verification.OutcomeUnknown:
			returnedUnknown++
		}
		result.Associations[index] = verification.PlanEvidenceAssociationReference{
			ID: association.ID, PlanID: association.PlanID,
			PlanItemOrdinal: association.PlanItemOrdinal, PlanItemSHA256: association.PlanItemSHA256,
			EvidenceID: association.EvidenceID, EvidenceOutcome: association.EvidenceOutcome,
			EvidenceEventSequence: association.EvidenceEventSequence,
			AssociationSequence:   association.EventSequence, CreatedAt: association.CreatedAt,
		}
	}
	if snapshotFound && anchor.Consumed == 0 && len(associations) > 0 &&
		associations[0].EventSequence != result.LatestAssociationEventSequence {
		return VerificationPlanItemCoverageDetail{}, apperror.New(apperror.CodeConflict,
			"verification coverage detail latest sequence is inconsistent")
	}
	if returnedPass > result.PassCount || returnedFail > result.FailCount ||
		returnedUnknown > result.UnknownCount ||
		(anchor.Consumed == 0 && !result.AssociationsTruncated &&
			(returnedPass != result.PassCount ||
				returnedFail != result.FailCount || returnedUnknown != result.UnknownCount)) {
		return VerificationPlanItemCoverageDetail{}, apperror.New(apperror.CodeConflict,
			"verification coverage detail outcomes are inconsistent")
	}
	if result.AssociationsTruncated {
		last := associations[len(associations)-1]
		result.NextPageBeforeEventSequence = last.EventSequence
		result.NextPageBeforeAssociationID = last.ID
		result.NextPageConsumed = anchor.Consumed + len(associations)
	}
	return result, nil
}

func validVerificationCoveragePageAnchor(anchor VerificationCoveragePageAnchor) bool {
	if anchor == (VerificationCoveragePageAnchor{}) {
		return true
	}
	return anchor.SnapshotHighWaterEventSequence > 0 && anchor.BeforeEventSequence > 0 &&
		anchor.BeforeEventSequence <= anchor.SnapshotHighWaterEventSequence &&
		anchor.BeforeAssociationID == strings.TrimSpace(anchor.BeforeAssociationID) &&
		domain.ValidAgentID(anchor.BeforeAssociationID) && anchor.Consumed > 0 &&
		anchor.Consumed < verification.MaxCoveragePageWindow
}

func sameVerificationCoverageCount(left verification.PlanItemCoverageCount,
	right verification.PlanItemCoverageCount,
) bool {
	return left.PlanID == right.PlanID && left.PlanItemOrdinal == right.PlanItemOrdinal &&
		left.PlanItemSHA256 == right.PlanItemSHA256 &&
		left.AssociatedEvidenceCount == right.AssociatedEvidenceCount &&
		left.PassCount == right.PassCount && left.FailCount == right.FailCount &&
		left.UnknownCount == right.UnknownCount &&
		left.LatestAssociationEventSequence == right.LatestAssociationEventSequence
}

func verificationAssociationTupleBefore(sequence int64, id string,
	beforeSequence int64, beforeID string,
) bool {
	return sequence < beforeSequence || (sequence == beforeSequence && id < beforeID)
}

func (s *VerificationAssociationService) Record(ctx context.Context,
	request RecordVerificationAssociationRequest,
) (RecordVerificationAssociationResult, error) {
	if s == nil || s.store == nil || s.now == nil {
		return RecordVerificationAssociationResult{}, apperror.New(
			apperror.CodeFailedPrecondition, "verification association store is required")
	}
	originalRunID, originalPlanID, originalEvidenceID := request.RunID, request.PlanID,
		request.EvidenceID
	originalAssociatedBy := request.AssociatedBy
	request.RunID = strings.TrimSpace(request.RunID)
	request.PlanID = strings.TrimSpace(request.PlanID)
	request.EvidenceID = strings.TrimSpace(request.EvidenceID)
	request.AssociatedBy = strings.TrimSpace(redact.String(request.AssociatedBy))
	originalOperationKey := request.OperationKey
	request.OperationKey = strings.TrimSpace(request.OperationKey)
	if request.Version != verification.PlanEvidenceAssociationProtocolVersion ||
		request.PlanItemOrdinal < 1 || request.PlanItemOrdinal > verification.MaxPlanItems ||
		originalRunID != request.RunID || originalPlanID != request.PlanID ||
		originalEvidenceID != request.EvidenceID || originalAssociatedBy != request.AssociatedBy ||
		!domain.ValidAgentID(request.RunID) || !domain.ValidAgentID(request.PlanID) ||
		!domain.ValidAgentID(request.EvidenceID) || !domain.ValidAgentID(request.AssociatedBy) {
		return RecordVerificationAssociationResult{}, apperror.New(
			apperror.CodeInvalidArgument,
			"verification association protocol, identity, or item ordinal is invalid")
	}
	if originalOperationKey != request.OperationKey || !utf8.ValidString(request.OperationKey) {
		return RecordVerificationAssociationResult{}, apperror.New(
			apperror.CodeInvalidArgument,
			"verification association operation key must be normalized UTF-8")
	}
	if _, err := domain.NormalizeAgentOperationKey(request.OperationKey); err != nil ||
		containsSpaceOrControl(request.OperationKey) {
		return RecordVerificationAssociationResult{}, apperror.New(
			apperror.CodeInvalidArgument, "verification association operation key is invalid")
	}
	for _, current := range request.AssociatedBy {
		if unicode.IsControl(current) || unicode.IsSpace(current) {
			return RecordVerificationAssociationResult{}, apperror.New(
				apperror.CodeInvalidArgument,
				"verification association operator identity is invalid")
		}
	}
	keyDigest := runmutation.VerificationPlanEvidenceAssociationOperationDigest(
		request.RunID, request.OperationKey)
	existing, found, err := s.store.GetVerificationPlanEvidenceAssociationByOperation(ctx,
		keyDigest)
	if err != nil {
		return RecordVerificationAssociationResult{}, apperror.Normalize(err)
	}
	if found {
		fingerprint := runmutation.VerificationPlanEvidenceAssociationRequestFingerprint(
			existing.RunID, existing.SessionID, existing.WorkspaceID, existing.PlanID,
			existing.PlanItemOrdinal, existing.PlanItemSHA256, existing.EvidenceID,
			string(existing.EvidenceOutcome), existing.EvidenceEventSequence,
			existing.AssociatedBy)
		if existing.OperationKeyDigest != keyDigest || existing.RequestFingerprint != fingerprint ||
			existing.RunID != request.RunID || existing.PlanID != request.PlanID ||
			existing.PlanItemOrdinal != request.PlanItemOrdinal ||
			existing.EvidenceID != request.EvidenceID ||
			existing.AssociatedBy != request.AssociatedBy {
			return RecordVerificationAssociationResult{}, apperror.New(apperror.CodeConflict,
				"verification association operation key was used for different intent")
		}
		return RecordVerificationAssociationResult{Association: existing, Replayed: true}, nil
	}
	run, mission, linkedSession, registered, err := s.loadBinding(ctx, request.RunID, true)
	if err != nil {
		return RecordVerificationAssociationResult{}, err
	}
	plan, err := s.store.GetVerificationPlan(ctx, request.PlanID)
	if err != nil {
		return RecordVerificationAssociationResult{}, apperror.Normalize(err)
	}
	evidence, err := s.store.GetVerificationEvidence(ctx, request.EvidenceID)
	if err != nil {
		return RecordVerificationAssociationResult{}, apperror.Normalize(err)
	}
	if plan.RunID != run.ID || plan.SessionID != linkedSession.ID ||
		plan.WorkspaceID != registered.ID || evidence.RunID != run.ID ||
		evidence.SessionID != linkedSession.ID || evidence.WorkspaceID != registered.ID ||
		evidence.EventSequence <= plan.EventSequence || request.PlanItemOrdinal > len(plan.Items) {
		return RecordVerificationAssociationResult{}, apperror.New(apperror.CodeFailedPrecondition,
			"verification association requires a later observation from the same Code Run")
	}
	item := plan.Items[request.PlanItemOrdinal-1]
	now := s.now().UTC()
	for _, floor := range []time.Time{run.CreatedAt, plan.CreatedAt, evidence.CreatedAt} {
		if now.Before(floor) {
			now = floor
		}
	}
	association := verification.PlanEvidenceAssociation{
		ID:                 idgen.New("verification-association"),
		ProtocolVersion:    verification.PlanEvidenceAssociationProtocolVersion,
		OperationKeyDigest: keyDigest,
		RequestFingerprint: runmutation.VerificationPlanEvidenceAssociationRequestFingerprint(
			run.ID, linkedSession.ID, registered.ID, plan.ID, item.Ordinal, item.ItemSHA256,
			evidence.ID, string(evidence.Outcome), evidence.EventSequence, request.AssociatedBy),
		RunID: run.ID, SessionID: linkedSession.ID, WorkspaceID: mission.WorkspaceID,
		PlanID: plan.ID, PlanItemOrdinal: item.Ordinal, PlanItemSHA256: item.ItemSHA256,
		EvidenceID: evidence.ID, EvidenceOutcome: evidence.Outcome,
		EvidenceEventSequence: evidence.EventSequence, AssociatedBy: request.AssociatedBy,
		CreatedAt: now,
	}
	prepared := association
	prepared.EventSequence = evidence.EventSequence + 1
	if err := prepared.Validate(); err != nil {
		return RecordVerificationAssociationResult{}, apperror.Wrap(
			apperror.CodeInvalidArgument, "verification association is invalid", err)
	}
	stored, replayed, err := s.store.RecordVerificationPlanEvidenceAssociation(ctx, association)
	if err != nil {
		return RecordVerificationAssociationResult{}, apperror.Normalize(err)
	}
	return RecordVerificationAssociationResult{Association: stored, Replayed: replayed}, nil
}

func (s *VerificationAssociationService) Coverage(ctx context.Context,
	runID string,
) (VerificationPlanCoverageInventory, error) {
	if s == nil || s.store == nil {
		return VerificationPlanCoverageInventory{}, apperror.New(
			apperror.CodeFailedPrecondition, "verification association store is required")
	}
	return buildVerificationCoverage(ctx, s.store, runID)
}

func buildVerificationCoverage(ctx context.Context, store VerificationCoverageStore,
	runID string,
) (VerificationPlanCoverageInventory, error) {
	if runID != strings.TrimSpace(runID) {
		return VerificationPlanCoverageInventory{}, apperror.New(
			apperror.CodeInvalidArgument, "verification coverage Run identity is invalid")
	}
	run, mission, linkedSession, _, err := loadVerificationCoverageBinding(ctx, store, runID)
	if err != nil {
		return VerificationPlanCoverageInventory{}, err
	}
	plans, err := store.ListVerificationPlans(ctx, run.ID,
		verification.MaxPlanInventoryItems+1)
	if err != nil {
		return VerificationPlanCoverageInventory{}, apperror.Normalize(err)
	}
	result := VerificationPlanCoverageInventory{
		ProtocolVersion: verification.PlanCoverageProtocolVersion, RunID: run.ID,
		SessionID: linkedSession.ID, WorkspaceID: mission.WorkspaceID,
		PlansTruncated: len(plans) > verification.MaxPlanInventoryItems,
		MetadataOnly:   true, ReadOnly: true,
	}
	if result.PlansTruncated {
		plans = plans[:verification.MaxPlanInventoryItems]
	}
	planIDs := make([]string, len(plans))
	planIndex := make(map[string]int, len(plans))
	itemIndex := make(map[string]map[int]int, len(plans))
	countIndex := make(map[string]map[int]struct{}, len(plans))
	result.Plans = make([]VerificationPlanCoverage, len(plans))
	for index, plan := range plans {
		if err := plan.Validate(); err != nil {
			return VerificationPlanCoverageInventory{}, apperror.New(apperror.CodeConflict,
				"verification coverage plan is invalid")
		}
		if _, duplicated := planIndex[plan.ID]; duplicated {
			return VerificationPlanCoverageInventory{}, apperror.New(apperror.CodeConflict,
				"verification coverage plan identity is duplicated")
		}
		if plan.RunID != run.ID || plan.SessionID != linkedSession.ID ||
			plan.WorkspaceID != mission.WorkspaceID {
			return VerificationPlanCoverageInventory{}, apperror.New(apperror.CodeConflict,
				"verification coverage plan escaped its Run binding")
		}
		planIDs[index] = plan.ID
		planIndex[plan.ID] = index
		itemIndex[plan.ID] = make(map[int]int, len(plan.Items))
		countIndex[plan.ID] = make(map[int]struct{}, len(plan.Items))
		projected := VerificationPlanCoverage{PlanID: plan.ID,
			PlanSHA256: plan.PlanSHA256, ItemCount: len(plan.Items),
			Items: make([]VerificationPlanItemCoverage, len(plan.Items))}
		for itemPosition, item := range plan.Items {
			itemIndex[plan.ID][item.Ordinal] = itemPosition
			projected.Items[itemPosition] = VerificationPlanItemCoverage{
				Ordinal: item.Ordinal, ItemSHA256: item.ItemSHA256}
		}
		result.PlanItemCount += len(plan.Items)
		result.Plans[index] = projected
	}
	counts, err := store.ListVerificationPlanCoverageCounts(ctx, run.ID, planIDs)
	if err != nil {
		return VerificationPlanCoverageInventory{}, apperror.Normalize(err)
	}
	for _, count := range counts {
		if err := count.Validate(); err != nil {
			return VerificationPlanCoverageInventory{}, apperror.New(apperror.CodeConflict,
				"verification coverage count is invalid")
		}
		planPosition, exists := planIndex[count.PlanID]
		itemPosition, itemExists := itemIndex[count.PlanID][count.PlanItemOrdinal]
		if !exists || !itemExists ||
			result.Plans[planPosition].Items[itemPosition].ItemSHA256 != count.PlanItemSHA256 {
			return VerificationPlanCoverageInventory{}, apperror.New(apperror.CodeConflict,
				"verification coverage escaped its exact plan item binding")
		}
		if _, duplicated := countIndex[count.PlanID][count.PlanItemOrdinal]; duplicated {
			return VerificationPlanCoverageInventory{}, apperror.New(apperror.CodeConflict,
				"verification coverage count is duplicated")
		}
		countIndex[count.PlanID][count.PlanItemOrdinal] = struct{}{}
		item := &result.Plans[planPosition].Items[itemPosition]
		item.AssociatedEvidenceCount = count.AssociatedEvidenceCount
		item.PassCount = count.PassCount
		item.FailCount = count.FailCount
		item.UnknownCount = count.UnknownCount
		item.LatestAssociationEventSequence = count.LatestAssociationEventSequence
		if count.AssociatedEvidenceCount > verification.MaxSafeCoverageCount-
			result.Plans[planPosition].AssociatedEvidenceCount ||
			count.AssociatedEvidenceCount > verification.MaxSafeCoverageCount-
				result.AssociatedEvidenceCount {
			return VerificationPlanCoverageInventory{}, apperror.New(
				apperror.CodeResourceExhausted, "verification coverage count exceeds its limit")
		}
		result.Plans[planPosition].ObservedItemCount++
		result.Plans[planPosition].AssociatedEvidenceCount += count.AssociatedEvidenceCount
		result.ObservedPlanItemCount++
		result.AssociatedEvidenceCount += count.AssociatedEvidenceCount
	}
	associations, err := store.ListVerificationPlanEvidenceAssociations(ctx, run.ID,
		verification.MaxCoverageAssociations+1)
	if err != nil {
		return VerificationPlanCoverageInventory{}, apperror.Normalize(err)
	}
	result.AssociationsTruncated = len(associations) > verification.MaxCoverageAssociations
	if result.AssociationsTruncated {
		associations = associations[:verification.MaxCoverageAssociations]
	}
	result.Associations = make([]verification.PlanEvidenceAssociationReference,
		len(associations))
	for index, association := range associations {
		if association.RunID != run.ID || association.SessionID != linkedSession.ID ||
			association.WorkspaceID != mission.WorkspaceID {
			return VerificationPlanCoverageInventory{}, apperror.New(apperror.CodeConflict,
				"verification association escaped its Run binding")
		}
		result.Associations[index] = verification.PlanEvidenceAssociationReference{
			ID: association.ID, PlanID: association.PlanID,
			PlanItemOrdinal: association.PlanItemOrdinal,
			PlanItemSHA256:  association.PlanItemSHA256, EvidenceID: association.EvidenceID,
			EvidenceOutcome:       association.EvidenceOutcome,
			EvidenceEventSequence: association.EvidenceEventSequence,
			AssociationSequence:   association.EventSequence, CreatedAt: association.CreatedAt,
		}
	}
	result.PlanCount = len(result.Plans)
	return result, nil
}

func loadVerificationCoverageBinding(ctx context.Context, store VerificationCoverageStore,
	runID string,
) (domain.Run, domain.Mission, session.Session, session.WorkspaceInfo, error) {
	if store == nil {
		return domain.Run{}, domain.Mission{}, session.Session{}, session.WorkspaceInfo{},
			apperror.New(apperror.CodeFailedPrecondition,
				"verification coverage store is required")
	}
	if runID == "" || runID != strings.TrimSpace(runID) || !domain.ValidAgentID(runID) {
		return domain.Run{}, domain.Mission{}, session.Session{}, session.WorkspaceInfo{},
			apperror.New(apperror.CodeInvalidArgument,
				"verification association Run identity is invalid")
	}
	run, err := store.GetRun(ctx, runID)
	if err != nil {
		return domain.Run{}, domain.Mission{}, session.Session{}, session.WorkspaceInfo{},
			apperror.Normalize(err)
	}
	mission, err := store.GetMission(ctx, run.MissionID)
	if err != nil {
		return domain.Run{}, domain.Mission{}, session.Session{}, session.WorkspaceInfo{},
			apperror.Normalize(err)
	}
	mode, err := store.GetRunMode(ctx, run.ID)
	if err != nil {
		return domain.Run{}, domain.Mission{}, session.Session{}, session.WorkspaceInfo{},
			apperror.Normalize(err)
	}
	linkedSession, err := store.GetSession(ctx, run.SessionID)
	if err != nil {
		return domain.Run{}, domain.Mission{}, session.Session{}, session.WorkspaceInfo{},
			apperror.Normalize(err)
	}
	if run.ID != runID || run.SessionID == "" || mission.ID != run.MissionID ||
		mission.WorkspaceID == "" || mode.RunID != run.ID ||
		mode.Surface != domain.ExecutionSurfaceCode || linkedSession.ID != run.SessionID ||
		linkedSession.WorkspaceID != mission.WorkspaceID {
		return domain.Run{}, domain.Mission{}, session.Session{}, session.WorkspaceInfo{},
			apperror.New(apperror.CodeConflict,
				"verification association requires an exact Code Run, Session, and Workspace binding")
	}
	registered, err := store.GetWorkspaceInfo(ctx, mission.WorkspaceID)
	if err != nil {
		return domain.Run{}, domain.Mission{}, session.Session{}, session.WorkspaceInfo{},
			apperror.Normalize(err)
	}
	if registered.ID != mission.WorkspaceID {
		return domain.Run{}, domain.Mission{}, session.Session{}, session.WorkspaceInfo{},
			apperror.New(apperror.CodeConflict,
				"verification association registered Workspace identity changed")
	}
	return run, mission, linkedSession, registered, nil
}

func (s *VerificationAssociationService) loadBinding(ctx context.Context, runID string,
	requireActiveSession bool,
) (domain.Run, domain.Mission, session.Session, session.WorkspaceInfo, error) {
	run, mission, linkedSession, registered, err := loadVerificationCoverageBinding(
		ctx, s.store, runID)
	if err != nil {
		return domain.Run{}, domain.Mission{}, session.Session{}, session.WorkspaceInfo{},
			err
	}
	if requireActiveSession && linkedSession.Status != session.StatusActive {
		return domain.Run{}, domain.Mission{}, session.Session{}, session.WorkspaceInfo{},
			apperror.New(apperror.CodeConflict,
				"verification association requires an exact Code Run, Session, and Workspace binding")
	}
	return run, mission, linkedSession, registered, nil
}
