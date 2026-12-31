package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

const (
	minDeployLogQuery      = 2
	maxDeployLogQuery      = 200
	maxDeployLogSearchLine = 2000
)

// deployLogSearcher narrows a search to the attempts with a stored line that may match.
type deployLogSearcher interface {
	SearchDeployLogAttempts(ctx context.Context, attemptIDs []string, query string) (map[string]bool, error)
}

type deployLogMatch struct {
	DeployID  string    `json:"deploy_id"`
	Status    string    `json:"status"`
	StartedAt time.Time `json:"started_at"`
	Stream    string    `json:"stream"`
	Line      int       `json:"line"`
	Text      string    `json:"text"`
}

type deployLogSearchResponse struct {
	App      string           `json:"app"`
	Query    string           `json:"query"`
	Searched int              `json:"searched"`
	Matches  []deployLogMatch `json:"matches"`
	// Truncated means the match or time cap cut the search short.
	Truncated bool `json:"truncated"`
}

// handleDeployLogSearch searches the persisted logs of one app's newest deploys. Lines are matched
// after masking, so a masked value cannot be found or probed.
func (rt *Router) handleDeployLogSearch(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if n := utf8.RuneCountInString(query); n < minDeployLogQuery || n > maxDeployLogQuery {
		writeError(w, http.StatusBadRequest, "q must be between 2 and 200 characters")
		return
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: search deploy logs: load app failed", err, slog.String("name", name))
		return
	}
	searcher, canSearch := rt.deployLogStore.(deployLogSearcher)
	pager, canPage := rt.deployAttempts.(deployAttemptPager)
	if !canSearch || !canPage {
		writeError(w, http.StatusNotImplemented, "deploy log search is not configured on this control plane")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyDeployLogSearchTimeout))
	defer cancel()

	attempts, err := pager.ListDeployAttemptsPage(ctx, name, nil, rt.runtimeSettings.Limit(ctx, runtimesettings.KeyDeployLogSearchAttempts))
	if err != nil {
		rt.internalError(w, "api: search deploy logs: list attempts failed", err, slog.String("name", name))
		return
	}
	ids := make([]string, 0, len(attempts))
	for _, a := range attempts {
		ids = append(ids, a.ID)
	}
	out := deployLogSearchResponse{App: name, Query: query, Searched: len(ids), Matches: []deployLogMatch{}}
	hits, err := searcher.SearchDeployLogAttempts(ctx, ids, query)
	if err != nil {
		if ctx.Err() == nil {
			rt.internalError(w, "api: search deploy logs failed", err, slog.String("name", name))
			return
		}
		out.Truncated = true
		writeJSON(w, http.StatusOK, out)
		return
	}
	env := secretmask.New()
	for _, v := range svc.Env {
		env.Add(v)
	}
	limit := rt.runtimeSettings.Limit(ctx, runtimesettings.KeyDeployLogSearchMatches)
	needle := strings.ToLower(query)
	for _, a := range attempts {
		if !hits[a.ID] {
			continue
		}
		lines, err := rt.maskedDeployLines(ctx, a.ID, env)
		if err != nil {
			if ctx.Err() == nil {
				rt.internalError(w, "api: search deploy logs: read log failed", err, slog.String("deploy_id", a.ID))
				return
			}
			out.Truncated = true
			break
		}
		for i, l := range lines {
			if !strings.Contains(strings.ToLower(l.Text), needle) {
				continue
			}
			if len(out.Matches) >= limit {
				out.Truncated = true
				break
			}
			out.Matches = append(out.Matches, deployLogMatch{
				DeployID: a.ID, Status: a.Status, StartedAt: a.StartedAt,
				Stream: l.Stream, Line: i + 1, Text: strings.ToValidUTF8(l.Text[:min(len(l.Text), maxDeployLogSearchLine)], ""),
			})
		}
		if out.Truncated {
			break
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// maskedDeployLines masks one persisted log with the shared registry and the app's env values,
// carrying lines so a multi-line value split across rows is masked too.
func (rt *Router) maskedDeployLines(ctx context.Context, attemptID string, env *secretmask.Registry) ([]secretmask.Line, error) {
	entries, err := rt.deployLogStore.QueryDeployLog(ctx, attemptID)
	if err != nil {
		return nil, err
	}
	shared, own := secretmask.NewLineCarry(), secretmask.NewLineCarryFor(env)
	out := make([]secretmask.Line, 0, len(entries))
	pass := func(lines []secretmask.Line) {
		for _, l := range lines {
			out = append(out, own.Push(l.Stream, l.Text)...)
		}
	}
	for _, e := range entries {
		pass(shared.Push(e.Stream, stripLogEscapes(e.Message)))
	}
	pass(shared.Flush())
	return append(out, own.Flush()...), nil
}
