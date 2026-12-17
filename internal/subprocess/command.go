// Package subprocess starts non-interactive helpers for the desktop app.
// Interactive terminals and user-launched applications own their windows.
package subprocess

import (
	"context"
	"os/exec"
)

// CommandContext keeps os/exec's argument, I/O and cancellation semantics.
func CommandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	ConfigureBackground(cmd)
	return cmd
}
