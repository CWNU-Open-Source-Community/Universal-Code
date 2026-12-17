//go:build windows

package packagede2e

import (
	"fmt"
	"os/exec"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/subprocess"
	"golang.org/x/sys/windows"
)

func configurePackagedE2EProcess(command *exec.Cmd) {
	if command != nil {
		subprocess.ConfigureBackground(command)
	}
}

func securityOSVersion() string {
	version := windows.RtlGetVersion()
	if version == nil {
		return "windows-unknown"
	}
	return fmt.Sprintf("%d.%d.%d", version.MajorVersion, version.MinorVersion,
		version.BuildNumber)
}
