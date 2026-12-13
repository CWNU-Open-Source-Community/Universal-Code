//go:build windows

package sandbox

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// An old profile's SID, ACL snapshots and scratch identity cannot be rebound
// to the current profile. Only the previous runtime can recover that journal.
// Keep its existing lock until Close so the old runtime cannot race recovery.
func lockPreviousLocalOwners(currentRoot string) (windows.Handle, error) {
	blocked := fmt.Errorf("%w: previous Local Sandbox state is busy or incomplete. "+
		"Close all instances and use the previous version to restore permissions before upgrading",
		ErrLocalSandboxUnavailable)
	parent := filepath.Join(filepath.Dir(filepath.Dir(currentRoot)), "TraverseBoard")
	root := filepath.Join(parent, localOwnerDirectoryName)
	for _, path := range []string{parent, root} {
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return 0, nil
		} else if err != nil {
			return 0, blocked
		}
		pinned, err := pinLocalRoot(path)
		if err != nil {
			return 0, blocked
		}
		defer pinned.close()
	}
	directory, err := os.Open(root)
	if err != nil {
		return 0, blocked
	}
	defer directory.Close()
	lock, err := openLocalOwnerLock(filepath.Join(root, localOwnerLockName), windows.OPEN_EXISTING)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, blocked
	}
	// Never read, rewrite or delete old records. Even a partial write or a
	// leftover scratch directory needs the previous runtime's attention.
	names, readErr := directory.Readdirnames(2)
	if lock == 0 {
		if len(names) == 0 && errors.Is(readErr, io.EOF) {
			return 0, nil
		}
		return 0, blocked
	}
	if readErr != nil || len(names) != 1 || names[0] != localOwnerLockName {
		return 0, errors.Join(blocked, windows.CloseHandle(lock))
	}
	return lock, nil
}
