package projectprep

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/rootfs"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspaceidentity"
)

// ErrTargetNotDirectory identifies an absent target or a regular file.
// A missing workspace, denied access and link indirection remain distinct.
var ErrTargetNotDirectory = errors.New("preparation target must be an existing directory")

// CheckTargetDirectory applies Detect's directory checks without inspecting
// manifests or selecting a test command for an already configured project.
func CheckTargetDirectory(workspaceRoot, target string) error {
	root, err := openTargetRoot(workspaceRoot, target)
	if err != nil {
		return err
	}
	return root.Close()
}

func openTargetRoot(workspaceRoot, target string) (*rootfs.ExactRoot, error) {
	if err := (workspaceidentity.PathPolicy{}).Check(target); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(workspaceRoot) {
		return nil, errors.New("preparation requires an absolute workspace root")
	}
	root, err := rootfs.OpenExactRoot(workspaceRoot)
	if err != nil {
		return nil, errors.New("preparation workspace is unavailable")
	}
	// Check ancestors before children. A link followed by a missing component
	// is still indirection, not a correctable missing directory.
	current := ""
	for component := range strings.SplitSeq(target, "/") {
		if component == "." {
			continue
		}
		current = path.Join(current, component)
		info, err := root.Lstat(filepath.FromSlash(current))
		if errors.Is(err, fs.ErrNotExist) || (err == nil && info.Mode().IsRegular()) {
			root.Close()
			return nil, ErrTargetNotDirectory
		}
		if err != nil || !info.IsDir() || info.Mode()&fs.ModeSymlink != 0 {
			root.Close()
			return nil, errors.New("preparation target must be an existing directory without symlink indirection")
		}
	}
	return root, nil
}

// Detect reads one explicit directory. It does not scan dependencies or execute
// package-manager probes, and the rooted filesystem keeps reads inside the workspace.
func Detect(ctx context.Context, workspaceRoot, target string) (Plan, error) {
	return detect(ctx, workspaceRoot, target, false)
}

// DetectForTest requires a complete inspection. A partial inventory is useful
// in the preparation UI, but cannot establish that a runnable test is absent.
func DetectForTest(ctx context.Context, workspaceRoot, target string) (Plan, error) {
	return detect(ctx, workspaceRoot, target, true)
}

func detect(ctx context.Context, workspaceRoot, target string, requireReadable bool) (Plan, error) {
	if target == "" {
		target = "."
	}
	plan := Plan{Version: ProtocolVersion, Target: target, Lockfiles: []File{}, Sources: []string{}, Packages: []Package{}, Issues: []string{}}
	if err := ctx.Err(); err != nil {
		return plan, err
	}
	root, err := openTargetRoot(workspaceRoot, target)
	if err != nil {
		return plan, err
	}
	defer root.Close()
	reader := fileReader{ctx: ctx, root: root, target: target}
	known := []string{"package.json", "package-lock.json", "npm-shrinkwrap.json", "pnpm-lock.yaml", "yarn.lock", "bun.lock", "bun.lockb", "go.mod", "go.sum", "go.work", "Cargo.toml", "Cargo.lock", "pyproject.toml", "pylock.toml", "requirements.txt", "poetry.lock", "uv.lock", "Pipfile", "Pipfile.lock", "deno.json", "deno.jsonc", "composer.json", "composer.lock", "Gemfile", "Gemfile.lock", ".npmrc", ".nvmrc", ".node-version", ".tool-versions"}
	files := make(map[string]sourceFile)
	for _, name := range known {
		value, found, err := reader.read(name)
		if err != nil {
			if ctx.Err() != nil {
				return plan, ctx.Err()
			}
			if requireReadable {
				return plan, errors.New("project test discovery could not safely inspect workspace manifests")
			}
			plan.Issues = append(plan.Issues, fmt.Sprintf("%s: %s", path.Join(target, name), err))
			continue
		}
		if found {
			files[name] = value
		}
	}
	_, npm := files["package.json"]
	_, goModule := files["go.mod"]
	_, cargo := files["Cargo.toml"]
	_, pythonManifest := files["pyproject.toml"]
	_, pythonLock := files["pylock.toml"]
	python := pythonManifest || pythonLock
	if (npm && goModule) || ((npm || goModule || cargo) && python) {
		plan.Issues = append(plan.Issues, "Multiple dependency toolchains are present; select a directory with one dependency toolchain")
	} else if npm {
		if bunSelected(reader, files) {
			plan = detectBun(plan, reader, files)
		} else if selectsYarn(files) {
			plan = detectYarn(plan, files)
		} else if pnpmRoot, selected, findErr := findPNPMRoot(reader, files); selected || findErr != nil {
			if findErr != nil {
				plan.Issues = append(plan.Issues, findErr.Error())
			}
			plan = detectPNPM(plan, reader, files, pnpmRoot)
			if err := ctx.Err(); err != nil {
				return plan, err
			}
		} else {
			plan = detectNPMProject(plan, reader, files)
		}
	} else if goModule {
		plan = detectGo(plan, files)
	} else if cargo {
		plan = detectCargo(plan, reader, files)
	} else if python {
		plan = detectPython(plan, files)
	} else {
		for _, candidate := range []struct{ name, ecosystem, toolchain string }{
			{"requirements.txt", "python", "pip"}, {"Pipfile", "python", "pipenv"}, {"deno.json", "deno", "deno"}, {"deno.jsonc", "deno", "deno"}, {"composer.json", "php", "composer"}, {"Gemfile", "ruby", "bundler"},
		} {
			if file, found := files[candidate.name]; found {
				plan.Ecosystem, plan.Toolchain, plan.Manifest = candidate.ecosystem, candidate.toolchain, file.File
				plan.Issues = append(plan.Issues, "Dependency preparation for "+candidate.toolchain+" is not supported; configure an explicitly reviewed sandbox command")
				break
			}
		}
		if plan.Ecosystem == "" {
			plan.Issues = append(plan.Issues, "No supported package.json, go.mod, Cargo.toml, pyproject.toml or pylock.toml was found in the selected directory")
		}
		for name, file := range files {
			if strings.Contains(name, "lock") || name == "go.sum" {
				plan.Lockfiles = append(plan.Lockfiles, file.File)
			}
		}
	}
	if npm || goModule {
		for _, name := range []string{"Cargo.toml", "pyproject.toml", "pylock.toml", "requirements.txt", "Pipfile", "deno.json", "deno.jsonc", "composer.json", "Gemfile"} {
			if file, found := files[name]; found {
				plan.Lockfiles = append(plan.Lockfiles, file.File)
				plan.Issues = append(plan.Issues, name+" declares another dependency toolchain in this directory; select a standalone project or configure an explicitly reviewed sandbox command")
			}
		}
	}
	if (plan.Ecosystem == "pnpm" || plan.WorkspaceRoot != "") && len(plan.Lockfiles) > 63 {
		plan.Issues = append(plan.Issues, plan.Ecosystem+" preparation supports at most 64 bound manifest/configuration files")
		plan.Lockfiles = plan.Lockfiles[:63]
	}
	sort.Slice(plan.Lockfiles, func(i, j int) bool { return plan.Lockfiles[i].Path < plan.Lockfiles[j].Path })
	sort.Strings(plan.Sources)
	sort.Slice(plan.Packages, func(i, j int) bool { return plan.Packages[i].ID < plan.Packages[j].ID })
	plan.seal()
	return plan, nil
}

type sourceFile struct {
	File
	raw []byte
}
type fileReader struct {
	ctx    context.Context
	root   *rootfs.ExactRoot
	target string
}

func (r fileReader) read(name string) (sourceFile, bool, error) {
	if err := r.ctx.Err(); err != nil {
		return sourceFile{}, false, err
	}
	relative := path.Join(r.target, name)
	info, err := r.root.Lstat(filepath.FromSlash(relative))
	if errors.Is(err, fs.ErrNotExist) {
		return sourceFile{}, false, nil
	}
	if err != nil {
		return sourceFile{}, false, errors.New("file cannot be inspected")
	}
	if !info.Mode().IsRegular() || info.Mode()&fs.ModeSymlink != 0 {
		return sourceFile{}, false, errors.New("expected a regular file without symlink indirection")
	}
	if info.Size() > MaxFileBytes {
		return sourceFile{}, false, errors.New("file exceeds the preparation size limit")
	}
	file, err := r.root.Open(filepath.FromSlash(relative))
	if err != nil {
		return sourceFile{}, false, errors.New("file cannot be opened")
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return sourceFile{}, false, errors.New("file changed during open")
	}
	raw, err := io.ReadAll(io.LimitReader(file, MaxFileBytes+1))
	if err != nil || len(raw) > MaxFileBytes {
		return sourceFile{}, false, errors.New("file cannot be read within the preparation size limit")
	}
	after, err := r.root.Lstat(filepath.FromSlash(relative))
	if err != nil || !os.SameFile(info, after) || info.Size() != after.Size() || !info.ModTime().Equal(after.ModTime()) {
		return sourceFile{}, false, errors.New("file changed during preparation detection")
	}
	if !utf8.Valid(raw) || strings.ContainsRune(string(raw), 0) {
		return sourceFile{}, false, errors.New("expected UTF-8 content without NUL bytes")
	}
	sum := sha256.Sum256(raw)
	return sourceFile{File: File{Path: relative, SHA256: hex.EncodeToString(sum[:])}, raw: raw}, true, nil
}
