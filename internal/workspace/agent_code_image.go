package workspace

import (
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/imageattachment"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/rootfs"
)

// AgentCodeReadImage applies the same exclusions and redirect checks as text
// reads, then opens through the rooted filesystem so a path swap cannot escape the workspace.
func AgentCodeReadImage(root, requested string, policy AgentCodePathPolicy) (domain.WorkspaceImage, []byte, error) {
	data, err := AgentCodeReadBinary(root, requested, imageattachment.MaxBytes, policy)
	if err != nil {
		return domain.WorkspaceImage{}, nil, err
	}
	mimeType := http.DetectContentType(data)
	if mimeType != "image/png" && mimeType != "image/jpeg" && mimeType != "image/webp" {
		return domain.WorkspaceImage{}, nil, apperror.New(apperror.CodeInvalidArgument, "workspace_view_image supports PNG, JPEG, or WebP; render SVG/HTML with browser tools")
	}
	metadata, err := imageattachment.Validate(data, mimeType, filepath.Base(requested))
	return metadata, data, err
}

func AgentCodeReadBinary(root, requested string, maxBytes int64, policy AgentCodePathPolicy) ([]byte, error) {
	w, err := openAgentWorkspace(root, policy)
	if err != nil {
		return nil, err
	}
	relative, err := normalizeAgentPath(requested, false)
	if err != nil {
		return nil, err
	}
	if w.blocked(relative, false, false) {
		return nil, apperror.New(apperror.CodePolicyDenied, "workspace file is hidden, ignored, or excluded")
	}
	_, expected, err := w.resolve(relative, false)
	if err != nil {
		return nil, err
	}
	if !expected.Mode().IsRegular() || expected.Size() > maxBytes {
		return nil, apperror.New(apperror.CodeInvalidArgument, "workspace file is not a regular file within the size limit")
	}
	openedRoot, err := rootfs.OpenExactRoot(w.root)
	if err != nil {
		return nil, err
	}
	defer openedRoot.Close()
	file, err := openedRoot.OpenReadOnly(filepath.FromSlash(relative))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	before, err := file.Stat()
	if err != nil || !before.Mode().IsRegular() || !os.SameFile(expected, before) {
		return nil, apperror.New(apperror.CodeConflict, "workspace file changed while opening")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, err
	}
	after, err := file.Stat()
	if err != nil || int64(len(data)) != before.Size() || int64(len(data)) > maxBytes || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return nil, apperror.New(apperror.CodeConflict, "workspace file changed while reading")
	}
	return data, nil
}
