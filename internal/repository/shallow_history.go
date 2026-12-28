package repository

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/rootfs"
	"github.com/go-git/go-git/v5/plumbing"
)

// A shallow boundary is explicit Git metadata. Missing parent objects alone
// are not a signal to silently truncate: outside a boundary they are errors.
func shallowHistoryBoundaries(ctx context.Context, root string) (map[plumbing.Hash]bool, error) {
	invalid := apperror.New(apperror.CodeFailedPrecondition, "repository shallow metadata could not be inspected")
	limited := apperror.New(apperror.CodeResourceExhausted, "repository shallow metadata exceeds the inspection limit")
	metadata, err := rootfs.OpenExactRoot(filepath.Join(root, ".git"))
	if err != nil {
		return nil, invalid
	}
	defer metadata.Close()
	info, err := metadata.Lstat("shallow")
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, invalid
	}
	file, err := metadata.OpenReadOnly("shallow")
	if err != nil {
		return nil, invalid
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, invalid
	}
	// Every SHA-1 record is 40 hexadecimal digits plus at most CRLF.
	const maxBytes = 42 * MaxMetadataEntries
	if opened.Size() > maxBytes {
		return nil, limited
	}
	reader := &io.LimitedReader{R: file, N: maxBytes + 1}
	scanner := bufio.NewScanner(reader)
	boundaries := make(map[plumbing.Hash]bool)
	for n := 0; scanner.Scan(); n++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if n >= MaxMetadataEntries {
			return nil, limited
		}
		hash := scanner.Text()
		if !validCommitObjectID(hash) {
			return nil, invalid
		}
		boundaries[plumbing.NewHash(hash)] = true
	}
	if reader.N == 0 {
		return nil, limited
	}
	if scanner.Err() != nil {
		return nil, invalid
	}
	return boundaries, nil
}
