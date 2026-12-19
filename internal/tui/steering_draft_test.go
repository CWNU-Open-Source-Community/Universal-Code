package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

func TestBusyInputRetainsUndeliveredOperatorDraft(t *testing.T) {
	for _, s := range []string{"/notes summary", "please run the local tests first"} {
		t.Run(s, func(t *testing.T) {
			x := textinput.New()
			x.Focus()
			m := &Model{input: x, focus: focusInput, busy: true, width: 100, height: 32}
			m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
			if m.input.Value() != s {
				t.Fatalf("setup %q", m.input.Value())
			}
			_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			if cmd != nil || !(strings.Contains(m.status, "unavailable")) {
				t.Fatalf("unexpected submit/status %q", m.status)
			}
			if m.input.Value() != s {
				t.Fatalf("rejected without dispatch but draft became %q, want %q", m.input.Value(), s)
			}
		})
	}
}

type guidanceRecorder struct {
	RunStateStore
	requests []domain.EnqueueOperatorSteeringRequest
	err      error
}

func (r *guidanceRecorder) EnqueueOperatorSteering(_ context.Context, req domain.EnqueueOperatorSteeringRequest) (domain.OperatorSteeringEnqueueResult, error) {
	r.requests = append(r.requests, req)
	return domain.OperatorSteeringEnqueueResult{}, r.err
}

func TestSteeringAcknowledgementOwnsOnlyItsUneditedDraft(t *testing.T) {
	for _, tc := range []struct {
		name              string
		fails, edit, undo bool
	}{
		{"accepted", false, false, false}, {"rejected", true, false, false},
		{"new edit", false, true, false}, {"edit then undo", false, true, true}, {"rejected changed draft", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := textinput.New()
			input.Focus()
			rec := &guidanceRecorder{}
			if tc.fails {
				rec.err = errors.New("queue is no longer available")
			}
			m := &Model{input: input, focus: focusInput, busy: true, width: 100, height: 32, runStateStore: rec}
			m.runContext.Found = true
			typeText := func(s string) { m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}) }
			typeText("先测试")
			enter := tea.KeyMsg{Type: tea.KeyEnter}
			_, cmd := m.Update(enter)
			if cmd == nil || m.input.Value() != "先测试" {
				t.Fatalf("lost pending draft %q", m.input.Value())
			}
			if _, again := m.Update(enter); again != nil {
				t.Fatal("duplicate guiding operation")
			}
			if tc.edit {
				typeText("!")
				if tc.undo {
					m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
				}
			}
			// A task may stop while its asynchronous queue response is outstanding.
			m.busy = false
			if _, again := m.Update(enter); again != nil {
				t.Fatal("pending draft sent a second time as a new command")
			}
			if _, again := m.Update(steeringQueuedMsg{key: "stale-key"}); again != nil || m.pendingSteeringKey == "" {
				t.Fatal("unrelated response settled a newer draft")
			}
			m.Update(cmd())
			want := ""
			if tc.fails || tc.edit {
				want = "先测试"
				if tc.edit && !tc.undo {
					want += "!"
				}
			}
			if m.input.Value() != want || m.pendingSteeringKey != "" || len(rec.requests) != 1 || rec.requests[0].Content != "先测试" {
				t.Fatalf("wanted %q, got %q requests %+v", want, m.input.Value(), rec.requests)
			}
		})
	}
}
