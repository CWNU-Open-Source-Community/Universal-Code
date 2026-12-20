package officetools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeModuleFixtures(t *testing.T, dir string) {
	t.Helper()
	layout, err := loadModuleLayout()
	if err != nil {
		t.Fatal(err)
	}
	lock, err := loadLockedPackages()
	if err != nil {
		t.Fatal(err)
	}
	for name, pkg := range layout {
		base := filepath.Join(dir, "node_modules", filepath.FromSlash(name))
		for _, rel := range pkg.Files {
			path := filepath.Join(base, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("fixture; must not execute"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		b, err := json.Marshal(runtimeManifest{name, lock["node_modules/"+name].Version, pkg.moduleMetadata})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(base, "package.json"), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOfficeModuleLayouts(t *testing.T) {
	root := t.TempDir()
	kit := filepath.Join(root, "node_modules", "@deepseek-ai", "libreoffice-kit")
	if err := os.MkdirAll(kit, 0700); err != nil {
		t.Fatal(err)
	}
	writeModuleFixtures(t, root)
	check := func(reason string) {
		t.Helper()
		err := checkRuntimeLayout(root)
		if reason == "" {
			if err != nil {
				t.Fatal(err)
			}
			return
		}
		if err == nil || !strings.Contains(err.Error(), reason) {
			t.Fatalf("wanted %q: %v", reason, err)
		}
	}
	check("")
	for _, rel := range []string{"fflate", "saxes/saxes.js", "fontkit/dist/module.mjs", "xmlchars/xml/1.0/ed5.js", "@swc/helpers/esm/_ts_decorate.js", "brotli/dec/decode.js", "restructure/src/Base.js", "pako"} {
		path := filepath.Join(root, "node_modules", filepath.FromSlash(rel))
		aside := filepath.Join(t.TempDir(), "saved")
		if err := os.Rename(path, aside); err != nil {
			t.Fatal(err)
		}
		check(filepath.Base(path))
		if err := os.Rename(aside, path); err != nil {
			t.Fatal(err)
		}
		check("")
	}
	// A closer broken copy shadows a good hoist. Restoring its actual entry
	// fixes it; moving the full hoist into the package is a valid nested layout.
	mods := filepath.Join(kit, "node_modules")
	if err := os.MkdirAll(mods, 0700); err != nil {
		t.Fatal(err)
	}
	hoist := filepath.Join(root, "node_modules", "saxes")
	nested := filepath.Join(mods, "saxes")
	if err := os.Rename(hoist, nested); err != nil {
		t.Fatal(err)
	}
	check("")
	manifest := filepath.Join(nested, "package.json")
	if err := os.WriteFile(manifest, []byte(`{"name":"saxes","version":"6.0.0","main":"other.js"}`), 0600); err != nil {
		t.Fatal(err)
	}
	check("entry point")
}

func TestOfficePinnedExportConditions(t *testing.T) {
	want := json.RawMessage(`{".":{"node":{"import":"./esm.mjs"},"default":"./browser.js"}}`)
	for _, tc := range []struct {
		got string
		ok  bool
	}{
		{`{".": { "node": { "import": "./esm.mjs" }, "default": "./browser.js" }, "./browser": "./browser.js"}`, true},
		{`{".":{"default":"./browser.js","node":{"import":"./esm.mjs"}}}`, false},
		{`{".":{"node":{"import":"./absent.mjs"},"default":"./browser.js"}}`, false},
		{`{"./browser":"./browser.js"}`, false},
	} {
		if got := matchesExports(want, json.RawMessage(tc.got)); got != tc.ok {
			t.Errorf("%s: got %v, want %v", tc.got, got, tc.ok)
		}
	}
}
