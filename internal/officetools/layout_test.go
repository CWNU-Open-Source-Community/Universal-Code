package officetools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfficeIncompleteInstallPreservesOperatorFiles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("UNIVERSAL_CODE_OFFICE_RUNTIME", dir)
	t.Setenv("PATH", t.TempDir()) // the incomplete layout must be diagnosed before Node/npm
	note := filepath.Join(dir, "operator-note")
	if err := os.WriteFile(note, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "move it aside") {
		t.Fatalf("install diagnosis: %v", err)
	}
	if got, err := os.ReadFile(note); err != nil || string(got) != "keep" {
		t.Fatalf("operator file: %q %v", got, err)
	}
}

func TestOfficePinnedLocalLayout(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("UNIVERSAL_CODE_OFFICE_RUNTIME", dir)
	base := filepath.Join(dir, "node_modules", "@deepseek-ai")
	write := func(rel string, data []byte) {
		t.Helper()
		p := filepath.Join(base, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	pkg := func(name, version string) []byte {
		d, _ := json.Marshal(map[string]string{"name": "@deepseek-ai/" + name, "version": version})
		return d
	}
	for _, name := range []string{"libreoffice-kit", "libreoffice-kit-wasm"} {
		write(name+"/package.json", pkg(name, "0.2.4"))
	}
	const workerFile = "libreoffice-kit/lib/worker.js"
	for _, rel := range []string{"libreoffice-kit/lib/index.js", workerFile, "libreoffice-kit-wasm/prebuilds.json", "libreoffice-kit-wasm/assets/dsoffice.cjs", "libreoffice-kit-wasm/assets/dsoffice.wasm", "libreoffice-kit-wasm/assets/dsoffice.data.js.metadata"} {
		write(rel, []byte("fixture"))
	}
	const dataFile = "libreoffice-kit-wasm/assets/dsoffice.data"
	if err := checkRuntimeLayout(dir); err == nil || !strings.Contains(err.Error(), "dsoffice.data") {
		t.Fatalf("missing data was accepted: %v", err)
	}
	write(dataFile, nil)
	if err := checkRuntimeLayout(dir); err == nil {
		t.Fatal("accepted empty data")
	}
	write(dataFile, []byte("fixture"))
	if err := checkRuntimeLayout(dir); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := Install(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "Node.js") {
		t.Fatalf("wrong missing-node diagnosis: %v", err)
	}
	// The converter dispatches to the sibling worker; index.js alone is not usable.
	if err := os.Remove(filepath.Join(base, filepath.FromSlash(workerFile))); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "worker.js") || !strings.Contains(err.Error(), "move it aside") {
		t.Fatalf("wrong missing-worker install diagnosis: %v", err)
	}
	write(workerFile, nil)
	if _, err := OpenDefault(); err == nil || !strings.Contains(err.Error(), "worker.js") {
		t.Fatalf("wrong empty-worker availability diagnosis: %v", err)
	}
	write(workerFile, []byte("fixture"))
	write("libreoffice-kit/package.json", pkg("libreoffice-kit", "0.2.3"))
	if err := checkRuntimeLayout(dir); err == nil {
		t.Fatal("accepted a mismatched pinned version")
	}
}
