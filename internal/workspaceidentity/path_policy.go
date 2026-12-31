package workspaceidentity

import (
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
)

const (
	ProjectConfigDirectory         = ".universal-code"
	PreviousProjectConfigDirectory = ".prayu"
)

// PathPolicy narrows agent file access using the Run's pinned project
// configuration. Patterns are root-relative; matching a directory excludes all
// descendants. Neither include_hidden nor .gitignore negation overrides it.
type PathPolicy struct {
	ExcludePaths []string
}

func (p PathPolicy) Validate() error {
	if len(p.ExcludePaths) > 64 {
		return apperror.New(apperror.CodeInvalidArgument, "too many project exclusion patterns")
	}
	for _, pattern := range p.ExcludePaths {
		if pattern == "" || len(pattern) > 1024 || !utf8.ValidString(pattern) ||
			pattern != strings.TrimSpace(pattern) || strings.ContainsAny(pattern, `\:`) ||
			strings.HasPrefix(pattern, "/") || path.Clean(pattern) != pattern || pattern == "." {
			return apperror.New(apperror.CodeInvalidArgument, "invalid project exclusion pattern")
		}
		for _, component := range strings.Split(pattern, "/") {
			if component == ".." {
				return apperror.New(apperror.CodeInvalidArgument, "project exclusion cannot leave the workspace")
			}
			if _, err := path.Match(component, "probe"); err != nil {
				return apperror.New(apperror.CodeInvalidArgument, "invalid project exclusion glob")
			}
		}
		for _, r := range pattern {
			if unicode.IsControl(r) {
				return apperror.New(apperror.CodeInvalidArgument, "project exclusion contains control characters")
			}
		}
	}
	return nil
}

// Check also covers paths that do not exist yet, such as new files and move
// destinations. Callers retain their normal path resolution and permission checks.
func (p PathPolicy) Check(requested string) error {
	if err := p.Validate(); err != nil {
		return err
	}
	relative := requested
	if relative == "" {
		relative = "."
	}
	if !utf8.ValidString(relative) || len(relative) > 4096 || path.Clean(relative) != relative ||
		strings.HasPrefix(relative, "/") || strings.ContainsAny(relative, `\:`) || relative == ".." ||
		strings.HasPrefix(relative, "../") {
		return apperror.New(apperror.CodeInvalidArgument, "project path must be workspace-relative")
	}
	for _, r := range relative {
		if unicode.IsControl(r) {
			return apperror.New(apperror.CodeInvalidArgument, "project path contains control characters")
		}
	}
	if p.Excludes(relative) {
		return apperror.New(apperror.CodePolicyDenied, "path is excluded by the task's project configuration")
	}
	return nil
}

func (p PathPolicy) Excludes(relative string) bool {
	for candidate := relative; candidate != "."; candidate = path.Dir(candidate) {
		for _, pattern := range p.ExcludePaths {
			if matchPath(pattern, candidate, true) {
				return true
			}
		}
	}
	return false
}

// MatchPath matches a root-relative glob with ** directory segments.
func MatchPath(pattern, candidate string) bool {
	return matchPath(pattern, candidate, false)
}

func matchPath(pattern, candidate string, exclusion bool) bool {
	// A ** can absorb any number of complete segments. Once we reach a later
	// **, any extra segments that could have been given to an earlier one
	// can instead be given to the later one. Only the newest retry point is
	// needed; no table of (pattern, candidate) states is required.
	pi, ci := 0, 0
	retryPattern, retryCandidate := -1, 0
	for ci <= len(candidate) {
		if pi <= len(pattern) {
			part, nextPattern := nextPathPart(pattern, pi)
			if part == "**" {
				if nextPattern > len(pattern) {
					return true // A trailing ** consumes the remaining path.
				}
				retryPattern, retryCandidate = nextPattern, ci
				pi = nextPattern // First try to consume zero segments.
				continue
			}
			name, nextCandidate := nextPathPart(candidate, ci)
			matched, _ := path.Match(part, name)
			// A migrated folder still inherits denials from its former name,
			// including globs in pinned runs. Never alias search or allow rules.
			if !matched && exclusion && name == ProjectConfigDirectory {
				matched, _ = path.Match(part, PreviousProjectConfigDirectory)
			}
			if matched {
				pi, ci = nextPattern, nextCandidate
				continue
			}
		}
		if retryPattern < 0 {
			return false
		}
		_, retryCandidate = nextPathPart(candidate, retryCandidate)
		pi, ci = retryPattern, retryCandidate
	}
	// Only ** may match after the path is exhausted.
	for pi <= len(pattern) {
		part, next := nextPathPart(pattern, pi)
		if part != "**" {
			return false
		}
		pi = next
	}
	return true
}

// len(value)+1 marks exhaustion, keeping an empty final segment distinct
// from the end just as strings.Split(value, "/") would.
func nextPathPart(value string, start int) (string, int) {
	if offset := strings.IndexByte(value[start:], '/'); offset >= 0 {
		end := start + offset
		return value[start:end], end + 1
	}
	return value[start:], len(value) + 1
}
