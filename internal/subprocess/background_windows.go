package subprocess

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// ConfigureBackground suppresses console creation without replacing the
// caller's process group, token, handle list or suspended-start policy.
func ConfigureBackground(cmd *exec.Cmd) {
	var attr syscall.SysProcAttr
	if cmd.SysProcAttr != nil {
		attr = *cmd.SysProcAttr
	}
	attr.CreationFlags |= windows.CREATE_NO_WINDOW
	attr.HideWindow = true
	cmd.SysProcAttr = &attr
}
