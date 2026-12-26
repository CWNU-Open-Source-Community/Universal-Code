package threadtranscript

import (
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runactivity"
)

func TestCopiedBranchReplyDoesNotConsumeCurrentRunModel(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	copied := eventSource("branch-run", 1, 3, events.ModelPublicCommentaryEvent, `{"text":"copied answer","source_event_id":"original-reply"}`, now)
	copied.Event.Source = "thread_branch"
	copied.PageModelStart = &runactivity.ModelCallIdentity{AttemptID: "current-attempt", ModelAttempt: 3, Model: "test / current"}
	needs, err := ConsumesModelStart(copied)
	if err != nil || needs {
		t.Fatalf("copied reply consumed current model: %t %v", needs, err)
	}
	items, err := Build("branch-thread", []Source{copied})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].SourceRef != "branch-assistant:original-reply" || items[0].Model != "" || items[0].AttemptID != "" || items[0].ModelAttempt != 0 {
		t.Fatalf("copied reply lost source or inherited current model: %+v", items)
	}
}
