package llm

import (
	"slices"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/redact"
)

// The generated prefix includes public assistant text before a tool call.
// Replaying only the call can turn a large write into wholly new input. Keep
// the original sequence and IDs using the same bound native replay as a
// private block. Plain text, tool-only replies and rich blocks are unchanged.
func (b *anthropicReplayBuilder) hasPublicToolPreface(calls int) bool {
	if calls == 0 || b.textBytes == 0 || len(b.blocks) != calls+1 || !replayIdentity(b.responseID) {
		return false
	}
	for i, p := range b.blocks {
		block := p.block
		if !p.closed || p.hasCitationDelta || len(block.Citations)+len(block.Caller)+len(block.ToolsetName) != 0 {
			return false
		}
		if i == 0 && block.Type != "text" || i > 0 && block.Type != "tool_use" {
			return false
		}
	}
	return true
}

// publicToolPreface identifies the only Messages replay shape that can be
// represented in ordinary coding history without signed or provider data.
func (r *ProviderReplay) publicToolPreface() bool {
	if r == nil || r.version != 2 || r.transport != HarnessTransportAnthropicMessages ||
		len(r.calls) == 0 || len(r.parts) != len(r.calls)+1 {
		return false
	}
	for i, part := range r.parts {
		if len(part.Opaque) != 0 || i == 0 && part.Kind != "text" || i > 0 && part.Kind != "tool" {
			return false
		}
	}
	return true
}

// PublicCodingPair materializes only ordinary assistant text, accepted
// arguments and their adjacent results. Neither the original arguments nor
// any provider-private block can enter the cross-turn coding history.
func (r *ProviderReplay) PublicCodingPair(assistant, results Message) (Message, Message, bool) {
	if !r.publicToolPreface() || assistant.Replay != r || assistant.Role != "assistant" ||
		results.Role != "user" || results.Replay != nil || assistant.Content != r.AssistantText() ||
		len(results.ToolResults) != len(r.calls) || r.ValidateToolCalls(assistant.ToolCalls) != nil {
		return Message{}, Message{}, false
	}
	assistant.Replay = nil
	assistant.ToolCalls = slices.Clone(assistant.ToolCalls)
	results.ToolResults = slices.Clone(results.ToolResults)
	for i, c := range r.calls {
		if results.ToolResults[i].ToolCallID != c.DurableID || redact.String(c.WireID) != c.WireID {
			return Message{}, Message{}, false
		}
		assistant.ToolCalls[i].ID = c.WireID
		results.ToolResults[i].ToolCallID = c.WireID
	}
	return assistant, results, true
}
