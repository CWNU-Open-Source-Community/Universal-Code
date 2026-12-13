package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const dataStoreIdentitySeedKey = "recovery.data_store_seed.v1"
const dataStoreRelocationKey = "recovery.data_store_relocation"

// DataStoreID is a non-secret recovery namespace. It is initialized during Open,
// so an HTTP health read never creates or updates persisted settings.
func (s *SQLiteStore) DataStoreID() string {
	if s == nil {
		return ""
	}
	return s.dataStoreID
}

func canonicalStorePath(databasePath string) (string, error) {
	canonical, err := filepath.EvalSymlinks(databasePath)
	if err != nil {
		return "", errors.New("resolve data store recovery namespace")
	}
	canonical, err = filepath.Abs(canonical)
	if err != nil {
		return "", errors.New("resolve absolute data store recovery namespace")
	}
	return normalizeStorePath(canonical), nil
}

func normalizeStorePath(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return path
}

func (s *SQLiteStore) initializeDataStoreIdentity(ctx context.Context, databasePath string) error {
	canonical, err := canonicalStorePath(databasePath)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var seed string
	err = tx.QueryRowContext(ctx, `SELECT value FROM provider_setting WHERE key = ?`,
		dataStoreIdentitySeedKey).Scan(&seed)
	if errors.Is(err, sql.ErrNoRows) {
		var entropy [32]byte
		if _, err := rand.Read(entropy[:]); err != nil {
			return errors.New("initialize data store recovery namespace")
		}
		seed = hex.EncodeToString(entropy[:])
		if _, err := tx.ExecContext(ctx, `INSERT INTO provider_setting (key, value, updated_at)
			VALUES (?, ?, ?)`, dataStoreIdentitySeedKey, seed, ts(time.Now().UTC())); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if !validRecoveryDigest(seed) {
		// Never silently mint another identity for existing, damaged metadata:
		// an unresolved request may still belong to that exact data store.
		return errors.New("stored data store recovery namespace is invalid")
	}
	digest := storeScopeDigest(seed, canonical)
	var relocation string
	err = tx.QueryRowContext(ctx, "SELECT value FROM provider_setting WHERE key = ?", dataStoreRelocationKey).Scan(&relocation)
	if err == nil {
		prior, proof, ok := strings.Cut(relocation, ":")
		if !ok || !validRecoveryDigest(prior) || !validRecoveryDigest(proof) {
			return errors.New("stored data store relocation is invalid")
		}
		// A copied database has a different canonical path. A replacement
		// has a different seed. Neither can inherit the previous identity.
		if proof == relocationDigest(seed, prior, canonical) {
			digest = prior
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.dataStoreID = "ds1_" + digest
	return nil
}

func validRecoveryDigest(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size && value == strings.ToLower(value)
}

func storeScopeDigest(seed, canonical string) string {
	// The seed distinguishes replacement databases at one address. The physical
	// path distinguishes a copied database opened in another Home. Neither the
	// seed nor the private path is exposed in the public recovery namespace.
	digest := sha256.Sum256([]byte("data_store_scope.v1\x00" + seed + "\x00" + canonical))
	return hex.EncodeToString(digest[:])
}

func relocationDigest(seed, prior, canonical string) string {
	digest := sha256.Sum256([]byte(dataStoreRelocationKey + "\x00" + seed + "\x00" + prior + "\x00" + canonical))
	return hex.EncodeToString(digest[:])
}

// PreserveDataStoreIdentity records a verified Home move in the private
// migration copy before it is published. Only the previous scope digest and
// its binding to the seed and new physical path are persisted.
func PreserveDataStoreIdentity(ctx context.Context, staged *sql.DB, source, destination string) error {
	var hasSettings bool
	if err := staged.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='provider_setting')").Scan(&hasSettings); err != nil || !hasSettings {
		return err
	}
	var seed string
	err := staged.QueryRowContext(ctx, "SELECT value FROM provider_setting WHERE key = ?", dataStoreIdentitySeedKey).Scan(&seed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // Older databases have no recovery namespace to preserve.
	}
	if err != nil {
		return err
	}
	if !validRecoveryDigest(seed) {
		return errors.New("stored data store recovery namespace is invalid")
	}
	original, err := canonicalStorePath(source)
	if err != nil {
		return err
	}
	// The target does not exist yet. The migration only renames the
	// database in place or moves its entire containing directory to a sibling.
	dir := filepath.Dir(original)
	if filepath.Dir(source) != filepath.Dir(destination) {
		if filepath.Dir(filepath.Dir(source)) != filepath.Dir(filepath.Dir(destination)) {
			return errors.New("data store relocation must remain under the same parent directory")
		}
		dir = filepath.Join(filepath.Dir(dir), filepath.Base(filepath.Dir(destination)))
	}
	target := normalizeStorePath(filepath.Join(dir, filepath.Base(destination)))
	prior := storeScopeDigest(seed, original)
	record := prior + ":" + relocationDigest(seed, prior, target)
	_, err = staged.ExecContext(ctx, "INSERT INTO provider_setting(key,value,updated_at) VALUES (?,?,?)",
		dataStoreRelocationKey, record, ts(time.Now().UTC()))
	return err
}
