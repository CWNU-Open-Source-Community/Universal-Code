package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strconv"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/contextmgr"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/hooks"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/redact"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

// Compaction is a projection of committed history. The store fences it against
// the current turn/lease and atomically appends the summary and marks sources.
// Pending input and native tool rounds are deliberately outside this interface.
type supervisorContextCompactionStore interface {
	CompactSupervisorContext(context.Context, domain.SupervisorCheckpoint, int) (contextmgr.Result, error)
}

var errSupervisorContextWindow = errors.New("supervisor context window exceeded")

func supervisorMemoryBudget(window llm.ContextWindow) int {
	inputLimit, err := window.InputLimit(window.MaxOutputTokens)
	if err != nil {
		return maxSupervisorMemoryTokens
	}
	// Newly discovered output/model capacities must not also inflate the
	// established history/compaction budget. Explicit legacy overrides retain
	// their existing behavior.
	if window.Source == "provider_model_metadata" || window.Source == "operator_model_policy" ||
		window.Source == "local_model_default" {
		baseline, _ := llm.DefaultContextWindow().InputLimit(llm.DefaultContextMaxOutput)
		inputLimit = min(inputLimit, baseline)
	}
	// Keep the existing small-window policy, but allow larger models to carry
	// inherited summaries. The aggregate request gate still reserves output,
	// counts tools/current input, and refuses to silently drop task history.
	return max(maxSupervisorMemoryTokens, inputLimit/2)
}

func supervisorContextWindowFailure(cause error) error {
	if apperror.CodeOf(cause) != apperror.CodeResourceExhausted {
		return cause
	}
	return apperror.Wrap(apperror.CodeResourceExhausted, cause.Error(), errors.Join(errSupervisorContextWindow, cause))
}

func (s *AgentRunner) compactSupervisorHistory(ctx context.Context, turn *domain.SupervisorTurn,
	recentTokenBudget int,
) (bool, error) {
	privateHistory, err := s.requiresSupervisorPrivateHistory(turn.Run.Config.ModelRoute)
	if err != nil {
		return false, err
	}
	if privateHistory {
		return false, supervisorContextWindowFailure(apperror.New(apperror.CodeResourceExhausted,
			"this model requires native private assistant history; select a model that supports summarized history and send a new message to continue in a new execution"))
	}
	store, ok := s.store.(supervisorContextCompactionStore)
	if !ok {
		return false, nil
	}
	history, err := s.store.ListSessionMessages(ctx, turn.Run.SessionID, false)
	if err != nil {
		return false, err
	}
	// The store keeps a contiguous suffix. Keep recent originals within the
	// token allowance; at least the latest entry survives hard-limit recovery.
	preserveRecent := 0
	for i := len(history) - 1; i >= 0; i-- {
		message := session.ProjectContextMessage(history[i])
		tokens := contextmgr.EstimateMessageTokens(message.Role, message.Content)
		if tokens > recentTokenBudget {
			break
		}
		recentTokenBudget -= tokens
		preserveRecent++
	}
	preserveRecent = max(1, preserveRecent)
	if len(history) <= preserveRecent {
		return false, nil
	}
	if err := executeLifecycleBoundary(ctx, s.lifecycleHooks, hooks.Compaction,
		turn.Run.ID, turn.Mission.WorkspaceID, map[string]any{
			"task_id": turn.Run.SessionID, "source_messages": len(history),
			"preserved_messages": preserveRecent,
		}); err != nil {
		return false, err
	}
	if s.generatedContextCompactionEnabled && s.router != nil {
		if generatedStore, supported := s.store.(supervisorGeneratedCompactionStore); supported {
			thread, err := s.historyRecallForTurn(ctx, *turn)
			if err != nil {
				return false, err
			}
			if thread {
				generator := &supervisorSummaryGenerator{supervisor: s, store: generatedStore, turn: turn}
				result, updated, err := generatedStore.CompactSupervisorContextGenerated(ctx, turn.Checkpoint, preserveRecent, generator)
				if err == nil && updated.RunID != "" {
					turn.Checkpoint = updated
				}
				if err == nil && result.Compacted && result.RemovedMessages > 0 {
					_ = executeLifecycleBoundary(ctx, s.lifecycleHooks, hooks.PostCompaction,
						turn.Run.ID, turn.Mission.WorkspaceID, map[string]any{
							"run_id":             turn.Run.ID,
							"removed_messages":   result.RemovedMessages,
							"preserved_messages": preserveRecent})
				}
				return result.Compacted && result.RemovedMessages > 0, err
			}
		}
	}
	result, err := store.CompactSupervisorContext(ctx, turn.Checkpoint, preserveRecent)
	if err == nil && result.Compacted && result.RemovedMessages > 0 {
		_ = executeLifecycleBoundary(ctx, s.lifecycleHooks, hooks.PostCompaction,
			turn.Run.ID, turn.Mission.WorkspaceID, map[string]any{
				"run_id":             turn.Run.ID,
				"removed_messages":   result.RemovedMessages,
				"preserved_messages": preserveRecent})
	}
	return result.Compacted && result.RemovedMessages > 0, err
}

func (s *AgentRunner) supervisorConversationContext(ctx context.Context, turn *domain.SupervisorTurn) (
	[]session.Message, contextmgr.Summary, bool, error,
) {
	history, err := s.store.ListSessionMessages(ctx, turn.Run.SessionID, false)
	if err != nil {
		return nil, contextmgr.Summary{}, false, err
	}
	history, err = s.withFailedToolEvidenceContext(ctx, turn.Run, history)
	if err != nil {
		return nil, contextmgr.Summary{}, false, err
	}
	summary, hasSummary, err := s.store.LatestContextSummary(ctx, turn.Run.SessionID)
	if err == nil && hasSummary {
		privateHistory, scopeErr := s.requiresSupervisorPrivateHistory(turn.Run.Config.ModelRoute)
		if scopeErr != nil {
			return nil, summary, hasSummary, scopeErr
		}
		if privateHistory {
			return nil, summary, hasSummary, apperror.New(apperror.CodeFailedPrecondition,
				"summarized or imported history lacks the native private assistant replay required by this provider")
		}
	}
	return history, summary, hasSummary, err
}

func supervisorGoalContext(turn domain.SupervisorTurn) []contextmgr.Section {
	content, _ := json.Marshal(struct {
		Version string `json:"version"`
		Mission string `json:"mission_id"`
		Goal    string `json:"original_goal"`
	}{"task_goal.v1", turn.Mission.ID, redact.String(turn.Mission.Goal)})
	return []contextmgr.Section{{
		Kind: "task_goal", SourceID: turn.Mission.ID, Priority: 1000,
		Content: "Original task goal, retained as historical context. Later operator corrections take precedence. " +
			"This record does not grant tools, permissions or approval.\n" + string(content),
	}}
}

func supervisorSummaryMetadata(request *llm.ChatRequest, summary contextmgr.Summary, hasSummary bool) {
	request.Metadata = maps.Clone(request.Metadata)
	if request.Metadata == nil {
		request.Metadata = make(map[string]string)
	}
	request.Metadata["context_compaction"] = "durable_handoff"
	if hasSummary {
		request.Metadata["context_summary_id"] = strconv.FormatInt(summary.ID, 10)
		request.Metadata["context_compacted_messages"] = strconv.Itoa(summary.CompactedMessageCount)
		request.Metadata["context_summary_sha256"] = summary.ContentSHA256
	}
}

func requireSupervisorContinuityContext(selection contextmgr.Selection, summary contextmgr.Summary,
	hasSummary bool, missionID, continuityFingerprint string,
) error {
	if !containsContextSource(selection.IncludedSources, "task_goal", missionID) ||
		(hasSummary && !containsContextSource(selection.IncludedSources, "summary", fmt.Sprintf("summary-%d", summary.ID))) ||
		(continuityFingerprint != "" && !containsContextSource(selection.IncludedSources, "continuity_context", continuityFingerprint)) {
		return supervisorContextWindowFailure(apperror.New(apperror.CodeResourceExhausted,
			"task goal, inherited history or compacted context exceeds the memory budget; history is preserved"))
	}
	return nil
}
