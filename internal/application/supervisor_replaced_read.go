package application

import (
	"encoding/json"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

// A path alone is not an identity. Match a page only to a strictly later
// confirmed replace of its exact version in the same execution and authority.
// This is a historical fact, not a claim about the current file on disk.
func supervisorReplacedReads(calls []domain.SupervisorToolCall) map[int]bool {
	type version struct {
		run, agent, attempt, authority            string
		turn                                      int
		workspace, root, generation, path, digest string
	}
	key := func(c domain.SupervisorToolCall, m map[string]string, path, digest string) version {
		return version{c.RunID, c.AgentID, c.AttemptID, c.AuthorityJSON, c.Turn, m["workspace_id"], m["root_fingerprint"], m["capability_generation"], path, digest}
	}
	later := make(map[version]int)
	for _, c := range calls {
		if c.ToolName != "workspace_change" || c.ProjectHook != nil || c.RunID == "" || c.AttemptID == "" || c.AuthorityJSON == "" || c.Turn < 1 || c.Round < 2 {
			continue
		}
		effect := domain.ObservedSupervisorToolEffect(c)
		if effect == nil || effect.Effect != "recorded_applied" || effect.FileWritten == nil || !*effect.FileWritten || effect.Replayed == nil || *effect.Replayed || effect.Path == "" || effect.ProposedSHA256 == "" {
			continue
		}
		var env supervisorToolResultEnvelope
		if json.Unmarshal([]byte(c.ResultJSON), &env) != nil || env.Truncated || env.Code != "" || env.Metadata["workspace_id"] == "" || !validSHA256Digest(env.Metadata["root_fingerprint"]) || !validSHA256Digest(env.Metadata["capability_generation"]) {
			continue
		}
		var edit struct {
			Operation string `json:"operation"`
			Before    string `json:"original_sha256"`
			Review    *bool  `json:"review_required"`
		}
		if json.Unmarshal([]byte(env.Stdout), &edit) != nil || edit.Operation != "replace" || edit.Review == nil || *edit.Review || !validSHA256Digest(edit.Before) || edit.Before == effect.ProposedSHA256 {
			continue
		}
		var args struct {
			Path   string `json:"path"`
			Action string `json:"action"`
			Hash   string `json:"expected_sha256"`
		}
		if json.Unmarshal([]byte(c.PayloadJSON), &args) != nil || (args.Action != "propose_patch" && args.Action != "replace") || args.Path != effect.Path || args.Hash != edit.Before {
			continue
		}
		k := key(c, env.Metadata, effect.Path, edit.Before)
		later[k] = max(later[k], c.Round)
	}
	if len(later) == 0 {
		return nil
	}
	skip := map[int]bool{}
	for i, c := range calls {
		if c.ToolName != "workspace_read" || c.ProjectHook != nil || c.Round < 1 || c.ErrorCode != "" {
			continue
		}
		page, _, ok := supervisorWorkspaceReadPage(c)
		if !ok || !workspaceCoveragePageConsistent(workspaceCoveragePage{call: c, page: page,
			start: int(page["start_line"].(float64)), end: int(page["end_line"].(float64)), lines: strings.Split(page["content"].(string), "\n")}) {
			continue
		}
		var env supervisorToolResultEnvelope
		if json.Unmarshal([]byte(c.ResultJSON), &env) != nil || env.Code != "" {
			continue
		}
		if later[key(c, env.Metadata, page["path"].(string), page["content_sha256"].(string))] > c.Round {
			skip[i] = true
		}
	}
	return skip
}

// Keep the native pair intact, including all siblings and current advice.
// Only an unmodified, matched result can be replaced by its retrieval record.
func replacedReadEvidence(c domain.SupervisorToolCall, proposal llm.ToolCall, result llm.ToolResult) (string, bool) {
	if c.CallID == "" || proposal.ID != c.CallID || result.ToolCallID != c.CallID || proposal.Name != c.ToolName || string(proposal.Arguments) != c.PayloadJSON || result.IsError {
		return "", false
	}
	expected, err := supervisorWorkspaceReadContextResult(c)
	if err != nil || result.Content != expected {
		return "", false
	}
	var env supervisorToolResultEnvelope
	var page map[string]json.RawMessage
	if json.Unmarshal([]byte(expected), &env) != nil || json.Unmarshal([]byte(env.Stdout), &page) != nil || page["content"] == nil {
		return "", false
	}
	ref, err := json.Marshal(domain.SupervisorToolResultReference(c))
	if err != nil {
		return "", false
	}
	delete(page, "content")
	page["content_omitted"] = json.RawMessage("true")
	page["version_replaced_later"] = json.RawMessage("true")
	page["original_result"] = ref
	env.Stdout, err = marshalSupervisorModelJSON(page)
	if err != nil {
		return "", false
	}
	value, err := marshalSupervisorModelJSON(env)
	return value, err == nil && len(value) < len(expected)
}
