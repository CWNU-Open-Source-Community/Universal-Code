package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
)

func TestAgentCodeReadFileLineRanges(t *testing.T) {
	boundary := strings.Repeat("\n", 4095) + "\r\nA\nB\n"
	for _, tc := range []struct {
		name, data, encoding, newline string
		start, end, total             int
		want                          string
	}{
		{"empty", "", "utf-8", "none", 1, 20, 1, ""},
		{"only-bom", "\ufeff", "utf-8-bom", "none", 1, 1, 1, ""},
		{"one-empty-line", "\n", "utf-8", "lf", 1, 2, 1, ""},
		{"trailing-blanks", "a\n\n\n", "utf-8", "lf", 2, 5, 3, "\n"},
		{"internal-blank", "a\r\n\r\nb\r\n", "utf-8", "crlf", 1, 2, 3, "a\n"},
		{"mixed", "\ufeff一\r\n二\n三\r\n四", "utf-8-bom", "mixed", 2, 3, 4, "二\n三"},
		{"bare-cr", "a\r\r\nb\rc\r", "utf-8", "crlf", 1, 2, 2, "a\r\nb\rc\r"},
		{"no-final-lf", "a\nb\r\n尾行", "utf-8", "mixed", 3, 8, 3, "尾行"},
		{"before-block", boundary, "utf-8", "mixed", 4096, 4096, 4098, ""},
		{"at-block", boundary, "utf-8", "mixed", 4097, 4097, 4098, "A"},
		{"after-block", boundary, "utf-8", "mixed", 4098, 4098, 4098, "B"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			mustAgentCodeWrite(t, filepath.Join(root, "sample.txt"), tc.data)
			got, err := AgentCodeReadFile(root, "workspace-1", "sample.txt", tc.start, tc.end, false)
			if err != nil {
				t.Fatal(err)
			}
			if got.Content != tc.want || got.Encoding != tc.encoding || got.Newline != tc.newline ||
				got.StartLine != tc.start || got.EndLine != min(tc.end, tc.total) ||
				got.TotalLines != tc.total || got.TotalBytes != int64(len(tc.data)) ||
				got.Truncated != (tc.start > 1 || tc.end < tc.total) {
				t.Fatalf("read = %+v, want %+v", got, tc)
			}
			_, err = AgentCodeReadFile(root, "workspace-1", "sample.txt", tc.total+1, tc.total+1, false)
			if err == nil || apperror.CodeOf(apperror.Normalize(err)) != apperror.CodeFailedPrecondition {
				t.Fatalf("start beyond EOF: %v", err)
			}
		})
	}
}

func BenchmarkAgentCodeReadFileLineRanges(b *testing.B) {
	line := strings.Repeat("sample ", 11) + "ok\n"
	for _, tc := range []struct {
		name, pattern string
		start, end    int
	}{
		{"first", line, 1, 20},
		{"late", line, 3000, 3019},
		{"short-lf", "x\n", 1, 20},
		{"short-lf-late", "x\n", 125000, 125019},
		{"short-crlf", "x\r\n", 81, 100},
		{"single-line", "sample text ", 1, 1},
	} {
		b.Run(tc.name, func(b *testing.B) {
			root := b.TempDir()
			data := strings.Repeat(tc.pattern, MaxAgentCodeReadBytes/len(tc.pattern))
			if err := os.WriteFile(filepath.Join(root, "sample.txt"), []byte(data), 0o600); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				got, err := AgentCodeReadFile(root, "bench", "sample.txt", tc.start, tc.end, false)
				if err != nil || got.StartLine != tc.start || got.EndLine != tc.end {
					b.Fatalf("read lines %d-%d: %v", got.StartLine, got.EndLine, err)
				}
			}
		})
	}
}
