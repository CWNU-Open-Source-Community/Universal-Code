package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/rootfs"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

func TestExplorerPreviewStandaloneFileBounds(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "docs.html"), 0o700); err != nil {
		t.Fatal(err)
	}
	const tail = "\n预览末尾\n"
	content := strings.Repeat("a", MaxExplorerPreviewBytes-len(tail)) + tail
	for _, path := range []string{"docs.html/page.HTML", "page.htm", "image.SvG"} {
		if err := os.WriteFile(filepath.Join(root, path), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		file, err := ExplorePreview(root, "workspace", path)
		if err != nil || file.Truncated || file.ReturnedBytes != len(content) || file.TotalBytes != int64(len(content)) ||
			file.Path != path || file.Content != content || file.Provenance.SourceRef != path ||
			file.Provenance.ContentSHA256 != session.ContentSHA256(content) || file.Provenance.InstructionAuthorized || file.RootPathExposed {
			t.Fatalf("preview %s: returned=%d truncated=%t err=%v", path, file.ReturnedBytes, file.Truncated, err)
		}
		ordinary, err := Explore(root, "workspace", path)
		if err != nil || !ordinary.Truncated || ordinary.Content != content[:MaxExplorerReadBytes] {
			t.Fatalf("original explorer bound changed for %s: %v", path, err)
		}
	}
	for _, path := range []string{"docs.html/note.md", "image.svg.txt", "page.xhtml"} {
		if err := os.WriteFile(filepath.Join(root, path), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		file, err := ExplorePreview(root, "workspace", path)
		if err != nil || !file.Truncated || file.ReturnedBytes != MaxExplorerReadBytes {
			t.Fatalf("ordinary file %s received the preview allowance: %v", path, err)
		}
	}
	search, err := Search(root, "workspace", "预览末尾")
	if err != nil || len(search.Results) != 0 {
		t.Fatalf("search unexpectedly read beyond the original limit: %v", err)
	}
}

func TestExplorerPreviewTruncationAndRedaction(t *testing.T) {
	root := t.TempDir()
	const path = "page.html"
	read := func(content string) ExplorerSnapshot {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, path), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		file, err := ExplorePreview(root, "workspace", path)
		if err != nil || file.TotalBytes != int64(len(content)) || file.ReturnedBytes != len(file.Content) ||
			!utf8.ValidString(file.Content) || file.Provenance.ContentSHA256 != session.ContentSHA256(file.Content) {
			t.Fatalf("invalid preview projection: bytes=%d err=%v", file.ReturnedBytes, err)
		}
		return file
	}
	prefix := strings.Repeat("a", MaxExplorerPreviewBytes-1)
	if file := read(prefix + "ab"); !file.Truncated || file.ReturnedBytes != MaxExplorerPreviewBytes {
		t.Errorf("one byte over preview limit: bytes=%d truncated=%t", file.ReturnedBytes, file.Truncated)
	}
	if file := read(prefix + "界"); !file.Truncated || file.Content != prefix {
		t.Errorf("split UTF-8 at preview boundary: bytes=%d truncated=%t", file.ReturnedBytes, file.Truncated)
	}
	file := read(strings.Repeat("a", MaxExplorerReadBytes) + "\nSESSION_SECRET=fixture-value\n")
	if file.Truncated || file.RedactionCount != 1 || strings.Contains(file.Content, "fixture-value") ||
		!strings.Contains(file.Content, "[REDACTED:secret]") {
		t.Error("secret beyond the original prefix was not safely projected")
	}
	const assignment = "TOKEN=abcdefgh\n"
	file = read(strings.Repeat(assignment, MaxExplorerPreviewBytes/len(assignment)))
	if !file.Truncated || file.RedactionCount == 0 || file.ReturnedBytes != MaxExplorerPreviewBytes || strings.Contains(file.Content, "abcdefgh") {
		t.Errorf("expanded redaction exceeded the projection bound: bytes=%d truncated=%t", file.ReturnedBytes, file.Truncated)
	}
}

func TestExplorerPreviewRejectsInvalidPathAndEncoding(t *testing.T) {
	root := t.TempDir()
	content := strings.Repeat("a", MaxExplorerReadBytes) + "\xff"
	if err := os.WriteFile(filepath.Join(root, "bad.svg"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ExplorePreview(root, "workspace", "bad.svg"); apperror.CodeOf(err) != apperror.CodeFailedPrecondition {
		t.Fatalf("invalid UTF-8 beyond original bound: %v", err)
	}
	if _, err := ExplorePreview(root, "workspace", "../bad.svg"); apperror.CodeOf(err) != apperror.CodePolicyDenied {
		t.Fatalf("escape error=%v", err)
	}
	target, expected, err := resolveExplorerTarget(root, "bad.svg")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(target, filepath.Join(root, "previous.svg")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("<svg/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir, err := rootfs.OpenExactRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if _, err := exploreFile(target, expected, "workspace", "bad.svg", dir); apperror.CodeOf(err) != apperror.CodePolicyDenied {
		t.Fatalf("replacement after resolution: %v", err)
	}
}

func TestExplorerPreviewRejectsRedirectedDirectory(t *testing.T) {
	outside, root := t.TempDir(), t.TempDir()
	target := filepath.Join(outside, "index.html")
	if err := os.WriteFile(target, []byte("<p>Outside</p>"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The existing helper uses a junction on Windows, where ordinary
	// accounts may not be able to create file symlinks.
	alias := filepath.Join(root, "redirect")
	createWorkspaceDirectoryAlias(t, alias, outside)
	if data, err := os.ReadFile(filepath.Join(alias, "index.html")); err != nil || string(data) != "<p>Outside</p>" {
		t.Fatalf("invalid directory alias fixture: %v", err)
	}
	for _, read := range []func(string, string, string) (ExplorerSnapshot, error){Explore, ExplorePreview} {
		for _, path := range []string{"redirect", "redirect/index.html"} {
			snapshot, err := read(root, "workspace", path)
			if apperror.CodeOf(err) != apperror.CodePolicyDenied || snapshot.Content != "" || len(snapshot.Entries) > 0 {
				t.Fatalf("redirected path %q returned kind %q and error %v", path, snapshot.Kind, err)
			}
		}
	}
}
