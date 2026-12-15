package application

import (
	"encoding/json"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

// The native result limit is smaller than the durable receipt limit. Measure
// the final JSON, including escaping, and never clip a JSON value or repeat
// an operation just to obtain a shorter result.
func supervisorOversizedToolResult(call domain.SupervisorToolCall, content string) (string, error) {
	ref := domain.SupervisorToolResultReference(call)
	switch toolgateway.ToolName(call.ToolName) {
	case toolgateway.WorkspaceChangeTool, toolgateway.WorkspaceDeleteTool:
		// Preserve the exact proposal, hashes and apply_arguments, including
		// the distinction between a proposed, written and replayed edit.
		var envelope supervisorToolResultEnvelope
		var edit map[string]json.RawMessage
		if json.Unmarshal([]byte(content), &envelope) == nil && envelope.Version == supervisorToolResultVersion &&
			envelope.Tool == call.ToolName && envelope.Status == string(call.Status) &&
			json.Unmarshal([]byte(envelope.Stdout), &edit) == nil && edit["diff"] != nil {
			delete(edit, "diff")
			edit["diff_omitted"] = json.RawMessage("true")
			rawRef, err := json.Marshal(ref)
			if err != nil {
				return "", err
			}
			edit["original_result"] = rawRef
			stdout, err := json.Marshal(edit)
			if err != nil {
				return "", err
			}
			envelope.Stdout = string(stdout)
			if compact, err := marshalSupervisorToolResultEnvelope(envelope); err == nil && len(compact) <= llm.MaxProviderToolResultSize {
				return string(compact), nil
			}
		}
	}

	// A partial page, schema or command output can be misleading. Return a
	// verifiable reference to the original evidence without inventing a cursor,
	// tool outcome or authorization. The reader checks thread ownership.
	receipt := supervisorSegmentReceiptCall{
		CallID: call.CallID, Tool: call.ToolName, Status: string(call.Status), ErrorCode: call.ErrorCode,
		OriginalResult: ref, ResultSHA256: ref.ExpectedSHA256, DetailsOmitted: true,
		ContentOmitted: call.ToolName == string(toolgateway.WorkspaceReadTool),
		Observation:    domain.ObservedSupervisorToolEffect(call),
	}
	raw, err := json.Marshal(struct {
		supervisorSegmentReceiptCall
		Notice string `json:"notice"`
	}{receipt, "Result too large. Use history_read with original_result for the recorded evidence. Do not repeat the operation."})
	return string(raw), err
}
