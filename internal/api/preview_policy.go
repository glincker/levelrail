package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/prpreview"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

// PreviewLimits caps simultaneous live preview environments. Zero means
// unlimited for that scope.
type PreviewLimits struct {
	MaxPerApp int
	MaxTotal  int
}

// WithPreviewLimits sets the per-app and global preview caps
// (cmd/levelrail reads APP_PREVIEW_ENV_MAX_PER_APP and APP_PREVIEW_ENV_MAX_TOTAL).
func WithPreviewLimits(l PreviewLimits) Option {
	return func(rt *Router) { rt.previewLimits = l }
}

type previewEviction struct {
	victim store.PreviewEnvironment
	reason string
}

// selectEvictions returns the oldest live previews to remove so one more
// preview for appName fits under l. selfID is excluded from the counts.
func selectEvictions(all []store.PreviewEnvironment, appName, selfID string, l PreviewLimits) []previewEviction {
	live := make([]store.PreviewEnvironment, 0, len(all))
	for _, p := range all {
		if p.ID != selfID && p.Occupies() {
			live = append(live, p)
		}
	}
	sort.SliceStable(live, func(i, j int) bool {
		if live[i].CreatedAt != live[j].CreatedAt {
			return live[i].CreatedAt < live[j].CreatedAt
		}
		return live[i].ID < live[j].ID
	})

	var out []previewEviction
	evicted := map[string]bool{}
	if l.MaxPerApp > 0 {
		var mine []store.PreviewEnvironment
		for _, p := range live {
			if p.AppName == appName {
				mine = append(mine, p)
			}
		}
		for len(mine) >= l.MaxPerApp {
			out = append(out, previewEviction{victim: mine[0], reason: fmt.Sprintf("this app already has %d previews (limit %d)", len(mine), l.MaxPerApp)})
			evicted[mine[0].ID] = true
			mine = mine[1:]
		}
	}
	if l.MaxTotal > 0 {
		var rest []store.PreviewEnvironment
		for _, p := range live {
			if !evicted[p.ID] {
				rest = append(rest, p)
			}
		}
		for len(rest) >= l.MaxTotal {
			out = append(out, previewEviction{victim: rest[0], reason: fmt.Sprintf("the platform already has %d previews (limit %d)", len(rest), l.MaxTotal)})
			rest = rest[1:]
		}
	}
	return out
}

// admitPreview makes room for one more live preview. It returns a reason
// when the app's policy is reject and the cap is full; otherwise it evicts
// the oldest previews and returns "". Callers hold previewAdmitMu.
func (rt *Router) admitPreview(ctx context.Context, appName string, existing *store.PreviewEnvironment, settings store.PreviewAppSettings) (string, error) {
	if existing != nil && existing.Occupies() {
		return "", nil
	}
	if reason, err := rt.previewQuotaReason(ctx, appName); err != nil {
		return "", fmt.Errorf("check preview quota: %w", err)
	} else if reason != "" {
		if settings.OnLimit == store.PreviewOnLimitQueue {
			return previewQueueReason(0, reason), nil
		}
		return reason, nil
	}
	limits := rt.previewLimitsLive(ctx, settings)
	budget := rt.previewBudget(ctx)
	if limits.MaxPerApp <= 0 && limits.MaxTotal <= 0 && budget == (prpreview.Cost{}) {
		return "", nil
	}
	all, err := rt.previewEnvironments.ListPreviewEnvironments(ctx)
	if err != nil {
		return "", fmt.Errorf("list previews for limit check: %w", err)
	}
	selfID := ""
	if existing != nil {
		selfID = existing.ID
	}
	plan := selectEvictions(all, appName, selfID, limits)
	queued := settings.OnLimit == store.PreviewOnLimitQueue && !previewNoEvict(ctx)
	ahead := 0
	if queued {
		ahead = prpreview.Ahead(previewQueue(all, appName, settings), existing)
	}
	over, err := rt.previewBudgetReason(ctx, budget, all, appName, selfID, plan)
	if err != nil {
		return "", fmt.Errorf("check preview budget: %w", err)
	}
	if over != "" {
		if queued {
			return previewQueueReason(ahead, over), nil
		}
		return "Preview held: " + over + ".", nil
	}
	if len(plan) == 0 {
		if ahead > 0 {
			return previewQueueReason(ahead, "earlier pull requests are waiting"), nil
		}
		return "", nil
	}
	if queued {
		return previewQueueReason(ahead, plan[0].reason), nil
	}
	if settings.OnLimit == store.PreviewOnLimitReject || previewNoEvict(ctx) {
		return "Preview limit reached: " + plan[0].reason + ".", nil
	}
	for _, ev := range plan {
		status, msg := rt.teardownIdlePreviewRecord(ctx, ev.victim, "Evicted to make room for a newer preview: "+ev.reason+".")
		rt.logger.Info("api: evicted oldest preview at the limit",
			slog.String("app_name", ev.victim.AppName), slog.Int("pr_number", ev.victim.PRNumber),
			slog.Int("teardown_status", status), slog.String("teardown_message", msg))
		if status != http.StatusOK {
			return "Preview limit reached and the oldest preview could not be removed to make room.", nil
		}
	}
	return "", nil
}

// previewLimitsFor is the platform caps with the app's own per-app cap
// applied when it set one.
func (rt *Router) previewLimitsFor(s store.PreviewAppSettings) PreviewLimits {
	l := rt.previewLimits
	if s.MaxPreviews > 0 {
		l.MaxPerApp = s.MaxPreviews
	}
	return l
}

func (rt *Router) previewSettings(ctx context.Context, appName string) store.PreviewAppSettings {
	s, err := rt.previewEnvironments.GetPreviewAppSettings(ctx, appName)
	if err != nil {
		rt.logger.Error("api: load preview settings failed, using defaults", slog.String("error", err.Error()), slog.String("app_name", appName))
		return store.DefaultPreviewAppSettings(appName)
	}
	return s
}

// previewTTLFor is appName's effective TTL: its own override in hours, else
// the control plane default.
func (rt *Router) previewTTLFor(s store.PreviewAppSettings) time.Duration {
	if s.TTLHours > 0 {
		return time.Duration(s.TTLHours) * time.Hour
	}
	return rt.effectivePreviewTTL()
}

// upsertPreviewRow saves next as a new row, or merges it into existing.
func (rt *Router) upsertPreviewRow(ctx context.Context, existing *store.PreviewEnvironment, next store.PreviewEnvironment) (*store.PreviewEnvironment, error) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if existing == nil {
		id, err := store.NewPreviewEnvironmentID()
		if err != nil {
			return nil, fmt.Errorf("mint preview id: %w", err)
		}
		next.ID, next.CreatedAt, next.UpdatedAt = id, now, now
		if err := rt.previewEnvironments.SavePreviewEnvironment(ctx, next); err != nil {
			return nil, fmt.Errorf("save preview: %w", err)
		}
		return &next, nil
	}
	merged := *existing
	merged.Branch, merged.HeadSHA, merged.Status, merged.StatusReason = next.Branch, next.HeadSHA, next.Status, next.StatusReason
	merged.IsFork, merged.HeadRepo, merged.UpdatedAt = next.IsFork, next.HeadRepo, now
	if err := rt.previewEnvironments.UpdatePreviewEnvironment(ctx, merged); err != nil {
		return nil, fmt.Errorf("update preview: %w", err)
	}
	return &merged, nil
}

// beginPreview runs the gates that decide whether a pull request event may
// deploy: fork approval, then the concurrency cap. On success it returns the
// row already marked deploying. When gated it returns done=true with the
// webhook response to send.
func (rt *Router) beginPreview(ctx context.Context, appName string, gs store.GitSource, ev webhook.PullRequestEvent, approved bool) (preview *store.PreviewEnvironment, done bool, status int, message string) {
	var posts []func()
	preview, done, status, message = rt.admitPreviewEvent(ctx, appName, gs, ev, approved, &posts)
	// Git host calls run after previewAdmitMu is free; the caller's deploy lock keeps their order.
	for _, post := range posts {
		post()
	}
	return preview, done, status, message
}

// admitPreviewEvent is beginPreview's locked section. It queues provider calls on posts.
func (rt *Router) admitPreviewEvent(ctx context.Context, appName string, gs store.GitSource, ev webhook.PullRequestEvent, approved bool, posts *[]func()) (preview *store.PreviewEnvironment, done bool, status int, message string) {
	rt.previewAdmitMu.Lock()
	defer rt.previewAdmitMu.Unlock()

	previewName := previewAppName(appName, ev.Number)
	existing, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, appName, ev.Number)
	if errors.Is(err, store.ErrPreviewEnvironmentNotFound) {
		existing = nil
	} else if err != nil {
		rt.logger.Error("api: pull request webhook: load preview failed", slog.String("error", err.Error()), slog.String("app_name", appName), slog.Int("pr_number", ev.Number))
		return nil, true, http.StatusInternalServerError, "internal error\n"
	}
	// A new preview must not land on a compose stack's name and join its records.
	if existing == nil {
		taken, terr := rt.stackNameTaken(ctx, previewName)
		if terr != nil {
			rt.logger.Error("api: pull request webhook: check preview name failed", slog.String("error", terr.Error()), slog.String("preview", previewName))
			return nil, true, http.StatusInternalServerError, "internal error\n"
		}
		if taken {
			return nil, true, http.StatusConflict, fmt.Sprintf("refused: preview name %q is already an app\n", previewName)
		}
		if taken, terr = rt.previewNameHeld(ctx, previewName); terr != nil {
			rt.logger.Error("api: pull request webhook: check preview name failed", slog.String("error", terr.Error()), slog.String("preview", previewName))
			return nil, true, http.StatusInternalServerError, "internal error\n"
		}
		if taken {
			return nil, true, http.StatusConflict, fmt.Sprintf("refused: preview name %q is already an app\n", previewName)
		}
	} else if foreign, _, ferr := rt.previewNameIsForeign(ctx, *existing); ferr != nil {
		rt.logger.Error("api: pull request webhook: check preview name failed", slog.String("error", ferr.Error()), slog.String("preview", previewName))
		return nil, true, http.StatusInternalServerError, "internal error\n"
	} else if foreign {
		return nil, true, http.StatusConflict, fmt.Sprintf("refused: preview name %q is already an app\n", previewName)
	}

	if rt.stalePreviewUpdate(ctx, existing, previewName, ev) {
		return nil, true, http.StatusOK, fmt.Sprintf("ignored: a newer update of pull request #%d was already handled\n", ev.Number)
	}

	settings := rt.previewSettings(ctx, appName)
	if len(gs.Services) > 0 {
		keys := make([]string, 0, len(gs.Services))
		for k := range withoutExcludedServices(gs.Services, settings.ExcludeServices) {
			keys = append(keys, k)
		}
		release, aerr := rt.lockAdmitPreviewServices(ctx, previewName, keys)
		if aerr != nil {
			return nil, true, http.StatusConflict, "refused: " + aerr.Error() + "\n"
		}
		release()
	}
	base := store.PreviewEnvironment{
		AppName: appName, PRNumber: ev.Number, PreviewAppID: previewName, Branch: ev.HeadRef, HeadSHA: ev.HeadSHA,
		Status: store.PreviewStatusDeploying, IsFork: ev.IsFork(), HeadRepo: ev.HeadRepoFullName,
	}

	if approved && (existing == nil || existing.Status != store.PreviewStatusDeploying || existing.HeadSHA != ev.HeadSHA) {
		return nil, true, http.StatusOK, "ignored: approval is no longer current for this pull request\n"
	}
	if base.IsFork && !approved && !settings.AllowForkPreviews {
		held, status, message := rt.holdForkPreview(ctx, existing, base)
		if held != nil {
			*posts = append(*posts, func() {
				rt.upsertPreviewComment(ctx, gs, held, previewCommentAwaitingApproval, forkHoldDetail)
				rt.supersedePreviewStatus(ctx, gs, existing, held.HeadSHA, "")
				rt.notifyPreviewPending(ctx, appName, gs, held.HeadSHA, previewStatusAwaitingApprovalText)
			})
		}
		return held, true, status, message
	}

	reason, err := rt.admitPreview(ctx, appName, existing, settings)
	if err != nil {
		rt.logger.Error("api: pull request webhook: preview limit check failed", slog.String("error", err.Error()), slog.String("app_name", appName))
		return nil, true, http.StatusInternalServerError, "internal error\n"
	}
	if reason != "" && previewNoEvict(ctx) {
		// An unverified pull request number leaves no row and no git host comment.
		return nil, true, http.StatusConflict, reason + "\n"
	}
	if reason != "" && existing != nil && previewRemovalPending(*existing) {
		// The row still names what an unfinished removal left, so it stays until the sweep is done.
		return nil, true, http.StatusOK, fmt.Sprintf("ignored: %s The earlier preview is still being removed.\n", reason)
	}
	if reason != "" {
		base.Status, base.StatusReason = store.PreviewStatusLimitReached, reason
		held, saveErr := rt.upsertPreviewRow(ctx, existing, base)
		if saveErr != nil {
			rt.logger.Error("api: pull request webhook: record rejected preview failed", slog.String("error", saveErr.Error()), slog.String("app_name", appName))
			return nil, true, http.StatusInternalServerError, "internal error\n"
		}
		*posts = append(*posts, func() {
			rt.supersedePreviewStatus(ctx, gs, existing, ev.HeadSHA, previewStatusLimitText)
			rt.upsertPreviewComment(ctx, gs, held, previewCommentLimitReached, reason)
		})
		return held, true, http.StatusOK, fmt.Sprintf("ignored: %s\n", reason)
	}

	row, err := rt.upsertPreviewRow(ctx, existing, base)
	if err != nil {
		rt.logger.Error("api: pull request webhook: save preview failed", slog.String("error", err.Error()), slog.String("app_name", appName))
		return nil, true, http.StatusInternalServerError, "internal error\n"
	}
	*posts = append(*posts, func() { rt.supersedePreviewStatus(ctx, gs, existing, ev.HeadSHA, "") })
	return row, false, 0, ""
}

type previewSeenKey struct {
	rt   *Router
	name string
}

const (
	envPreviewSeenMax     = "APP_PREVIEW_SEEN_MAX"
	defaultPreviewSeenMax = 4096
)

// previewSeen holds the newest provider update time per preview. In memory: late deliveries arrive within minutes.
var (
	previewSeenMu sync.Mutex
	previewSeen   = map[previewSeenKey]time.Time{}
)

// notePreviewSeen keeps at as the newest time for key, dropping the oldest entry when full.
// The caller holds previewSeenMu.
func notePreviewSeen(key previewSeenKey, at time.Time) {
	newest, ok := previewSeen[key]
	if ok && !at.After(newest) {
		return
	}
	limit := defaultPreviewSeenMax
	if n, err := strconv.Atoi(os.Getenv(envPreviewSeenMax)); err == nil && n > 0 {
		limit = n
	}
	for !ok && len(previewSeen) >= limit {
		var oldest previewSeenKey
		var oldestAt time.Time
		for k, v := range previewSeen {
			if oldestAt.IsZero() || v.Before(oldestAt) {
				oldest, oldestAt = k, v
			}
		}
		delete(previewSeen, oldest)
	}
	previewSeen[key] = at
}

// notePreviewClosed remembers when the pull request closed, so a late update cannot rebuild its preview.
func (rt *Router) notePreviewClosed(previewName string, at time.Time) {
	if at.IsZero() {
		return
	}
	previewSeenMu.Lock()
	defer previewSeenMu.Unlock()
	notePreviewSeen(previewSeenKey{rt, previewName}, at)
}

// stalePreviewUpdate reports an older update delivered after a newer one or after the close, and otherwise
// remembers ev's time. A replay is an operator's own choice, so it passes.
func (rt *Router) stalePreviewUpdate(ctx context.Context, existing *store.PreviewEnvironment, previewName string, ev webhook.PullRequestEvent) bool {
	if ev.UpdatedAt.IsZero() || isWebhookReplay(ctx) {
		return false
	}
	key := previewSeenKey{rt, previewName}
	previewSeenMu.Lock()
	defer previewSeenMu.Unlock()
	if newest, ok := previewSeen[key]; ok && ev.UpdatedAt.Before(newest) && (existing == nil || existing.HeadSHA != ev.HeadSHA) {
		return true
	}
	notePreviewSeen(key, ev.UpdatedAt)
	return false
}

// previewNameHeld reports whether an app or service already has the name a new preview would take.
// Taking it over would also let the later teardown delete it.
func (rt *Router) previewNameHeld(ctx context.Context, name string) (bool, error) {
	if _, err := rt.apps.GetDesiredService(ctx, name); err == nil {
		return true, nil
	} else if !errors.Is(err, store.ErrServiceNotFound) {
		return false, fmt.Errorf("load service: %w", err)
	}
	if _, err := rt.appGroups.GetAppByName(ctx, name); err == nil {
		return true, nil
	} else if !errors.Is(err, store.ErrAppNotFound) {
		return false, fmt.Errorf("load app: %w", err)
	}
	return false, nil
}

const forkHoldDetail = "This pull request comes from a fork, so no preview was deployed and no secrets or environment variables were shared with it. " +
	"A maintainer can review the changes and approve a one-time preview from the app's Previews page in the dashboard or with the CLI."

// holdForkPreview records a fork pull request as awaiting approval instead
// of deploying it, and removes anything an earlier approval had deployed. While any of that is
// left the row stays removing, so the sweep still finds it.
func (rt *Router) holdForkPreview(ctx context.Context, existing *store.PreviewEnvironment, base store.PreviewEnvironment) (*store.PreviewEnvironment, int, string) {
	base.Status = store.PreviewStatusAwaitingApproval
	base.StatusReason = "Fork pull request from " + base.HeadRepo + " needs operator approval before it can deploy."
	if base.HeadRepo == "" {
		base.StatusReason = "Pull request from an unknown source repository needs operator approval before it can deploy."
	}

	if existing != nil && existing.Status != store.PreviewStatusAwaitingApproval && existing.Status != store.PreviewStatusLimitReached {
		leaving := *existing
		if err := rt.markPreviewRemoving(ctx, &leaving); err != nil {
			rt.logger.Error("api: fork preview hold: mark removing failed", slog.String("error", err.Error()), slog.String("app_name", base.AppName))
			return nil, http.StatusInternalServerError, "internal error\n"
		}
		if left := rt.removePreviewParts(ctx, leaving); len(left) > 0 {
			rt.logger.Error("api: fork preview hold: remove earlier deployment failed", slog.Any("failed_resources", left), slog.String("app_name", base.AppName))
			rt.recordPreviewLeft(ctx, leaving, left)
			return nil, http.StatusOK, fmt.Sprintf("ignored: fork pull request #%d needs operator approval, and its earlier deployment is still being removed\n", base.PRNumber)
		}
	}

	held, err := rt.upsertPreviewRow(ctx, existing, base)
	if err != nil {
		rt.logger.Error("api: fork preview hold: record failed", slog.String("error", err.Error()), slog.String("app_name", base.AppName))
		return nil, http.StatusInternalServerError, "internal error\n"
	}
	return held, http.StatusOK, fmt.Sprintf("ignored: fork pull request #%d needs operator approval\n", base.PRNumber)
}
