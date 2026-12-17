package identitymigration

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/modelregistry"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/sqlitepath"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

// Do not offer a provider decision for a Git, MCP or session credential.
// Only the provider ID and validated origin leave the private database copy.
func confirmProviderConflict(ctx context.Context, stage, name string, confirm ConfirmProvider) (bool, error) {
	if !modelregistry.ValidCustomProviderID(name) {
		return false, nil
	}
	db, err := sql.Open("sqlite3", sqlitepath.URI(stage)+"?mode=ro")
	if err != nil {
		return false, err
	}
	defer db.Close()
	var value string
	err = db.QueryRowContext(ctx, "SELECT value FROM provider_setting WHERE key = ?", modelregistry.ProviderDefinitionsSettingKey).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	definitions, err := modelregistry.DecodeProviderDefinitionCollection(value)
	if err != nil {
		return false, err
	}
	for _, provider := range definitions.Providers {
		if provider.ID == name {
			endpoint, err := url.Parse(provider.EndpointURL)
			if err != nil {
				return false, err
			}
			return confirm(provider.ID, endpoint.Scheme+"://"+endpoint.Host)
		}
	}
	return false, nil
}

func copyFile(source *os.File, path string) error {
	target, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(target, source)
	return errors.Join(err, target.Sync(), target.Close())
}

// Open only the private copy. SQLite recovers committed WAL/journal data in
// this copy, so an invalid database or failed path rewrite leaves the original
// database and its sidecars unchanged.
func checkSQLite(ctx context.Context, path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return errors.New("empty source database")
	}
	db, err := sql.Open("sqlite3", sqlitepath.URI(path)+"?mode=rw")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var result string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode=DELETE").Scan(&result); err != nil {
		return err
	}
	if result != "delete" {
		return errors.New("could not consolidate SQLite journal")
	}
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return errors.New("SQLite integrity check failed")
	}
	return db.Close()
}

func upgradeDatabase(ctx context.Context, path, source, home string) error {
	if err := checkSQLite(ctx, path); err != nil {
		return err
	}
	db, err := sql.Open("sqlite3", sqlitepath.URI(path)+"?mode=rw")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if source != home {
		if err := relocatePaths(ctx, db, source, home); err != nil {
			return inPlace(source, err)
		}
	}
	if err := store.PreserveDataStoreIdentity(ctx, db, filepath.Join(source, oldDatabase), filepath.Join(home, DatabaseName)); err != nil {
		return err
	}
	return db.Close()
}

// Only live path fields move. Leave prose, historical events, relative paths
// and external workspaces intact. Hashed and Git-bound identities must stay
// at the same physical location.
func relocatePaths(ctx context.Context, db *sql.DB, source, home string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	sourceRoot := comparisonFolder(source)
	for _, field := range []struct {
		table, column string
		fixed         bool
	}{
		{"git_managed_worktrees", "path", true},
		{"drydock_workspaces", "root_path", true},
		{"drydock_workspaces", "path", true},
		{"drydock_workspace_trust", "root_path", true},
		{"batch_delivery_workspaces", "worktree_root", true},
		{"batch_delivery_merge_queues", "integration_root", true},
		{"project_preparations", "workspace_root", true},
		{"project_preparations", "seed_directory", true},
		{"workspace_checkpoint_transactions", "fork_workspace_root", true},
		{"workspaces", "root_path", false},
		{"projectless_workspace_allocations", "root_path", false},
		{"artifacts", "path", false},
		{"provider_setting", "value", false},
	} {
		var exists bool
		err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_table_info(?) WHERE name=?)",
			field.table, field.column).Scan(&exists)
		if err != nil {
			return err
		}
		if !exists {
			continue // Older installs need not have every table or column.
		}
		condition := ""
		if field.table == "provider_setting" {
			condition = " AND key = 'workspace.projectless_directory.v1'"
		}
		rows, err := tx.QueryContext(ctx, "SELECT DISTINCT "+field.column+" FROM "+field.table+" WHERE 1"+condition)
		if err != nil {
			return err
		}
		changes := make(map[string]string)
		for rows.Next() {
			var value string
			if err := rows.Scan(&value); err != nil {
				rows.Close()
				return err
			}
			if !filepath.IsAbs(value) {
				continue
			}
			// The old profile and registered workspace may use different
			// Windows spellings of the same root. Keep the database key
			// verbatim so checkpoint matching and updates use the stored path.
			candidate := comparisonFolder(value)
			if field.table == "artifacts" {
				candidate = filepath.Join(comparisonFolder(filepath.Dir(value)), filepath.Base(value))
			}
			rel, err := filepath.Rel(sourceRoot, candidate)
			if err == nil && filepath.IsLocal(rel) {
				if field.fixed {
					rows.Close()
					return fmt.Errorf("%s has an identity bound to its original path", field.table)
				}
				changes[value] = filepath.Join(home, rel)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if field.table == "workspaces" && len(changes) > 0 {
			if err := checkCheckpointRoots(ctx, tx, changes); err != nil {
				return err
			}
		}
		for previous, next := range changes {
			_, err := tx.ExecContext(ctx, "UPDATE "+field.table+" SET "+field.column+"=? WHERE "+field.column+"=?"+condition, next, previous)
			if err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

var errCheckpointRoot = errors.New("a workspace with checkpoints is bound to its original path")

// A checkpoint binds both the absolute root and its filesystem identity.
// Keep its workspace in place rather than invalidating Undo/Redo or re-signing
// an old restore target. External workspace roots are unaffected.
func checkCheckpointRoots(ctx context.Context, tx *sql.Tx, moving map[string]string) error {
	var present bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_schema
		WHERE type = 'table' AND name = 'workspace_checkpoints')`).Scan(&present)
	if err != nil || !present {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT w.root_path FROM workspaces w
		JOIN workspace_checkpoints c ON c.workspace_id = w.id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var root string
		if err := rows.Scan(&root); err != nil {
			return err
		}
		if _, changing := moving[root]; changing {
			return errCheckpointRoot
		}
	}
	return rows.Err()
}
