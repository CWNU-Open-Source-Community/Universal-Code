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

func TestMessageScrollStatusPreservesDetail(t *testing.T) {
	const prefix = "message scroll: "
	const failure = "; view refresh failed: 示例; retry later; view refresh failed: 例二"
	maxInt := int(^uint(0) >> 1)
	maximum := fmt.Sprint(maxInt)
	for _, tc := range []struct {
		name   string
		status string
		scroll int
		want   string
	}{
		{"plain", prefix + "4", 12, prefix + "12"},
		{"refresh failure", prefix + "17" + failure, 2, prefix + "2" + failure},
		{"same count with failure", prefix + "2" + failure, 2, prefix + "2" + failure},
		{"zero to maximum", prefix + "0" + failure, maxInt, prefix + maximum + failure},
		{"maximum to zero", prefix + maximum + ";;原样;  ", 0, prefix + "0;;原样;  "},
		{"empty suffix", prefix + "9;", 3, prefix + "3;"},
		{"unrelated", "loading; " + prefix + "4", 12, "loading; " + prefix + "4"},
		{"unknown label", prefix + "pending" + failure, 7, prefix + "pending" + failure},
		{"no count", prefix + failure, 7, prefix + failure},
		{"signed", prefix + "+1", 7, prefix + "+1"},
		{"negative", prefix + "-1", 7, prefix + "-1"},
		{"padded", prefix + "01", 7, prefix + "01"},
		{"partial count", prefix + "4 rows" + failure, 7, prefix + "4 rows" + failure},
		{"overflow", prefix + maximum + "0" + failure, 7, prefix + maximum + "0" + failure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := Model{width: 512, focus: focusInput, status: tc.status, messageScroll: tc.scroll}
			if got, want := m.statusLine(), tc.want+" | focus="+string(focusInput); got != want {
				t.Errorf("statusLine() = %q, want %q", got, want)
			}
			if m.status != tc.status {
				t.Errorf("rendering changed stored status from %q to %q", tc.status, m.status)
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

func TestMessageScrollReplacementUsesSharedIDs(t *testing.T) {
	messages := func(ids []int64) []session.Message {
		var list []session.Message
		for _, id := range ids {
			list = append(list, session.Message{ID: id, Role: "user", Content: fmt.Sprintf("row-%d", id)})
		}
		return list
	}
	for _, tc := range []struct {
		name       string
		ids        []int64
		wantScroll int
		wantLast   string
	}{
		{"empty", nil, 0, "no messages"},
		{"all newer", []int64{30, 32, 34, 36, 38, 40}, 0, "user: row-40"},
		{"all older", []int64{1, 2, 3, 4, 5, 6}, 0, "user: row-6"},
		{"interleaved below old tail", []int64{10, 12, 14, 16, 18, 20}, 0, "user: row-20"},
		{"interleaved across old tail", []int64{12, 14, 16, 18, 20, 22}, 0, "user: row-22"},
		{"one shared with new suffix", []int64{10, 12, 13, 22, 24, 26}, 2, "user: row-22"},
		{"one shared without new suffix", []int64{5, 7, 11, 14, 16, 18}, 2, "user: row-14"},
		{"unchanged", []int64{11, 13, 15, 17, 19, 21}, 2, "user: row-17"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := Model{messages: messages([]int64{11, 13, 15, 17, 19, 21}), messageScroll: 2}
			next := messages(tc.ids)
			m.retainMessageScroll(next)
			if m.messageScroll != tc.wantScroll {
				t.Fatalf("scroll = %d, want %d", m.messageScroll, tc.wantScroll)
			}
			m.messages = next
			if view := m.renderMessages(76, 3); !strings.HasSuffix(view, "\n"+tc.wantLast) {
				t.Fatalf("last visible row should be %q; view:\n%s", tc.wantLast, view)
			}
		})
	}
}

// Use only in-memory display data; no poll, store, terminal or command is needed.
func TestMessageScrollAnchorsPartialTailReplacement(t *testing.T) {
	makeHistory := func(first, last int) []session.Message {
		var out []session.Message
		for id := first; id <= last; id++ {
			out = append(out, session.Message{ID: int64(id), Role: "user", Content: fmt.Sprintf("row-%d", id)})
		}
		return out
	}
	for _, tc := range []struct {
		name         string
		dropBoundary bool
		want         []string
		wantScroll   int
	}{
		{"read rows survive", false, []string{"user: row-10", "user: row-11", "user: row-12"}, 13},
		{"bottom visible row removed", true, []string{"user: row-10", "user: row-11", "user: row-13"}, 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := Model{width: 80, height: 10, messages: makeHistory(1, 20), messageScroll: 8}
			w, h := m.layout().messages.inner()
			visible := func() []string { return strings.Split(m.renderMessages(w, h), "\n")[1:] }
			if got := visible(); !slices.Equal(got, []string{"user: row-10", "user: row-11", "user: row-12"}) {
				t.Fatalf("unexpected starting viewport: %v", got)
			}
			next := slices.Clone(m.messages[:19]) // old tail 20 disappeared
			if tc.dropBoundary {
				next = slices.Delete(next, 11, 12)
			}
			next = append(next, makeHistory(21, 26)...)
			for range 2 { // an unchanged second snapshot must not adjust the offset again
				m.retainMessageScroll(next)
				m.messages = next
				if got := visible(); !slices.Equal(got, tc.want) || m.messageScroll != tc.wantScroll {
					t.Fatalf("got %v (scroll %d), want %v (scroll %d)", got, m.messageScroll, tc.want, tc.wantScroll)
				}
			}
		})
	}

	t.Run("inside wrapped message with the pane hidden", func(t *testing.T) {
		m := Model{width: 24, height: 10, messages: makeHistory(1, 20)}
		m.messages[11].Content = "一二三四五六七八九十甲乙丙丁戊己庚辛壬癸子丑寅卯辰巳午未申酉戌亥春夏秋冬"
		w, h := m.layout().messages.inner()
		m.messageScroll = 8 + 1 // eight later messages plus a row within message 12
		visible := func() []string { return strings.Split(m.renderMessages(w, h), "\n")[1:] }
		want := visible()
		if len(want) != 3 || strings.Contains(strings.Join(want, "\n"), "row-") {
			t.Fatalf("expected three distinct rows in the wrapped message: %v", want)
		}
		next := append(slices.Clone(m.messages[3:19]), makeHistory(21, 23)...)
		next[len(next)-1].Content = strings.Repeat("更新 abc-", 24)
		m.focus = focusTools
		m.retainMessageScroll(next)
		m.messages = next
		m.focus = focusInput
		if got := visible(); !slices.Equal(got, want) {
			t.Fatalf("wrapped viewport moved from %v to %v", want, got)
		}
	})
}

// Both scroll accounting and suffix rendering must use the same grapheme-aware
// row boundaries after appending or replacing the tail of an in-memory history.
func TestMessageScrollUsesRenderedGraphemeRows(t *testing.T) {
	for _, size := range [][2]int{{24, 10}, {80, 24}, {132, 30}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m := Model{width: size[0], height: size[1], focus: focusInput}
			width, height := m.layout().messages.inner()
			for i := 1; i <= 40; i++ {
				m.messages = append(m.messages, session.Message{
					ID: int64(i), Role: "user", Content: fmt.Sprintf("line-%02d", i),
				})
			}
			const anchor = 28
			m.messages[anchor-1].Content = strings.Repeat("e", width-len("user: ")) + " \u0301q"
			m.messageScroll = len(m.messages) - anchor
			visible := func() []string { return strings.Split(m.renderMessages(width, height), "\n")[1:] }
			want := slices.Clone(visible())
			if len(want) == 0 || want[len(want)-1] != " \u0301q" {
				t.Fatalf("decorated break space is no longer the last visible row: %q", want)
			}
			check := func(next []session.Message) {
				t.Helper()
				for range 2 { // A repeated snapshot must not count the suffix again.
					m.retainMessageScroll(next)
					m.messages = next
					if got := visible(); !slices.Equal(got, want) {
						t.Fatalf("viewport moved from %q to %q", want, got)
					}
				}
			}
			// Remove both the old prefix and tail; replace the tail with a long
			// rule and keycaps that need the same row budget as the renderer.
			next := append(slices.Clone(m.messages[3:38]),
				session.Message{ID: 41, Role: "user", Content: strings.Repeat("-", 4096)},
				session.Message{ID: 42, Role: "user", Content: strings.Repeat("1️⃣", width+1)})
			check(next)
			check(append(slices.Clone(next), session.Message{ID: 43, Role: "user", Content: "latest"}))
			m.ScrollMessages(-10000)
			if rows := visible(); m.messageScroll != 0 || rows[len(rows)-1] != "user: latest" {
				t.Fatalf("lost bottom follow: scroll=%d rows=%q", m.messageScroll, rows)
			}
		})
	}
}

func TestMessageScrollRetainedTailWithInteriorChanges(t *testing.T) {
	for _, change := range []string{"remove", "remove and append", "replace", "rewrap"} {
		t.Run(change, func(t *testing.T) {
			m := Model{width: 80, height: 10, focus: focusInput, messageScroll: 8}
			for i := 1; i <= 20; i++ {
				m.messages = append(m.messages, session.Message{
					ID: int64(2 * i), Role: "user", Content: fmt.Sprintf("row-%02d", i),
				})
			}
			width, height := m.layout().messages.inner()
			visible := func() []string { return strings.Split(m.renderMessages(width, height), "\n")[1:] }
			want := []string{"user: row-10", "user: row-11", "user: row-12"}
			if got := visible(); !slices.Equal(got, want) {
				t.Fatalf("unexpected initial viewport: %q", got)
			}
			next := slices.Clone(m.messages)
			switch change {
			case "remove", "remove and append":
				next = slices.Delete(next, 17, 18)
				if change == "remove and append" {
					next = append(next, session.Message{ID: 42, Role: "user", Content: "row-21"})
				}
			case "replace":
				next[17].ID++ // same count, endpoints and order, different row below the reader
				next[17].Content = strings.Repeat("-", 300)
			case "rewrap":
				next[17].Content = strings.Repeat("2️⃣", width+1)
			}
			for range 2 {
				m.retainMessageScroll(next)
				m.messages = next
				if got := visible(); !slices.Equal(got, want) {
					t.Fatalf("viewport moved from %q to %q", want, got)
				}
			}
		})
	}
}

func TestMessageScrollTrimmedVisiblePrefixClampsToSurvivors(t *testing.T) {
	msg := func(id int) session.Message {
		return session.Message{ID: int64(id), Role: "user", Content: fmt.Sprintf("row-%02d", id)}
	}
	for _, tc := range []struct {
		name  string
		alter func([]session.Message) []session.Message
		want  []string
	}{
		{"trim only", func(msgs []session.Message) []session.Message { return msgs }, []string{"user: row-06", "user: row-07", "user: row-08"}},
		{"delete unread row", func(msgs []session.Message) []session.Message {
			return slices.Delete(msgs, 2, 3)
		}, []string{"user: row-06", "user: row-07", "user: row-09"}},
		{"edit without changing displayed text", func(msgs []session.Message) []session.Message {
			msgs[1].Content += " "
			return msgs
		}, []string{"user: row-06", "user: row-07", "user: row-08"}},
		{"rewrap unread row", func(msgs []session.Message) []session.Message {
			msgs[3].Content = strings.Repeat("1️⃣-", 100)
			return msgs
		}, []string{"user: row-06", "user: row-07", "user: row-08"}},
		{"replace tail as well", func(msgs []session.Message) []session.Message {
			return slices.Delete(msgs, 4, 5)
		}, []string{"user: row-06", "user: row-07", "user: row-08"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := Model{width: 80, height: 10, focus: focusInput, messageScroll: 7}
			for i := 1; i <= 10; i++ {
				m.messages = append(m.messages, msg(i))
			}
			width, height := m.layout().messages.inner()
			visible := func() []string { return strings.Split(m.renderMessages(width, height), "\n")[1:] }
			if got := visible(); !slices.Equal(got, []string{"user: row-01", "user: row-02", "user: row-03"}) {
				t.Fatalf("unexpected initial viewport: %q", got)
			}
			next := tc.alter(slices.Clone(m.messages[5:])) // Every previously visible row was trimmed.
			for i := 11; i <= 23; i++ {
				next = append(next, msg(i))
			}
			for range 2 {
				m.retainMessageScroll(next)
				m.messages = next
				if got := visible(); !slices.Equal(got, tc.want) {
					t.Fatalf("expected earliest retained rows %q, got %q (scroll %d)", tc.want, got, m.messageScroll)
				}
			}
		})
	}
}

func TestMessageScrollNoVisibleAnchorKeepsInteriorOffset(t *testing.T) {
	// Rows 4 through 6 disappear, but new history still straddles the old
	// viewport. This is not a prefix trim: do not move the reader to the top.
	m := Model{width: 80, height: 10, focus: focusInput, messageScroll: 4}
	for i := 1; i <= 10; i++ {
		m.messages = append(m.messages, session.Message{ID: int64(i), Role: "user", Content: fmt.Sprint(i)})
	}
	next := slices.Clone(m.messages[:2])
	next = append(next, m.messages[6:8]...)
	next = append(next, m.messages[9])
	for i := 11; i <= 23; i++ {
		next = append(next, session.Message{ID: int64(i), Role: "user", Content: fmt.Sprint(i)})
	}
	w, h := m.layout().messages.inner()
	for range 2 {
		m.retainMessageScroll(next)
		m.messages = next
		lines := strings.Split(m.renderMessages(w, h), "\n")[1:]
		if m.messageScroll != 4 || !slices.Equal(lines, []string{"user: 17", "user: 18", "user: 19"}) {
			t.Fatalf("interior replacement moved the viewport to %q (scroll %d)", lines, m.messageScroll)
		}
	}
}

func TestMessageScrollBoundsBetweenUnpaintedSnapshots(t *testing.T) {
	history := func(first, last int) []session.Message {
		var msgs []session.Message
		for i := first; i <= last; i++ {
			msgs = append(msgs, session.Message{ID: int64(i), Role: "user", Content: fmt.Sprintf("row-%02d", i)})
		}
		return msgs
	}
	for _, change := range []string{"remove unread", "invisible edit", "rewrap unread"} {
		t.Run(change, func(t *testing.T) {
			m := Model{width: 80, height: 10, focus: focusInput, messages: history(1, 10)}
			m.ScrollMessages(100) // oldest rows 1/2/3
			m.focus = focusTools  // layout hides the message pane
			if m.layout().messages.rows != 0 {
				t.Fatal("expected the message pane to be hidden")
			}
			poll := func(next []session.Message) {
				m.retainMessageScroll(next)
				m.messages = next // deliberately do not call renderMessages here
			}
			poll(history(6, 23)) // trim the whole old viewport and append in the same poll
			if m.messageScroll != 15 {
				t.Errorf("unpainted offset = %d, want 15", m.messageScroll)
			}
			next := history(6, 40)
			switch change {
			case "remove unread":
				next = slices.Delete(next, 3, 4)
			case "invisible edit":
				next[3].Content += " "
			case "rewrap unread":
				next[3].Content = strings.Repeat("2️⃣-漢", 60)
			}
			for range 3 {
				poll(next)
			}
			m.focus = focusInput
			w, h := m.layout().messages.inner()
			rows := strings.Split(m.renderMessages(w, h), "\n")[1:]
			if !slices.Equal(rows, []string{"user: row-06", "user: row-07", "user: row-08"}) {
				t.Fatalf("reveal showed %q; expected the first three surviving rows", rows)
			}
		})
	}
	// The replacement path must also bound offsets without a paint: the only
	// surviving anchor can be too close to the new beginning, or absent.
	for _, tc := range []struct {
		name         string
		scroll, want int
		next         []session.Message
	}{
		{"partial anchor too close to start", 7, 11, append(history(3, 3), history(10, 22)...)},
		{"sparse replacement fits", 4, 0, append(history(1, 1), history(9, 9)...)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := Model{width: 80, height: 10, focus: focusInput, messages: history(1, 10)}
			m.ScrollMessages(tc.scroll)
			m.focus = focusTools
			m.retainMessageScroll(tc.next)
			if m.messageScroll != tc.want {
				t.Fatalf("replacement offset = %d, want %d before paint", m.messageScroll, tc.want)
			}
		})
	}
	t.Run("shrunk history resumes following before repaint", func(t *testing.T) {
		m := Model{width: 80, height: 10, focus: focusInput, messages: history(1, 10)}
		m.ScrollMessages(100)
		m.focus = focusTools
		for _, next := range [][]session.Message{history(8, 10), history(8, 40)} {
			m.retainMessageScroll(next)
			m.messages = next
		}
		if m.messageScroll != 0 {
			t.Fatalf("short intermediate history must restore bottom follow, got %d", m.messageScroll)
		}
	})
	t.Run("resize notice retains the last drawable geometry", func(t *testing.T) {
		for _, size := range [][2]int{{0, 0}, {0, 24}, {80, 0}, {8, 7}, {14, 9}, {23, 40}, {80, 9}} {
			m := Model{width: 80, height: 10, focus: focusInput, messages: history(1, 10)}
			m.ScrollMessages(100)
			m.width, m.height, m.focus = size[0], size[1], focusInput
			if !terminalTooSmall(m.width, m.height) {
				t.Fatal("fixture must show a resize notice instead of a message pane")
			}
			m.ScrollMessages(-100) // the resize notice cannot scroll a hidden message pane
			for _, next := range [][]session.Message{history(6, 23), slices.Delete(history(6, 40), 3, 4)} {
				m.retainMessageScroll(next)
				m.messages = next
			}
			m.width, m.height, m.focus = 80, 10, focusInput
			w, h := m.layout().messages.inner()
			rows := strings.Split(m.renderMessages(w, h), "\n")[1:]
			if !slices.Equal(rows, []string{"user: row-06", "user: row-07", "user: row-08"}) {
				t.Fatalf("after resize notice at %v, reveal showed %q", size, rows)
			}
		}
	})
	t.Run("no viewport has ever been drawable", func(t *testing.T) {
		for _, size := range [][2]int{{0, 0}, {0, 24}, {80, 0}, {23, 40}, {80, 9}} {
			m := Model{width: size[0], height: size[1], focus: focusInput, messages: history(1, 10)}
			m.ScrollMessages(100)
			for _, next := range [][]session.Message{history(6, 23), history(6, 40)} {
				m.retainMessageScroll(next)
				m.messages = next
			}
			m.width, m.height = 80, 10
			w, h := m.layout().messages.inner()
			if view := m.renderMessages(w, h); m.messageScroll != 0 || !strings.HasSuffix(view, "user: row-40") {
				t.Fatalf("at %v no old reading position existed; first reveal was %q", size, view)
			}
		}
	})
	t.Run("resized before another snapshot", func(t *testing.T) {
		m := Model{width: 24, height: 10, focus: focusInput, messages: history(1, 10)}
		m.ScrollMessages(100)
		m.width, m.height = 132, 40 // the old history now fits; do not paint at this size
		next := history(1, 60)
		m.retainMessageScroll(next)
		m.messages = next
		if m.messageScroll != 0 {
			t.Fatalf("after resize the old history fits; new tail should be followed, got %d", m.messageScroll)
		}
	})
}
