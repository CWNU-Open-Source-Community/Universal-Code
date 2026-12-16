package application

import "github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"

// A historical receipt is not a current snapshot. Keep the exact durable
// readback in the enclosing receipt without treating old pixels as text.
func supervisorHistoricalToolResult(call domain.SupervisorToolCall, result any) any {
	object, ok := result.(map[string]any)
	if !ok {
		return result
	}
	if call.ToolName == "mcp_tool_call" {
		projectMCPContent(object, nil, false, call.CallID)
		return object
	}
	if call.ToolName != "browser_snapshot" {
		return result
	}
	// Generic compaction would retain only three layout nodes while leaving
	// truncated=false, so omit the historical layout as a unit.
	out := make(map[string]any, len(object))
	for key, value := range object {
		if key != "layout" {
			out[key] = value
		}
	}
	if layout, present := object["layout"]; present {
		out["layout_omitted"] = true
		// Do not lose the evidence of playback, pause and narrow-width checks
		// at the next scheduling boundary. Never carry partial arrays or
		// interaction targets forward as a new layout observation.
		if measures := historicalBrowserMeasurements(layout); len(measures) > 0 {
			out["historical_measurements"] = measures
		}
	}
	if elements, ok := object["elements"].([]any); ok {
		// Only the current snapshot authorizes a ref. Historical labels remain
		// useful to interpret an earlier action but its target is obsolete.
		labels := make([]any, 0, len(elements))
		for _, element := range elements {
			if e, ok := element.(map[string]any); ok {
				label := make(map[string]any, len(e))
				for k, v := range e {
					if k != "ref" {
						label[k] = v
					}
				}
				labels = append(labels, label)
			}
		}
		out["elements"] = labels
	}
	out["browser_references_historical"] = true
	return out
}

func historicalBrowserMeasurements(value any) map[string]any {
	scalars := func(v any, keys ...string) map[string]any {
		src, _ := v.(map[string]any)
		dst := map[string]any{}
		for _, k := range keys {
			switch n := src[k].(type) {
			case float64, bool:
				dst[k] = n
			}
		}
		return dst
	}
	layout, _ := value.(map[string]any)
	m := scalars(layout, "client_width", "scroll_width", "client_height", "scroll_height", "truncated")
	if v := scalars(layout["viewport"], "width", "height"); len(v) > 0 {
		m["viewport"] = v
	}
	if a := scalars(layout["animations"], "running", "paused", "finished", "pending", "zero_rate", "truncated", "css_named_without_keyframes", "svg_transform_overlaps"); len(a) > 0 {
		m["animations"] = a
	}
	if i := scalars(layout["images"], "scanned", "broken", "pending", "limited"); len(i) > 0 {
		m["images"] = i
	}
	if parse, ok := layout["svg_parse"].(map[string]any); ok {
		if parsed, ok := parse["parsed"].(float64); ok {
			m["svg_attributes_parsed"] = parsed
		}
		if hints, ok := parse["unparsed"].([]any); ok {
			m["svg_parse_hints"] = len(hints)
		}
		if limited, ok := parse["truncated"].(bool); ok {
			m["svg_parse_truncated"] = limited
		}
	}
	return m
}
