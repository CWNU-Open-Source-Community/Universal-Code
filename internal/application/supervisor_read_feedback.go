package application

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

// Recompute advisory feedback from sealed calls, including after recovery. It
// never suppresses tools, changes a receipt, or authorizes the next operation.
// Historical reads outside the bounded lookup are simply unknown here.
func (s *AgentRunner) workspaceReadFeedback(ctx context.Context, checkpoint domain.SupervisorCheckpoint,
	hasTools bool, rounds []domain.SupervisorToolRound,
) (string, error) {
	if !hasTools || len(rounds) == 0 || !slices.ContainsFunc(rounds[len(rounds)-1].Calls, func(call domain.SupervisorToolCall) bool {
		return call.ToolName == "workspace_read" && call.Status == domain.SupervisorToolCompleted
	}) {
		return "", nil
	}
	var previous []domain.SupervisorToolCall
	if reader, ok := s.store.(supervisorToolBoundaryStore); ok {
		var err error
		previous, err = reader.ToolBoundaryContextCalls(ctx, checkpoint)
		if err != nil {
			return "", err
		}
	}
	count := repeatedWorkspaceReadCount(previous, rounds)
	if count == 0 {
		return "", nil
	}
	return fmt.Sprintf("Execution feedback from the completed tool ledger: %d workspace_read call(s) in this batch repeated observed lines at the same file hash and scope. content_from identifies the earlier visible result with those lines by artifact_stdout_id. Reuse visible text. Read missing ranges or verify current state as needed. Respect read-only tasks, approvals and current-hash checks.", count), nil
}

func repeatedWorkspaceReadCount(previous []domain.SupervisorToolCall, rounds []domain.SupervisorToolRound) int {
	previous = append([]domain.SupervisorToolCall(nil), previous...)
	sort.SliceStable(previous, func(i, j int) bool {
		if previous[i].Turn != previous[j].Turn {
			return previous[i].Turn < previous[j].Turn
		}
		if previous[i].Round != previous[j].Round {
			return previous[i].Round < previous[j].Round
		}
		return previous[i].Position < previous[j].Position
	})
	seen := map[string]map[int]string{}
	observe := func(call domain.SupervisorToolCall) bool {
		page, _, ok := supervisorWorkspaceReadPage(call)
		if !ok || page["redaction_count"].(float64) != 0 {
			return false
		}
		start, end := int(page["start_line"].(float64)), int(page["end_line"].(float64))
		lines := strings.Split(page["content"].(string), "\n")
		if len(lines) != end-start+1 {
			return false
		}
		identity := map[string]any{}
		for _, key := range []string{"workspace_id", "root_fingerprint", "path", "content_sha256", "encoding", "newline", "redaction_count", "total_lines", "total_bytes"} {
			identity[key] = page[key]
		}
		encoded, _ := json.Marshal(identity)
		key := string(encoded)
		if seen[key] == nil {
			seen[key] = map[int]string{}
		}
		repeated := true
		for i, line := range lines {
			digest := session.ContentSHA256(line)
			if seen[key][start+i] != digest {
				repeated = false
			}
			seen[key][start+i] = digest
		}
		return repeated
	}
	for _, call := range previous {
		observe(call)
	}
	repeated := 0
	// Older batches establish what was seen. Only the newest batch can
	// trigger a new advisory. Do not keep appending it after progress.
	for i, round := range rounds {
		for _, call := range round.Calls {
			if observe(call) && i == len(rounds)-1 {
				repeated++
			}
		}
	}
	return repeated
}

// Only a verified native continuation can cross attempt IDs. Remember one
// conflict for diagnostics, without retaining a replayable edit or its text.
type segmentPatchConflict struct {
	run, agent, call           string
	authority, payload, result string
}

func settledPatchConflict(call *domain.SupervisorToolCall) bool {
	return call.ToolName == string(toolgateway.WorkspaceChangeTool) && call.ProjectHook == nil &&
		call.CompletedAt != nil && call.Status == domain.SupervisorToolFailed && call.ErrorCode == string(apperror.CodeConflict)
}

func (c *segmentPatchConflict) observe(call *domain.SupervisorToolCall) {
	if isReadOnlyConcurrencySafeTool(call.ToolName) {
		return
	}
	*c = segmentPatchConflict{}
	if settledPatchConflict(call) && call.AuthorityJSON != "" {
		c.run, c.agent, c.call = call.RunID, call.AgentID, call.CallID
		c.authority = session.ContentSHA256(call.AuthorityJSON)
		c.payload = session.ContentSHA256(call.PayloadJSON)
		c.result = session.ContentSHA256(call.ResultJSON)
	}
}

func (c segmentPatchConflict) matches(call *domain.SupervisorToolCall) bool {
	return c.call != "" && c.call != call.CallID && c.run == call.RunID && c.agent == call.AgentID &&
		c.authority == session.ContentSHA256(call.AuthorityJSON) && c.payload == session.ContentSHA256(call.PayloadJSON) &&
		c.result == session.ContentSHA256(call.ResultJSON)
}

// Only compare consecutive patch attempts in the visible transcript. Pure
// reads may intervene, but any other operation could invalidate the draft.
func (prior *supervisorSegmentContinuation) repeatedPatchConflictFeedback(rounds []domain.SupervisorToolRound) string {
	if len(rounds) < 2 && !prior.active() {
		return ""
	}
	var latest *domain.SupervisorToolCall
	for i := len(rounds) - 1; i >= 0; i-- {
		if !rounds[i].Complete() {
			return ""
		}
		for j := len(rounds[i].Calls) - 1; j >= 0; j-- {
			call := &rounds[i].Calls[j]
			if isReadOnlyConcurrencySafeTool(call.ToolName) {
				continue
			}
			if !settledPatchConflict(call) {
				return ""
			}
			if latest == nil {
				latest = call
				continue
			}
			if call.Round >= latest.Round || call.CallID == latest.CallID || call.RunID != latest.RunID ||
				call.Turn != latest.Turn || call.AttemptID != latest.AttemptID || call.AgentID != latest.AgentID ||
				call.AgentAttemptID != latest.AgentAttemptID || call.AuthorityJSON == "" || call.AuthorityJSON != latest.AuthorityJSON ||
				call.PayloadJSON != latest.PayloadJSON || call.ResultJSON != latest.ResultJSON {
				return ""
			}
			return patchCountConflictAdvice(*latest)
		}
		if latest == nil {
			return "" // Nothing to advise on in the newest batch.
		}
	}
	if latest != nil && prior.active() && prior.lastConflict.matches(latest) {
		return patchCountConflictAdvice(*latest)
	}
	return ""
}

// Only a verified edit index reaches runtime facts. Never quote file contents,
// paths, or free-form diagnostics from a tool result.
func patchCountConflictAdvice(call domain.SupervisorToolCall) string {
	var fields map[string]string
	if json.Unmarshal([]byte(call.ResultJSON), &fields) != nil || len(fields) != 5 ||
		fields["version"] != supervisorToolResultVersion || fields["tool"] != call.ToolName ||
		fields["status"] != string(call.Status) || fields["code"] != call.ErrorCode {
		return ""
	}
	var edit, total, want, found int
	if _, err := fmt.Sscanf(fields["message"], "workspace patch replacement %d of %d expected %d occurrence(s), found %d after earlier replacements. No changes were written.",
		&edit, &total, &want, &found); err != nil || edit < 1 || edit > total || found < 0 || found == want {
		return ""
	}
	payload, err := toolgateway.NormalizeAgentCodePayload(toolgateway.WorkspaceChangeTool, json.RawMessage(call.PayloadJSON))
	var patch toolgateway.WorkspaceChangePayload
	if err != nil || string(payload) != call.PayloadJSON || json.Unmarshal(payload, &patch) != nil ||
		patch.Action != "propose_patch" || len(patch.Replacements) != total || patch.Replacements[edit-1].ExpectedOccurrences != want {
		return ""
	}
	advice := fmt.Sprintf("Repeated propose_patch conflict at edit %d. Do not resend the unchanged batch. ", edit)
	const reread = "re-read the failing anchor and current hash, then correct old_text and its exact match count."
	if edit > 1 {
		return advice + fmt.Sprintf("Propose only the matched prefix through edit %d if it stands alone, then refresh the file and hash. Otherwise, ", edit-1) + reread
	}
	return advice + "First, " + reread
}
