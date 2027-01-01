package tui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

func TestRunPollKeepsScrolledMessages(t *testing.T) {
	label := regexp.MustCompile(`row-[0-9]+`)
	for _, tc := range []struct {
		width, height int
		focus         focusArea
		hide          bool
	}{
		{80, 24, focusInput, false},
		{132, 40, focusInput, false},
		{80, 24, focusTools, false},
		{80, 16, focusInput, true},
	} {
		t.Run(fmt.Sprintf("%dx%d/%s", tc.width, tc.height, tc.focus), func(t *testing.T) {
			m := &Model{
				input: textinput.New(), focus: tc.focus, session: session.Session{ID: "chat"},
				runStateStore: struct{ RunStateStore }{},
				runContext: runContext{Found: true,
					Run: domain.Run{ID: "run", MissionID: "mission", SessionID: "chat", Status: domain.RunRunning}},
			}
			m.Update(tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			for i := range 64 {
				m.messages = append(m.messages, session.Message{
					ID: int64(i + 1), SessionID: "chat", Role: "user", Content: fmt.Sprintf("row-%d", i),
				})
			}
			rows := func() []string { return label.FindAllString(ansi.Strip(m.View()), -1) }
			m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
			want := rows()
			if len(want) == 0 || m.messageScroll == 0 {
				t.Fatal("expected visible history")
			}
			if tc.hide {
				m.Update(tea.KeyMsg{Type: tea.KeyTab})
			}
			poll := func(messages []session.Message) {
				ctx := m.runContext
				tick := runEventPollTickMsg{runID: ctx.Run.ID, missionID: ctx.Run.MissionID, afterSequence: ctx.EventSequence}
				ctx.EventSequence++
				result := actionResult{session: m.session, runContext: ctx, messages: messages}
				m.Update(runEventPollResultMsg{tick: tick, result: result, changed: true})
				if m.runContext.EventSequence != ctx.EventSequence {
					t.Fatal("poll ignored")
				}
			}
			// A prefix was compacted while two replies were appended. Row
			// counts depend on the current panel width, not the message count.
			incoming := append(slices.Clone(m.messages[6:]),
				session.Message{ID: 70, SessionID: "chat", Role: "assistant", Content: strings.Repeat("更新", 160)},
				session.Message{ID: 72, SessionID: "chat", Role: "assistant", Content: "new tail"})
			poll(incoming)
			poll(incoming) // A later event with the same history must not shift the pane twice.
			if tc.hide {
				m.Update(tea.KeyMsg{Type: tea.KeyTab})
			}
			if got := rows(); !slices.Equal(got, want) {
				t.Fatalf("reading position moved from %v to %v", want, got)
			}
			if !tc.hide && !strings.Contains(m.statusLine(), fmt.Sprintf("message scroll: %d", m.messageScroll)) {
				t.Fatalf("stale scroll status: %s", m.statusLine())
			}
			m.ScrollMessages(-1000)
			poll(append(incoming, session.Message{ID: 73, SessionID: "chat", Role: "assistant", Content: "latest"}))
			if !strings.Contains(m.View(), "latest") {
				t.Fatal("stopped following the tail")
			}
		})
	}
}

func TestMessageScrollDoesNotCrossSessions(t *testing.T) {
	m := Model{session: session.Session{ID: "old"}, messageScroll: 8, messages: []session.Message{{ID: 1, SessionID: "old"}}}
	m.applyActionResult(actionResult{session: session.Session{ID: "new"}, messages: []session.Message{{ID: 1, SessionID: "new"}}})
	if m.messageScroll != 0 {
		t.Fatalf("new session inherited scroll %d", m.messageScroll)
	}
}
