package app

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

func dispatchForOutput(t *testing.T, args ...string) (string, error) {
	t.Helper()
	// Dispatch-level completion tests speak protocol v4; the legacy shape
	// (no directive line) is covered explicitly by
	// TestCompleteOmitsDirectiveWithoutHandshake.
	t.Setenv(completeProtocolEnvironment, "4")
	var out bytes.Buffer
	a := &App{out: &out}
	err := a.dispatch(context.Background(), args)
	return out.String(), err
}

// completionCandidatesFromOutput splits __complete output into candidate
// lines and asserts the trailing cobra-style directive; 4 means the CLI
// provided candidates, 0 hands the position back to the shell.
func completionCandidatesFromOutput(t *testing.T, output string, wantDirective string) []string {
	t.Helper()
	var candidates []string
	directive := ""
	for _, line := range strings.Split(strings.TrimSuffix(output, "\n"), "\n") {
		if strings.HasPrefix(line, ":") {
			directive = line
			continue
		}
		candidates = append(candidates, line)
	}
	if directive != wantDirective {
		t.Fatalf("completion directive = %q, want %q (output %q)", directive, wantDirective, output)
	}
	return candidates
}

// dispatchSwitchCommands extracts the literal command names handled by the
// dispatch switch in app.go so the switch and commandTable cannot drift
// apart silently.
func dispatchSwitchCommands(t *testing.T) map[string]bool {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test source file")
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(thisFile), "app.go"))
	if err != nil {
		t.Fatalf("read app.go: %v", err)
	}
	src := string(raw)
	start := strings.Index(src, "func (a *App) dispatch(")
	if start < 0 {
		t.Fatal("dispatch function not found in app.go")
	}
	end := strings.Index(src[start:], "\nfunc ")
	if end < 0 {
		t.Fatal("dispatch function end not found in app.go")
	}
	body := src[start : start+end]
	commands := make(map[string]bool)
	caseRe := regexp.MustCompile(`(?m)^\tcase (.+):$`)
	nameRe := regexp.MustCompile(`"([^"]+)"`)
	for _, match := range caseRe.FindAllStringSubmatch(body, -1) {
		for _, name := range nameRe.FindAllStringSubmatch(match[1], -1) {
			if strings.HasPrefix(name[1], "-") {
				continue // flag aliases, not command names
			}
			commands[name[1]] = true
		}
	}
	if len(commands) == 0 {
		t.Fatal("no dispatch cases extracted; check the dispatch switch layout")
	}
	return commands
}

func TestDispatchSwitchMatchesCommandTable(t *testing.T) {
	dispatch := dispatchSwitchCommands(t)
	if !dispatch["__complete"] {
		t.Fatal("__complete must stay wired in dispatch")
	}
	delete(dispatch, "__complete") // hidden plumbing, deliberately not in the table
	table := make(map[string]bool, len(commandTable))
	for _, spec := range commandTable {
		table[spec.name] = true
	}
	for name := range dispatch {
		if !table[name] {
			t.Errorf("dispatch handles %q but commandTable omits it; register it to stay discoverable", name)
		}
	}
	for name := range table {
		if !dispatch[name] {
			t.Errorf("commandTable lists %q but dispatch has no case for it", name)
		}
	}
}

func TestCommandTableIntegrity(t *testing.T) {
	seen := make(map[string]bool, len(commandTable))
	for i, spec := range commandTable {
		if spec.name == "" || spec.description == "" || spec.usage == "" {
			t.Fatalf("command table entry %d must set name, description, and usage", i)
		}
		if seen[spec.name] {
			t.Fatalf("duplicate command table entry %q", spec.name)
		}
		seen[spec.name] = true
		if i > 0 && commandTable[i-1].name >= spec.name {
			t.Fatalf("command table must stay sorted: %q before %q", commandTable[i-1].name, spec.name)
		}
	}
	if !seen["completion"] {
		t.Fatal("completion command must be registered for discovery")
	}
	if seen["__complete"] {
		t.Fatal("__complete is hidden plumbing and must not appear in the table")
	}
}

func TestCommandFlagsIntegrity(t *testing.T) {
	tableFlags := make(map[string]bool, len(commandTable))
	for _, spec := range commandTable {
		tableFlags[spec.name] = true
	}
	for key, flags := range commandFlags {
		parts := strings.Split(key, " ")
		if key != "" {
			if !tableFlags[parts[0]] {
				t.Fatalf("flag map key %q starts from unregistered command %q", key, parts[0])
			}
			for i := 1; i < len(parts); i++ {
				parent := strings.Join(parts[:i], " ")
				if !slices.Contains(commandSubcommands[parent], parts[i]) {
					t.Fatalf("flag map key %q: %q is not a verified subcommand of %q", key, parts[i], parent)
				}
			}
		}
		previous := ""
		for _, flag := range flags {
			if !strings.HasPrefix(flag, "-") || len(flag) < 2 {
				t.Fatalf("flag %q of %q must carry its leading dash", flag, key)
			}
			if previous != "" && flag <= previous {
				t.Fatalf("flags of %q must stay sorted and unique: %q after %q", key, flag, previous)
			}
			previous = flag
		}
	}
}

// commandFlagScanTargets maps flag keys to the dispatch function whose body
// declares the flags (several nested groups declare flags in their
// sub-handlers rather than the group dispatcher).
var commandFlagScanTargets = map[string]string{
	"analyzer execute":                "analyzerExecute",
	"api openapi":                     "apiOpenAPICommand",
	"api serve":                       "apiServeCommand",
	"approval grant create":           "approvalGrantCreate",
	"approval grant list":             "approvalGrantList",
	"approval grant revoke":           "approvalGrantRevoke",
	"approval list":                   "approvalList",
	"artifact list":                   "artifactList",
	"artifact read":                   "artifactRead",
	"code-intel status":               "codeIntelStatus",
	"context compact":                 "contextCompact",
	"context instructions":            "contextInstructions",
	"context instructions scaffold":   "contextInstructionsScaffold",
	"context memory create":           "contextMemoryCreate",
	"context memory delete":           "contextMemoryDelete",
	"context memory disable":          "contextMemoryStatus",
	"context memory edit":             "contextMemoryEdit",
	"context memory enable":           "contextMemoryStatus",
	"context memory list":             "contextMemoryList",
	"context show":                    "contextShow",
	"ctf init":                        "ctfInit",
	"debug query":                     "debugCommand",
	"doctor browser-network-probe":    "doctorBrowserNetworkProbeCommand",
	"doctor browser-network-review":   "doctorBrowserNetworkReviewCommand",
	"doctor browser-readiness":        "doctorBrowserReadinessCommand",
	"doctor bundle":                   "doctorBundleCommand",
	"doctor portable":                 "doctorPortableCommand",
	"doctor snapshot":                 "doctorSnapshotCommand",
	"edit apply":                      "editApply",
	"edit deny":                       "editDeny",
	"edit list":                       "editList",
	"edit propose":                    "editPropose",
	"edit review-approve":             "editReview",
	"edit review-deny":                "editReview",
	"exec":                            "execCommand",
	"git op commit":                   "gitOpCommand",
	"git op create-branch":            "gitOpCommand",
	"git op stage":                    "gitOpCommand",
	"git op switch-branch":            "gitOpCommand",
	"git op unstage":                  "gitOpCommand",
	"git remote create-pr":            "gitRemoteCommand",
	"git remote fetch":                "gitRemoteCommand",
	"git remote pull":                 "gitRemoteCommand",
	"git remote push-branch":          "gitRemoteCommand",
	"git remote update-pr":            "gitRemoteCommand",
	"headless events":                 "headlessEvents",
	"hooks list":                      "hooksList",
	"mcp client calls":                "mcpClientCommand",
	"mcp client inputs":               "mcpInputCommand",
	"mcp client list":                 "mcpClientCommand",
	"mcp client respond":              "mcpInputCommand",
	"mcp client review":               "mcpClientReviewCommand",
	"mcp client stage":                "mcpClientCommand",
	"mcp credential delete":           "mcpCredentialCommand",
	"mcp credential oauth-discover":   "mcpOAuthCommand",
	"mcp credential oauth-login":      "mcpOAuthCommand",
	"mcp credential set":              "mcpCredentialCommand",
	"mcp serve":                       "mcpServeCommand",
	"model list":                      "modelCommand",
	"note create":                     "noteCreate",
	"note list":                       "noteList",
	"note update":                     "noteUpdate",
	"plugin import-git":               "pluginImportGitCommand",
	"plugin import-url":               "pluginImportURLCommand",
	"plugin review":                   "pluginReviewCommand",
	"plugin rollback":                 "pluginRollbackCommand",
	"plugin stage":                    "pluginStageCommand",
	"plugin stage-mcp":                "pluginStageMCPCommand",
	"project-config show":             "projectConfigCommand",
	"provider price-import":           "providerCommand",
	"report check":                    "reportCheck",
	"report finding accept":           "reportFindingAccept",
	"report finding attach":           "reportFindingAttach",
	"report finding fix":              "reportFindingFix",
	"report show":                     "reportShow",
	"run create":                      "runCreate",
	"run delegation apply":            "runDelegationApply",
	"run delegation schedule":         "runDelegationSchedule",
	"run delegations":                 "runDelegations",
	"run delivery checkpoint":         "runDeliveryCheckpointRecord",
	"run delivery list":               "runDeliveryCheckpointList",
	"run events":                      "runEvents",
	"run execute":                     "runSupervisorExecute",
	"run execution-interaction set":   "runExecutionInteraction",
	"run execution-permission set":    "runExecutionPermission",
	"run execution-profile set":       "runExecutionProfile",
	"run fanout execute":              "runFanoutExecute",
	"run fanout plan":                 "runFanoutPlan",
	"run fanout report":               "runFanoutReport",
	"run host-execute":                "runHostExecute",
	"run list":                        "runList",
	"run phase":                       "runPhase",
	"run plan choose":                 "runPlanDeliveryChoose",
	"run plans":                       "runPlanDeliveryProposals",
	"run project-action":              "runProjectAction",
	"run sandbox docker-admit":        "runDockerSandboxAdmit",
	"run sandbox docker-cancel":       "runDockerSandboxCancel",
	"run sandbox docker-readiness":    "runDockerSandboxReadiness",
	"run sandbox docker-start":        "runDockerSandboxStart",
	"run schedule list":               "runSchedule",
	"run schedule show":               "runSchedule",
	"run schedule tick":               "runSchedule",
	"run schedule cancel":             "runScheduleTransition",
	"run schedule create":             "runScheduleCreate",
	"run schedule pause":              "runScheduleTransition",
	"run schedule resume":             "runScheduleTransition",
	"run specialist-step":             "runSpecialistStep",
	"run standard-code docker-cancel": "runStandardCodeCancel",
	"run standard-code preset":        "runStandardCodePreset",
	"run delegation":                  "runDelegation",
	"run start":                       "runTransition",
	"run steer cancel":                "runOperatorSteering",
	"run steer drain":                 "runOperatorSteering",
	"run steer enqueue":               "runOperatorSteering",
	"run steer list":                  "runOperatorSteering",
	"workspace checkpoint":            "workspaceCheckpointCommand",
	"workspace checkpoint undo":       "workspaceCheckpointCursorAction",
	"workspace checkpoint redo":       "workspaceCheckpointCursorAction",
	"run step":                        "runSupervisorStep",
	"run wake cancel":                 "runWake",
	"run wake consume":                "runWake",
	"run wake schedule":               "runWake",
	"script new":                      "scriptNew",
	"script run":                      "scriptRun",
	"session create":                  "sessionCreate",
	"session list":                    "sessionList",
	"session history":                 "sessionHistory",
	"session send":                    "sessionSend",
	"session tree":                    "sessionTree",
	"skill candidate approve":         "skillCandidateCommand",
	"skill candidate import":          "skillCandidateCommand",
	"skill candidate list":            "skillCandidateCommand",
	"skill candidate reject":          "skillCandidateCommand",
	"skill candidate show":            "skillCandidateCommand",
	"skill catalog disable":           "skillCatalogCommand",
	"skill catalog enable":            "skillCatalogCommand",
	"skill catalog pin":               "skillCatalogCommand",
	"skill catalog revoke":            "skillCatalogCommand",
	"skill catalog trust":             "skillCatalogCommand",
	"skill import":                    "skillCommand",
	"skill list":                      "skillCommand",
	"thread create":                   "threadCreate",
	"thread history":                  "threadHistory",
	"thread list":                     "threadList",
	"thread send":                     "threadSend",
	"todo create":                     "todoCreate",
	"todo list":                       "todoList",
	"tool list":                       "toolList",
	"tui":                             "tuiCommand",
	"ui-evidence artifact":            "uiEvidenceArtifact",
	"ui-evidence list":                "uiEvidenceList",
	"web-evidence list":               "webEvidenceCommand",
	"workspace checkpoint capture":    "workspaceCheckpointCapture",
	"workspace checkpoint fork":       "workspaceCheckpointFork",
	"workspace checkpoint preview":    "workspaceCheckpointPreview",
	"workspace checkpoint rewind":     "workspaceCheckpointRewind",
	"workspace checkpoint timeline":   "workspaceCheckpointTimeline",
	"workspace read":                  "workspaceRead",
	"workspace tree":                  "workspaceTree",
	"tool deny":                       "toolDeny",
	"tool invoke":                     "toolInvoke",
}

func functionBodyByExactName(t *testing.T, functionName string) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test source file")
	}
	dir := filepath.Dir(thisFile)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read app package sources: %v", err)
	}
	want := strings.ToLower(functionName)
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		srcBytes, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		src := string(srcBytes)
		marker := "func (a *App) "
		for searchFrom := 0; ; searchFrom++ {
			relative := strings.Index(src[searchFrom:], marker)
			if relative < 0 {
				break
			}
			position := searchFrom + relative
			searchFrom = position
			offset := position + len(marker)
			end := strings.Index(src[offset:], "(")
			if end < 0 {
				continue
			}
			function := src[offset : offset+end]
			if strings.ToLower(function) != want {
				continue
			}
			bodyStart := offset + end
			if next := strings.Index(src[bodyStart:], "\nfunc "); next >= 0 {
				return src[bodyStart : bodyStart+next]
			}
			return src[bodyStart:]
		}
	}
	t.Fatalf("function %q not found in package sources", functionName)
	return ""
}

func TestCommandFlagsMatchDispatch(t *testing.T) {
	for key, flags := range commandFlags {
		if key == "" {
			continue
		}
		body := functionBodyByExactName(t, commandFlagScanTargets[key])
		for _, flag := range flags {
			if !strings.Contains(body, strings.TrimLeft(flag, "-")) {
				t.Errorf("flag %q of %q does not appear in its dispatch source; the vocabulary drifted", flag, key)
			}
		}
	}
}

func TestCompleteFlagsUseTheSelectedParser(t *testing.T) {
	t.Setenv("UNIVERSAL_CODE_HOME", t.TempDir())
	flagLine := regexp.MustCompile(`(?m)^  -([a-z][a-z0-9-]*)\b`)
	for _, command := range []string{
		"exec", "run create", "thread create", "thread list", "session list", "approval grant create", "approval grant list",
		"mcp client stage", "mcp client list", "mcp credential set", "mcp credential delete",
		"run execution-interaction set", "run execution-permission set", "run execution-profile set",
		"run schedule list", "run schedule show", "run steer cancel", "run steer list", "run wake consume",
		"skill candidate show", "skill candidate list", "skill catalog trust", "skill catalog pin",
	} {
		t.Run(command, func(t *testing.T) {
			path := strings.Fields(command)
			_, stderr, _ := executeTestCommand(t, append(slices.Clone(path), "-h")...)
			var parsed []string
			for _, match := range flagLine.FindAllStringSubmatch(stderr, -1) {
				parsed = append(parsed, "--"+match[1])
			}
			completed, directive := completionCandidates(path, "--")
			if len(parsed) == 0 || !slices.Equal(completed, parsed) || directive != completionDirectiveNoFileComp {
				t.Errorf("completion %v, parser %v (%s)", completed, parsed, stderr)
			}
		})
	}
	for _, command := range []string{
		"mcp client", "mcp client show server-id", "mcp credential status name", "skill catalog list",
		"mcp credential oauth-status server-id", "skill catalog audit", "run execution-profile run-id",
		"run wake show run-id", "run steer show steering-id",
	} {
		if got, _ := completionCandidates(strings.Fields(command), "--"); len(got) != 0 {
			t.Errorf("%s suggests flags from another command: %v", command, got)
		}
	}
	// OAuth discovery rejects the login options accepted by its shared flag set.
	if got, _ := completionCandidates(strings.Fields("mcp credential oauth-discover server-id"), "--"); !slices.Equal(got, []string{"--confirm"}) {
		t.Errorf("OAuth discovery flags: %v", got)
	}
}

func TestCompleteFlags(t *testing.T) {
	out, err := dispatchForOutput(t, "__complete", "exec", "--w")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	if got := completionCandidatesFromOutput(t, out, ":4"); len(got) != 1 || got[0] != "--workspace" {
		t.Fatalf("'exec --w' must complete --workspace only, got %v", got)
	}
	out, err = dispatchForOutput(t, "__complete", "workspace", "tree", "--")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	if got := completionCandidatesFromOutput(t, out, ":4"); len(got) != 1 || got[0] != "--depth" {
		t.Fatalf("'workspace tree --' must complete --depth only, got %v", got)
	}
	out, err = dispatchForOutput(t, "__complete", "todo", "create", "--p")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	if got := completionCandidatesFromOutput(t, out, ":4"); len(got) != 1 || got[0] != "--priority" {
		t.Fatalf("'todo create --p' must complete --priority only, got %v", got)
	}
	out, err = dispatchForOutput(t, "__complete", "context", "memory", "create", "--s")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	if got := completionCandidatesFromOutput(t, out, ":4"); len(got) != 2 || got[0] != "--scope" || got[1] != "--source-ref" {
		t.Fatalf("'context memory create --s' must complete both s-flags, got %v", got)
	}
	out, err = dispatchForOutput(t, "__complete", "note", "create", "--c")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	if got := completionCandidatesFromOutput(t, out, ":4"); len(got) != 3 || got[0] != "--category" || got[1] != "--content" || got[2] != "--content-file" {
		t.Fatalf("'note create --c' must complete the three c-flags sorted, got %v", got)
	}
	out, err = dispatchForOutput(t, "__complete", "skill", "list", "--p")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	if got := completionCandidatesFromOutput(t, out, ":4"); len(got) != 1 || got[0] != "--profile" {
		t.Fatalf("'skill list --p' must complete --profile only, got %v", got)
	}
	out, err = dispatchForOutput(t, "__complete", "workspace", "--")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	if got := completionCandidatesFromOutput(t, out, ":4"); len(got) != 0 {
		t.Fatalf("commands outside the flag map must offer no flag candidates, got %v", got)
	}
	out, err = dispatchForOutput(t, "__complete", "-")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	if got := completionCandidatesFromOutput(t, out, ":4"); len(got) != 4 || got[0] != "--help" || got[3] != "-v" {
		t.Fatalf("top-level flag aliases must complete, got %v", got)
	}
}

func TestCommandSubcommandsIntegrity(t *testing.T) {
	table := make(map[string]bool, len(commandTable))
	for _, spec := range commandTable {
		table[spec.name] = true
	}
	for name, subcommands := range commandSubcommands {
		parts := strings.Split(name, " ")
		if len(parts) > 1 {
			if !table[parts[0]] {
				t.Fatalf("nested key %q starts from unregistered command %q", name, parts[0])
			}
			for i := 1; i < len(parts); i++ {
				parent := strings.Join(parts[:i], " ")
				if !slices.Contains(commandSubcommands[parent], parts[i]) {
					t.Fatalf("nested key %q: %q is not a verified subcommand of %q", name, parts[i], parent)
				}
			}
		} else if !table[name] {
			t.Fatalf("subcommand map key %q is not a registered command", name)
		}
		if len(subcommands) == 0 {
			t.Fatalf("command %q has an empty subcommand list; remove the entry", name)
		}
		previous := ""
		for _, sub := range subcommands {
			if sub == "" {
				t.Fatalf("command %q has an empty subcommand", name)
			}
			if previous != "" && sub <= previous {
				t.Fatalf("subcommands of %q must stay sorted and unique: %q after %q", name, sub, previous)
			}
			previous = sub
		}
	}
}

func TestCommandSubcommandsDocumented(t *testing.T) {
	var out bytes.Buffer
	(&App{out: &out}).printHelp()
	help := out.String()
	for _, spec := range commandTable {
		for _, sub := range commandSubcommands[spec.name] {
			if !strings.Contains(spec.usage, sub) {
				t.Errorf("subcommand %q of %q is missing from commandTable usage %q", sub, spec.name, spec.usage)
			}
			if !spec.compatibilityScaffold() && !usageNotInHelp[spec.name] && !strings.Contains(help, sub) {
				t.Errorf("subcommand %q of %q is missing from printHelp output", sub, spec.name)
			}
		}
	}
	for name, subcommands := range commandSubcommands {
		if !strings.Contains(name, " ") {
			continue
		}
		if groupSubcommandsVerifiedByDispatch[name] {
			continue
		}
		for _, sub := range subcommands {
			if !strings.Contains(help, sub) {
				t.Errorf("group subcommand %q of %q is missing from printHelp output; document it or verify it against the nested dispatch switch", sub, name)
			}
		}
	}
}

// commandFunctionBody locates the source body of the dispatch function for
// one command by matching its normalized name, so the completion vocabulary
// cannot drift from the dispatch switch without failing a test.
func commandFunctionBody(t *testing.T, name string) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test source file")
	}
	lookup := name
	if override, ok := nestedDispatchFunctions[lookup]; ok {
		lookup = override
	}
	dir := filepath.Dir(thisFile)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read app package sources: %v", err)
	}
	want := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(lookup, "-", ""), " ", ""))
	if !strings.Contains(name, " ") {
		want += "command"
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		src := string(raw)
		marker := "func (a *App) "
		for searchFrom := 0; ; searchFrom++ {
			relative := strings.Index(src[searchFrom:], marker)
			if relative < 0 {
				break
			}
			position := searchFrom + relative
			searchFrom = position
			offset := position + len(marker)
			end := strings.Index(src[offset:], "(")
			if end < 0 {
				continue
			}
			function := src[offset : offset+end]
			if strings.ToLower(strings.ReplaceAll(function, "-", "")) != want {
				continue
			}
			bodyStart := offset + end
			if next := strings.Index(src[bodyStart:], "\nfunc "); next >= 0 {
				return src[bodyStart : bodyStart+next]
			}
			return src[bodyStart:]
		}
	}
	t.Fatalf("dispatch function for command %q not found in package sources", name)
	return ""
}

// nestedDispatchFunctions maps two-level group keys to the dispatch
// functions that hold their nested switches; the normalized-name lookup
// only covers top-level command functions.
var nestedDispatchFunctions = map[string]string{
	"approval grant":            "approvalGrantCommand",
	"mcp client":                "mcpClientCommand",
	"mcp credential":            "mcpCredentialCommand",
	"run execution-interaction": "runExecutionInteraction",
	"run execution-permission":  "runExecutionPermission",
	"run execution-profile":     "runExecutionProfile",
	"run schedule":              "runSchedule",
	"run steer":                 "runOperatorSteering",
	"run wake":                  "runWake",
	"skill candidate":           "skillCandidateCommand",
	"run delegation":            "runDelegation",
	"skill import":              "skillCommand",
	"skill list":                "skillCommand",
	"context instructions":      "contextCommand",
	"context memory":            "contextMemory",
	"run delivery":              "runDeliveryCheckpoint",
	"run fanout":                "runFanout",
	"run plan":                  "runPlanDelivery",
	"run sandbox":               "runSandboxManifest",
	"run standard-code":         "runStandardCode",
	"report finding":            "reportFindingCommand",
	"skill catalog":             "skillCatalogCommand",
	"workspace checkpoint":      "workspaceCheckpointCommand",
}

func TestCommandSubcommandsMatchDispatch(t *testing.T) {
	for name, subcommands := range commandSubcommands {
		body := commandFunctionBody(t, name)
		if name == "mcp credential" {
			body += functionBodyByExactName(t, "mcpOAuthCommand")
		}
		for _, sub := range subcommands {
			if !strings.Contains(body, sub) {
				t.Errorf("subcommand %q of %q does not appear in its dispatch source; the vocabulary drifted", sub, name)
			}
		}
	}
}

// groupSubcommandsVerifiedByDispatch lists two-level groups whose full
// vocabulary is not printed by printHelp but is pinned to the dispatch
// source by a dedicated coverage test instead.
var groupSubcommandsVerifiedByDispatch = map[string]bool{
	"run sandbox": true,
}

// TestRunSandboxCompletionCoversDispatchVocabulary walks the direction
// TestCommandSubcommandsMatchDispatch cannot: every subcommand named in the
// dispatch's own usage line must be completable, so dispatch entries cannot
// appear that completion misses.
func TestRunSandboxCompletionCoversDispatchVocabulary(t *testing.T) {
	body := commandFunctionBody(t, "run sandbox")
	marker := "usage: universal-code run sandbox "
	start := strings.Index(body, marker)
	if start < 0 {
		t.Fatal("run sandbox dispatch lost its usage vocabulary line")
	}
	rest := body[start+len(marker):]
	end := strings.Index(rest, "\"")
	if end < 0 {
		t.Fatal("run sandbox usage vocabulary line is unterminated")
	}
	sandboxCandidates, directive := completionCandidates([]string{"run", "sandbox"}, "")
	known := map[string]bool{}
	for _, name := range sandboxCandidates {
		known[name] = true
	}
	if directive != completionDirectiveNoFileComp {
		t.Fatalf("run sandbox candidates must carry the no-file directive, got %d", directive)
	}
	missing := []string{}
	for _, word := range strings.Split(rest[:end], "|") {
		if !known[word] {
			missing = append(missing, word)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("run sandbox completion misses dispatch subcommands: %v", missing)
	}
}

// usageNotInHelp lists commands whose canonical usage line is not printed
// by printHelp: their usage lives in the command's own error output.
var usageNotInHelp = map[string]bool{
	"completion": true,
}

func TestCommandTableUsageMatchesHelp(t *testing.T) {
	var out bytes.Buffer
	(&App{out: &out}).printHelp()
	help := out.String()
	for _, spec := range commandTable {
		if spec.compatibilityScaffold() || usageNotInHelp[spec.name] {
			continue
		}
		if !strings.Contains(help, spec.usage) {
			t.Errorf("usage %q for command %q is missing from printHelp; update both together", spec.usage, spec.name)
		}
	}
}

func TestCompleteListsCommonCommandsForEmptyPrefix(t *testing.T) {
	out, err := dispatchForOutput(t, "__complete", "")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	got := completionCandidatesFromOutput(t, out, ":4")
	want := commonCommandNames()
	if len(got) != len(want) {
		t.Fatalf("got %d candidates, want %d: %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("candidate %d = %q, want %q", i, got[i], want[i])
		}
	}
}

// Exercise user-visible discovery, not just the command registry. A poisoned
// home makes accidental store/provider initialization fail even without data.
func TestLegacyScaffoldCommandDiscovery(t *testing.T) {
	t.Setenv("UNIVERSAL_CODE_HOME", "must-not-open")
	t.Setenv(completeProtocolEnvironment, "4")
	run := func(args ...string) string {
		t.Helper()
		out, stderr, code := executeTestCommand(t, args...)
		if code != 0 || stderr != "" {
			t.Fatalf("%v exited %d, stderr=%q", args, code, stderr)
		}
		return out
	}
	for _, args := range [][]string{nil, {"help"}, {"-h"}, {"--help"}, {"help", "--help"}} {
		out := run(args...)
		if strings.Contains(out, "universal-code ctf ") || strings.Contains(out, "universal-code script ") ||
			!strings.Contains(out, "universal-code thread create") {
			t.Errorf("%v should list the live thread command but not compatibility scaffolds", args)
		}
	}
	for _, command := range []string{"ctf", "script"} {
		for _, words := range [][]string{{}, {"help"}} {
			args := append([]string{"__complete"}, words...)
			names := completionCandidatesFromOutput(t, run(append(args, "")...), ":4")
			if slices.Contains(names, command) || !slices.Contains(names, "thread") {
				t.Errorf("%v offered incorrect top-level commands: %v", args, names)
			}
			if got := completionCandidatesFromOutput(t, run(append(args, command)...), ":0"); len(got) != 0 {
				t.Errorf("%v %s must not advertise a legacy command: %v", args, command, got)
			}
		}
		if slices.Contains(suggestCommands(command+"x"), command) {
			t.Errorf("typo suggestions still promote %q", command)
		}
	}
	for _, tc := range []struct {
		command, description, usage string
		subs                        []string
	}{
		{"ctf", "worksheet", "ctf init|analyze|writeup", []string{"analyze", "init", "writeup"}},
		{"script", "dry run", "script new|run", []string{"new", "run"}},
	} {
		out := run("help", tc.command)
		if !strings.Contains(out, "Compatibility only") || !strings.Contains(out, tc.description) ||
			!strings.Contains(out, tc.usage) {
			t.Errorf("explicit %s help must explain the legacy behavior and syntax: %q", tc.command, out)
		}
		got := completionCandidatesFromOutput(t, run("__complete", tc.command, ""), ":4")
		if !slices.Equal(got, tc.subs) {
			t.Errorf("explicit %s subcommands changed: %v", tc.command, got)
		}
	}
	// The Script profile is still live; hiding the similarly named command
	// must not hide the flag value or the legacy parser's options.
	for _, tc := range []struct{ args, want []string }{
		{[]string{"exec", "--profile", "scr"}, []string{"script"}},
		{[]string{"script", "run", "--loc"}, []string{"--local"}},
	} {
		got := completionCandidatesFromOutput(t, run(append([]string{"__complete"}, tc.args...)...), ":4")
		if !slices.Equal(got, tc.want) {
			t.Errorf("%v: got %v, want %v", tc.args, got, tc.want)
		}
	}
}

func TestCompleteFiltersByPrefix(t *testing.T) {
	out, err := dispatchForOutput(t, "__complete", "git-")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	got := completionCandidatesFromOutput(t, out, ":4")
	want := []string{"git-advanced", "git-op", "git-remote"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("candidate %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestCompleteCompletesHelpArgument(t *testing.T) {
	out, err := dispatchForOutput(t, "__complete", "help", "wo")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	if got := completionCandidatesFromOutput(t, out, ":4"); len(got) != 1 || got[0] != "workspace" {
		t.Fatalf("'help wo' must complete workspace only, got %q", out)
	}
}

func TestCompleteSecondLevelSubcommands(t *testing.T) {
	out, err := dispatchForOutput(t, "__complete", "workspace", "")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	if got := completionCandidatesFromOutput(t, out, ":4"); len(got) != len(commandSubcommands["workspace"]) {
		t.Fatalf("workspace must complete its full subcommand set, got %v", got)
	}
	out, err = dispatchForOutput(t, "__complete", "run", "st")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	if got := completionCandidatesFromOutput(t, out, ":4"); len(got) != 4 || got[0] != "standard-code" || got[1] != "start" || got[2] != "steer" || got[3] != "step" {
		t.Fatalf("'run st' must complete the four st-subcommands sorted, got %v", got)
	}
	out, err = dispatchForOutput(t, "__complete", "completion", "")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	if got := completionCandidatesFromOutput(t, out, ":4"); len(got) != 3 || got[0] != "bash" || got[1] != "fish" || got[2] != "zsh" {
		t.Fatalf("'completion ' must complete bash, fish, and zsh, got %v", got)
	}
}

func TestCompleteDeeperPositionsOfferNothing(t *testing.T) {
	for _, args := range [][]string{
		{"__complete", "workspace", "init", ""},
		{"__complete", "help", "workspace", ""},
		{"__complete", "not-a-command", ""},
		{"__complete", "exec", ""}, // exec takes a prompt, not a subcommand
	} {
		out, err := dispatchForOutput(t, args...)
		if err != nil {
			t.Fatalf("dispatch %v: %v", args, err)
		}
		if got := completionCandidatesFromOutput(t, out, ":0"); len(got) != 0 {
			t.Fatalf("deep positions must offer no candidates for %v, got %v", args, got)
		}
	}
}

// TestCompleteOmitsDirectiveWithoutHandshake pins the legacy wire shape:
// without the protocol handshake the binary emits candidate lines only, so
// completion scripts installed by earlier releases never see protocol
// markers like ":4" among the offered candidates.
func TestCompleteOmitsDirectiveWithoutHandshake(t *testing.T) {
	t.Setenv(completeProtocolEnvironment, "")
	var out bytes.Buffer
	a := &App{out: &out}
	if err := a.dispatch(context.Background(), []string{"__complete", "git-"}); err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != 3 || lines[0] != "git-advanced" || lines[1] != "git-op" || lines[2] != "git-remote" {
		t.Fatalf("legacy output must be candidate lines only, got %q", out.String())
	}
	for _, line := range lines {
		if strings.HasPrefix(line, ":") {
			t.Fatalf("directive line %q leaked without the handshake", line)
		}
	}
}

func TestPrintCommandHelpKnownCommand(t *testing.T) {
	out, err := dispatchForOutput(t, "help", "workspace")
	if err != nil {
		t.Fatalf("dispatch help workspace: %v", err)
	}
	if !strings.HasPrefix(out, "workspace - Initialize and inspect source workspaces\n") {
		t.Fatalf("help output missing description line: %q", out)
	}
	if !strings.Contains(out, "usage: universal-code workspace init|list|show|tree|read|checkpoint\n") {
		t.Fatalf("help output missing usage line: %q", out)
	}
}

func TestPrintCommandHelpUnknownCommandSuggests(t *testing.T) {
	_, err := dispatchForOutput(t, "help", "wrkspace")
	if err == nil || !strings.Contains(err.Error(), "workspace") {
		t.Fatalf("help with an unknown command must suggest, got %v", err)
	}
}

func TestHelpFlagAliasesKeepFullHelp(t *testing.T) {
	for _, args := range [][]string{{"help", "-h"}, {"help", "--help"}, {"-h"}} {
		out, err := dispatchForOutput(t, args...)
		if err != nil {
			t.Fatalf("dispatch %v: %v", args, err)
		}
		if !strings.Contains(out, "Usage:") {
			t.Fatalf("dispatch %v must render the full help, got %q", args, out)
		}
	}
}

func TestCompletionCommandEmitsBashScript(t *testing.T) {
	out, err := dispatchForOutput(t, "completion", "bash")
	if err != nil {
		t.Fatalf("dispatch completion bash: %v", err)
	}
	if !strings.Contains(out, "complete -F _universal_code_completions universal-code") {
		t.Fatalf("bash script missing complete registration: %q", out)
	}
	if !strings.Contains(out, "__complete") {
		t.Fatalf("bash script must delegate to __complete: %q", out)
	}
	if !strings.Contains(out, "UNIVERSAL_CODE_COMPLETE_PROTOCOL=4") {
		t.Fatalf("bash script must opt into the directive protocol handshake: %q", out)
	}
	if strings.Contains(out, "COMPREPLY=($(compgen") {
		t.Fatalf("bash script must not re-split candidates through compgen, which cuts names at spaces: %q", out)
	}
}

func TestBashReadlineCompletesFilesAndCommands(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a POSIX shell and executable")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is unavailable")
	}
	dir := t.TempDir()
	// Print the arguments that Bash actually passes after a Tab completion.
	const cli = `#!/bin/sh
if [ "$1" = __complete ]; then
    [ "$UNIVERSAL_CODE_COMPLETE_PROTOCOL" = 4 ] || exit 1
    case "$2" in
        skill|tool) printf ':0\n' ;;
        exec) [ "$3" = --profile ] && [ "$4" = re ] && printf 'review\n:4\n' ;;
        wo) printf 'workspace\n:4\n' ;;
    esac
else
    printf '[%s]' "$@"
    printf '\n'
fi
`
	if err := os.WriteFile(filepath.Join(dir, "universal-code"), []byte(cli), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), bash, "--noprofile", "--norc", "-i")
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "INPUTRC=/dev/null", "TERM=dumb"}
	cmd.Stdin = strings.NewReader(bashCompletionScript + `
export PATH="$PWD:$PATH"
mkdir packages workspace
touch 'release notes.zip'
` +
		"universal-code skill import rele\t\n" +
		"universal-code skill import pack\tbundle.zip\n" +
		"universal-code exec --profile=re\t\n" +
		"universal-code tool invoke example --payload-file=rele\t\n" +
		"COMP_WORDBREAKS=${COMP_WORDBREAKS//=/}\n" +
		"universal-code tool invoke example --payload-file=pack\tbundle.zip\n" +
		"universal-code wo\tlist\nexit\n")
	got, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	want := "[skill][import][release notes.zip]\n[skill][import][packages/bundle.zip]\n" +
		"[exec][--profile=review]\n[tool][invoke][example][--payload-file=release notes.zip]\n" +
		"[tool][invoke][example][--payload-file=packages/bundle.zip]\n[workspace][list]\n"
	if string(got) != want {
		t.Fatalf("arguments after Tab completion:\ngot  %q\nwant %q", got, want)
	}
}

func TestCompletionCommandEmitsZshScript(t *testing.T) {
	out, err := dispatchForOutput(t, "completion", "zsh")
	if err != nil {
		t.Fatalf("dispatch completion zsh: %v", err)
	}
	if !strings.HasPrefix(out, "#compdef universal-code") {
		t.Fatalf("zsh script must start with #compdef: %q", out)
	}
	if !strings.Contains(out, "__complete") {
		t.Fatalf("zsh script must delegate to __complete: %q", out)
	}
	if !strings.Contains(out, `"${(@)words[2,CURRENT]}"`) || strings.Contains(out, "words[2,-1]") {
		t.Fatalf("zsh script must slice words up to CURRENT so trailing arguments do not suppress mid-line completion: %q", out)
	}
	// Simulates Zsh passing ${(@)words[2,CURRENT]} when the cursor sits after
	// "wo" in `universal-code wo list` (CURRENT=2) and at end-of-line `universal-code workspace in` (CURRENT=3).
	midLine, err := dispatchForOutput(t, "__complete", "wo")
	if err != nil {
		t.Fatalf("mid-line cursor slice failed: %v", err)
	}
	if got := completionCandidatesFromOutput(t, midLine, ":4"); len(got) != 1 || got[0] != "workspace" {
		t.Fatalf("mid-line cursor slice must complete workspace, got %q", midLine)
	}
	endOfLine, err := dispatchForOutput(t, "__complete", "workspace", "in")
	if err != nil {
		t.Fatalf("end-of-line cursor slice failed: %v", err)
	}
	if got := completionCandidatesFromOutput(t, endOfLine, ":4"); len(got) != 1 || got[0] != "init" {
		t.Fatalf("end-of-line cursor slice must complete init, got %q", endOfLine)
	}
}

func TestPrintCommandHelpListsFullDoctorAndRunVocabularies(t *testing.T) {
	doctorOut, err := dispatchForOutput(t, "help", "doctor")
	if err != nil {
		t.Fatalf("dispatch help doctor: %v", err)
	}
	for _, sub := range commandSubcommands["doctor"] {
		if !strings.Contains(doctorOut, sub) {
			t.Fatalf("help doctor missing subcommand %q: %q", sub, doctorOut)
		}
	}
	runOut, err := dispatchForOutput(t, "help", "run")
	if err != nil {
		t.Fatalf("dispatch help run: %v", err)
	}
	if !strings.Contains(runOut, "standard-code") {
		t.Fatalf("help run missing standard-code: %q", runOut)
	}
}

func TestCompletionCommandRejectsUnknownShell(t *testing.T) {
	_, err := dispatchForOutput(t, "completion", "tcsh")
	if err == nil || !strings.Contains(err.Error(), "bash, zsh, fish") {
		t.Fatalf("unknown shell must list supported shells, got %v", err)
	}
}

func TestCompletionCommandEmitsFishScript(t *testing.T) {
	out, err := dispatchForOutput(t, "completion", "fish")
	if err != nil {
		t.Fatalf("dispatch completion fish: %v", err)
	}
	for _, want := range []string{
		"function __universal_code_complete",
		"commandline -opc) (commandline -ct)",
		"$tokens[2..-1]",
		"complete -c universal-code -f -a '(__universal_code_complete)'",
		"__fish_complete_path",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("fish script missing %q: %q", want, out)
		}
	}
}

func TestCompletionCommandRequiresShell(t *testing.T) {
	for _, args := range [][]string{{"completion"}, {"completion", "bash", "zsh"}} {
		if _, err := dispatchForOutput(t, args...); err == nil {
			t.Fatalf("dispatch %v must require exactly one shell", args)
		}
	}
}

func TestFlagValueVocabularyIntegrity(t *testing.T) {
	for key, values := range flagValueVocabulary {
		flagIdx := strings.LastIndex(key, " --")
		if flagIdx < 0 {
			t.Fatalf("flag value key %q must end with a --flag", key)
		}
		commandKey := key[:flagIdx]
		flag := key[flagIdx+1:]
		if _, ok := commandFlags[commandKey]; !ok {
			t.Fatalf("flag value key %q: command key %q has no flag vocabulary", key, commandKey)
		}
		if !slices.Contains(commandFlags[commandKey], flag) {
			t.Fatalf("flag value key %q: flag %q is not in the command's flag vocabulary", key, flag)
		}
		previous := ""
		for _, value := range values {
			if previous != "" && value <= previous {
				t.Fatalf("values of %q must stay sorted and unique: %q after %q", key, value, previous)
			}
			previous = value
		}
	}
}

// flagValueSourceExceptions lists value keys whose choices come from domain
// constants rather than literals in the dispatch source (the category help
// string carries the default only).
var flagValueSourceExceptions = map[string]bool{
	"note create --category": true,
}

func TestFlagValueVocabularyMatchDispatch(t *testing.T) {
	for key, values := range flagValueVocabulary {
		if key == "exec --profile" {
			for _, value := range values {
				if _, err := domain.ParseProfile(value); err != nil {
					t.Errorf("exec --profile completes %q, which its parser rejects: %v", value, err)
				}
			}
			continue
		}
		flagIdx := strings.LastIndex(key, " --")
		commandKey := key[:flagIdx]
		body := commandFunctionBody(t, commandKey)
		for _, value := range values {
			if flagValueSourceExceptions[key] {
				continue
			}
			if !strings.Contains(body, value) {
				t.Errorf("flag value %q of %q does not appear in its dispatch source; the vocabulary drifted", value, key)
			}
		}
	}
}

func TestCompleteFlagValues(t *testing.T) {
	out, err := dispatchForOutput(t, "__complete", "exec", "--profile", "")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	want := []string{"code", "learn", "review", "script"}
	if got := completionCandidatesFromOutput(t, out, ":4"); !slices.Equal(got, want) {
		t.Fatalf("'exec --profile' completions = %v, want %v", got, want)
	}
	out, err = dispatchForOutput(t, "__complete", "todo", "create", "--priority", "hi")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	if got := completionCandidatesFromOutput(t, out, ":4"); len(got) != 1 || got[0] != "high" {
		t.Fatalf("'todo create --priority hi' must complete high only, got %v", got)
	}
	out, err = dispatchForOutput(t, "__complete", "note", "create", "--visibility", "")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	if got := completionCandidatesFromOutput(t, out, ":4"); len(got) != 3 || got[0] != "owner" || got[1] != "root" || got[2] != "run" {
		t.Fatalf("'note create --visibility' must complete the three visibilities, got %v", got)
	}
}

func TestCompleteAttachedFlagValues(t *testing.T) {
	for _, test := range []struct {
		args      []string
		want      []string
		directive string
	}{
		{[]string{"exec", "--profile=re"}, []string{"--profile=review"}, ":4"},
		{[]string{"todo", "create", "title", "--priority="}, []string{"--priority=critical", "--priority=high", "--priority=low", "--priority=normal"}, ":4"},
		{[]string{"exec", "--profile=unknown"}, nil, ":4"},
		{[]string{"tool", "invoke", "tool-name", "--payload-file=sample"}, nil, ":0"},
	} {
		out, err := dispatchForOutput(t, append([]string{"__complete"}, test.args...)...)
		if err != nil {
			t.Fatal(err)
		}
		if got := completionCandidatesFromOutput(t, out, test.directive); !slices.Equal(got, test.want) {
			t.Errorf("%v: got %v, want %v", test.args, got, test.want)
		}
	}
}

func TestCompleteRunFlagsAtTheirDispatchPaths(t *testing.T) {
	for _, test := range []struct {
		args []string
		want []string
	}{
		{[]string{"run", "delivery", "checkpoint", "work-id", "--oper"}, []string{"--operation-key", "--operator"}},
		{[]string{"run", "delivery", "list", "run-id", "--l"}, []string{"--limit"}},
		{[]string{"run", "events", "run-id", "--"}, []string{"--after-sequence", "--follow", "--max-events", "--timeout"}},
		{[]string{"run", "start", "run-id", "--"}, []string{"--stream", "--timeout"}},
	} {
		out, err := dispatchForOutput(t, append([]string{"__complete"}, test.args...)...)
		if err != nil {
			t.Fatal(err)
		}
		if got := completionCandidatesFromOutput(t, out, ":4"); !slices.Equal(got, test.want) {
			t.Errorf("%v: got %v, want %v", test.args, got, test.want)
		}
	}
	if got := commandSubcommands["run delivery checkpoint"]; len(got) != 0 {
		t.Errorf("checkpoint takes a work ID, unexpected subcommands %v", got)
	}
}

// TestCompleteFlagsAfterPositionalAndPathShapedValues pins the two shapes
// the manual documents for tool invoke: flags still complete after the
// positional tool name, and --payload-file publishes no value vocabulary so
// its value position hands back to the shell's path completion.
func TestCompleteFlagsAfterPositionalAndPathShapedValues(t *testing.T) {
	out, err := dispatchForOutput(t, "__complete", "tool", "invoke", "web.browser", "--pay")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	if got := completionCandidatesFromOutput(t, out, ":4"); len(got) != 2 || got[0] != "--payload" || got[1] != "--payload-file" {
		t.Fatalf("flags after the tool name must still complete, got %v", got)
	}
	out, err = dispatchForOutput(t, "__complete", "tool", "invoke", "web.browser", "--payload-file", "")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	if got := completionCandidatesFromOutput(t, out, ":0"); len(got) != 0 {
		t.Fatalf("--payload-file values must hand back to path completion, got %v", got)
	}
	// A published value vocabulary still completes across the positional
	// title argument.
	out, err = dispatchForOutput(t, "__complete", "todo", "create", "write tests", "--priority", "")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	if got := completionCandidatesFromOutput(t, out, ":4"); len(got) != 4 || got[0] != "critical" || got[3] != "normal" {
		t.Fatalf("'todo create <title> --priority' must complete the four priorities, got %v", got)
	}
	// Flag values that are not published must not suppress path completion
	// for arbitrary flags either.
	out, err = dispatchForOutput(t, "__complete", "tool", "invoke", "web.browser", "--run", "")
	if err != nil {
		t.Fatalf("dispatch __complete: %v", err)
	}
	if got := completionCandidatesFromOutput(t, out, ":0"); len(got) != 0 {
		t.Fatalf("unpublished flag values must hand back to path completion, got %v", got)
	}
}
