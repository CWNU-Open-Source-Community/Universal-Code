//go:build !windows

package application

import "github.com/CWNU-Open-Source-Community/Universal-Code/internal/runner"

func fixedOperatorNativeProcessSample(runner.CommandRuntimeJob) string { return "" }
