package workspaceidentity

import (
	"strings"
	"testing"
)

func BenchmarkWorkspacePathMatch(b *testing.B) {
	cases := []struct {
		name, pattern, candidate string
		want                     bool
	}{
		{"tiny-miss", "a", "b", false},
		{"ordinary", "src/*/assets/*.ts", "src/editor/assets/main.ts", true},
		{"globstar-hit", "src/**/main?.go", "src/pkg/core/tasks/inner/path/main1.go", true},
		{"multiple-stars-miss", "**/a/**/b/**/missing", "c/a/a/a/b/b/b/x/y/z/a/b/nope", false},
		{"repeated-suffix-miss", "**/" + strings.Repeat("a/", 16) + "z", strings.Repeat("a/", 64) + "x", false},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if MatchPath(tc.pattern, tc.candidate) != tc.want {
					b.Fatal("wrong match")
				}
			}
		})
	}
}

func BenchmarkWorkspacePathExcludes(b *testing.B) {
	policy := PathPolicy{ExcludePaths: []string{
		"dist/**", "**/node_modules", "out", "tmp/**", "**/*.log", "vendor/**",
		"src/**/generated/**", "**/.cache", "docs/private/**", "**/scratch",
		"artifacts", "**/*.old",
	}}
	for b.Loop() {
		if policy.Excludes("src/packages/editor/nested/public/readme.md") {
			b.Fatal("unexpected exclusion")
		}
	}
}
