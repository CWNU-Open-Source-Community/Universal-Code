//go:build windows

package credential

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const previousPrefix = "CyberAgentWorkbench/provider/"

// Migrate copies owned entries before publishing the migrated Home. Runtime
// credential access never searches the retired namespace.
func Migrate(ctx context.Context, session, newSession string, keepCurrent KeepCurrent, publish func(Store) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	filter, err := windows.UTF16PtrFromString(previousPrefix + "*")
	if err != nil {
		return err
	}
	var count uint32
	var entries **windowsCredential
	ok, _, callErr := advapi32.NewProc("CredEnumerateW").Call(uintptr(unsafe.Pointer(filter)), 0,
		uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&entries)))
	runtime.KeepAlive(filter)
	if ok == 0 {
		if errors.Is(callErr, errorNotFound) {
			return publish(NewSystemStore())
		}
		return windowsCallError("CredEnumerateW", callErr)
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(entries)))
	var names []string
	for _, entry := range unsafe.Slice(entries, count) {
		if entry.Type == credentialTypeGeneric {
			name, owned := strings.CutPrefix(windows.UTF16PtrToString(entry.TargetName), previousPrefix)
			if owned && ValidName(name) {
				names = append(names, name)
			}
		}
	}
	return migrate(ctx, windowsStore{prefix: previousPrefix}, NewSystemStore(), names, session, newSession, keepCurrent, publish)
}
