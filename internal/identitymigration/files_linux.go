package identitymigration

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func openExclusive(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	var info unix.Stat_t
	err = unix.Fstat(int(f.Fd()), &info)
	if err != nil || info.Nlink != 1 || info.Mode&unix.S_IFMT != unix.S_IFREG {
		f.Close()
		return nil, errors.Join(errors.New("expected an unlinked file"), err)
	}
	// SQLite uses advisory record locks on the database and shared-memory
	// files. A nonblocking whole-file lock conflicts with any active holder.
	lock := unix.Flock_t{Type: unix.F_WRLCK, Whence: 0, Start: 0, Len: 0}
	if err := unix.FcntlFlock(f.Fd(), unix.F_OFD_SETLK, &lock); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func moveNew(source, destination string) error {
	return unix.Renameat2(unix.AT_FDCWD, source, unix.AT_FDCWD, destination, unix.RENAME_NOREPLACE)
}
