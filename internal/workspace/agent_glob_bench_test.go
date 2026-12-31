package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkAgentGlobPolicyWorkspace(b *testing.B) {
	root := b.TempDir()
	for d := 0; d < 12; d++ {
		dir := filepath.Join(root, "src", fmt.Sprintf("pkg-%02d", d))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			b.Fatal(err)
		}
		for i := 0; i < 8; i++ {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("file-%02d.go", i)), []byte("fixture"), 0o600); err != nil {
				b.Fatal(err)
			}
		}
	}
	policy := AgentCodePathPolicy{ExcludePaths: []string{
		"dist/**", "**/node_modules", "out", "tmp/**", "**/*.log", "vendor/**",
		"src/**/generated/**", "**/.cache", "docs/private/**", "**/scratch",
		"artifacts", "**/*.old",
	}}
	for _, tc := range []struct {
		name string
		p    AgentCodePathPolicy
	}{
		{"12-rules", policy}, {"no-rules", AgentCodePathPolicy{}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				got, err := AgentCodeGlobFiles(root, "bench", "**/*.go", "", MaxAgentCodePageSize, false, tc.p)
				if err != nil || len(got.Paths) != min(MaxAgentCodePageSize, 96) {
					b.Fatalf("got %d err=%v", len(got.Paths), err)
				}
			}
		})
	}
}
