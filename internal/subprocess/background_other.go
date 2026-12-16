//go:build !windows

package subprocess

import "os/exec"

func ConfigureBackground(*exec.Cmd) {}
