package llm

import (
	"context"
	"io"
	"strings"
	"testing"
)

func TestStreamDeltaCursorPublishesOnlyNewCompleteFragments(t *testing.T) {
	var cursor streamDeltaCursor
	var data strings.Builder
	for _, step := range []struct {
		part  string
		final bool
		want  string
	}{
		{"", false, ""},
		{"图", false, "图"},
		{"", true, ""},
		{"a", false, "a"},
		{"bc", false, ""},
		{"图", false, "bc图"},
		{"尾", false, ""},
		{"", true, "尾"},
		{"", true, ""},
	} {
		data.WriteString(step.part)
		if got := cursor.take(data.String(), 4, step.final); got != step.want {
			t.Fatalf("published %q, want %q", got, step.want)
		}
	}
	if cursor.offset != data.Len() || cursor.updates != 4 {
		t.Fatalf("wrong final cursor: %+v", cursor)
	}
}

func TestStreamDeltaCursorCancellationStopsReadingPendingFragments(t *testing.T) {
	for _, tc := range []struct{ name, frame string }{
		{"chat", chatFixtureDelta(`{"content":"图"}`)},
		{"ollama", `{"model":"model","message":{"content":"图"},"done":false}` + "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			tail := strings.NewReader(tc.frame)
			reader := io.MultiReader(strings.NewReader(strings.Repeat(tc.frame, 3)), anthropicCancelReader{strings.NewReader(tc.frame), cancel}, tail)
			chunks := make(chan ChatChunk, 8)
			if tc.name == "chat" {
				(&OpenAICompatibleProvider{name: "fixture"}).readStream(ctx, io.NopCloser(reader), "model", chunks)
			} else {
				(&OllamaProvider{name: "fixture"}).readStream(ctx, io.NopCloser(reader), "model", 0, chunks)
			}
			if len(chunks) != 2 || tail.Len() != len(tc.frame) {
				t.Fatal("cancelled stream continued reading or published pending output")
			}
		})
	}
}
