package application

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

func supervisorWorkspaceReadContextResult(call domain.SupervisorToolCall) (string, error) {
	return visibleWorkspaceReads(nil).workspaceReadContextResult(call)
}

func (reads visibleWorkspaceReads) workspaceReadContextResult(call domain.SupervisorToolCall) (string, error) {
	page, _, ok := supervisorWorkspaceReadPage(call)
	if !ok {
		return call.ResultJSON, nil
	}
	var envelope supervisorToolResultEnvelope
	if err := json.Unmarshal([]byte(call.ResultJSON), &envelope); err != nil {
		return "", err
	}
	generation := envelope.Metadata["capability_generation"]
	// Provenance, file hash and pagination remain in stdout. Keep the audit
	// artifact ID, but avoid presenting unrelated execution digests next to
	// the file content hash. Stored metadata is unchanged.
	for _, key := range []string{"workspace_id", "root_fingerprint", "path", "content_sha256", "encoding", "newline", "artifact_stdout_sha256", "capability_generation"} {
		delete(envelope.Metadata, key)
	}
	if envelope.Metadata["truncated"] == strconv.FormatBool(page["truncated"].(bool)) {
		delete(envelope.Metadata, "truncated")
	}
	if text := page["content"].(string); strings.ContainsAny(text, "<>&") {
		// Keep literal backslash sequences and any future numeric fields exact.
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(envelope.Stdout), &fields); err != nil {
			return "", err
		}
		content, err := marshalSupervisorModelJSON(text)
		if err != nil {
			return "", err
		}
		fields["content"] = json.RawMessage(content)
		envelope.Stdout, err = marshalSupervisorModelJSON(fields)
		if err != nil {
			return "", err
		}
	}
	full, err := marshalSupervisorModelJSON(envelope)
	// Oversized pages become history references, so they cannot supply text.
	if err != nil || reads == nil || len(full) > llm.MaxProviderToolResultSize {
		return full, err
	}
	return reads.observe(call, envelope, page, full, generation), nil
}

// A page is a prior, untrusted observation. Keeping it does not validate the
// current file or authorize an edit. The ordinary exact-hash write gate still
// checks current bytes. Never join pages or use a result digest as a file hash.
func supervisorWorkspaceReadPage(call domain.SupervisorToolCall) (map[string]any, string, bool) {
	if call.ToolName != "workspace_read" || call.Status != domain.SupervisorToolCompleted || call.ErrorCode != "" {
		return nil, "", false
	}
	var envelope supervisorToolResultEnvelope
	if json.Unmarshal([]byte(call.ResultJSON), &envelope) != nil || envelope.Version != supervisorToolResultVersion ||
		envelope.Tool != call.ToolName || envelope.Status != "completed" || envelope.Truncated {
		return nil, "", false
	}
	var page map[string]any
	if json.Unmarshal([]byte(envelope.Stdout), &page) != nil || page["protocol_version"] != "agent-code-tools.v1" {
		return nil, "", false
	}
	for _, key := range []string{"workspace_id", "root_fingerprint", "path", "content_sha256", "encoding", "newline"} {
		value, ok := page[key].(string)
		if !ok || strings.TrimSpace(value) == "" {
			return nil, "", false
		}
		if observed, exists := envelope.Metadata[key]; exists && observed != value {
			return nil, "", false
		}
	}
	if hash, ok := page["content_sha256"].(string); !ok || len(hash) != 64 || strings.Trim(hash, "0123456789abcdef") != "" {
		return nil, "", false
	}
	if _, ok := page["content"].(string); !ok {
		return nil, "", false
	}
	if _, ok := page["truncated"].(bool); !ok {
		return nil, "", false
	}
	for _, key := range []string{"start_line", "end_line", "total_lines", "total_bytes", "redaction_count"} {
		n, ok := page[key].(float64)
		if !ok || n < 0 || n != float64(int64(n)) {
			return nil, "", false
		}
	}
	if page["start_line"].(float64) < 1 || page["end_line"].(float64) < page["start_line"].(float64) ||
		page["end_line"].(float64) > page["total_lines"].(float64) {
		return nil, "", false
	}
	// Canonical whole-page identity includes scope, version, range, redaction and
	// the actual model-visible body. Equal path/hash alone is never sufficient.
	encoded, err := json.Marshal(page)
	if err != nil {
		return nil, "", false
	}
	return page, session.ContentSHA256(string(encoded)), true
}

func workspacePageReceiptValue(call domain.SupervisorToolCall, value any) any {
	projected := toolBoundaryReceiptValue(value, "", 0)
	if call.ToolName == "workspace_read" {
		if object, ok := projected.(map[string]any); ok {
			object["content_omitted"] = true
		}
	}
	return projected
}

// Only an exact observation that survived the FINAL boundary budget can replace
// its duplicate in the independent recovery context. Candidate membership and
// a matching edit ID are insufficient.
func retainedBoundaryFileEffects(content string) map[string]string {
	result := map[string]string{}
	for _, line := range strings.Split(content, "\n") {
		var entry struct {
			Original domain.HistoryReadRequest    `json:"original_result"`
			Effect   *domain.SupervisorToolEffect `json:"observation"`
		}
		if json.Unmarshal([]byte(line), &entry) != nil || entry.Effect == nil || entry.Original.SourceID == "" {
			continue
		}
		encoded, _ := json.Marshal(entry.Effect)
		result[workspaceReceiptReferenceKey(entry.Original)] = string(encoded)
	}
	return result
}

func workspaceReceiptReferenceKey(ref domain.HistoryReadRequest) string {
	return fmt.Sprintf("%s\x00%s\x00%s", ref.SourceID, ref.Part, ref.ExpectedSHA256)
}
