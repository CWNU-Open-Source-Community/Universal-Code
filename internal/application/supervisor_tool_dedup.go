package application

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

// Only native, visible pages in this request can supply another read's text.
// The model may see provider-specific call IDs, so refer to the artifact ID
// already present in the earlier result, never to a guessed wire ID.
type visibleReadVersion struct {
	run, attempt, agent, agentAttempt string
	authority, generation             string
	workspace, root, path, hash       string
	encoding, newline                 string
	turn, lines, bytes                int
}

type visibleReadPage struct {
	artifact string
	start    int
	lines    []string
}

type visibleWorkspaceReads map[visibleReadVersion][]visibleReadPage

func (reads visibleWorkspaceReads) observe(call domain.SupervisorToolCall, env supervisorToolResultEnvelope,
	page map[string]any, full, generation string,
) string {
	artifact := env.Metadata["artifact_stdout_id"]
	if artifact == "" || env.Code != "" || page["content_from"] != nil || page["content_omitted"] != nil {
		return full
	}
	start, end := int(page["start_line"].(float64)), int(page["end_line"].(float64))
	total := int(page["total_lines"].(float64))
	// A bounded range legitimately has truncated=true. A clipped envelope or
	// a page missing any line in its declared range must never supply text.
	lines := strings.Split(page["content"].(string), "\n")
	if page["truncated"] != (start > 1 || end < total) ||
		!workspaceCoveragePageConsistent(workspaceCoveragePage{call: call, page: page, start: start, end: end, lines: lines}) {
		return full
	}
	version := visibleReadVersion{
		run: call.RunID, attempt: call.AttemptID, agent: call.AgentID, agentAttempt: call.AgentAttemptID,
		turn: call.Turn, authority: call.AuthorityJSON, generation: generation,
		workspace: page["workspace_id"].(string), root: page["root_fingerprint"].(string),
		path: page["path"].(string), hash: page["content_sha256"].(string),
		encoding: page["encoding"].(string), newline: page["newline"].(string),
		lines: total, bytes: int(page["total_bytes"].(float64)),
	}
	for _, prior := range reads[version] {
		offset := start - prior.start
		if offset < 0 || offset+len(lines) > len(prior.lines) || !slices.Equal(lines, prior.lines[offset:offset+len(lines)]) {
			continue
		}
		// Rewrite only this result. Keep exact numbers and future page fields.
		var fields map[string]json.RawMessage
		if json.Unmarshal([]byte(env.Stdout), &fields) != nil {
			return full
		}
		ref, err := json.Marshal(map[string]string{"artifact_stdout_id": prior.artifact})
		if err != nil {
			return full
		}
		delete(fields, "content")
		fields["content_from"] = ref
		env.Stdout, err = marshalSupervisorModelJSON(fields)
		if err != nil {
			return full
		}
		if compact, err := marshalSupervisorModelJSON(env); err == nil && len(compact) < len(full) {
			return compact
		}
		return full
	}
	reads[version] = append(reads[version], visibleReadPage{artifact: artifact, start: start, lines: lines})
	return full
}

// The optional no-tools scheduling view can replace obsolete reads with
// history receipts. Keep a source page while any native result refers to it.
func protectReferencedReads(replaced map[int]bool, calls []domain.SupervisorToolCall, messages []llm.Message) {
	if len(replaced) == 0 {
		return
	}
	needed := map[string]bool{}
	for _, message := range messages {
		for _, result := range message.ToolResults {
			if !strings.Contains(result.Content, "content_from") {
				continue
			}
			var env supervisorToolResultEnvelope
			var page struct {
				From struct {
					Artifact string `json:"artifact_stdout_id"`
				} `json:"content_from"`
			}
			if json.Unmarshal([]byte(result.Content), &env) == nil && env.Tool == "workspace_read" &&
				json.Unmarshal([]byte(env.Stdout), &page) == nil && page.From.Artifact != "" {
				needed[page.From.Artifact] = true
			}
		}
	}
	if len(needed) == 0 {
		return
	}
	for i := range replaced {
		var env supervisorToolResultEnvelope
		if json.Unmarshal([]byte(calls[i].ResultJSON), &env) == nil && needed[env.Metadata["artifact_stdout_id"]] {
			delete(replaced, i)
		}
	}
}
