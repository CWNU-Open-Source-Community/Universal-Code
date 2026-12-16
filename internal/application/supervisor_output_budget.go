package application

import (
	"fmt"
	"slices"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

const supervisorInitialCodeStatePrefix = "Host-reported Standard Code state at the start of this turn (no permission grant):\n"
const supervisorRuntimeFactsPrefix = "Current host-reported request state (no permission grant):\n"

// Keep tool-output policy stable across rounds. The current numeric allowance follows the transcript.
func supervisorOutputBudgetGuidance(request llm.ChatRequest, window llm.ContextWindow, configuredCap, historyStart int) llm.ChatRequest {
	allowance := "This request uses the provider's default output allowance."
	if configuredCap > 0 {
		allowance = fmt.Sprintf("The model's output limit is at most %d tokens including tool arguments; the remaining task budget can lower it.", window.OutputLimit(configuredCap))
	}
	guide := llm.Message{Role: "system", Content: allowance + " Emit complete tool arguments and preserve prior successful work. A truncated response will not dispatch its tool calls. Never depend on a partial call. Do not claim that a proposal was applied without its successful apply result. Validate generated code or markup with an offered parser/test command before claiming it works; browser XML errors are failures to fix, not successful rendering."}
	for _, tool := range request.Tools {
		if tool.Name == "workspace_change" {
			guide.Content += " For code changes, inspect the target, edit it, then run a focused check. For workspace_change the complete JSON limit is 256 KiB for create or replace and 90 KiB for other actions. For large changes, create a small working skeleton, then expand it in separate rounds with exact-hash patches. Always wait for each result. A complete workspace_read page (including a retained receipt) gives observed text and the whole-file content_sha256, not approval. Use action=propose_patch with replacements [{old_text, new_text, expected_occurrences}] and that hash. action=replace needs the observed full-file expected_sha256. Preserve unrelated content. Use action=create with expected_sha256=missing only for new files. Automatic edits apply in one step (status=applied, file_written=true). If review_required, wait for the host to apply the approved edit. Use workspace_apply only to recover unapplied approved edits. Hashes are checked before writing. Re-read missing or redacted text and resolve conflicts, but do not reread unchanged data just because a segment ended. Advance with an edit, test or answer once you have the relevant text. Keep read-only tasks read-only."
			break
		}
	}
	request.Messages = slices.Insert(slices.Clone(request.Messages), historyStart, guide)
	return request
}

// Append after binding the operator input and attachments, before replaying this turn's tools.
func supervisorInitialStandardCodeState(messages []llm.Message, standardCode *standardCodeSupervisorTurn) []llm.Message {
	if standardCode == nil || standardCode.initialStateText == "" {
		return messages
	}
	return append(messages, llm.Message{Role: standardCode.initialStateRole,
		Content: supervisorInitialCodeStatePrefix + standardCode.initialStateText})
}

func supervisorHostStateRole(transport string) string {
	if transport == llm.HarnessTransportAnthropicMessages {
		return "user" // The Messages API hoists system items ahead of the entire transcript.
	}
	return "system"
}

// Once all native pairs for this segment have been compacted, the final
// user-role message can be a tool receipt rather than a new instruction.
// Restore that distinction as host state, without promoting any receipt
// content, specific outcome, historical permission or tool arguments.
func (plan supervisorSegmentReceipt) continuationFact() string {
	if len(plan.ReceiptedRounds) == 0 {
		return ""
	}
	for _, round := range plan.NativeRounds {
		if !round.ProjectHook() {
			return ""
		}
	}
	for _, round := range plan.ReceiptedRounds {
		if !round.ProjectHook() {
			return "Continue the same user turn. The tool receipt represents earlier calls from this turn that no longer fit as native pairs. A recorded_applied observation documents an applied file change. A proposal or a completed call alone does not. Do not repeat completed work. Verify unknown outcomes before relying on them. If the results satisfy the request, answer now. Otherwise continue from those results."
		}
	}
	return ""
}

// Project request-local facts separately from the reusable instructions and history.
// The Go budget and permission gates remain authoritative.
func supervisorRuntimeFacts(request llm.ChatRequest, window llm.ContextWindow, configuredCap, historyEnd int, standardCode *standardCodeSupervisorTurn, readFeedback string) llm.ChatRequest {
	var facts []string
	if len(request.Tools) > 0 && request.MaxTokens > 0 && window.OutputLimit(request.MaxTokens) != window.OutputLimit(configuredCap) {
		facts = append(facts, fmt.Sprintf("This request has an output limit of %d tokens including tool arguments.", window.OutputLimit(request.MaxTokens)))
	}
	if standardCode != nil {
		if current := standardCode.runtimeState(); current != standardCode.initialStateText {
			facts = append(facts, current)
		}
	}
	if readFeedback != "" {
		facts = append(facts, readFeedback)
	}
	if len(facts) == 0 {
		return request
	}
	role := supervisorHostStateRole(request.Metadata["harness_transport"])
	text := supervisorRuntimeFactsPrefix + strings.Join(facts, "\n")
	request.Messages = slices.Clone(request.Messages)
	for i := len(request.Messages) - 1; i >= max(0, historyEnd); i-- {
		msg := &request.Messages[i]
		if msg.Role != "user" || len(msg.ToolResults) == 0 {
			continue
		}
		// Never insert between a native tool call and its results or modify a result.
		// The Messages API supports text in the same result turn. Chat, Responses
		// and Ollama map that text to a new operator turn, which can end replay.
		if role == "system" {
			after := i + 1
			for after < len(request.Messages) && request.Messages[after].Role == "system" {
				after++ // Keep guidance bound to this completed read ahead of transient facts.
			}
			request.Messages = slices.Insert(request.Messages, after, llm.Message{Role: role, Content: text})
		} else if msg.Content == "" {
			msg.Content = text
		} else {
			msg.Content += "\n\n" + text
		}
		return request
	}
	request.Messages = append(request.Messages, llm.Message{Role: role, Content: text})
	return request
}
