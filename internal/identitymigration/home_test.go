package identitymigration

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/credential"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/identitymigration/homepath"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/modelregistry"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/sqlitepath"
)

func testKeys(_ context.Context, _, _, _ string, publish func(credential.Store) error) error {
	return publish(credential.NewMemoryStore())
}

func TestPrepareRefusesUnsafeMigrationWithoutChangingSource(t *testing.T) {
	for _, tc := range []string{"busy", "busy-wal", "lock", "database-conflict", "home-conflict", "late-conflict", "new-wal", "corrupt", "session", "worktree", "linked-file", "linked-directory", "hardlink", "credential-failure", "cancelled"} {
		t.Run(tc, func(t *testing.T) {
			old, home := testPaths(t)
			path := filepath.Join(old, oldDatabase)
			db := database(t, path)
			query(t, db, "CREATE TABLE original (value TEXT); INSERT INTO original VALUES ('original')")
			busy := tc == "busy" || tc == "busy-wal"
			if tc == "busy-wal" {
				query(t, db, "PRAGMA journal_mode=WAL")
			}
			if !busy {
				if err := db.Close(); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			keys := testKeys
			switch tc {
			case "lock":
				write(t, filepath.Join(old, migrationLock), nil)
			case "database-conflict":
				write(t, filepath.Join(old, DatabaseName), []byte("new"))
			case "home-conflict":
				write(t, filepath.Join(home, "other"), []byte("target"))
			case "late-conflict":
				keys = func(ctx context.Context, a, b, stage string, publish func(credential.Store) error) error {
					write(t, filepath.Join(home, "other"), []byte("target"))
					return testKeys(ctx, a, b, stage, publish)
				}
			case "new-wal":
				write(t, filepath.Join(old, DatabaseName+"-wal"), []byte("new"))
			case "corrupt":
				write(t, path, []byte("not a SQLite file"))
			case "session":
				write(t, filepath.Join(old, "credentials", "chatgpt", "accounts.enc"), []byte("unreadable"))
			case "worktree":
				write(t, filepath.Join(old, "worktrees", "mine", ".git"), []byte("gitdir: elsewhere"))
			case "linked-file":
				if err := os.Symlink(path, filepath.Join(old, oldDatabase+"-wal")); err != nil {
					if runtime.GOOS != "windows" {
						t.Fatal(err)
					}
					if err := os.Link(path, filepath.Join(old, oldDatabase+"-wal")); err != nil {
						t.Fatal(err)
					}
				}
			case "linked-directory":
				target, link := t.TempDir(), filepath.Join(old, "webview2")
				if err := os.Symlink(target, link); err != nil {
					if runtime.GOOS != "windows" {
						t.Fatal(err)
					}
					cmd := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
					if output, err := exec.Command(cmd, "/d", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
						t.Fatalf("create Windows junction: %v %s", err, output)
					}
				}
			case "hardlink":
				if err := os.Link(path, filepath.Join(t.TempDir(), "linked")); err != nil {
					t.Fatal(err)
				}
			case "credential-failure":
				keys = func(context.Context, string, string, string, func(credential.Store) error) error {
					return errors.New("injected credential failure")
				}
			case "cancelled":
				cancel()
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			// Closing the ReadFile descriptor releases this process's POSIX
			// record locks on Linux. Take the SQLite lock after the snapshot.
			if busy {
				query(t, db, "BEGIN IMMEDIATE")
			}
			if _, err := prepare(ctx, home, true, keys); err == nil {
				t.Fatal("unsafe migration succeeded")
			} else if busy && !strings.Contains(err.Error(), "cannot safely open") {
				t.Fatalf("expected a database lock conflict, got %v", err)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("source changed: %v", err)
			}
			if tc == "late-conflict" || tc == "home-conflict" {
				if data, err := os.ReadFile(filepath.Join(home, "other")); err != nil || string(data) != "target" {
					t.Fatalf("target changed: %v", err)
				}
			} else if _, err := os.Lstat(home); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected target: %v", err)
			}
			if tc != "database-conflict" {
				if _, err := os.Lstat(filepath.Join(old, DatabaseName)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("unexpected database: %v", err)
				}
			}
		})
	}
}

func TestProviderConfirmationOnlyOffersRegisteredProviderOrigin(t *testing.T) {
	stage := filepath.Join(t.TempDir(), DatabaseName)
	db := database(t, stage)
	definition := modelregistry.ProviderDefinition{
		Version: modelregistry.ProviderDefinitionVersion, ID: "acme-models", DisplayName: "Acme",
		WebsiteURL: "https://example.com", EndpointURL: "https://models.example.com:8443/private-path",
		DefaultModel: "acme-code", Models: []string{"acme-code"},
		Transport: modelregistry.ProviderTransportOpenAIChatCompletions, SearchMode: modelregistry.ProviderSearchModeAuto,
		NativeWebSearchCapability: modelregistry.NativeWebSearchDeclaredUnverified, Enabled: true, Revision: 1,
	}
	value, err := modelregistry.EncodeProviderDefinitionCollection(modelregistry.ProviderDefinitionCollection{
		Version: modelregistry.ProviderDefinitionCollectionVersion, Revision: 1,
		Providers: []modelregistry.ProviderDefinition{definition},
	})
	if err != nil {
		t.Fatal(err)
	}
	query(t, db, "CREATE TABLE provider_setting (key TEXT PRIMARY KEY, value TEXT)")
	query(t, db, "INSERT INTO provider_setting VALUES (?, ?)", modelregistry.ProviderDefinitionsSettingKey, value)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	confirmations := 0
	confirm := func(id, origin string) (bool, error) {
		confirmations++
		if id != definition.ID || origin != "https://models.example.com:8443" {
			t.Fatal("unexpected provider or unfiltered endpoint")
		}
		return true, nil
	}
	for _, name := range []string{"chatgpt-session-other", "git-secret", "deepseek", "unregistered", definition.ID} {
		got, err := confirmProviderConflict(t.Context(), stage, name, confirm)
		if err != nil || got != (name == definition.ID) {
			t.Fatalf("decision for %s: %t %v", name, got, err)
		}
	}
	if confirmations != 1 {
		t.Fatalf("expected exactly one prompt, got %d", confirmations)
	}
}

func TestCheckpointMigrationRefusesLateHomeConflict(t *testing.T) {
	old, target := testPaths(t)
	path := filepath.Join(old, oldDatabase)
	db := database(t, path)
	query(t, db, "CREATE TABLE workspaces (id TEXT, root_path TEXT); CREATE TABLE workspace_checkpoints (workspace_id TEXT)")
	if _, err := db.Exec("INSERT INTO workspaces VALUES ('ws', ?)", filepath.Join(old, "chats", "example")); err != nil {
		t.Fatal(err)
	}
	query(t, db, "INSERT INTO workspace_checkpoints VALUES ('ws')")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	keys := func(ctx context.Context, a, b, stage string, publish func(credential.Store) error) error {
		if a != b {
			t.Fatal("checkpoint migration tried to change credential directories")
		}
		write(t, filepath.Join(target, "other"), []byte("target"))
		return testKeys(ctx, a, b, stage, publish)
	}
	if selected, err := prepare(t.Context(), target, true, keys); err == nil || selected != "" {
		t.Fatalf("accepted conflicting homes: %q %v", selected, err)
	}
	if data, err := os.ReadFile(filepath.Join(target, "other")); err != nil || string(data) != "target" {
		t.Fatalf("conflicting target changed: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, before) {
		t.Fatalf("previous database changed: %v", err)
	}
	for _, name := range []string{DatabaseName, migrationLock} {
		if _, err := os.Lstat(filepath.Join(old, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected %s after conflict: %v", name, err)
		}
	}
}

func TestInPlaceDiscoveryRejectsAmbiguousOrIncompleteHome(t *testing.T) {
	for _, tc := range []string{"empty", "mixed", "two-homes", "busy"} {
		t.Run(tc, func(t *testing.T) {
			old, target := testPaths(t)
			write(t, filepath.Join(old, DatabaseName), []byte("current"))
			switch tc {
			case "empty":
				write(t, filepath.Join(old, DatabaseName), nil)
			case "mixed":
				write(t, filepath.Join(old, oldDatabase), []byte("old"))
			case "two-homes":
				write(t, filepath.Join(target, "other"), []byte("target"))
			case "busy":
				write(t, filepath.Join(old, migrationLock), nil)
			}
			candidate := homepath.Default(filepath.Dir(target))
			if selected, err := prepare(t.Context(), candidate, true, testKeys); err == nil || selected != "" {
				t.Fatalf("accepted ambiguous or incomplete home: %q %v", selected, err)
			}
		})
	}
}

func TestPrepareUsesLiteralHomeName(t *testing.T) {
	name := "home # %2F &=+ 中文"
	if runtime.GOOS != "windows" {
		name += "?mode=memory"
	}
	home := filepath.Join(t.TempDir(), name)
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	original := database(t, sqlitepath.URI(filepath.Join(home, oldDatabase)))
	query(t, original, "CREATE TABLE fixture (id TEXT); INSERT INTO fixture VALUES ('saved')")
	if err := original.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := prepare(t.Context(), home, false, testKeys); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, DatabaseName)
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := database(t, sqlitepath.URI(path)+"?mode=ro").QueryRow("SELECT id FROM fixture").Scan(&got); err != nil || got != "saved" {
		t.Fatalf("wrong database opened: %v", err)
	}
}

func TestPrepareHonorsExplicitHomeAndRefusesOrphanedJournal(t *testing.T) {
	old, home := testPaths(t)
	write(t, filepath.Join(old, "webview2", "state"), []byte("legacy"))
	if _, err := prepare(t.Context(), home, false, testKeys); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(home); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("explicit Home took data from another directory")
	}
	write(t, filepath.Join(old, oldDatabase+"-journal"), []byte("orphaned"))
	if _, err := prepare(t.Context(), old, false, testKeys); err == nil {
		t.Fatal("orphaned journal could be replaced with an empty database")
	}
}

func testPaths(t *testing.T) (string, string) {
	t.Helper()
	parent := t.TempDir()
	old := filepath.Join(parent, oldDirectory)
	if err := os.Mkdir(old, 0700); err != nil {
		t.Fatal(err)
	}
	return old, filepath.Join(parent, ".universal-code")
}

func write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func query(t *testing.T, db *sql.DB, statement string, args ...any) {
	t.Helper()
	if _, err := db.Exec(statement, args...); err != nil {
		t.Fatal(err)
	}
}

func database(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestPrepareMovesHomeAndCommittedWAL(t *testing.T) {
	old, home := testPaths(t)
	// Take a copy while the only committed rows are still in the WAL.
	path := filepath.Join(t.TempDir(), "fixture.db")
	db := database(t, path)
	query(t, db, "PRAGMA journal_mode=WAL")
	query(t, db, "CREATE TABLE workspaces (root_path TEXT); CREATE TABLE projectless_workspace_allocations (root_path TEXT); CREATE TABLE artifacts (path TEXT); CREATE TABLE provider_setting (key TEXT,value TEXT)")
	query(t, db, "INSERT INTO workspaces VALUES (?)", filepath.Join(old, "workspaces", "mine"))
	query(t, db, "INSERT INTO projectless_workspace_allocations VALUES (?)", filepath.Join(old, "chats", "mine"))
	query(t, db, "INSERT INTO artifacts VALUES (?), (?), (?)", filepath.Join(old, "outputs", "mine"), old+"-outside", "local/path")
	query(t, db, "INSERT INTO provider_setting VALUES ('workspace.projectless_directory.v1', ?), ('other', ?)", filepath.Join(old, "chats"), old)
	for _, ext := range []string{"", "-wal", "-shm"} {
		data, err := os.ReadFile(path + ext)
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(old, oldDatabase+ext), data)
	}
	for _, file := range []string{"webview2/state", "attachment-inputs/example", "credentials/mcp/data.enc", "hooks.d/script", "workspaces/mine/README.md"} {
		write(t, filepath.Join(old, file), []byte(file))
	}
	var calls int
	keys := func(ctx context.Context, from, to, stage string, publish func(credential.Store) error) error {
		if from == to || !strings.HasPrefix(from, "chatgpt-session-") {
			t.Fatal("session key not relocated")
		}
		calls++
		return testKeys(ctx, from, to, stage, publish)
	}
	for range 2 {
		if _, err := prepare(t.Context(), home, true, keys); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatal("repeated credential migration")
	}
	for _, path := range []string{old, filepath.Join(home, oldDatabase), filepath.Join(home, oldDatabase+"-wal"), filepath.Join(home, oldDatabase+"-shm"), filepath.Join(home, migrationLock)} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected previous state at %s: %v", path, err)
		}
	}
	for _, file := range []string{"webview2/state", "attachment-inputs/example", "credentials/mcp/data.enc", "hooks.d/script", "workspaces/mine/README.md"} {
		got, err := os.ReadFile(filepath.Join(home, file))
		if err != nil || string(got) != file {
			t.Fatalf("missing %s after migration: %v", file, err)
		}
	}
	migrated := database(t, filepath.Join(home, DatabaseName))
	for statement, want := range map[string]string{
		"SELECT root_path FROM workspaces":                                                  filepath.Join(home, "workspaces", "mine"),
		"SELECT root_path FROM projectless_workspace_allocations":                           filepath.Join(home, "chats", "mine"),
		"SELECT value FROM provider_setting WHERE key='workspace.projectless_directory.v1'": filepath.Join(home, "chats"),
		"SELECT value FROM provider_setting WHERE key='other'":                              old,
		"SELECT path FROM artifacts WHERE rowid=1":                                          filepath.Join(home, "outputs", "mine"),
		"SELECT path FROM artifacts WHERE rowid=2":                                          old + "-outside",
		"SELECT path FROM artifacts WHERE rowid=3":                                          "local/path",
	} {
		var got string
		if err := migrated.QueryRow(statement).Scan(&got); err != nil || got != want {
			t.Fatalf("%s got=%q want=%q err=%v", statement, got, want, err)
		}
	}
}

func TestManagedPathRequiresInPlaceUpgrade(t *testing.T) {
	old, home := testPaths(t)
	path := filepath.Join(old, oldDatabase)
	db := database(t, path)
	query(t, db, "CREATE TABLE git_managed_worktrees(path TEXT)")
	worktree := filepath.Join(old, "worktrees", "mine")
	query(t, db, "INSERT INTO git_managed_worktrees VALUES (?)", worktree)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := prepare(t.Context(), home, true, testKeys); err == nil || !strings.Contains(err.Error(), "UNIVERSAL_CODE_HOME") {
		t.Fatalf("managed path not protected: %v", err)
	}
	if _, err := prepare(t.Context(), old, false, testKeys); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := database(t, filepath.Join(old, DatabaseName)).QueryRow("SELECT path FROM git_managed_worktrees").Scan(&got); err != nil || got != worktree {
		t.Fatalf("worktree changed: %q, %v", got, err)
	}
}
