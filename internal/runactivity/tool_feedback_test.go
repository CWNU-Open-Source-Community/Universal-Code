package runactivity

import (
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
)

func TestModelToolFeedbackDoesNotReportAnExecutedToolOrExposeDiagnostics(t *testing.T) {
	source := event(1, events.ModelCompletedEvent, `{"model_attempt":2,"tool_feedback":"hidden diagnostic","usage":{"total_tokens":217}}`, time.Now())
	child := source
	child.Source, child.Type = "specialist_model_gateway", events.ModelFailedEvent
	for _, e := range []events.Event{source, child} {
		projection, err := Build("run-1", []events.Event{e}, false)
		if err != nil || len(projection.Items) != 1 {
			t.Fatalf("projection: %+v %v", projection, err)
		}
		item := projection.Items[0]
		if item.Kind != KindModelCall || item.Source != SourceHarness || item.Status != "completed" ||
			item.Title != "工具请求未执行" || strings.Contains(item.Detail, "hidden diagnostic") ||
			!strings.Contains(item.Detail, "217 tokens") || item.ModelAttempt != 2 {
			t.Fatalf("unexpected tool feedback projection: %+v", item)
		}
	}
}
