package application

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

func TestSupervisorBrowserHistoricalChecksSurviveScheduling(t *testing.T) {
	const raw = `{"snapshot_id":"S4","untrusted_evidence":true,"elements":[{"ref":"stale-action","name":"play"}],"layout":{"viewport":{"width":390,"height":844},"client_width":390,"scroll_width":401,"animations":{"running":0,"paused":3,"finished":0,"truncated":true,"css_named_without_keyframes":true,"svg_transform_overlaps":3,"private":"not-a-counter"},"images":{"pending":1,"broken":2,"limited":true},"svg_parse":{"parsed":37,"unparsed":[{},{},{},{}],"truncated":true},"truncated":true,"nodes":[{"id":"unavailable-layout"}]}}`
	call := domain.SupervisorToolCall{ToolName: "browser_snapshot", Status: domain.SupervisorToolCompleted}
	var original map[string]any
	if err := json.Unmarshal([]byte(raw), &original); err != nil {
		t.Fatal(err)
	}
	projected := supervisorHistoricalToolResult(call, original)
	for _, view := range []any{toolBoundaryReceiptValue(projected, "", 0), compactToolBoundaryValue(projected, "", 0)} {
		data, err := json.Marshal(view)
		if err != nil {
			t.Fatal(err)
		}
		for _, need := range []string{`"historical_measurements"`, `"layout_omitted":true`, `"width":390`, `"scroll_width":401`, `"running":0`, `"paused":3`, `"truncated":true`, `"css_named_without_keyframes":true`, `"svg_transform_overlaps":3`, `"broken":2`, `"limited":true`, `"svg_attributes_parsed":37`, `"svg_parse_hints":4`, `"svg_parse_truncated":true`} {
			if !strings.Contains(string(data), need) {
				t.Fatalf("lost %s in %s", need, data)
			}
		}
		for _, bad := range []string{"stale-action", "unavailable-layout", "not-a-counter"} {
			if strings.Contains(string(data), bad) {
				t.Fatalf("stale %s", bad)
			}
		}
	}
	if original["elements"].([]any)[0].(map[string]any)["ref"] != "stale-action" {
		t.Fatal("changed durable snapshot")
	}
	none := supervisorHistoricalToolResult(call, map[string]any{"layout": map[string]any{"nodes": []any{}}}).(map[string]any)
	if none["historical_measurements"] != nil {
		t.Fatal("invented zero measurements")
	}
}

func TestSupervisorBrowserHistoricalChecksDistinguishMissingCoverageFromZero(t *testing.T) {
	parse := map[string]any{"unparsed": []any{}, "truncated": true}
	animations := map[string]any{"running": float64(6)}
	layout := map[string]any{"svg_parse": parse, "animations": animations}
	if got := historicalBrowserMeasurements(layout)["animations"].(map[string]any); got["svg_transform_overlaps"] != nil {
		t.Fatal("invented transform overlap count for older snapshot")
	}
	if v := historicalBrowserMeasurements(layout); v["svg_attributes_parsed"] != nil || v["svg_parse_hints"] != 0 || v["svg_parse_truncated"] != true {
		t.Fatal("misrepresented older SVG evidence")
	}
	parse["parsed"] = float64(0)
	if v := historicalBrowserMeasurements(layout); v["svg_attributes_parsed"] != float64(0) {
		t.Fatal("lost a zero parsed count")
	}
}
