package tui

import (
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

func TestMessageWrapRetainsHyphens(t *testing.T) {
	const message = "本月计划如下：\n- 周一读取资料\n- 周二整理笔记\n- 周三发布文章\n- 周四讨论反馈\n- 周五归档"
	m := Model{width: 75, height: 24, messages: []session.Message{{Role: "assistant", Content: message}}}
	panel := m.layout().messages
	frame := ansi.Strip(panel.render(m.renderMessages))
	if strings.Contains(frame, "...") || !strings.Contains(frame, "周三发布文章") || !strings.Contains(frame, "周四讨论反馈") || strings.Count(frame, "-") != 5 {
		t.Fatalf("list was clipped in the message panel: %s", frame)
	}
}

func TestMessageWrapCellBudget(t *testing.T) {
	for _, input := range []string{
		"",
		"  \t \r\n  ",
		"assistant: The first item summarizes all available notes in plain English today. - Next item",
		"assistant: 请概括这份笔记的主要内容，并列出需要进一步探讨的问题和建议。 - 示例内容",
		"assistant: " + strings.Repeat("foo-bar --mode=fast --project-name=test ", 6),
		"assistant: " + strings.Repeat("👩🏽‍💻🚢e\u0301中文 - 🇮🇹", 15),
		"assistant: " + strings.Repeat("1️⃣ 2️⃣ 3️⃣ ", 10),
		"assistant: " + strings.Repeat("-", 4096),
	} {
		for _, width := range []int{20, 21, 35, 40, 68, 71, 72, 76, 96, 132} {
			text := strings.TrimSpace(input)
			lines := wrap(input, width)
			for _, line := range lines {
				if !utf8.ValidString(line) || ansi.StringWidth(line) > width {
					t.Fatalf("width %d: invalid or over-wide row %q", width, line)
				}
			}
			soft := strings.Split(ansi.Wrap(text, width, ""), "\n")
			if strings.Join(soft, "") != strings.Join(lines, "") {
				t.Fatalf("width %d: soft wrap content changed", width)
			}
			if !slices.ContainsFunc(soft, func(row string) bool { return ansi.StringWidth(row) > width }) && !slices.Equal(lines, soft) {
				t.Fatalf("width %d: valid breaks changed", width)
			}
		}
	}
}

func TestMessageWrapKeepsKeycapClusters(t *testing.T) {
	text := strings.Repeat("1️⃣", 30)
	wrapped := wrap(text, 20)
	for _, line := range wrapped {
		first, _ := utf8.DecodeRuneInString(line)
		if unicode.IsMark(first) || ansi.StringWidth(line) > 20 {
			t.Fatalf("split or over-wide emoji sequence: %q", line)
		}
	}
	if strings.Join(wrapped, "") != text {
		t.Fatal("keycaps lost while wrapping")
	}
}
