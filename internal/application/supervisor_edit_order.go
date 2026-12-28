package application

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"slices"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/contextmgr"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

// DeepSeek compares the order of tool argument keys when matching generated
// output. Preserve the order for each read in a batch as well as the edit.
// The operation ID, CAS, persisted arguments and recovery stay canonical.
type supervisorEditViews map[string]supervisorEditView

type supervisorEditView struct {
	name    string
	digest  [sha256.Size]byte
	ordered json.RawMessage
}

func (v supervisorEditViews) remember(proposed, accepted []llm.ToolCall) {
	if len(proposed) != len(accepted) {
		return
	}
	for i, call := range accepted {
		if proposed[i].Name != call.Name || call.ID == "" || bytes.Equal(proposed[i].Arguments, call.Arguments) {
			continue
		}
		name := toolgateway.ToolName(call.Name)
		switch name {
		case toolgateway.WorkspaceListTool, toolgateway.WorkspaceGlobTool, toolgateway.WorkspaceGrepTool,
			toolgateway.WorkspaceReadTool, toolgateway.WorkspaceChangeTool:
		default:
			continue
		}
		ordered := editObjectInModelOrder(proposed[i].Arguments, call.Arguments, true)
		if len(ordered) > len(call.Arguments) || bytes.Equal(ordered, call.Arguments) ||
			contextmgr.EstimateTokens(string(ordered)) > contextmgr.EstimateTokens(string(call.Arguments)) {
			continue
		}
		// A presentation with an implicit default must decode to precisely
		// the same canonical operation, including every occurrence count.
		normalized, err := toolgateway.NormalizeAgentCodePayload(name, ordered)
		if err != nil || !bytes.Equal(normalized, call.Arguments) {
			continue
		}
		v[call.ID] = supervisorEditView{name: call.Name, digest: sha256.Sum256(call.Arguments), ordered: ordered}
	}
}

// Only field order comes from the proposal. Rebuild every value from the
// admitted payload. The only implicit field is the gateway's exact default
// for a unique replacement. Never omit an explicit count or a multiple match.
func editObjectInModelOrder(proposed, admitted json.RawMessage, root bool) json.RawMessage {
	var fields map[string]json.RawMessage
	if json.Unmarshal(admitted, &fields) != nil || len(fields) == 0 || !json.Valid(proposed) {
		return admitted
	}
	d := json.NewDecoder(bytes.NewReader(proposed))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return admitted
	}
	buf := bytes.NewBuffer(make([]byte, 0, len(admitted)))
	buf.WriteByte('{')
	for d.More() {
		token, err := d.Token()
		name, ok := token.(string)
		val, exists := fields[name]
		var child json.RawMessage
		if err != nil || !ok || !exists || d.Decode(&child) != nil {
			return admitted
		}
		delete(fields, name)
		if buf.Len() > 1 {
			buf.WriteByte(',')
		}
		encoded, _ := json.Marshal(name)
		buf.Write(encoded)
		buf.WriteByte(':')
		if root && name == "replacements" {
			var before, after []json.RawMessage
			if json.Unmarshal(child, &before) != nil || json.Unmarshal(val, &after) != nil || len(before) != len(after) {
				return admitted
			}
			buf.WriteByte('[')
			for i, variant := range after {
				if i > 0 {
					buf.WriteByte(',')
				}
				buf.Write(editObjectInModelOrder(before[i], variant, false))
			}
			buf.WriteByte(']')
		} else {
			buf.Write(val)
		}
	}
	if !root && string(fields["expected_occurrences"]) == "1" {
		delete(fields, "expected_occurrences")
	}
	if len(fields) != 0 {
		return admitted
	}
	buf.WriteByte('}')
	return buf.Bytes()
}

// Substitute only on the wire, after admission, budget fitting and replay
// capture. A changed tool, result pairing or argument digest invalidates it.
func (v supervisorEditViews) project(req llm.ChatRequest, layout modelContextLayout) llm.ChatRequest {
	if len(v) == 0 {
		return req
	}
	start := len(req.Messages) - len(layout.currentTurnMessages(req.Messages))
	changed := false
	for i := start; i+1 < len(req.Messages); i++ {
		a, b := req.Messages[i], req.Messages[i+1]
		if a.Role != "assistant" || b.Role != "user" || len(a.ToolCalls) == 0 || len(a.ToolCalls) != len(b.ToolResults) {
			continue
		}
		var next []llm.ToolCall
		for j, c := range a.ToolCalls {
			entry, ok := v[c.ID]
			if !ok || c.Name != entry.name || b.ToolResults[j].ToolCallID != c.ID || sha256.Sum256(c.Arguments) != entry.digest {
				continue
			}
			if next == nil {
				next = slices.Clone(a.ToolCalls)
			}
			next[j].Arguments = slices.Clone(entry.ordered)
		}
		if next != nil {
			if a.Replay != nil {
				a.ToolCalls = next
				if _, _, ok := a.Replay.PublicCodingPair(a, b); !ok {
					continue
				}
			}
			if !changed {
				req.Messages = slices.Clone(req.Messages)
				changed = true
			}
			req.Messages[i].ToolCalls = next
		}
	}
	return req
}
