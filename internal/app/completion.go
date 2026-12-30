package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

// commandSpec describes one top-level command for completion and help.
// The table is the single source of truth for command discovery:
// unknown-command suggestions, __complete candidates, and per-command
// help all derive from it. Compatibility scaffolds still have entries for
// explicit lookup but are not suggested as general-purpose commands.
type commandSpec struct {
	name        string
	description string
	usage       string
}

// commandTable lists every top-level dispatch case in lexicographic
// order. The hidden plumbing command "__complete" is deliberately
// excluded: it is a completion protocol, not a user-facing command.
var commandTable = []commandSpec{
	{"analyzer", "Execute the analyzer pass over a run", "universal-code analyzer execute"},
	{"api", "Serve the HTTP API and print the OpenAPI document", "universal-code api serve|openapi"},
	{"approval", "Review, approve, deny, and grant tool approvals", "universal-code approval list|show|approve-once|approve-for-thread|deny|grant"},
	{"artifact", "List, show, read, and verify run artifacts", "universal-code artifact list|show|read|verify"},
	{"code-intel", "Show code intelligence status and qualification", "universal-code code-intel status|qualify"},
	{"completion", "Emit shell completion scripts for bash, zsh, or fish", "universal-code completion bash|zsh|fish"},
	{"context", "Compact context and manage instructions and memory", "universal-code context compact|show|instructions|memory"},
	{"ctf", "Compatibility only: create local scaffolds; analyze writes a worksheet, not a model analysis", "universal-code ctf init|analyze|writeup"},
	{"debug", "Run bounded debug queries against a run", "universal-code debug query --run <run-id> [bounded filters] [--json]"},
	{"doctor", "Diagnose installation, runtime readiness, and run health", "universal-code doctor portable|snapshot|bundle|browser-readiness|browser-network-probe|browser-network-review"},
	{"drydock", "Manage deterministic run checkpoints, rewind, fork, and cleanup", "universal-code drydock status|create|use|checkpoint|rewind|undo|fork|deliver|cleanup|reconcile|gc"},
	{"edit", "Propose and review workspace file edits", "universal-code edit propose|list|show|review-approve|review-deny|approve|apply|deny"},
	{"exec", "Start a one-shot agent run and print its result", execUsage},
	{"git-advanced", "Preview and run advanced Git operations against a workspace", "universal-code git-advanced status|discover-hunks|preview|run"},
	{"git-op", "Review and execute typed local Git mutations bound to a run", "universal-code git-op stage|unstage|commit|create-branch|switch-branch --run <run-id> [--path p]... [--all] [--message m] [--branch b] --operation-key <key> [--confirm]"},
	{"git-remote", "Review and execute network-scoped Git remote and PR operations", "universal-code git-remote fetch|pull|push-branch|create-pr|update-pr --run <run-id> --remote <https-url> --branch <name> [--base <name>] [--title <t>] [--body <b>] [--pr-number <n>] [--credential <name>] [--ttl 30s] --operation-key <key> [--confirm]"},
	{"github-review", "Configure credentials and drive GitHub review evidence", "universal-code github-review configure|credential|login|qualify|fetch|evidence|status|write|recover"},
	{"headless", "Stream headless run events", "universal-code headless events"},
	{"help", "Show the command list or details for one command", "universal-code help [command]"},
	{"hooks", "Inspect registered lifecycle hooks", "universal-code hooks list|validate"},
	{"learn", "Ask the learn route a one-off question", "universal-code learn ask"},
	{"mcp", "Serve, connect, and configure MCP servers and credentials", "universal-code mcp serve|client|credential"},
	{"model", "List models and set route bindings", "universal-code model list [--provider <id>] | model set <route> <provider/model>"},
	{"note", "Create and manage workspace notes", "universal-code note create|list|show|get|update|archive|restore"},
	{"office", "Install the optional Office document engine", "universal-code office install"},
	{"once-command", "List once-command proposals for a run (legacy)", "universal-code once-command proposals <run-id>"},
	{"plugin", "Stage, review, trust, and roll back plugins", "universal-code plugin stage|import-url|import-git|list|show|review|rollback|trust-publisher|revoke-publisher|stage-mcp"},
	{"project-config", "Inspect or migrate project settings", projectConfigUsage},
	{"provider", "List, test, and qualify model providers and import pricing", "universal-code provider list|test|qualify|price-import|price-list"},
	{"report", "Show reports, findings, and checks", "universal-code report show|finding|check"},
	{"run", "Create, inspect, and drive execution runs", "universal-code run create|adapt-task|list|show|mode|phase|execution-profile|execution-interaction|execution-permission|browser-cdp-permission|capability-readiness|command-plan|command-execute|host-execute|project-action|command-proposal|events|usage|start|step|execute|checkpoint|graph|lease|finish|fail|pause|resume|cancel|delegations|delegation|specialist-step|plans|plan|delivery|steer|fanouts|fanout|sandbox|standard-code|wake|schedule"},
	{"sandbox", "Validate sandbox templates and local readiness", "universal-code sandbox validate|template|local-readiness"},
	{"script", "Compatibility only: new writes a template; run records a proposal whose approval completes as a dry run, never host execution", "universal-code script new|run"},
	{"session", "Manage run-local sessions, checkpoints, forks, and resumes", "universal-code session create|list|send|history|tree|checkpoint|fork|resume"},
	{"skill", "Manage packaged skills, candidates, selections, and workspace discovery", "universal-code skill list|discover|show|validate|package|import|import-url|import-git|import-dir|installed|remove|candidate|candidates|select|selection|select-external|external-selection|catalog"},
	{"thread", "Create and manage persistent task threads", "universal-code thread create|list|show|send|compact|compactions|history|rename|pin|archive|restore|delete|export"},
	{"todo", "Create and manage run todo items", "universal-code todo create|list|show|update|start|block|reopen|unblock|complete|cancel"},
	{"tool", "Inspect, invoke, approve, and deny gateway tools", "universal-code tool schema|invoke|list|show|approve|deny"},
	{"tui", "Open the terminal UI for a run or session", "universal-code tui [--run <run-id> | --session <session-id>] [--print]"},
	{"ui-evidence", "Inspect UI evidence artifacts", "universal-code ui-evidence list|show|artifact"},
	{"version", "Print the product name and version", "universal-code version"},
	{"web-evidence", "Inspect collected web evidence for a run", "universal-code web-evidence list --run <run-id> [--limit <n>]"},
	{"workspace", "Initialize and inspect source workspaces", "universal-code workspace init|list|show|tree|read|checkpoint"},
}

// Completion directives mirror cobra's values so generic tooling can
// interop with the protocol: 0 lets the shell add its default completion
// (file paths at positions the CLI does not complete) and 4 suppresses it
// wherever the CLI already provided candidates.
const (
	completionDirectiveDefault    = 0
	completionDirectiveNoFileComp = 4
)

// These whole namespaces exist for callers who explicitly request them. Do
// not filter subcommands or flag values: for example, the live Script profile
// and script run --local still have their original completion contracts.
func (s commandSpec) compatibilityScaffold() bool {
	return s.name == "ctf" || s.name == "script"
}

func commonCommandNames() []string {
	names := make([]string, 0, len(commandTable))
	for _, spec := range commandTable {
		if spec.compatibilityScaffold() {
			continue
		}
		names = append(names, spec.name)
	}
	return names
}

func findCommandSpec(name string) (commandSpec, bool) {
	for _, spec := range commandTable {
		if spec.name == name {
			return spec, true
		}
	}
	return commandSpec{}, false
}

// completeProtocolEnvironment is the handshake shell scripts use to declare
// they understand the trailing ":<directive>" line. Consumers generated
// before the directive protocol — including scripts already installed by
// earlier releases — receive plain candidate lines only, so upgrading the
// binary alone never leaks protocol markers like ":4" into the offered
// candidates.
const completeProtocolEnvironment = "UNIVERSAL_CODE_COMPLETE_PROTOCOL"

// completeCommand implements the hidden "__complete" protocol consumed by
// the generated shell scripts: every argument is a word from the command
// line and the last one is the word being completed. Candidates print one
// per line; an empty result means no completion. The trailing directive
// line is only emitted when the caller opted into the protocol.
func (a *App) completeCommand(args []string) error {
	var context []string
	var prefix string
	if len(args) > 0 {
		context = args[:len(args)-1]
		prefix = args[len(args)-1]
	}
	candidates, directive := completionCandidates(context, prefix)
	for _, candidate := range candidates {
		fmt.Fprintln(a.out, candidate)
	}
	if os.Getenv(completeProtocolEnvironment) == "4" {
		fmt.Fprintf(a.out, ":%d\n", directive)
	}
	return nil
}

// commandSubcommands lists the verified dispatch vocabulary: first-level
// subcommands under their command name, and second-level group arguments
// under "command group" keys, verified against each nested dispatch switch
// (several entries are absent from the help text). Entries are sorted;
// deeper levels are not completed yet.
var commandSubcommands = map[string][]string{
	"analyzer":       {"execute"},
	"api":            {"openapi", "serve"},
	"approval":       {"approve-for-thread", "approve-once", "deny", "grant", "list", "show"},
	"artifact":       {"list", "read", "show", "verify"},
	"code-intel":     {"qualify", "status"},
	"completion":     {"bash", "fish", "zsh"},
	"context":        {"compact", "instructions", "memory", "show"},
	"ctf":            {"analyze", "init", "writeup"},
	"debug":          {"query"},
	"doctor":         {"browser-network-probe", "browser-network-review", "browser-readiness", "bundle", "portable", "snapshot"},
	"drydock":        {"checkpoint", "cleanup", "create", "deliver", "fork", "gc", "reconcile", "rewind", "status", "undo", "use"},
	"edit":           {"apply", "approve", "deny", "list", "propose", "review-approve", "review-deny", "show"},
	"git-advanced":   {"discover-hunks", "preview", "run", "status"},
	"git-op":         {"commit", "create-branch", "stage", "switch-branch", "unstage"},
	"git-remote":     {"create-pr", "fetch", "pull", "push-branch", "update-pr"},
	"github-review":  {"configure", "credential", "evidence", "fetch", "login", "qualify", "recover", "status", "write"},
	"headless":       {"events"},
	"hooks":          {"list", "validate"},
	"learn":          {"ask"},
	"mcp":            {"client", "credential", "serve"},
	"model":          {"list", "set"},
	"note":           {"archive", "create", "get", "list", "restore", "show", "update"},
	"office":         {"install"},
	"once-command":   {"proposals"},
	"plugin":         {"import-git", "import-url", "list", "review", "revoke-publisher", "rollback", "show", "stage", "stage-mcp", "trust-publisher"},
	"project-config": {"migrate", "show", "validate"},
	"provider":       {"list", "price-import", "price-list", "qualify", "test"},
	"report":         {"check", "finding", "show"},
	"report finding": {"accept", "attach", "fix", "reject", "remediation", "validate", "verify"},
	"run":            {"adapt-task", "browser-cdp-permission", "cancel", "capability-readiness", "checkpoint", "command-execute", "command-plan", "command-proposal", "create", "delegation", "delegations", "delivery", "events", "execute", "execution-interaction", "execution-permission", "execution-profile", "fail", "fanout", "fanouts", "finish", "graph", "host-execute", "lease", "list", "mode", "pause", "phase", "plan", "plans", "project-action", "resume", "sandbox", "schedule", "show", "specialist-step", "standard-code", "start", "steer", "step", "usage", "wake"},
	"sandbox":        {"local-readiness", "template", "validate"},
	"script":         {"new", "run"},
	"session":        {"checkpoint", "create", "fork", "history", "list", "resume", "send", "tree"},
	"skill":          {"candidate", "candidates", "catalog", "discover", "external-selection", "import", "import-dir", "import-git", "import-url", "installed", "list", "package", "remove", "select", "select-external", "selection", "show", "validate"},
	"thread":         {"archive", "compact", "compactions", "create", "delete", "export", "history", "list", "pin", "rename", "restore", "send", "show"},
	"todo":           {"block", "cancel", "complete", "create", "list", "reopen", "show", "start", "unblock", "update"},
	"tool":           {"approve", "deny", "invoke", "list", "schema", "show"},
	"ui-evidence":    {"artifact", "list", "show"},
	"web-evidence":   {"list"},
	"workspace":      {"checkpoint", "init", "list", "read", "show", "tree"},

	// Two-level groups: "command group" keys complete the first argument
	// after the group, mirroring the nested dispatch switches.
	"approval grant":            {"create", "list", "revoke", "show"},
	"mcp client":                {"calls", "inputs", "list", "refresh", "respond", "review", "show", "stage"},
	"mcp credential":            {"delete", "oauth-discover", "oauth-login", "oauth-status", "set", "status"},
	"run execution-interaction": {"set"},
	"run execution-permission":  {"set"},
	"run execution-profile":     {"set"},
	"run steer":                 {"cancel", "drain", "enqueue", "list", "show"},
	"run wake":                  {"cancel", "consume", "schedule", "show"},
	"skill candidate":           {"approve", "import", "list", "reject", "show"},
	"context instructions":      {"scaffold"},
	"context memory":            {"create", "delete", "disable", "edit", "enable", "export", "list", "show"},
	"run delivery":              {"checkpoint", "list", "record", "report", "show"},
	"run schedule":              {"cancel", "create", "list", "pause", "resume", "show", "tick"},
	"workspace checkpoint":      {"capture", "fork", "preview", "redo", "rewind", "timeline", "undo"},
	"run fanout":                {"execute", "execution", "plan", "report", "show"},
	"run plan":                  {"choose", "selection", "show"},
	"run delegation":            {"apply", "approve", "continue", "reject", "schedule", "show"},
	"run sandbox": {
		"begin", "cancel", "candidate", "candidate-show",
		"candidates", "cleanup", "docker-admit", "docker-attempt-resume",
		"docker-attempt-show", "docker-attempts", "docker-cancel", "docker-host-input-handoff-show",
		"docker-host-input-handoffs", "docker-host-input-show", "docker-host-inputs", "docker-plan",
		"docker-plan-show", "docker-plans", "docker-production-evidence-attempt-resume", "docker-production-evidence-attempt-show",
		"docker-production-evidence-attempts", "docker-production-evidence-capture", "docker-production-evidence-captures", "docker-production-evidence-review",
		"docker-production-evidence-review-show", "docker-production-evidence-reviews", "docker-production-evidence-show", "docker-readiness",
		"docker-rehearsal-show", "docker-rehearsals", "docker-rehearse", "docker-runtime-input-application-show",
		"docker-runtime-input-applications", "docker-runtime-input-apply", "docker-runtime-input-apply-resume", "docker-runtime-input-plan",
		"docker-runtime-input-plan-show", "docker-runtime-input-plans", "docker-runtime-input-resource-cleanup", "docker-runtime-input-resource-cleanup-resume",
		"docker-runtime-input-resource-cleanup-show", "docker-runtime-input-resource-cleanups", "docker-runtime-input-resource-inspect", "docker-runtime-input-resource-inspection-show",
		"docker-runtime-input-resource-inspections", "docker-start", "docker-start-gate-review", "docker-start-gate-review-show",
		"docker-start-gate-reviews", "docker-status", "evidence", "evidence-show",
		"evidences", "execution-show", "executions", "list",
		"observation-show", "observations", "observe", "output-simulate",
		"output-simulation-show", "output-simulations", "preflight", "preflight-show",
		"preflights", "prepare", "request", "review",
		"show",
	},
	"run standard-code": {"docker-cancel", "docker-execute", "docker-prepare", "docker-readiness", "docker-recover", "pause-and-configure", "preset"},
	"skill catalog":     {"audit", "disable", "enable", "list", "pin", "revoke", "trust"},
}

// commandFlags lists the verified flag vocabulary for a curated set of
// commands and groups, read from their flag declarations; values carry
// their leading dashes so shell prefix matching works verbatim. The ""
// key covers the top-level aliases accepted by dispatch.
var commandFlags = map[string][]string{
	"":                                {"--help", "--version", "-h", "-v"},
	"analyzer execute":                {"--confirm", "--file", "--json", "--media-type", "--run", "--text"},
	"api openapi":                     {"--output"},
	"api serve":                       {"--browser-headed", "--code-intel-config", "--enable-batch-validation-execution", "--enable-browser-cdp-control", "--enable-danger-full-access", "--enable-docker-execution", "--enable-file-edit-proposals", "--enable-full-cdp-debug", "--enable-git-advanced", "--enable-github-review", "--enable-permission-control", "--enable-provider-credentials", "--enable-scheduled-job-worker", "--enable-wake-worker", "--enable-workspace-import", "--enable-workspace-sandbox", "--git-worktree-root", "--listen", "--ui-dir"},
	"approval grant create":           {"--by", "--idempotency-key", "--reason", "--session", "--tool", "--workspace"},
	"approval grant list":             {"--limit", "--run", "--session", "--status", "--tool"},
	"approval grant revoke":           {"--by", "--idempotency-key", "--reason"},
	"approval list":                   {"--limit", "--run", "--session", "--status", "--tool"},
	"artifact list":                   {"--limit", "--run", "--source", "--stream"},
	"artifact read":                   {"--max-bytes", "--raw"},
	"code-intel status":               {"--config", "--json", "--start", "--workspace"},
	"context compact":                 {"--message", "--task", "--workspace"},
	"context instructions":            {"--confirm", "--expected-fingerprint", "--expected-live-fingerprint", "--json", "--operator", "--run", "--target", "--workspace"},
	"context instructions scaffold":   {"--json", "--print", "--target", "--workspace"},
	"context memory create":           {"--content", "--operator", "--redact-sensitive", "--reference", "--retention", "--scope", "--source-ref", "--title", "--workspace"},
	"context memory delete":           {"--operator", "--version"},
	"context memory disable":          {"--operator", "--version"},
	"context memory edit":             {"--content", "--operator", "--redact-sensitive", "--reference", "--retention", "--source-ref", "--title", "--version"},
	"context memory enable":           {"--operator", "--version"},
	"context memory list":             {"--all", "--json", "--scope", "--workspace"},
	"context show":                    {"--task"},
	"ctf init":                        {"--category", "--scope"},
	"debug query":                     {"--after", "--correlation-id", "--correlation-kind", "--from", "--json", "--limit", "--run", "--source-prefix", "--to", "--type-prefix"},
	"doctor browser-network-probe":    {"--collector", "--confirm", "--json", "--product"},
	"doctor browser-network-review":   {"--accept", "--operation-key", "--product", "--reject", "--reviewer"},
	"doctor browser-readiness":        {"--json", "--product"},
	"doctor bundle":                   {"--after", "--from", "--limit", "--run", "--source-prefix", "--to", "--type-prefix"},
	"doctor portable":                 {"--json"},
	"doctor snapshot":                 {"--json", "--run"},
	"edit apply":                      {"--operation-key", "--operator"},
	"edit deny":                       {"--reason"},
	"edit list":                       {"--session", "--status", "--workspace"},
	"edit propose":                    {"--content", "--content-file", "--path", "--session", "--workspace"},
	"edit review-approve":             {"--confirm-full", "--enable-danger-full-access", "--enable-permission-control"},
	"edit review-deny":                {"--confirm-full", "--enable-danger-full-access", "--enable-permission-control"},
	"exec":                            {"--attach", "--confirm-full", "--continue", "--enable-danger-full-access", "--enable-permission-control", "--image", "--instructions", "--json", "--max-cost-usd", "--max-tokens", "--max-tool-calls", "--max-turns", "--output-last-message", "--output-schema", "--profile", "--route", "--stdin", "--stdin-context", "--stream", "--timeout", "--workspace"},
	"headless events":                 {"--after-sequence", "--follow", "--max-events", "--poll-interval", "--timeout"},
	"hooks list":                      {"--json"},
	"mcp client calls":                {"--limit", "--run"},
	"mcp client inputs":               {"--api", "--run"},
	"mcp client list":                 {"--limit", "--run", "--workspace"},
	"mcp client respond":              {"--api", "--input", "--run"},
	"mcp client review":               {"--action", "--by", "--capability-fingerprint", "--descriptor-fingerprint"},
	"mcp client stage":                {"--file"},
	"mcp credential delete":           {"--confirm"},
	"mcp credential oauth-discover":   {"--confirm"},
	"mcp credential oauth-login":      {"--callback-port", "--client-id", "--client-id-mode", "--client-secret-env", "--confirm", "--issuer"},
	"mcp credential set":              {"--confirm", "--from-env"},
	"mcp serve":                       {"--call-timeout", "--max-concurrent", "--run", "--session-ttl", "--workspace"},
	"model list":                      {"--provider"},
	"note create":                     {"--category", "--content", "--content-file", "--evidence", "--owner", "--owner-agent", "--pin", "--source", "--tag", "--visibility"},
	"note list":                       {"--category", "--limit", "--offset", "--owner", "--owner-agent", "--pinned", "--status", "--tag", "--visibility"},
	"note update":                     {"--category", "--clear-evidence", "--clear-sources", "--clear-tags", "--content", "--content-file", "--evidence", "--owner", "--owner-agent", "--pin", "--source", "--tag", "--title", "--unpin", "--version", "--visibility"},
	"plugin import-git":               {"--archive", "--by", "--commit", "--repo", "--supersedes"},
	"plugin import-url":               {"--by", "--sha256", "--supersedes", "--url"},
	"plugin review":                   {"--action", "--by", "--capabilities", "--confirm-untrusted", "--fingerprint", "--generation"},
	"plugin rollback":                 {"--by", "--capabilities", "--confirm-untrusted", "--current-fingerprint", "--current-generation", "--target", "--target-fingerprint", "--target-generation"},
	"plugin stage":                    {"--by", "--file", "--supersedes"},
	"plugin stage-mcp":                {"--run", "--scope", "--workspace"},
	"project-config show":             {"--max-tool-calls", "--max-turns", "--profile"},
	"provider price-import":           {"--file"},
	"report check":                    {"--fail-status", "--format", "--min-severity"},
	"report finding accept":           {"--operation-key", "--operator", "--reason"},
	"report finding attach":           {"--note", "--operation-key", "--operator"},
	"report finding fix":              {"--operation-key", "--operator", "--reason"},
	"report show":                     {"--format"},
	"run create":                      {"--allow-target", "--browser-network", "--browser-origin", "--ignore-project-config", "--ignore-project-instructions", "--instruction-target", "--interactive", "--max-cost-usd", "--max-tokens", "--max-tool-calls", "--max-turns", "--network", "--phase", "--profile", "--route", "--session", "--surface", "--timeout", "--workspace"},
	"run delegation apply":            {"--operation-key", "--operator"},
	"run delegation schedule":         {"--agent", "--max-rounds", "--operation-key", "--operator", "--tools"},
	"run delegations":                 {"--limit"},
	"run delivery checkpoint":         {"--diff-audit", "--focused", "--functional", "--handoff", "--operation-key", "--operator", "--robustness", "--security-audit"},
	"run delivery list":               {"--limit"},
	"run events":                      {"--after-sequence", "--follow", "--max-events", "--timeout"},
	"run execute":                     {"--confirm-full", "--enable-danger-full-access", "--enable-permission-control", "--finish", "--max-steps", "--summary"},
	"run execution-interaction set":   {"--confirm-container-boundary", "--confirm-debug-boundary", "--confirm-workspace-trust", "--operation-key", "--operator", "--reason", "--trust"},
	"run execution-permission set":    {"--confirm-full", "--enable-danger-full-access", "--enable-permission-control", "--operation-key", "--operator", "--reason"},
	"run execution-profile set":       {"--operation-key", "--operator", "--reason"},
	"run fanout execute":              {"--max-output-tokens", "--operation-key", "--operator"},
	"run fanout plan":                 {"--operation-key", "--operator", "--path", "--tier"},
	"run fanout report":               {"--format"},
	"run host-execute":                {"--arg", "--confirm-execution", "--confirm-full", "--confirm-non-sandboxed-host-execution", "--cwd", "--enable-danger-full-access", "--enable-permission-control", "--executable", "--operation-key", "--operator", "--purpose", "--timeout"},
	"run list":                        {"--limit", "--mission", "--status"},
	"run phase":                       {"--operation-key", "--operator", "--reason"},
	"run plan choose":                 {"--manual-acceptance", "--operation-key", "--operator"},
	"run plans":                       {"--limit"},
	"run project-action":              {"--confirm-execution", "--confirm-full", "--confirm-non-sandboxed-host-execution", "--enable-danger-full-access", "--enable-docker-execution", "--enable-permission-control", "--enable-workspace-sandbox", "--operation-key", "--operator", "--path", "--prepare"},
	"run sandbox docker-admit":        {"--confirm-full", "--manifest-file", "--operation-key", "--operator"},
	"run sandbox docker-cancel":       {"--operation-key", "--operator"},
	"run sandbox docker-readiness":    {"--manifest-file"},
	"run sandbox docker-start":        {"--admission-operation-key", "--confirm-full", "--manifest-file", "--operation-key", "--operator"},
	"run schedule list":               {"--limit"},
	"run schedule show":               {"--notifications", "--rounds"},
	"run schedule tick":               {"--owner"},
	"run schedule cancel":             {"--operation-key", "--operator", "--revision"},
	"run schedule create":             {"--at", "--confirm-repair", "--deadline", "--every", "--initial-backoff-seconds", "--max-attempts", "--max-backoff-seconds", "--max-elapsed-seconds", "--max-model-calls", "--max-rounds", "--misfire", "--mode", "--notify", "--operation-key", "--operator", "--stop-on-target-terminal", "--timezone"},
	"run schedule pause":              {"--operation-key", "--operator", "--revision"},
	"run schedule resume":             {"--operation-key", "--operator", "--revision"},
	"run specialist-step":             {"--agent", "--confirm-full", "--enable-danger-full-access", "--enable-permission-control", "--operation-key", "--tools"},
	"run standard-code docker-cancel": {"--operation-key", "--operator"},
	"run standard-code preset":        {"--backend", "--confirm-workspace-trust", "--enable-docker-execution", "--enable-permission-control", "--enable-workspace-sandbox", "--expected-trust-digest", "--goal", "--json", "--operation-key", "--operator", "--workspace"},
	"run start":                       {"--stream", "--timeout"},
	"run steer cancel":                {"--operation-key", "--operator", "--reason"},
	"run steer drain":                 {"--max-steps"},
	"run steer enqueue":               {"--operation-key", "--operator"},
	"run steer list":                  {"--limit"},
	"run step":                        {"--confirm-full", "--enable-danger-full-access", "--enable-permission-control"},
	"run wake cancel":                 {"--operation-key", "--operator"},
	"run wake consume":                {"--confirm-full", "--enable-danger-full-access", "--enable-permission-control", "--max-steps", "--operator"},
	"run wake schedule":               {"--base-backoff-seconds", "--initial-delay-seconds", "--max-attempts", "--max-backoff-seconds", "--max-elapsed-seconds", "--operation-key", "--operator"},
	"script new":                      {"--language", "--workspace"},
	"script run":                      {"--idempotency-key", "--local", "--workspace"},
	"session create":                  {"--route", "--title", "--workspace"},
	"session list":                    {"--limit", "--workspace"},
	"session history":                 {"--all"},
	"session send":                    {"--operation-key"},
	"session tree":                    {"--json"},
	"skill candidate approve":         {"--candidate-fingerprint", "--operation-key", "--operator", "--reason"},
	"skill candidate import":          {"--candidate-fingerprint", "--confirm-untrusted-skill", "--operation-key", "--operator"},
	"skill candidate list":            {"--run"},
	"skill candidate reject":          {"--candidate-fingerprint", "--operation-key", "--operator", "--reason"},
	"skill candidate show":            {"--show-content"},
	"skill catalog disable":           {"--operator", "--surface"},
	"skill catalog enable":            {"--operator", "--surface"},
	"skill catalog pin":               {"--operator", "--surface"},
	"skill catalog revoke":            {"--operator"},
	"skill catalog trust":             {"--operator", "--team"},
	"skill import":                    {"--confirm-untrusted-skill", "--operation-key", "--operator", "--surface"},
	"skill list":                      {"--profile"},
	"thread create":                   {"--json", "--max-turns", "--phase", "--profile", "--route", "--surface", "--workspace"},
	"thread history":                  {"--all", "--json"},
	"thread list":                     {"--include-deleted", "--json", "--limit", "--pinned", "--status", "--title-query"},
	"thread send":                     {"--json", "--operation-key"},
	"todo create":                     {"--acceptance", "--depends-on", "--description", "--owner", "--owner-agent", "--priority"},
	"todo list":                       {"--limit", "--offset", "--owner", "--owner-agent", "--status"},
	"tool list":                       {"--session", "--status"},
	"tui":                             {"--print", "--route", "--run", "--session", "--title", "--workspace"},
	"ui-evidence artifact":            {"--output"},
	"ui-evidence list":                {"--limit", "--run", "--status"},
	"web-evidence list":               {"--limit", "--run"},
	"workspace checkpoint capture":    {"--operation-key", "--operator", "--run", "--title"},
	"workspace checkpoint fork":       {"--branch", "--checkpoint", "--expected-current", "--goal", "--operation-key", "--run", "--workspace-name", "--workspace-root"},
	"workspace checkpoint preview":    {"--checkpoint", "--expected-current", "--run"},
	"workspace checkpoint rewind":     {"--checkpoint", "--expected-current", "--operation-key", "--run"},
	"workspace checkpoint timeline":   {"--limit", "--run"},
	"workspace checkpoint undo":       {"--expected-current", "--operation-key", "--run"},
	"workspace checkpoint redo":       {"--expected-current", "--operation-key", "--run"},
	"workspace read":                  {"--max-bytes"},
	"workspace tree":                  {"--depth"},
	"tool deny":                       {"--reason"},
	"tool invoke":                     {"--operation-key", "--payload", "--payload-file", "--run"},
}

// flagValueVocabulary completes enum-style flag values: the key is
// "<command group> <flag>" and the values are the documented choices,
// verified against each flag's help string in the dispatch source.
var flagValueVocabulary = map[string][]string{
	"context memory create --scope": {"project", "user"},
	"exec --profile":                {"code", "learn", "review", "script"},
	"note create --category":        {"decision", "hypothesis", "observation", "reference", "summary"},
	"note create --visibility":      {"owner", "root", "run"},
	"skill import --surface":        {"code", "cyber"},
	"skill list --profile":          {"code", "learn", "review", "script"},
	"thread create --phase":         {"deliver", "plan"},
	"thread create --surface":       {"code", "cyber"},
	"todo create --priority":        {"critical", "high", "low", "normal"},
}

// flagCompletionKey stops at the last registered command word. Arguments after
// that word belong to its parser, even when a parent also accepts flags.
func flagCompletionKey(context []string) (string, bool) {
	if len(context) == 0 {
		return "", true
	}
	spec, ok := findCommandSpec(context[0])
	if !ok {
		return "", false
	}
	key := spec.name
	for _, word := range context[1:] {
		if !slices.Contains(commandSubcommands[key], word) {
			break
		}
		key += " " + word
	}
	_, ok = commandFlags[key]
	return key, ok
}

func flagValueKey(context []string, flag string) (string, bool) {
	key, ok := flagCompletionKey(context)
	if !ok {
		return "", false
	}
	key += " " + flag
	_, ok = flagValueVocabulary[key]
	return key, ok
}

// completionCandidates resolves the candidates and the shell directive for
// the current position: positions with candidates suppress the shell's
// file completion, and empty positions hand control back to the shell so
// path-shaped arguments (skill import's package, workspace read's file)
// still complete, cobra-style.
func completionCandidates(context []string, prefix string) ([]string, int) {
	if strings.HasPrefix(prefix, "-") {
		if flag, value, attached := strings.Cut(prefix, "="); attached {
			key, ok := flagValueKey(context, flag)
			if !ok {
				return nil, completionDirectiveDefault
			}
			matches := matchedNames(flagValueVocabulary[key], value)
			for i := range matches {
				matches[i] = flag + "=" + matches[i]
			}
			return matches, completionDirectiveNoFileComp
		}
		key, ok := flagCompletionKey(context)
		if !ok {
			return nil, completionDirectiveNoFileComp
		}
		return matchedNames(commandFlags[key], prefix), completionDirectiveNoFileComp
	}
	if len(context) >= 2 {
		last := context[len(context)-1]
		if strings.HasPrefix(last, "-") {
			if key, ok := flagValueKey(context[:len(context)-1], last); ok {
				return matchedNames(flagValueVocabulary[key], prefix), completionDirectiveNoFileComp
			}
			// The flag publishes no value vocabulary: hand the position back
			// to the shell so path-shaped values still complete.
			return nil, completionDirectiveDefault
		}
	}
	var pool []string
	switch {
	case len(context) == 0 || (len(context) == 1 && context[0] == "help"):
		pool = commonCommandNames()
	case len(context) == 1:
		if spec, ok := findCommandSpec(context[0]); ok {
			pool = commandSubcommands[spec.name]
		}
	case len(context) == 2:
		pool = commandSubcommands[context[0]+" "+context[1]]
	}
	matched := matchedNames(pool, prefix)
	if len(matched) > 0 {
		return matched, completionDirectiveNoFileComp
	}
	return nil, completionDirectiveDefault
}

func matchedNames(pool []string, prefix string) []string {
	var matched []string
	for _, name := range pool {
		if strings.HasPrefix(name, prefix) {
			matched = append(matched, name)
		}
	}
	return matched
}

// printCommandHelp renders the table entry for one command; unknown names
// fall through to the same suggestion error as the dispatch default.
func (a *App) printCommandHelp(name string) error {
	spec, ok := findCommandSpec(name)
	if !ok {
		return a.unknownCommandError(name)
	}
	fmt.Fprintf(a.out, "%s - %s\n", spec.name, spec.description)
	fmt.Fprintf(a.out, "usage: %s\n", spec.usage)
	fmt.Fprintln(a.out, "Run 'universal-code help' for common commands.")
	return nil
}

func (a *App) completionCommand(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: universal-code completion bash|zsh|fish")
	}
	switch args[0] {
	case "bash":
		fmt.Fprint(a.out, bashCompletionScript)
	case "zsh":
		fmt.Fprint(a.out, zshCompletionScript)
	case "fish":
		if _, err := io.WriteString(a.out, fishCompletionScript); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown shell %q; supported shells: bash, zsh, fish", args[0])
	}
	return nil
}

// bashCompletionScript emits a bash completer that delegates candidate
// generation to 'universal-code __complete' under the UNIVERSAL_CODE_COMPLETE_
// PROTOCOL=4 handshake so the binary emits the trailing directive line.
// The ${context_words[@]+...} guard keeps the unset-array expansion safe
// under 'set -u' on older bash.
const bashCompletionScript = `# bash completion for universal-code
#
# Delegates candidate generation to 'universal-code __complete'; the binary
# filters by the current word, so results are appended verbatim instead of
# being re-split through compgen -W, which would cut names at spaces.

_universal_code_completions() {
  local cur
  local -a context_words
  local i
  COMPREPLY=()
  cur="${COMP_WORDS[COMP_CWORD]}"
  # Bash normally splits --flag=value at '='. Readline replaces the value.
  if (( COMP_CWORD > 1 )) && [[ $cur == = && ${COMP_WORDS[COMP_CWORD-1]} == -* ]]; then
    cur=""
  fi
  for ((i = 1; i < COMP_CWORD; i++)); do
    if (( i > 1 && i == COMP_CWORD-1 )) && [[ ${COMP_WORDS[i]} == = && ${COMP_WORDS[i-1]} == -* ]]; then
      continue
    fi
    context_words+=("${COMP_WORDS[i]}")
  done
  # Bash 3.2 keeps --flag=value in COMP_WORDS even when Readline replaces only the value.
  if (( $# >= 2 )) && [[ $cur == -*=* && $2 == "${cur#*=}" ]]; then
    context_words+=("${cur%%=*}")
    cur=$2
  fi
  local raw candidates directive line
  raw="$(UNIVERSAL_CODE_COMPLETE_PROTOCOL=4 command universal-code __complete ${context_words[@]+"${context_words[@]}"} "$cur" 2>/dev/null)" || return 0
  candidates=""
  directive="4"
  while IFS= read -r line; do
    case "$line" in
      :*) directive="${line#:}";;
      "") ;;
      *) candidates+="$line"$'\n';;
    esac
  done <<<"$raw"
  candidates="${candidates%$'\n'}"
  if [ -n "$candidates" ]; then
    while IFS= read -r line; do
      COMPREPLY+=("$line")
    done <<<"$candidates"
  elif [ "$directive" = 0 ]; then
    # Bash 3.2 enables Readline's filename mode when compgen runs in this shell.
    compopt -o filenames 2>/dev/null || compgen -f /dev/null >/dev/null
    local file_word="$cur" flag_prefix=""
    if [[ $cur == -*=* ]]; then
      flag_prefix="${cur%%=*}="
      file_word="${cur#*=}"
    fi
    while IFS= read -r line; do
      COMPREPLY+=("$flag_prefix$line")
    done < <(compgen -f -- "$file_word" 2>/dev/null)
    # Readline cannot stat a directory when the completion still includes --flag=.
    if [[ $flag_prefix && ${COMPREPLY[0]-} && -z ${COMPREPLY[1]-} ]]; then
      line=${COMPREPLY[0]#"$flag_prefix"}
      if [[ -d $line ]]; then
        COMPREPLY[0]="$flag_prefix${line%/}/"
        # Bash 3.2 has no compopt. Two directory spellings leave their common slash open.
        compopt -o nospace 2>/dev/null || COMPREPLY+=("${COMPREPLY[0]}.")
      fi
    fi
  fi
}

complete -F _universal_code_completions universal-code
`

// fishCompletionScript emits a fish completer that delegates candidate
// generation to 'universal-code __complete' under the UNIVERSAL_CODE_COMPLETE_
// PROTOCOL=4 handshake and parses the trailing directive: candidates are
// offered as-is, and an empty result with the default directive falls back
// to fish's path completion.
const fishCompletionScript = `# fish completion for universal-code
# Delegates candidate generation to 'universal-code __complete'. Install under
# ~/.config/fish/completions/universal-code.fish.

function __universal_code_complete
    set -l tokens (commandline -opc) (commandline -ct)
    set -l candidates
    set -l directive 4
    for line in (env UNIVERSAL_CODE_COMPLETE_PROTOCOL=4 universal-code __complete $tokens[2..-1] 2>/dev/null)
        if string match -q -- ':*' "$line"
            set directive (string replace -r '^:' '' $line)
        else
            set -a candidates $line
        end
    end
    if test (count $candidates) -gt 0
        printf '%s\n' $candidates
    else if test "$directive" = 0
        set -l word (commandline -ct)
        if string match -q -- '-*=*' "$word"
            set -l parts (string split -m1 = -- "$word")
            for path in (__fish_complete_path "$parts[2]")
                printf '%s=%s\n' "$parts[1]" "$path"
            end
        else
            __fish_complete_path "$word"
        end
    end
end

complete -c universal-code -f -a '(__universal_code_complete)'
`

// zshCompletionScript emits a zsh completer that delegates candidate
// generation to 'universal-code __complete' under the UNIVERSAL_CODE_COMPLETE_
// PROTOCOL=4 handshake.
const zshCompletionScript = `#compdef universal-code
# Delegates candidate generation to 'universal-code __complete'.

_universal_code() {
  local -a candidates lines
  local directive=4 line
  lines=(${(f)"$(env UNIVERSAL_CODE_COMPLETE_PROTOCOL=4 universal-code __complete "${(@)words[2,CURRENT]}" 2>/dev/null)"})
  for line in $lines; do
    if [[ $line == :* ]]; then
      directive=${line#:}
    else
      candidates+=($line)
    fi
  done
  if ((${#candidates[@]})); then
    _describe -t universal-code-commands 'universal-code command' candidates
  elif [[ $directive == 0 ]]; then
    if [[ $PREFIX == -*=* ]]; then
      local flag_prefix="${PREFIX%%=*}="
      compset -p ${#flag_prefix}
    fi
    _files
  fi
}

_universal_code "$@"
`
