package api

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploy/secretscan"
	"github.com/glincker/levelrail/internal/gitwriteback"
	"github.com/glincker/levelrail/internal/langeol"
	"github.com/glincker/levelrail/internal/repofix"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Reasons there is no change to open, beside the repo fix ones. Stable for clients.
const (
	languageTemplateApp = "template_app"
	languageNoTarget    = "no_target"
	languageRateLimited = "rate_limited"
	languageNotGitHub   = "not_github"
	languageUnreadable  = "repository_unreadable"
	languageByHand      = "change_by_hand"
)

// languageWarnings says what a new release line of each product can break.
var languageWarnings = map[string]string{
	langeol.Node:   "A new Node.js major version can remove APIs, and native modules need a rebuild.",
	langeol.Python: "Packages pinned for the old Python version may not install.",
	langeol.Ruby:   "Gems with native extensions, and a ruby line in the Gemfile, may not accept the new version.",
	langeol.PHP:    "Extensions, and code using removed functions, may fail.",
	langeol.Java:   "Libraries and build tools may need updates for the new Java version.",
	langeol.DotNet: "The TargetFramework in your project file decides what runs. Change it together with the image.",
	langeol.Debian: "System packages change names and versions between releases.",
	langeol.Alpine: "System packages change names and versions between releases.",
}

const languageKeyPurpose = "language-version-change"

type languageImageHint struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type languageChange struct {
	Product string `json:"product"`
	From    string `json:"from"`
	To      string `json:"to"`
	// Major marks a move that can break the app, explained by Warning.
	Major   bool   `json:"major"`
	Warning string `json:"warning,omitempty"`
	// Reason is set when no pull request can be opened.
	Reason string               `json:"reason,omitempty"`
	Repo   string               `json:"repo,omitempty"`
	Base   string               `json:"base,omitempty"`
	Files  []repofix.FileChange `json:"files"`
	Kept   []repofix.Kept       `json:"kept"`
	// Images are newer tags to use by hand.
	Images []languageImageHint `json:"images"`
	// Digest echoes this exact change; only a reviewed one is written.
	Digest string `json:"digest,omitempty"`
}

type languageVersionResource struct {
	languageApp
	CheckedOn string          `json:"checked_on"`
	Stale     bool            `json:"stale"`
	Change    *languageChange `json:"change,omitempty"`
}

type languagePRRequest struct {
	Product string `json:"product"`
	To      string `json:"to"`
	Digest  string `json:"digest"`
	DryRun  bool   `json:"dry_run"`
}

type languagePRResource struct {
	PullRequest gitwriteback.PullRequest `json:"pull_request"`
	CommitSHA   string                   `json:"commit_sha,omitempty"`
	Branch      string                   `json:"branch"`
	// AlreadyOpen means the same change is already on a branch, so nothing was written.
	AlreadyOpen bool `json:"already_open"`
}

// languagePlan is one answer plus what a write needs.
type languagePlan struct {
	languageVersionResource
	target repoFixPlan
}

var errLanguageTarget = errors.New("api: language version: not a supported newer version")

// languageMAC keys the digest, so it says nothing about file text on its own.
func (rt *Router) languageMAC() []byte {
	// ref: 85b82aa8a0a9
	if d, ok := rt.secrets.(interface{ DeriveKey(string) []byte }); ok {
		if key := d.DeriveKey(languageKeyPurpose); len(key) > 0 {
			return key
		}
	}
	rt.languageVersions.mu.Lock()
	defer rt.languageVersions.mu.Unlock()
	if rt.languageVersions.macKey == nil {
		key := make([]byte, sha256.Size)
		_, _ = rand.Read(key)
		rt.languageVersions.macKey = key
	}
	return rt.languageVersions.macKey
}

// languagePlanFor detects one app's versions and builds the change for one old
// product. A write reads the repository fresh; a preview uses the cache.
func (rt *Router) languagePlanFor(r *http.Request, svc store.DesiredService, product, to string, write bool) (languagePlan, error) {
	ctx := r.Context()
	table := langeol.Shipped()
	env, record, ref, note := rt.languageImageFindings(ctx, svc)

	var target repoFixPlan
	var repo languageRepo
	if write {
		gs, t, reason, err := rt.repoFixTarget(r, svc.Name, true)
		if err != nil {
			return languagePlan{}, err
		}
		target, repo = t, languageRepo{reason: reason}
		if reason == "" {
			if repo, err = languageSnapshot(ctx, gs, t); err != nil {
				return languagePlan{}, err
			}
			// The next preview then shows what this write saw.
			rt.cacheLanguageRepo(ctx, rt.languageRepoKey(r, gs, t.instance), repo)
		}
	} else {
		repo = rt.languageRepoRead(ctx, r, svc.Name, true)
	}
	reason, src := repo.reason, repo.src

	out := languagePlan{target: target}
	out.languageApp = rt.describeLanguages(ctx, svc.Name, langeol.Merge(env, record, ref, repo.findings()), note)
	if !repo.read && reason != repoFixNoSource {
		out.Notes = append(out.Notes, languageNoteRepoSkipped)
	}
	out.CheckedOn = table.CheckedOn()
	out.Stale = table.Stale(time.Now(), rt.runtimeSettings.Int(ctx, runtimesettings.KeyLanguageVersionStaleDays))

	i := slices.IndexFunc(out.Runtimes, func(n languageRuntime) bool {
		old := n.Status == langeol.StatusExpired || n.Status == langeol.StatusEnding
		return old && (product == "" || n.Product == product)
	})
	if i < 0 {
		// Without the repository the product may be missing, so say why instead.
		if product != "" && !repo.read && reason != repoFixNoSource {
			out.Change = &languageChange{
				Product: product, To: to, Reason: cmp.Or(reason, languageNoteRepoSkipped),
				Files: []repofix.FileChange{}, Kept: []repofix.Kept{}, Images: []languageImageHint{},
			}
			return out, nil
		}
		if product != "" && to != "" {
			return out, errLanguageTarget
		}
		return out, nil
	}
	rn := out.Runtimes[i]
	change := &languageChange{Product: rn.Product, From: rn.Cycle, Files: []repofix.FileChange{}, Kept: []repofix.Kept{}, Images: []languageImageHint{}}
	out.Change = change
	if to == "" && len(rn.Targets) > 0 {
		to = rn.Targets[0]
	}
	if to == "" {
		change.Reason = languageNoTarget
		return out, nil
	}
	if !slices.Contains(rn.Targets, to) {
		return out, errLanguageTarget
	}
	change.To = to
	// Go promises compatibility, the others do not across release lines.
	change.Major, change.Warning = rn.Product != langeol.Go, languageWarnings[rn.Product]
	move := rt.languageMove(ctx, rn.Product, to)
	for _, f := range slices.Concat(record, ref) {
		if next, _ := repofix.NextImageRef(f.Where, move); next != "" && !slices.ContainsFunc(change.Images, func(h languageImageHint) bool { return h.From == f.Where }) {
			change.Images = append(change.Images, languageImageHint{From: f.Where, To: next})
		}
	}
	if reason != "" || !repo.read {
		if reason == repoFixNoSource && svc.TemplateID != "" {
			reason = languageTemplateApp
		}
		change.Reason = reason
		return out, nil
	}
	change.Repo, change.Base = src.Repo, src.Base
	plan, err := repofix.PlanVersionChange(src, move, repo.reader())
	if err != nil {
		return out, err
	}
	change.Kept = plan.Kept
	for _, f := range plan.Files {
		// A file that holds a credential is neither shown nor copied to a new branch.
		if len(gitwriteback.ScanChanges([]gitwriteback.Change{{Path: f.Path, Content: f.Before}, {Path: f.Path, Content: f.After}}, secretscan.DefaultLimits())) > 0 {
			change.Reason = repoFixHasSecret
			return out, nil
		}
	}
	if len(plan.Files) == 0 {
		change.Reason = repoFixNoChange
		return out, nil
	}
	change.Files = plan.Files
	// The project file is not checked, so a new .NET image is shown and not written.
	if rn.Product == langeol.DotNet {
		change.Reason = languageByHand
		return out, nil
	}
	change.Digest = hex.EncodeToString(plan.Seal(hmac.New(sha256.New, rt.languageMAC()), src, move))
	return out, nil
}

// languageMove moves every expired or ending line of one product.
func (rt *Router) languageMove(ctx context.Context, product, to string) repofix.VersionMove {
	table, now := langeol.Shipped(), time.Now()
	warn := rt.runtimeSettings.Int(ctx, runtimesettings.KeyLanguageVersionWarnDays)
	p, _ := table.Product(product)
	next, _ := p.Cycle(to)
	return repofix.VersionMove{
		Product: product, To: to, Codename: next.Codename,
		Old: func(cycle string) bool {
			status, _ := table.Judge(product, cycle, now, warn)
			return (status == langeol.StatusExpired || status == langeol.StatusEnding) && langeol.Compare(cycle, to) < 0
		},
	}
}

// handleGetLanguageVersion handles GET /api/v1/apps/{name}/language-version.
func (rt *Router) handleGetLanguageVersion(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.repairApp(w, r)
	if !ok {
		return
	}
	plan, err := rt.languagePlanFor(r, *svc, r.URL.Query().Get("product"), r.URL.Query().Get("to"), false)
	if !rt.writeLanguageError(w, err) {
		writeJSON(w, http.StatusOK, plan.languageVersionResource)
	}
}

func (rt *Router) writeLanguageError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, errRepoFixSharedWrite):
		writeError(w, http.StatusForbidden, repoFixSharedWriteMessage)
	case errors.Is(err, errLanguageTarget):
		writeError(w, http.StatusBadRequest, "that is not a supported newer version for this app: see targets")
	default:
		rt.writebackError(w, "api: language version failed", err)
	}
	return true
}

// handleLanguageVersionPR opens one pull request with exactly the reviewed change.
func (rt *Router) handleLanguageVersionPR(w http.ResponseWriter, r *http.Request) {
	var req languagePRRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if !req.DryRun && (req.Product == "" || req.To == "" || req.Digest == "") {
		writeError(w, http.StatusBadRequest, "product, to and digest are required, as returned by the preview")
		return
	}
	svc, ok := rt.repairApp(w, r)
	if !ok {
		return
	}
	// Per app before any provider call, so wrong digests only block their own app.
	if !req.DryRun && !rt.takeLanguageTry(r.Context(), svc.Name) {
		writeLanguageLimit(w)
		return
	}
	plan, err := rt.languagePlanFor(r, *svc, req.Product, req.To, !req.DryRun)
	if rt.writeLanguageError(w, err) {
		return
	}
	if req.DryRun {
		writeJSON(w, http.StatusOK, plan.languageVersionResource)
		return
	}
	change := plan.Change
	if change != nil && change.Digest == "" && change.Reason != "" {
		writeError(w, http.StatusConflict, "no pull request can be opened: "+change.Reason)
		return
	}
	if change == nil || change.Digest == "" || !hmac.Equal([]byte(change.Digest), []byte(req.Digest)) {
		writeError(w, http.StatusConflict, "the change is different from the one you reviewed, look at the preview again")
		return
	}
	if !rt.takeLanguageWrite(r.Context()) {
		writeLanguageLimit(w)
		return
	}
	rt.openLanguagePR(w, r, plan.target, *change)
}

func writeLanguageLimit(w http.ResponseWriter) {
	writeError(w, http.StatusTooManyRequests, "the hourly limit of language version pull requests is reached (setting "+runtimesettings.KeyLanguageVersionPulls+")")
}

func (rt *Router) takeLanguageTry(ctx context.Context, app string) bool {
	limit := rt.runtimeSettings.Int(ctx, runtimesettings.KeyLanguageVersionPulls)
	rt.languageVersions.mu.Lock()
	defer rt.languageVersions.mu.Unlock()
	if rt.languageVersions.tries == nil {
		rt.languageVersions.tries = map[string]*hourWindow{}
	}
	if rt.languageVersions.tries[app] == nil {
		rt.languageVersions.tries[app] = &hourWindow{}
	}
	return rt.languageVersions.tries[app].take(limit, time.Now())
}

func (rt *Router) takeLanguageWrite(ctx context.Context) bool {
	limit := rt.runtimeSettings.Int(ctx, runtimesettings.KeyLanguageVersionPulls)
	rt.languageVersions.mu.Lock()
	defer rt.languageVersions.mu.Unlock()
	return rt.languageVersions.pulls.take(limit, time.Now())
}

func (rt *Router) openLanguagePR(w http.ResponseWriter, r *http.Request, target repoFixPlan, change languageChange) {
	ctx := r.Context()
	_, lim := rt.writebackSettings(ctx, target.repo)
	// The digest covers repository and file text, so apps sharing them share one branch.
	branch := lim.BranchPrefix + "runtime-" + change.Product + "-" + strings.ReplaceAll(change.To, ".", "-") + "-" + change.Digest[:10]
	p, _ := langeol.Shipped().Product(change.Product)
	title := fmt.Sprintf("Move %s %s to %s", p.Name, change.From, change.To)
	head, err := repoFixHead(ctx, target, branch)
	if err != nil {
		rt.writebackError(w, "api: language version: look up branch failed", err)
		return
	}
	if head != "" {
		rt.reuseLanguageBranch(w, r, target, change, gitwriteback.PullRequestRequest{
			Repo: target.repo, Head: branch, Base: target.Base, Title: title, Body: languagePRBody(p, change),
		}, head)
		return
	}
	changes := make([]gitwriteback.Change, 0, len(change.Files))
	for _, f := range change.Files {
		changes = append(changes, gitwriteback.Change{Path: f.Path, Content: f.After})
	}
	resp, ok := rt.writeAndOpenPR(w, r, target.repo, gitCommitBody{
		Base: target.Base, Branch: branch, Message: "chore: " + strings.ToLower(title[:1]) + title[1:],
		Changes: changes, OpenPR: true, PRTitle: title, PRBody: languagePRBody(p, change),
		baseSHA: target.baseSHA,
	}, target.cred)
	if !ok {
		return
	}
	out := languagePRResource{CommitSHA: resp.CommitSHA, Branch: branch}
	if resp.PullRequest != nil {
		out.PullRequest = *resp.PullRequest
	}
	writeJSON(w, http.StatusCreated, out)
}

// reuseLanguageBranch handles a branch that already exists. It must hold the reviewed
// files and change nothing else; then its pull request is returned or opened.
func (rt *Router) reuseLanguageBranch(w http.ResponseWriter, r *http.Request, target repoFixPlan, change languageChange, req gitwriteback.PullRequestRequest, head string) {
	ctx := r.Context()
	prov, tok := target.cred.prov, target.cred.tok
	refuse := func() {
		writeError(w, http.StatusConflict, "the branch "+req.Head+" holds something else than the reviewed change: delete it and try again")
	}
	inspector, ok := prov.(gitwriteback.BranchInspector)
	if !ok {
		refuse()
		return
	}
	reviewed := map[string]bool{}
	for _, f := range change.Files {
		reviewed[f.Path] = true
		got, err := prov.GetFile(ctx, tok, target.repo, head, f.Path)
		if err != nil && !errors.Is(err, gitwriteback.ErrNotFound) {
			rt.writebackError(w, "api: language version: read branch failed", err)
			return
		}
		if err != nil || got.Content != f.After {
			refuse()
			return
		}
	}
	changed, err := inspector.ChangedFiles(ctx, tok, target.repo, target.baseSHA, head)
	if err != nil {
		rt.writebackError(w, "api: language version: compare branch failed", err)
		return
	}
	if slices.ContainsFunc(changed, func(p string) bool { return !reviewed[p] }) {
		refuse()
		return
	}
	pr, found, err := inspector.FindOpenPullRequest(ctx, tok, target.repo, req.Head, req.Base)
	if err != nil {
		rt.writebackError(w, "api: language version: look up pull request failed", err)
		return
	}
	if found && pr.Head == req.Head && pr.Base == req.Base {
		writeJSON(w, http.StatusOK, languagePRResource{PullRequest: pr, Branch: req.Head, AlreadyOpen: true})
		return
	}
	pr, err = prov.OpenPullRequest(ctx, tok, req)
	if err != nil {
		rt.writebackError(w, "api: language version: open pull request failed", err)
		return
	}
	detail := target.cred.forge.auditDetail(target.repo)
	detail["branch"], detail["base"], detail["pr"] = req.Head, req.Base, pr.Number
	rt.auditGitWrite(r, "git.pull_request", detail)
	writeJSON(w, http.StatusCreated, languagePRResource{PullRequest: pr, Branch: req.Head})
}

// languagePRBody holds fixed text and table values only: a pull request may be public.
func languagePRBody(p langeol.Product, c languageChange) string {
	ends := ""
	if cycle, ok := p.Cycle(c.From); ok && cycle.End != "" {
		ends = " Support for " + p.Name + " " + c.From + " ends or ended on " + cycle.End + "."
	}
	warning := ""
	if c.Warning != "" {
		warning = "**Breaking changes possible.** " + c.Warning + "\n\n"
	}
	return "This moves " + p.Name + " " + c.From + " to " + c.To + "." + ends + " Dates: " + p.Source + "\n\n" + warning +
		"A newer version can change behaviour. Treat this pull request as the test: check the build and any preview before you merge."
}
