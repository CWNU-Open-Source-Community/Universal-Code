package tui

import (
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

func TestTruncateFitsWholeGraphemes(t *testing.T) {
	for _, tc := range []struct {
		text  string
		width int
		want  string
	}{
		{"中", 1, ""},
		{"1️⃣x", 1, ""},
		{"中ab", 3, "中a"},
		{"1️⃣abc", 4, "..."},
		{"1️⃣abc", 5, "1️⃣abc"},
		{"1️⃣abcd", 5, "1️⃣..."},
		{"☀\ufe0eabcd", 4, "☀\ufe0e..."},
		{"☀\ufe0fabcd", 5, "☀\ufe0f..."},
		{"e\u0301abcd", 4, "e\u0301..."},
		{"👩🏽‍💻abcd", 5, "👩🏽‍💻..."},
		{"\u200b\u200b", 1, "\u200b\u200b"},
		{"x\xf0\x9f", 2, "x\ufffd"},
		{"a\tb\n", 0, "a b "},
		{"1️⃣ 中文", math.MaxInt, "1️⃣ 中文"},
	} {
		got := truncate(tc.text, tc.width)
		if got != tc.want || !utf8.ValidString(got) || (tc.width > 0 && ansi.StringWidth(got) > tc.width) {
			t.Errorf("truncate(%q, %d) = %q, want %q", tc.text, tc.width, got, tc.want)
		}
	}
}

func TestTerminalSafeTextKeepsPrintableSpans(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"中1️⃣👩🏽‍💻", "中1️⃣👩🏽‍💻"},
		{"a\nb\rc\td", "a b c d"},
		{"\x00中\x1B[1m\x1f\x7f!", "\\u0000中\\u001B[1m\\u001F\\u007F!"},
		{"before\xff\xfe\ufffdafter\xe2\x82", "before\ufffd\ufffd\ufffdafter\ufffd\ufffd"},
	} {
		if got := terminalSafeText(tc.text); got != tc.want {
			t.Errorf("terminalSafeText(%q) = %q, want %q", tc.text, got, tc.want)
		}
	}
}

func TestPickerSnapshotFitsKeycapSteps(t *testing.T) {
	p := &Picker{view: pickerRuns, runs: []runPickerItem{{
		Run:     domain.Run{ID: "run-1", Status: domain.RunRunning},
		Mission: domain.Mission{Goal: "1️⃣ Install dependencies 2️⃣ Run checks 3️⃣ Build the application"},
	}}}
	for _, width := range []int{24, 32, 40} {
		p.width, p.height = width, 11
		checkTerminalFrame(t, p.Snapshot(), width, p.height, "> run-1", "1️⃣ Install", "...")
	}
}

func BenchmarkTruncate(b *testing.B) {
	for _, tc := range []struct{ name, text string }{
		{"short", "  build completed"},
		{"mixed", strings.Repeat("output line 中文 1\n", 750)},
		{"long", strings.Repeat("0123456789abcdef", 8192)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				truncate(tc.text, 76)
			}
		})
	}
}

func BenchmarkPickerSnapshotLongGoals(b *testing.B) {
	p := &Picker{view: pickerRuns, width: 80, height: 24, runs: make([]runPickerItem, 8)}
	goal := strings.Repeat("检查项目并运行测试。 Run checks and build.\n", 100)
	for i := range p.runs {
		p.runs[i].Mission.Goal = goal
	}
	b.ReportAllocs()
	for b.Loop() {
		p.Snapshot()
	}
}
