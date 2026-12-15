package identitymigration

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

// Exercise the complete product schema and its triggers, including reopening
// the migrated store with the ordinary application migration ledger.
func TestUpgradeReopensApplicationStore(t *testing.T) {
	old, home := testPaths(t)
	ctx := t.Context()
	original, err := store.Open(filepath.Join(old, oldDatabase))
	if err != nil {
		t.Fatal(err)
	}
	defer original.Close()
	originalID := original.DataStoreID()
	key := strings.Repeat("a", 64)
	chat, _, err := original.ReserveProjectlessWorkspace(ctx, key, store.WorkspaceRecord{
		ID: "ws-chat-" + key[:32], Name: "chat-" + key[:32], CreatedAt: time.Now().UTC(),
		RootPath: filepath.Join(old, "chats", "chat-"+key[:32]),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := original.CompleteProjectlessWorkspace(ctx, key, chat); err != nil {
		t.Fatal(err)
	}
	if err := original.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := prepare(ctx, home, true, testKeys); err != nil {
		t.Fatal(err)
	}
	next, err := store.Open(filepath.Join(home, DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if next.DataStoreID() != originalID || originalID == "" {
		t.Fatal("Home migration changed the recovery namespace")
	}
	got, err := next.GetWorkspaceByID(ctx, chat.ID)
	if err != nil || got.RootPath != filepath.Join(home, "chats", chat.Name) {
		t.Fatalf("lost workspace on reopen: %+v %v", got, err)
	}
	recovered, replay, err := next.ReserveProjectlessWorkspace(ctx, key, chat)
	if err != nil || !replay || recovered != got {
		t.Fatalf("lost original reservation: %+v %v", recovered, err)
	}
}
