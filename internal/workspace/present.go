package workspace

import (
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

// ValidateDeliverables checks file references without reading their contents.
func ValidateDeliverables(root string, paths []string, policy AgentCodePathPolicy) error {
	if err := domain.ValidatePresentedFiles(paths); err != nil {
		return apperror.Wrap(apperror.CodeInvalidArgument, err.Error(), err)
	}
	workspace, err := openAgentWorkspace(root, policy)
	if err != nil {
		return err
	}
	for _, path := range paths {
		relative, err := normalizeAgentPath(path, false)
		if err != nil {
			return err
		}
		if workspace.blocked(relative, false, false) {
			return apperror.New(apperror.CodePolicyDenied, "a presented file is hidden, ignored or excluded")
		}
		_, info, err := workspace.resolve(relative, false)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return apperror.New(apperror.CodeFailedPrecondition, "present can only deliver regular files")
		}
	}
	return nil
}
