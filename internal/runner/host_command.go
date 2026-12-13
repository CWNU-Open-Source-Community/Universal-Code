package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/redact"
)

const (
	HostCommandProtocolVersion         = "host_command.v1"
	HostCommandPolicyVersion           = "host_command_policy.v1"
	HostCommandProposalProtocolVersion = "host_command_proposal.v1"
	HostCommandReviewProtocolVersion   = "host_command_review.v1"
	HostCommandResultProtocolVersion   = "host_command_proposal_result.v1"
	HostCommandIntentProtocolVersion   = "host_command_execution_intent.v1"
	HostCommandReceiptProtocolVersion  = "host_command_execution_receipt.v1"
	HostEnvironmentPolicy              = "sanitized_host_environment.v1"

	MaxHostCommandArguments          = 64
	MaxHostCommandArgumentBytes      = 16 * 1024
	MaxHostCommandArgumentsBytes     = 64 * 1024
	MaxHostCommandEnvironmentEntries = 48
	MaxHostCommandEnvironmentBytes   = 64 * 1024
	MaxHostCommandPurposeRunes       = 1200
	MaxHostCommandReviewReasonRunes  = 1024
	MaxHostCommandTimeout            = 10 * time.Minute
	MaxHostActiveProcesses           = 32
	MaxHostProcessMemoryBytes        = 2 * 1024 * 1024 * 1024
)

var (
	ErrHostCommandBoundary = errors.New("host command boundary is invalid")
	ErrHostCommandDenied   = errors.New("host command execution is denied")
	ErrHostCommandPlatform = errors.New("host command execution platform is unavailable")
)

type HostNetworkIntent string

const (
	// HostNetworkIntentHost explicitly records that no network sandbox is
	// present. It is intentionally not named "allow", because this contract
	// cannot prove that a command will actually use the network.
	HostNetworkIntentHost HostNetworkIntent = "host"
)

func (n HostNetworkIntent) Validate() error {
	if n != HostNetworkIntentHost {
		return ErrHostCommandBoundary
	}
	return nil
}

// HostCommandSpec is the exact process request reviewed by the operator or
// accepted by the danger-full-access gate. Approval proposals may use one of
// the canonical Shell envelopes below; full access intentionally has a wider
// argv contract. Environment values are process-local; only their sorted names
// and digest are durable.
type HostCommandSpec struct {
	ProtocolVersion     string
	PolicyVersion       string
	ExecutablePath      string
	ExecutableSHA256    string
	Argv                []string
	WorkingDirectory    string
	EnvironmentPolicy   string
	EnvironmentKeys     []string
	EnvironmentSHA256   string
	NetworkIntent       HostNetworkIntent
	TimeoutMilliseconds int64
	Purpose             string
	Fingerprint         string
}

type HostCommandSpecRequest struct {
	ExecutablePath      string
	ExecutableSHA256    string
	Argv                []string
	WorkingDirectory    string
	Environment         []string
	NetworkIntent       HostNetworkIntent
	TimeoutMilliseconds int64
	Purpose             string
}

func NewHostCommandSpec(request HostCommandSpecRequest) (HostCommandSpec, error) {
	executablePath, err := normalizeHostAbsolutePath(request.ExecutablePath)
	if err != nil {
		return HostCommandSpec{}, err
	}
	workingDirectory, err := normalizeHostAbsolutePath(request.WorkingDirectory)
	if err != nil {
		return HostCommandSpec{}, err
	}
	argv, err := normalizeHostArguments(request.Argv)
	if err != nil {
		return HostCommandSpec{}, err
	}
	environment, keys, environmentDigest, err :=
		normalizeHostEnvironment(request.Environment)
	if err != nil {
		return HostCommandSpec{}, err
	}
	_ = environment
	purpose := strings.TrimSpace(redact.String(request.Purpose))
	if purpose == "" || !utf8.ValidString(purpose) ||
		strings.ContainsRune(purpose, 0) ||
		utf8.RuneCountInString(purpose) > MaxHostCommandPurposeRunes {
		return HostCommandSpec{}, fmt.Errorf(
			"%w: purpose must be normalized and bounded", ErrHostCommandBoundary)
	}
	spec := HostCommandSpec{
		ProtocolVersion: HostCommandProtocolVersion,
		PolicyVersion:   HostCommandPolicyVersion,
		ExecutablePath:  executablePath,
		ExecutableSHA256: strings.ToLower(strings.TrimSpace(
			request.ExecutableSHA256)),
		Argv:                argv,
		WorkingDirectory:    workingDirectory,
		EnvironmentPolicy:   HostEnvironmentPolicy,
		EnvironmentKeys:     keys,
		EnvironmentSHA256:   environmentDigest,
		NetworkIntent:       request.NetworkIntent,
		TimeoutMilliseconds: request.TimeoutMilliseconds,
		Purpose:             purpose,
	}
	spec.Fingerprint = HostCommandSpecFingerprint(spec)
	if err := spec.Validate(); err != nil {
		return HostCommandSpec{}, err
	}
	return spec, nil
}

func (s HostCommandSpec) Validate() error {
	if s.ProtocolVersion != HostCommandProtocolVersion ||
		s.PolicyVersion != HostCommandPolicyVersion ||
		s.EnvironmentPolicy != HostEnvironmentPolicy ||
		!validSHA256(s.ExecutableSHA256) ||
		!validSHA256(s.EnvironmentSHA256) ||
		!validSHA256(s.Fingerprint) ||
		s.NetworkIntent.Validate() != nil ||
		s.TimeoutMilliseconds < time.Millisecond.Milliseconds() ||
		s.TimeoutMilliseconds > MaxHostCommandTimeout.Milliseconds() {
		return ErrHostCommandBoundary
	}
	if normalized, err := normalizeHostAbsolutePath(s.ExecutablePath); err != nil || normalized != s.ExecutablePath {
		return ErrHostCommandBoundary
	}
	if normalized, err := normalizeHostAbsolutePath(s.WorkingDirectory); err != nil || normalized != s.WorkingDirectory {
		return ErrHostCommandBoundary
	}
	argv, err := normalizeHostArguments(s.Argv)
	if err != nil || !equalStrings(argv, s.Argv) {
		return ErrHostCommandBoundary
	}
	if err := validateHostEnvironmentKeys(s.EnvironmentKeys); err != nil {
		return err
	}
	if !utf8.ValidString(s.Purpose) ||
		strings.TrimSpace(s.Purpose) != s.Purpose ||
		s.Purpose == "" || strings.ContainsRune(s.Purpose, 0) ||
		utf8.RuneCountInString(s.Purpose) > MaxHostCommandPurposeRunes ||
		redact.String(s.Purpose) != s.Purpose {
		return ErrHostCommandBoundary
	}
	if HostCommandSpecFingerprint(s) != s.Fingerprint {
		return fmt.Errorf("%w: command fingerprint mismatch",
			ErrHostCommandBoundary)
	}
	return nil
}

func HostCommandSpecFingerprint(spec HostCommandSpec) string {
	spec.Fingerprint = ""
	encoded, err := json.Marshal(spec)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

const hostPowerShellUTF8Bootstrap = "[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false); $OutputEncoding = [Console]::OutputEncoding;"

// CanonicalHostShellArguments converts one explicitly selected shell dialect
// into the only argv shape accepted by approval-mode host proposals. Profiles,
// interactive input, startup files, and persistent/background ownership stay
// disabled; the final item is the exact command line covered by review.
func CanonicalHostShellArguments(shell string, command string) ([]string, error) {
	if command == "" || !utf8.ValidString(command) || strings.ContainsRune(command, 0) ||
		strings.ContainsAny(command, "\r\n") ||
		len([]byte(command)) > MaxHostCommandArgumentBytes ||
		redact.String(command) != command {
		return nil, ErrHostCommandBoundary
	}
	switch strings.ToLower(strings.TrimSpace(shell)) {
	case "powershell":
		if hostPowerShellStartsWithDeclaration(command) {
			return nil, fmt.Errorf("%w: inline PowerShell param/using declarations require a project .ps1 file; invoke it with & ./script.ps1", ErrHostCommandBoundary)
		}
		// CREATE_NO_WINDOW with redirected pipes can make even PowerShell 7
		// write the host OEM code page. Set UTF-8 before the user's command;
		// decoding afterwards cannot recover characters already emitted as '?'.
		// PowerShell joins -Command's remaining arguments into one top-level
		// script. Keeping that scope preserves explicit exits and final failures.
		// The bootstrap is part of the reviewed argv/fingerprint, never inserted
		// by the starter after approval or into an existing durable command.
		return []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-OutputFormat", "Text", "-Command", hostPowerShellUTF8Bootstrap, command}, nil
	case "bash":
		return []string{"--noprofile", "--norc", "-c", command}, nil
	default:
		return nil, ErrHostCommandBoundary
	}
}

// HostCommandShellDialect identifies a canonical reviewed shell envelope.
// Non-shell specs return ("", false).
func HostCommandShellDialect(spec HostCommandSpec) (string, bool) {
	base := strings.ToLower(filepath.Base(spec.ExecutablePath))
	var shell string
	switch base {
	case "powershell", "powershell.exe", "pwsh", "pwsh.exe":
		shell = "powershell"
	case "bash", "bash.exe":
		shell = "bash"
	default:
		return "", false
	}
	if len(spec.Argv) == 0 {
		return "", false
	}
	// Recognition of a stored old envelope does not apply new construction
	// restrictions or modify the exact command which was already reviewed.
	if shell == "powershell" && equalStrings(spec.Argv, []string{
		"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", spec.Argv[len(spec.Argv)-1],
	}) {
		command := spec.Argv[len(spec.Argv)-1]
		if command != "" && utf8.ValidString(command) && !strings.ContainsAny(command, "\r\n\x00") &&
			len([]byte(command)) <= MaxHostCommandArgumentBytes && redact.String(command) == command {
			return shell, true
		}
		return "", false
	}
	expected, err := CanonicalHostShellArguments(shell, spec.Argv[len(spec.Argv)-1])
	if err != nil {
		return "", false
	}
	if equalStrings(expected, spec.Argv) {
		return shell, true
	}
	return "", false
}

// Only inspect the opening declaration tokens, never occurrences in quoted
// values or function bodies. A declaration needs to precede initialization;
// invoking a .ps1 file preserves its own using/param scope. Comment removal is
// limited to PowerShell's leading block comments, including nested comments.
func hostPowerShellStartsWithDeclaration(command string) bool {
	for {
		command = strings.TrimLeftFunc(command, unicode.IsSpace)
		if !strings.HasPrefix(command, "<#") {
			break
		}
		depth, index := 1, 2
		for depth > 0 && index+1 < len(command) {
			switch command[index : index+2] {
			case "<#":
				depth++
				index += 2
			case "#>":
				depth--
				index += 2
			default:
				index++
			}
		}
		if depth != 0 {
			return false // PowerShell rejects the incomplete comment itself.
		}
		command = command[index:]
	}
	lower := strings.ToLower(command)
	// Cover the conventional advanced-script prefix without attempting to
	// parse arbitrary attribute arguments. Full declarations belong in .ps1.
	if strings.HasPrefix(lower, "[cmdletbinding()]") {
		lower = strings.TrimLeftFunc(lower[len("[cmdletbinding()]"):], unicode.IsSpace)
	}
	if strings.HasPrefix(lower, "param") {
		return strings.HasPrefix(strings.TrimLeftFunc(lower[len("param"):], unicode.IsSpace), "(")
	}
	if !strings.HasPrefix(lower, "using") {
		return false
	}
	rest := lower[len("using"):]
	trimmed := strings.TrimLeftFunc(rest, unicode.IsSpace)
	if rest == trimmed {
		return false
	}
	for _, keyword := range []string{"namespace", "module", "assembly"} {
		if strings.HasPrefix(trimmed, keyword) && len(trimmed) > len(keyword) {
			r, _ := utf8.DecodeRuneInString(trimmed[len(keyword):])
			if unicode.IsSpace(r) {
				return true
			}
		}
	}
	return false
}

// ValidateHostCommandProposalTransport accepts native literal argv plus two
// canonical, explicitly reviewed shell envelopes. All other interpreters and
// inline-code switches remain denied. Danger-full-access execution
// intentionally uses the broader HostCommandSpec contract instead.
func ValidateHostCommandProposalTransport(spec HostCommandSpec) error {
	return validateHostCommandProposalTransport(spec, true)
}

// ValidateHostCommandProcessProposalTransport preserves the original literal-
// argv process boundary. Canonical PowerShell/Bash is admitted only when the
// caller has already selected and resolved the explicit Shell transport.
func ValidateHostCommandProcessProposalTransport(spec HostCommandSpec) error {
	return validateHostCommandProposalTransport(spec, false)
}

func validateHostCommandProposalTransport(spec HostCommandSpec,
	allowCanonicalShell bool,
) error {
	if err := spec.Validate(); err != nil {
		return err
	}
	base := strings.ToLower(filepath.Base(spec.ExecutablePath))
	switch base {
	case "powershell", "powershell.exe", "pwsh", "pwsh.exe", "bash", "bash.exe":
		if !allowCanonicalShell {
			return fmt.Errorf("%w: command interpreters are not accepted by process transport",
				ErrHostCommandDenied)
		}
		if _, ok := HostCommandShellDialect(spec); !ok {
			return fmt.Errorf("%w: approval-mode shell argv is not canonical",
				ErrHostCommandDenied)
		}
		return nil
	case "cmd", "cmd.exe", "sh", "sh.exe", "dash", "dash.exe", "zsh", "zsh.exe",
		"wscript", "wscript.exe", "cscript", "cscript.exe", "mshta", "mshta.exe",
		"rundll32", "rundll32.exe", "regsvr32", "regsvr32.exe", "env", "env.exe":
		return fmt.Errorf("%w: command interpreters and wrappers are not accepted by approval mode",
			ErrHostCommandDenied)
	}
	inlineSwitches := map[string]map[string]struct{}{
		"python": {"-c": {}}, "python.exe": {"-c": {}},
		"python3": {"-c": {}}, "python3.exe": {"-c": {}},
		"node": {"-e": {}, "--eval": {}}, "node.exe": {"-e": {}, "--eval": {}},
		"deno": {"eval": {}}, "deno.exe": {"eval": {}},
		"bun": {"-e": {}, "--eval": {}}, "bun.exe": {"-e": {}, "--eval": {}},
		"perl": {"-e": {}}, "perl.exe": {"-e": {}},
		"ruby": {"-e": {}}, "ruby.exe": {"-e": {}},
	}
	blocked := inlineSwitches[base]
	for _, argument := range spec.Argv {
		if _, found := blocked[strings.ToLower(strings.TrimSpace(argument))]; found {
			return fmt.Errorf("%w: inline interpreter code is not accepted by approval mode",
				ErrHostCommandDenied)
		}
	}
	return nil
}

func HostEnvironmentDigest(environment []string) (string, error) {
	normalized, _, digest, err := normalizeHostEnvironment(environment)
	if err != nil {
		return "", err
	}
	_ = normalized
	return digest, nil
}

// HostCommandProposal is deliberately distinct from
// controlled_command_proposal.v1. It can exist only for approval mode and
// never carries execution authority.
type HostCommandProposal struct {
	ID                       string
	ProtocolVersion          string
	PolicyVersion            string
	RunID                    string
	MissionID                string
	SessionID                string
	WorkspaceID              string
	RootAgentID              string
	InteractionSnapshotID    string
	InteractionRevision      int64
	ExecutionProfileRevision int64
	PermissionSnapshotID     string
	PermissionRevision       int64
	PermissionMode           domain.RunExecutionPermissionMode
	Spec                     HostCommandSpec
	RequestedBy              string
	InstructionAuthorized    bool
	ExecutionAuthorized      bool
	CapabilityGrant          bool
	Fingerprint              string
	CreatedAt                time.Time
}

func (p HostCommandProposal) Validate() error {
	for _, value := range []string{
		p.ID, p.RunID, p.MissionID, p.SessionID, p.WorkspaceID, p.RootAgentID,
		p.InteractionSnapshotID, p.PermissionSnapshotID, p.RequestedBy,
	} {
		if !validIdentity(value) {
			return ErrHostCommandBoundary
		}
	}
	if p.ProtocolVersion != HostCommandProposalProtocolVersion ||
		p.PolicyVersion != HostCommandPolicyVersion ||
		p.PermissionMode != domain.RunExecutionPermissionApproval ||
		p.InteractionRevision <= 0 || p.ExecutionProfileRevision <= 0 ||
		p.PermissionRevision <= 0 || p.RequestedBy != "run_supervisor" ||
		p.InstructionAuthorized || p.ExecutionAuthorized || p.CapabilityGrant ||
		!validSHA256(p.Fingerprint) || p.CreatedAt.IsZero() ||
		ValidateHostCommandProposalTransport(p.Spec) != nil {
		return ErrHostCommandBoundary
	}
	if HostCommandProposalFingerprint(p) != p.Fingerprint {
		return fmt.Errorf("%w: proposal fingerprint mismatch",
			ErrHostCommandBoundary)
	}
	return nil
}

func HostCommandProposalFingerprint(proposal HostCommandProposal) string {
	proposal.Fingerprint = ""
	encoded, err := json.Marshal(proposal)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

type HostCommandProposalOperation struct {
	KeyDigest          string
	RequestFingerprint string
	InvocationID       string
	ProposalID         string
	RunID              string
	SessionID          string
	WorkspaceID        string
	RootAgentID        string
	LeaseID            string
	LeaseGeneration    int64
	RequestedBy        string
	CreatedAt          time.Time
}

func (o HostCommandProposalOperation) Validate() error {
	for _, value := range []string{
		o.InvocationID, o.ProposalID, o.RunID, o.SessionID, o.WorkspaceID,
		o.RootAgentID, o.LeaseID, o.RequestedBy,
	} {
		if !validIdentity(value) {
			return ErrHostCommandBoundary
		}
	}
	if !validSHA256(o.KeyDigest) || !validSHA256(o.RequestFingerprint) ||
		o.LeaseGeneration <= 0 || o.RequestedBy != "run_supervisor" ||
		o.CreatedAt.IsZero() {
		return ErrHostCommandBoundary
	}
	return nil
}

type HostCommandReviewDecision string

const (
	HostCommandReviewApprove HostCommandReviewDecision = "approve"
	HostCommandReviewDeny    HostCommandReviewDecision = "deny"
)

func (d HostCommandReviewDecision) Validate() error {
	if d != HostCommandReviewApprove && d != HostCommandReviewDeny {
		return ErrHostCommandBoundary
	}
	return nil
}

type HostCommandReview struct {
	ID                           string
	ProtocolVersion              string
	PolicyVersion                string
	ProposalID                   string
	ProposalFingerprint          string
	RunID                        string
	Decision                     HostCommandReviewDecision
	ReviewedBy                   string
	Reason                       string
	OperationKeyDigest           string
	RequestFingerprint           string
	SingleUseExecutionAuthorized bool
	CapabilityGrant              bool
	Fingerprint                  string
	CreatedAt                    time.Time
}

func (r HostCommandReview) Validate() error {
	for _, value := range []string{
		r.ID, r.ProposalID, r.RunID, r.ReviewedBy,
	} {
		if !validIdentity(value) {
			return ErrHostCommandBoundary
		}
	}
	if r.ProtocolVersion != HostCommandReviewProtocolVersion ||
		r.PolicyVersion != HostCommandPolicyVersion ||
		r.Decision.Validate() != nil ||
		!validExecutionOperator(r.ReviewedBy) ||
		!validSHA256(r.ProposalFingerprint) ||
		!validSHA256(r.OperationKeyDigest) ||
		!validSHA256(r.RequestFingerprint) ||
		!validSHA256(r.Fingerprint) ||
		r.SingleUseExecutionAuthorized !=
			(r.Decision == HostCommandReviewApprove) ||
		r.CapabilityGrant || r.CreatedAt.IsZero() {
		return ErrHostCommandBoundary
	}
	if !utf8.ValidString(r.Reason) ||
		strings.TrimSpace(r.Reason) != r.Reason || r.Reason == "" ||
		strings.ContainsRune(r.Reason, 0) ||
		utf8.RuneCountInString(r.Reason) > MaxHostCommandReviewReasonRunes ||
		redact.String(r.Reason) != r.Reason {
		return ErrHostCommandBoundary
	}
	if HostCommandReviewFingerprint(r) != r.Fingerprint {
		return fmt.Errorf("%w: review fingerprint mismatch",
			ErrHostCommandBoundary)
	}
	return nil
}

func HostCommandReviewRequestFingerprint(review HostCommandReview) string {
	semantic := struct {
		ProtocolVersion     string
		PolicyVersion       string
		ProposalID          string
		ProposalFingerprint string
		RunID               string
		Decision            HostCommandReviewDecision
		ReviewedBy          string
		Reason              string
		OperationKeyDigest  string
	}{
		ProtocolVersion:     review.ProtocolVersion,
		PolicyVersion:       review.PolicyVersion,
		ProposalID:          review.ProposalID,
		ProposalFingerprint: review.ProposalFingerprint,
		RunID:               review.RunID, Decision: review.Decision,
		ReviewedBy: review.ReviewedBy, Reason: review.Reason,
		OperationKeyDigest: review.OperationKeyDigest,
	}
	encoded, err := json.Marshal(semantic)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func HostCommandReviewFingerprint(review HostCommandReview) string {
	review.Fingerprint = ""
	encoded, err := json.Marshal(review)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

type HostCommandProposalResult struct {
	ID                    string
	ProtocolVersion       string
	PolicyVersion         string
	ProposalID            string
	ProposalFingerprint   string
	ReviewID              string
	ReviewFingerprint     string
	RequestID             string
	RunID                 string
	SessionID             string
	Status                string
	SourceKind            string
	SourceRef             string
	ContentSHA256         string
	InstructionAuthorized bool
	RawOutputPersisted    bool
	AutomaticRetryAllowed bool
	Fingerprint           string
	CreatedAt             time.Time
	// Omitted for historical records, preserving their original JSON fingerprint.
	SavedOutput *HostCommandSavedOutput `json:"SavedOutput,omitempty"`
}

func (r HostCommandProposalResult) Validate() error {
	if r.SavedOutput != nil && r.SavedOutput.Validate() != nil {
		return ErrHostCommandBoundary
	}
	for _, value := range []string{
		r.ID, r.ProposalID, r.ReviewID, r.RequestID, r.RunID, r.SessionID,
		r.SourceKind, r.SourceRef,
	} {
		if !validIdentity(value) {
			return ErrHostCommandBoundary
		}
	}
	if r.ProtocolVersion != HostCommandResultProtocolVersion ||
		r.PolicyVersion != HostCommandPolicyVersion ||
		!validSHA256(r.ProposalFingerprint) ||
		!validSHA256(r.ReviewFingerprint) ||
		!validSHA256(r.ContentSHA256) || !validSHA256(r.Fingerprint) ||
		(r.Status != "completed" && r.Status != "failed") ||
		r.InstructionAuthorized || r.RawOutputPersisted ||
		r.AutomaticRetryAllowed || r.CreatedAt.IsZero() ||
		HostCommandProposalResultFingerprint(r) != r.Fingerprint {
		return ErrHostCommandBoundary
	}
	return nil
}

func HostCommandProposalResultFingerprint(result HostCommandProposalResult) string {
	result.Fingerprint = ""
	encoded, err := json.Marshal(result)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func normalizeHostAbsolutePath(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || !utf8.ValidString(value) ||
		strings.ContainsRune(value, 0) || !filepath.IsAbs(value) {
		return "", ErrHostCommandBoundary
	}
	clean := filepath.Clean(value)
	if clean != value {
		return "", ErrHostCommandBoundary
	}
	return clean, nil
}

func normalizeHostArguments(values []string) ([]string, error) {
	if len(values) > MaxHostCommandArguments {
		return nil, ErrHostCommandBoundary
	}
	result := make([]string, len(values))
	total := 0
	for index, value := range values {
		if !utf8.ValidString(value) || strings.ContainsRune(value, 0) ||
			len([]byte(value)) > MaxHostCommandArgumentBytes ||
			redact.String(value) != value {
			return nil, ErrHostCommandBoundary
		}
		total += len([]byte(value))
		if total > MaxHostCommandArgumentsBytes {
			return nil, ErrHostCommandBoundary
		}
		result[index] = value
	}
	return result, nil
}

func normalizeHostEnvironment(values []string) (
	[]string, []string, string, error,
) {
	if len(values) == 0 || len(values) > MaxHostCommandEnvironmentEntries {
		return nil, nil, "", ErrHostCommandBoundary
	}
	result := append([]string(nil), values...)
	sort.Slice(result, func(left int, right int) bool {
		return strings.ToLower(result[left]) < strings.ToLower(result[right])
	})
	keys := make([]string, 0, len(result))
	seen := make(map[string]struct{}, len(result))
	total := 0
	for _, entry := range result {
		if !utf8.ValidString(entry) || strings.ContainsRune(entry, 0) ||
			redact.String(entry) != entry {
			return nil, nil, "", ErrHostCommandBoundary
		}
		index := strings.IndexByte(entry, '=')
		if index < 1 {
			return nil, nil, "", ErrHostCommandBoundary
		}
		key := entry[:index]
		if !validHostEnvironmentKey(key) {
			return nil, nil, "", ErrHostCommandBoundary
		}
		folded := strings.ToLower(key)
		if _, exists := seen[folded]; exists {
			return nil, nil, "", ErrHostCommandBoundary
		}
		seen[folded] = struct{}{}
		keys = append(keys, key)
		total += len([]byte(entry)) + 1
		if total > MaxHostCommandEnvironmentBytes {
			return nil, nil, "", ErrHostCommandBoundary
		}
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return nil, nil, "", ErrHostCommandBoundary
	}
	digest := sha256.Sum256(encoded)
	return result, keys, hex.EncodeToString(digest[:]), nil
}

func validateHostEnvironmentKeys(keys []string) error {
	if len(keys) == 0 || len(keys) > MaxHostCommandEnvironmentEntries {
		return ErrHostCommandBoundary
	}
	previous := ""
	seen := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		if !validHostEnvironmentKey(key) {
			return ErrHostCommandBoundary
		}
		folded := strings.ToLower(key)
		if _, exists := seen[folded]; exists || previous > folded {
			return ErrHostCommandBoundary
		}
		seen[folded] = struct{}{}
		previous = folded
	}
	return nil
}

func validHostEnvironmentKey(value string) bool {
	if value == "" || len(value) > 128 ||
		!utf8.ValidString(value) || strings.ContainsAny(value, "=\x00") {
		return false
	}
	for index, current := range []byte(value) {
		if (current >= 'A' && current <= 'Z') ||
			(current >= 'a' && current <= 'z') ||
			(index > 0 && current >= '0' && current <= '9') ||
			current == '_' {
			continue
		}
		return false
	}
	lower := strings.ToLower(value)
	for _, fragment := range []string{
		"api_key", "apikey", "auth", "cookie", "credential", "password",
		"passwd", "private_key", "secret", "token",
	} {
		if strings.Contains(lower, fragment) {
			return false
		}
	}
	return true
}
