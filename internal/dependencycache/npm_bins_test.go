package dependencycache

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The byte limit applies before BOM removal; a BOM is not general whitespace.
func TestFinalizeNPMManifestBOM(t *testing.T) {
	const manifest = `{"name":"fixture"}`
	for _, tt := range []struct {
		name, input string
		valid       bool
	}{
		{"plain", manifest, true},
		{"leading", "\ufeff" + manifest, true},
		{"double", "\ufeff\ufeff" + manifest, false},
		{"not-leading", " \ufeff" + manifest, false},
		{"limit", "\ufeff" + manifest + strings.Repeat(" ", (1<<20)-3-len(manifest)), true},
		{"oversize", "\ufeff" + manifest + strings.Repeat(" ", (1<<20)-2-len(manifest)), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "node_modules", "fixture")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, "package.json")
			if err := os.WriteFile(file, []byte(tt.input), 0600); err != nil {
				t.Fatal(err)
			}
			err := FinalizeNPM(t.Context(), root, ".", true)
			if (err == nil) != tt.valid {
				t.Fatalf("valid=%v, finalization error: %v", tt.valid, err)
			}
			if after, err := os.ReadFile(file); err != nil || string(after) != tt.input {
				t.Fatalf("manifest changed: %v", err)
			}
		})
	}
}

func TestFinalizeNPMArrayBins(t *testing.T) {
	for _, guest := range []bool{false, true} {
		t.Run(map[bool]string{false: "windows", true: "guest"}[guest], func(t *testing.T) {
			root := t.TempDir()
			packageDir := filepath.Join(root, "node_modules", "fixture")
			if err := os.MkdirAll(filepath.Join(packageDir, "bin"), 0700); err != nil {
				t.Fatal(err)
			}
			for _, file := range []string{"cli.js", "other.js"} {
				if err := os.WriteFile(filepath.Join(packageDir, "bin", file), []byte("#!/usr/bin/env node\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			manifest := []byte(`{"name":"fixture","bin":["./bin/cli.js","bin/other.js"]}`)
			if err := os.WriteFile(filepath.Join(packageDir, "package.json"), manifest, 0600); err != nil {
				t.Fatal(err)
			}
			if err := FinalizeNPM(t.Context(), root, ".", guest); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"cli.js", "other.js"} {
				wrapper := name
				if !guest {
					wrapper += ".cmd"
				}
				body, err := os.ReadFile(filepath.Join(root, "node_modules", ".bin", wrapper))
				if err != nil || !strings.Contains(string(body), name) || !strings.Contains(string(body), "node ") {
					t.Fatalf("array command %s: %s %v", wrapper, body, err)
				}
			}
		})
	}
}

func TestFinalizeNPMArrayBinsRejectUnsafeMetadata(t *testing.T) {
	for _, value := range []any{[]string{"../../outside.js"}, []string{"/absolute.js"}, []string{"bin/unsafe;.js"}, []any{1}, make([]string, 257)} {
		root := t.TempDir()
		packageDir := filepath.Join(root, "node_modules", "fixture")
		if err := os.MkdirAll(packageDir, 0700); err != nil {
			t.Fatal(err)
		}
		manifest, err := json.Marshal(map[string]any{"name": "fixture", "bin": value})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(packageDir, "package.json"), manifest, 0600); err != nil {
			t.Fatal(err)
		}
		if err := FinalizeNPM(t.Context(), root, ".", true); err == nil {
			t.Fatalf("unsafe bin metadata accepted: %s", manifest)
		}
	}
}
