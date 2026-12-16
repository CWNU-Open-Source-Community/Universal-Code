package desktop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/identitymigration"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/identitymigration/homepath"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspace"
)

type StorageSettings struct {
	profile   identitymigration.Profile
	work      workspace.ProjectlessManager
	pick      func(context.Context, string) (string, error)
	open      func(string) error
	mu        sync.Mutex
	selection *pendingWorkspaceDirectory
	failed    bool
}

func (c *ControlPlane) StorageSettings(profile identitymigration.Profile, picker func(context.Context, string) (string, error), open func(string) error, failed bool) *StorageSettings {
	return &StorageSettings{profile: profile, work: workspace.ProjectlessManager{Store: c.stateStore}, pick: picker, open: open, failed: failed}
}

type StorageLocations struct {
	Directory string `json:"directory"`
	Managed   bool   `json:"managed"`
	Pending   string `json:"pending"`
	Failed    bool   `json:"failed"`
}

func locationError(err error) error {
	msg := "storage_unavailable"
	switch {
	case errors.Is(err, identitymigration.ErrNonempty):
		msg = "storage_not_empty"
	case errors.Is(err, identitymigration.ErrLocationOverlap):
		msg = "storage_overlap"
	case errors.Is(err, identitymigration.ErrChanged):
		msg = "storage_changed"
	case errors.Is(err, identitymigration.ErrUnsafeLocation):
		msg = "storage_invalid"
	case errors.Is(err, identitymigration.ErrManagedHome):
		msg = "storage_managed"
	}
	return apperror.New(apperror.CodeFailedPrecondition, msg)
}

func (b *DesktopBridge) storageContext() (context.Context, error) {
	if b == nil || !b.bootstrap.ProjectlessWorkspacesEnabled || b.storage == nil || b.storage.pick == nil || b.storage.open == nil {
		return nil, apperror.New(apperror.CodeNotFound, "storage_unavailable")
	}
	return b.lifecycleContext()
}

func (b *DesktopBridge) GetStorageLocations() (StorageLocations, error) {
	if _, err := b.storageContext(); err != nil {
		return StorageLocations{}, err
	}
	s := b.storage
	s.mu.Lock()
	defer s.mu.Unlock()
	info := StorageLocations{Directory: s.profile.Home, Managed: strings.TrimSpace(os.Getenv("UNIVERSAL_CODE_HOME")) != ""}
	if !info.Managed {
		loc, err := homepath.Load(s.profile.UserRoot)
		if err != nil {
			return StorageLocations{}, locationError(err)
		}
		info.Pending = loc.Pending
		info.Failed = s.failed && loc.Pending != ""
	}
	return info, nil
}

// The renderer receives a short-lived, single-use handle, never authority to
// provide a filesystem path. Changing the folder after selection invalidates it.
func (b *DesktopBridge) ChooseApplicationDirectory() (WorkspaceDirectorySelectionResult, error) {
	ctx, err := b.storageContext()
	if err != nil {
		return WorkspaceDirectorySelectionResult{}, err
	}
	if !b.dialogActive.CompareAndSwap(false, true) {
		return WorkspaceDirectorySelectionResult{}, apperror.New(apperror.CodeResourceExhausted, "another dialog is open")
	}
	defer b.dialogActive.Store(false)
	s := b.storage
	s.mu.Lock()
	s.selection = nil
	s.mu.Unlock()
	if strings.TrimSpace(os.Getenv("UNIVERSAL_CODE_HOME")) != "" {
		return WorkspaceDirectorySelectionResult{}, locationError(identitymigration.ErrManagedHome)
	}
	dir, err := s.pick(ctx, "data")
	if err != nil || ctx.Err() != nil {
		return WorkspaceDirectorySelectionResult{}, locationError(err)
	}
	if dir == "" {
		return WorkspaceDirectorySelectionResult{Status: "cancelled"}, nil
	}
	current, err := s.work.Directory(ctx)
	if err != nil {
		return WorkspaceDirectorySelectionResult{}, locationError(err)
	}
	if err := s.profile.CheckDestination(dir, current.DirectoryPath); err != nil {
		return WorkspaceDirectorySelectionResult{}, locationError(err)
	}
	if err := s.profile.CheckRegisteredWorkspaces(ctx, dir); err != nil {
		return WorkspaceDirectorySelectionResult{}, locationError(err)
	}
	info, err := workspaceDirectoryIdentity(dir)
	if err != nil {
		return WorkspaceDirectorySelectionResult{}, locationError(err)
	}
	var bytes [32]byte
	rand.Read(bytes[:])
	choice := WorkspaceDirectorySelection{Handle: hex.EncodeToString(bytes[:]), DirectoryPath: dir}
	s.mu.Lock()
	s.selection = &pendingWorkspaceDirectory{selection: choice, info: info, expires: time.Now().Add(10 * time.Minute)}
	s.mu.Unlock()
	return WorkspaceDirectorySelectionResult{Status: "selected", Selection: &choice}, nil
}

func (b *DesktopBridge) ScheduleDataMigration(handle string) error {
	ctx, err := b.storageContext()
	if err != nil {
		return err
	}
	s := b.storage
	s.mu.Lock()
	defer s.mu.Unlock()
	pending := s.selection
	if pending == nil || handle != pending.selection.Handle || time.Now().After(pending.expires) {
		return locationError(identitymigration.ErrChanged)
	}
	s.selection = nil
	dir := pending.selection.DirectoryPath
	info, err := workspaceDirectoryIdentity(dir)
	if err != nil || !os.SameFile(info, pending.info) {
		return locationError(identitymigration.ErrChanged)
	}
	current, err := s.work.Directory(ctx)
	if err != nil {
		return locationError(err)
	}
	if err = s.profile.Schedule(ctx, dir, current.DirectoryPath); err != nil {
		return locationError(err)
	}
	s.failed = false
	return nil
}

func (b *DesktopBridge) CancelDataMigration() error {
	ctx, err := b.storageContext()
	if err != nil {
		return err
	}
	s := b.storage
	s.mu.Lock()
	defer s.mu.Unlock()
	s.selection = nil
	if err := s.profile.Schedule(ctx, "", ""); err != nil {
		return locationError(err)
	}
	s.failed = false
	return nil
}

func (b *DesktopBridge) ResetProjectlessDirectory() (workspace.ProjectlessDirectory, error) {
	ctx, err := b.storageContext()
	if err != nil {
		return workspace.ProjectlessDirectory{}, err
	}
	s := b.storage
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, err := workspace.DefaultProjectlessDirectory()
	if err != nil {
		return workspace.ProjectlessDirectory{}, locationError(err)
	}
	if err := s.profile.CheckWorkspace(dir); err != nil {
		return workspace.ProjectlessDirectory{}, locationError(err)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return workspace.ProjectlessDirectory{}, locationError(err)
	}
	return s.work.SetDirectory(ctx, dir)
}

func (b *DesktopBridge) OpenStorageDirectory(kind string) error {
	ctx, err := b.storageContext()
	if err != nil {
		return err
	}
	s := b.storage
	var path string
	switch kind {
	case "data":
		path = s.profile.Home
	case "workspace":
		current, err := s.work.Directory(ctx)
		if err != nil {
			return locationError(err)
		}
		path = current.DirectoryPath
		if err := s.profile.CheckWorkspace(path); err != nil {
			return locationError(err)
		}
		if err := os.MkdirAll(path, 0700); err != nil {
			return locationError(err)
		}
	default:
		return apperror.New(apperror.CodeInvalidArgument, "storage_invalid")
	}
	path, err = identitymigration.LocalFolder(path)
	if err != nil {
		return locationError(err)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return locationError(err)
	}
	if err = s.open(path); err != nil {
		return locationError(err)
	}
	return nil
}
