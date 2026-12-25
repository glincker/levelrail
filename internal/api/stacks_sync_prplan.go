package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/stacksync"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

// prPlanCheckName is the check run every plan reports under.
const prPlanCheckName = "levelrail/plan"

// prPlanCheckClient is the check run slice of the GitHub client; comments come from GitHubAppClient.
type prPlanCheckClient interface {
	CreateCheckRun(ctx context.Context, instanceURL, token, owner, repo string, spec githubapp.CheckRunSpec) (int64, error)
	UpdateCheckRun(ctx context.Context, instanceURL, token, owner, repo string, id int64, spec githubapp.CheckRunSpec) error
}

// prPlanDeps are the effects one pull request plan has. None of them can apply a plan.
type prPlanDeps struct {
	// plan fetches the pull request head and plans it against live state.
	plan func(ctx context.Context, rec store.StackSyncRecord, ev webhook.PullRequestEvent) (iac.Plan, error)
	// touches answers whether the pull request changes the stack's spec; nil means yes.
	touches func(ctx context.Context, rec store.StackSyncRecord, ev webhook.PullRequestEvent) bool
	// createCheck opens the check run and answers a function that finishes it.
	createCheck func(ctx context.Context, spec githubapp.CheckRunSpec) (finish func(context.Context, githubapp.CheckRunSpec) error, err error)
	// comment edits the marked comment; create says whether a missing one may be posted.
	comment func(ctx context.Context, number int, marker, body string, create bool) error
	maxRows int
	link    string
}

func prPlanMarker(stack string) string { return "<!-- levelrail-plan:" + stack + " -->" }

// prPlanCell keeps a resource name to one safe table cell.
func prPlanCell(s string) string {
	// ref: bb7a6f71344c
	s = strings.Join(strings.Fields(s), " ")
	for _, r := range []string{"`", "|", "<", ">"} {
		s = strings.ReplaceAll(s, r, "'")
	}
	return strings.ReplaceAll(s, "@", "@\u200b")
}

// renderPRPlan lists resource names and counts only, never field values.
func renderPRPlan(stack string, ev webhook.PullRequestEvent, p iac.Plan, planErr string, maxRows int, link string) string {
	var b strings.Builder
	b.WriteString(prPlanMarker(stack) + "\n")
	fmt.Fprintf(&b, "### Levelrail plan for `%s`\n\n", prPlanCell(stack))
	if planErr != "" {
		fmt.Fprintf(&b, "Plan failed (`%s`) at %s. Nothing was applied.\n", prPlanCell(planErr), shortSHA(ev.HeadSHA))
		return b.String()
	}
	fmt.Fprintf(&b, "%d to create, %d to update, %d to delete at %s. Nothing was applied.\n\n", p.Summary.Create, p.Summary.Update, p.Summary.Delete, shortSHA(ev.HeadSHA))
	rows := 0
	for _, c := range p.Changes {
		if c.Action != iac.ActionCreate && c.Action != iac.ActionUpdate && c.Action != iac.ActionDelete {
			continue
		}
		if rows == 0 {
			b.WriteString("| Action | Resource |\n| --- | --- |\n")
		}
		if rows == maxRows {
			break
		}
		fmt.Fprintf(&b, "| %s | %s/%s |\n", c.Action, prPlanCell(string(c.Kind)), prPlanCell(c.Name))
		rows++
	}
	if total := p.Summary.Create + p.Summary.Update + p.Summary.Delete; total > rows && rows > 0 {
		fmt.Fprintf(&b, "\n%d more not listed.\n", total-rows)
	}
	if link != "" {
		fmt.Fprintf(&b, "\n[Open the stack](%s)\n", link)
	}
	return b.String()
}

// runPRPlan reports one pull request event. It plans only and never applies.
func runPRPlan(ctx context.Context, d prPlanDeps, rec store.StackSyncRecord, ev webhook.PullRequestEvent) {
	marker := prPlanMarker(rec.StackName)
	if ev.Action == webhook.PullRequestClosed {
		body := marker + "\n### Levelrail plan for `" + prPlanCell(rec.StackName) + "`\n\nThis pull request is closed, so this plan is closed.\n"
		_ = d.comment(ctx, ev.Number, marker, body, false)
		return
	}
	if d.touches != nil && !d.touches(ctx, rec, ev) {
		return
	}
	spec := githubapp.CheckRunSpec{Name: prPlanCheckName, HeadSHA: ev.HeadSHA, Status: "in_progress", DetailsURL: d.link,
		Title: "Planning", Summary: "Planning the stack against live state."}
	finish, checkErr := d.createCheck(ctx, spec)
	plan, err := d.plan(ctx, rec, ev)
	code := ""
	if err != nil {
		code = "plan_failed"
		var ce *stacksync.CodedError
		if errors.As(err, &ce) {
			code = ce.Code
		}
	}
	body := renderPRPlan(rec.StackName, ev, plan, code, d.maxRows, d.link)
	if checkErr == nil && finish != nil {
		spec.Status, spec.Conclusion, spec.Title = "completed", "success", fmt.Sprintf("%d create, %d update, %d delete", plan.Summary.Create, plan.Summary.Update, plan.Summary.Delete)
		spec.Summary = body
		if code != "" {
			spec.Conclusion, spec.Title = "failure", "Plan failed: "+code
		}
		_ = finish(ctx, spec)
	}
	_ = d.comment(ctx, ev.Number, marker, body, true)
}

// handleStackSyncPullRequest runs after the delivery signature is verified. It
// answers at once and plans in the background so the forge never waits on a fetch.
func (rt *Router) handleStackSyncPullRequest(ctx context.Context, w http.ResponseWriter, rec store.StackSyncRecord, body []byte, h http.Header) {
	ev, err := webhook.ParsePullRequestEventForProvider(body, h)
	switch {
	case errors.Is(err, webhook.ErrPullRequestActionIgnored):
		writeJSON(w, http.StatusAccepted, map[string]string{"ignored": "action"})
		return
	case err != nil:
		writeError(w, http.StatusBadRequest, "malformed pull request payload")
		return
	}
	want := rec.Config.Branch
	if want == "" {
		want = webhook.DefaultBranch
	}
	switch {
	case rt.runtimeSettings != nil && !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyStackSyncPRPlan):
		writeJSON(w, http.StatusAccepted, map[string]string{"ignored": "disabled"})
		return
	case ev.BaseRef != want:
		writeJSON(w, http.StatusAccepted, map[string]string{"ignored": "branch"})
		return
	case ev.HeadRepoFullName == "" || !strings.EqualFold(ev.HeadRepoFullName, ev.BaseRepoFullName):
		// A fork's spec is untrusted and would be planned with this repository's credentials.
		writeJSON(w, http.StatusAccepted, map[string]string{"ignored": "fork"})
		return
	case ev.Draft && ev.Action != webhook.PullRequestClosed:
		writeJSON(w, http.StatusAccepted, map[string]string{"ignored": "draft"})
		return
	}
	timeout := 120 * time.Second
	if rt.runtimeSettings != nil {
		timeout = time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyStackSyncPRPlanTimeoutSecs)) * time.Second
	}
	go func() {
		pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()
		runPRPlan(pctx, rt.prPlanDeps(pctx, rec), rec, ev)
	}()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "planning", "pull_request": fmt.Sprint(ev.Number)})
}

// prPlanDeps wires the real fetch, plan, check run and comment effects.
func (rt *Router) prPlanDeps(ctx context.Context, rec store.StackSyncRecord) prPlanDeps {
	maxRows := 25
	if rt.runtimeSettings != nil {
		maxRows = rt.runtimeSettings.Int(ctx, runtimesettings.KeyStackSyncPRPlanMaxRows)
	}
	d := prPlanDeps{maxRows: maxRows, link: rt.dashboardLink(ctx, "/stacks/"+rec.StackName)}
	d.plan = func(ctx context.Context, rec store.StackSyncRecord, ev webhook.PullRequestEvent) (iac.Plan, error) {
		head := rec
		head.Config.Branch = ev.HeadRef
		dir, _, cleanup, err := rt.stackSyncFetch(ctx, head)
		if err != nil {
			return iac.Plan{}, err
		}
		files, err := readPRTree(dir, rec.Config.Path, rt.stackSyncLimits(ctx), cleanup)
		if err != nil {
			return iac.Plan{}, err
		}
		return rt.stackSyncPlan(ctx, rec, files)
	}
	gs := &store.GitSource{RepoURL: rec.Config.RepoURL, AppAuth: true}
	if name := strings.TrimPrefix(rec.Config.CredentialRef, "app:"); rec.Config.CredentialRef != "" && rt.gitSources != nil {
		if app, err := rt.gitSources.GetGitSource(ctx, name); err == nil && app != nil && sameRepo(app.RepoURL, rec.Config.RepoURL) {
			gs = app
		}
	}
	f, err := rt.resolveForge(ctx, gs)
	if err != nil || f.kind != forgeGitHub {
		d.createCheck = func(context.Context, githubapp.CheckRunSpec) (func(context.Context, githubapp.CheckRunSpec) error, error) {
			return nil, errNoForge
		}
		d.comment = func(context.Context, int, string, string, bool) error { return errNoForge }
		return d
	}
	owner, repo, _ := strings.Cut(f.repo, "/")
	d.touches = func(ctx context.Context, rec store.StackSyncRecord, ev webhook.PullRequestEvent) bool {
		files, err := f.github.PullRequestFiles(ctx, f.instanceURL, f.token, owner, repo, ev.Number)
		return err != nil || prTouchesSpec(files, rec.Config.Path)
	}
	d.createCheck = func(ctx context.Context, spec githubapp.CheckRunSpec) (func(context.Context, githubapp.CheckRunSpec) error, error) {
		cc, ok := rt.githubAppClient.(prPlanCheckClient)
		if !ok {
			return nil, errNoForge
		}
		id, err := cc.CreateCheckRun(ctx, f.instanceURL, f.token, owner, repo, spec)
		if err != nil {
			rt.logger.Warn("plan check run not created", slog.String("stack", rec.StackName), slog.String("error", describeForgeError(err)))
			return nil, err
		}
		return func(ctx context.Context, s githubapp.CheckRunSpec) error {
			return cc.UpdateCheckRun(ctx, f.instanceURL, f.token, owner, repo, id, s)
		}, nil
	}
	d.comment = func(ctx context.Context, n int, marker, body string, create bool) error {
		return rt.upsertPRPlanComment(ctx, f, owner, repo, n, marker, body, create)
	}
	return d
}

// upsertPRPlanComment edits the marked comment of the pull request, or posts it once.
func (rt *Router) upsertPRPlanComment(ctx context.Context, f *forge, owner, repo string, n int, marker, body string, create bool) error {
	return upsertMarkedComment(ctx, marker, body, create, n,
		func(ctx context.Context, n int) ([]gitprovider.Comment, error) {
			return rt.githubAppClient.ListIssueComments(ctx, f.instanceURL, f.token, owner, repo, n)
		},
		func(ctx context.Context, n int, b string) (int64, error) {
			return rt.githubAppClient.CreateIssueComment(ctx, f.instanceURL, f.token, owner, repo, n, b)
		},
		func(ctx context.Context, id int64, b string) error {
			return rt.githubAppClient.UpdateIssueComment(ctx, f.instanceURL, f.token, owner, repo, id, b)
		})
}

// upsertMarkedComment finds the comment carrying marker and edits it in place.
func upsertMarkedComment(ctx context.Context, marker, body string, create bool, n int,
	list func(context.Context, int) ([]gitprovider.Comment, error),
	post func(context.Context, int, string) (int64, error),
	edit func(context.Context, int64, string) error,
) error {
	existing, err := list(ctx, n)
	if err != nil {
		return err
	}
	for _, c := range existing {
		if strings.Contains(c.Body, marker) {
			return edit(ctx, c.ID, body)
		}
	}
	if !create {
		return nil
	}
	_, err = post(ctx, n, body)
	return err
}

func readPRTree(dir, rel string, lim stacksync.Limits, cleanup func()) ([]stacksync.File, error) {
	if cleanup != nil {
		defer cleanup()
	}
	return stacksync.ReadTree(dir, rel, lim)
}

// prTouchesSpec is true when a changed file lies under the synced path.
func prTouchesSpec(files []string, path string) bool {
	path = strings.Trim(path, "/.")
	for _, f := range files {
		if path == "" && (strings.HasSuffix(f, ".yaml") || strings.HasSuffix(f, ".yml") || strings.HasSuffix(f, ".json")) {
			return true
		}
		if path != "" && (f == path || strings.HasPrefix(f, path+"/")) {
			return true
		}
	}
	return false
}
