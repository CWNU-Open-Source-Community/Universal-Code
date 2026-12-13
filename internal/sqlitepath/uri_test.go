package sqlitepath

import (
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func TestURIKeepsFilesystemNamesOutOfConnectionParameters(t *testing.T) {
	for _, root := range []string{"relative", t.TempDir()} {
		path := filepath.Join(root, "#1?mode=memory&cache=shared%2F", "库.db")
		dsn := URI(path)
		if strings.ContainsAny(dsn, "?#") || !strings.Contains(dsn, "%252F") {
			t.Fatalf("filename can change URI options: %q", dsn)
		}
		u, err := url.Parse(dsn)
		if err != nil || u.Scheme != "file" || u.Host != "" {
			t.Fatalf("unexpected file URI %q: %v", dsn, err)
		}
		actual := u.Path
		if u.Opaque != "" {
			actual, err = url.PathUnescape(u.Opaque)
		}
		if err != nil || strings.TrimPrefix(actual, "/") != strings.TrimPrefix(filepath.ToSlash(path), "/") {
			t.Fatalf("path failed round trip: %q %v", actual, err)
		}
	}
}
