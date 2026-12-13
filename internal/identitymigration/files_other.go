//go:build !linux && !windows

package identitymigration

import (
	"errors"
	"os"
)

func openExclusive(string) (*os.File, error) { return nil, errors.ErrUnsupported }
func moveNew(string, string) error           { return errors.ErrUnsupported }
