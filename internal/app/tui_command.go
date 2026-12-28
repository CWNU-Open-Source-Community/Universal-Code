package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/tui"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspace"
)

func (a *App) tuiCommand(ctx context.Context, args []string) error {
	if err := a.ensureStore(); err != nil {
		return err
	}
	fs := newFlagSet("tui", a.errOut)
	sessionID := fs.String("session", "", "session id")
	runID := fs.String("run", "", "run id")
	workspaceName := fs.String("workspace", "", "workspace name")
	title := fs.String("title", "TUI session", "session title")
	route := fs.String("route", "learn", "model route")
	printOnly := fs.Bool("print", false, "print one TUI snapshot and exit")
	if err := fs.Parse(reorderFlags(args, map[string]bool{
		"session":   true,
		"run":       true,
		"workspace": true,
		"title":     true,
		"route":     true,
		"print":     false,
	})); err != nil {
		return err
	}
	if flagWasSet(fs, "session") && flagWasSet(fs, "run") {
		return errors.New("--session and --run cannot be used together")
	}

	if (flagWasSet(fs, "session") && strings.TrimSpace(*sessionID) == "") || (flagWasSet(fs, "run") && strings.TrimSpace(*runID) == "") {
		return errors.New("tui requires a non-empty --session or --run identity")
	}
	if fs.NArg() != 0 {
		return errors.New("usage: universal-code tui [--run <id> | --session <id>] [--workspace <name>] [--print]")
	}

	sessionManager := a.newSessionManager()
	threadTurns := a.newTUIThreadTurns()
	activeCalls := &tuiActiveCallController{supervisor: a.newAgentRunner()}
	toolManager := a.newToolGateway().ToolRuns()
	requestedSessionID := strings.TrimSpace(*sessionID)
	requestedRunID := strings.TrimSpace(*runID)
	if requestedRunID != "" {
		run, err := a.store.GetRun(ctx, requestedRunID)
		if err != nil {
			return err
		}
		if strings.TrimSpace(run.SessionID) == "" {
			return errors.New("selected Run has no attached Session")
		}
		requestedSessionID = run.SessionID
	}
	if requestedSessionID != "" {
		sess, err := a.store.GetSession(ctx, requestedSessionID)
		if err != nil {
			return err
		}
		// Resuming an existing object is a read of its binding. Never create
		// a workspace for an optional scope assertion or silently ignore it.
		if flagWasSet(fs, "workspace") {
			name := strings.TrimSpace(*workspaceName)
			if name == "" {
				return errors.New("tui --workspace requires a non-empty workspace name")
			}
			rec, err := workspace.LookupByName(ctx, a.store, name)
			if err != nil {
				return err
			}
			if rec.ID != sess.WorkspaceID {
				return errors.New("selected TUI session does not belong to the requested workspace")
			}
		}
		model, err := tui.NewModel(ctx, sess, sessionManager, toolManager, a.store)
		if err != nil {
			return err
		}
		model.WithActiveCallController(activeCalls)
		model.WithThreadTurnSubmitter(threadTurns)
		if requestedRunID != "" {
			projection, found := model.CurrentRunProjection()
			if !found || projection.RunID != requestedRunID {
				return errors.New("selected Run did not resolve to the expected TUI projection")
			}
		}
		if *printOnly {
			fmt.Fprintln(a.out, model.Snapshot())
			return nil
		}
		if !isInteractive() {
			return errors.New("tui requires an interactive terminal; use --print for a snapshot")
		}
		return tui.Run(model)
	}

	workspaceID := ""
	if strings.TrimSpace(*workspaceName) != "" {
		mgr := workspace.NewManager(a.home, a.store)
		rec, err := mgr.Ensure(ctx, *workspaceName)
		if err != nil {
			return err
		}
		workspaceID = rec.ID
	}

	if *printOnly {
		sess, err := sessionManager.Create(ctx, workspaceID, *title, *route)
		if err != nil {
			return err
		}
		model, err := tui.NewModel(ctx, sess, sessionManager, toolManager, a.store)
		if err != nil {
			return err
		}
		model.WithActiveCallController(activeCalls)
		model.WithThreadTurnSubmitter(threadTurns)
		fmt.Fprintln(a.out, model.Snapshot())
		return nil
	}

	picker, err := tui.NewPicker(ctx, sessionManager, toolManager, workspaceID, *title, *route, a.store)
	if err != nil {
		return err
	}
	picker.WithActiveCallController(activeCalls)
	picker.WithThreadTurnSubmitter(threadTurns)
	if !isInteractive() {
		fmt.Fprintln(a.out, picker.Snapshot())
		return nil
	}
	return tui.RunPicker(picker)
}

type tuiActiveCallController struct {
	supervisor *application.AgentRunner
}

func (c *tuiActiveCallController) ActiveCallForSession(sessionID string) (application.ActiveCallInfo, bool) {
	if c == nil || c.supervisor == nil {
		return application.ActiveCallInfo{}, false
	}
	return c.supervisor.ActiveCallForSession(sessionID)
}

func (c *tuiActiveCallController) SubscribeActiveCall(runID string) (tui.ActiveCallSubscription, error) {
	if c == nil || c.supervisor == nil {
		return nil, errors.New("active call controller is unavailable")
	}
	return c.supervisor.SubscribeActiveCall(runID)
}

func (c *tuiActiveCallController) CancelActiveCall(ctx context.Context, request application.ActiveCallCancelRequest) (application.ActiveCallCancelResult, error) {
	if c == nil || c.supervisor == nil {
		return application.ActiveCallCancelResult{}, errors.New("active call controller is unavailable")
	}
	return c.supervisor.CancelActiveCall(ctx, request)
}

func isInteractive() bool {
	return os.Getenv("CI") == ""
}
