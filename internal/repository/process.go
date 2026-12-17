package repository

import (
	"context"
	"os/exec"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/subprocess"
)

func repositoryCommandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	return subprocess.CommandContext(ctx, name, args...)
}
