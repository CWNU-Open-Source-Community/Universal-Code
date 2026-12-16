package subprocess

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

func TestBackgroundKeepsProcessPolicy(t *testing.T) {
	original := &syscall.SysProcAttr{
		CreationFlags:    windows.CREATE_SUSPENDED | windows.CREATE_NEW_PROCESS_GROUP,
		NoInheritHandles: true,
	}
	cmd := &exec.Cmd{SysProcAttr: original}
	ConfigureBackground(cmd)
	ConfigureBackground(cmd)
	got := cmd.SysProcAttr
	if got == original || original.HideWindow || !got.HideWindow || !got.NoInheritHandles ||
		got.CreationFlags != windows.CREATE_NO_WINDOW|windows.CREATE_SUSPENDED|windows.CREATE_NEW_PROCESS_GROUP {
		t.Fatalf("unexpected process attributes: %+v", got)
	}
}

func TestBackgroundReturnsOutputErrorsAndCancellation(t *testing.T) {
	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	cmd := CommandContext(t.Context(), shell, "/d", "/c", "echo output & echo problem 1>&2 & exit /b 7")
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.HideWindow || cmd.SysProcAttr.CreationFlags&windows.CREATE_NO_WINDOW == 0 {
		t.Fatalf("visible console: %+v", cmd.SysProcAttr)
	}
	out, err := cmd.Output()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 7 {
		t.Fatalf("expected exit code 7: %v", err)
	}
	if strings.TrimSpace(string(out)) != "output" || strings.TrimSpace(string(exit.Stderr)) != "problem" {
		t.Fatalf("stdout=%q stderr=%q", out, exit.Stderr)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := CommandContext(ctx, shell, "/d", "/c", "exit /b 0").Run(); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled command: %v", err)
	}
}
