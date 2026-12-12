//go:build !windows && !linux

package terminal

func AvailableShells() []ShellInfo { return []ShellInfo{} }
