package application

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

// Lives for exactly one native suffix. Rebuilding after context folding
// starts with a fresh base. Durable results and UI details stay self-contained.
type liveToolViews struct {
	base                          *liveLayoutBase
	browserAuthority, browserBoot string
}

type liveLayoutBase struct {
	session, url, snapshot             string
	coverage, coverageID, text, textID string
	epoch                              json.Number
	defaults                           map[string]any
	nodes                              []any
}

func (v *liveToolViews) observation(call domain.SupervisorToolCall, content string) string {
	tool := toolgateway.ToolName(call.ToolName)
	if call.Status != domain.SupervisorToolCompleted || call.ErrorCode != "" ||
		(!toolgateway.IsBrowserActionTool(tool) && tool != toolgateway.RunCodeTool) {
		return content
	}
	var env supervisorToolResultEnvelope
	if json.Unmarshal([]byte(content), &env) != nil || env.Version != supervisorToolResultVersion || env.Tool != call.ToolName ||
		env.Status != "completed" || env.Truncated || env.Code != "" || env.Stdout == "" {
		return content
	}
	var next *liveLayoutBase
	switch tool {
	case toolgateway.BrowserSnapshotTool:
		if trust, present := env.Metadata["untrusted_output"]; present && trust != "true" {
			return content
		}
		boot := env.Metadata["manager_boot_id"]
		if v.browserAuthority != call.AuthorityJSON || v.browserBoot != boot {
			v.base = nil
			v.browserAuthority, v.browserBoot = call.AuthorityJSON, boot
		}
		projected, base, ok := compactBrowserLayout(env.Stdout, v.base)
		next = base
		if !ok {
			return content
		}
		env.Stdout = projected
		if next != nil {
			if session, present := env.Metadata["agent_browser_session_id"]; present && session != next.session {
				return content
			}
			compactBrowserMetadata(env.Metadata, next.session)
		}
	case toolgateway.BrowserClickTool, toolgateway.BrowserKeyTool, toolgateway.BrowserScrollTool,
		toolgateway.BrowserMoveTool, toolgateway.BrowserNavigateTool:
		var result struct {
			Session string `json:"session_id"`
		}
		if json.Unmarshal([]byte(env.Stdout), &result) != nil || !compactBrowserMetadata(env.Metadata, result.Session) {
			return content
		}
	case toolgateway.RunCodeTool:
		if env.Metadata == nil || env.Metadata["program_reads"] == "" {
			return content
		}
		// These opaque execution fingerprints are retained with the job, but
		// cannot be used as file versions or input to another SDK call.
		delete(env.Metadata, "root_fingerprint")
		delete(env.Metadata, "capability_generation")
		env.Metadata["execution"] = "read-only; no files written or variables retained"
		// This is JSON inside a text field. Avoid serializing HTML entities
		// twice without changing literal escape sequences in returned code.
		if strings.Contains(env.Stdout, `\u00`) && json.Valid([]byte(env.Stdout)) {
			dec := json.NewDecoder(strings.NewReader(env.Stdout))
			dec.UseNumber()
			var value any
			if dec.Decode(&value) == nil {
				if compact, err := marshalSupervisorModelJSON(value); err == nil && len(compact) < len(env.Stdout) {
					env.Stdout = compact
				}
			}
		}
	default:
		return content
	}
	raw, err := marshalSupervisorModelJSON(env)
	if err != nil {
		return content
	}
	if len(raw) >= len(content) {
		// Even an already compact text-only result visibly supplies its
		// complete text. Never infer a projected layout from a raw result.
		if next != nil && len(next.nodes) == 0 {
			v.base = next
		}
		return content
	}
	if tool == toolgateway.BrowserSnapshotTool {
		v.base = next
	}
	return raw
}

// Session identity is already in the result. The boot nonce is a host-only
// authorization binding, never a model input. Keep the trust label, session,
// navigation identity, refs, and all other evidence in the model's view.
func compactBrowserMetadata(metadata map[string]string, session string) bool {
	if session == "" || metadata["untrusted_output"] != "true" || metadata["agent_browser_session_id"] != session {
		return false
	}
	delete(metadata, "agent_browser_session_id")
	delete(metadata, "manager_boot_id")
	return true
}

// Layout repeats the same visibility, overflow and font wrapping defaults on
// every element. Keep exceptions next to their node and scope the defaults to
// this observation. Node order, page text, refs and measured boxes survive.
func compactBrowserLayout(raw string, base *liveLayoutBase) (string, *liveLayoutBase, bool) {
	var snapshot map[string]any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if !json.Valid([]byte(raw)) || decoder.Decode(&snapshot) != nil || snapshot["untrusted_evidence"] != true {
		return "", nil, false
	}
	layout, _ := snapshot["layout"].(map[string]any)
	values, _ := layout["nodes"].([]any)
	if snapshot["layout"] != nil && layout == nil || layout["nodes"] != nil && values == nil ||
		layout["node_defaults"] != nil || layout["box_format"] != nil || snapshot["text_from"] != nil || layout["coverage_from"] != nil {
		return "", nil, false
	}
	session, _ := snapshot["session_id"].(string)
	url, _ := snapshot["canonical_url"].(string)
	id, _ := snapshot["snapshot_id"].(string)
	epoch, _ := snapshot["document_epoch"].(json.Number)
	number, err := strconv.ParseUint(epoch.String(), 10, 64)
	complete := session != "" && url != "" && id != "" && err == nil && number > 0 &&
		snapshot["truncated"] == false && layout["nodes_from"] == nil
	samePage := complete && base != nil && session == base.session && url == base.url && epoch == base.epoch && id != base.snapshot
	// Text and geometry can change independently. Refer directly to the
	// snapshot that supplied the full text, even across layout changes.
	text, _ := snapshot["text"].(string)
	textID := id
	if samePage && base.textID != "" && id != base.textID && text == base.text && len(text) > len(base.textID)+32 {
		textID = base.textID
		delete(snapshot, "text")
		snapshot["text_from"] = textID
	}
	next := &liveLayoutBase{session: session, url: url, snapshot: id, epoch: epoch, text: text, textID: textID}
	if len(values) == 0 {
		if !complete {
			return "", nil, false
		}
		full, err := marshalSupervisorModelJSON(snapshot)
		return full, next, err == nil
	}
	nodes := make([]map[string]any, len(values))
	for i, v := range values {
		node, ok := v.(map[string]any)
		if !ok {
			return "", nil, false
		}
		nodes[i] = node
		// Preserve overflow exactly. Older or incomplete records without both
		// measurements must not be given an inferred width.
		client, clientOK := node["client_width"].(json.Number)
		scroll, scrollOK := node["scroll_width"].(json.Number)
		if !clientOK || !scrollOK {
			return "", nil, false
		}
		if client == scroll {
			delete(node, "scroll_width")
		}
		for _, field := range []string{"rect", "visible_rect"} {
			box, ok := node[field].(map[string]any)
			if !ok || len(box) != 4 {
				return "", nil, false
			}
			dims := [4]json.Number{}
			for j, k := range []string{"x", "y", "width", "height"} {
				dims[j], ok = box[k].(json.Number)
				if !ok {
					return "", nil, false
				}
			}
			node[field] = dims
		}
		if node["rect"] == node["visible_rect"] {
			delete(node, "visible_rect")
		}
	}
	layout["box_format"] = "[x,y,width,height] in CSS px. Omitted visible_rect equals rect. Omitted node scroll_width equals client_width."
	defaults := map[string]any{}
	for _, key := range []string{"name_source", "visibility_uncertain", "white_space", "overflow_x", "text_overflow", "tab_index"} {
		// A single clipped, focused or keyboard-accessible control often has
		// different styles from all of its siblings. Keep each exception.
		counts := map[any]int{}
		var value any
	fields:
		for _, node := range nodes {
			v := node[key]
			switch v.(type) {
			case string, bool, json.Number:
				counts[v]++
				if counts[v] > len(nodes)/2 && counts[v] >= 3 {
					value = v
				}
			default:
				// A missing or unsupported value must never inherit a default.
				value = nil
				break fields
			}
		}
		// Do not infer visibility or keyboard state over a mixed set.
		if value != nil && (len(counts) == 1 || key != "visibility_uncertain" && key != "tab_index") {
			defaults[key] = value
			for _, node := range nodes {
				if node[key] == value {
					delete(node, key)
				}
			}
		}
	}
	if len(defaults) > 0 {
		layout["node_defaults"] = defaults
	}
	// Elements, names, newly issued action refs, focus, viewport and motion
	// always travel with the latest observation. Only byte-for-byte equal
	// page text and identical geometry can refer to a full snapshot here.
	coverage, _ := layout["coverage"].(string)
	// Coverage explains how measurements are collected. Only this exact
	// legend can outlive a navigation within one session and request.
	// Refer directly to its full text, never to an intermediate reference.
	coverageID := id
	if complete && base != nil && session == base.session && base.coverageID != "" &&
		id != base.snapshot && id != base.coverageID && coverage == base.coverage && len(coverage) > len(base.coverageID)+32 {
		coverageID = base.coverageID
		delete(layout, "coverage")
		layout["coverage_from"] = coverageID
	}
	full, err := marshalSupervisorModelJSON(snapshot)
	if err != nil || !complete {
		return full, nil, err == nil
	}
	if samePage && reflect.DeepEqual(defaults, base.defaults) {
		delta := make([]any, len(values))
		copy(delta, values)
		same := 0
		for i, node := range nodes {
			if i < len(base.nodes) && node["ref"] == nil && reflect.DeepEqual(node, base.nodes[i]) {
				delta[i] = i
				same++
			}
		}
		if same > 0 {
			layout["nodes"] = delta
			delete(layout, "box_format")
			delete(layout, "node_defaults")
			layout["nodes_from"] = map[string]string{"snapshot_id": base.snapshot, "format": "Same box_format and node_defaults. Integer = unchanged zero-based node. Act only on current elements."}
			if compact, err := marshalSupervisorModelJSON(snapshot); err == nil && len(compact) < len(full) {
				geometry := *base
				geometry.text, geometry.textID = text, textID
				return compact, &geometry, true
			}
		}
	}
	next.defaults, next.coverage, next.coverageID, next.nodes = defaults, coverage, coverageID, values
	return full, next, true
}
