//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/app"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/identitymigration/homepath"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/officetools"
)

func TestWizardDirectories(t *testing.T) {
	root := t.TempDir()
	t.Setenv("USERPROFILE", root)
	t.Setenv("HOME", root)
	t.Setenv("UNIVERSAL_CODE_HOME", "")
	t.Setenv("CYBERAGENT_HOME", "")
	t.Setenv("UNIVERSAL_CODE_OFFICE_RUNTIME", "")
	if err := os.Mkdir(filepath.Join(root, "Documents"), 0700); err != nil {
		t.Fatal(err)
	}
	invoke := func(op string, want int, lines ...string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "options.txt")
		if len(lines) > 0 {
			if err := os.WriteFile(path, []byte("\ufeff"+strings.Join(lines, "\r\n")+"\r\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if got := run([]string{op, path}); got != want {
			t.Fatalf("%s returned %d, want %d", op, got, want)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimPrefix(string(raw), "\ufeff")
	}
	first := strings.Split(invoke("inspect", 0), "\r\n")
	home := filepath.Join(root, ".universal-code")
	if len(first) != 4 || first[1] != home || first[2] != "automatic" {
		t.Fatalf("unexpected defaults: %q", first)
	}
	install := filepath.Join(root, "App")
	data := filepath.Join(root, "应用 数据")
	work := filepath.Join(root, "新建工作区")
	invoke("check", 15, install, work, first[0], "", filepath.Join(work, "Data"), home)
	invoke("check", 16, install, work, "stale-choice", "", data, home)
	invoke("check", 0, install, work, first[0], "", data, home)
	for _, path := range []string{home, work, data, filepath.Join(root, ".universal-code-location.json")} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("preflight created %q", path)
		}
	}
	invoke("apply", 0, install, work, first[0], "", data, home)
	savedWork, err := filepath.EvalSymlinks(work)
	if err != nil {
		t.Fatal(err)
	}
	if got := invoke("inspect", 0); got != savedWork+"\r\n"+data+"\r\nautomatic\r\n" {
		t.Fatal("wrong saved paths", got)
	}
	if got, err := app.PrepareHome(t.Context()); err != nil || got != data {
		t.Fatal("startup", got, err)
	}
	if got, err := officetools.DefaultDirectory(); err != nil || got != filepath.Join(data, "office", "0.2.4") {
		t.Fatal("office", got, err)
	}
	next := filepath.Join(root, "new")
	invoke("apply", 0, install, next, savedWork, install, data, data)
	savedNext, err := filepath.EvalSymlinks(next)
	if err != nil {
		t.Fatal(err)
	}
	if got := invoke("inspect", 0); got != savedNext+"\r\n"+data+"\r\nautomatic\r\n" {
		t.Fatal("workspace change moved profile", got)
	}
	invoke("check", 16, install, filepath.Join(root, "other"), work, install, data, data)
	if err := os.Rename(data, data+".offline"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.PrepareHome(t.Context()); !errors.Is(err, homepath.ErrUnavailable) {
		t.Fatal("unavailable drive was ignored", err)
	}
	if _, err := os.Stat(home); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("created fallback home")
	}
	t.Setenv("UNIVERSAL_CODE_HOME", data+".offline")
	if got := invoke("inspect", 0); !strings.HasSuffix(got, "\r\nmanaged\r\n") {
		t.Fatal("override ignored")
	}
	invoke("check", 26, install, next, next, install, home, data+".offline")
}
