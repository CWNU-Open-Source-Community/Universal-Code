// Package sqlitepath encodes filesystem names for SQLite's URI parser.
package sqlitepath

import (
	"net/url"
	"path/filepath"
	"strings"
)

// URI returns a file URI without connection parameters. Escape the path
// before adding parameters, including any literal '?', '#' or '%' in a name.
func URI(path string) string {
	name := filepath.ToSlash(path)
	if !filepath.IsAbs(path) {
		return "file:" + (&url.URL{Path: name}).EscapedPath()
	}
	if !strings.HasPrefix(name, "/") {
		name = "/" + name // Windows drive letter, e.g. file:///C:/...
	}
	return (&url.URL{Scheme: "file", Path: name}).String()
}
