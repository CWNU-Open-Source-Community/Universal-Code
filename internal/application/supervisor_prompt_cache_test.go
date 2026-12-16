package application

import (
	"reflect"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/contextmgr"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/skills"
)

func TestSupervisorWorkUpdatesKeepPriorConversationPrefix(t *testing.T) {
	history := []session.Message{
		session.NewMessage("session", "user", "Check the parser."),
		session.NewMessage("session", "assistant", strings.Repeat("Checked a fixture. ", 80)),
	}
	const pin = "Keep the public interface."
	build := func(status string) ([]llm.Message, modelContextLayout) {
		selection := contextmgr.Selection{Sections: []contextmgr.Section{
			{Kind: "work_board", Content: "Board: " + status},
			{Kind: "thread_context_pin", Required: true, Content: pin},
			{Kind: "note", Content: "Observation: " + status},
		}}
		return supervisorMessagesWithLayout(history, "Continue.", selection, skills.ContextAssembly{},
			skills.ExternalContextAssembly{}, domain.RunModeSnapshot{}, true)
	}
	before, _ := build("checking")
	after, layout := build("verified")
	end := layout.HistoryStart + layout.HistoryCount
	if layout.HistoryCount != len(history) || end+3 != len(after) ||
		after[layout.HistoryStart-1].Content != pin ||
		!reflect.DeepEqual(before[:end], after[:end]) {
		t.Fatal("updating a board or note rewrote the pin or the shared chat history")
	}
	replay := captureSupervisorCodingReplay("binding", "Continue.", layout.currentTurnMessages(after), 0)
	if replay == nil || len(replay.Messages) != 0 {
		t.Fatal("work metadata either blocked the next coding replay or became its input")
	}
	if captureSupervisorCodingReplay("binding", "Board: verified", layout.currentTurnMessages(after), 0) != nil {
		t.Fatal("a mutable work item became the operator binding")
	}
	wantCurrent := []llm.Message{
		{Role: "user", Content: "Board: verified"}, {Role: "user", Content: "Observation: verified"},
		{Role: "user", Content: "Continue."},
	}
	if !reflect.DeepEqual(after[end:], wantCurrent) {
		t.Fatal("updated work or the latest operator instruction was not delivered in order")
	}
	request := llm.ChatRequest{Messages: after}
	withoutHistory := estimateModelRequestTokens(request)
	for _, message := range after[layout.HistoryStart:end] {
		withoutHistory -= estimateModelMessageTokens(message)
	}
	bounded, plan, err := constrainRequestToModelWindow(request, llm.DefaultContextWindow(), layout, withoutHistory)
	if err != nil || plan.HistoryOmitted != len(history) ||
		!reflect.DeepEqual(bounded.Messages[layout.HistoryStart:], wantCurrent) {
		t.Fatalf("history trimming lost current work or operator input: omitted=%d err=%v", plan.HistoryOmitted, err)
	}
}

func TestSupervisorToolExposureKeepsSharedPolicyBeforeWorkspace(t *testing.T) {
	base := llm.ChatRequest{Messages: []llm.Message{
		{Role: "system", Content: "shared root policy"},
		{Role: "system", Content: "shared delivery instructions"},
		{Role: "system", Content: "historical control message"},
		{Role: "user", Content: "Inspect the files."},
	}}
	const historyStart = 2
	first := supervisorToolExposureRequest(base, supervisorToolExposureContext{WorkspaceRoot: "/sample/alpha"}, historyStart)
	second := supervisorToolExposureRequest(base, supervisorToolExposureContext{WorkspaceRoot: "/sample/bravo"}, historyStart)
	for _, request := range []llm.ChatRequest{first, second} {
		if len(request.Messages) != len(base.Messages)+1 ||
			!reflect.DeepEqual(request.Messages[:historyStart], base.Messages[:historyStart]) ||
			!reflect.DeepEqual(request.Messages[historyStart+1:], base.Messages[historyStart:]) {
			t.Fatal("workspace exposure displaced the shared policy or split the history")
		}
	}
	if !strings.Contains(first.Messages[historyStart].Content, "/sample/alpha") ||
		!strings.Contains(second.Messages[historyStart].Content, "/sample/bravo") {
		t.Fatal("the model did not receive the current workspace")
	}
}

func TestSupervisorMessagesKeepWorkspaceDataBehindCommonPolicy(t *testing.T) {
	base := llm.ChatRequest{Metadata: map[string]string{"harness_transport": llm.HarnessTransportAnthropicMessages}, Messages: []llm.Message{
		{Role: "system", Content: "Shared policy"},
		{Role: "assistant", Content: "Prior answer"},
		{Role: "user", Content: "Inspect the files"},
	}}
	first := supervisorToolExposureRequest(base, supervisorToolExposureContext{WorkspaceRoot: "/test/a"}, 1)
	second := supervisorToolExposureRequest(base, supervisorToolExposureContext{WorkspaceRoot: "/test/b"}, 1)
	if len(first.Messages) != len(base.Messages)+2 || !reflect.DeepEqual(first.Messages[:2], second.Messages[:2]) ||
		first.Messages[1].Role != "system" || first.Messages[2].Role != "user" || !strings.Contains(first.Messages[2].Content, "/test/a") ||
		!strings.Contains(second.Messages[2].Content, "/test/b") || !reflect.DeepEqual(first.Messages[3:], base.Messages[1:]) {
		t.Fatal("inventory broke common policy, current data or history order")
	}
}
