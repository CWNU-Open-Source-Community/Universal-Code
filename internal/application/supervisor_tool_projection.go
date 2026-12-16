package application

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspace"
)

// The model already has the edit arguments in its native assistant message.
// Do not echo the full unified diff back after a confirmed write. Keep the
// stored envelope, original hash chain, diagnostics and audit artifact intact.
// Proposals and failures retain all details needed for review or recovery.
func supervisorAppliedEditContext(call domain.SupervisorToolCall) (string, error) {
	if call.Status != domain.SupervisorToolCompleted || call.ErrorCode != "" {
		return call.ResultJSON, nil
	}
	var envelope supervisorToolResultEnvelope
	if json.Unmarshal([]byte(call.ResultJSON), &envelope) != nil || envelope.Version != supervisorToolResultVersion ||
		envelope.Tool != call.ToolName || envelope.Status != "completed" || envelope.Truncated || envelope.Code != "" {
		return call.ResultJSON, nil
	}
	var edit map[string]any
	decoder := json.NewDecoder(strings.NewReader(envelope.Stdout))
	decoder.UseNumber()
	if !json.Valid([]byte(envelope.Stdout)) || decoder.Decode(&edit) != nil ||
		edit["version"] != workspace.AgentCodeToolsProtocolVersion || edit["status"] != "applied" ||
		edit["file_written"] != true || edit["review_required"] != false {
		return call.ResultJSON, nil
	}
	if diff, _ := edit["diff"].(string); diff == "" {
		return call.ResultJSON, nil
	}
	// Drop only the diff. Older clients need the exact apply_arguments for
	// idempotent replay, even when this call already wrote the file.
	delete(edit, "diff")
	edit["diff_omitted"] = true
	// The output digest identifies the audit artifact, not the edited file.
	// Expose the file hashes and the retrievable artifact ID, keeping all
	// execution digests on the durable record for replay and authorization.
	delete(envelope.Metadata, "artifact_stdout_sha256")
	delete(envelope.Metadata, "root_fingerprint")
	delete(envelope.Metadata, "capability_generation")
	projected, err := json.Marshal(edit)
	if err != nil {
		return "", err
	}
	envelope.Stdout = string(projected)
	raw, err := marshalSupervisorToolResultEnvelope(envelope)
	return string(raw), err
}

// The workspace tools return a complete page plus the host's execution
// metadata. Keep one copy of the workspace identity and every match, cursor
// and artifact ID. The generation and stdout digest belong to the audit log,
// not the file versions an edit needs.
func supervisorWorkspaceSearchContext(call domain.SupervisorToolCall) (string, error) {
	if call.Status != domain.SupervisorToolCompleted || call.ErrorCode != "" {
		return call.ResultJSON, nil
	}
	var env supervisorToolResultEnvelope
	outer := json.NewDecoder(strings.NewReader(call.ResultJSON))
	outer.DisallowUnknownFields()
	if outer.Decode(&env) != nil || !json.Valid([]byte(call.ResultJSON)) ||
		env.Version != supervisorToolResultVersion || env.Status != "completed" ||
		env.Tool != call.ToolName || env.Truncated || env.Code != "" || env.Stdout == "" {
		return call.ResultJSON, nil
	}
	var page map[string]any
	inner := json.NewDecoder(strings.NewReader(env.Stdout))
	inner.UseNumber()
	if inner.Decode(&page) != nil || !json.Valid([]byte(env.Stdout)) ||
		page["protocol_version"] != workspace.AgentCodeToolsProtocolVersion ||
		env.Metadata["registry"] != workspace.AgentCodeToolsProtocolVersion {
		return call.ResultJSON, nil
	}
	for _, key := range []string{"workspace_id", "root_fingerprint"} {
		if env.Metadata[key] == "" || page[key] != env.Metadata[key] {
			return call.ResultJSON, nil
		}
	}
	truncated, ok := page["truncated"].(bool)
	if !ok || env.Metadata["truncated"] != strconv.FormatBool(truncated) {
		return call.ResultJSON, nil
	}
	for _, key := range []string{"workspace_id", "root_fingerprint", "truncated", "registry", "capability_generation", "artifact_stdout_sha256"} {
		delete(env.Metadata, key)
	}
	// Decode only the JSON layer. Literal escape sequences inside snippets
	// must survive, as must large integer values and all truncation markers.
	var err error
	env.Stdout, err = marshalSupervisorModelJSON(page)
	if err != nil {
		return "", err
	}
	view, err := marshalSupervisorModelJSON(env)
	if err != nil || len(view) >= len(call.ResultJSON) {
		return call.ResultJSON, err
	}
	return view, nil
}

// Only for model-facing JSON. HTML source in a read result otherwise grows
// once when the page is encoded and again when it is nested in stdout.
// Durable receipts and JSON embedded in HTML keep their own safe encodings.
func marshalSupervisorModelJSON(value any) (string, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buffer.String(), "\n"), nil
}
