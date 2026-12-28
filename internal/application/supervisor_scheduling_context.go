package application

import (
	"encoding/json"
	"slices"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

// A no-tools decision has a different provider prefix from the tool-enabled
// segment. Avoid paying again for large file bodies already written by an
// earlier complete batch. Preserve the most recent batch and all checks.
// The original call and result remain independently addressable on continue.
func supervisorSchedulingContext(request llm.ChatRequest, boundary supervisorSegmentBoundaryState,
	rounds []domain.SupervisorToolRound, sessionID string,
) llm.ChatRequest {
	if !boundary.MaxRoundsReached || boundary.ToolBudgetZero || boundary.NoAcceptedBatch ||
		boundary.ContextPressure || len(rounds) < 2 || !supervisorOffersTool(request.Tools, "history_read") {
		return request
	}

	if !supervisorPublicToolHistory(request.Messages) {
		return request
	}

	// Walk only this segment's native suffix, using its original expansion
	// widths. Never match a historical or operator message by text.
	var calls []domain.SupervisorToolCall
	for _, round := range rounds {
		calls = append(calls, round.Calls...)
	}
	replaced := supervisorReplacedReads(calls)
	protectReferencedReads(replaced, calls, request.Messages)
	var modified []llm.Message
	first := len(calls)
	end := len(request.Messages)
	var replacements map[int]llm.Message
	latest := true
	for i := len(rounds) - 1; i >= 0; i-- {
		round := rounds[i]
		first -= len(round.Calls)
		if round.ProjectHook() {
			end -= len(round.Calls)
			continue
		}
		end -= 2
		if end < 0 {
			return request
		}
		if latest {
			latest = false
			continue
		}
		a, b := request.Messages[end], request.Messages[end+1]
		if len(replaced) > 0 && a.Role == "assistant" && b.Role == "user" && len(a.ToolCalls) == len(round.Calls) && len(b.ToolResults) == len(round.Calls) {
			var results []llm.ToolResult
			for n, c := range round.Calls {
				if !replaced[first+n] {
					continue
				}
				if text, ok := replacedReadEvidence(c, a.ToolCalls[n], b.ToolResults[n]); ok {
					if results == nil {
						results = slices.Clone(b.ToolResults)
					}
					results[n].Content = text
				}
			}
			if results != nil {
				if modified == nil {
					modified = slices.Clone(request.Messages)
				}
				modified[end+1].ToolResults = results
			}
		}
		if len(round.Calls) != 1 {
			continue
		}
		call := round.Calls[0]
		if call.ToolName != "workspace_change" || call.Status != domain.SupervisorToolCompleted {
			continue
		}
		if evidence, ok := schedulingWriteEvidence(sessionID, call, a, b); ok {
			if replacements == nil {
				replacements = make(map[int]llm.Message)
			}
			replacements[end] = evidence
		}
	}
	if end < 0 {
		return request
	}
	if modified != nil {
		request.Messages = modified
	}
	if len(replacements) == 0 {
		return request
	}
	messages := make([]llm.Message, 0, len(request.Messages)-len(replacements))
	for i := 0; i < len(request.Messages); i++ {
		if evidence, ok := replacements[i]; ok {
			messages = append(messages, evidence)
			i++
		} else {
			messages = append(messages, request.Messages[i])
		}
	}
	request.Messages = messages
	return request
}

func schedulingWriteEvidence(sessionID string, call domain.SupervisorToolCall, assistant, result llm.Message) (llm.Message, bool) {
	if assistant.Role != "assistant" || result.Role != "user" || assistant.Replay != nil || result.Replay != nil ||
		assistant.Content != "" || result.Content != "" || len(assistant.Images)+len(result.Images)+len(assistant.ToolResults)+len(result.ToolCalls) != 0 ||
		len(assistant.ToolCalls) != 1 || len(result.ToolResults) != 1 {
		return llm.Message{}, false
	}
	proposal, receipt := assistant.ToolCalls[0], result.ToolResults[0]
	if proposal.Name != call.ToolName || proposal.ID != call.CallID || receipt.ToolCallID != call.CallID || receipt.IsError ||
		string(proposal.Arguments) != call.PayloadJSON || len(proposal.Arguments) <= len(receipt.Content) {
		return llm.Message{}, false
	}
	observation := domain.ObservedSupervisorToolEffect(call)
	if observation == nil || observation.Effect != "recorded_applied" || observation.FileWritten == nil || !*observation.FileWritten ||
		observation.Replayed == nil || *observation.Replayed {
		return llm.Message{}, false
	}
	if expected, err := supervisorToolContextResult(call); err != nil || expected != receipt.Content {
		return llm.Message{}, false
	}
	var envelope supervisorToolResultEnvelope
	if json.Unmarshal([]byte(receipt.Content), &envelope) != nil || envelope.Truncated || envelope.Code != "" ||
		envelope.Version != supervisorToolResultVersion || envelope.Tool != call.ToolName || envelope.Status != "completed" {
		return llm.Message{}, false
	}
	original := domain.SupervisorToolResultReference(call)
	arguments := original
	arguments.Part, arguments.ExpectedSHA256 = "arguments", session.ContentSHA256(call.PayloadJSON)
	raw, err := json.Marshal(struct {
		CallID           string                       `json:"call_id"`
		Observation      *domain.SupervisorToolEffect `json:"observation"`
		Result           json.RawMessage              `json:"result"`
		OriginalResult   domain.HistoryReadRequest    `json:"original_result"`
		OmittedArguments domain.HistoryReadRequest    `json:"omitted_arguments"`
	}{call.CallID, observation, json.RawMessage(receipt.Content), original, arguments})
	if err != nil {
		return llm.Message{}, false
	}
	evidence := toolBoundaryEvidenceMessage(sessionID, call.AttemptID, string(raw))
	return evidence, len(evidence.Content) < len(proposal.Arguments)+len(receipt.Content) &&
		estimateModelMessageTokens(evidence) < estimateModelMessageTokens(assistant)+estimateModelMessageTokens(result)
}

func supervisorPublicToolHistory(messages []llm.Message) bool {
	// Any opaque replay can be bound to earlier input, even if the current
	// provider does not require private reasoning on every response.
	for i, message := range messages {
		if message.Replay == nil {
			continue
		}
		if i+1 == len(messages) {
			return false
		}
		if _, _, ok := message.Replay.PublicCodingPair(message, messages[i+1]); !ok {
			return false
		}
	}
	return true
}
