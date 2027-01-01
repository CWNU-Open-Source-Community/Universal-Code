package application

import (
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
)

func TestRootMessagePreviewStreamsOnlyStableTopLevelMessage(t *testing.T) {
	prefix := `{"version":"root_lifecycle.v1","action":"continue","message":"`
	previewer := newRootMessagePreviewer(policy.NewDefaultChecker())
	text, complete, changed := previewer.Update(prefix + strings.Repeat("甲", 80))
	if !changed || complete || text != strings.Repeat("甲", 16) {
		t.Fatalf("unexpected stable preview text=%q complete=%t changed=%t", text, complete, changed)
	}
	text, complete, changed = previewer.Update(prefix + `你好\n\u4e16\ud83d\ude00"}`)
	if !changed || !complete || text != "你好\n世😀" {
		t.Fatalf("unexpected completed preview text=%q complete=%t changed=%t", text, complete, changed)
	}
}

func TestRootMessagePreviewFailsClosedForUntrustedShapesAndPolicy(t *testing.T) {
	tests := []string{
		`{"version":"root_lifecycle.v1","action":"continue","payload":{"message":"nested"}}`,
		`{"version":"root_lifecycle.v1","action":"continue","message":"first","message":"second"}`,
		`{"version":"root_lifecycle.v1","action":"continue","message":"run masscan now"}`,
		"```json\n{\"version\":\"root_lifecycle.v1\",\"action\":\"continue\",\"message\":\"fenced\"}",
	}
	for _, raw := range tests {
		previewer := newRootMessagePreviewer(policy.NewDefaultChecker())
		text, complete, _ := previewer.Update(raw)
		if text != "" || complete {
			t.Fatalf("unsafe shape exposed a preview for %q: text=%q complete=%t", raw, text, complete)
		}
	}
}

func TestRootMessagePreviewWithholdsPartialSecretsAndRedactsCompletedSecrets(t *testing.T) {
	prefix := `{"version":"root_lifecycle.v1","action":"continue","message":"`
	previewer := newRootMessagePreviewer(policy.NewDefaultChecker())
	raw := prefix + strings.Repeat("safe ", 30) + "sk-" + strings.Repeat("1", 30)
	text, complete, _ := previewer.Update(raw)
	if complete || strings.Contains(text, "sk-") || strings.Contains(text, "123456") || text == "" {
		t.Fatalf("partial secret was not withheld: %q", text)
	}
	text, complete, _ = previewer.Update(raw + `"}`)
	if !complete || strings.Contains(text, "123456") || !strings.Contains(text, "[REDACTED:api-key]") {
		t.Fatalf("completed secret was not redacted: %q complete=%t", text, complete)
	}
}

func TestParseRootActionRejectsDuplicateFields(t *testing.T) {
	_, err := parseRootAction(
		`{"version":"root_lifecycle.v1","action":"continue","message":"first","message":"second"}`)
	if apperror.CodeOf(err) != apperror.CodeFailedPrecondition {
		t.Fatalf("duplicate root action field was not rejected: %v", err)
	}
}

func TestWithholdPreviewTailMatchesRuneBoundaries(t *testing.T) {
	for _, text := range []string{
		"", "  readable text\t ", "  甲🌍e\u0301乙\u3000", "a\xff\xfeb\xe2\x82", "字\x80\x80尾",
		"\tvisible\u3000" + strings.Repeat("🌍", rootPreviewTailRunes),
		strings.Repeat("甲🌍a", rootPreviewTailRunes),
	} {
		runes := []rune(text)
		for count := -1; count <= len(runes)+1; count++ {
			want := ""
			if count > 0 && count < len(runes) {
				want = strings.TrimSpace(string(runes[:len(runes)-count]))
			}
			if got := withholdPreviewTail(text, count); got != want {
				t.Fatalf("withhold %d from %q: got %q, want %q", count, text, got, want)
			}
		}
	}
}

func BenchmarkWithholdPreviewTail(b *testing.B) {
	for _, text := range []struct{ name, unit string }{{"ASCII", "a"}, {"Mixed", "a甲🌍"}} {
		b.Run(text.name, func(b *testing.B) {
			value := strings.Repeat(text.unit, 8192/len(text.unit))
			b.ReportAllocs()
			for b.Loop() {
				withholdPreviewTail(value, rootPreviewTailRunes)
			}
		})
	}
}

func TestPreviewStringAcrossPartialRunesAndEscapes(t *testing.T) {
	raw, want := `"prefix`, "prefix"
	for _, part := range []struct{ encoded, decoded string }{
		{"字", "字"}, {`\n`, "\n"}, {"🌍", "🌍"}, {`\uD83D\uDE80`, "🚀"},
		{"x", "x"}, {`\"`, `"`}, {`\\`, `\`}, {"é", "é"},
	} {
		for i := range len(part.encoded) {
			got, _, complete, err := parseJSONStringPrefix(raw+part.encoded[:i], 0)
			if err != nil || complete || got != want {
				t.Fatalf("partial %q at %d: got %q, complete=%t, err=%v", part.encoded, i, got, complete, err)
			}
		}
		raw += part.encoded
		want += part.decoded
	}
	got, next, complete, err := parseJSONStringPrefix(raw+`",`, 0)
	if err != nil || !complete || next != len(raw)+1 || got != want {
		t.Fatalf("complete: got %q at %d, complete=%t, err=%v", got, next, complete, err)
	}
}

func BenchmarkRootMessagePreviewUpdates(b *testing.B) {
	const prefix = `{"version":"root_lifecycle.v1","action":"continue","message":"`
	for _, tc := range []struct{ name, unit string }{{"ASCII", "A short preview "}, {"Mixed", "文A🌍"}} {
		raw := prefix + strings.Repeat(tc.unit, 8192/len(tc.unit))
		checker := policy.NewDefaultChecker()
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				preview := newRootMessagePreviewer(checker)
				var text string
				for end := len(prefix) + 64; end <= len(raw); end += 64 {
					text, _, _ = preview.Update(raw[:end])
				}
				if text == "" {
					b.Fatal("expected a non-empty preview")
				}
			}
		})
	}
}
