package application

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/providerhistory"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/redact"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

type supervisorCodingReplayStore interface {
	LoadSupervisorCodingReplay(context.Context, domain.SupervisorCheckpoint, string, []int64) (map[int64]providerhistory.CodingTurn, error)
}

func (s *AgentRunner) supervisorCodingReplayBinding(ref llm.ModelRef, turn domain.SupervisorTurn) string {
	if ref.Provider != "deepseek" || turn.Mode.Surface != domain.ExecutionSurfaceCode {
		return ""
	}
	profile, err := s.router.HarnessProfile(ref)
	if err != nil || profile.TransportProtocol != llm.HarnessTransportAnthropicMessages {
		return ""
	}
	return profile.BindingDigest
}

func (s *AgentRunner) supervisorMessagesWithCodingReplay(ctx context.Context, turn domain.SupervisorTurn,
	binding string, history []session.Message, messages []llm.Message, layout modelContextLayout,
) ([]llm.Message, modelContextLayout, error) {
	reader, ok := s.store.(supervisorCodingReplayStore)
	if !ok || binding == "" || layout.HistoryCount == 0 {
		return messages, layout, nil
	}
	var sources []session.Message
	var replies []int64
	for _, source := range history {
		switch session.ProjectContextMessage(source).Role {
		case "user", "assistant", "system":
			sources = append(sources, source)
		}
		if source.Role == "assistant" && source.Provenance.SourceKind == session.SourceModelResponse {
			replies = append(replies, source.ID)
		}
	}
	if len(sources) != layout.HistoryCount || len(replies) == 0 {
		return messages, layout, nil
	}
	replays, err := reader.LoadSupervisorCodingReplay(ctx, turn.Checkpoint, binding, replies)
	if err != nil || len(replays) == 0 {
		return messages, layout, err
	}
	end := layout.HistoryStart + layout.HistoryCount
	projected := messages[layout.HistoryStart:end]
	result := append([]llm.Message(nil), messages[:layout.HistoryStart]...)
	for i := 0; i < len(sources); i++ {
		result = append(result, projected[i])
		if sources[i].Provenance.SourceKind != session.SourceOperatorMessage || projected[i].Role != "user" ||
			len(projected[i].Images) > 0 || sources[i].Compacted {
			continue
		}
		reply := i + 1
		if reply < len(sources) && sources[reply].Provenance.SourceKind == session.SourceToolResult {
			reply++
		}
		if reply >= len(sources) {
			continue
		}
		record, found := replays[sources[reply].ID]
		if !found || record.UserMessageID != sources[i].ID || projected[reply].Role != "assistant" ||
			len(projected[reply].Images) > 0 || sources[reply].Compacted ||
			record.Replay.ReplySHA256 != sources[reply].Provenance.ContentSHA256 ||
			record.Replay.InputSHA256 != session.ContentSHA256(strings.TrimSpace(projected[i].Content)) {
			continue
		}
		if reply == i+2 && (sources[i+1].Provenance.SourceRef != "supervisor-tools:"+record.AttemptID ||
			sources[i+1].Compacted || len(projected[i+1].Images) > 0) {
			continue
		}
		result = append(result, record.Replay.Messages...)
		answer := projected[reply]
		if record.Replay.Reply != "" {
			answer.Content = record.Replay.Reply
		}
		result = append(result, answer)
		i = reply
	}
	layout.HistoryCount = len(result) - layout.HistoryStart
	return append(result, messages[end:]...), layout, nil
}

// Keep the advisory already delivered next to a completed native result.
// The most recent result always gets its freshly computed state.
func retainCodingRuntimeFacts(messages []llm.Message, prior *llm.CodingTurnReplay, input string) {
	if prior == nil || prior.InputSHA256 != session.ContentSHA256(strings.TrimSpace(input)) {
		return
	}
	last := len(messages)
	for last > 0 && len(messages[last-1].ToolResults) == 0 {
		last--
	}
	// Match the same validated assistant/result pair used during capture.
	// A native call can have a different durable ID from its public wire ID.
	for i := 1; i+1 < last; i++ {
		assistant, result := messages[i-1], messages[i]
		if result.Role != "user" || result.Content != "" || len(result.ToolResults) == 0 {
			continue
		}
		if assistant.Replay != nil {
			var ok bool
			assistant, result, ok = assistant.Replay.PublicCodingPair(assistant, result)
			if !ok {
				continue
			}
		}
		for j, previous := range prior.Messages {
			if j > 0 && strings.HasPrefix(previous.Content, supervisorRuntimeFactsPrefix) &&
				reflect.DeepEqual(result.ToolResults, previous.ToolResults) &&
				reflect.DeepEqual(assistant, prior.Messages[j-1]) {
				messages[i].Content = previous.Content
				break
			}
		}
	}
}

// Accept only a normal user input, Go's coding-state advisories and adjacent
// native coding call/result pairs. Attachments, recovered segments and other
// context still use the existing history and recall paths.
func captureSupervisorCodingReplay(binding, input string, tail []llm.Message, rounds int) *llm.CodingTurnReplay {
	if binding == "" || len(tail) == 0 || strings.TrimSpace(input) == "" ||
		tail[0].Role != "user" || tail[0].Content != input ||
		len(tail[0].Images)+len(tail[0].ToolCalls)+len(tail[0].ToolResults) != 0 || tail[0].Replay != nil {
		return nil
	}
	replay := &llm.CodingTurnReplay{BindingDigest: binding, InputSHA256: session.ContentSHA256(strings.TrimSpace(input))}
	var calls []llm.ToolCall
	for _, message := range tail[1:] {
		if len(message.Images) > 0 || message.Replay != nil && message.Role != "assistant" {
			return nil
		}
		switch {
		case message.Role == "system" && len(calls)+len(message.ToolCalls)+len(message.ToolResults) == 0 &&
			(message.Content == threadPeerMessageGuidance || strings.HasPrefix(message.Content, supervisorProjectCommandsPrefix)):
			// Messages puts these Go-owned instructions in the current top-level system prompt.
			continue
		case message.Role == "user" && len(calls) == 0 && len(message.ToolResults) == 0 &&
			(strings.HasPrefix(message.Content, supervisorInitialCodeStatePrefix) || strings.HasPrefix(message.Content, supervisorRuntimeFactsPrefix)):
		case message.Role == "assistant" && len(calls) == 0 && len(message.ToolCalls) > 0 && len(message.ToolResults) == 0:
			for _, call := range message.ToolCalls {
				if !codingReplayTool(call.Name) {
					return nil
				}
			}
			calls = message.ToolCalls
		case message.Role == "user" && len(calls) > 0 && len(calls) == len(message.ToolResults) &&
			(message.Content == "" || strings.HasPrefix(message.Content, supervisorRuntimeFactsPrefix)):
			for i, call := range calls {
				if call.ID != message.ToolResults[i].ToolCallID {
					return nil
				}
			}
			original := &replay.Messages[len(replay.Messages)-1]
			if original.Replay != nil {
				assistant, results, ok := original.Replay.PublicCodingPair(*original, message)
				if !ok {
					return nil
				}
				*original, message = assistant, results
			}
			calls = nil
			rounds--
		default:
			return nil
		}
		replay.Messages = append(replay.Messages, message)
	}
	if rounds != 0 || len(calls) > 0 {
		return nil
	}
	return replay
}

func codingReplayTool(name string) bool {
	switch toolgateway.ToolName(name) {
	case toolgateway.WorkspaceListTool, toolgateway.WorkspaceGlobTool, toolgateway.WorkspaceGrepTool,
		toolgateway.WorkspaceReadTool, toolgateway.WorkspaceChangeTool, toolgateway.WorkspaceApplyTool,
		toolgateway.CommandRuntimeTool, toolgateway.RunTestsTool, toolgateway.RunCodeTool:
		return true
	default:
		return false
	}
}

func acceptSupervisorCodingReplay(replay *llm.CodingTurnReplay, native string, action domain.RootAction) *llm.CodingTurnReplay {
	if replay == nil || (action.Kind != domain.RootActionFinish && action.Kind != domain.RootActionWait) {
		return nil
	}
	result := *replay
	text := strings.TrimSpace(native)
	var projected domain.RootAction
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.DisallowUnknownFields()
	if json.Valid([]byte(text)) && decoder.Decode(&projected) == nil && projected == action && redact.String(text) == text {
		result.Reply = text
	}
	return &result
}
