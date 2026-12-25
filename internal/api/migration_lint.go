package api

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/dbadvisor/migrationlint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// jsonEscapeFactor is the worst case growth of text inside a JSON string.
const jsonEscapeFactor = 6

type migrationLintRequest struct {
	SQL     string `json:"sql"`
	Dialect string `json:"dialect,omitempty"`
}

type migrationLintResponse struct {
	Dialect   string                  `json:"dialect"`
	Findings  []migrationlint.Finding `json:"findings"`
	Truncated bool                    `json:"truncated"`
	// Mode is the instance's deploy mode: off, warn or block.
	Mode string `json:"mode"`
}

// migrationLintMode reads the mode as a security decision: an unreadable setting is an error.
func (rt *Router) migrationLintMode(ctx context.Context) (string, error) {
	// ref: f3d214a4ea68
	if rt.runtimeSettings == nil {
		return migrationlint.ModeWarn, nil
	}
	mode, err := rt.runtimeSettings.StringChecked(ctx, runtimesettings.KeyMigrationLintMode)
	if err != nil {
		return "", fmt.Errorf("api: read migration check mode: %w", err)
	}
	return mode, nil
}

// lintSlots counts running lint requests per caller.
type lintSlots struct {
	mu      sync.Mutex
	running map[string]int
}

func (s *lintSlots) acquire(key string, limit int) (release func(), ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running[key] >= limit {
		return nil, false
	}
	s.running[key]++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.running[key]--; s.running[key] <= 0 {
			delete(s.running, key)
		}
	}, true
}

var migrationLintSlots = &lintSlots{running: map[string]int{}}

func (rt *Router) lintCallerKey(r *http.Request) string {
	if kind, id, _, err := rt.callerPrincipal(r); err == nil {
		return kind + ":" + id
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (rt *Router) migrationLintLimit(ctx context.Context, key string) int {
	if rt.runtimeSettings == nil {
		return runtimesettings.LimitDefault(key)
	}
	return rt.runtimeSettings.Limit(ctx, key)
}

// handleLintMigration checks migration SQL for risky statements. The SQL is never executed or stored.
func (rt *Router) handleLintMigration(w http.ResponseWriter, r *http.Request) {
	release, ok := migrationLintSlots.acquire(rt.lintCallerKey(r), rt.migrationLintLimit(r.Context(), runtimesettings.KeyMigrationLintConcurrency))
	if !ok {
		writeError(w, http.StatusTooManyRequests, "too many migration checks are already running for this caller")
		return
	}
	defer release()
	limit := rt.migrationLintLimit(r.Context(), runtimesettings.KeyMigrationLintMaxBytes)
	var req migrationLintRequest
	if !decodeReqLimit(w, r, &req, int64(limit)*jsonEscapeFactor+1024) {
		return
	}
	if len(req.SQL) > limit {
		writeError(w, http.StatusRequestEntityTooLarge, "sql is larger than "+runtimesettings.KeyMigrationLintMaxBytes+" allows")
		return
	}
	if strings.TrimSpace(req.SQL) == "" {
		writeError(w, http.StatusBadRequest, "sql is required")
		return
	}
	dialect, err := migrationlint.NormalizeDialect(req.Dialect)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := migrationlint.Lint(req.SQL, dialect, rt.migrationLintLimit(r.Context(), runtimesettings.KeyMigrationLintMaxFindings))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	mode, err := rt.migrationLintMode(r.Context())
	if err != nil {
		rt.logger.Warn("api: migration check mode unreadable", slog.String("error", err.Error()))
		mode = migrationlint.ModeBlock
	}
	writeJSON(w, http.StatusOK, migrationLintResponse{Dialect: dialect, Findings: result.Findings, Truncated: result.Truncated, Mode: mode})
}

// migrationLint checks the app's pre-deploy command; the result is empty when there is nothing to say.
func (rt *Router) migrationLint(ctx context.Context, svc store.DesiredService) migrationlint.Result {
	if svc.Hooks == nil || svc.Hooks.PreDeploy == "" {
		return migrationlint.Result{}
	}
	return migrationlint.LintCommand(svc.Hooks.PreDeploy, rt.migrationLintLimit(ctx, runtimesettings.KeyMigrationLintMaxFindings))
}

// migrationLintNote is the line recorded on a deploy, empty when the check is off or finds nothing.
func (rt *Router) migrationLintNote(ctx context.Context, svc store.DesiredService) string {
	res := rt.migrationLint(ctx, svc)
	if mode, err := rt.migrationLintMode(ctx); err == nil && mode == migrationlint.ModeOff {
		return ""
	}
	return migrationlint.Summary(res)
}

// migrationLintGate vets a new deploy, never a rollback. It returns the note to record, and ok=false
// after writing the refusal: block mode with findings, or findings while the mode cannot be read.
func (rt *Router) migrationLintGate(w http.ResponseWriter, r *http.Request, svc store.DesiredService) (note string, ok bool) {
	note, refusal, err := rt.migrationLintVerdict(r.Context(), svc)
	switch {
	case err != nil:
		rt.logger.Error("api: refused a deploy, migration check mode unreadable", slog.String("name", svc.Name), slog.String("error", err.Error()))
		writeError(w, http.StatusServiceUnavailable, "the migration safety check mode could not be read, so this deploy was refused. "+note)
		return "", false
	case refusal != "":
		writeError(w, http.StatusConflict, refusal)
		return "", false
	}
	return note, true
}

// migrationLintVerdict is migrationLintGate for a deploy with no request. An error means there are findings,
// named by note, and the mode cannot be read; a refusal means block mode.
func (rt *Router) migrationLintVerdict(ctx context.Context, svc store.DesiredService) (note, refusal string, err error) {
	res := rt.migrationLint(ctx, svc)
	if len(res.Findings) == 0 {
		return "", "", nil
	}
	mode, err := rt.migrationLintMode(ctx)
	if err != nil {
		return migrationlint.Summary(res), "", err
	}
	switch mode {
	case migrationlint.ModeOff:
		return "", "", nil
	case migrationlint.ModeBlock:
		return "", "the migration safety check blocked this deploy. " + migrationlint.Report(res), nil
	}
	return migrationlint.Summary(res), "", nil
}
