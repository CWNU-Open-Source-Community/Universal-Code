package store

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestDataStoreRelocationIsBoundToSourceDestinationAndSeed(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	source, target := filepath.Join(dir, "previous.db"), filepath.Join(dir, "universal-code.db")
	original, err := Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer original.Close()
	originalID := original.DataStoreID()
	seed, ok, err := original.GetProviderSetting(ctx, dataStoreIdentitySeedKey)
	if err != nil || !ok {
		t.Fatal("missing seed", err)
	}
	if err := PreserveDataStoreIdentity(ctx, original.db, source, target); err != nil {
		t.Fatal(err)
	}
	stamp, ok, err := original.GetProviderSetting(ctx, dataStoreRelocationKey)
	if err != nil || !ok || !regexp.MustCompile("^[a-f0-9]{64}:[a-f0-9]{64}$").MatchString(stamp) || strings.Contains(stamp, seed) {
		t.Fatal("relocation must contain only the source digest and its binding")
	}
	if err := original.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(source, target); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		next, err := Open(target)
		if err != nil {
			t.Fatal(err)
		}
		id := next.DataStoreID()
		if err := next.Close(); err != nil {
			t.Fatal(err)
		}
		if id != originalID {
			t.Fatal("database rename changed its recovery namespace")
		}
	}
	copyPath := filepath.Join(t.TempDir(), "universal-code.db")
	bytes, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copyPath, bytes, 0600); err != nil {
		t.Fatal(err)
	}
	copyStore, err := Open(copyPath)
	if err != nil {
		t.Fatal(err)
	}
	defer copyStore.Close()
	if copyStore.DataStoreID() == originalID {
		t.Fatal("a copy inherited the original recovery scope")
	}
	// Even if someone copies the relocation record into a replacement store
	// at the intended address, a fresh seed must invalidate the binding.
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	replacement, err := Open(target)
	if err != nil {
		t.Fatal(err)
	}
	replacementID := replacement.DataStoreID()
	if err := replacement.SetProviderSetting(ctx, dataStoreRelocationKey, stamp); err != nil {
		t.Fatal(err)
	}
	if err := replacement.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(target)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if reopened.DataStoreID() != replacementID || reopened.DataStoreID() == originalID {
		t.Fatal("stale relocation applied to a replacement database")
	}
	if err := reopened.SetProviderSetting(ctx, dataStoreRelocationKey, "damaged"); err != nil {
		t.Fatal(err)
	}
	if broken, err := Open(target); err == nil {
		broken.Close()
		t.Fatal("broken recovery metadata was silently accepted")
	}
}
