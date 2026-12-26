package desktop

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/browserruntime"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/chatgptauth"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/codeintel"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/commandruntimeadapter"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/credential"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/executionauth"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/hooks"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/httpapi"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/idgen"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/mcp"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/mcpoauth"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/modelregistry"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/plugins"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/repository"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runner"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/sandbox"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/scheduler"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/skills"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	terminalruntime "github.com/CWNU-Open-Source-Community/Universal-Code/internal/terminal"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/webevidence"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspace"
)

// ControlPlane owns the Desktop process' SQLite connection and in-process API.
// It does not listen on a socket and it adds no renderer authority beyond the
// tokens explicitly supplied in ControlPlaneConfig.
type ControlPlane struct {
	mcpClient                      *mcp.Manager
	stateStore                     *store.SQLiteStore
	workspaceManager               *workspace.Manager
	workspaceImportMu              sync.Mutex
	handler                        http.Handler
	stopThreadRequests             func()
	closeOnce                      sync.Once
	closeErr                       error
	projectPreparation             *application.ProjectPreparationService
	chatGPTAuth                    *application.ChatGPTAuthService
	skillInstaller                 *application.SkillPackageRegistryService
	dockerSandbox                  *application.DockerSandboxService
	sbxBackend                     *sandbox.SBXBackend
	userTerminal                   *desktopUserTerminalService
	debugAgentInput                application.DebugTerminalAgentInputController
	commandRuntime                 application.CommandRuntimeRuntime
	standardCodeDrydocks           *application.RunWorktreeService
	standardCodePreset             *application.StandardCodePresetService
	policyChecker                  policy.Checker
	uiEvidence                     *application.UIEvidenceService
	fullCDPSessions                *application.FullCDPProductionService
	agentBrowser                   *application.AgentBrowserService
	sharedBrowser                  *SharedBrowserService
	commandRuntimeManager          *runner.CommandRuntimeManager
	commandRuntimeSet              *application.CommandRuntimeSet
	commandRuntimeAdapterInstalled bool
	commandRuntimeAdapterReady     bool
	standardCodePresetEnabled      bool
	codeIntelManager               *codeintel.Manager
	terminalManager                *terminalruntime.Manager
	boundaryMonitor                *terminalruntime.HostBoundaryMonitor
	terminalWorkerMu               sync.Mutex
	terminalCancel                 context.CancelFunc
	terminalDone                   chan struct{}
	wakeWorker                     *application.RunWakeWorker
	scheduledJobWorker             *scheduler.Worker
	prFollowupWorker               *application.PRFollowupService
	workflowWorker                 *application.WorkflowService
	threadPeerMessages             *application.ThreadPeerMessageService
	threadPeerCancel               context.CancelFunc
	threadPeerDone                 chan struct{}
	workerMu                       sync.Mutex
	workerCancel                   context.CancelFunc
	workerDone                     chan struct{}
	scheduledWorkerCancel          context.CancelFunc
	scheduledWorkerDone            chan struct{}
	prFollowupCancel               context.CancelFunc
	prFollowupDone                 chan struct{}
	workflowCancel                 context.CancelFunc
	workflowDone                   chan struct{}
	webFetchReconcileCancel        context.CancelFunc
	webFetchReconcileDone          chan struct{}
	closed                         bool
}

type webFetchAuthorizationReconciler interface {
	ReconcileWebFetchAuthorizations(context.Context, string, int) (int, error)
}

func runWebFetchAuthorizationReconciler(ctx context.Context,
	reconciler webFetchAuthorizationReconciler, interval time.Duration,
) {
	if reconciler == nil {
		return
	}
	if interval <= 0 {
		interval = 2 * time.Second
	}
	for {
		_, _ = reconciler.ReconcileWebFetchAuthorizations(
			ctx, "", application.MaxApprovalQueueItems)
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func webFetchAuthorizationReconcilerEnabled(config ControlPlaneConfig) bool {
	return config.ControlToken != "" && config.RunExecutionEnabled &&
		config.ApprovalControlEnabled &&
		config.ExecutionPermissionCapabilities.OperatorApprovalEnabled
}

type ControlPlaneConfig struct {
	TerminalSettingsStore              application.DesktopTerminalSettingsStore
	DatabasePath                       string
	HomePath                           string
	ReadToken                          string
	ControlToken                       string
	RunControlEnabled                  bool
	ExecutionPermissionControlEnabled  bool
	ExecutionPermissionCapabilities    domain.ExecutionPermissionRuntimeCapabilities
	LocalSandboxReadiness              *sandbox.LocalReadiness
	LocalSandboxBackend                sandbox.LocalBackend
	StandardCodeDockerImageDigest      string
	StandardCodeDockerReadiness        *sandbox.DockerReadiness
	SBXBackend                         *sandbox.SBXBackend
	SBXReadiness                       *sandbox.SBXReadiness
	SandboxEnvironmentControlEnabled   bool
	SandboxEnvironmentSettings         *application.SandboxEnvironmentSettings
	WebSearchEndpoint                  string
	BrowserCDPPermissionControlEnabled bool
	BrowserCDPPermissionCapabilities   domain.BrowserCDPPermissionRuntimeCapabilities
	RunCreationEnabled                 bool
	SessionMessageEnabled              bool
	SessionSteeringControlEnabled      bool
	RunLifecycleEnabled                bool
	RunExecutionEnabled                bool
	PlanDeliveryControlEnabled         bool
	ApprovalControlEnabled             bool
	ModelControlEnabled                bool
	ProviderCredentialEnabled          bool
	FileEditReviewEnabled              bool
	FileEditProposalEnabled            bool
	RunWakeControlEnabled              bool
	FileEditApplyEnabled               bool
	RunWakeExecutionEnabled            bool
	RunWakeWorkerEnabled               bool
	ScheduledJobControlEnabled         bool
	ScheduledJobWorkerEnabled          bool
	ScheduledJobConfirmedOnly          bool
	SkillInstallationEnabled           bool
	EvidenceAttachmentEnabled          bool
	VerificationEvidenceEnabled        bool
	EmbeddedAnalyzerExecutionEnabled   bool
	BatchDeliveryControlEnabled        bool
	BatchDeliveryHostValidationEnabled bool
	UIEvidenceControlEnabled           bool
	VerificationSettingsReader         application.DesktopVerificationSettingsReader
	VerificationSettingsControlEnabled bool
	BrowserRuntimeCapabilities         browserruntime.ProductionRuntimeCapabilities
	FullCDPSessionControlEnabled       bool
	FullCDPRuntimeCapabilities         browserruntime.FullCDPRuntimeCapabilities
	UserTerminalEnabled                bool
	DockerExecutionEnabled             bool
	CodeIntelConfigPath                string
	GitAdvancedControlEnabled          bool
	GitHubReviewControlEnabled         bool
	GitManagedWorktreeRoot             string
	AppVersion                         string
	ComputerUseExecutable              string
	UIHandler                          http.Handler
	CredentialStore                    credential.Store
	OnWakeWorkerError                  func(error)
	OnScheduledJobWorkerError          func(error)
	SharedBrowser                      *SharedBrowserOptions
}

func OpenControlPlane(config ControlPlaneConfig) (*ControlPlane, error) {
	if strings.TrimSpace(config.DatabasePath) == "" {
		return nil, apperror.New(apperror.CodeInvalidArgument,
			"desktop database path is required")
	}
	if config.LocalSandboxReadiness != nil {
		if err := config.LocalSandboxReadiness.Validate(); err != nil ||
			(config.LocalSandboxReadiness.Ready && !config.ExecutionPermissionCapabilities.WorkspaceSandboxEnabled) {
			return nil, apperror.New(apperror.CodeInvalidArgument,
				"desktop Local Sandbox readiness does not match its startup gate")
		}
	}
	if config.StandardCodeDockerReadiness != nil {
		proof := config.StandardCodeDockerReadiness
		if proof.Validate() != nil || proof.FeatureEnabled != config.DockerExecutionEnabled ||
			proof.ImageDigest != strings.TrimSpace(config.StandardCodeDockerImageDigest) ||
			(proof.Ready && (!proof.ReadyAt(time.Now().UTC()) || !config.ExecutionPermissionCapabilities.WorkspaceSandboxEnabled)) {
			return nil, apperror.New(apperror.CodeInvalidArgument, "desktop Docker readiness does not match its startup configuration")
		}
	}
	localReady := config.LocalSandboxReadiness != nil && config.LocalSandboxReadiness.Ready
	dockerReady := config.StandardCodeDockerReadiness != nil && config.StandardCodeDockerReadiness.Ready
	sbxReady := config.SBXReadiness != nil && config.SBXReadiness.Ready
	if config.SBXReadiness != nil && (config.SBXReadiness.Validate() != nil || config.SBXBackend == nil ||
		config.SBXReadiness.Generation != config.SBXBackend.Generation() ||
		(sbxReady && (!config.SBXReadiness.ReadyAt(time.Now().UTC()) || !config.ExecutionPermissionCapabilities.WorkspaceSandboxEnabled))) {
		return nil, apperror.New(apperror.CodeInvalidArgument, "desktop Docker Sandboxes readiness does not match its backend")
	}
	if config.SandboxEnvironmentSettings != nil {
		if err := config.SandboxEnvironmentSettings.Validate(); err != nil {
			return nil, err
		}
		if config.SandboxEnvironmentSettings.DockerEnabled != config.DockerExecutionEnabled ||
			config.SandboxEnvironmentSettings.DockerImageDigest != config.StandardCodeDockerImageDigest ||
			(config.SBXReadiness != nil && config.SBXReadiness.FeatureEnabled != config.SandboxEnvironmentSettings.SBXEnabled) ||
			(config.SBXBackend != nil && config.SBXBackend.TemplateReference() != config.SandboxEnvironmentSettings.SBXTemplate) {
			return nil, apperror.New(apperror.CodeInvalidArgument, "desktop sandbox settings differ from active startup configuration")
		}
	}
	if config.ExecutionPermissionCapabilities.WorkspaceSandboxEnabled && !localReady && !dockerReady && !sbxReady {
		return nil, apperror.New(apperror.CodeInvalidArgument,
			"desktop Workspace Sandbox startup gate requires validated backend readiness")
	}
	if config.LocalSandboxBackend != nil &&
		(config.LocalSandboxReadiness == nil ||
			config.LocalSandboxBackend.Generation() !=
				config.LocalSandboxReadiness.RuntimeGeneration) {
		return nil, apperror.New(apperror.CodeInvalidArgument,
			"desktop Local Sandbox backend does not match its readiness proof")
	}
	if config.DockerExecutionEnabled &&
		(!config.ExecutionPermissionControlEnabled ||
			!config.ExecutionPermissionCapabilities.OperatorApprovalEnabled) {
		return nil, apperror.New(apperror.CodeInvalidArgument,
			"desktop Docker execution requires operator approval permission control")
	}
	if config.SBXReadiness != nil && config.SBXReadiness.FeatureEnabled &&
		(!config.ExecutionPermissionControlEnabled || !config.ExecutionPermissionCapabilities.OperatorApprovalEnabled) {
		return nil, apperror.New(apperror.CodeInvalidArgument,
			"desktop Docker Sandboxes execution requires operator approval permission control")
	}
	if config.SandboxEnvironmentControlEnabled && config.SandboxEnvironmentSettings == nil {
		return nil, apperror.New(apperror.CodeInvalidArgument, "desktop sandbox settings control requires active settings")
	}
	if config.GitAdvancedControlEnabled &&
		(!config.ExecutionPermissionControlEnabled ||
			!config.ExecutionPermissionCapabilities.OperatorApprovalEnabled ||
			config.ControlToken == "") {
		return nil, apperror.New(apperror.CodeInvalidArgument,
			"desktop Git advanced control requires operator approval permission control")
	}
	if config.GitHubReviewControlEnabled &&
		(!config.ExecutionPermissionControlEnabled ||
			!config.ExecutionPermissionCapabilities.OperatorApprovalEnabled ||
			config.ControlToken == "") {
		return nil, apperror.New(apperror.CodeInvalidArgument,
			"desktop GitHub review control requires operator approval permission control")
	}
	if config.GitManagedWorktreeRoot != "" &&
		!config.GitAdvancedControlEnabled && !config.GitHubReviewControlEnabled {
		return nil, apperror.New(apperror.CodeInvalidArgument,
			"desktop managed Git worktree root requires Git advanced or GitHub review control")
	}
	if config.BatchDeliveryHostValidationEnabled &&
		(!config.ExecutionPermissionControlEnabled ||
			!config.ExecutionPermissionCapabilities.OperatorApprovalEnabled ||
			!config.ExecutionPermissionCapabilities.DangerFullAccessEnabled ||
			!config.BatchDeliveryControlEnabled || config.ControlToken == "") {
		return nil, apperror.New(apperror.CodeInvalidArgument,
			"desktop batch validation requires control, permission control, and danger-full-access")
	}
	if config.UIEvidenceControlEnabled {
		capabilities := config.BrowserRuntimeCapabilities
		if !config.RunExecutionEnabled ||
			!config.ExecutionPermissionCapabilities.DangerFullAccessEnabled ||
			!config.BrowserCDPPermissionControlEnabled ||
			!config.BrowserCDPPermissionCapabilities.ControlEnabled ||
			capabilities.Validate() != nil || !capabilities.SafeWebStartEnabled ||
			!capabilities.DisposableProfileEnabled ||
			!capabilities.NetworkContainmentEnabled || !capabilities.RestrictedCDPEnabled {
			return nil, apperror.New(apperror.CodeInvalidArgument,
				"desktop UI evidence requires full-access command runtime and restricted Safe Web")
		}
	}
	if config.FullCDPSessionControlEnabled {
		capabilities := config.FullCDPRuntimeCapabilities
		if config.ControlToken == "" ||
			!config.ExecutionPermissionControlEnabled ||
			!config.BrowserCDPPermissionControlEnabled ||
			!config.BrowserCDPPermissionCapabilities.ControlEnabled ||
			!config.BrowserCDPPermissionCapabilities.FullDebugEnabled ||
			!config.ExecutionPermissionCapabilities.DangerFullAccessEnabled ||
			config.ExecutionPermissionCapabilities.RuntimeAuthority == nil ||
			capabilities.Validate() != nil || !capabilities.StartEnabled ||
			!capabilities.DisposableProfileEnabled || !capabilities.TransportEnabled {
			return nil, apperror.New(apperror.CodeInvalidArgument,
				"desktop Full CDP sessions require explicit control, execution authority, and all dedicated runtime gates")
		}
	}
	webClient := webevidence.NewSafeHTTPClient()
	providerSearchClient := webevidence.NewProviderSearchHTTPClient()
	var webSearchProvider webevidence.SearchProvider
	if endpoint := strings.TrimSpace(config.WebSearchEndpoint); endpoint != "" {
		configured, providerErr := webevidence.NewSearXNGProvider(webClient, endpoint)
		if providerErr != nil {
			return nil, apperror.Wrap(apperror.CodeInvalidArgument,
				"desktop Web search endpoint is invalid", providerErr)
		}
		webSearchProvider = configured
	}
	// Consume caller-provided startup evidence before opening SQLite or
	// constructing services. Schema migration and cold dependency startup must
	// not make a proof that was current at this boundary expire mid-construction.
	capabilityReadinessRuntime := application.CapabilityReadinessRuntime{
		RunControlEnabled:   config.ControlToken != "" && config.RunControlEnabled,
		RunExecutionEnabled: config.ControlToken != "" && config.RunExecutionEnabled,
		ExecutionPermissionControlEnabled: config.ControlToken != "" &&
			config.ExecutionPermissionControlEnabled,
		BrowserCDPPermissionControlEnabled: config.ControlToken != "" &&
			config.BrowserCDPPermissionControlEnabled,
		ExecutionPermissionCapabilities:    config.ExecutionPermissionCapabilities,
		BrowserCDPPermissionCapabilities:   config.BrowserCDPPermissionCapabilities,
		LocalSandboxInstalled:              localReady,
		DockerStartupGateEnabled:           config.DockerExecutionEnabled,
		DockerAvailable:                    config.StandardCodeDockerReadiness != nil && config.StandardCodeDockerReadiness.DaemonReachable,
		SBXStartupGateEnabled:              config.SBXReadiness != nil && config.SBXReadiness.FeatureEnabled,
		SBXAvailable:                       config.SBXReadiness != nil && config.SBXReadiness.CLIInstalled,
		SBXBackendReady:                    sbxReady,
		UIEvidenceInstalled:                config.UIEvidenceControlEnabled,
		BatchValidationInstalled:           config.BatchDeliveryHostValidationEnabled,
		VerificationSettingsReader:         config.VerificationSettingsReader,
		VerificationSettingsControlEnabled: config.VerificationSettingsControlEnabled,
	}
	if config.LocalSandboxReadiness != nil {
		projected, projectionErr := capabilityReadinessRuntime.
			WithLocalSandboxReadiness(*config.LocalSandboxReadiness)
		if projectionErr != nil || projected.ExecutionPermissionCapabilities !=
			config.ExecutionPermissionCapabilities {
			return nil, apperror.New(apperror.CodeInvalidArgument,
				"desktop Local Sandbox readiness projection is invalid")
		}
		capabilityReadinessRuntime = projected
	}
	stateStore, err := store.Open(config.DatabasePath)
	if err != nil {
		return nil, err
	}
	if runtime.GOOS == "windows" && config.RunExecutionEnabled {
		if err := stateStore.EnableDesktopBrowserDefaults(context.Background()); err != nil {
			_ = stateStore.Close()
			return nil, apperror.Wrap(apperror.CodeUnavailable, "desktop browser defaults startup reconciliation failed", err)
		}
	}
	if !config.RunExecutionEnabled {
		// No browser service will be created to invalidate the previous process'
		// paused page requests. They cannot be resumed by this Desktop instance.
		recoveryContext, cancelRecovery := context.WithTimeout(context.Background(), 5*time.Second)
		err = stateStore.InvalidateOldBrowserNetworkRequests(recoveryContext, "")
		cancelRecovery()
		if err != nil {
			_ = stateStore.Close()
			return nil, apperror.Wrap(apperror.CodeUnavailable, "desktop browser request startup reconciliation failed", err)
		}
	}
	home := strings.TrimSpace(config.HomePath)
	if home == "" {
		home = filepath.Dir(config.DatabasePath)
	}
	workspaceManager := workspace.NewManager(home, stateStore)
	registeredWorkspaces, err := stateStore.ListWorkspaces(context.Background())
	if err != nil {
		_ = stateStore.Close()
		return nil, err
	}
	var codeIntelManager *codeintel.Manager
	codeIntelTransferred := false
	defer func() {
		if codeIntelManager != nil && !codeIntelTransferred {
			shutdownCtx, cancel := context.WithTimeout(context.Background(),
				codeintel.MaximumShutdownGracePeriod)
			_ = codeIntelManager.Close(shutdownCtx)
			cancel()
		}
	}()
	if strings.TrimSpace(config.CodeIntelConfigPath) != "" {
		codeIntelManager, _, err = codeintel.NewManagerFromConfig(
			filepath.Clean(config.CodeIntelConfigPath))
		if err != nil {
			_ = stateStore.Close()
			return nil, apperror.Wrap(apperror.CodeFailedPrecondition,
				"load Desktop code-intel configuration", err)
		}
	}
	var codeIntelControl httpapi.CodeIntelController
	if strings.TrimSpace(config.CodeIntelConfigPath) == "" {
		service, err := application.OpenCodeIntelControlService(stateStore, codeIntelManager,
			filepath.Join(home, "code-intel.json"))
		if err != nil {
			_ = stateStore.Close()
			return nil, apperror.Wrap(apperror.CodeFailedPrecondition,
				"load Desktop managed code-intel configuration", err)
		}
		codeIntelManager = service.Manager()
		codeIntelControl = service
	}
	if len(registeredWorkspaces) == 0 {
		if _, err := workspaceManager.Ensure(
			context.Background(), "default"); err != nil {
			_ = stateStore.Close()
			return nil, err
		}
	}
	credentialStore := config.CredentialStore
	if credentialStore == nil {
		credentialStore = credential.NewSystemStore()
	}
	models := modelregistry.NewFromEnvironment()
	if credentialStore.Available() {
		models, err = modelregistry.NewFromEnvironmentWithCredentials(credentialStore)
		if err != nil {
			_ = stateStore.Close()
			return nil, err
		}
	}
	chatGPTStore := chatgptauth.Store{Dir: filepath.Join(home, "credentials", "chatgpt"), KeyStore: credentialStore}
	chatGPTClient := chatgptauth.NewClient()
	models.WithChatGPT(chatGPTClient, chatGPTStore)
	if err := models.LoadRouteSettings(context.Background(), stateStore); err != nil {
		_ = stateStore.Close()
		return nil, err
	}
	var commandRuntimeDrydocks *application.RunWorktreeService
	mcpCredentials := mcpoauth.Store{Dir: filepath.Join(home, "credentials", "mcp"), KeyStore: credentialStore}
	mcpClient, err := mcp.NewClientManager(stateStore, mcpCredentials, mcp.ManagerOptions{InputBroker: mcp.NewInputBroker(), ComputerUseExecutable: config.ComputerUseExecutable,
		WorkspaceRoot: application.NewMCPWorkspaceRootProvider(stateStore, func(context.Context, string) (*application.RunWorktreeService, error) {
			return commandRuntimeDrydocks, nil
		})})
	if err != nil {
		_ = stateStore.Close()
		return nil, err
	}
	if _, err := mcpClient.ReconcileStartup(context.Background()); err != nil {
		_ = stateStore.Close()
		return nil, apperror.Wrap(apperror.CodeUnavailable,
			"desktop MCP Client startup reconciliation failed", err)
	}
	pluginService, err := plugins.NewService(stateStore)
	if err != nil {
		_ = stateStore.Close()
		return nil, err
	}
	hookEngine := hooks.NewEngine(stateStore).
		WithLoader(hookRegistrations(pluginService, operatorScriptHooksDir(home))).
		WithScriptExecutor(newScriptHookExecutor(operatorScriptHooksDir(home)))
	extensionControl, err := application.NewExtensionControlService(stateStore,
		mcpClient, pluginService)
	if err != nil {
		_ = stateStore.Close()
		return nil, err
	}
	extensionControl.WithCredentials(mcpCredentials)
	checker := policy.NewDefaultChecker()
	webEvidence := webevidence.NewService(stateStore, webSearchProvider,
		webevidence.NewFetcher(webClient)).
		WithSourceConnectors(webevidence.NewDefaultSourceConnectors(webClient)...)
	providerSearchResolver, err := application.NewProviderSearchResolver(models,
		stateStore, credentialStore, webSearchProvider, providerSearchClient)
	if err != nil {
		_ = stateStore.Close()
		return nil, apperror.Wrap(apperror.CodeFailedPrecondition,
			"desktop Provider search resolver is unavailable", err)
	}
	webEvidence.WithSearchProviderResolver(providerSearchResolver)
	workspaceCheckpoints, err := application.NewWorkspaceCheckpointService(stateStore,
		config.ExecutionPermissionCapabilities)
	if err != nil {
		_ = stateStore.Close()
		return nil, err
	}
	workspaceCheckpoints.WithLifecycleHooks(hookEngine)
	if config.RunExecutionEnabled &&
		config.ExecutionPermissionCapabilities.WorkspaceSandboxEnabled {
		drydockExecutor, executorErr := repository.NewRunWorktreeExecutor(
			filepath.Join(home, "drydocks"))
		if executorErr != nil {
			_ = stateStore.Close()
			return nil, executorErr
		}
		commandRuntimeDrydocks, err = application.NewRunWorktreeService(stateStore,
			drydockExecutor)
		if err != nil {
			_ = stateStore.Close()
			return nil, err
		}
		commandRuntimeDrydocks.WithCheckpointService(workspaceCheckpoints)
	}
	if commandRuntimeDrydocks != nil {
		_, err = commandRuntimeDrydocks.ReconcileWorkspaceCheckpoints(context.Background())
	} else {
		_, err = workspaceCheckpoints.Reconcile(context.Background())
	}
	if err != nil {
		_ = stateStore.Close()
		return nil, apperror.Wrap(apperror.CodeUnavailable,
			"desktop Workspace checkpoint startup reconciliation failed", err)
	}
	var gitAdvanced *application.GitAdvancedService
	var githubReview *application.GitHubReviewService
	if config.GitAdvancedControlEnabled || config.GitHubReviewControlEnabled {
		managedRoot := config.GitManagedWorktreeRoot
		if managedRoot == "" {
			managedRoot = filepath.Join(home, "worktrees")
		}
		gitExecutor, gitErr := repository.NewAdvancedExecutor(managedRoot, true)
		if gitErr != nil {
			_ = stateStore.Close()
			return nil, gitErr
		}
		if config.GitAdvancedControlEnabled {
			gitAdvanced, gitErr = application.NewGitAdvancedService(stateStore, gitExecutor,
				config.ExecutionPermissionCapabilities, workspaceCheckpoints)
			if gitErr != nil {
				_ = stateStore.Close()
				return nil, gitErr
			}
			if _, gitErr = gitAdvanced.ReconcileStartup(context.Background(), 500); gitErr != nil {
				_ = stateStore.Close()
				return nil, apperror.Wrap(apperror.CodeUnavailable,
					"desktop Git advanced startup reconciliation failed", gitErr)
			}
		}
		if config.GitHubReviewControlEnabled {
			githubReview, gitErr = application.NewGitHubReviewService(stateStore,
				credentialStore, gitExecutor, config.ExecutionPermissionCapabilities)
			if gitErr != nil {
				_ = stateStore.Close()
				return nil, gitErr
			}
			if _, gitErr = githubReview.ReconcileStartup(context.Background(), 500); gitErr != nil {
				_ = stateStore.Close()
				return nil, apperror.Wrap(apperror.CodeUnavailable,
					"desktop GitHub review startup reconciliation failed", gitErr)
			}
		}
	}
	batchDelivery := application.NewBatchDeliveryService(stateStore).
		WithHostValidationExecution(config.BatchDeliveryHostValidationEnabled,
			config.ExecutionPermissionCapabilities)
	var standardCodeDelivery *application.StandardCodeDeliveryService
	var standardCodeDeliveryController httpapi.StandardCodeDeliveryController
	if commandRuntimeDrydocks != nil {
		standardCodeDelivery, err = application.NewStandardCodeDeliveryService(
			stateStore, commandRuntimeDrydocks)
		if err != nil {
			_ = stateStore.Close()
			return nil, err
		}
		if githubReview != nil {
			githubReview.WithStandardCodeDelivery(standardCodeDelivery)
		}
	}
	dockerSandbox, standardCodeRuntime, standardCodeDockerReadiness, err :=
		newDesktopDockerSandboxService(
			context.Background(),
			stateStore, home, config.DockerExecutionEnabled,
			config.ExecutionPermissionCapabilities, commandRuntimeDrydocks,
			strings.TrimSpace(config.StandardCodeDockerImageDigest))
	if err != nil {
		_ = stateStore.Close()
		return nil, apperror.Wrap(apperror.CodeFailedPrecondition,
			"desktop Docker Sandbox startup recovery failed", err)
	}
	lifecycleControl := application.NewRunLifecycleControlService(stateStore).
		WithLifecycleHooks(hookEngine)
	webFetchAuthorizationSchedulerEnabled :=
		webFetchAuthorizationReconcilerEnabled(config)
	projectHooks := application.NewProjectHooksService(stateStore).WithRunWorktree(commandRuntimeDrydocks)
	runtimeDependencies := application.RunRuntimeDependencies{
		ActiveCalls: application.NewActiveCallRegistry(), Drydocks: commandRuntimeDrydocks,
		MCPClient: mcpClient, WebEvidence: webEvidence, LifecycleHooks: hookEngine,
		ProjectHooks:                   projectHooks,
		WebFetchAuthorizationScheduler: webFetchAuthorizationSchedulerEnabled,
		ExecutionCapabilities:          config.ExecutionPermissionCapabilities,
		StandardCodeDelivery:           standardCodeDelivery, CodeIntel: codeIntelManager,
	}
	if standardCodeDelivery != nil {
		standardCodeDeliveryController = standardCodeDelivery
	}
	var commandSet *application.CommandRuntimeSet
	commandRuntimeSetTransferred := false
	defer func() {
		if !commandRuntimeSetTransferred {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = commandSet.Shutdown(shutdownCtx)
			cancel()
			_ = stateStore.Close()
		}
	}()
	if config.SBXBackend != nil {
		recoveryContext, cancelRecovery := context.WithTimeout(context.Background(), 30*time.Second)
		recoveryErr := config.SBXBackend.RecoverStartup(recoveryContext)
		if recoveryErr == nil {
			_, recoveryErr = runner.ReconcileSandboxCommandRuntimeStartup(recoveryContext, stateStore,
				commandruntimeadapter.SandboxedWorkspace(sandbox.SBXBackendName, sandbox.SBXPolicyVersion, config.SBXBackend.Generation()))
		}
		cancelRecovery()
		if recoveryErr != nil {
			return nil, apperror.Wrap(apperror.CodeUnavailable, "Docker Sandboxes owned execution recovery needs attention", recoveryErr)
		}
	}
	commandManager, err := runner.NewPlatformCommandRuntimeManager(stateStore,
		idgen.New("command-runtime-owner"))
	if err != nil {
		return nil, err
	}
	commandOptions := application.CommandRuntimeSetOptions{
		HostEnabled:  config.RunExecutionEnabled && config.ExecutionPermissionCapabilities.DangerFullAccessEnabled,
		Capabilities: config.ExecutionPermissionCapabilities, Drydocks: commandRuntimeDrydocks,
		StartupShutdownTimeout: 2 * time.Second,
	}
	if config.RunExecutionEnabled && localReady && config.LocalSandboxBackend != nil &&
		config.LocalSandboxReadiness != nil && commandRuntimeDrydocks != nil {
		commandOptions.LocalBackend = config.LocalSandboxBackend
		commandOptions.LocalReadiness = config.LocalSandboxReadiness
	}
	if config.RunExecutionEnabled && standardCodeRuntime != nil &&
		commandRuntimeDrydocks != nil {
		commandOptions.StandardCodeDockerRuntime = standardCodeRuntime
	}
	if config.RunExecutionEnabled && sbxReady && commandRuntimeDrydocks != nil {
		commandOptions.SBXBackend = config.SBXBackend
	}
	commandSet, err = application.OpenCommandRuntimeSet(context.Background(), stateStore,
		commandManager, commandOptions)
	if err != nil {
		return nil, err
	}
	commandRuntime := commandSet.Runtime
	batchDelivery.WithValidationCommandRuntime(commandRuntime)
	gitAdvanced.WithBisectCommandRuntime(commandRuntime)
	// Backend recovery needs its recorded mounts until owned processes are gone.
	if _, err := batchDelivery.ReconcileStartup(context.Background(), 256); err != nil {
		return nil, apperror.Wrap(apperror.CodeUnavailable,
			"desktop batch delivery startup reconciliation failed", err)
	}
	if commandRuntime != nil {
		runtimeDependencies.CommandRuntime = commandRuntime
	}
	uiEvidence, err := application.NewUIEvidenceReadService(stateStore)
	if err != nil {
		return nil, err
	}
	if _, err := uiEvidence.Reconcile(context.Background()); err != nil {
		return nil, apperror.Wrap(apperror.CodeUnavailable,
			"desktop UI evidence startup reconciliation failed", err)
	}
	var browserController *browserruntime.BrowserProcessController
	if config.UIEvidenceControlEnabled || config.FullCDPSessionControlEnabled {
		var controllerErr error
		browserController, controllerErr = browserruntime.NewPlatformBrowserProcessController()
		if controllerErr != nil {
			return nil, controllerErr
		}
	}
	if config.UIEvidenceControlEnabled {
		browserService := application.NewBrowserRuntimeService(stateStore,
			browserController, config.BrowserRuntimeCapabilities,
			config.BrowserCDPPermissionCapabilities)
		browserProvider, providerErr :=
			application.NewSafeWebUIEvidenceBrowserProvider(browserService)
		if providerErr != nil {
			return nil, providerErr
		}
		uiEvidence, err = application.NewUIEvidenceService(stateStore, commandRuntime,
			browserProvider, filepath.Join(home, "runtime", "ui-evidence-profiles"), config.ExecutionPermissionCapabilities)
		if err != nil {
			return nil, err
		}
	}
	var fullCDPSessions *application.FullCDPProductionService
	fullCDPSessionControlEnabled := false
	if config.FullCDPSessionControlEnabled && browserController != nil &&
		browserController.FullCDPAvailable() {
		fullCDPSessions, err = application.NewHomeFullCDPProductionService(stateStore,
			browserController, config.FullCDPRuntimeCapabilities,
			config.BrowserCDPPermissionCapabilities,
			config.ExecutionPermissionCapabilities, home)
		if err != nil {
			return nil, err
		}
		fullCDPSessionControlEnabled = true
	}
	if fullCDPSessions != nil {
		// The Supervisor may act only through an operator-opened, ready session.
		// WithBrowserActions advertises no Open/Close tool and revalidates the
		// execution permission, browser permission, and runtime fence per action.
		runtimeDependencies.BrowserActions = fullCDPSessions
	}
	// The ordinary Agent browser starts only when an authorized model navigates.
	// It uses a separate profile and service from the operator's Full CDP session.
	var agentBrowser *application.AgentBrowserService
	var agentBrowserController httpapi.AgentBrowserController
	var sharedBrowser *SharedBrowserService
	if config.SharedBrowser != nil {
		sharedBrowser, err = newSharedBrowserService(stateStore, *config.SharedBrowser)
		if err != nil {
			return nil, err
		}
	}
	if config.RunExecutionEnabled {
		agentBrowserOptions := application.AgentBrowserOptions{
			HomePath: home, Capabilities: config.ExecutionPermissionCapabilities,
			Headless:        !application.BrowserHeadedFromEnvironment(),
			SessionLifetime: application.BrowserSessionLifetimeFromEnvironment(), ServiceReadiness: commandRuntime}
		previewHost := workspacePreviewHost{
			run:     stateStore.GetRun,
			resolve: application.NewAgentCodeWorkspaceResolver(stateStore, commandRuntimeDrydocks),
			check: func(ctx context.Context, a toolgateway.AgentBrowserCallAuthority) error {
				return agentBrowser.CheckWorkspacePreview(ctx, a)
			},
		}
		agentBrowserOptions.ResolveWorkspacePreview = previewHost.open
		if sharedBrowser != nil {
			agentBrowserOptions.SharedPage = sharedBrowser.attachPage
		}
		agentBrowser = application.NewAgentBrowserService(stateStore, agentBrowserOptions)
		if sharedBrowser != nil {
			sharedBrowser.agent = agentBrowser
		}
		runtimeDependencies.AgentBrowser = agentBrowser
		agentBrowserController = agentBrowser
	}
	dockerProposalExecutor, err := application.NewDockerSandboxProposalExecutor(
		dockerSandbox)
	if err != nil {
		return nil, err
	}
	runtimeDependencies.DockerSandbox = dockerProposalExecutor
	executionControl := application.NewRunExecutionHandoffWithRuntime(stateStore,
		models.Router(), checker, runtimeDependencies)
	specialistExecution := application.NewSpecialistExecutionService(stateStore, models.Router(), checker).
		WithRunWorktree(commandRuntimeDrydocks).WithCompletionSummary(executionControl).
		WithExecutionRuntime(executionControl)
	batchWorkbench := application.NewBatchDeliveryWorkbenchService(batchDelivery).
		WithWorker(application.NewBatchDeliveryModelWorker(batchDelivery, stateStore, models.Router(), checker).WithNativeTools().WithExecutionRuntime(executionControl))
	planDeliveryControl := application.NewPlanDeliveryControlService(stateStore)
	approvalGateway := toolgateway.New(stateStore, checker).
		WithDockerSandboxProposalExecutor(dockerProposalExecutor).
		WithAgentCodeWorkspaceResolver(application.NewAgentCodeWorkspaceResolver(stateStore, commandRuntimeDrydocks)).
		WithLifecycleHooks(hookEngine)
	mcpExecutor, err := application.NewMCPClientToolExecutor(mcpClient, stateStore,
		config.ExecutionPermissionCapabilities)
	if err != nil {
		return nil, err
	}
	approvalGateway.WithMCPExecutor(mcpExecutor)
	approvalControl := application.NewApprovalControlService(stateStore,
		approvalGateway, checker)
	modelControl := application.NewModelControlService(models, stateStore)
	threadModelRoutes := application.NewThreadModelRouteService(stateStore, models)
	providerSearchReadiness := application.NewProviderSearchReadinessService(
		stateStore, providerSearchResolver)
	providerDefinitionControl, err := application.NewProviderDefinitionService(stateStore, models)
	if err != nil {
		return nil, err
	}
	providerDefinitionControl.WithModelDiscoveryCredentials(credentialStore)
	providerCredentialControl := application.NewProviderCredentialService(credentialStore).
		WithRegistryReload(models, stateStore)
	chatGPTAuth := application.NewChatGPTAuthService(chatGPTClient, chatGPTStore,
		models, stateStore, openChatGPTBrowser)
	fileEditReview := application.NewFileEditReviewService(stateStore).WithRunWorktree(commandRuntimeDrydocks)
	fileEditProposal := application.NewFileEditProposalService(stateStore, checker).WithRunWorktree(commandRuntimeDrydocks)
	fileEditApply := application.NewFileEditApplyService(stateStore, checker,
		workspaceCheckpoints).WithRunWorktree(commandRuntimeDrydocks)
	runWakeControl := application.NewRunWakeControlService(stateStore)
	runWakeExecution := application.NewForegroundRunWakeConsumer(stateStore,
		executionControl)
	var wakeWorker *application.RunWakeWorker
	if config.RunWakeWorkerEnabled {
		wakeWorker, err = application.NewRunWakeWorker(
			application.NewRunWakeCoordinator(stateStore), runWakeExecution,
			application.RunWakeWorkerConfig{OnError: config.OnWakeWorkerError})
		if err != nil {
			return nil, err
		}
	}
	var workerHealth httpapi.RunWakeWorkerHealthSource
	if wakeWorker != nil {
		workerHealth = wakeWorker
	}
	scheduledJobs := application.NewScheduledJobService(stateStore)
	var scheduledJobWorker *scheduler.Worker
	if config.ScheduledJobWorkerEnabled {
		var dueRunner scheduler.DueRunner = scheduledJobs
		if config.ScheduledJobConfirmedOnly {
			dueRunner = scheduledConfirmedRunner{service: scheduledJobs}
		}
		scheduledJobWorker, err = scheduler.NewWorker(dueRunner, scheduler.WorkerConfig{
			OnError: config.OnScheduledJobWorkerError,
		})
		if err != nil {
			return nil, err
		}
	}
	var scheduledWorkerHealth httpapi.ScheduledJobWorkerHealthSource
	if scheduledJobWorker != nil {
		scheduledWorkerHealth = scheduledDesktopWorkerHealth{Worker: scheduledJobWorker,
			confirmedOnly: config.ScheduledJobConfirmedOnly}
	}
	var skillInstaller *application.SkillPackageRegistryService
	if config.SkillInstallationEnabled {
		objects, objectErr := skills.NewLocalPackageObjectStore(home)
		if objectErr != nil {
			return nil, objectErr
		}
		registry, registryErr := skills.BuiltinRegistry()
		if registryErr != nil {
			return nil, registryErr
		}
		skillInstaller = application.NewSkillPackageRegistryService(stateStore,
			objects, registry)
	}
	var terminalManager *terminalruntime.Manager
	var userTerminal *desktopUserTerminalService
	var debugAgentInput application.DebugTerminalAgentInputController
	var boundaryMonitor *terminalruntime.HostBoundaryMonitor
	if config.UserTerminalEnabled {
		terminalBroker := executionauth.NewTerminalInputBroker()
		terminalManager, err = terminalruntime.NewPlatformManager(terminalBroker)
		if err != nil {
			return nil, err
		}
		userTerminal, err = newDesktopUserTerminalService(stateStore,
			terminalManager, config.ExecutionPermissionCapabilities)
		if err != nil {
			_ = terminalManager.Shutdown()
			return nil, err
		}
		userTerminal.settings = config.TerminalSettingsStore
		agentInputBridge, bridgeErr := terminalruntime.NewAgentInputBridge(
			terminalManager, terminalBroker)
		if bridgeErr != nil {
			_ = terminalManager.Shutdown()
			return nil, bridgeErr
		}
		debugAgentInput, err = application.NewDebugTerminalAgentInputService(
			stateStore, agentInputBridge, checker,
			config.ExecutionPermissionCapabilities, true)
		if err != nil {
			_ = terminalManager.Shutdown()
			return nil, err
		}
		boundaryMonitor, err = terminalruntime.NewPlatformHostBoundaryMonitor(
			terminalManager)
		if err != nil {
			_ = terminalManager.Shutdown()
			return nil, err
		}
		if config.TerminalSettingsStore != nil {
			debugAgentInput = application.NewTerminalPreferencesController(debugAgentInput, config.TerminalSettingsStore, terminalManager)
		}
	}
	if debugAgentInput != nil &&
		config.ExecutionPermissionCapabilities.Allows(
			domain.RunExecutionPermissionFull) {
		executionControl.WithDebugTerminalAgentInput(debugAgentInput)
	}
	controlledCommandProposals := application.NewControlledCommandHistory(stateStore)
	projectPreparation, err := application.NewProjectPreparationService(stateStore, commandRuntime, commandRuntimeDrydocks, home)
	if err != nil {
		return nil, err
	}
	hostCommandProposals := application.NewHostCommandHistory(stateStore)
	embeddedAnalyzerExecution := application.NewEmbeddedAnalyzerExecutionService(stateStore)
	if standardCodeDockerReadiness != nil {
		capabilityReadinessRuntime.DockerReadiness = standardCodeDockerReadiness
		capabilityReadinessRuntime.DockerAvailable =
			standardCodeDockerReadiness.DaemonReachable
		capabilityReadinessRuntime.DockerBackendReady =
			standardCodeDockerReadiness.Ready
	}
	installedCommandRuntimeAdapters := []commandruntimeadapter.Identity{}
	if commandRuntime != nil {
		installedCommandRuntimeAdapters = commandRuntime.InstalledCommandRuntimeAdapters()
	}
	capabilityReadinessRuntime.CommandRuntimeAdapters = installedCommandRuntimeAdapters
	var standardCodePreset *application.StandardCodePresetService
	if config.ControlToken != "" && config.RunControlEnabled &&
		config.ExecutionPermissionControlEnabled &&
		commandRuntimeDrydocks != nil {
		capabilityReadinessRuntime.StandardCodePresetEnabled = true
		standardCodePreset, err = application.NewStandardCodePresetService(stateStore,
			commandRuntimeDrydocks, capabilityReadinessRuntime)
		if err != nil {
			if terminalManager != nil {
				_ = terminalManager.Shutdown()
			}
			return nil, err
		}
	}
	commandRuntimeAdapterReady := false
	for _, adapter := range installedCommandRuntimeAdapters {
		ready := true
		switch adapter.Backend {
		case application.CommandRuntimeLocalSandboxBackend:
			ready = capabilityReadinessRuntime.LocalBackendReady
		case application.CommandRuntimeDockerSandboxBackend:
			ready = capabilityReadinessRuntime.DockerBackendReady
		case application.CommandRuntimeSBXBackend:
			ready = capabilityReadinessRuntime.SBXBackendReady
		}
		commandRuntimeAdapterReady = commandRuntimeAdapterReady || ready
	}
	threadTurnControl := application.NewThreadTurnServiceWithExecutionCapabilities(
		stateStore, lifecycleControl, executionControl,
		config.ExecutionPermissionCapabilities).WithModelRouteRegistry(models).
		WithLifecycleHooks(hookEngine)
	if runtime.GOOS == "windows" && config.RunExecutionEnabled {
		threadTurnControl.WithDefaultCommandRuntime(commandRuntime)
	}
	var threadPeerMessages *application.ThreadPeerMessageService
	if config.RunExecutionEnabled && config.ModelControlEnabled && config.ControlToken != "" {
		threadPeerMessages = application.NewThreadPeerMessageService(stateStore, threadTurnControl)
		executionControl.WithThreadPeerMessages(threadPeerMessages)
	}
	var threadGit *application.ThreadGitService
	if config.GitAdvancedControlEnabled || config.GitHubReviewControlEnabled {
		localGit, gitErr := repository.NewMutationExecutor()
		if gitErr != nil {
			return nil, gitErr
		}
		remoteGit, gitErr := repository.NewRemoteExecutor(credentialStore)
		if gitErr != nil {
			return nil, gitErr
		}
		threadGit = application.NewThreadGitService(stateStore, localGit, remoteGit,
			workspaceCheckpoints, commandRuntimeDrydocks, config.ExecutionPermissionCapabilities).WithAdvanced(gitAdvanced)
	}
	var prFollowupWorker *application.PRFollowupService
	workflowControl := application.NewWorkflowService(stateStore, specialistExecution).WithBatchDelivery(batchWorkbench).WithProjectVerification(commandRuntime)
	if config.RunExecutionEnabled && config.ModelControlEnabled && config.ControlToken != "" {
		scheduledJobs.WithExecution(threadTurnControl, workflowControl)
	}
	var workflowWorker *application.WorkflowService
	if config.ModelControlEnabled && config.ControlToken != "" {
		workflowWorker = workflowControl
	}
	var prFollowupController httpapi.PRFollowupController
	if config.GitHubReviewControlEnabled && config.RunExecutionEnabled && config.ScheduledJobWorkerEnabled {
		prFollowupWorker, err = application.NewPRFollowupService(stateStore, githubReview, threadGit, threadTurnControl)
		if err != nil {
			return nil, err
		}
		prFollowupController = prFollowupWorker
	}
	sandboxEnvironmentController, err := newDesktopSandboxEnvironmentController(home, config, standardCodeRuntime != nil)
	if err != nil {
		return nil, err
	}
	api, err := httpapi.New(stateStore, httpapi.Config{
		AccessToken: config.ReadToken, ControlToken: config.ControlToken,
		RunControlEnabled:                     config.RunControlEnabled,
		ExecutionPermissionControlEnabled:     config.ExecutionPermissionControlEnabled,
		ExecutionPermissionCapabilities:       config.ExecutionPermissionCapabilities,
		BrowserCDPPermissionControlEnabled:    config.BrowserCDPPermissionControlEnabled,
		BrowserCDPPermissionCapabilities:      config.BrowserCDPPermissionCapabilities,
		CapabilityReadinessRuntime:            &capabilityReadinessRuntime,
		CommandRuntimeAdapters:                installedCommandRuntimeAdapters,
		CommandRuntimeAdvertiser:              commandRuntime,
		ProjectActionsController:              application.NewProjectActionsService(stateStore, commandRuntime, commandRuntimeDrydocks),
		ProjectHooksController:                projectHooks,
		ProjectPreparationController:          projectPreparation,
		RunCreationEnabled:                    config.RunCreationEnabled,
		StandardCodePresetEnabled:             standardCodePreset != nil,
		SessionMessageEnabled:                 config.SessionMessageEnabled,
		SessionSteeringControlEnabled:         config.SessionSteeringControlEnabled,
		RunLifecycleEnabled:                   config.RunLifecycleEnabled,
		RunExecutionEnabled:                   config.RunExecutionEnabled,
		PlanDeliveryControlEnabled:            config.PlanDeliveryControlEnabled,
		ApprovalControlEnabled:                config.ApprovalControlEnabled,
		WebFetchAuthorizationSchedulerEnabled: webFetchAuthorizationSchedulerEnabled,
		ModelControlEnabled:                   config.ModelControlEnabled,
		ProviderDefinitionEnabled:             config.ModelControlEnabled,
		ProviderCredentialEnabled:             config.ProviderCredentialEnabled,
		ChatGPTAuthEnabled:                    config.ProviderCredentialEnabled && config.ModelControlEnabled,
		FileEditReviewEnabled:                 config.FileEditReviewEnabled,
		FileEditProposalEnabled:               config.FileEditProposalEnabled,
		RunWakeControlEnabled:                 config.RunWakeControlEnabled,
		FileEditApplyEnabled:                  config.FileEditApplyEnabled,
		RunWakeExecutionEnabled:               config.RunWakeExecutionEnabled,
		RunWakeWorkerEnabled:                  config.RunWakeWorkerEnabled,
		ScheduledJobControlEnabled:            config.ScheduledJobControlEnabled,
		ScheduledJobWorkerEnabled:             config.ScheduledJobWorkerEnabled,
		SkillInstallationEnabled:              config.SkillInstallationEnabled,
		SkillCatalogControlEnabled:            config.SkillInstallationEnabled,
		EvidenceAttachmentEnabled:             config.EvidenceAttachmentEnabled,
		VerificationEvidenceEnabled:           config.VerificationEvidenceEnabled,
		EmbeddedAnalyzerExecutionEnabled:      config.EmbeddedAnalyzerExecutionEnabled,
		WorkspaceCheckpointControlEnabled:     config.ControlToken != "",
		GitAdvancedControlEnabled:             config.GitAdvancedControlEnabled,
		GitHubReviewControlEnabled:            config.GitHubReviewControlEnabled,
		BatchDeliveryControlEnabled:           config.BatchDeliveryControlEnabled,
		BatchDeliveryHostValidationEnabled:    config.BatchDeliveryHostValidationEnabled,
		ExtensionControlEnabled:               config.ControlToken != "",
		LifecycleHooks:                        hookEngine,
		UIEvidenceControlEnabled:              config.UIEvidenceControlEnabled,
		FullCDPSessionControlEnabled:          fullCDPSessionControlEnabled,
		RunLifecycleController:                lifecycleControl,
		ThreadTurnController:                  threadTurnControl,
		ThreadContextCompactionController:     application.NewThreadContextCompactionService(stateStore, models.Router()).WithExecutionState(threadTurnControl),
		StandardCodePresetController:          standardCodePreset,
		StandardCodeDeliveryController:        standardCodeDeliveryController,
		RunExecutionController:                executionControl,
		PublicModelStreamSource:               executionControl,
		PlanDeliveryController:                planDeliveryControl,
		ApprovalController:                    approvalControl,
		ControlledCommandProposalController:   controlledCommandProposals,
		HostCommandProposalController:         hostCommandProposals,
		ModelControlController:                modelControl,
		ThreadModelRouteController:            threadModelRoutes,
		ProviderSearchReadinessController:     providerSearchReadiness,
		ProviderDefinitionController:          providerDefinitionControl,
		PriceSnapshotController:               stateStore,
		FanoutExecutionController: application.NewReadOnlyFanoutExecutionService(
			stateStore, models.Router(), checker),
		ChildTaskControlController:    application.NewChildTaskControlService(stateStore),
		SpecialistExecutionController: specialistExecution,
		WorkflowController:            workflowControl,
		ProviderCredentialController:  providerCredentialControl,
		ChatGPTAuthController:         chatGPTAuth,
		FileEditReviewController:      fileEditReview,
		FileWorkspaceDrydocks:         commandRuntimeDrydocks,
		ThreadReviewReader: application.NewThreadReviewService(stateStore).WithRunWorktree(commandRuntimeDrydocks).
			WithCodeHandoff(application.NewCodeHandoffService(stateStore).WithStandardCodeDelivery(standardCodeDelivery)),
		FileEditProposalController:          fileEditProposal,
		RunWakeController:                   runWakeControl,
		FileEditApplyController:             fileEditApply,
		RunWakeExecutionController:          runWakeExecution,
		RunWakeWorkerHealthSource:           workerHealth,
		ScheduledJobController:              scheduledJobs,
		ScheduledJobWorkerHealthSource:      scheduledWorkerHealth,
		SkillInstallationController:         skillInstaller,
		SkillCatalogController:              application.NewSkillCatalogService(stateStore, skillInstaller),
		EmbeddedAnalyzerExecutionController: embeddedAnalyzerExecution,
		WorkspaceCheckpointController:       workspaceCheckpoints,
		GitAdvancedController:               gitAdvanced,
		ThreadGitController:                 threadGit,
		ThreadPullRequestController:         application.NewThreadPullRequestService(stateStore, githubReview, threadGit),
		PRFollowupController:                prFollowupController,
		GitHubReviewController:              githubReview,
		BatchDeliveryController:             batchWorkbench,
		ExtensionController:                 extensionControl,
		CodeIntelSource:                     codeIntelManager,
		CodeIntelController:                 codeIntelControl,
		UIEvidenceController:                uiEvidence,
		FullCDPSessionController:            fullCDPSessions,
		AgentBrowserController:              agentBrowserController,
		DockerSandboxController:             dockerSandbox,
		SandboxEnvironmentController:        sandboxEnvironmentController,
		SandboxEnvironmentControlEnabled:    config.SandboxEnvironmentControlEnabled,
		DockerEnvironmentController: httpapi.NewDockerEnvironmentController(application.NewDockerEnvironmentService(
			config.DockerExecutionEnabled, config.StandardCodeDockerImageDigest, standardCodeRuntime != nil)),
		ModelRegistry: models,
		AppVersion:    config.AppVersion, UIHandler: config.UIHandler,
	})
	if err != nil {
		if terminalManager != nil {
			_ = terminalManager.Shutdown()
		}
		return nil, err
	}
	// A review decision and its provider/tool continuation cannot share one
	// SQLite transaction. A process-owned worker reconciles that durable queue
	// for the whole desktop lifetime. It is deliberately not request-scoped: a
	// disconnected renderer must not cancel an approved exact continuation.
	var cancelWebFetchReconcile context.CancelFunc
	var webFetchReconcileDone chan struct{}
	if webFetchAuthorizationSchedulerEnabled {
		webFetchReconcileCtx, cancel := context.WithCancel(context.Background())
		cancelWebFetchReconcile = cancel
		webFetchReconcileDone = make(chan struct{})
		go func() {
			defer close(webFetchReconcileDone)
			runWebFetchAuthorizationReconciler(webFetchReconcileCtx, executionControl,
				2*time.Second)
		}()
	}
	threadHandler, stopThreadRequests := api.DesktopHandler()
	codeIntelTransferred = true
	commandRuntimeSetTransferred = true
	return &ControlPlane{mcpClient: mcpClient, stateStore: stateStore, workspaceManager: workspaceManager,
		projectPreparation: projectPreparation,
		chatGPTAuth:        chatGPTAuth,
		handler:            threadHandler,
		stopThreadRequests: stopThreadRequests,
		skillInstaller:     skillInstaller, dockerSandbox: dockerSandbox,
		userTerminal:                   userTerminal,
		debugAgentInput:                debugAgentInput,
		commandRuntime:                 commandRuntime,
		standardCodeDrydocks:           commandRuntimeDrydocks,
		standardCodePreset:             standardCodePreset,
		policyChecker:                  checker,
		uiEvidence:                     uiEvidence,
		fullCDPSessions:                fullCDPSessions,
		agentBrowser:                   agentBrowser,
		sharedBrowser:                  sharedBrowser,
		commandRuntimeManager:          commandManager,
		commandRuntimeSet:              commandSet,
		sbxBackend:                     config.SBXBackend,
		commandRuntimeAdapterInstalled: len(installedCommandRuntimeAdapters) > 0,
		commandRuntimeAdapterReady:     commandRuntimeAdapterReady,
		standardCodePresetEnabled:      standardCodePreset != nil,
		webFetchReconcileCancel:        cancelWebFetchReconcile,
		webFetchReconcileDone:          webFetchReconcileDone,
		codeIntelManager:               codeIntelManager,
		terminalManager:                terminalManager, boundaryMonitor: boundaryMonitor,
		wakeWorker: wakeWorker, scheduledJobWorker: scheduledJobWorker, prFollowupWorker: prFollowupWorker,
		workflowWorker: workflowWorker, threadPeerMessages: threadPeerMessages}, nil
}

// CommandRuntimeProcessStatus exposes non-authorizing process facts to the
// native Desktop bootstrap. Current-Run grant remains in the per-Run readiness
// projection and is never inferred by the renderer.
func (c *ControlPlane) CommandRuntimeProcessStatus() (installed, ready bool) {
	if c == nil {
		return false, false
	}
	return c.commandRuntimeAdapterInstalled, c.commandRuntimeAdapterReady
}

func (c *ControlPlane) StandardCodePresetEnabled() bool {
	return c != nil && c.standardCodePresetEnabled
}

// FullCDPSessionControlEnabled reports whether this process installed the
// production Full CDP session owner. It projects availability only and grants
// no Run permission or browser authority.
func (c *ControlPlane) FullCDPSessionControlEnabled() bool {
	return c != nil && c.fullCDPSessions != nil
}

// RegisterWorkspaceDirectory keeps the selected host path entirely within Go
// and returns only a bounded metadata projection to the native bridge.
func (c *ControlPlane) RegisterWorkspaceDirectory(ctx context.Context,
	selectedPath string) (WorkspaceImportSummary, error) {
	if c == nil || c.workspaceManager == nil {
		return WorkspaceImportSummary{}, apperror.New(apperror.CodeFailedPrecondition,
			"desktop workspace registrar is unavailable")
	}
	c.workspaceImportMu.Lock()
	defer c.workspaceImportMu.Unlock()
	record, err := c.workspaceManager.Import(ctx, selectedPath)
	if errors.Is(err, workspace.ErrInvalidImportDirectory) {
		return WorkspaceImportSummary{}, apperror.New(apperror.CodeInvalidArgument,
			"selected workspace directory is invalid")
	}
	if err != nil {
		return WorkspaceImportSummary{}, apperror.New(apperror.CodeUnavailable,
			"workspace directory registration failed")
	}
	return WorkspaceImportSummary{ID: record.ID, Name: workspace.ImportDisplayName(record.Name),
		CreatedAt: record.CreatedAt}, nil
}

func (c *ControlPlane) Handler() http.Handler {
	if c == nil {
		return nil
	}
	return c.handler
}

func (c *ControlPlane) SkillInstaller() SkillPackageInstaller {
	if c == nil {
		return nil
	}
	return c.skillInstaller
}

// SkillRegistry returns the same inert Registry service the installer uses.
// Listing and removal stay behind the existing Skill installation gate, so no
// second authority path is introduced for the historical packages.
func (c *ControlPlane) SkillRegistry() SkillPackageRegistry {
	if c == nil {
		return nil
	}
	return c.skillInstaller
}

func (c *ControlPlane) UserTerminalController() UserTerminalController {
	if c == nil {
		return nil
	}
	return c.userTerminal
}

// DebugTerminalAgentInputController exposes only grant/query/revoke to the
// trusted Desktop bridge. The bearer stays inside Go; HTTP, repository
// content, Skills, and models cannot mint or retrieve it.
func (c *ControlPlane) DebugTerminalAgentInputController() application.DebugTerminalAgentInputController {
	if c == nil {
		return nil
	}
	return c.debugAgentInput
}

// CodeIntelEnabled reports availability of the stable Go-owned language-server
// runtime. Configuration, review and query readiness are separate facts.
func (c *ControlPlane) CodeIntelEnabled() bool {
	return c != nil && c.codeIntelManager != nil
}

// ResolveWorkspace keeps the registered root inside the Go control plane. The
// renderer selects only an opaque Workspace ID and never receives RootPath.
func (c *ControlPlane) ResolveWorkspace(ctx context.Context,
	workspaceID string) (WorkspaceOpenTarget, error) {
	if c == nil || c.stateStore == nil {
		return WorkspaceOpenTarget{}, apperror.New(apperror.CodeFailedPrecondition,
			"desktop workspace resolver is unavailable")
	}
	if ctx == nil || !validWorkspaceIdentity(workspaceID) {
		return WorkspaceOpenTarget{}, apperror.New(apperror.CodeInvalidArgument,
			"desktop workspace identifier is invalid")
	}
	record, err := c.stateStore.GetWorkspaceByID(ctx, workspaceID)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkspaceOpenTarget{}, apperror.New(apperror.CodeNotFound,
			"desktop workspace was not found")
	}
	if err != nil {
		return WorkspaceOpenTarget{}, apperror.New(apperror.CodeUnavailable,
			"desktop workspace lookup failed")
	}
	return WorkspaceOpenTarget{
		ID: record.ID, Name: record.Name, RootPath: filepath.Clean(record.RootPath),
	}, nil
}

func (c *ControlPlane) StartWakeWorker(parent context.Context) error {
	if c == nil {
		return errors.New("desktop control plane is unavailable")
	}
	if parent == nil {
		return errors.New("desktop wake worker context is required")
	}
	c.workerMu.Lock()
	defer c.workerMu.Unlock()
	if c.closed {
		return errors.New("desktop control plane is closed")
	}
	if c.wakeWorker == nil && c.scheduledJobWorker == nil && c.prFollowupWorker == nil && c.workflowWorker == nil && c.threadPeerMessages == nil {
		return nil
	}
	if c.workerDone != nil || c.scheduledWorkerDone != nil || c.prFollowupDone != nil || c.workflowDone != nil || c.threadPeerDone != nil {
		return errors.New("desktop background worker is already started")
	}
	if c.wakeWorker != nil {
		ctx, cancel := context.WithCancel(parent)
		c.workerCancel = cancel
		c.workerDone = make(chan struct{})
		go func(done chan struct{}) {
			defer close(done)
			_ = c.wakeWorker.Run(ctx)
		}(c.workerDone)
	}
	if c.scheduledJobWorker != nil {
		ctx, cancel := context.WithCancel(parent)
		c.scheduledWorkerCancel = cancel
		c.scheduledWorkerDone = make(chan struct{})
		go func(done chan struct{}) {
			defer close(done)
			_ = c.scheduledJobWorker.Run(ctx)
		}(c.scheduledWorkerDone)
	}
	if c.prFollowupWorker != nil {
		ctx, cancel := context.WithCancel(parent)
		c.prFollowupCancel = cancel
		c.prFollowupDone = make(chan struct{})
		go func(done chan struct{}) {
			defer close(done)
			_ = c.prFollowupWorker.Run(ctx)
		}(c.prFollowupDone)
	}
	if c.workflowWorker != nil {
		ctx, cancel := context.WithCancel(parent)
		c.workflowCancel = cancel
		c.workflowDone = make(chan struct{})
		go func(done chan struct{}) {
			defer close(done)
			_ = c.workflowWorker.Run(ctx)
		}(c.workflowDone)
	}
	if c.threadPeerMessages != nil {
		ctx, cancel := context.WithCancel(parent)
		c.threadPeerCancel = cancel
		c.threadPeerDone = make(chan struct{})
		go func(done chan struct{}) { defer close(done); _ = c.threadPeerMessages.Run(ctx) }(c.threadPeerDone)
	}
	return nil
}

func (c *ControlPlane) StartTerminalBoundaryMonitor(parent context.Context) error {
	if c == nil {
		return errors.New("desktop control plane is unavailable")
	}
	if c.boundaryMonitor == nil && c.commandRuntimeManager == nil {
		return nil
	}
	if parent == nil || parent.Err() != nil {
		return errors.New("desktop terminal boundary context is required")
	}
	c.terminalWorkerMu.Lock()
	defer c.terminalWorkerMu.Unlock()
	c.workerMu.Lock()
	closed := c.closed
	c.workerMu.Unlock()
	if closed || c.terminalDone != nil {
		return errors.New("desktop terminal boundary monitor is already started")
	}
	if c.boundaryMonitor != nil {
		if err := c.boundaryMonitor.Start(parent); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithCancel(parent)
	c.terminalCancel = cancel
	c.terminalDone = make(chan struct{})
	go c.runTerminalBindingWorker(ctx, c.terminalDone)
	return nil
}

func (c *ControlPlane) runTerminalBindingWorker(ctx context.Context,
	done chan struct{},
) {
	defer close(done)
	const interval = 500 * time.Millisecond
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	if c.userTerminal != nil {
		c.userTerminal.reconcileBindings(ctx)
	}
	if c.debugAgentInput != nil {
		c.debugAgentInput.Reconcile(ctx)
	}
	if c.commandRuntimeManager != nil {
		if err := c.reconcileCommandRuntime(ctx); err != nil {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
			_ = c.commandRuntimeManager.Shutdown(shutdownCtx)
			cancel()
			return
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if c.userTerminal != nil {
				c.userTerminal.reconcileBindings(ctx)
			}
			if c.debugAgentInput != nil {
				c.debugAgentInput.Reconcile(ctx)
			}
			if c.commandRuntimeManager != nil {
				if err := c.reconcileCommandRuntime(ctx); err != nil {
					shutdownCtx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
					_ = c.commandRuntimeManager.Shutdown(shutdownCtx)
					cancel()
					return
				}
			}
		}
	}
}

func (c *ControlPlane) reconcileCommandRuntime(ctx context.Context) error {
	if c.commandRuntime != nil {
		_, err := c.commandRuntime.Reconcile(ctx)
		return err
	}
	if c.commandRuntimeManager != nil {
		_, err := c.commandRuntimeManager.ReconcileStartup(ctx)
		return err
	}
	return nil
}

func (c *ControlPlane) Close() error {
	if c == nil {
		return nil
	}
	c.closeOnce.Do(func() {
		if c.stopThreadRequests != nil {
			c.stopThreadRequests()
		}
		c.workerMu.Lock()
		c.closed = true
		cancel, done := c.workerCancel, c.workerDone
		scheduledCancel, scheduledDone := c.scheduledWorkerCancel, c.scheduledWorkerDone
		prFollowupCancel, prFollowupDone := c.prFollowupCancel, c.prFollowupDone
		workflowCancel, workflowDone := c.workflowCancel, c.workflowDone
		peerCancel, peerDone := c.threadPeerCancel, c.threadPeerDone
		webFetchCancel, webFetchDone := c.webFetchReconcileCancel, c.webFetchReconcileDone
		c.workerCancel = nil
		c.workerDone = nil
		c.scheduledWorkerCancel = nil
		c.scheduledWorkerDone = nil
		c.prFollowupCancel, c.prFollowupDone = nil, nil
		c.workflowCancel, c.workflowDone = nil, nil
		c.threadPeerCancel, c.threadPeerDone = nil, nil
		c.webFetchReconcileCancel = nil
		c.webFetchReconcileDone = nil
		c.workerMu.Unlock()
		if peerCancel != nil {
			peerCancel()
		}
		if peerDone != nil {
			<-peerDone
		}
		if workflowCancel != nil {
			workflowCancel()
		}
		if prFollowupCancel != nil {
			prFollowupCancel()
		}
		if prFollowupDone != nil {
			<-prFollowupDone
		}
		if workflowDone != nil {
			<-workflowDone
		}
		if c.mcpClient != nil {
			_ = c.mcpClient.Close()
		}
		if c.projectPreparation != nil {
			c.projectPreparation.Close()
		}
		if c.chatGPTAuth != nil {
			c.chatGPTAuth.Close()
		}
		var fullCDPShutdown <-chan error
		var fullCDPShutdownCancel context.CancelFunc
		if c.fullCDPSessions != nil {
			shutdownContext, shutdownCancel := context.WithTimeout(
				context.Background(), 35*time.Second)
			shutdownDone := make(chan error, 1)
			fullCDPShutdown = shutdownDone
			fullCDPShutdownCancel = shutdownCancel
			service := c.fullCDPSessions
			go func() {
				shutdownDone <- service.Close(shutdownContext)
			}()
		}
		if cancel != nil {
			cancel()
		}
		if done != nil {
			<-done
		}
		if scheduledCancel != nil {
			scheduledCancel()
		}
		if scheduledDone != nil {
			<-scheduledDone
		}
		if webFetchCancel != nil {
			webFetchCancel()
		}
		if webFetchDone != nil {
			<-webFetchDone
		}
		c.terminalWorkerMu.Lock()
		terminalCancel, terminalDone := c.terminalCancel, c.terminalDone
		c.terminalCancel = nil
		c.terminalDone = nil
		c.terminalWorkerMu.Unlock()
		if terminalCancel != nil {
			terminalCancel()
		}
		if terminalDone != nil {
			<-terminalDone
		}
		if c.debugAgentInput != nil {
			shutdownContext, shutdownCancel := context.WithTimeout(
				context.Background(), 2*time.Second)
			c.debugAgentInput.Shutdown(shutdownContext)
			shutdownCancel()
		}
		if c.uiEvidence != nil {
			shutdownContext, shutdownCancel := context.WithTimeout(
				context.Background(), 35*time.Second)
			c.closeErr = errors.Join(c.closeErr, c.uiEvidence.Close(shutdownContext))
			shutdownCancel()
		}
		if c.agentBrowser != nil {
			shutdownContext, shutdownCancel := context.WithTimeout(context.Background(), 35*time.Second)
			c.closeErr = errors.Join(c.closeErr, c.agentBrowser.Shutdown(shutdownContext))
			shutdownCancel()
		}
		if c.sharedBrowser != nil {
			shutdownContext, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
			c.closeErr = errors.Join(c.closeErr, c.sharedBrowser.Close(shutdownContext))
			shutdownCancel()
		}
		if fullCDPShutdown != nil {
			// FullCDPProductionService.Close does not return from its timeout path
			// until any in-flight close audit has drained and future close audits
			// are detached. SQLite can therefore be closed later in this method
			// without a cleanup goroutine writing through a stale store owner.
			c.closeErr = errors.Join(c.closeErr, <-fullCDPShutdown)
			fullCDPShutdownCancel()
		}
		commandDrainPending := false
		if c.commandRuntimeSet != nil {
			shutdownTimeout := 7 * time.Second
			if c.sbxBackend != nil {
				shutdownTimeout = 70 * time.Second
			}
			shutdownContext, shutdownCancel := context.WithTimeout(
				context.Background(), shutdownTimeout)
			c.closeErr = errors.Join(c.closeErr, c.commandRuntimeSet.Shutdown(shutdownContext))
			shutdownCancel()
		} else if c.commandRuntimeManager != nil {
			shutdownContext, shutdownCancel := context.WithTimeout(
				context.Background(), 7*time.Second)
			c.closeErr = errors.Join(c.closeErr,
				c.commandRuntimeManager.Shutdown(shutdownContext))
			shutdownCancel()
		}
		if c.sbxBackend != nil {
			c.closeErr = errors.Join(c.closeErr, c.sbxBackend.Close())
			if c.commandRuntimeSet != nil {
				drainContext, drainCancel := context.WithTimeout(context.Background(), 20*time.Second)
				drainErr := c.commandRuntimeSet.Shutdown(drainContext)
				commandDrainPending = errors.Is(drainErr, context.DeadlineExceeded) || errors.Is(drainErr, context.Canceled)
				c.closeErr = errors.Join(c.closeErr, drainErr)
				drainCancel()
			}
		}
		if c.codeIntelManager != nil {
			shutdownContext, shutdownCancel := context.WithTimeout(
				context.Background(), codeintel.MaximumShutdownGracePeriod)
			c.closeErr = errors.Join(c.closeErr, c.codeIntelManager.Close(shutdownContext))
			shutdownCancel()
		}
		if c.stateStore == nil {
			c.closeErr = errors.New("desktop control plane store is unavailable")
			return
		}
		if c.boundaryMonitor != nil {
			c.closeErr = errors.Join(c.closeErr, c.boundaryMonitor.Stop())
		}
		if c.terminalManager != nil {
			c.closeErr = errors.Join(c.closeErr,
				c.terminalManager.Shutdown())
		}
		if commandDrainPending {
			// Keep the borrowed store alive if a stalled completion exceeded the
			// visible shutdown budget. The last writer releases it after draining;
			// a process exit also closes its OS handles.
			runtimes, stateStore := c.commandRuntimeSet, c.stateStore
			go func() {
				_ = runtimes.Shutdown(context.Background())
				_ = stateStore.Close()
			}()
		} else {
			c.closeErr = errors.Join(c.closeErr, c.stateStore.Close())
		}
	})
	return c.closeErr
}
