package fileedit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/idgen"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/redact"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/rootfs"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/tools"
)

const (
	MaxContentBytes = 256 * 1024
	// MaxDiffBytes bounds a persisted unified diff generated from two bounded
	// file versions, including per-line prefixes and headers.
	MaxDiffBytes            = 4*MaxContentBytes + 16*1024
	stagingFilePrefix       = ".universal-code-edit-"
	stagingCleanupScanLimit = 256
	StagingCleanupGrace     = 15 * time.Minute
)

type StagingCleanupResult struct {
	Removed int
	Pending bool
}

const (
	StatusProposed = "proposed"
	StatusApproved = "approved"
	StatusApplied  = "applied"
	StatusDenied   = "denied"
	StatusFailed   = "failed"
)

const (
	OperationReplace = "replace"
	OperationCreate  = "create"
	OperationMove    = "move"
	OperationDelete  = "delete"
)

const missingHash = "missing"

type Edit struct {
	ID                      string
	SessionID               string
	WorkspaceID             string
	Path                    string
	Operation               string
	DestinationPath         string
	Status                  string
	OriginalText            string
	ProposedText            string
	Diff                    string
	OriginalHash            string
	ProposedHash            string
	DestinationOriginalHash string
	DestinationProposedHash string
	Reason                  string
	SecretsRedacted         bool
	CreatedAt               time.Time
	UpdatedAt               time.Time
}

// Preview is the read-only FileEdit projection used by operator surfaces.
// It deliberately excludes the original and proposed file bodies.
type Preview struct {
	ID                      string
	SessionID               string
	WorkspaceID             string
	Path                    string
	Operation               string
	DestinationPath         string
	Status                  string
	Diff                    string
	OriginalHash            string
	ProposedHash            string
	DestinationOriginalHash string
	DestinationProposedHash string
	Reason                  string
	SecretsRedacted         bool
	CreatedAt               time.Time
	UpdatedAt               time.Time
}

func ValidStatus(status string) bool {
	switch status {
	case StatusProposed, StatusApproved, StatusApplied, StatusDenied, StatusFailed:
		return true
	default:
		return false
	}
}

type Proposal struct {
	// ID is optional for legacy callers. Interactive boundaries may supply one
	// stable Go-generated ID so an uncertain save can be reconciled safely.
	ID              string
	SessionID       string
	WorkspaceID     string
	WorkspaceRoot   string
	Path            string
	Operation       string
	DestinationPath string
	ProposedText    string
	// ExpectedOriginalHash binds an interactive proposal to the exact file
	// version issued by Go. Legacy agent proposals may leave it empty.
	ExpectedOriginalHash    string
	ExpectedDestinationHash string
}

func NormalizeOperation(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		value = OperationReplace
	}
	switch value {
	case OperationReplace, OperationCreate, OperationMove, OperationDelete:
		return value, nil
	default:
		return "", fmt.Errorf("unsupported file edit operation %q", value)
	}
}

func ApprovalToolName(edit Edit) string {
	switch edit.Operation {
	case OperationCreate:
		return "create_file"
	case OperationMove:
		return "move_file"
	case OperationDelete:
		return "delete_file"
	default:
		return "replace_file"
	}
}

type ListFilter struct {
	SessionID   string
	WorkspaceID string
	Status      string
}

type Store interface {
	SaveFileEdit(ctx context.Context, edit Edit) (Edit, error)
	GetFileEdit(ctx context.Context, id string) (Edit, error)
	ListFileEdits(ctx context.Context, filter ListFilter) ([]Edit, error)
}

type Manager struct {
	store Store
}

func NewManager(store Store) *Manager {
	return &Manager{store: store}
}

func (m *Manager) Propose(ctx context.Context, proposal Proposal) (Edit, error) {
	edit, err := m.PrepareProposal(ctx, proposal)
	if err != nil {
		return Edit{}, err
	}
	return m.store.SaveFileEdit(ctx, edit)
}

// PrepareProposal reads and verifies the exact current file without persisting
// a proposal or writing the workspace. Interactive callers can then insert the
// prepared edit atomically without resetting a concurrently reviewed proposal.
func (m *Manager) PrepareProposal(ctx context.Context, proposal Proposal) (Edit, error) {
	if m == nil || m.store == nil {
		return Edit{}, errors.New("file edit store is required")
	}
	proposal.WorkspaceID = strings.TrimSpace(proposal.WorkspaceID)
	if proposal.WorkspaceID == "" {
		return Edit{}, apperror.New(apperror.CodeInvalidArgument, "workspace id is required")
	}
	if proposal.WorkspaceRoot == "" {
		return Edit{}, apperror.New(apperror.CodeInvalidArgument, "workspace root is required")
	}
	operation, err := NormalizeOperation(proposal.Operation)
	if err != nil {
		return Edit{}, apperror.Wrap(apperror.CodeInvalidArgument, err.Error(), err)
	}
	if len([]byte(proposal.ProposedText)) > MaxContentBytes {
		return Edit{}, apperror.New(apperror.CodeInvalidArgument, fmt.Sprintf("proposed content exceeds %d bytes", MaxContentBytes))
	}
	if !utf8.ValidString(proposal.ProposedText) {
		return Edit{}, apperror.New(apperror.CodeInvalidArgument, "proposed content is not valid UTF-8 text")
	}

	relPath, err := normalizePath(proposal.Path)
	if err != nil {
		return Edit{}, apperror.Wrap(apperror.CodeInvalidArgument, err.Error(), err)
	}
	root, rootedPath, _, err := openWorkspaceRootForFile(proposal.WorkspaceRoot, relPath, operation == OperationCreate)
	if err != nil {
		return Edit{}, err
	}
	defer root.Close()
	original, exists, err := readProposalTextFromRoot(root, rootedPath)
	if err != nil {
		return Edit{}, err
	}
	originalHash := contentHash(original, exists)
	if proposal.ExpectedOriginalHash != "" &&
		proposal.ExpectedOriginalHash != originalHash {
		return Edit{}, apperror.New(apperror.CodeConflict,
			"workspace file changed after the proposal source was issued")
	}
	destinationPath := ""
	destinationOriginalHash := ""
	destinationProposedHash := ""
	proposedRaw := proposal.ProposedText
	switch operation {
	case OperationReplace:
		if !exists {
			// Preserve legacy replace_file behavior while recording a more exact
			// operation for new proposals that explicitly select create.
		}
	case OperationCreate:
		if exists {
			return Edit{}, apperror.New(apperror.CodeConflict, "create requires an absent target")
		}
		if proposal.ExpectedOriginalHash != missingHash {
			return Edit{}, apperror.New(apperror.CodeInvalidArgument, "create requires the missing hash")
		}
	case OperationMove:
		if !exists {
			return Edit{}, apperror.New(apperror.CodeConflict, "move source does not exist")
		}
		destinationPath, err = normalizePath(proposal.DestinationPath)
		if err != nil || destinationPath == relPath {
			return Edit{}, apperror.New(apperror.CodeInvalidArgument, "move destination path is invalid")
		}
		if _, resolveErr := tools.NewWorkspaceFS(proposal.WorkspaceRoot).
			ResolveForWrite(destinationPath); resolveErr != nil {
			return Edit{}, resolveErr
		}
		rootedDestination := filepath.FromSlash(destinationPath)
		current, destinationExists, readErr := readProposalTextFromRoot(root, rootedDestination)
		if readErr != nil {
			return Edit{}, readErr
		}
		destinationOriginalHash = contentHash(current, destinationExists)
		if proposal.ExpectedDestinationHash == "" {
			return Edit{}, apperror.New(apperror.CodeInvalidArgument, "move destination expected hash is required")
		}
		if proposal.ExpectedDestinationHash != destinationOriginalHash {
			return Edit{}, apperror.New(apperror.CodeConflict, "move destination changed after the proposal source was issued")
		}
		if destinationOriginalHash != missingHash {
			return Edit{}, apperror.New(apperror.CodeConflict, "move destination must be absent")
		}
		proposedRaw = ""
		destinationProposedHash = originalHash
	case OperationDelete:
		if !exists {
			return Edit{}, apperror.New(apperror.CodeConflict, "delete target does not exist")
		}
		if proposal.ProposedText != "" || proposal.DestinationPath != "" ||
			proposal.ExpectedDestinationHash != "" {
			return Edit{}, apperror.New(apperror.CodeInvalidArgument, "delete cannot contain replacement or destination data")
		}
		proposedRaw = ""
	}
	proposed := redact.String(proposedRaw)
	secretsRedacted := proposed != proposedRaw
	if operation == OperationReplace && exists && original == proposed {
		return Edit{}, apperror.New(apperror.CodeInvalidArgument, "proposed content does not change the file")
	}

	originalPreview := redact.String(original)
	diff := UnifiedDiff(relPath, originalPreview, proposed)
	proposedHash := contentHash(proposed, true)
	switch operation {
	case OperationMove:
		diff = fmt.Sprintf("move %s -> %s\nsource_sha256 %s\ndestination_expected %s\n",
			relPath, destinationPath, originalHash, destinationOriginalHash)
		proposedHash = missingHash
	case OperationDelete:
		diff = fmt.Sprintf("delete %s\nexpected_sha256 %s\nsize_bytes %d\n",
			relPath, originalHash, len([]byte(original)))
		proposedHash = missingHash
	case OperationReplace:
		if exists && original != proposed && originalPreview == proposed {
			diff = redactedChangeDiff(relPath)
		}
	}
	editID := strings.TrimSpace(proposal.ID)
	if editID == "" {
		editID = newID("edit")
	} else if editID != proposal.ID || !validProposedEditID(editID) {
		return Edit{}, apperror.New(apperror.CodeInvalidArgument, "file edit proposal id is invalid")
	}
	now := time.Now().UTC()
	edit := Edit{
		ID:                      editID,
		SessionID:               strings.TrimSpace(proposal.SessionID),
		WorkspaceID:             proposal.WorkspaceID,
		Path:                    relPath,
		Operation:               operation,
		DestinationPath:         destinationPath,
		Status:                  StatusProposed,
		OriginalText:            originalPreview,
		ProposedText:            proposed,
		Diff:                    diff,
		OriginalHash:            originalHash,
		ProposedHash:            proposedHash,
		DestinationOriginalHash: destinationOriginalHash,
		DestinationProposedHash: destinationProposedHash,
		SecretsRedacted:         secretsRedacted || originalPreview != original,
		CreatedAt:               now,
		UpdatedAt:               now,
	}
	return edit, nil
}

func (m *Manager) Approve(ctx context.Context, id string, workspaceRoot string) (Edit, error) {
	return m.ApproveWithPreWriteCheck(ctx, id, workspaceRoot, nil)
}

// ApproveWithPreWriteCheck rechecks a live automatic authorization before the
// first workspace mutation and again immediately before atomic publication.
// An error leaves the existing durable approval available for safe recovery.
func (m *Manager) ApproveWithPreWriteCheck(ctx context.Context, id string,
	workspaceRoot string, preWrite func() error,
) (Edit, error) {
	edit, err := m.store.GetFileEdit(ctx, strings.TrimSpace(id))
	if err != nil {
		return Edit{}, err
	}
	if edit.Status == StatusApplied {
		return edit, nil
	}
	if edit.Status != StatusProposed && edit.Status != StatusApproved {
		return Edit{}, fmt.Errorf("file edit %s is %s, not %s", edit.ID, edit.Status, StatusProposed)
	}
	if strings.TrimSpace(workspaceRoot) == "" {
		return Edit{}, errors.New("workspace root is required")
	}
	operation, err := NormalizeOperation(edit.Operation)
	if err != nil {
		return m.fail(ctx, edit, err)
	}
	edit.Operation = operation
	switch operation {
	case OperationMove:
		return m.approveMove(ctx, edit, workspaceRoot, preWrite)
	case OperationDelete:
		return m.approveDelete(ctx, edit, workspaceRoot, preWrite)
	}
	if contentHash(edit.ProposedText, true) != edit.ProposedHash {
		return m.fail(ctx, edit, errors.New("stored proposed content failed integrity validation"))
	}

	root, rootedPath, target, err := openWorkspaceRootForFile(workspaceRoot, edit.Path, operation == OperationCreate)
	if err != nil {
		return m.fail(ctx, edit, err)
	}
	defer root.Close()
	current, exists, err := readCurrentTextFromRoot(root, rootedPath)
	if err != nil {
		return m.fail(ctx, edit, err)
	}
	currentHash := contentHash(current, exists)
	if currentHash == edit.ProposedHash {
		edit.Status = StatusApplied
		edit.Reason = ""
		edit.UpdatedAt = time.Now().UTC()
		return m.store.SaveFileEdit(ctx, edit)
	}
	if currentHash != edit.OriginalHash {
		return m.fail(ctx, edit, apperror.New(apperror.CodeConflict,
			"workspace file changed after the proposal; refusing to overwrite"))
	}

	edit.Status = StatusApproved
	edit.Reason = ""
	edit.UpdatedAt = time.Now().UTC()
	edit, err = m.store.SaveFileEdit(ctx, edit)
	if err != nil {
		return Edit{}, err
	}
	if preWrite != nil {
		if err := preWrite(); err != nil {
			return Edit{}, err
		}
	}
	if operation == OperationCreate {
		if createErr := prepareCreateDirectories(root, workspaceRoot, rootedPath); createErr != nil {
			return m.fail(ctx, edit, createErr)
		}
	}
	fs := tools.NewWorkspaceFS(workspaceRoot)
	if err := checkEditPath(fs, edit.Path, target,
		"workspace path changed during approval; refusing to write"); err != nil {
		return m.fail(ctx, edit, err)
	}
	if err := checkEditHash(root, rootedPath, edit.OriginalHash,
		"workspace file changed during approval; refusing to overwrite"); err != nil {
		return m.fail(ctx, edit, err)
	}
	mode := os.FileMode(0o644)
	if info, statErr := root.Stat(rootedPath); statErr == nil {
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(statErr) {
		return m.fail(ctx, edit, statErr)
	}
	stagedPath, err := stageAtomicReplacement(root, rootedPath, edit.ProposedText, mode)
	if err != nil {
		return m.fail(ctx, edit, err)
	}
	defer func() {
		if stagedPath != "" {
			_ = root.Remove(stagedPath)
		}
	}()
	if err := checkEditPath(fs, edit.Path, target,
		"workspace path changed before atomic replacement; refusing to write"); err != nil {
		return m.fail(ctx, edit, err)
	}
	if err := checkEditHash(root, rootedPath, edit.OriginalHash,
		"workspace file changed before atomic replacement; refusing to overwrite"); err != nil {
		return m.fail(ctx, edit, err)
	}
	if preWrite != nil {
		if err := preWrite(); err != nil {
			return Edit{}, err
		}
	}
	// A live authorization check may block on a database or policy adapter.
	// Re-read the target after it returns, just as the move path does.
	if err := checkEditPath(fs, edit.Path, target,
		"workspace path changed after authorization check"); err != nil {
		return m.fail(ctx, edit, err)
	}
	if err := checkEditHash(root, rootedPath, edit.OriginalHash,
		"workspace file changed after authorization check"); err != nil {
		return m.fail(ctx, edit, err)
	}
	if operation == OperationCreate || edit.OriginalHash == missingHash {
		// Linking the completed staging inode into an absent target is an
		// atomic no-clobber publish. A concurrent creator therefore wins and
		// this proposal fails closed instead of overwriting its file.
		if err := root.Link(stagedPath, rootedPath); err != nil {
			return m.fail(ctx, edit, classifyLinkConflict(err, "workspace create target already exists"))
		}
		if err := root.Remove(stagedPath); err != nil {
			// Post-publish: the target already holds the proposed content;
			// the entry gate reconciles an approved record on retry.
			return edit, err
		}
	} else if err := root.Rename(stagedPath, rootedPath); err != nil {
		return m.fail(ctx, edit, err)
	}
	stagedPath = ""
	syncRootParentDirectory(root, rootedPath)

	// The publish primitive succeeded: the workspace now holds the proposed
	// content, so a post-publish verification error must NOT downgrade the
	// record to terminal StatusFailed — the file says applied while the
	// record would say failed forever. Return the error with the record left
	// in its reconcilable approved state; the hash-based recovery paths
	// reconcile it on retry.
	if err := verifyPublishedTextFn(root, rootedPath, edit.ProposedHash); err != nil {
		return edit, err
	}
	edit.Status = StatusApplied
	edit.Reason = ""
	edit.UpdatedAt = time.Now().UTC()
	return m.store.SaveFileEdit(ctx, edit)
}

func (m *Manager) approveMove(ctx context.Context, edit Edit,
	workspaceRoot string, preWrite func() error,
) (Edit, error) {
	if edit.DestinationPath == "" || edit.DestinationPath == edit.Path ||
		edit.ProposedHash != missingHash || edit.DestinationOriginalHash != missingHash ||
		!validDigest(edit.OriginalHash) || edit.DestinationProposedHash != edit.OriginalHash {
		return m.fail(ctx, edit, errors.New("stored move proposal failed integrity validation"))
	}
	root, rootedSource, source, err := openWorkspaceRootForFile(workspaceRoot, edit.Path)
	if err != nil {
		return m.fail(ctx, edit, err)
	}
	defer root.Close()
	fs := tools.NewWorkspaceFS(workspaceRoot)
	destination, err := fs.ResolveForWrite(edit.DestinationPath)
	if err != nil {
		return m.fail(ctx, edit, err)
	}
	rootedDestination := filepath.FromSlash(edit.DestinationPath)
	sourceHash, err := currentHashFromRoot(root, rootedSource)
	if err != nil {
		return m.fail(ctx, edit, err)
	}
	destinationHash, err := currentHashFromRoot(root, rootedDestination)
	if err != nil {
		return m.fail(ctx, edit, err)
	}
	if sourceHash == missingHash && destinationHash == edit.DestinationProposedHash {
		edit.Status = StatusApplied
		edit.Reason = ""
		edit.UpdatedAt = time.Now().UTC()
		return m.store.SaveFileEdit(ctx, edit)
	}
	linkedRecovery := sourceHash == edit.OriginalHash &&
		destinationHash == edit.DestinationProposedHash
	if linkedRecovery {
		if err := checkEditIdentity(root, rootedSource, rootedDestination,
			"workspace move destination is not the recoverable source link"); err != nil {
			return m.fail(ctx, edit, err)
		}
	} else if sourceHash != edit.OriginalHash ||
		destinationHash != edit.DestinationOriginalHash {
		return m.fail(ctx, edit, apperror.New(apperror.CodeConflict,
			"workspace move source or destination changed; refusing to rename"))
	}
	edit.Status = StatusApproved
	edit.Reason = ""
	edit.UpdatedAt = time.Now().UTC()
	edit, err = m.store.SaveFileEdit(ctx, edit)
	if err != nil {
		return Edit{}, err
	}
	if err := checkEditPath(fs, edit.Path, source,
		"workspace move source changed during approval"); err != nil {
		return m.fail(ctx, edit, err)
	}
	if err := checkEditPath(fs, edit.DestinationPath, destination,
		"workspace move destination changed during approval"); err != nil {
		return m.fail(ctx, edit, err)
	}
	// The destination must start absent. After publication it must be the
	// hard link to the source, including when an interrupted move resumes.
	checkFiles := func(linked bool, message string) error {
		if err := checkEditHash(root, rootedSource, edit.OriginalHash, message); err != nil {
			return err
		}
		if !linked {
			return checkEditHash(root, rootedDestination, edit.DestinationOriginalHash, message)
		}
		if err := checkEditHash(root, rootedDestination, edit.DestinationProposedHash, message); err != nil {
			return err
		}
		return checkEditIdentity(root, rootedSource, rootedDestination, message)
	}
	if !linkedRecovery {
		if err := checkFiles(false, "workspace move changed before no-clobber publish; refusing to continue"); err != nil {
			return m.fail(ctx, edit, err)
		}
		if preWrite != nil {
			if err := preWrite(); err != nil {
				return Edit{}, err
			}
		}
		if err := checkEditPath(fs, edit.Path, source,
			"workspace move source changed after authorization check"); err != nil {
			return m.fail(ctx, edit, err)
		}
		if err := checkEditPath(fs, edit.DestinationPath, destination,
			"workspace move destination changed after authorization check"); err != nil {
			return m.fail(ctx, edit, err)
		}
		if err := checkFiles(false, "workspace move changed after authorization check; refusing to publish"); err != nil {
			return m.fail(ctx, edit, err)
		}
		// A hard-link publish is atomic and cannot replace a destination that
		// appeared after the hash check. Removing the source completes the move;
		// a crash between these steps leaves a recognizable, recoverable pair.
		if err := root.Link(rootedSource, rootedDestination); err != nil {
			return m.fail(ctx, edit, classifyLinkConflict(err, "workspace move destination already exists"))
		}
		if err := checkFiles(true, "workspace move changed during no-clobber publish"); err != nil {
			return m.fail(ctx, edit, err)
		}
	}
	// Moving is a two-step publish. Recheck both the live authorization and
	// the recoverable hard-link identity immediately before deleting the
	// source. This check also covers a restart that found both linked paths.
	if preWrite != nil {
		if err := preWrite(); err != nil {
			return Edit{}, err
		}
	}
	if err := checkEditPath(fs, edit.Path, source,
		"workspace move source changed before source removal"); err != nil {
		return m.fail(ctx, edit, err)
	}
	if err := checkEditPath(fs, edit.DestinationPath, destination,
		"workspace move destination changed before source removal"); err != nil {
		return m.fail(ctx, edit, err)
	}
	if err := checkFiles(true, "workspace move changed before source removal; refusing to continue"); err != nil {
		return m.fail(ctx, edit, err)
	}
	if err := root.Remove(rootedSource); err != nil {
		if sourceHashAfter, hashErr := currentHashFromRoot(root, rootedSource); hashErr != nil || sourceHashAfter != missingHash {
			return m.fail(ctx, edit, err)
		}
	}
	syncRootParentDirectory(root, rootedSource)
	if filepath.Dir(destination) != filepath.Dir(source) {
		syncRootParentDirectory(root, rootedDestination)
	}
	if err := verifyPublishedMoveFn(root, rootedSource, rootedDestination,
		edit.DestinationProposedHash); err != nil {
		// Post-publish: the source is already removed, so the move happened.
		// Leave the record reconcilable instead of sealing StatusFailed.
		return edit, err
	}
	edit.Status = StatusApplied
	edit.UpdatedAt = time.Now().UTC()
	return m.store.SaveFileEdit(ctx, edit)
}

func (m *Manager) approveDelete(ctx context.Context, edit Edit,
	workspaceRoot string, preWrite func() error,
) (Edit, error) {
	if edit.DestinationPath != "" || edit.DestinationOriginalHash != "" ||
		edit.DestinationProposedHash != "" || edit.ProposedHash != missingHash ||
		!validDigest(edit.OriginalHash) {
		return m.fail(ctx, edit, errors.New("stored delete proposal failed integrity validation"))
	}
	root, rootedPath, target, err := openWorkspaceRootForFile(workspaceRoot, edit.Path)
	if err != nil {
		return m.fail(ctx, edit, err)
	}
	defer root.Close()
	currentHash, err := currentHashFromRoot(root, rootedPath)
	if err != nil {
		return m.fail(ctx, edit, err)
	}
	if currentHash == missingHash {
		edit.Status = StatusApplied
		edit.Reason = ""
		edit.UpdatedAt = time.Now().UTC()
		return m.store.SaveFileEdit(ctx, edit)
	}
	if currentHash != edit.OriginalHash {
		return m.fail(ctx, edit, apperror.New(apperror.CodeConflict,
			"workspace delete target changed; refusing to remove"))
	}
	edit.Status = StatusApproved
	edit.Reason = ""
	edit.UpdatedAt = time.Now().UTC()
	edit, err = m.store.SaveFileEdit(ctx, edit)
	if err != nil {
		return Edit{}, err
	}
	fs := tools.NewWorkspaceFS(workspaceRoot)
	if err := checkEditPath(fs, edit.Path, target,
		"workspace delete target changed during approval"); err != nil {
		return m.fail(ctx, edit, err)
	}
	if err := checkEditHash(root, rootedPath, edit.OriginalHash,
		"workspace delete target changed before removal; refusing to continue"); err != nil {
		return m.fail(ctx, edit, err)
	}
	if preWrite != nil {
		if err := preWrite(); err != nil {
			return Edit{}, err
		}
	}
	if err := checkEditPath(fs, edit.Path, target,
		"workspace delete target changed after authorization check"); err != nil {
		return m.fail(ctx, edit, err)
	}
	if err := checkEditHash(root, rootedPath, edit.OriginalHash,
		"workspace delete content changed after authorization check"); err != nil {
		return m.fail(ctx, edit, err)
	}
	if err := root.Remove(rootedPath); err != nil {
		return m.fail(ctx, edit, err)
	}
	syncRootParentDirectory(root, rootedPath)
	if err := verifyPublishedDeleteFn(root, rootedPath); err != nil {
		// Post-publish: the target is already removed, so the deletion
		// happened. Leave the record reconcilable instead of sealing
		// StatusFailed.
		return edit, err
	}
	edit.Status = StatusApplied
	edit.UpdatedAt = time.Now().UTC()
	return m.store.SaveFileEdit(ctx, edit)
}

func stageAtomicReplacement(root *rootfs.ExactRoot, target string, content string,
	mode os.FileMode,
) (string, error) {
	if root == nil {
		return "", errors.New("workspace root handle is required")
	}
	var file *os.File
	var path string
	for attempt := 0; attempt < 32; attempt++ {
		path = filepath.Join(filepath.Dir(target), stagingFilePrefix+newID("stage"))
		var err error
		file, err = root.CreateExclusive(path, 0o600)
		if err == nil {
			break
		}
		if !os.IsExist(err) {
			return "", err
		}
	}
	if file == nil {
		return "", errors.New("could not allocate a unique workspace staging file")
	}
	complete := false
	defer func() {
		if !complete {
			_ = file.Close()
			_ = root.Remove(path)
		}
	}()
	if _, err := io.WriteString(file, content); err != nil {
		return "", err
	}
	if err := file.Chmod(mode); err != nil {
		return "", err
	}
	if err := file.Sync(); err != nil {
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	complete = true
	return path, nil
}

// CleanupStaleStaging removes only old regular internal staging files whose
// exact bytes match this approved proposal. Fresh files are left alone so a
// concurrent retry cannot lose an in-progress atomic replacement.
func CleanupStaleStaging(workspaceRoot string, path string, proposedHash string,
	now time.Time,
) (StagingCleanupResult, error) {
	if !validDigest(proposedHash) || now.IsZero() {
		return StagingCleanupResult{}, errors.New("staging cleanup digest and time are required")
	}
	root, rootedTarget, _, err := openWorkspaceRootForFile(workspaceRoot, path)
	if err != nil {
		return StagingCleanupResult{}, err
	}
	defer root.Close()
	directoryPath := filepath.Dir(rootedTarget)
	directory, err := root.Open(directoryPath)
	if err != nil {
		return StagingCleanupResult{}, err
	}
	defer directory.Close()
	entries, err := directory.ReadDir(stagingCleanupScanLimit + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return StagingCleanupResult{}, err
	}
	result := StagingCleanupResult{Pending: len(entries) > stagingCleanupScanLimit}
	if len(entries) > stagingCleanupScanLimit {
		entries = entries[:stagingCleanupScanLimit]
	}
	cutoff := now.UTC().Add(-StagingCleanupGrace)
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), stagingFilePrefix) {
			continue
		}
		candidate := filepath.Join(directoryPath, entry.Name())
		info, infoErr := root.Lstat(candidate)
		if infoErr != nil {
			if !os.IsNotExist(infoErr) {
				result.Pending = true
			}
			continue
		}
		if !info.Mode().IsRegular() || info.Size() < 0 || info.Size() > MaxContentBytes ||
			!info.ModTime().Before(cutoff) {
			result.Pending = true
			continue
		}
		matches, matchErr := stagingFileMatches(root, candidate, info, proposedHash)
		if matchErr != nil {
			result.Pending = true
			continue
		}
		if !matches {
			continue
		}
		latest, latestErr := root.Lstat(candidate)
		if latestErr != nil {
			if !os.IsNotExist(latestErr) {
				result.Pending = true
			}
			continue
		}
		if !os.SameFile(info, latest) || !latest.Mode().IsRegular() {
			result.Pending = true
			continue
		}
		if removeErr := root.Remove(candidate); removeErr != nil {
			result.Pending = true
			continue
		}
		result.Removed++
	}
	return result, nil
}

// InspectStaging reports whether cleanup may still be required without
// deleting or modifying any directory entry.
func InspectStaging(workspaceRoot string, path string, proposedHash string,
	now time.Time,
) (StagingCleanupResult, error) {
	if !validDigest(proposedHash) || now.IsZero() {
		return StagingCleanupResult{}, errors.New("staging inspection digest and time are required")
	}
	root, rootedTarget, _, err := openWorkspaceRootForFile(workspaceRoot, path)
	if err != nil {
		return StagingCleanupResult{}, err
	}
	defer root.Close()
	directoryPath := filepath.Dir(rootedTarget)
	directory, err := root.Open(directoryPath)
	if err != nil {
		return StagingCleanupResult{}, err
	}
	defer directory.Close()
	entries, err := directory.ReadDir(stagingCleanupScanLimit + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return StagingCleanupResult{}, err
	}
	result := StagingCleanupResult{Pending: len(entries) > stagingCleanupScanLimit}
	if len(entries) > stagingCleanupScanLimit {
		entries = entries[:stagingCleanupScanLimit]
	}
	cutoff := now.UTC().Add(-StagingCleanupGrace)
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), stagingFilePrefix) {
			continue
		}
		candidate := filepath.Join(directoryPath, entry.Name())
		info, infoErr := root.Lstat(candidate)
		if infoErr != nil || !info.Mode().IsRegular() || info.Size() < 0 ||
			info.Size() > MaxContentBytes || !info.ModTime().Before(cutoff) {
			result.Pending = true
			continue
		}
		matches, matchErr := stagingFileMatches(root, candidate, info, proposedHash)
		if matchErr != nil {
			result.Pending = true
			continue
		}
		if matches {
			result.Pending = true
		}
	}
	return result, nil
}

func stagingFileMatches(root *rootfs.ExactRoot, path string, expected os.FileInfo,
	proposedHash string,
) (bool, error) {
	file, err := root.Open(path)
	if err != nil {
		return false, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return false, err
	}
	if !os.SameFile(expected, opened) || !opened.Mode().IsRegular() {
		return false, nil
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxContentBytes+1))
	if err != nil {
		return false, err
	}
	if len(data) > MaxContentBytes {
		return false, nil
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) == proposedHash, nil
}

func syncRootParentDirectory(root *rootfs.ExactRoot, path string) {
	if root == nil {
		return
	}
	directory, err := root.Open(filepath.Dir(path))
	if err != nil {
		return
	}
	_ = directory.Sync()
	_ = directory.Close()
}

// ApproveIntent records an operator review without touching the workspace.
// Applying the approved proposal remains a separate operation that must call
// Approve with an independently authorized workspace root.
func (m *Manager) ApproveIntent(ctx context.Context, id string) (Edit, error) {
	if m == nil || m.store == nil {
		return Edit{}, errors.New("file edit store is required")
	}
	edit, err := m.store.GetFileEdit(ctx, strings.TrimSpace(id))
	if err != nil {
		return Edit{}, err
	}
	if edit.Status == StatusApproved {
		return edit, nil
	}
	edit, err = PrepareReview(edit, true, "", time.Now().UTC())
	if err != nil {
		return Edit{}, err
	}
	return m.store.SaveFileEdit(ctx, edit)
}

// PrepareReview validates and prepares a review without writing the workspace
// or storage. Durable reviewers can commit it with the exact approval decision.
func PrepareReview(edit Edit, approve bool, reason string, now time.Time) (Edit, error) {
	if edit.Status != StatusProposed {
		return Edit{}, fmt.Errorf("file edit %s is %s, not %s", edit.ID, edit.Status, StatusProposed)
	}
	if !approve {
		edit.Status = StatusDenied
		edit.Reason = redact.String(strings.TrimSpace(reason))
		edit.UpdatedAt = now
		return edit, nil
	}
	operation, err := NormalizeOperation(edit.Operation)
	if err != nil {
		return Edit{}, err
	}
	edit.Operation = operation
	if operation != OperationMove && operation != OperationDelete &&
		contentHash(edit.ProposedText, true) != edit.ProposedHash {
		return Edit{}, errors.New("stored proposed content failed integrity validation")
	}
	if operation == OperationMove && (edit.ProposedHash != missingHash ||
		edit.DestinationProposedHash != edit.OriginalHash) {
		return Edit{}, errors.New("stored move proposal failed integrity validation")
	}
	if operation == OperationDelete && edit.ProposedHash != missingHash {
		return Edit{}, errors.New("stored delete proposal failed integrity validation")
	}
	edit.Status = StatusApproved
	edit.Reason = ""
	edit.UpdatedAt = now
	return edit, nil
}

func (m *Manager) Deny(ctx context.Context, id string, reason string) (Edit, error) {
	edit, err := m.store.GetFileEdit(ctx, strings.TrimSpace(id))
	if err != nil {
		return Edit{}, err
	}
	if edit.Status == StatusDenied {
		return edit, nil
	}
	edit, err = PrepareReview(edit, false, reason, time.Now().UTC())
	if err != nil {
		return Edit{}, err
	}
	return m.store.SaveFileEdit(ctx, edit)
}

func (m *Manager) Get(ctx context.Context, id string) (Edit, error) {
	return m.store.GetFileEdit(ctx, strings.TrimSpace(id))
}

func (m *Manager) List(ctx context.Context, filter ListFilter) ([]Edit, error) {
	return m.store.ListFileEdits(ctx, filter)
}

func (m *Manager) fail(ctx context.Context, edit Edit, cause error) (Edit, error) {
	var readErr *workspaceReadError
	if errors.As(cause, &readErr) && readErr.changed {
		cause = apperror.Wrap(apperror.CodeConflict, cause.Error(), cause)
	}
	if edit.Operation == OperationCreate {
		cause = fmt.Errorf("%w; newly created parent directories, if any, are retained", cause)
	}
	edit.Status = StatusFailed
	edit.Reason = redact.String(cause.Error())
	edit.UpdatedAt = time.Now().UTC()
	saved, saveErr := m.store.SaveFileEdit(ctx, edit)
	if saveErr != nil {
		return Edit{}, errors.Join(cause, saveErr)
	}
	return saved, cause
}

func normalizePath(path string) (string, error) {
	if !utf8.ValidString(path) || strings.ContainsFunc(path, unicode.IsControl) {
		return "", errors.New("file path must be valid text without control characters")
	}
	if path == "" || path == "." {
		return "", errors.New("file path is required")
	}
	if filepath.IsAbs(path) || filepath.VolumeName(path) != "" {
		return "", errors.New("path must be relative to the workspace")
	}
	clean := filepath.Clean(path)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("path escapes workspace: %s", path)
	}
	if !filepath.IsLocal(clean) {
		return "", errors.New("path must be relative to the workspace")
	}
	return filepath.ToSlash(clean), nil
}

func openWorkspaceRootForFile(workspaceRoot string, path string, createParents ...bool) (
	*rootfs.ExactRoot, string, string, error,
) {
	relPath, err := normalizePath(path)
	if err != nil {
		return nil, "", "", err
	}
	fs := tools.NewWorkspaceFS(workspaceRoot)
	resolve := fs.ResolveForWrite
	if len(createParents) != 0 && createParents[0] {
		resolve = fs.ResolveForCreate
	}
	target, err := resolve(relPath)
	if err != nil {
		return nil, "", "", err
	}
	canonicalRoot, err := rootfs.EvalExactSymlinks(workspaceRoot)
	if err != nil {
		return nil, "", "", err
	}
	root, err := rootfs.OpenExactRoot(canonicalRoot)
	if err != nil {
		return nil, "", "", err
	}
	fail := func(cause error) (*rootfs.ExactRoot, string, string, error) {
		_ = root.Close()
		return nil, "", "", cause
	}
	latestTarget, err := resolve(relPath)
	if err != nil {
		return fail(err)
	}
	if latestTarget != target {
		return fail(apperror.New(apperror.CodeConflict, "workspace path changed while opening its root handle"))
	}
	openedInfo, err := root.Stat(".")
	if err != nil {
		return fail(err)
	}
	currentInfo, err := os.Lstat(canonicalRoot)
	if errors.Is(err, os.ErrNotExist) {
		return fail(apperror.Wrap(apperror.CodeConflict, "workspace root changed while opening its root handle", err))
	}
	if err != nil {
		return fail(err)
	}
	if !currentInfo.IsDir() ||
		currentInfo.Mode()&os.ModeSymlink != 0 || !os.SameFile(openedInfo, currentInfo) {
		return fail(apperror.New(apperror.CodeConflict, "workspace root changed while opening its root handle"))
	}
	return root, filepath.FromSlash(relPath), target, nil
}

// workspaceReadError records a proven read limitation without making it
// recoverable in approval/apply paths, where a write may already have happened.
type workspaceReadError struct {
	message string
	changed bool
}

func (e *workspaceReadError) Error() string { return e.message }

func readProposalTextFromRoot(root *rootfs.ExactRoot, path string) (string, bool, error) {
	content, exists, err := readCurrentTextFromRoot(root, path)
	if known, ok := err.(*workspaceReadError); ok {
		code := apperror.CodeFailedPrecondition
		if known.changed {
			code = apperror.CodeConflict
		}
		return content, exists, apperror.Wrap(code, known.Error(), known)
	}
	return content, exists, err
}

var verifyPublishedTextFn = verifyPublishedText

// verifyPublishedText re-reads a just-published replacement and checks its
// content hash against the proposal.
func verifyPublishedText(root *rootfs.ExactRoot, path string, proposedHash string) error {
	written, writtenExists, err := readCurrentTextFromRoot(root, path)
	if err != nil {
		return err
	}
	if contentHash(written, writtenExists) != proposedHash {
		return errors.New("written file failed integrity validation")
	}
	return nil
}

var verifyPublishedMoveFn = verifyPublishedMove

// verifyPublishedMove re-reads a just-completed move: the source must be
// gone and the destination must hold the proposed content.
func verifyPublishedMove(root *rootfs.ExactRoot, rootedSource, rootedDestination, destinationProposedHash string) error {
	finalSourceHash, sourceErr := currentHashFromRoot(root, rootedSource)
	finalDestinationHash, destinationErr := currentHashFromRoot(root, rootedDestination)
	if sourceErr != nil || destinationErr != nil || finalSourceHash != missingHash ||
		finalDestinationHash != destinationProposedHash {
		return errors.New("workspace move failed final hash verification")
	}
	return nil
}

var verifyPublishedDeleteFn = verifyPublishedDelete

// verifyPublishedDelete re-reads a just-removed target and requires absence.
func verifyPublishedDelete(root *rootfs.ExactRoot, path string) error {
	finalHash, err := currentHashFromRoot(root, path)
	if err != nil || finalHash != missingHash {
		return errors.New("workspace delete failed final hash verification")
	}
	return nil
}

func readCurrentTextFromRoot(root *rootfs.ExactRoot, path string) (string, bool, error) {
	if root == nil {
		return "", false, errors.New("workspace root handle is required")
	}
	expected, err := root.Lstat(path)
	if os.IsNotExist(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if !expected.Mode().IsRegular() || expected.Mode()&os.ModeSymlink != 0 {
		return "", false, &workspaceReadError{message: fmt.Sprintf("%s is not a regular workspace file", path)}
	}
	file, err := root.Open(path)
	if os.IsNotExist(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return "", false, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(expected, opened) {
		return "", false, &workspaceReadError{message: "workspace file changed while it was opened", changed: true}
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxContentBytes+1))
	if err != nil {
		return "", false, err
	}
	if len(data) > MaxContentBytes {
		return "", false, &workspaceReadError{message: fmt.Sprintf("file exceeds %d bytes", MaxContentBytes)}
	}
	if !utf8.Valid(data) {
		return "", false, &workspaceReadError{message: "file is not valid UTF-8 text"}
	}
	return string(data), true, nil
}

func currentHashFromRoot(root *rootfs.ExactRoot, path string) (string, error) {
	current, exists, err := readCurrentTextFromRoot(root, path)
	if err != nil {
		return "", err
	}
	return contentHash(current, exists), nil
}

// Rechecks preserve inspection errors and classify observed mismatches as conflicts.
func checkEditPath(fs tools.WorkspaceFS, path, expected, message string) error {
	current, err := fs.ResolveForWrite(path)
	if err != nil {
		return err
	}
	if current != expected {
		return apperror.New(apperror.CodeConflict, message)
	}
	return nil
}

func checkEditHash(root *rootfs.ExactRoot, path, expected, message string) error {
	current, err := currentHashFromRoot(root, path)
	if err != nil {
		return err
	}
	if current != expected {
		return apperror.New(apperror.CodeConflict, message)
	}
	return nil
}

func checkEditIdentity(root *rootfs.ExactRoot, left, right, message string) error {
	same, err := sameRootFile(root, left, right)
	if errors.Is(err, os.ErrNotExist) {
		return apperror.Wrap(apperror.CodeConflict, message, err)
	}
	if err != nil {
		return err
	}
	if !same {
		return apperror.New(apperror.CodeConflict, message)
	}
	return nil
}

func classifyLinkConflict(err error, message string) error {
	if errors.Is(err, os.ErrExist) {
		return apperror.Wrap(apperror.CodeConflict, message, err)
	}
	return err
}

func sameRootFile(root *rootfs.ExactRoot, left string, right string) (bool, error) {
	leftInfo, err := root.Stat(left)
	if err != nil {
		return false, err
	}
	rightInfo, err := root.Stat(right)
	if err != nil {
		return false, err
	}
	return leftInfo.Mode().IsRegular() && rightInfo.Mode().IsRegular() &&
		os.SameFile(leftInfo, rightInfo), nil
}

func contentHash(content string, exists bool) string {
	if !exists {
		return missingHash
	}
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func HashText(content string) string {
	return contentHash(content, true)
}

// CurrentHash resolves a persisted workspace-relative path through the same
// workspace boundary used for writes and returns either its SHA-256 or the
// stable "missing" sentinel.
func CurrentHash(workspaceRoot string, path string) (string, error) {
	return currentHash(workspaceRoot, path, false)
}

// CurrentCreateHash is read-only and treats an absent parent suffix as an
// absent create target. Existing-path integrity checks are unchanged.
func CurrentCreateHash(workspaceRoot string, path string) (string, error) {
	return currentHash(workspaceRoot, path, true)
}

func currentHash(workspaceRoot string, path string, createParents bool) (string, error) {
	if strings.TrimSpace(workspaceRoot) == "" {
		return "", errors.New("workspace root is required")
	}
	relPath, err := normalizePath(path)
	if err != nil {
		return "", err
	}
	root, rootedPath, _, err := openWorkspaceRootForFile(workspaceRoot, relPath, createParents)
	if err != nil {
		return "", err
	}
	defer root.Close()
	return currentHashFromRoot(root, rootedPath)
}

func newID(prefix string) string {
	return idgen.New(prefix)
}

func validProposedEditID(value string) bool {
	if len(value) < len("edit-")+1 || len(value) > 64 || !strings.HasPrefix(value, "edit-") {
		return false
	}
	for _, current := range value {
		if !((current >= 'a' && current <= 'z') || (current >= '0' && current <= '9') ||
			current == '-') {
			return false
		}
	}
	return true
}
