package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/eventhook"
	"github.com/glincker/levelrail/internal/gitwriteback"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	iacEventDriftDetected = "iac.drift_detected"
	iacEventDriftCleared  = "iac.drift_cleared"

	iacDriftStartDelay = 2 * time.Minute
	iacDriftIdleWait   = time.Minute
	iacDriftStatusMax  = 140
)

// iacTargetStore is the optional store surface behind the scheduled drift check.
type iacTargetStore interface {
	SetIaCExportTarget(ctx context.Context, t store.IaCExportTarget) error
	ListIaCExportTargets(ctx context.Context) ([]store.IaCExportTarget, error)
	SetIaCDriftResult(ctx context.Context, app, state, headSHA string, at time.Time) error
}

func (rt *Router) iacTargets() iacTargetStore {
	// ref: 2f1c2079e3b1
	s, _ := rt.apps.(iacTargetStore)
	return s
}

// recordIaCExportTarget remembers where an app was exported so the scheduled check can compare it.
func (rt *Router) recordIaCExportTarget(ctx context.Context, app string, b iacGitExportBody) {
	ts := rt.iacTargets()
	if ts == nil {
		return
	}
	if err := ts.SetIaCExportTarget(ctx, store.IaCExportTarget{App: app, Repo: strings.TrimSpace(b.Repo), Path: b.Path, Base: b.Base}); err != nil {
		rt.logger.Warn("api: iac drift: record export target failed", slog.String("error", err.Error()))
	}
}

// iacDriftInterval is the check cadence; 0 keeps the loop idle.
func (rt *Router) iacDriftInterval(ctx context.Context) time.Duration {
	if rt.runtimeSettings == nil {
		return 0
	}
	return time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyIaCDriftIntervalSecs)) * time.Second
}

// StartIaCDriftCheck runs the read only drift check of exported apps. It
// applies nothing and stays idle while the interval setting is 0.
func (rt *Router) StartIaCDriftCheck(ctx context.Context) {
	if rt.iacTargets() == nil {
		return
	}
	go func() {
		wait := iacDriftStartDelay
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			every := rt.iacDriftInterval(ctx)
			if every <= 0 {
				wait = iacDriftIdleWait
				continue
			}
			rt.CheckIaCDrift(ctx)
			wait = every
		}
	}()
}

// iacDriftDoer reads live state with its own short lived read token.
func (rt *Router) iacDriftDoer(ctx context.Context) (iac.Doer, error) {
	raw, err := rt.readToken(ctx, &rt.iacDrift, iacDriftTokenName)
	if err != nil {
		return nil, err
	}
	orig, err := http.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
	if err != nil {
		return nil, err
	}
	orig.Header.Set("Authorization", "Bearer "+raw)
	orig.RemoteAddr = "127.0.0.1:0"
	return &loopbackDoer{h: rt.loopbackHandler(), orig: orig}, nil
}

// CheckIaCDrift runs one pass over every recorded export target.
func (rt *Router) CheckIaCDrift(ctx context.Context) {
	ts := rt.iacTargets()
	if ts == nil {
		return
	}
	targets, err := ts.ListIaCExportTargets(ctx)
	if err != nil || len(targets) == 0 {
		if err != nil {
			rt.logger.Warn("api: iac drift: list targets failed", slog.String("error", err.Error()))
		}
		return
	}
	doer, err := rt.iacDriftDoer(ctx)
	if err != nil {
		rt.logger.Warn("api: iac drift: read access failed", slog.String("error", err.Error()))
		return
	}
	for _, t := range targets {
		if ctx.Err() != nil {
			return
		}
		rt.checkIaCTarget(ctx, ts, doer, t)
	}
}

func iacDrifted(state string) bool { return state == "differs" || state == "missing" }

func (rt *Router) checkIaCTarget(ctx context.Context, ts iacTargetStore, doer iac.Doer, t store.IaCExportTarget) {
	owner, name, ok := strings.Cut(t.Repo, "/")
	if !ok {
		return
	}
	// The check reads through the GitHub App, which serves instance level sources only.
	if !rt.storedGitSourceAppAuth(ctx, t.App) {
		return
	}
	repo := gitwriteback.Repo{Owner: owner, Name: name}
	prov, tok, err := rt.connectWriteback(ctx, owner, name, false)
	if err != nil {
		return
	}
	file, err := prov.GetFile(ctx, tok, repo, t.Base, t.Path)
	missing := errors.Is(err, gitwriteback.ErrNotFound)
	if err != nil && !missing {
		return
	}
	d := iacGitDriftWith(ctx, doer, func(o iac.Options) iac.Options { o.BelowRoot = true; return o }, file.Content, t.Path, missing)
	if d.State == "unreadable" {
		return
	}
	head, herr := prov.HeadCommit(ctx, tok, repo, t.Base)
	if herr != nil {
		head = ""
	}
	// A status is per commit, so a new head re-posts the standing verdict.
	if iacDrifted(d.State) || iacDrifted(t.State) {
		if head != "" && (d.State != t.State || head != t.HeadSHA) {
			rt.postIaCDriftStatus(ctx, t, head, d)
		}
	}
	if d.State != t.State {
		rt.emitIaCDriftEvent(t, d)
	}
	if err := ts.SetIaCDriftResult(ctx, t.App, d.State, head, time.Now()); err != nil {
		rt.logger.Warn("api: iac drift: save result failed", slog.String("error", err.Error()))
	}
}

// iacDriftDescription carries counts only, never a file or live value.
func iacDriftDescription(d iacGitDrift) string {
	switch d.State {
	case "missing":
		return "file missing in repository"
	case "differs":
		if d.Summary != nil {
			return fmt.Sprintf("live differs: %d to create, %d to update, %d to delete", d.Summary.Create, d.Summary.Update, d.Summary.Delete)
		}
		return "live differs from repository"
	}
	return "repository matches live"
}

func (rt *Router) postIaCDriftStatus(ctx context.Context, t store.IaCExportTarget, sha string, d iacGitDrift) {
	if !gitStatusEnabled() || rt.gitSources == nil {
		return
	}
	f, err := rt.resolveForge(ctx, &store.GitSource{RepoURL: "https://github.com/" + t.Repo, AppAuth: true})
	if err != nil {
		return
	}
	state := pipeline.ReportSuccess
	if iacDrifted(d.State) {
		state = pipeline.ReportFailure
	}
	target := rt.dashboardLink(ctx, "/apps/"+t.App)
	if err := f.postStatus(ctx, sha, state, target, truncateStatusDescription(iacDriftDescription(d), iacDriftStatusMax), "levelrail/iac-drift/"+t.App); err != nil {
		rt.logger.Warn("api: iac drift: post status failed", slog.String("error", describeForgeError(err)))
	}
}

// emitIaCDriftEvent names the app, repository and counts, never a value.
func (rt *Router) emitIaCDriftEvent(t store.IaCExportTarget, d iacGitDrift) {
	if rt.eventWebhooks == nil {
		return
	}
	typ := iacEventDriftCleared
	if iacDrifted(d.State) {
		typ = iacEventDriftDetected
	} else if !iacDrifted(t.State) {
		return
	}
	data := map[string]any{"app": t.App, "repo": t.Repo, "path": t.Path, "state": d.State}
	if d.Summary != nil {
		data["counts"] = map[string]int{"create": d.Summary.Create, "update": d.Summary.Update, "delete": d.Summary.Delete}
	}
	rt.eventWebhooks.Emit(eventhook.Event{Type: typ, Data: data})
}
