package projectprep_test

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/projectprep"
)

func TestNPMWorkspaceEncodingKeepsExactFileEvidence(t *testing.T) {
	const bom = "\uFEFF"
	files := npmWorkspaceFiles()
	root := fixture(t, files)
	target := "repo/apps/web"
	detect := func() projectprep.Plan {
		t.Helper()
		p, err := projectprep.DetectForTest(t.Context(), root, target)
		if err != nil || !p.Ready || p.WorkspaceRoot != "repo" || p.Test.ID != "test.npm" || len(p.Packages) != 1 || len(p.NPMWorkspaceLinks) != 2 {
			t.Fatalf("plan %+v, err %v", p, err)
		}
		return p
	}
	before := detect()
	for _, name := range []string{"repo/package.json", "repo/package-lock.json", "repo/packages/shared/package.json", "repo/apps/web/package.json"} {
		body := []byte(bom + files[name])
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), body, 0600); err != nil {
			t.Fatal(err)
		}
		after := detect()
		if before.Fingerprint == after.Fingerprint || !reflect.DeepEqual(before.Packages, after.Packages) || !reflect.DeepEqual(before.NPMWorkspaceLinks, after.NPMWorkspaceLinks) {
			t.Fatalf("encoding change to %s altered reviewed packages or did not renew fingerprint", name)
		}
		hashes := map[string]string{after.Manifest.Path: after.Manifest.SHA256}
		for _, bound := range after.Lockfiles {
			hashes[bound.Path] = bound.SHA256
		}
		if want := fmt.Sprintf("%x", sha256.Sum256(body)); hashes[name] != want {
			t.Fatalf("hash for %s = %q, want %s", name, hashes[name], want)
		}
		before = after
	}
}

func TestNPMEncodingDoesNotRelaxManifestAndLockValidation(t *testing.T) {
	for _, tc := range []struct{ name, file, contents string }{
		{"second mark", "web/package.json", "\uFEFF\uFEFF{}"},
		{"noninitial mark", "web/package.json", " \uFEFF{}"},
		{"null manifest", "web/package.json", "\uFEFFnull"},
		{"different manager", "web/package.json", "\uFEFF{\"packageManager\":\"yarn@1.22.0\"}"},
		{"unsupported lock version", "web/package-lock.json", "\uFEFF{\"lockfileVersion\":42,\"packages\":{}}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := npmFiles()
			files[tc.file] = tc.contents
			p, err := projectprep.Detect(t.Context(), fixture(t, files), "web")
			if err != nil || p.Ready || len(p.Issues) == 0 {
				t.Fatalf("plan %+v err %v", p, err)
			}
		})
	}
}
