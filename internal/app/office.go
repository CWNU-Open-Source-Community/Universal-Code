package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/officetools"
)

func (a *App) officeCommand(ctx context.Context, args []string) error {
	if len(args) != 1 || args[0] != "install" {
		return errors.New("usage: universal-code office install")
	}
	dir, err := officetools.Install(ctx, a.out)
	if err == nil {
		fmt.Fprintln(a.out, "Office runtime installed:", dir)
	}
	return err
}
