package mcp

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/credential"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/mcpoauth"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/redact"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolcontract"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const RuntimeAdapterID = "mcp-sdk"

// Host adapter revision, not a new persisted or wire protocol identifier.
const RuntimeAdapterRevision = "1"

// InvocationError preserves dispatch evidence through the existing error and
// audit paths. A received error is not success; an unknown outcome is not retryable.
type InvocationError struct {
	Receipt toolcontract.Receipt
	cause   error
}

func (e *InvocationError) Error() string {
	if e.Receipt.State == toolcontract.ReceiptNotDispatched && errors.Is(e.cause, errStaleCatalog) {
		return errStaleCatalog.Error()
	}
	if e.Receipt.State != toolcontract.ReceiptNotDispatched {
		return fmt.Sprintf("MCP call was dispatched (%s, operation %s); inspect existing evidence and do not automatically repeat the action", e.Receipt.State, e.Receipt.OperationID)
	}
	return fmt.Sprintf("MCP tools/call operation %s was not dispatched; connection or discovery may have occurred", e.Receipt.OperationID)
}
func (e *InvocationError) Unwrap() error { return e.cause }

func NewInvocationError(receipt toolcontract.Receipt, cause error) error {
	if cause == nil {
		return nil
	}
	if receipt.Validate() != nil {
		return errors.New("MCP failure receipt is invalid")
	}
	return &InvocationError{Receipt: receipt, cause: cause}
}
func InvocationReceipt(err error) (toolcontract.Receipt, bool) {
	var failure *InvocationError
	if errors.As(err, &failure) && failure.Receipt.Validate() == nil {
		return failure.Receipt, true
	}
	return toolcontract.Receipt{}, false
}

type runtimeAuthorityError struct{ cause error }

func (e *runtimeAuthorityError) Error() string {
	return "MCP host operation authority is no longer current"
}
func (e *runtimeAuthorityError) Unwrap() error { return e.cause }
func runtimeAuthorityFailure(err error) error {
	if err == nil {
		return nil
	}
	return &runtimeAuthorityError{cause: err}
}

func (m *Manager) runtimeInvocationFailure(ctx context.Context, record ServerRecord, message string, cause error) error {
	if errors.Is(cause, errStaleCatalog) {
		return cause
	}
	var stopped *runtimeAuthorityError
	if errors.As(cause, &stopped) {
		// A Run revocation/lease loss is not a server outage. In particular it
		// must not disable a workspace server shared by another current Run.
		return cause
	}
	return m.markInvocationUnavailable(ctx, record, message, cause)
}

// Legacy descriptors keep their own codec and exact historical protocol. They
// are not relabeled Agent Plugins or expanded using portable placeholder rules.
func (m *Manager) resolveLegacyRuntime(ctx context.Context, record ServerRecord, key []byte) (toolcontract.ResolvedLaunch, string, error) {
	d := record.Descriptor
	if d.Validate() != nil {
		return toolcontract.ResolvedLaunch{}, "", errors.New("invalid persisted MCP descriptor")
	}
	if IsComputerUseServer(d) {
		launch, err := m.resolveComputerUse(d, record.Capabilities.ProtocolVersion)
		return launch, "", err
	}
	environment, err := m.readManualEnvironment(ctx, d)
	if err != nil {
		return toolcontract.ResolvedLaunch{}, "", err
	}
	launch, err := resolveManualLaunch(d, []string{record.Capabilities.ProtocolVersion}, environment)
	if err != nil {
		return launch, "", err
	}
	launch.InstanceID = record.DescriptorFingerprint
	bearer := ""
	if d.Transport.Remote() {
		if d.CredentialRef != "" {
			if m.credentials == nil {
				return launch, "", errors.New("MCP credential reader unavailable")
			}
			value, found, err := m.credentials.Get(ctx, d.CredentialRef)
			if err != nil || !found || value == "" {
				return launch, "", errors.New("MCP credential unavailable")
			}
			bearer = value
			if mcpoauth.IsEnvelope(value) {
				bearer, err = mcpoauth.LocalBearer(value, mcpoauth.Binding{Ref: d.CredentialRef, Fingerprint: record.DescriptorFingerprint, Target: d.Target})
				if err != nil {
					return launch, "", err
				}
			}
			launch.HTTP.Credential = &toolcontract.CredentialRef{ID: d.CredentialRef, Revision: runtimeCredentialRevision(key, value)}
		}
	}
	return launch, bearer, launch.Validate()
}

func runtimeCredentialRevision(key []byte, value string) string {
	value = mcpoauth.RevisionIdentity(value)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte("mcp.runtime.credential\x00" + value))
	return hex.EncodeToString(mac.Sum(nil))
}

func runtimeOperation(id string, kind toolcontract.OperationKind, launch toolcontract.ResolvedLaunch, input string) toolcontract.Operation {
	target := toolcontract.Target{Kind: "endpoint"}
	if launch.HTTP != nil {
		target.Locator = launch.HTTP.Endpoint
	}
	effects := []toolcontract.Effect{toolcontract.EffectPublicNetwork, toolcontract.EffectUnknown}
	if launch.Stdio != nil {
		target = toolcontract.Target{Kind: "process", Locator: launch.Stdio.Command}
		effects = []toolcontract.Effect{toolcontract.EffectProcess, toolcontract.EffectUnknown}
	}
	return toolcontract.Operation{ID: id, Kind: kind, ToolID: "mcp_tool_call", Component: launch.Component,
		AdapterID: RuntimeAdapterID, AdapterRevision: RuntimeAdapterRevision, InputFingerprint: input, Targets: []toolcontract.Target{target}, Effects: effects}
}

func (m *Manager) invokeResolved(ctx context.Context, request InvokeRequest, record ServerRecord) (result ClientCallResult, err error) {
	receipt := toolcontract.Receipt{OperationID: request.OperationID, State: toolcontract.ReceiptNotDispatched}
	defer func() {
		receipt.OperationID = request.OperationID
		if request.catalogCheck == nil && err != nil && receipt.Validate() == nil {
			if receipt.ErrorCode == "" {
				receipt.ErrorCode = string(apperror.CodeOf(apperror.Normalize(err)))
			}
			err = &InvocationError{Receipt: receipt, cause: err}
		}
	}()
	if request.catalogCheck == nil && (request.Subject.Validate() != nil || request.Subject.RunID != request.RunID || !validClientIdentity(request.OperationID)) {
		return result, apperror.New(apperror.CodeInvalidArgument, "MCP invocation requires a host operation and subject")
	}
	ctx, cancel := context.WithTimeout(ctx, InvocationTimeout)
	defer cancel()
	sessionKey := catalogSessionKey{run: request.RunID, workspace: request.WorkspaceID, server: request.ServerID}
	if request.Workspace != nil {
		if !validClientIdentity(request.Workspace.ScopeID) || request.Workspace.Resolve == nil {
			return result, apperror.New(apperror.CodeInvalidArgument, "MCP invocation workspace requires a host execution scope")
		}
		sessionKey.scope = request.Workspace.ScopeID
	}
	entry, err := m.session(sessionKey)
	if err != nil {
		return result, err
	}
	if err := entry.acquire(ctx); err != nil {
		return result, err
	}
	defer m.releaseSession(sessionKey, entry)
	stop := context.AfterFunc(entry.lifetime, cancel)
	defer stop()
	key := entry.key
	var launch toolcontract.ResolvedLaunch
	var bearer string
	var secrets []string
	var recheckSource func(context.Context) error
	if source := record.Descriptor.NativeSource; source != nil {
		if m.nativeSources == nil {
			return result, errors.New("native MCP source resolver is unavailable")
		}
		var closeSource func()
		launch, secrets, recheckSource, closeSource, err = m.nativeSources.Resolve(ctx, *source, request.RunID)
		if closeSource != nil {
			defer closeSource()
		}
		if err != nil {
			return result, err
		}
		if recheckSource == nil || closeSource == nil || launch.Component != source.Component ||
			launch.Transport != toolcontract.Transport(record.Descriptor.Transport) || !slices.Contains(launch.ProtocolVersions, record.Capabilities.ProtocolVersion) {
			return result, errors.New("native MCP source does not match the reviewed registration")
		}
		launch.ProtocolVersions = []string{record.Capabilities.ProtocolVersion}
	} else {
		launch, bearer, err = m.resolveLegacyRuntime(ctx, record, key)
		if err != nil {
			return result, err
		}
		if bearer != "" {
			secrets = []string{bearer}
		}
		if launch.Stdio != nil {
			for name := range record.Descriptor.EnvCredentialRefs {
				secrets = append(secrets, launch.Stdio.Env[manualEnvironmentKey(name)])
			}
		}
	}
	var resolvedClientForSecrets *Client
	var recheckCall func(context.Context) error
	credential := func(ctx context.Context, ref toolcontract.CredentialRef) (string, error) {
		if m.credentials == nil || launch.HTTP == nil || launch.HTTP.Credential == nil || ref != *launch.HTTP.Credential {
			return "", runtimeAuthorityFailure(errors.New("MCP credential binding changed"))
		}
		value, found, err := m.credentials.Get(ctx, ref.ID)
		if err != nil || !found || runtimeCredentialRevision(key, value) != ref.Revision {
			return "", runtimeAuthorityFailure(errors.New("MCP credential revision changed"))
		}
		if mcpoauth.IsEnvelope(value) {
			// Refresh contacts the issuer. Recheck the current call before that
			// network action, in addition to the final MCP dispatch guard.
			if recheckCall != nil {
				if err := recheckCall(ctx); err != nil {
					return "", err
				}
			}
			owned, ok := m.credentials.(credential.Store)
			if !ok {
				return "", mcpoauth.ErrOAuth
			}
			secret, err := mcpoauth.ResolveRevision(ctx, owned, mcpoauth.Binding{Ref: ref.ID, Fingerprint: record.DescriptorFingerprint, Target: record.Descriptor.Target}, m.httpClient, mcpoauth.RevisionIdentity(value))
			if err == nil && resolvedClientForSecrets != nil {
				resolvedClientForSecrets.addSecret(secret)
			}
			if err == nil {
				current, checkErr := m.store.GetMCPClientServer(ctx, record.Descriptor.ID)
				if checkErr != nil {
					return "", catalogStoreError(checkErr)
				}
				if current.Generation != record.Generation || current.State != TrustEnabled || current.DescriptorFingerprint != record.DescriptorFingerprint {
					return "", errors.New("MCP authorization changed during credential refresh")
				}
			}
			return secret, err
		}
		return value, nil
	}
	recheckRecord := func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		current, err := m.store.GetMCPClientServer(ctx, record.Descriptor.ID)
		if err != nil {
			return catalogStoreError(err)
		}
		if current.State == TrustEnabled && current.DescriptorFingerprint == record.DescriptorFingerprint && current.Capabilities.Fingerprint != request.CapabilityFingerprint && scopeMatches(current.Descriptor, request.RunID, request.WorkspaceID) {
			return staleCatalogError()
		}
		if current.Generation != record.Generation || current.DescriptorFingerprint != record.DescriptorFingerprint ||
			current.State != TrustEnabled || (request.catalogCheck == nil && current.Health != HealthHealthy) || current.ApprovedCapabilityFingerprint != request.CapabilityFingerprint ||
			current.Capabilities.Fingerprint != request.CapabilityFingerprint || !scopeMatches(current.Descriptor, request.RunID, request.WorkspaceID) {
			return apperror.New(apperror.CodePolicyDenied, "MCP server review or scope changed before dispatch")
		}
		if recheckSource != nil {
			if err := recheckSource(ctx); err != nil {
				return err
			}
		}
		if err := m.recheckManualEnvironment(ctx, record.Descriptor, launch); err != nil {
			return err
		}
		if launch.HTTP != nil && launch.HTTP.Credential != nil {
			if m.credentials == nil {
				return errors.New("MCP credential reader unavailable")
			}
			value, found, err := m.credentials.Get(ctx, launch.HTTP.Credential.ID)
			if err != nil || !found || runtimeCredentialRevision(key, value) != launch.HTTP.Credential.Revision {
				return errors.New("MCP credential revision changed")
			}
			if mcpoauth.IsEnvelope(value) {
				_, err = mcpoauth.LocalBearer(value, mcpoauth.Binding{Ref: launch.HTTP.Credential.ID, Fingerprint: record.DescriptorFingerprint, Target: record.Descriptor.Target})
			}
			return err
		}
		return nil
	}
	// One host decision per connect/discovery/call; later discovery sends recheck
	// that exact decision without consuming another grant or trusting annotations.
	authorize := func(ctx context.Context, operation toolcontract.Operation) (toolcontract.DispatchGuard, func(context.Context) error, error) {
		if err := recheckRecord(ctx); err != nil {
			return nil, nil, runtimeAuthorityFailure(err)
		}
		if request.catalogCheck != nil {
			recheck := func(ctx context.Context) error {
				if err := recheckRecord(ctx); err != nil {
					return err
				}
				return request.catalogCheck(ctx)
			}
			expected, err := toolcontract.FingerprintOperation(operation)
			if err != nil {
				return nil, nil, err
			}
			guard := func(ctx context.Context, actual string) error {
				if actual != expected {
					return errors.New("MCP catalog operation changed")
				}
				return recheck(ctx)
			}
			return guard, recheck, recheck(ctx)
		}
		decision, err := request.Authorizer.Authorize(ctx, request.Subject, operation, "")
		if err != nil {
			return nil, nil, runtimeAuthorityFailure(err)
		}
		if decision.Validate() != nil || decision.Outcome != "allow" {
			return nil, nil, runtimeAuthorityFailure(apperror.New(apperror.CodePolicyDenied, "MCP operation requires current host authorization"))
		}
		recheck := func(ctx context.Context) error {
			if err := recheckRecord(ctx); err != nil {
				return runtimeAuthorityFailure(err)
			}
			return runtimeAuthorityFailure(request.Authorizer.Recheck(ctx, request.Subject, operation, "", decision.AuthorizationRef))
		}
		guard := func(ctx context.Context, actual string) error {
			if err := recheckRecord(ctx); err != nil {
				return runtimeAuthorityFailure(err)
			}
			return runtimeAuthorityFailure(decision.BeforeDispatch(ctx, actual))
		}
		return guard, recheck, nil
	}
	launchFingerprint, err := toolcontract.FingerprintLaunch(key, launch)
	if err != nil {
		return result, err
	}
	connect := runtimeOperation("mcp-connect-"+digestBytes([]byte(request.OperationID)), toolcontract.OperationConnect, launch, launchFingerprint)
	connectGuard, connectCheck, err := authorize(ctx, connect)
	if err != nil {
		return result, err
	}
	discovery := toolcontract.DiscoveryScope{OperationID: "mcp-discovery-" + digestBytes([]byte(request.OperationID)), ConnectionFingerprint: launchFingerprint,
		Profile: launch.ProtocolVersions[0], Methods: []string{"initialize", "notifications/initialized", "tools/list", "resources/list", "resources/templates/list", "prompts/list"},
		MaxRequests: 64, MaxBytes: 1024 * 1024, ExpiresAt: time.Now().Add(time.Duration(record.Descriptor.CallTimeoutMillis) * time.Millisecond)}
	if discovery.Profile == preferredClientProtocolVersion {
		discovery.Methods = append(discovery.Methods, "server/discover", "subscriptions/listen")
	}
	var toolGuard toolcontract.DispatchGuard
	guards := toolcontract.ExecutionGuards{
		BeforeConnect: connectGuard,
		BeginDiscovery: func(ctx context.Context, scope toolcontract.DiscoveryScope) (toolcontract.DiscoverySendGuard, error) {
			fingerprint, err := toolcontract.FingerprintDiscovery(scope)
			if err != nil {
				return nil, err
			}
			expected, _ := toolcontract.FingerprintDiscovery(discovery)
			if fingerprint != expected {
				return nil, errors.New("MCP discovery budget changed")
			}
			operation := runtimeOperation(scope.OperationID, toolcontract.OperationDiscovery, launch, fingerprint)
			guard, recheck, err := authorize(ctx, operation)
			if err != nil {
				return nil, err
			}
			actual, _ := toolcontract.FingerprintOperation(operation)
			if err := guard(ctx, actual); err != nil {
				return nil, err
			}
			return toolcontract.NewDiscoverySendGuard(scope, recheck)
		},
		BeforeToolCall: func(ctx context.Context, actual string) error {
			if toolGuard == nil {
				return errors.New("MCP tool decision unavailable")
			}
			return toolGuard(ctx, actual)
		},
	}
	entry.checkMu.RLock()
	persistentRoots := entry.check != nil
	entry.checkMu.RUnlock()
	rootCheck := entry.boundTaskCheck()
	if !persistentRoots {
		operationCtx := ctx
		rootCheck = func(ctx context.Context) error {
			if err := operationCtx.Err(); err != nil {
				return err
			}
			return connectCheck(ctx)
		}
	}
	roots, err := m.prepareWorkspaceRoots(ctx, record, request.RunID, rootCheck, request.Workspace)
	if err != nil {
		return result, err
	}
	connectionFingerprint := launchFingerprint
	if roots != nil {
		connectionFingerprint = digestBytes([]byte(launchFingerprint + "\x00" + roots.fingerprint))
	}
	client := entry.client
	if client != nil && (entry.fingerprint != connectionFingerprint || client.closed.Load()) {
		_ = client.Close()
		entry.client = nil
		client = nil
	}
	if client == nil {
		client, err = NewResolvedClient(launch, key, connect, guards, credential, m.httpClient)
		if err != nil {
			return result, err
		}
		client.catalogChanged = entry.signal
		client.catalogError = func(err error) {
			select {
			case entry.fault <- catalogFault{client: client, cause: err}:
			default:
			}
		}
		entry.client, entry.fingerprint = client, connectionFingerprint
	} else {
		client.resolved.connect = cloneOperation(connect)
		client.resolved.guards = guards
		client.resolved.credential = credential
	}
	client.setWorkspaceRoots(roots)
	defer func() {
		clearSessionOperation(client)
		entry.checkMu.RLock()
		persistent := entry.check != nil
		entry.checkMu.RUnlock()
		deferredWorkerCatalog := err != nil && request.catalogCheck != nil && request.catalogCheck(ctx) != nil && entry.retainIdleWorker(ctx)
		if !persistent || (err != nil && apperror.CodeOf(err) != apperror.CodeConflict && !deferredWorkerCatalog) {
			_ = client.Close()
			entry.client = nil
		}
	}()
	resolvedClientForSecrets = client
	if client.remote != nil && launch.HTTP != nil && launch.HTTP.Credential != nil {
		stored, found, readErr := m.credentials.Get(ctx, launch.HTTP.Credential.ID)
		if readErr != nil {
			return result, readErr
		}
		if found && mcpoauth.IsEnvelope(stored) {
			client.remote.resolveBearer = func(ctx context.Context) (string, error) { return credential(ctx, *launch.HTTP.Credential) }
		}
	}
	client.secretsMu.Lock()
	client.secrets = slices.Clone(secrets)
	client.secretsMu.Unlock()
	client.descriptor.DeclaredCapabilities = slices.Clone(record.Descriptor.DeclaredCapabilities)
	binding := inputBinding{runID: request.RunID, serverID: record.Descriptor.ID, serverName: record.Descriptor.Name, operationID: request.OperationID, method: request.Method}
	if binding.method == "" {
		binding.method = "tools/call"
	}
	if m.inputs != nil {
		client.inputMu.Lock()
		client.inputHandler = func(context.Context, *sdk.ElicitParams) (*sdk.ElicitResult, error) {
			return nil, errors.New("MCP input has no authorized invocation")
		}
		client.inputMu.Unlock()
	}
	current, err := client.DiscoverWithScope(ctx, discovery)
	if err != nil {
		return result, m.runtimeInvocationFailure(ctx, record, "runtime discovery failed", err)
	}
	if request.catalogCheck != nil {
		listenCtx, stopListen := context.WithDeadline(ctx, discovery.ExpiresAt)
		listenErr := client.startCatalogNotifications(listenCtx, func(ctx context.Context) error {
			if err := recheckRecord(ctx); err != nil {
				return err
			}
			return request.catalogCheck(ctx)
		})
		stopListen()
		if listenErr != nil {
			return result, m.runtimeInvocationFailure(ctx, record, "catalog notification connection failed", listenErr)
		}
		if err := request.catalogCheck(ctx); err != nil {
			return result, err
		}
		if current.Fingerprint == record.Capabilities.Fingerprint && record.Health == HealthHealthy {
			return result, nil
		}
		previous := record.Generation
		record.Capabilities = current
		record.ApprovedCapabilityFingerprint = current.Fingerprint
		record.Health, record.HealthMessage = HealthHealthy, ""
		record.Generation++
		record.UpdatedAt = m.now().UTC()
		_, err = m.store.UpdateMCPClientServer(ctx, record, previous)
		return result, catalogStoreError(err)
	}
	latest, err := m.verifyInvocationSnapshot(ctx, request, record, current)
	if err != nil {
		return result, err
	}
	params, err := ValidateInvocation(record.Capabilities, request.Method, request.ToolName, request.Arguments)
	if err != nil {
		return result, err
	}
	var input string
	if request.Method == "" {
		input, err = FingerprintCallInput(key, launch, request.ToolName, request.Arguments)
	} else {
		input, err = FingerprintContentInput(key, launch, request.Method, params)
	}
	if err != nil {
		return result, err
	}
	operation := runtimeOperation(request.OperationID, toolcontract.OperationToolCall, launch, input)
	operation.CapabilityFingerprint = client.NativeCapabilityFingerprint()
	if operation.CapabilityFingerprint == "" {
		return result, staleCatalogError()
	}
	toolGuard, recheckCall, err = authorize(ctx, operation)
	if err != nil {
		return result, err
	}
	var raw json.RawMessage
	isError := false
	original := params
	if request.Method == "" {
		original, _ = json.Marshal(struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}{request.ToolName, request.Arguments})
	}
	wireParams := original
	originalRecheck := recheckCall
	for round := 0; ; round++ {
		if m.inputs != nil {
			check := recheckCall
			client.inputMu.Lock()
			client.inputRecheck = func(checkCtx context.Context) error {
				if err := originalRecheck(checkCtx); err != nil {
					return err
				}
				return check(checkCtx)
			}
			client.inputHandler = func(inputCtx context.Context, p *sdk.ElicitParams) (*sdk.ElicitResult, error) {
				if err := originalRecheck(inputCtx); err != nil {
					return nil, err
				}
				return m.inputs.request(inputCtx, binding, p, check)
			}
			client.inputMu.Unlock()
		}
		priorReceipt := receipt
		callCtx, stopCall := timedInputCall(ctx, time.Duration(record.Descriptor.CallTimeoutMillis)*time.Millisecond)
		if request.Method == "" {
			p, decodeErr := decodeToolParams(wireParams)
			if decodeErr != nil {
				stopCall()
				return result, errors.New("invalid MCP invocation parameters")
			}
			typed, body, callReceipt, callErr := client.callToolParamsWithReceipt(callCtx, operation, p)
			raw, receipt, err = body, callReceipt, callErr
			if typed != nil {
				isError = typed.IsError
			}
		} else {
			raw, receipt, err = client.InvokeContentWithReceipt(callCtx, operation, request.Method, wireParams)
		}
		stopCall()
		if receipt.State == toolcontract.ReceiptNotDispatched && priorReceipt.State != toolcontract.ReceiptNotDispatched {
			priorReceipt.ErrorCode = receipt.ErrorCode
			receipt = priorReceipt
		}
		var required *sdkInputRequiredError
		if !errors.As(err, &required) {
			break
		}
		if m.inputs == nil || record.Capabilities.ProtocolVersion != preferredClientProtocolVersion {
			return result, err
		}
		if round >= 3 || receipt.State != toolcontract.ReceiptResultReceived {
			return result, runtimeAuthorityFailure(errors.New("MCP input interaction unavailable or exhausted"))
		}
		currentRecheck := recheckCall
		wireParams, err = m.continueInput(ctx, client, binding, required.raw, original, func(ctx context.Context) error {
			if err := originalRecheck(ctx); err != nil {
				return err
			}
			return currentRecheck(ctx)
		})
		if err != nil {
			return result, runtimeAuthorityFailure(err)
		}
		if request.Method == "" {
			input, err = fingerprintToolParams(key, launch, wireParams)
		} else {
			input, err = FingerprintContentInput(key, launch, request.Method, wireParams)
		}
		if err != nil {
			return result, err
		}
		operation = runtimeOperation("mcp-continue-"+digestBytes([]byte(fmt.Sprintf("%s:%d", request.OperationID, round))), toolcontract.OperationToolCall, launch, input)
		operation.CapabilityFingerprint = client.NativeCapabilityFingerprint()
		toolGuard, recheckCall, err = authorize(ctx, operation)
		if err != nil {
			return result, err
		}
	}
	if err != nil {
		if authErr := recheckCall(ctx); authErr != nil {
			return result, authErr
		}
		return result, m.runtimeInvocationFailure(ctx, latest, "runtime tool call failed", err)
	}
	if err = recheckCall(ctx); err != nil {
		receipt.ErrorCode = "authority_changed"
		return result, err
	}
	raw, err = client.sanitizeJSON(raw)
	if err == nil {
		raw, err = redact.SanitizeSensitiveJSON(raw)
	}
	if err != nil {
		return result, err
	}
	content, truncated := BoundResultJSON(raw, record.Descriptor.MaxResultBytes)
	retained := ""
	if truncated {
		retained = string(raw)
	}
	return ClientCallResult{Content: content, FullContent: retained, IsError: isError, Bytes: len(content), Truncated: truncated}, nil
}
