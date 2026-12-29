package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envAppCommandHistory     = "APP_COMMAND_HISTORY"
	defaultAppCommandHistory = 20
	maxAppCommandLength      = 4096
	maxAppCommandsPerApp     = 50
	appCommandOutputBytes    = 16 << 10
	appCommandOutputHidden   = "output hidden: reading it needs the read:sensitive ability on this app"
)

var appCommandNamePattern = lazyre.New(`^[a-z0-9][a-z0-9-]{0,39}$`)

type appCommandStore interface {
	SaveAppCommand(ctx context.Context, c store.AppCommand) error
	GetAppCommand(ctx context.Context, app, name string) (store.AppCommand, error)
	ListAppCommands(ctx context.Context, app string) ([]store.AppCommand, error)
	DeleteAppCommand(ctx context.Context, app, name string) error
	SaveAppCommandRun(ctx context.Context, r store.AppCommandRun, keep int) error
	ListAppCommandRuns(ctx context.Context, app, name string, limit int) ([]store.AppCommandRun, error)
}

type appCommandResource struct {
	Name       string `json:"name"`
	Command    string `json:"command,omitempty"`
	Confirm    bool   `json:"confirm"`
	RunAbility string `json:"run_ability"`
	CanRun     bool   `json:"can_run"`
}

type appCommandRunResource struct {
	ID         string    `json:"id"`
	Actor      string    `json:"actor,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	ExitCode   int       `json:"exit_code"`
	Output     string    `json:"output"`
	Error      string    `json:"error,omitempty"`
}

type appCommandRequest struct {
	Command    string `json:"command"`
	Confirm    *bool  `json:"confirm"`
	RunAbility string `json:"run_ability"`
}

type appCommandRunRequest struct {
	Confirm string `json:"confirm"`
}

func (rt *Router) appCommandDB(w http.ResponseWriter) (appCommandStore, bool) {
	// ref: aae674ee8b6b
	for _, c := range []any{rt.apps, rt.policies, rt.tokens} {
		if s, ok := c.(appCommandStore); ok {
			return s, true
		}
	}
	writeError(w, http.StatusNotImplemented, "saved commands are not available on this server")
	return nil, false
}

// canRunAppCommand applies the command's own role limit on top of the route's deploy tier.
func (rt *Router) canRunAppCommand(r *http.Request, app, ability string) (bool, error) {
	if ability != AbilityDeploy {
		ability = AbilityRoot
	}
	allowed, _, err := rt.callerAppAccess(r, ability)
	if err != nil {
		return false, fmt.Errorf("resolve command access: %w", err)
	}
	return allowed(app), nil
}

func (rt *Router) handleListAppCommands(w http.ResponseWriter, r *http.Request) {
	db, ok := rt.appCommandDB(w)
	if !ok {
		return
	}
	name := r.PathValue("name")
	list, err := db.ListAppCommands(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: list app commands", err, slog.String("app", name))
		return
	}
	out := []appCommandResource{}
	for _, c := range list {
		can, err := rt.canRunAppCommand(r, name, c.RunAbility)
		if err != nil {
			rt.internalError(w, "api: list app commands: access", err, slog.String("app", name))
			return
		}
		res := appCommandResource{Name: c.Name, Confirm: c.Confirm, RunAbility: c.RunAbility, CanRun: can}
		// The command line may hold values only those who can run it should read.
		if can {
			res.Command = c.Command
		}
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePutAppCommand saves a named command for an app.
func (rt *Router) handlePutAppCommand(w http.ResponseWriter, r *http.Request) {
	db, ok := rt.appCommandDB(w)
	if !ok {
		return
	}
	app, cmdName := r.PathValue("name"), r.PathValue("command")
	if _, ok := rt.loadExecApp(w, r, app); !ok {
		return
	}
	var req appCommandRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if !appCommandNamePattern.MatchString(cmdName) {
		writeError(w, http.StatusBadRequest, "name must be 1 to 40 lowercase letters, digits or dashes")
		return
	}
	if strings.TrimSpace(req.Command) == "" || len(req.Command) > maxAppCommandLength {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("command is required and at most %d characters", maxAppCommandLength))
		return
	}
	ability := req.RunAbility
	if ability == "" {
		ability = AbilityRoot
	}
	if ability != AbilityRoot && ability != AbilityDeploy {
		writeError(w, http.StatusBadRequest, `run_ability must be "root" or "deploy"`)
		return
	}
	list, err := db.ListAppCommands(r.Context(), app)
	if err != nil {
		rt.internalError(w, "api: save app command: list", err, slog.String("app", app))
		return
	}
	exists := false
	for _, c := range list {
		exists = exists || c.Name == cmdName
	}
	if !exists && len(list) >= maxAppCommandsPerApp {
		writeError(w, http.StatusConflict, fmt.Sprintf("an app holds at most %d saved commands", maxAppCommandsPerApp))
		return
	}
	c := store.AppCommand{
		ID: newAppCommandID(), App: app, Name: cmdName, Command: req.Command,
		Confirm: req.Confirm == nil || *req.Confirm, RunAbility: ability, UpdatedAt: time.Now().UTC(),
	}
	if err := db.SaveAppCommand(r.Context(), c); err != nil {
		rt.internalError(w, "api: save app command", err, slog.String("app", app))
		return
	}
	setAuditDetail(w, map[string]string{"command": cmdName, "run_ability": ability})
	writeJSON(w, http.StatusOK, appCommandResource{Name: c.Name, Command: c.Command, Confirm: c.Confirm, RunAbility: ability, CanRun: true})
}

// handleDeleteAppCommand removes a saved command.
func (rt *Router) handleDeleteAppCommand(w http.ResponseWriter, r *http.Request) {
	db, ok := rt.appCommandDB(w)
	if !ok {
		return
	}
	app, cmdName := r.PathValue("name"), r.PathValue("command")
	err := db.DeleteAppCommand(r.Context(), app, cmdName)
	if errors.Is(err, store.ErrAppCommandNotFound) {
		writeError(w, http.StatusNotFound, "command not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete app command", err, slog.String("app", app))
		return
	}
	setAuditDetail(w, map[string]string{"command": cmdName})
	w.WriteHeader(http.StatusNoContent)
}

// commandOutputFor withholds output from callers who may not read secrets: a command can print
// values that masking does not recognize.
func (rt *Router) commandOutputFor(r *http.Request, run store.AppCommandRun) (appCommandRunResource, error) {
	res := toAppCommandRunResource(run)
	if res.Output == "" {
		return res, nil
	}
	allowed, _, err := rt.callerAppAccess(r, AbilityReadSensitive)
	if err != nil {
		return appCommandRunResource{}, fmt.Errorf("resolve command output access: %w", err)
	}
	if !allowed(run.App) {
		res.Output = appCommandOutputHidden
	}
	return res, nil
}

// loadRunnableCommand returns the command when the caller may run it, writing the refusal otherwise.
func (rt *Router) loadRunnableCommand(w http.ResponseWriter, r *http.Request, db appCommandStore) (store.AppCommand, bool) {
	app, cmdName := r.PathValue("name"), r.PathValue("command")
	c, err := db.GetAppCommand(r.Context(), app, cmdName)
	if errors.Is(err, store.ErrAppCommandNotFound) {
		writeError(w, http.StatusNotFound, "command not found")
		return c, false
	}
	if err != nil {
		rt.internalError(w, "api: load app command", err, slog.String("app", app))
		return c, false
	}
	can, err := rt.canRunAppCommand(r, app, c.RunAbility)
	if err != nil {
		rt.internalError(w, "api: load app command: access", err, slog.String("app", app))
		return c, false
	}
	if !can {
		writeError(w, http.StatusForbidden, fmt.Sprintf("running %q needs the %s ability on this app", cmdName, c.RunAbility))
		return c, false
	}
	return c, true
}

// handleRunAppCommand runs a saved command in the app container.
func (rt *Router) handleRunAppCommand(w http.ResponseWriter, r *http.Request) {
	db, ok := rt.appCommandDB(w)
	if !ok {
		return
	}
	if rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "exec is not configured on this control plane")
		return
	}
	c, ok := rt.loadRunnableCommand(w, r, db)
	if !ok {
		return
	}
	svc, ok := rt.loadExecApp(w, r, c.App)
	if !ok || !rt.requireExecAccess(w, svc) {
		return
	}
	var req appCommandRunRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if c.Confirm && req.Confirm != c.Name {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("confirm must equal %q", c.Name))
		return
	}
	nodeRuntime, state, ok := rt.resolveExecContainer(w, r, svc)
	if !ok {
		return
	}
	setAuditDetail(w, map[string]string{"command": c.Name})
	run := store.AppCommandRun{ID: newAppCommandID(), App: c.App, Name: c.Name, Actor: rt.appCommandActor(r), StartedAt: time.Now().UTC()}
	run.ExitCode, run.Output, run.Error = execSavedCommand(r.Context(), nodeRuntime, state.ID, c.Command)
	run.FinishedAt = time.Now().UTC()
	// The command has run, so record it even when the caller has gone away.
	if err := db.SaveAppCommandRun(context.WithoutCancel(r.Context()), run, max(envInt(envAppCommandHistory, defaultAppCommandHistory), 1)); err != nil {
		rt.logger.Error("api: save app command run", slog.String("app", c.App), slog.String("error", err.Error()))
	}
	res, err := rt.commandOutputFor(r, run)
	if err != nil {
		rt.internalError(w, "api: run app command: output access", err, slog.String("app", c.App))
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// execSavedCommand runs command in the container and returns masked output; exit code -1 means it did not finish.
func execSavedCommand(ctx context.Context, rt docker.Runtime, containerID, command string) (exit int, output, failure string) {
	ctx, cancel := context.WithTimeout(ctx, defaultExecTimeout)
	defer cancel()
	rc, err := rt.Exec(ctx, containerID, []string{"sh", "-c", command})
	if err != nil {
		return -1, "", "the command could not be started"
	}
	type outcome struct {
		out *cappedWriter
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		capped := &cappedWriter{limit: appCommandOutputBytes}
		_, readErr := io.Copy(capped, rc)
		done <- outcome{capped, readErr}
	}()
	select {
	case <-ctx.Done():
		_ = rc.Close()
		return -1, "", fmt.Sprintf("timed out after %s", defaultExecTimeout)
	case res := <-done:
		_ = rc.Close()
		output = res.out.buf.String()
		var exitErr *docker.ExecExitError
		switch {
		case res.err == nil:
		case errors.As(res.err, &exitErr):
			exit, output = exitErr.ExitCode, output+exitErr.Stderr
		default:
			exit, failure = -1, "reading the command output failed"
		}
		if len(output) > appCommandOutputBytes {
			output = output[:appCommandOutputBytes]
		}
		return exit, secretmask.RedactText(secretmask.Mask(output)), failure
	}
}

// handleListAppCommandRuns lists recent runs of a saved command.
func (rt *Router) handleListAppCommandRuns(w http.ResponseWriter, r *http.Request) {
	db, ok := rt.appCommandDB(w)
	if !ok {
		return
	}
	c, ok := rt.loadRunnableCommand(w, r, db)
	if !ok {
		return
	}
	runs, err := db.ListAppCommandRuns(r.Context(), c.App, c.Name, max(envInt(envAppCommandHistory, defaultAppCommandHistory), 1))
	if err != nil {
		rt.internalError(w, "api: list app command runs", err, slog.String("app", c.App))
		return
	}
	out := []appCommandRunResource{}
	for _, run := range runs {
		res, err := rt.commandOutputFor(r, run)
		if err != nil {
			rt.internalError(w, "api: list app command runs: output access", err, slog.String("app", c.App))
			return
		}
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, out)
}

func toAppCommandRunResource(r store.AppCommandRun) appCommandRunResource {
	return appCommandRunResource{ID: r.ID, Actor: r.Actor, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt, ExitCode: r.ExitCode, Output: r.Output, Error: r.Error}
}

func (rt *Router) appCommandActor(r *http.Request) string {
	if userID, ok := rt.currentSessionUserID(r); ok {
		return rt.auditActorName(r.Context(), auditActorSession, userID, "")
	}
	if rec, ok := r.Context().Value(tokenIdentityKey{}).(*store.APIToken); ok {
		return rec.Name
	}
	return ""
}

func newAppCommandID() string {
	b := make([]byte, 9)
	_, _ = rand.Read(b) // never fails, per crypto/rand
	return "cmd_" + hex.EncodeToString(b)
}
