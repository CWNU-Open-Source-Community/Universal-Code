//go:build !windows

package identitymigration

import (
	"fmt"
	"os"
	"syscall"
)

func linked(info os.FileInfo) bool     { return info.Mode()&os.ModeSymlink != 0 }
func localVolume(string) bool          { return true }
func restrictProfile(dir string) error { return os.Chmod(dir, 0700) }
func directoryIdentity(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.IsDir() {
		return "", ErrUnsafeLocation
	}
	return fmt.Sprintf("%x-%x", st.Dev, st.Ino), nil
}
