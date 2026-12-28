package officetools

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// The Node files reached by the published 0.2.4 worker's static imports,
// including conditional ESM entries and deep imports such as xmlchars/xml/1.0/ed5.
// The npm lock supplies the versions and dependency edges; optional native and
// browser-only entry points aren't required. Update this inventory with the lock.
//
//go:embed runtime/module-layout.json
var moduleLayout []byte

type moduleMetadata struct {
	Main    string          `json:"main,omitempty"`
	Type    string          `json:"type,omitempty"`
	Exports json.RawMessage `json:"exports,omitempty"`
}

type pinnedModule struct {
	moduleMetadata
	Files []string `json:"files"`
}

type lockedPackage struct {
	Version      string
	Dependencies map[string]string
}

var loadModuleLayout = sync.OnceValues(func() (map[string]pinnedModule, error) {
	var entries map[string]pinnedModule
	err := json.Unmarshal(moduleLayout, &entries)
	return entries, err
})

var loadLockedPackages = sync.OnceValues(func() (map[string]lockedPackage, error) {
	var lock struct{ Packages map[string]lockedPackage }
	err := json.Unmarshal(packageLock, &lock)
	return lock.Packages, err
})

type runtimeManifest struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	moduleMetadata
}

func readPackageManifest(dir string, out *runtimeManifest) error {
	path := filepath.Join(dir, "package.json")
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	const maxManifest = 128 << 10
	if !info.Mode().IsRegular() || info.Size() > maxManifest {
		return fmt.Errorf("invalid Office package manifest: %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxManifest+1))
	if err != nil {
		return err
	}
	// Node treats manifest keys as case-sensitive; decoding directly into a Go
	// struct would, for example, accept "MAIN" for a missing "main".
	var fields map[string]json.RawMessage
	if len(data) > maxManifest || json.Unmarshal(data, &fields) != nil {
		return fmt.Errorf("invalid Office package manifest: %s", path)
	}
	for key, dest := range map[string]*string{"name": &out.Name, "version": &out.Version, "main": &out.Main, "type": &out.Type} {
		if raw, ok := fields[key]; ok && json.Unmarshal(raw, dest) != nil {
			return fmt.Errorf("invalid Office manifest field %s in %s", key, path)
		}
	}
	out.Exports = fields["exports"]
	return nil
}

func requireRuntimeFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return fmt.Errorf("Office runtime file is empty or not a regular file: %s", path)
	}
	return nil
}

// Conditional exports are ordered: a new default before "node" can select
// another file. Ignore formatting, but not condition order. Subpath exports
// unrelated to the worker (e.g. the rest of @swc/helpers) are immaterial.
func sameExport(a, b json.RawMessage) bool {
	var x, y bytes.Buffer
	return json.Compact(&x, a) == nil && json.Compact(&y, b) == nil && bytes.Equal(x.Bytes(), y.Bytes())
}

func matchesExports(want, got json.RawMessage) bool {
	if len(want) == 0 || len(got) == 0 {
		return len(want) == len(got)
	}
	var expected, actual map[string]json.RawMessage
	if json.Unmarshal(want, &expected) != nil {
		return false
	}
	for key := range expected {
		if !strings.HasPrefix(key, ".") {
			return sameExport(want, got)
		}
	}
	if json.Unmarshal(got, &actual) != nil {
		return false
	}
	for key := range actual {
		if !strings.HasPrefix(key, ".") {
			return false
		}
	}
	for key, target := range expected {
		if !sameExport(target, actual[key]) {
			return false
		}
	}
	return true
}

// Search npm's package-local and hoisted node_modules directories, but never
// satisfy a self-contained staged installation from its parent or NODE_PATH.
func findRuntimeModule(root, from, name string) (string, error) {
	for dir := from; ; dir = filepath.Dir(dir) {
		if filepath.Base(dir) != "node_modules" {
			path := filepath.Join(dir, "node_modules", filepath.FromSlash(name))
			_, err := os.Lstat(path)
			if err == nil {
				resolved, err := filepath.EvalSymlinks(path)
				if err != nil {
					return "", err
				}
				rel, err := filepath.Rel(root, resolved)
				if err != nil || !filepath.IsLocal(rel) {
					return "", fmt.Errorf("Office module outside runtime: %s", path)
				}
				return resolved, nil
			}
			if !errors.Is(err, os.ErrNotExist) {
				return "", err
			}
		}
		if dir == root || dir == filepath.Dir(dir) {
			break
		}
	}
	return "", fmt.Errorf("missing required Office module %s from %s", name, from)
}

func checkRuntimeLayout(dir string) error {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	layout, err := loadModuleLayout()
	if err != nil {
		return err
	}
	lock, err := loadLockedPackages()
	if err != nil {
		return err
	}
	checked := map[string]bool{}
	var walk func(string, string) error
	walk = func(parent, name string) error {
		dep, ok := lock["node_modules/"+name]
		spec, hasLayout := layout[name]
		if !ok || !hasLayout || len(spec.Files) == 0 {
			return fmt.Errorf("no pinned Office layout for %s", name)
		}
		p, err := findRuntimeModule(root, parent, name)
		if err != nil {
			return err
		}
		// Cache by expected identity as well as path when npm scopes share a package.
		key := p + "\x00" + name
		if checked[key] {
			return nil
		}
		var manifest runtimeManifest
		if err := readPackageManifest(p, &manifest); err != nil {
			return err
		}
		if manifest.Name != name || manifest.Version != dep.Version {
			return fmt.Errorf("expected %s %s in %s", name, dep.Version, p)
		}
		if manifest.Main != spec.Main || manifest.Type != spec.Type || !matchesExports(spec.Exports, manifest.Exports) {
			return fmt.Errorf("unexpected Office module entry point in %s", filepath.Join(p, "package.json"))
		}
		for _, file := range spec.Files {
			if err := requireRuntimeFile(filepath.Join(p, filepath.FromSlash(file))); err != nil {
				return err
			}
		}
		checked[key] = true
		for _, child := range slices.Sorted(maps.Keys(dep.Dependencies)) {
			if err := walk(p, child); err != nil {
				return err
			}
		}
		return nil
	}
	// Both top-level imports in office.mjs resolve against the runtime root.
	for _, name := range slices.Sorted(maps.Keys(lock[""].Dependencies)) {
		if err := walk(root, name); err != nil {
			return err
		}
	}
	return nil
}
