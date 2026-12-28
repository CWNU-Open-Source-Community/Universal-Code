package officetools

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/subprocess"
)

//go:embed runtime/package.json
var manifest []byte

//go:embed runtime/package-lock.json
var packageLock []byte

// Install fetches the pinned optional engine only on explicit request. A failed
// or interrupted install never replaces an existing installation.
func Install(ctx context.Context, log io.Writer) (string, error) {
	dir, err := DefaultDirectory()
	if err != nil {
		return "", err
	}
	// Never overwrite or remove a pre-existing operator path. A complete layout
	// needs Node for conversion but does not need npm or another download.
	if _, statErr := os.Lstat(dir); statErr == nil {
		if err := checkRuntimeLayout(dir); err != nil {
			return "", fmt.Errorf("Office runtime path already exists and is incomplete; move it aside or choose a new UNIVERSAL_CODE_OFFICE_RUNTIME path before installing: %w", err)
		}
		if _, err := officeNode(); err != nil {
			return "", err
		}
		return dir, nil
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return "", statErr
	}
	node, err := exec.LookPath("node")
	if err != nil || !filepath.IsAbs(node) {
		return "", errors.New("Office requires Node.js 22.19 or newer with npm")
	}
	npm, err := exec.LookPath("npm")
	if err != nil || !filepath.IsAbs(npm) {
		return "", errors.New("Office installation requires npm")
	}
	npm, err = filepath.EvalSymlinks(npm)
	if err != nil {
		return "", err
	}
	if filepath.Base(npm) != "npm-cli.js" {
		npm = filepath.Join(filepath.Dir(npm), "node_modules", "npm", "bin", "npm-cli.js")
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dir), ".office-install-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	for name, data := range map[string][]byte{"package.json": manifest, "package-lock.json": packageLock} {
		if err := os.WriteFile(filepath.Join(stage, name), data, 0600); err != nil {
			return "", err
		}
	}
	cmd := subprocess.CommandContext(ctx, node, npm, "ci", "--ignore-scripts", "--omit=optional", "--engine-strict", "--no-audit", "--no-fund")
	cmd.Dir, cmd.Stdout, cmd.Stderr, cmd.Env = stage, log, log, cleanNodeEnvironment()
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("install Office runtime: %w", err)
	}
	if err := checkRuntimeLayout(stage); err != nil {
		return "", fmt.Errorf("Office installation produced an incomplete runtime: %w", err)
	}
	if err := os.Rename(stage, dir); err != nil {
		if _, concurrent := OpenDefault(); concurrent != nil {
			return "", err
		}
	}
	return dir, nil
}
