package application

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

type supervisorSegmentStore interface {
	supervisorToolBoundaryStore
	AdvanceSupervisorToolSegment(context.Context, domain.SupervisorCheckpoint) (domain.SupervisorCheckpoint, session.Message, bool, error)
}

// A presentation only, scoped to one invocation under the same lease. Never
// append old calls to the new segment's executable rounds. On restart the
// ordinary prepared input and bounded historical receipts stand on their own.
type supervisorSegmentContinuation struct {
	checkpoint                      domain.SupervisorCheckpoint
	rounds                          int
	requiresRecall                  bool
	work                            supervisorSegmentWork
	lastConflict                    segmentPatchConflict
	screenAuthority                 string
	screenVision                    llm.VisionSupport
	user                            session.Message
	attempts                        []string
	binding, permission, budgetFact string
	layout                          modelContextLayout
	messages                        []llm.Message
}

func (c supervisorSegmentContinuation) active() bool { return len(c.messages) != 0 }

// Track the bounded, active board using the same store snapshot already
// refreshed after each batch. A tool result is an observation, never a grant
// to replay the mutation or to bypass a new model's tool selection.
type supervisorSegmentWork struct {
	items                 []domain.WorkItem
	created, transitioned bool
	changed, invalid      bool
}

func (w supervisorSegmentWork) tracked() bool { return w.created || w.transitioned }

func (w supervisorSegmentWork) offered(tools []llm.ToolSpec) bool {
	return (!w.created || supervisorOffersTool(tools, string(toolgateway.WorkItemCreateTool))) &&
		(!w.transitioned || supervisorOffersTool(tools, string(toolgateway.WorkItemTransitionTool)))
}

func supervisorBoardMutation(call domain.SupervisorToolCall) bool {
	return call.ToolName == string(toolgateway.WorkItemCreateTool) || call.ToolName == string(toolgateway.WorkItemTransitionTool)
}

// A version gap, another owner's mutation, or any other unexplained change
// requires fresh context. At the query limit the active set may be incomplete.
func (w *supervisorSegmentWork) observe(turn domain.SupervisorTurn, calls []domain.SupervisorToolCall, current []domain.WorkItem) bool {
	same := reflect.DeepEqual(w.items, current)
	if !slices.ContainsFunc(calls, supervisorBoardMutation) {
		return same
	}
	if len(w.items) >= maxSupervisorWorkItems || len(current) >= maxSupervisorWorkItems {
		return false
	}
	type entry struct {
		owner   string
		status  domain.WorkItemStatus
		version int64
	}
	expected := make(map[string]entry, len(w.items))
	for _, item := range w.items {
		if item.RunID != turn.Run.ID {
			return false
		}
		expected[item.ID] = entry{item.OwnerAgentID, item.Status, item.Version}
	}
	for _, call := range calls {
		if !supervisorBoardMutation(call) {
			continue
		}
		var receipt supervisorToolResultEnvelope
		if call.RunID != turn.Run.ID || call.Turn != turn.Checkpoint.NextTurn || call.AttemptID != turn.Checkpoint.AttemptID ||
			call.AgentID == "" || call.AgentID != turn.Agent.ID || call.AgentAttemptID != call.AttemptID ||
			call.Status != domain.SupervisorToolCompleted || call.ErrorCode != "" ||
			json.Unmarshal([]byte(call.ResultJSON), &receipt) != nil || receipt.Version != supervisorToolResultVersion ||
			receipt.Tool != call.ToolName || receipt.Status != string(call.Status) || receipt.Truncated || receipt.Code != "" {
			return false
		}
		if call.ToolName == string(toolgateway.WorkItemCreateTool) {
			id := receipt.Metadata["entity_id"]
			if id == "" || expected[id].version != 0 || receipt.Metadata["entity_kind"] != "work_item" ||
				receipt.Metadata["status"] != string(domain.WorkItemPending) || receipt.Metadata["version"] != "1" {
				return false
			}
			expected[id] = entry{call.AgentID, domain.WorkItemPending, 1}
			w.created = true
			continue
		}
		var input toolgateway.WorkItemTransitionInput
		var output toolgateway.WorkItemTransitionResult
		if json.Unmarshal([]byte(call.PayloadJSON), &input) != nil || json.Unmarshal([]byte(receipt.Stdout), &output) != nil ||
			input.WorkItemID != output.WorkItemID || input.Status != output.Status || !domain.ValidWorkItemStatus(output.Status) {
			return false
		}
		old, found := expected[input.WorkItemID]
		if !found || old.owner != call.AgentID || old.version != input.ExpectedVersion {
			return false
		}
		if old.status != output.Status {
			old.version++
		}
		if old.version != output.Version {
			return false
		}
		old.status = output.Status
		if output.Status == domain.WorkItemCompleted || output.Status == domain.WorkItemCancelled {
			delete(expected, input.WorkItemID)
		} else {
			expected[input.WorkItemID] = old
		}
		w.transitioned = true
	}
	for _, item := range current {
		if item.RunID != turn.Run.ID || expected[item.ID] != (entry{item.OwnerAgentID, item.Status, item.Version}) {
			return false
		}
		delete(expected, item.ID)
	}
	if len(expected) != 0 {
		return false
	}
	w.items, w.changed = current, w.changed || !same
	return true
}

// An advisory delivered with the previous segment's final result belongs
// beside that result on subsequent requests, even for browser or skill
// calls that are ineligible for durable coding replay.
func (c *supervisorSegmentContinuation) keepLastAdvisory(delivered []llm.Message) {
	if !c.active() || len(delivered) == 0 {
		return
	}
	last := &c.messages[len(c.messages)-1]
	observed := delivered[len(delivered)-1]
	if len(last.ToolResults) > 0 && reflect.DeepEqual(last.ToolResults, observed.ToolResults) {
		last.Content = observed.Content
	}
}

// Recheck on every request after the browser advertisement was refreshed.
// An old screenshot is evidence from the exact browser session, never the
// authority to start another session or read an earlier attempt's files.
func (c supervisorSegmentContinuation) screenshotsCurrent(p *agentTurnPreparation, router *llm.Router) bool {
	if c.screenVision == "" {
		return true
	}
	if router.DescribeVision(p.ref).State != c.screenVision {
		return false
	}
	browser := p.tools.options.BrowserActions
	if c.screenVision == llm.VisionSupported && (!browser.Capabilities.Available ||
		c.screenAuthority == "" || string(browser.Authority) != c.screenAuthority) {
		return false
	}
	// The image projector looks up results by durable call ID. Reject any
	// alias across the two segments before it can enrich an old pair again.
	for _, round := range p.toolRounds {
		for _, call := range round.Calls {
			if call.ToolName != string(toolgateway.BrowserScreenshotTool) {
				continue
			}
			for _, old := range c.messages {
				if slices.ContainsFunc(old.ToolResults, func(r llm.ToolResult) bool { return r.ToolCallID == call.CallID }) {
					return false
				}
			}
		}
	}
	return true
}

// Rebuild all current capabilities, instructions and history first. Only the
// original user row and the exact per-segment tool evidence may have been
// appended. If anything else changed, leave the fresh request untouched.
func (c *supervisorSegmentContinuation) take(turn domain.SupervisorTurn, p *agentTurnPreparation) supervisorSegmentContinuation {
	prior := *c
	*c = supervisorSegmentContinuation{}
	cp := turn.Checkpoint
	if !prior.active() || cp != prior.checkpoint || len(p.toolRounds) != 0 ||
		p.codingReplayBinding != prior.binding || p.tools.permission.ID != prior.permission ||
		prior.user.SessionID != turn.Run.SessionID || (prior.requiresRecall && !p.tools.options.HistoryRecall) ||
		!turn.OperatorSteering || !p.context.threadEndTurn || p.input.pendingInstructions != 0 ||
		p.input.boundaryContext == "" || p.input.modelInput != supervisorBoundaryInputDelivery(cp.PendingInput, p.input.boundaryReceipt.Returned) {
		return supervisorSegmentContinuation{}
	}
	added := len(prior.attempts) + 1
	history := p.context.history
	layout := p.layout
	layout.HistoryCount -= added
	if prior.work.tracked() {
		if !prior.work.offered(p.request.Tools) || !reflect.DeepEqual(prior.work.items, p.context.workItems) ||
			len(p.context.notes) != 0 {
			return supervisorSegmentContinuation{}
		}
		// The active board can appear or disappear. Compare it separately,
		// without exempting notes or other memory from the prefix check.
		layout.currentWorkCount = prior.layout.currentWorkCount
	}
	if layout != prior.layout || len(history) < added {
		return supervisorSegmentContinuation{}
	}
	suffix := history[len(history)-added:]
	if suffix[0].ID != prior.user.ID || suffix[0].Content != cp.PendingInput ||
		suffix[0].Provenance.SourceKind != session.SourceOperatorMessage || suffix[0].Compacted {
		return supervisorSegmentContinuation{}
	}
	for i, attempt := range prior.attempts {
		source := suffix[i+1]
		if source.Provenance.SourceKind != session.SourceToolResult || source.Provenance.SourceRef != "supervisor-tools:"+attempt || source.Compacted {
			return supervisorSegmentContinuation{}
		}
	}
	end := layout.HistoryStart + layout.HistoryCount
	input := end + layout.currentWorkCount
	fresh := p.request.Messages
	freshInput := end + added + p.layout.currentWorkCount
	base := prior.messages[:len(prior.messages)-2*prior.rounds]
	if len(fresh)-freshInput != len(base)-input+1 || input >= len(base) ||
		!reflect.DeepEqual(fresh[:end], base[:end]) ||
		!reflect.DeepEqual(fresh[freshInput], llm.Message{Role: "user", Content: p.input.modelInput}) {
		return supervisorSegmentContinuation{}
	}
	currentWork := fresh[end+added : freshInput]
	if prior.work.tracked() {
		board := supervisorWorkBoardContext(p.context.workItems, true)
		if len(p.context.workItems) == 0 {
			if len(currentWork) != 0 {
				return supervisorSegmentContinuation{}
			}
			board = `{"version":"work_board.v1","active_count":0,"included_count":0,"omitted_count":0,"items":[]}`
		} else if board == "" || !reflect.DeepEqual(currentWork, []llm.Message{{Role: "user", Content: board}}) {
			return supervisorSegmentContinuation{}
		}
		if prior.work.changed {
			prior.messages = slices.Clone(prior.messages)
			last := &prior.messages[len(prior.messages)-1]
			last.Content += "\nLatest Run work board. This replaces earlier board snapshots. Later work item receipts take precedence.\n" + board
		}
	} else if !reflect.DeepEqual(currentWork, base[end:input]) {
		return supervisorSegmentContinuation{}
	}
	// Pinned project commands follow the operator input but precede the
	// receipt. Other guidance may follow it. Remove only this exact receipt.
	after := fresh[freshInput+1:]
	evidence := toolBoundaryEvidenceMessage(turn.Run.SessionID, cp.AttemptID, p.input.boundaryContext)
	i := slices.IndexFunc(after, func(m llm.Message) bool { return reflect.DeepEqual(m, evidence) })
	if i < 0 || !reflect.DeepEqual(after[:i], base[input+1:input+1+i]) ||
		!reflect.DeepEqual(after[i+1:], base[input+1+i:]) {
		return supervisorSegmentContinuation{}
	}
	if prior.screenAuthority != "" {
		if _, err := supervisorImageBytes(llm.ChatRequest{Messages: prior.messages}); err != nil {
			return supervisorSegmentContinuation{}
		}
		for _, m := range prior.messages {
			if len(m.Images) > 0 && llm.ValidateMessageImages(m) != nil {
				return supervisorSegmentContinuation{}
			}
		}
	}
	return prior
}

// The existing public coding replay binding is transport-specific. Exclude
// opaque reasoning and all images other than verified browser evidence.
func (s *AgentRunner) continueSupervisorSegment(ctx context.Context, turn domain.SupervisorTurn, p *agentTurnPreparation,
	request llm.ChatRequest, layout modelContextLayout, prior supervisorSegmentContinuation, views supervisorEditViews,
	boundary supervisorSegmentBoundaryState, work supervisorSegmentWork,
) (supervisorSegmentContinuation, error) {
	var empty supervisorSegmentContinuation
	store, ok := s.store.(supervisorSegmentStore)
	cp, budget := turn.Checkpoint, turn.Run.Budget
	if !ok || work.invalid || !work.offered(request.Tools) || (work.tracked() && len(p.context.notes) != 0) ||
		!boundary.MaxRoundsReached || boundary.ToolBudgetZero || boundary.ContextPressure ||
		!p.context.threadEndTurn || !turn.OperatorSteering || turn.ApprovalContinuation || (turn.Recovered && !prior.active()) ||
		p.codingReplayBinding == "" || p.tools.standardCode != nil || len(request.Tools) == 0 ||
		cp.NextTurn >= budget.MaxTurns || (budget.MaxTokens > 0 && cp.TotalTokens >= budget.MaxTokens) ||
		(budget.TimeoutSeconds > 0 && cp.ExecutionMillis >= budget.TimeoutSeconds*1000) ||
		cp.PendingInput == "" || cp.PendingImageCount != 0 || cp.PendingAttachmentCount != 0 ||
		p.input.pendingInstructions != 0 || len(p.input.mcpMessages) != 0 || p.input.fileEffects != "" ||
		len(p.toolRounds) == 0 || len(p.toolRounds) > domain.MaxSupervisorToolRounds || !supervisorPublicToolHistory(request.Messages) {
		return empty, nil
	}
	if prior.active() && (len(request.Messages) < len(prior.messages) ||
		!reflect.DeepEqual(request.Messages[:len(prior.messages)], prior.messages) || !prior.screenshotsCurrent(p, s.router)) {
		return empty, nil
	}
	// The only allowable images here are in the already verified prefix.
	// Images for the current segment have not been loaded yet.
	if slices.ContainsFunc(request.Messages[len(prior.messages):], func(m llm.Message) bool { return len(m.Images) > 0 }) {
		return empty, nil
	}
	screenAuthority, screenVision := prior.screenAuthority, prior.screenVision
	lastConflict := prior.lastConflict
	requiresRecall, hasEvidence := prior.requiresRecall, false
	for _, round := range p.toolRounds {
		if round.ProjectHook() || !round.Complete() {
			return empty, nil
		}
		for _, call := range round.Calls {
			lastConflict.observe(&call)
			name := toolgateway.ToolName(call.ToolName)
			if toolgateway.IsHistoryRecallTool(name) {
				if !p.tools.options.HistoryRecall || !supervisorOffersTool(request.Tools, call.ToolName) || !supervisorSegmentRecall(turn, call) {
					return empty, nil
				}
				requiresRecall = true
				continue
			}
			hasEvidence = true
			if supervisorBoardMutation(call) && work.tracked() {
				continue
			}
			if !codingReplayTool(call.ToolName) && name != toolgateway.SkillReadTool && !toolgateway.IsBrowserActionTool(name) {
				return empty, nil
			}
			if name == toolgateway.BrowserScreenshotTool && call.Status == domain.SupervisorToolCompleted {
				screenVision = s.router.DescribeVision(p.ref).State
				if screenVision == llm.VisionSupported {
					browser := p.tools.options.BrowserActions
					if !browser.Capabilities.Available || len(browser.Authority) == 0 || string(browser.Authority) != call.AuthorityJSON {
						return empty, nil
					}
					screenAuthority = call.AuthorityJSON
				}
			}
		}
	}
	tail := layout.currentTurnMessages(request.Messages)
	if !hasEvidence || len(tail) < 1+2*(prior.rounds+len(p.toolRounds)) || !reflect.DeepEqual(tail[0], llm.Message{Role: "user", Content: cp.PendingInput}) {
		return empty, nil
	}
	// Validate only the current segment's screenshots while their original
	// attempt is active. The ordinary projector counts all prior image bytes
	// and supplies the same explicit limitation when pixels cannot be sent.
	request, err := s.supervisorBrowserImages(ctx, cp, p.ref, request, p.toolRounds)
	if err != nil {
		return empty, err
	}
	next, user, advanced, err := store.AdvanceSupervisorToolSegment(ctx, cp)
	if err != nil || !advanced {
		return empty, err
	}

	// Freeze field ordering and advisories exactly as on the wire. Current
	// permissions, project guidance and tool schemas still come from the next
	// turn, and the newest result gets its own freshly computed allowance.
	request.Messages = slices.Clone(request.Messages)
	retainCodingRuntimeFacts(layout.currentTurnMessages(request.Messages), p.codingReplay, cp.PendingInput)
	request = views.project(request, layout)
	return supervisorSegmentContinuation{
		checkpoint: next, rounds: prior.rounds + len(p.toolRounds), user: user, attempts: append(prior.attempts, cp.AttemptID),
		binding: p.codingReplayBinding, permission: p.tools.permission.ID, budgetFact: boundary.toolBudgetFact(),
		messages: request.Messages, layout: layout, requiresRecall: requiresRecall, work: work, lastConflict: lastConflict,
		screenAuthority: screenAuthority, screenVision: screenVision,
	}, nil
}

// Recall results remain excluded from persisted receipts and coding replay.
// The store has already checked the exact page against its sealed sources.
// Carry only immutable observations from this Run. In particular a search
// may also have returned mutable notes, expiring memory or inherited data.
func supervisorSegmentRecall(turn domain.SupervisorTurn, call domain.SupervisorToolCall) bool {
	if call.RunID != turn.Run.ID || turn.Checkpoint.RunID != turn.Run.ID ||
		call.Turn != turn.Checkpoint.NextTurn || call.AttemptID != turn.Checkpoint.AttemptID ||
		len(call.ResultJSON) > llm.MaxProviderToolResultSize {
		return false
	}
	if call.Status != domain.SupervisorToolCompleted {
		// Only an exact missing-source failure is projected as a generic
		// error. Do not extend the life of any executor diagnostic.
		return supervisorMissingRecall(call)
	}
	var envelope supervisorToolResultEnvelope
	if json.Unmarshal([]byte(call.ResultJSON), &envelope) != nil || envelope.Version != supervisorToolResultVersion ||
		envelope.Tool != call.ToolName || envelope.Status != string(call.Status) || envelope.Code != "" ||
		envelope.Metadata["history_recall"] != "true" || envelope.Metadata["untrusted_output"] != "true" {
		return false
	}
	var page struct {
		Version               string                 `json:"version"`
		RunID                 string                 `json:"run_id"`
		InstructionAuthorized *bool                  `json:"instruction_authorized"`
		Record                *domain.HistoryRecord  `json:"record"`
		Records               []domain.HistoryRecord `json:"records"`
	}
	if json.Unmarshal([]byte(envelope.Stdout), &page) != nil || page.Version != domain.HistoryRecallVersion ||
		page.RunID != turn.Run.ID || page.InstructionAuthorized == nil || *page.InstructionAuthorized {
		return false
	}
	switch toolgateway.ToolName(call.ToolName) {
	case toolgateway.HistoryReadTool:
		if page.Record == nil || page.Records != nil {
			return false
		}
		page.Records = []domain.HistoryRecord{*page.Record}
	case toolgateway.HistorySearchTool:
		if page.Record != nil || page.Records == nil {
			return false
		}
	default:
		return false
	}
	for _, source := range page.Records {
		if source.RunID != turn.Run.ID || source.SessionID != turn.Run.SessionID || source.RetentionUntil != "" {
			return false
		}
		switch source.Kind {
		case "tool_call":
			if source.SourceKind != session.SourceToolResult || !domain.SupervisorToolCallStatus(source.Status).Terminal() {
				return false
			}
		case "message":
			if source.SourceKind != session.SourceOperatorMessage && source.SourceKind != session.SourceModelResponse {
				return false
			}
		default:
			return false
		}
	}
	return true
}
