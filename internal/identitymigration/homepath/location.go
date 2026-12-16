package homepath

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// The selector lives outside the data it selects. A missing drive must not
// silently create a second empty profile or reopen a stale backup.
const selector = ".universal-code-location.json"
const marker = ".universal-code-location-id"

var ErrUnavailable = errors.New("selected application data directory is unavailable")

type Location struct {
	Directory string `json:"directory,omitempty"`
	ID        string `json:"id,omitempty"`
	Pending   string `json:"pending,omitempty"`
	PendingID string `json:"pending_id,omitempty"`
}

func (l Location) Home(root string) string {
	if l.Directory != "" {
		return l.Directory
	}
	return detected(root)
}

// Default is used for read-only lookups. Never return a different location if
// an explicit selection is damaged. Startup uses Load for the diagnostic.
func Default(root string) string {
	l, err := Load(root)
	if err != nil {
		return ""
	}
	return l.Home(root)
}

func readSmall(name string) ([]byte, error) {
	f, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !f.Mode().IsRegular() || f.Size() > 32768 {
		return nil, ErrUnavailable
	}
	return os.ReadFile(name)
}

func Load(root string) (Location, error) {
	data, err := readSmall(filepath.Join(root, selector))
	if errors.Is(err, os.ErrNotExist) {
		return Location{}, nil
	}
	var l *Location
	if err != nil || json.Unmarshal(data, &l) != nil || l == nil || (l.Pending == "") != (l.PendingID == "") ||
		(l.Pending != "" && !filepath.IsAbs(l.Pending)) || (l.Directory == "") != (l.ID == "") {
		return Location{}, ErrUnavailable
	}
	if l.Directory == "" {
		return *l, nil
	}
	if !filepath.IsAbs(l.Directory) || filepath.Clean(l.Directory) != l.Directory || len(l.ID) != 32 {
		return Location{}, ErrUnavailable
	}
	info, err := os.Lstat(l.Directory)
	if err != nil || !info.IsDir() {
		return Location{}, ErrUnavailable
	}
	id, err := readSmall(filepath.Join(l.Directory, marker))
	if err != nil || string(id) != l.ID {
		return Location{}, ErrUnavailable
	}
	db, err := os.Lstat(filepath.Join(l.Directory, DatabaseName))
	if err != nil || !db.Mode().IsRegular() || db.Size() == 0 {
		return Location{}, ErrUnavailable
	}
	return *l, nil
}

// Mark binds an unpublished database copy to its selector.
func Mark(staging string) (string, error) {
	var b [16]byte
	rand.Read(b[:])
	id := hex.EncodeToString(b[:])
	path := filepath.Join(staging, marker)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(id)
	return id, errors.Join(err, f.Sync(), f.Close())
}

func Save(root string, before, after Location) error {
	data, err := json.Marshal(after)
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(root, selector+".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(data)
	if err = errors.Join(err, temp.Sync(), temp.Close()); err != nil {
		return err
	}
	current, err := Load(root)
	if err != nil {
		return err
	}
	if current != before {
		return errors.New("storage settings changed during migration")
	}
	return os.Rename(temp.Name(), filepath.Join(root, selector))
}
