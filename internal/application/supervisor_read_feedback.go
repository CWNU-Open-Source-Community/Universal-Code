package application

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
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
