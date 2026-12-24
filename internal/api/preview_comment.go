package api

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/store"
)

// Preview comment states, rendered into the single status comment kept on a
// pull request.
const (
	previewCommentBuilding         = "building"
	previewCommentReady            = "ready"
	previewCommentFailed           = "failed"
	previewCommentRemoved          = "removed"
	previewCommentAwaitingApproval = "awaiting approval"
	previewCommentLimitReached     = "not deployed"
)

const previewCommentDetailMax = 200

// prCommenter is the provider-neutral comment surface the upsert needs.
type prCommenter struct {
	list   func(ctx context.Context) ([]gitprovider.Comment, error)
	create func(ctx context.Context, body string) (int64, error)
	update func(ctx context.Context, id int64, body string) error
}

func previewCommentMarker(previewAppID string) string {
	return fmt.Sprintf("<!-- preview-env:%s -->", previewAppID)
}

// shortPreviewDetail flattens detail to one bounded line without backticks
// or live @mentions, since it can carry build error text.
func shortPreviewDetail(detail string) string {
	detail = strings.Join(strings.Fields(detail), " ")
	detail = strings.ReplaceAll(detail, "`", "'")
	detail = strings.ReplaceAll(detail, "@", "@\u200b")
	if len(detail) > previewCommentDetailMax {
		detail = detail[:previewCommentDetailMax-3] + "..."
	}
	return detail
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// renderPreviewComment builds the comment body. The hidden marker lets a
// later call find and edit the same comment.
func renderPreviewComment(p store.PreviewEnvironment, state, detail string, now time.Time) string {
	return renderPreviewCommentWith(p, state, detail, now, previewCommentExtras{})
}

// previewCommentExtras is the optional context a comment links to: the
// preview's build logs and when it will be cleaned up.
type previewCommentExtras struct {
	// URL is the preview address with its public port.
	URL       string
	LogsURL   string
	ExpiresAt time.Time
	// DeployTook is the build and deploy time, zero when unknown.
	DeployTook time.Duration
	// EnvOverrides counts this pull request's env overrides; only the count is
	// shown, never a key or value.
	EnvOverrides int
	// DeployURL links the deploy page the preview was built from.
	DeployURL string
	// Protected means the preview sits behind the basic auth gate; the comment says where the credentials are, never what they are.
	Protected bool
	// Tests are the finished test count and coverage lines for this commit.
	Tests []string
}

func renderPreviewCommentWith(p store.PreviewEnvironment, state, detail string, now time.Time, x previewCommentExtras) string {
	var sb strings.Builder
	sb.WriteString(previewCommentMarker(p.PreviewAppID))
	sb.WriteString("\n### Preview environment: ")
	sb.WriteString(state)
	sb.WriteString("\n\n- **Status:** ")
	sb.WriteString(state)
	if state == previewCommentReady && p.Domain != "" {
		fmt.Fprintf(&sb, "\n- **URL:** %s", cmp.Or(x.URL, "https://"+p.Domain))
	}
	if p.HeadSHA != "" {
		fmt.Fprintf(&sb, "\n- **Commit:** `%s`", shortSHA(p.HeadSHA))
	}
	if x.DeployTook > 0 && (state == previewCommentReady || state == previewCommentFailed) {
		fmt.Fprintf(&sb, "\n- **Deploy time:** %s", x.DeployTook.Round(time.Second))
	}
	if x.Protected && state == previewCommentReady {
		sb.WriteString("\n- **Access:** protected by a username and password, found in this app's preview settings in Levelrail")
	}
	if x.EnvOverrides > 0 && state != previewCommentRemoved {
		fmt.Fprintf(&sb, "\n- **Env overrides:** %d for this pull request", x.EnvOverrides)
	}
	if state != previewCommentRemoved {
		for _, l := range x.Tests {
			sb.WriteString("\n" + l)
		}
	}
	fmt.Fprintf(&sb, "\n%s%s", previewUpdatedPrefix, now.UTC().Format("2006-01-02 15:04:05 UTC"))
	if x.LogsURL != "" && state != previewCommentRemoved {
		fmt.Fprintf(&sb, "\n- **Build logs:** %s", x.LogsURL)
	}
	if !x.ExpiresAt.IsZero() && (state == previewCommentReady || state == previewCommentBuilding) {
		fmt.Fprintf(&sb, "\n- **Cleanup:** removed when this pull request closes, or after %s without updates", x.ExpiresAt.UTC().Format("2006-01-02 15:04 UTC"))
	}
	if state != previewCommentRemoved {
		if x.DeployURL != "" {
			fmt.Fprintf(&sb, "\n- **Built by:** [Levelrail](%s)", x.DeployURL)
		} else {
			sb.WriteString("\n- **Built by:** Levelrail")
		}
	}
	if detail = shortPreviewDetail(detail); detail != "" {
		sb.WriteString("\n\n")
		sb.WriteString(detail)
	}
	sb.WriteString("\n")
	return sb.String()
}

// upsertPreviewComment creates or edits the pull request's single status
// comment. It never returns an error: a failed comment must not fail a deploy.
func (rt *Router) upsertPreviewComment(ctx context.Context, gs store.GitSource, p *store.PreviewEnvironment, state, detail string) {
	rt.upsertPreviewCommentTimed(ctx, gs, p, state, detail, 0)
}

// upsertPreviewCommentTimed is upsertPreviewComment that also shows how long
// the deploy took.
func (rt *Router) upsertPreviewCommentTimed(ctx context.Context, gs store.GitSource, p *store.PreviewEnvironment, state, detail string, took time.Duration) {
	// An image preview's PR number is unverified, so it may only edit a comment, never create one.
	if isImagePreview(*p) && p.CommentID == 0 {
		return
	}
	c := rt.previewCommenter(ctx, gs, *p)
	if c == nil {
		return
	}
	extras := rt.previewCommentExtras(ctx, *p)
	extras.DeployTook = took
	body := renderPreviewCommentWith(*p, state, detail, time.Now(), extras)
	marker := previewCommentMarker(p.PreviewAppID)
	log := rt.logger.With(slog.String("app_name", p.AppName), slog.Int("pr_number", p.PRNumber), slog.String("preview_id", p.ID))

	if p.CommentID != 0 {
		err := c.update(ctx, p.CommentID, body)
		if err == nil {
			return
		}
		if !gitprovider.IsNotFound(err) {
			log.Warn("api: update preview pr comment failed", slog.String("error", err.Error()))
			return
		}
	}

	existing, err := c.list(ctx)
	if err != nil {
		log.Warn("api: list pr comments for preview failed", slog.String("error", err.Error()))
		return
	}
	id := int64(0)
	for _, cm := range existing {
		if strings.Contains(cm.Body, marker) {
			id = cm.ID
			break
		}
	}
	if id != 0 {
		if err := c.update(ctx, id, body); err != nil {
			log.Warn("api: update marker-matched pr comment failed, posting a new one", slog.String("error", err.Error()))
			id = 0
		}
	}
	if id == 0 {
		if id, err = c.create(ctx, body); err != nil {
			log.Warn("api: create preview pr comment failed", slog.String("error", err.Error()))
			return
		}
	}

	p.CommentID = id
	if err := rt.previewEnvironments.SetPreviewEnvironmentCommentID(ctx, p.ID, id); err != nil {
		log.Warn("api: remember preview pr comment id failed", slog.String("error", err.Error()))
	}
}

func (rt *Router) previewCommentExtras(ctx context.Context, p store.PreviewEnvironment) previewCommentExtras {
	x := previewCommentExtras{URL: rt.previewURLFor(ctx, p.Domain), Tests: rt.previewTestLines(ctx, p)}
	if base := strings.TrimRight(rt.dashboardURL(), "/"); base != "" {
		x.LogsURL = base + "/apps/" + p.PreviewAppID + "/logs"
		x.DeployURL = base + "/apps/" + p.AppName + "/deployments"
	}
	if overrides, err := rt.previewEnvironments.ListPRPreviewEnvOverrides(ctx, p.AppName, p.PRNumber); err == nil {
		x.EnvOverrides = len(overrides)
	}
	settings := rt.previewSettings(ctx, p.AppName)
	x.Protected = settings.GateBasicAuth
	if expires, ok := previewExpiry(p, rt.previewTTLFor(settings)); ok {
		x.ExpiresAt = expires
	}
	return x
}
