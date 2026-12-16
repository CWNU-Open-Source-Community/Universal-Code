package httpapi

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

func TestThreadExecutionPermissionControlSynchronizesCurrentRunAndReportsGETState(t *testing.T) {
	fixture := newAPIFixture(t)
	_, run, err := application.NewRunService(fixture.store).Create(t.Context(),
		application.CreateRunRequest{Goal: "select Thread execution permission through HTTP",
			Profile: "code", Budget: domain.Budget{MaxTurns: 2}})
	if err != nil {
		t.Fatal(err)
	}
	threadRecord, err := fixture.store.GetThreadByRun(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/threads/" + threadRecord.ID + "/execution-permission"
	api, err := New(fixture.store, Config{
		AccessToken: testAccessToken, ControlToken: testControlToken,
		ExecutionPermissionControlEnabled: true,
		ExecutionPermissionCapabilities: domain.ExecutionPermissionRuntimeCapabilities{
			WorkspaceSandboxEnabled: true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	initialResponse := performRequest(t, api, http.MethodGet, path, testAccessToken,
		"127.0.0.1:8765", "127.0.0.1:45000", nil)
	if strings.Contains(initialResponse.Body.String(), `"current_run_full_activation"`) {
		t.Fatal("Ask should omit the Run Full activation field")
	}
	var initial ThreadExecutionPermissionControlView
	decodeDataStatus(t, initialResponse, http.StatusOK, &initial)
	if initial.ExecutionPermission.Mode != string(domain.RunExecutionPermissionAsk) ||
		initial.CurrentRunID != run.ID || initial.CurrentRunEffect !=
		string(domain.ThreadExecutionPermissionApplied) ||
		initial.CurrentRunMode != string(domain.RunExecutionPermissionAsk) ||
		!initial.CurrentRunSynchronized || !initial.ExecutionPermission.AppliesToCurrentRun ||
		!initial.ExecutionPermission.AppliesToFutureSuccessorRuns || initial.Replayed {
		t.Fatalf("initial Thread permission projection is misleading: %+v", initial)
	}

	body := `{"mode":"auto","reason":"use the bounded Workspace sandbox",` +
		`"confirm_full":false}`
	unauthorized := performRequest(t, api, http.MethodPost, path, testAccessToken,
		"127.0.0.1:8765", "127.0.0.1:45000", strings.NewReader(body))
	assertAPIError(t, unauthorized, http.StatusUnauthorized, "POLICY_DENIED")

	selectedResponse := performControlPathRequest(t, api, path,
		"http-thread-permission-open-0001", strings.NewReader(body))
	var selected ThreadExecutionPermissionControlView
	decodeDataStatus(t, selectedResponse, http.StatusAccepted, &selected)
	if selected.ExecutionPermission.Mode !=
		string(domain.RunExecutionPermissionAuto) ||
		selected.CurrentRunID != run.ID || selected.CurrentRunEffect !=
		string(domain.ThreadExecutionPermissionApplied) ||
		selected.CurrentRunMode != string(domain.RunExecutionPermissionAuto) ||
		!selected.CurrentRunSynchronized || !selected.ExecutionPermission.AppliesToCurrentRun ||
		selected.ExecutionPermission.ProcessEnabled ||
		selected.ExecutionPermission.ExecutionAuthorized ||
		selected.ExecutionPermission.CapabilityGrant || selected.Replayed {
		t.Fatalf("Thread permission selection escaped its boundary: %+v", selected)
	}
	runPermission, err := fixture.store.GetRunExecutionPermission(t.Context(), run.ID)
	if err != nil || runPermission.Mode != domain.RunExecutionPermissionAuto {
		t.Fatalf("current Run did not receive Thread permission: %+v err=%v",
			runPermission, err)
	}

	afterResponse := performRequest(t, api, http.MethodGet, path, testAccessToken,
		"127.0.0.1:8765", "127.0.0.1:45000", nil)
	var after ThreadExecutionPermissionControlView
	decodeDataStatus(t, afterResponse, http.StatusOK, &after)
	if after.CurrentRunID != run.ID || !after.CurrentRunSynchronized ||
		after.CurrentRunEffect != string(domain.ThreadExecutionPermissionApplied) ||
		after.CurrentRunMode != string(domain.RunExecutionPermissionAuto) ||
		!after.ExecutionPermission.AppliesToCurrentRun {
		t.Fatalf("GET lost current Run synchronization: %+v", after)
	}

	replayResponse := performControlPathRequest(t, api, path,
		"http-thread-permission-open-0001", strings.NewReader(body))
	var replayed ThreadExecutionPermissionControlView
	decodeDataStatus(t, replayResponse, http.StatusAccepted, &replayed)
	if !replayed.Replayed ||
		replayed.ExecutionPermission.Revision != selected.ExecutionPermission.Revision ||
		replayed.CurrentRunID != run.ID || replayed.CurrentRunEffect != selected.CurrentRunEffect {
		t.Fatalf("Thread permission replay changed its result: %+v", replayed)
	}
	if _, err := application.NewRunService(fixture.store).Start(t.Context(), run.ID); err != nil {
		t.Fatal(err)
	}
	var ask ThreadExecutionPermissionControlView
	decodeDataStatus(t, performControlPathRequest(t, api, path, "http-running-ask-0002",
		strings.NewReader(`{"mode":"ask","reason":"ask for this operation"}`)), http.StatusAccepted, &ask)
	if ask.CurrentRunMode != "ask" || !ask.CurrentRunSynchronized || ask.CurrentRunID != run.ID {
		t.Fatalf("downgrade was not immediately visible: %+v", ask)
	}
	decodeDataStatus(t, performControlPathRequest(t, api, path, "http-thread-permission-open-0001",
		strings.NewReader(body)), http.StatusAccepted, &replayed)
	if !replayed.Replayed || replayed.ExecutionPermission.Revision != ask.ExecutionPermission.Revision ||
		replayed.CurrentRunMode != "ask" || replayed.ExecutionPermission.Mode != "ask" {
		t.Fatalf("a delayed retry projected a superseded selection: %+v", replayed)
	}
	var running ThreadExecutionPermissionControlView
	decodeDataStatus(t, performControlPathRequest(t, api, path, "http-running-auto-0003",
		strings.NewReader(body)), http.StatusAccepted, &running)
	if running.CurrentRunID != run.ID || running.CurrentRunMode != "auto" || !running.CurrentRunSynchronized ||
		running.CurrentRunEffect != "applied" || !running.ExecutionPermission.AppliesToCurrentRun {
		t.Fatalf("idle running chat did not immediately receive Auto: %+v", running)
	}
}

func TestThreadExecutionPermissionControlRejectsMissingGateAndDefersLeasedRun(t *testing.T) {
	fixture := newAPIFixture(t)
	_, run, err := application.NewRunService(fixture.store).Create(t.Context(),
		application.CreateRunRequest{Goal: "reject unavailable Thread permission",
			Profile: "code", Budget: domain.Budget{MaxTurns: 2}})
	if err != nil {
		t.Fatal(err)
	}
	threadRecord, err := fixture.store.GetThreadByRun(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	api, err := New(fixture.store, Config{AccessToken: testAccessToken,
		ControlToken: testControlToken, ExecutionPermissionControlEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	response := performControlPathRequest(t, api,
		"/api/v1/threads/"+threadRecord.ID+"/execution-permission",
		"http-thread-permission-closed-0001",
		strings.NewReader(`{"mode":"full","confirm_full":true}`))
	assertAPIError(t, response, http.StatusForbidden, "POLICY_DENIED")

	if _, err := application.NewRunService(fixture.store).Start(t.Context(), run.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.store.AcquireRunExecutionLease(t.Context(),
		domain.AcquireRunExecutionLeaseRequest{RunID: run.ID,
			OwnerID: "thread-permission-http-worker", TTL: time.Minute}); err != nil {
		t.Fatal(err)
	}
	open, err := New(fixture.store, Config{AccessToken: testAccessToken,
		ControlToken: testControlToken, ExecutionPermissionControlEnabled: true,
		ExecutionPermissionCapabilities: domain.ExecutionPermissionRuntimeCapabilities{
			WorkspaceSandboxEnabled: true,
		}})
	if err != nil {
		t.Fatal(err)
	}
	leased := performControlPathRequest(t, open,
		"/api/v1/threads/"+threadRecord.ID+"/execution-permission",
		"http-thread-permission-leased-0001",
		strings.NewReader(`{"mode":"auto","confirm_full":false}`))
	var deferred ThreadExecutionPermissionControlView
	decodeDataStatus(t, leased, http.StatusAccepted, &deferred)
	if deferred.CurrentRunID != run.ID ||
		deferred.CurrentRunEffect != string(domain.ThreadExecutionPermissionDeferred) ||
		deferred.CurrentRunMode != string(domain.RunExecutionPermissionAsk) ||
		deferred.CurrentRunSynchronized ||
		deferred.ExecutionPermission.AppliesToCurrentRun {
		t.Fatalf("leased Thread selection did not preserve the current operation: %+v", deferred)
	}
	preference, err := fixture.store.GetThreadExecutionPermission(t.Context(), threadRecord.ID)
	if err != nil || preference.Mode != domain.RunExecutionPermissionAuto ||
		preference.Revision != 2 {
		t.Fatalf("leased request did not persist the future preference: %+v err=%v",
			preference, err)
	}
}

func TestThreadExecutionPermissionControlDistinguishesRunOverrideFromPending(t *testing.T) {
	f := newAPIFixture(t)
	_, run, err := application.NewRunService(f.store).Create(t.Context(), application.CreateRunRequest{
		Goal: "distinguish independent Run selection", Profile: "code", Budget: domain.Budget{MaxTurns: 2}})
	if err != nil {
		t.Fatal(err)
	}
	config := Config{AccessToken: testAccessToken, ControlToken: testControlToken, ExecutionPermissionControlEnabled: true,
		ExecutionPermissionCapabilities: domain.ExecutionPermissionRuntimeCapabilities{
			OperatorApprovalEnabled: true, DangerFullAccessEnabled: true, RuntimeAuthority: domain.NewExecutionPermissionRuntimeAuthority()}}
	api, err := New(f.store, config)
	if err != nil {
		t.Fatal(err)
	}
	path := ThreadCollectionPath + "/" + domain.InitialThreadID(run.ID) + "/execution-permission"
	ask := func(key string) ThreadExecutionPermissionControlView {
		var result ThreadExecutionPermissionControlView
		decodeDataStatus(t, performControlPathRequest(t, api, path, key, strings.NewReader(`{"mode":"ask"}`)), http.StatusAccepted, &result)
		return result
	}
	original := ask("thread-ask-before-override")
	var direct RunExecutionPermissionControlView
	decodeDataStatus(t, performControlPathRequest(t, api, "/api/v1/runs/"+run.ID+"/execution-permission",
		"independent-run-auto-override", strings.NewReader(`{"mode":"auto"}`)), http.StatusAccepted, &direct)
	read := func(api *API) ThreadExecutionPermissionControlView {
		var result ThreadExecutionPermissionControlView
		decodeDataStatus(t, performRequest(t, api, http.MethodGet, path, testAccessToken,
			"127.0.0.1:8765", "127.0.0.1:45000", nil), http.StatusOK, &result)
		return result
	}
	replay := ask("thread-ask-before-override")
	for _, got := range []ThreadExecutionPermissionControlView{read(api), replay} {
		if got.CurrentRunID != run.ID || got.CurrentRunMode != "auto" || got.CurrentRunSynchronized ||
			got.ExecutionPermission.Mode != "ask" || got.ExecutionPermission.AppliesToCurrentRun || got.CurrentRunFullActivation != "" ||
			got.ExecutionPermission.Revision != original.ExecutionPermission.Revision || got.CurrentRunEffect != "" {
			t.Fatalf("independent change advertised as a pending Thread selection: %+v", got)
		}
	}
	reselected := ask("thread-ask-after-override")
	if !replay.Replayed || reselected.Replayed || !reselected.CurrentRunSynchronized ||
		reselected.CurrentRunMode != "ask" || reselected.CurrentRunEffect != "applied" {
		t.Fatalf("could not reselect Ask: %+v", reselected)
	}
	decodeDataStatus(t, performControlPathRequest(t, api, "/api/v1/runs/"+run.ID+"/execution-permission",
		"independent-run-full-after-ask", strings.NewReader(`{"mode":"full","confirm_full":true}`)), http.StatusAccepted, &direct)
	for _, got := range []ThreadExecutionPermissionControlView{read(api), ask("thread-ask-after-override")} {
		if got.CurrentRunMode != "full" || got.CurrentRunFullActivation != "active" || got.CurrentRunSynchronized ||
			got.CurrentRunEffect != "" || got.ExecutionPermission.Mode != "ask" || got.ExecutionPermission.FullActivation != "inactive" {
			t.Fatalf("independent Run Full was confused with the Thread preference: %+v", got)
		}
	}
	config.ExecutionPermissionCapabilities.RuntimeAuthority = domain.NewExecutionPermissionRuntimeAuthority()
	cold, err := New(f.store, config)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(cold); got.CurrentRunFullActivation != "inactive" || got.ExecutionPermission.FullActivation != "inactive" {
		t.Fatalf("cold read restored an independent Run grant: %+v", got)
	}
	config.ExecutionPermissionCapabilities = domain.ExecutionPermissionRuntimeCapabilities{}
	closed, err := New(f.store, config)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(closed); got.CurrentRunFullActivation != "unavailable" {
		t.Fatalf("unavailable Full gate was not reported for this Run: %+v", got)
	}

	// The reverse override leaves a confirmed preference for future Runs.
	// Selecting Ask for the Thread must revoke that preference even though
	// its current Run already uses Ask.
	var selected ThreadExecutionPermissionControlView
	decodeDataStatus(t, performControlPathRequest(t, api, path, "thread-full-after-run-override",
		strings.NewReader(`{"mode":"full","confirm_full":true}`)), http.StatusAccepted, &selected)
	thread, err := f.store.GetThreadExecutionPermission(t.Context(), domain.InitialThreadID(run.ID))
	if err != nil || selected.CurrentRunFullActivation != "active" || selected.ExecutionPermission.FullActivation != "active" {
		t.Fatalf("missing joint activation: %+v err=%v", selected, err)
	}
	decodeDataStatus(t, performControlPathRequest(t, api, "/api/v1/runs/"+run.ID+"/execution-permission",
		"independent-run-ask-after-full", strings.NewReader(`{"mode":"ask"}`)), http.StatusAccepted, &direct)
	if !api.executionPermissionCapabilities.RuntimeAuthority.AllowsThreadFullAccess(thread, nil) {
		t.Fatal("Run-only downgrade unexpectedly revoked the Thread grant")
	}
	if got := ask("also-revoke-thread-full"); got.ExecutionPermission.Mode != "ask" || !got.CurrentRunSynchronized ||
		got.CurrentRunFullActivation != "" || api.executionPermissionCapabilities.RuntimeAuthority.AllowsThreadFullAccess(thread, nil) {
		t.Fatalf("selecting Ask did not revoke the retained Thread grant: %+v", got)
	}
}

func TestThreadExecutionPermissionControlReplaysOnlyExactDeferredFullBinding(t *testing.T) {
	f := newAPIFixture(t)
	runs := application.NewRunService(f.store)
	_, run, err := runs.Create(t.Context(), application.CreateRunRequest{
		Goal: "confirm current Full after restart", Profile: "code", Budget: domain.Budget{MaxTurns: 2}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runs.Start(t.Context(), run.ID); err != nil {
		t.Fatal(err)
	}
	lease, err := f.store.AcquireRunExecutionLease(t.Context(), domain.AcquireRunExecutionLeaseRequest{
		RunID: run.ID, OwnerID: "approval-boundary-owner", TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	threadID := domain.InitialThreadID(run.ID)
	path := ThreadCollectionPath + "/" + threadID + "/execution-permission"
	newProcess := func() *API {
		api, err := New(f.store, Config{AccessToken: testAccessToken, ControlToken: testControlToken,
			ExecutionPermissionControlEnabled: true, ExecutionPermissionCapabilities: domain.ExecutionPermissionRuntimeCapabilities{
				OperatorApprovalEnabled: true, DangerFullAccessEnabled: true, RuntimeAuthority: domain.NewExecutionPermissionRuntimeAuthority()}})
		if err != nil {
			t.Fatal(err)
		}
		return api
	}
	read := func(api *API) ThreadExecutionPermissionControlView {
		var result ThreadExecutionPermissionControlView
		decodeDataStatus(t, performRequest(t, api, http.MethodGet, path, testAccessToken,
			"127.0.0.1:8765", "127.0.0.1:45000", nil), http.StatusOK, &result)
		return result
	}
	confirm := func(api *API) ThreadExecutionPermissionControlView {
		var result ThreadExecutionPermissionControlView
		decodeDataStatus(t, performControlPathRequest(t, api, path, "deferred-confirmation-before-restart",
			strings.NewReader(`{"mode":"full","confirm_full":true}`)), http.StatusAccepted, &result)
		return result
	}
	api := newProcess()
	pending := confirm(api)
	if pending.CurrentRunEffect != "deferred" || pending.CurrentRunMode != "ask" || pending.CurrentRunFullActivation != "" ||
		pending.ExecutionPermission.FullActivation != "active" || read(api).CurrentRunEffect != "deferred" {
		t.Fatalf("genuine pending operation was lost: %+v", pending)
	}
	thread, err := f.store.GetThreadExecutionPermission(t.Context(), threadID)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, applied, err := f.store.ApplyPendingThreadExecutionPermission(t.Context(), run.ID, thread.ID, lease.Lease)
	if err != nil || !applied {
		t.Fatalf("apply confirmed Full: %v", err)
	}
	if _, _, err := f.store.ReleaseRunExecutionLease(t.Context(), lease.Lease); err != nil {
		t.Fatal(err)
	}
	cold := newProcess()
	if got := read(cold); got.ExecutionPermission.FullActivation != "inactive" || got.CurrentRunFullActivation != "inactive" ||
		cold.executionPermissionCapabilities.AllowsSnapshot(snapshot) {
		t.Fatalf("GET recreated prior authority: %+v", got)
	}
	replayed := confirm(cold)
	if !replayed.Replayed || !replayed.CurrentRunSynchronized || replayed.CurrentRunEffect != "applied" || replayed.CurrentRunFullActivation != "active" ||
		replayed.ExecutionPermission.FullActivation != "active" || !cold.executionPermissionCapabilities.RuntimeAuthority.AllowsThreadFullAccess(thread, &snapshot) {
		t.Fatalf("confirmed retry did not bind the exact applied snapshot: %+v", replayed)
	}
	var direct RunExecutionPermissionControlView
	decodeDataStatus(t, performControlPathRequest(t, cold, "/api/v1/runs/"+run.ID+"/execution-permission",
		"independent-run-ask-override", strings.NewReader(`{"mode":"ask"}`)), http.StatusAccepted, &direct)
	if got := read(cold); got.CurrentRunMode != "ask" || got.CurrentRunFullActivation != "" || got.CurrentRunEffect != "" ||
		got.ExecutionPermission.FullActivation != "active" || got.ExecutionPermission.AppliesToCurrentRun ||
		cold.executionPermissionCapabilities.AllowsSnapshot(snapshot) {
		t.Fatalf("independent Ask should revoke only the Run grant: %+v", got)
	}
	after := newProcess()
	stale := confirm(after)
	if !stale.Replayed || stale.CurrentRunMode != "ask" || stale.CurrentRunEffect != "" ||
		stale.ExecutionPermission.FullActivation != "inactive" || after.executionPermissionCapabilities.RuntimeAuthority.AllowsThreadFullAccess(thread, nil) {
		t.Fatalf("stale retry restored an overridden Full selection: %+v", stale)
	}
	// Selecting Full again independently must not make the old receipt
	// applicable to a different Run snapshot with an identical mode.
	if _, err := runs.Pause(t.Context(), run.ID); err != nil {
		t.Fatal(err)
	}
	decodeDataStatus(t, performControlPathRequest(t, after, "/api/v1/runs/"+run.ID+"/execution-permission",
		"independent-run-full-override", strings.NewReader(`{"mode":"full","confirm_full":true}`)), http.StatusAccepted, &direct)
	replacement, err := f.store.GetRunExecutionPermission(t.Context(), run.ID)
	if err != nil || replacement.Mode != domain.RunExecutionPermissionFull || replacement.ID == snapshot.ID {
		t.Fatalf("missing independent Full snapshot: %+v err=%v", replacement, err)
	}
	restarted := newProcess()
	if got := confirm(restarted); !got.Replayed || got.ExecutionPermission.FullActivation != "inactive" || got.CurrentRunFullActivation != "inactive" ||
		restarted.executionPermissionCapabilities.RuntimeAuthority.AllowsThreadFullAccess(thread, nil) ||
		restarted.executionPermissionCapabilities.AllowsSnapshot(replacement) {
		t.Fatalf("same-mode replacement revived a stale Full confirmation: %+v", got)
	}
}
