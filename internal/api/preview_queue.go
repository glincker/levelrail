package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/prpreview"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

type previewQueueEntry struct {
	PRNumber int    `json:"pr_number"`
	Position int    `json:"position"`
	Branch   string `json:"branch"`
	QueuedAt string `json:"queued_at"`
	Reason   string `json:"reason"`
}

// previewQueue is appName's waiting pull requests in start order.
func previewQueue(all []store.PreviewEnvironment, appName string, s store.PreviewAppSettings) []store.PreviewEnvironment {
	// ref: 9d1be8e69d78
	return prpreview.Queue(all, func(p store.PreviewEnvironment) bool {
		return p.AppName == appName && (!p.IsFork || s.AllowForkPreviews)
	})
}

// previewQueueReason is what a waiting pull request is told.
func previewQueueReason(ahead int, why string) string {
	return fmt.Sprintf("Waiting in the preview queue at position %d: %s. It starts when a slot frees.", ahead+1, why)
}

// handlePreviewQueue lists the pull requests waiting for a preview slot.
func (rt *Router) handlePreviewQueue(w http.ResponseWriter, r *http.Request) {
	ctx, name := r.Context(), r.PathValue("name")
	out := []previewQueueEntry{}
	s := rt.previewSettings(ctx, name)
	if s.OnLimit == store.PreviewOnLimitQueue {
		all, err := rt.previewEnvironments.ListPreviewEnvironmentsByApp(ctx, name)
		if err != nil {
			rt.internalError(w, "api: preview queue failed", err, slog.String("name", name))
			return
		}
		for i, p := range previewQueue(all, name, s) {
			out = append(out, previewQueueEntry{PRNumber: p.PRNumber, Position: i + 1, Branch: p.Branch, QueuedAt: p.CreatedAt, Reason: p.StatusReason})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// startQueuedPreviews deploys waiting previews, oldest first, while slots are free.
func (rt *Router) startQueuedPreviews(ctx context.Context) {
	if rt.builder == nil || rt.gitSources == nil {
		return
	}
	all, err := rt.previewEnvironments.ListPreviewEnvironments(ctx)
	if err != nil {
		rt.logger.Warn("api: preview queue: list failed", slog.String("error", err.Error()))
		return
	}
	waiting := prpreview.Queue(all, func(store.PreviewEnvironment) bool { return true })
	blocked := map[string]bool{}
	for _, p := range waiting {
		if blocked[p.AppName] {
			continue
		}
		s := rt.previewSettings(ctx, p.AppName)
		if s.OnLimit != store.PreviewOnLimitQueue || (p.IsFork && !s.AllowForkPreviews) {
			continue
		}
		gs, err := rt.gitSources.GetGitSource(ctx, p.AppName)
		if err != nil || !gs.PreviewEnabled {
			continue
		}
		claimed := rt.claimQueuedPreview(ctx, p, s)
		if claimed == nil {
			// Order holds within an app: a younger pull request never jumps the head of its queue.
			blocked[p.AppName] = true
			continue
		}
		ev := queuedPreviewEvent(*claimed, gs.Branch)
		source := *gs
		rt.previewDeploys.Add(1)
		go func() {
			defer rt.previewDeploys.Done()
			rt.deployPreviewEnvironment(context.WithoutCancel(ctx), claimed.AppName, source, ev, true)
		}()
	}
}

// claimQueuedPreview moves one waiting row to deploying under the admission lock, nil when it cannot start.
func (rt *Router) claimQueuedPreview(ctx context.Context, p store.PreviewEnvironment, s store.PreviewAppSettings) *store.PreviewEnvironment {
	rt.previewAdmitMu.Lock()
	defer rt.previewAdmitMu.Unlock()
	cur, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, p.AppName, p.PRNumber)
	if err != nil || cur.ID != p.ID || cur.Status != store.PreviewStatusLimitReached {
		return nil
	}
	reason, err := rt.admitPreview(ctx, cur.AppName, cur, s)
	if err != nil {
		rt.logger.Warn("api: preview queue: limit check failed", slog.String("error", err.Error()), slog.String("app_name", cur.AppName))
		return nil
	}
	if reason != "" {
		return nil
	}
	cur.Status, cur.StatusReason = store.PreviewStatusDeploying, ""
	cur.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := rt.previewEnvironments.UpdatePreviewEnvironment(ctx, *cur); err != nil {
		rt.logger.Warn("api: preview queue: mark deploying failed", slog.String("error", err.Error()), slog.String("app_name", cur.AppName))
		return nil
	}
	return cur
}

// queuedPreviewEvent rebuilds the pull request event. A fork keeps an empty base repository, so it stays a fork.
func queuedPreviewEvent(p store.PreviewEnvironment, baseRef string) webhook.PullRequestEvent {
	if baseRef == "" {
		baseRef = webhook.DefaultBranch
	}
	ev := webhook.PullRequestEvent{
		Action: webhook.PullRequestSynchronize, Number: p.PRNumber, HeadRef: p.Branch, HeadSHA: p.HeadSHA,
		BaseRef: baseRef, HeadRepoFullName: p.HeadRepo,
	}
	if !p.IsFork {
		if ev.HeadRepoFullName == "" {
			ev.HeadRepoFullName = "same-repository"
		}
		ev.BaseRepoFullName = ev.HeadRepoFullName
	}
	return ev
}
