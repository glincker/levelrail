package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/ticker"
)

// shippedCommentStore is satisfied by *store.DB.
type shippedCommentStore interface {
	SaveShippedComment(ctx context.Context, c store.ShippedComment) error
	GetShippedComment(ctx context.Context, app string) (*store.ShippedComment, error)
	ListShippedCommentApps(ctx context.Context) ([]string, error)
	DeleteShippedComment(ctx context.Context, app string) error
}

type shippedCommentResource struct {
	Enabled bool `json:"enabled"`
}

func (rt *Router) shippedComments(w http.ResponseWriter) (shippedCommentStore, bool) {
	// ref: 9c55b822823b
	s, ok := rt.gitSources.(shippedCommentStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "shipped comments are not configured on this control plane")
	}
	return s, ok
}

// handleGetShippedComments reports whether merged pull requests are told when they go live.
func (rt *Router) handleGetShippedComments(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.shippedComments(w)
	if !ok {
		return
	}
	c, err := s.GetShippedComment(r.Context(), r.PathValue("name"))
	if err != nil {
		rt.internalError(w, "api: get shipped comments", err)
		return
	}
	writeJSON(w, http.StatusOK, shippedCommentResource{Enabled: c != nil})
}

// handlePutShippedComments turns the comments on or off; off by default.
func (rt *Router) handlePutShippedComments(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.shippedComments(w)
	if !ok {
		return
	}
	name := r.PathValue("name")
	req, ok := decodeJSON[shippedCommentResource](w, r, 1<<10)
	if !ok {
		return
	}
	if !req.Enabled {
		if err := s.DeleteShippedComment(r.Context(), name); err != nil {
			rt.internalError(w, "api: disable shipped comments", err)
			return
		}
		writeJSON(w, http.StatusOK, req)
		return
	}
	if _, err := rt.gitSources.GetGitSource(r.Context(), name); errors.Is(err, store.ErrGitSourceNotFound) {
		writeError(w, http.StatusConflict, "connect a git repository to this app first")
		return
	} else if err != nil {
		rt.internalError(w, "api: enable shipped comments: git source", err)
		return
	}
	current, err := s.GetShippedComment(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: enable shipped comments", err)
		return
	}
	if current == nil {
		// Start from what is live now, so nothing already shipped gets a comment.
		c := store.ShippedComment{AppName: name}
		live, err := rt.liveDeployment(r.Context(), name)
		if err != nil {
			rt.internalError(w, "api: enable shipped comments: live release", err)
			return
		}
		if live != nil {
			c.LastDeployID = live.Attempt.ID
		}
		if err := s.SaveShippedComment(r.Context(), c); err != nil {
			rt.internalError(w, "api: enable shipped comments", err)
			return
		}
	}
	writeJSON(w, http.StatusOK, req)
}

func (rt *Router) liveDeployment(ctx context.Context, app string) (*store.Deployment, error) {
	ds, ok := rt.deployAttempts.(deploymentStore)
	if !ok {
		return nil, errNoDeploymentStore
	}
	rows, _, err := ds.ListDeployments(ctx, store.DeploymentFilter{App: app, Live: true, Limit: 1})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

// RunShippedComments announces healthy production releases until ctx is done.
func (rt *Router) RunShippedComments(ctx context.Context, interval time.Duration) error {
	t := time.NewTicker(ticker.Safe(interval, ticker.DefaultInterval))
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			if err := rt.tickShippedComments(ctx); err != nil {
				rt.logger.Warn("api: shipped comments tick had errors", slog.String("error", err.Error()))
			}
		}
	}
}

func (rt *Router) tickShippedComments(ctx context.Context) error {
	s, ok := rt.gitSources.(shippedCommentStore)
	if !ok {
		return nil
	}
	apps, err := s.ListShippedCommentApps(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, app := range apps {
		if err := rt.announceShipped(ctx, s, app); err != nil {
			errs = append(errs, fmt.Errorf("app %q: %w", app, err))
		}
	}
	return errors.Join(errs...)
}

func (rt *Router) announceShipped(ctx context.Context, s shippedCommentStore, app string) error {
	state, err := s.GetShippedComment(ctx, app)
	if err != nil || state == nil {
		return err
	}
	live, err := rt.liveDeployment(ctx, app)
	if err != nil || live == nil || live.Attempt.ID == state.LastDeployID {
		return err
	}
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if errors.Is(err, store.ErrServiceNotFound) {
		return s.DeleteShippedComment(ctx, app)
	}
	if err != nil {
		return err
	}
	if production, err := rt.isProductionService(ctx, *svc); err != nil || !production {
		return err
	}
	conds, err := rt.deploys.GetConditionsForControllers(ctx, []string{applicationControllerName(app)})
	if err != nil {
		return err
	}
	// Wait for a later tick until the release is healthy.
	if summarizeAppConditions(conds[applicationControllerName(app)]).Label != "Healthy" {
		return nil
	}
	gs, err := rt.gitSources.GetGitSource(ctx, app)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	f, err := rt.resolveForge(ctx, gs)
	if err != nil {
		return nil //nolint:nilerr // no connected forge: nothing to comment on
	}
	rolledBack := live.Trigger == store.DeploymentTriggerRollback
	numbers := state.LastNumbers
	next := store.ShippedComment{AppName: app, LastDeployID: live.Attempt.ID}
	if !rolledBack {
		numbers = deploy.ShippedRefs(f.kind == forgeGitLab, rt.shippedMessages(ctx, f, state.LastDeployID, live.Attempt))
		next.LastNumbers = numbers
	}
	// Saved first: a failed post is logged, never repeated on every tick.
	if err := s.SaveShippedComment(ctx, next); err != nil {
		return err
	}
	if len(numbers) == 0 {
		return nil
	}
	target, ok := rt.prCommandForgeFor(ctx, app, *gs, f.kind)
	if !ok {
		return nil
	}
	body := deploy.ShippedBody(app, live.Attempt.CommitSHA, rolledBack)
	var errs []error
	for _, n := range numbers {
		if err := target.reply(ctx, n, body); err != nil {
			errs = append(errs, fmt.Errorf("comment on #%d: %s", n, describeForgeError(err)))
		}
	}
	return errors.Join(errs...)
}

// isProductionService: a protected or production named environment, or an app in no environment.
func (rt *Router) isProductionService(ctx context.Context, svc store.DesiredService) (bool, error) {
	if svc.EnvironmentID == "" {
		return true, nil
	}
	env, err := rt.environments.GetEnvironment(ctx, svc.EnvironmentID)
	if errors.Is(err, store.ErrEnvironmentNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	name := strings.ToLower(env.Name)
	return env.Protected || name == "production" || name == "prod", nil
}

type commitRangeClient interface {
	CommitsBetween(ctx context.Context, instanceURL, token, owner, repo, base, head string) ([]githubapp.ReleaseCommit, int, bool, error)
}

// shippedMessages is every commit message since the last announced deploy (GitHub only),
// else the deployed commit's own.
func (rt *Router) shippedMessages(ctx context.Context, f *forge, lastDeployID string, live store.DeployAttempt) string {
	client, ok := f.github.(commitRangeClient)
	owner, repo, split := strings.Cut(f.repo, "/")
	if !ok || !split || f.kind != forgeGitHub || lastDeployID == "" || live.CommitSHA == "" {
		return live.CommitMessage
	}
	last, err := rt.deployAttempts.GetDeployAttempt(ctx, lastDeployID)
	if err != nil || last == nil || last.CommitSHA == "" || last.CommitSHA == live.CommitSHA {
		return live.CommitMessage
	}
	commits, _, found, err := client.CommitsBetween(ctx, f.instanceURL, f.token, owner, repo, last.CommitSHA, live.CommitSHA)
	if err != nil {
		rt.logger.Warn("api: shipped comments: list commits failed", slog.String("app", live.ServiceName), slog.String("error", err.Error()))
	}
	if err != nil || !found {
		return live.CommitMessage
	}
	messages := []string{live.CommitMessage}
	for _, c := range commits {
		messages = append(messages, c.Message)
	}
	return strings.Join(messages, "\n\n")
}
