package domain

// Office results reference immutable file or image bytes. RootFingerprint
// identifies the effective file workspace, including isolated Run worktrees.
type OfficeDocumentResult struct {
	Version         string                   `json:"version"`
	Source          string                   `json:"source"`
	FileWorkspaceID string                   `json:"file_workspace_id"`
	RootFingerprint string                   `json:"root_fingerprint"`
	Image           *WorkspaceImage          `json:"image,omitempty"`
	File            *WorkspaceFileAttachment `json:"file,omitempty"`
}
