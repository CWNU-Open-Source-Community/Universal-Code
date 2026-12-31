package workspace

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/redact"
)

const (
	SearchProtocolVersion = "workspace_search.v1"

	MaxSearchQueryRunes  = 128
	MaxSearchDirectories = 128
	MaxSearchEntries     = 1000
	MaxSearchFiles       = 64
	MaxSearchResults     = 50
	// Explorer reads up to UTFMax look-ahead bytes to avoid splitting a rune.
	MaxSearchReadBytes    = MaxSearchFiles * (MaxExplorerReadBytes + utf8.UTFMax)
	MaxSearchSnippetBytes = 512

	explorerStagingPrefix = ".universal-code-edit-"
)

type SearchResult struct {
	Path             string
	MatchKind        string
	Line             int
	Snippet          string
	ContentTruncated bool
	Provenance       ExplorerProvenance
}

type SearchSnapshot struct {
	ProtocolVersion string
	WorkspaceID     string
	Results         []SearchResult
	ScannedEntries  int
	ScannedFiles    int
	ScannedBytes    int64
	Truncated       bool
	RootPathExposed bool
}

// Search performs one deterministic, bounded scan over redacted Explorer
// projections. It never builds an index and never searches raw file bytes.
func Search(root string, workspaceID string, query string) (SearchSnapshot, error) {
	query, err := normalizeSearchQuery(query)
	if err != nil {
		return SearchSnapshot{}, err
	}
	if workspaceID == "" || workspaceID != strings.TrimSpace(workspaceID) ||
		strings.ContainsRune(workspaceID, 0) {
		return SearchSnapshot{}, apperror.New(apperror.CodeInvalidArgument,
			"workspace identity is invalid")
	}
	rootTarget, rootInfo, err := resolveExplorerTarget(root, ".")
	if err != nil {
		return SearchSnapshot{}, err
	}
	if !rootInfo.IsDir() {
		return SearchSnapshot{}, apperror.New(apperror.CodeFailedPrecondition,
			"workspace root is not a directory")
	}

	snapshot := SearchSnapshot{ProtocolVersion: SearchProtocolVersion,
		WorkspaceID: workspaceID, Results: []SearchResult{}, RootPathExposed: false}
	lowerQuery := strings.ToLower(query)
	queue := []string{"."}
	scannedDirectories := 0
	for len(queue) > 0 {
		if scannedDirectories >= MaxSearchDirectories {
			snapshot.Truncated = true
			break
		}
		relative := queue[0]
		queue = queue[1:]
		scannedDirectories++
		target := rootTarget
		if relative != "." {
			resolved, info, resolveErr := resolveExplorerTarget(rootTarget, relative)
			if resolveErr != nil || !info.IsDir() {
				snapshot.Truncated = true
				continue
			}
			target = resolved
		}
		entries, more, readErr := readSearchDirectory(target,
			MaxSearchEntries-snapshot.ScannedEntries)
		if readErr != nil {
			if relative == "." {
				return SearchSnapshot{}, apperror.New(apperror.CodeFailedPrecondition,
					"workspace root could not be searched")
			}
			snapshot.Truncated = true
			continue
		}
		if more {
			snapshot.Truncated = true
		}
		for _, entry := range entries {
			if snapshot.ScannedEntries >= MaxSearchEntries {
				snapshot.Truncated = true
				return snapshot, nil
			}
			snapshot.ScannedEntries++
			if strings.HasPrefix(entry.Name(), explorerStagingPrefix) ||
				!safeExplorerName(entry.Name()) || entry.Type()&os.ModeSymlink != 0 {
				snapshot.Truncated = true
				continue
			}
			nameProjection := redact.Text(entry.Name())
			if nameProjection.Text != entry.Name() {
				snapshot.Truncated = true
				continue
			}
			entryPath := entry.Name()
			if relative != "." {
				entryPath = filepath.ToSlash(filepath.Join(filepath.FromSlash(relative), entry.Name()))
			}
			canonical, pathErr := normalizeExplorerPath(entryPath)
			if pathErr != nil || canonical != entryPath {
				snapshot.Truncated = true
				continue
			}
			fileTarget, info, resolveErr := resolveExplorerTarget(rootTarget, entryPath)
			if resolveErr != nil {
				snapshot.Truncated = true
				continue
			}
			if info.IsDir() {
				if scannedDirectories+len(queue) >= MaxSearchDirectories {
					snapshot.Truncated = true
					continue
				}
				queue = append(queue, entryPath)
				continue
			}
			if !info.Mode().IsRegular() {
				snapshot.Truncated = true
				continue
			}
			if snapshot.ScannedFiles >= MaxSearchFiles {
				snapshot.Truncated = true
				continue
			}
			// Charge the regular-file attempt even if no text projection is available.
			snapshot.ScannedFiles++
			file, readBytes, fileErr := readExplorerFile(fileTarget, info, workspaceID, entryPath, nil)
			snapshot.ScannedBytes += readBytes
			if fileErr != nil {
				snapshot.Truncated = true
				continue
			}
			if file.Truncated {
				snapshot.Truncated = true
			}
			filenameMatch := strings.Contains(strings.ToLower(entry.Name()), lowerQuery)
			line, snippet, contentMatch := searchProjectedContent(file.Content, lowerQuery)
			if !filenameMatch && !contentMatch {
				continue
			}
			kind := "content"
			if filenameMatch && contentMatch {
				kind = "filename_and_content"
			} else if filenameMatch {
				kind = "filename"
			}
			snapshot.Results = append(snapshot.Results, SearchResult{Path: entryPath,
				MatchKind: kind, Line: line, Snippet: snippet,
				ContentTruncated: file.Truncated, Provenance: file.Provenance})
			if len(snapshot.Results) >= MaxSearchResults {
				snapshot.Truncated = true
				return snapshot, nil
			}
		}
	}
	return snapshot, nil
}

func normalizeSearchQuery(value string) (string, error) {
	if value == "" || value != strings.TrimSpace(value) || !utf8.ValidString(value) ||
		utf8.RuneCountInString(value) > MaxSearchQueryRunes || strings.ContainsRune(value, 0) {
		return "", apperror.New(apperror.CodeInvalidArgument,
			"workspace search query must be normalized, non-empty, and bounded")
	}
	for _, current := range value {
		if unicode.IsControl(current) {
			return "", apperror.New(apperror.CodeInvalidArgument,
				"workspace search query cannot contain control characters")
		}
	}
	return value, nil
}

func readSearchDirectory(path string, limit int) ([]os.DirEntry, bool, error) {
	if limit <= 0 {
		return nil, true, nil
	}
	directory, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer directory.Close()
	entries, err := directory.ReadDir(limit + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, false, err
	}
	more := len(entries) > limit
	if more {
		entries = entries[:limit]
	}
	sort.Slice(entries, func(left, right int) bool {
		return entries[left].Name() < entries[right].Name()
	})
	return entries, more, nil
}

func searchProjectedContent(content string, lowerQuery string) (int, string, bool) {
	// Lowercasing preserves the number of runes but may expand their bytes.
	// Each matched rune must occupy at least one byte in the original line.
	queryRunes := utf8.RuneCountInString(lowerQuery)
	lineNumber := 0
	for original := range strings.SplitSeq(content, "\n") {
		lineNumber++
		if len(original) < queryRunes {
			continue
		}
		line := strings.TrimSpace(original)
		lower := strings.ToLower(line)
		offset := strings.Index(lower, lowerQuery)
		if offset < 0 {
			continue
		}
		if len(line) <= MaxSearchSnippetBytes {
			// Don't keep the entire projection alive for a short result.
			if len(content) > MaxSearchSnippetBytes {
				line = strings.Clone(line)
			}
			return lineNumber, line, true
		}
		// Go's simple lowercase mapping preserves rune count, not byte length
		// (e.g. K -> k or Ⱥ -> ⱥ). Recover both boundaries in the source.
		start := bytesForRunes(line, utf8.RuneCountInString(lower[:offset]))
		end := start + bytesForRunes(line[start:], queryRunes)
		return lineNumber, searchMatchSnippet(line, start, end), true
	}
	return 0, "", false
}

func bytesForRunes(text string, count int) int {
	offset := 0
	for range count {
		_, size := utf8.DecodeRuneInString(text[offset:])
		offset += size
	}
	return offset
}

func searchMatchSnippet(line string, start, end int) string {
	// Keep the complete original match first: even 128 four-byte runes fit
	// exactly. Mark omitted context only when space remains for the marker.
	const omission = "…"
	budget := MaxSearchSnippetBytes - (end - start)
	leftMark, rightMark := "", ""
	if start > 0 && budget >= len(omission) {
		leftMark = omission
		budget -= len(omission)
	}
	if end < len(line) && budget >= len(omission) {
		rightMark = omission
		budget -= len(omission)
	}

	// A short lead-in keeps the hit visible in the one-line Explorer row.
	const maxLeadBytes = 24
	left := start - min(start, budget, maxLeadBytes)
	for !utf8.RuneStart(line[left]) {
		left++
	}
	budget -= start - left
	if left == 0 {
		budget += len(leftMark)
		leftMark = ""
	}
	right := min(len(line), end+budget)
	if right == len(line) {
		rightMark = ""
	} else {
		for !utf8.RuneStart(line[right]) {
			right--
		}
	}
	if leftMark == "" && rightMark == "" {
		// A match can use the full budget, leaving no marker to copy with.
		return strings.Clone(line[left:right])
	}
	return leftMark + line[left:right] + rightMark
}
