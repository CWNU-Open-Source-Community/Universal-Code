package application

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

func TestSupervisorWorkBoardContextIsBoundedStructuredAndExcludesTerminalItems(t *testing.T) {
	items := make([]domain.WorkItem, 0, 26)
	for index := range 25 {
		items = append(items, domain.WorkItem{
			ID: fmt.Sprintf("work-%02d", index), Status: domain.WorkItemPending,
			Priority: domain.WorkItemPriorityHigh, Title: fmt.Sprintf("item %02d", index),
			Description:        strings.Repeat("description ", 700),
			AcceptanceCriteria: []string{strings.Repeat("criterion ", 100), strings.Repeat("second ", 100)},
			Dependencies:       []string{"work-dependency-1", "work-dependency-2"}, Version: 1,
		})
	}
	items = append(items, domain.WorkItem{
		ID: "work-terminal", Status: domain.WorkItemCompleted, Priority: domain.WorkItemPriorityCritical,
		Title: "must not appear", Version: 2,
	})
	contextText := supervisorWorkBoardContext(items, false)
	if contextText == "" {
		t.Fatal("expected work board context")
	}
	if len([]rune(contextText)) > maxSupervisorWorkBoardRunes {
		t.Fatalf("work board context exceeded bound: %d", len([]rune(contextText)))
	}
	if strings.Contains(contextText, "work-terminal") || strings.Contains(contextText, "must not appear") {
		t.Fatalf("terminal item was included: %s", contextText)
	}
	separator := strings.IndexByte(contextText, '\n')
	if separator < 0 {
		t.Fatalf("missing JSON envelope: %s", contextText)
	}
	var envelope supervisorWorkBoardEnvelope
	if err := json.Unmarshal([]byte(contextText[separator+1:]), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Version != "work_board.v1" || envelope.ActiveCount != 25 || envelope.IncludedCount == 0 ||
		envelope.IncludedCount >= envelope.ActiveCount || envelope.OmittedCount != envelope.ActiveCount-envelope.IncludedCount {
		t.Fatalf("unexpected bounded envelope: %#v", envelope)
	}
}

func TestSupervisorWorkBoardContextFitsExactEscapedRuneLimit(t *testing.T) {
	for _, thread := range []bool{false, true} {
		t.Run(fmt.Sprintf("thread=%t", thread), func(t *testing.T) {
			items := make([]domain.WorkItem, 10)
			for i := range items {
				items[i] = domain.WorkItem{ID: fmt.Sprintf("work-%02d", i), Status: domain.WorkItemInProgress,
					Priority: domain.WorkItemPriorityHigh, Title: strings.Repeat("<", 220) + "🌿", Description: "测试", Version: 1}
			}
			// JSON escapes each '<'. Fill the remaining space with literal
			// multibyte runes without crossing any per-field limit.
			room := maxSupervisorWorkBoardRunes - utf8.RuneCountInString(supervisorWorkBoardContext(items, thread))
			for i := range items {
				n := min(room, 460)
				items[i].Description += strings.Repeat("界", n)
				room -= n
			}
			check := func(want int) int {
				t.Helper()
				result := supervisorWorkBoardContext(items, thread)
				_, body, _ := strings.Cut(result, "\n")
				var board supervisorWorkBoardEnvelope
				if err := json.Unmarshal([]byte(body), &board); err != nil {
					t.Fatal(err)
				}
				if board.ActiveCount != len(items) || board.IncludedCount != want || board.OmittedCount != len(items)-want || len(board.Items) != want {
					t.Fatalf("active/included/omitted=%d/%d/%d, got %d items, want %d", board.ActiveCount, board.IncludedCount, board.OmittedCount, len(board.Items), want)
				}
				for i, item := range board.Items {
					if item.ID != items[i].ID || item.Title != items[i].Title || item.Description != items[i].Description {
						t.Fatalf("incorrect item at position %d", i)
					}
				}
				return utf8.RuneCountInString(result)
			}
			if got := check(10); got != maxSupervisorWorkBoardRunes {
				t.Fatalf("got %d runes, want exact limit", got)
			}
			items[9].Description += "界"
			check(9)
		})
	}
}

func TestTruncateWorkBoardTextMatchesRunePrefix(t *testing.T) {
	for _, text := range []string{"", "  周五 \n", "试🌿验", "before\xff\xfeafter", strings.Repeat("多行\n", 1000)} {
		trimmed := strings.TrimSpace(text)
		for _, limit := range []int{0, 1, 3, 8, 128, 480} {
			want := trimmed
			if runes := []rune(trimmed); len(runes) > limit {
				want = string(runes[:limit]) + "..."
			}
			if got := truncateWorkBoardText(text, limit); got != want {
				t.Fatalf("rune prefix differs for %d bytes and limit %d", len(text), limit)
			}
		}
	}
}

func BenchmarkSupervisorWorkBoardContext(b *testing.B) {
	for _, size := range []int{1, 5, maxSupervisorWorkItems} {
		items := make([]domain.WorkItem, size)
		for i := range items {
			items[i] = domain.WorkItem{ID: fmt.Sprintf("work-%02d", i), Status: domain.WorkItemPending,
				Priority: domain.WorkItemPriorityHigh, Title: fmt.Sprintf("item %02d", i), Version: 1}
		}
		for _, long := range []bool{false, true} {
			if long {
				for i := range items {
					items[i].Description = strings.Repeat("description ", 680)
				}
			}
			b.Run(fmt.Sprintf("%d/long=%t", size, long), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					supervisorWorkBoardContext(items, false)
				}
			})
		}
	}
}
