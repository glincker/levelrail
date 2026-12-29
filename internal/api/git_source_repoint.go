package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/gitsshkey"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// Why a repoint row is blocked, and what is known about the last deployed commit.
const (
	repointNotAllowed      = "not_allowed"
	repointLocked          = "locked"
	repointNeedsRoot       = "bind_mounts_need_root"
	repointNeedsSameSSH    = "ssh_needs_same_host"
	repointConnectionHost  = "connection_other_host"
	repointNeedsConnection = "needs_connection"
	repointNotReadable     = "repo_not_readable"
	repointLoginRefused    = "login_refused"
	repointBranchMissing   = "branch_missing"
	repointNothingChanges  = "nothing_changes"
	repointStaleConnection = "connection_unusable"
	repointChanged         = "changed"
	repointAppAccessOff    = "app_access_off"

	repointCommitFound   = "found"
	repointCommitMissing = "missing"
	repointCommitUnknown = "unknown"
	repointCommitNone    = "never_deployed"

	repointDone    = "repointed"
	repointSkipped = "skipped"
	repointFailed  = "failed"

	repointAuthSSH = "ssh_key"

	auditActionGitRepoint     = "git_source.repoint"
	auditActionGitRepointPlan = "git_source.repoint_plan"

	// repointRowTimeout bounds one app's save and webhook registration once it is cut loose from the request.
	repointRowTimeout = 2 * time.Minute
	// repointRestoreTimeout bounds putting saved credentials back after a failed save.
	repointRestoreTimeout = 15 * time.Second
)

type repointRequest struct {
	From         string            `json:"from"`
	To           string            `json:"to"`
	BranchMap    map[string]string `json:"branch_map,omitempty"`
	ConnectionID string            `json:"connection_id,omitempty"`
	Apps         []string          `json:"apps,omitempty"`
	DryRun       bool              `json:"dry_run,omitempty"`
	// PlanHash is the hash of the plan the user saw; required to apply.
	PlanHash string `json:"plan_hash,omitempty"`
	// ConfirmUnproven names the apps to move although their last deployed commit was not found.
	ConfirmUnproven []string `json:"confirm_unproven,omitempty"`
}

type repointRow struct {
	App          string `json:"app"`
	OldRepoURL   string `json:"old_repo_url"`
	NewRepoURL   string `json:"new_repo_url"`
	OldBranch    string `json:"old_branch"`
	NewBranch    string `json:"new_branch"`
	Credential   string `json:"credential"`
	ConnectionID string `json:"connection_id,omitempty"`
	Commit       string `json:"commit,omitempty"`
	CommitState  string `json:"commit_state"`
	NeedsConfirm bool   `json:"needs_confirm"`
	Blocked      string `json:"blocked,omitempty"`
	// DefaultBranch is offered when the wanted branch is missing.
	DefaultBranch string `json:"default_branch,omitempty"`
	Status        string `json:"status,omitempty"`
	Detail        string `json:"detail,omitempty"`
	Webhook       string `json:"webhook,omitempty"`
}

type repointResponse struct {
	DryRun     bool         `json:"dry_run"`
	PlanHash   string       `json:"plan_hash"`
	Rows       []repointRow `json:"rows"`
	HiddenApps int          `json:"hidden_apps"`
}

type repointCred struct {
	kind         string
	token        string
	connectionID string
}

type repointPlanned struct {
	row    repointRow
	source store.GitSource
	cred   repointCred
	head   string
}

// sameGitOrigin reports whether a credential saved for old may go to next.
func sameGitOrigin(old, next string) bool {
	// ref: 86eb1e0af402
	a, errA := url.Parse(old)
	b, errB := url.Parse(next)
	if errA != nil || errB != nil || a.Host == "" || !strings.EqualFold(a.Host, b.Host) {
		return false
	}
	return b.Scheme == "https" || a.Scheme == b.Scheme
}

func sshHostOf(repoURL string) string {
	h, err := gitsshkey.Host(repoURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(h)
}

// repointCredentialFor picks the credential the app will use at newURL, never one that belongs to another host.
func (rt *Router) repointCredentialFor(ctx context.Context, gs store.GitSource, newURL, connectionID string) (repointCred, string, error) {
	if gitsshkey.IsSSHURL(newURL) {
		if !gitsshkey.IsSSHURL(gs.RepoURL) || sshHostOf(gs.RepoURL) != sshHostOf(newURL) {
			return repointCred{}, repointNeedsSameSSH, nil
		}
		return repointCred{kind: repointAuthSSH, connectionID: gs.ConnectionID}, "", nil
	}
	instance := gitHubAppTokenAllowed(ctx)
	keep, usable, err := rt.recordedConnectionAt(ctx, gs, newURL)
	if err != nil {
		return repointCred{}, "", err
	}
	carried := ""
	if instance && !gitsshkey.IsSSHURL(gs.RepoURL) && sameGitOrigin(gs.RepoURL, newURL) {
		carried = rt.storedGitSourceToken(ctx, gs.ServiceName, gs.RepoURL)
	}
	// An unchanged address keeps its saved token whatever else is asked.
	if carried != "" && (connectionID == "" || sameRepoURL(gs.RepoURL, newURL)) {
		return repointCred{kind: gitAuthDeployToken, token: carried, connectionID: keep}, "", nil
	}
	if connectionID != "" {
		if !instance || rt.gitConns == nil || rt.gitConnSecrets == nil {
			return repointCred{}, repointNotAllowed, nil
		}
		return rt.repointConnection(ctx, newURL, connectionID)
	}
	// Moving on without it would leave the app with no credential once the account works again.
	if instance && usable {
		return rt.repointConnection(ctx, newURL, keep)
	}
	if instance && rt.githubApp != nil {
		if t := rt.tokenForRepo(ctx, "", newURL, true); t != "" {
			return repointCred{kind: gitAuthGitHubApp, token: t, connectionID: keep}, "", nil
		}
	}
	oldHost, _ := repoHostAndPath(gs.RepoURL)
	newHost, _ := repoHostAndPath(newURL)
	if instance && oldHost != newHost && rt.gitConns != nil && rt.gitConnSecrets != nil {
		for _, p := range connectionGitProviders {
			c, err := rt.gitConnForRepo(ctx, p, newURL, "")
			if err != nil || !onConnectionHost(newURL, c) {
				continue
			}
			return rt.repointConnection(ctx, newURL, c.ID)
		}
	}
	return repointCred{kind: gitAuthNone, connectionID: keep}, "", nil
}

// recordedConnectionAt is the connection id gs keeps at newURL, empty when it belongs to another host.
// usable is false for a removed account, whose id stays so connecting it again relinks the app.
func (rt *Router) recordedConnectionAt(ctx context.Context, gs store.GitSource, newURL string) (id string, usable bool, err error) {
	if gs.ConnectionID == "" || rt.gitConns == nil || (!gitHubAppTokenAllowed(ctx) && !sameRepoURL(gs.RepoURL, newURL)) {
		return "", false, nil
	}
	conn, err := rt.gitConns.GetGitConnection(ctx, gs.ConnectionID)
	switch {
	case errors.Is(err, store.ErrGitConnectionNotFound) && sameGitOrigin(gs.RepoURL, newURL):
		return gs.ConnectionID, false, nil
	case errors.Is(err, store.ErrGitConnectionNotFound):
		return "", false, nil
	case err != nil:
		return "", false, fmt.Errorf("load git connection %q: %w", gs.ConnectionID, err)
	case !onConnectionHost(newURL, conn):
		return "", false, nil
	}
	return conn.ID, true, nil
}

func (rt *Router) repointConnection(ctx context.Context, newURL, id string) (repointCred, string, error) {
	conn, err := rt.gitConns.GetGitConnection(ctx, id)
	if errors.Is(err, store.ErrGitConnectionNotFound) {
		return repointCred{}, repointNeedsConnection, nil
	}
	if err != nil {
		return repointCred{}, "", fmt.Errorf("load git connection %q: %w", id, err)
	}
	if !onConnectionHost(newURL, conn) {
		return repointCred{}, repointConnectionHost, nil
	}
	_, token, err := rt.gitConnToken(ctx, conn.ID)
	if err != nil {
		rt.logger.Warn("api: git repoint: connection token unavailable", slog.String("connection", id), slog.String("error", err.Error()))
		return repointCred{}, repointStaleConnection, nil
	}
	return repointCred{kind: gitAuthConnection, token: token, connectionID: conn.ID}, "", nil
}

// lastDeployedCommit is the commit of the newest successful deploy from git.
func (rt *Router) lastDeployedCommit(ctx context.Context, app string) (string, error) {
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, app)
	if err != nil {
		return "", fmt.Errorf("list deploys of %q: %w", app, err)
	}
	var newest store.DeployAttempt
	for _, a := range attempts {
		if a.Status == store.DeployAttemptStatusSucceeded && a.CommitSHA != "" && !a.StartedAt.Before(newest.StartedAt) {
			newest = a
		}
	}
	return newest.CommitSHA, nil
}

func (rt *Router) repointCommitState(ctx context.Context, newURL string, cred repointCred, refs gitRemoteRefs, sha string) string {
	if sha == "" {
		return repointCommitNone
	}
	if refs.hasCommit(sha) {
		return repointCommitFound
	}
	flavor, base := rt.gitFlavorFor(ctx, newURL, cred.connectionID)
	if flavor == "" {
		return repointCommitUnknown
	}
	_, path := repoHostAndPath(newURL)
	target := gitprovider.RepoTarget{Flavor: flavor, APIBase: base, Path: path, Token: cred.token}
	check := rt.commitExists
	if check == nil {
		check = func(ctx context.Context, t gitprovider.RepoTarget, sha string) (bool, error) {
			return gitprovider.CommitExists(ctx, gitprovider.NewGuardedClient(), t, sha)
		}
	}
	found, err := check(ctx, target, sha)
	switch {
	case err != nil:
		return repointCommitUnknown
	case found:
		return repointCommitFound
	}
	return repointCommitMissing
}

// repointFanOutAllowed checks every sibling app a push of this source also deploys.
func (rt *Router) repointFanOutAllowed(r *http.Request, gs store.GitSource) bool {
	names := specServiceNames(gs.ServiceName, "", gs.Services)
	for n := range gs.AdditionalServices {
		names = append(names, n)
	}
	names = append(names, gs.ServiceName)
	for _, n := range names {
		if !rt.stillAuthorized(r.Context(), r, AbilityWriteSensitive, "app:"+n) {
			return false
		}
	}
	return true
}

// repointRefs lists the refs of repoURL once per credential; memo lives for one request.
func (rt *Router) repointRefs(ctx context.Context, memo map[string]gitLookup, app, repoURL string, cred repointCred) (gitRemoteRefs, error) {
	key := cred.kind
	switch cred.kind {
	case repointAuthSSH:
		key += "|" + app
	case gitAuthConnection:
		key += "|" + cred.connectionID
	case gitAuthDeployToken:
		key += "|" + rt.gitHealth.digest(cred.token)
	}
	l, ok := memo[key]
	if !ok {
		l.refs, l.err = rt.remoteRefs(rt.gitAuthCtx(ctx, app, repoURL), repoURL, cred.token)
		memo[key] = l
	}
	return l.refs, l.err
}

func (rt *Router) planRepointRow(r *http.Request, gs store.GitSource, req repointRequest, memo map[string]gitLookup) (repointPlanned, error) {
	ctx := r.Context()
	oldBranch := gitSourceBranch(gs)
	newBranch := oldBranch
	if b := req.BranchMap[oldBranch]; b != "" {
		newBranch = b
	}
	p := repointPlanned{source: gs, row: repointRow{
		App: gs.ServiceName, OldRepoURL: redactURLCredentials(gs.RepoURL), NewRepoURL: req.To,
		OldBranch: oldBranch, NewBranch: newBranch, CommitState: repointCommitUnknown,
	}}
	block := func(code string) (repointPlanned, error) {
		p.row.Blocked = code
		return p, nil
	}
	if !rt.repointFanOutAllowed(r, gs) {
		return block(repointNotAllowed)
	}
	if rt.appProtectedReason(ctx, gs.ServiceName) != "" {
		return block(repointLocked)
	}
	mounts, err := rt.bindMountsOf(ctx, gitSourceApps(gs.ServiceName, gs.AdditionalServices)...)
	if err != nil {
		return p, err
	}
	if (len(mounts) > 0 || (gs.BindMountsApproved && deploySpecHasBindMount(gs.Services))) && !rt.callerHasAbility(r, AbilityRoot) {
		return block(repointNeedsRoot)
	}
	if sameRepoURL(gs.RepoURL, req.To) && newBranch == oldBranch {
		return block(repointNothingChanges)
	}
	cred, blocked, err := rt.repointCredentialFor(ctx, gs, req.To, req.ConnectionID)
	if err != nil {
		return p, err
	}
	if blocked != "" {
		return block(blocked)
	}
	// A source without app access keeps to its own credentials, whoever repoints it.
	if !gs.AppAuth && (cred.kind == gitAuthGitHubApp || (cred.kind == gitAuthConnection && cred.connectionID != gs.ConnectionID)) {
		return block(repointAppAccessOff)
	}
	p.cred = cred
	p.row.Credential, p.row.ConnectionID = cred.kind, cred.connectionID

	hctx, cancel := context.WithTimeout(ctx, gitAccessTimeout)
	defer cancel()
	refs, err := rt.repointRefs(hctx, memo, gs.ServiceName, req.To, cred)
	if err != nil {
		code := classifyGitAccessError(err, cred.kind)
		rt.logger.Warn("api: git repoint: new repository not readable", slog.String("name", gs.ServiceName), slog.String("kind", code))
		oldHost, _ := repoHostAndPath(gs.RepoURL)
		newHost, _ := repoHostAndPath(req.To)
		switch {
		case oldHost != newHost && cred.kind == gitAuthNone:
			return block(repointNeedsConnection)
		case code == gitFixAuthDenied:
			return block(repointLoginRefused)
		}
		return block(repointNotReadable)
	}
	if gs.BranchPattern == "" {
		p.head = refs.Branches[newBranch]
		if p.head == "" {
			p.row.DefaultBranch = refs.Default
			return block(repointBranchMissing)
		}
	}
	sha, err := rt.lastDeployedCommit(ctx, gs.ServiceName)
	if err != nil {
		return p, err
	}
	p.row.Commit = sha
	p.row.CommitState = rt.repointCommitState(hctx, req.To, cred, refs, sha)
	p.row.NeedsConfirm = p.row.CommitState != repointCommitFound
	return p, nil
}

// repointPlanHash binds a confirmation to what was shown, old values included.
func repointPlanHash(planned []repointPlanned) (string, error) {
	rows := make([]repointRow, len(planned))
	for i, p := range planned {
		rows[i] = p.row
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return "", fmt.Errorf("hash repoint plan: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func validateRepointRequest(req *repointRequest) string {
	req.From, req.To = strings.TrimSpace(req.From), strings.TrimSpace(req.To)
	if req.From == "" || req.To == "" {
		return "from and to are required"
	}
	if err := validateGitAccessRepoURL(req.To); err != nil {
		return "to must be an https or ssh repository URL"
	}
	if u, err := url.Parse(req.To); err == nil && u.User != nil && !gitsshkey.IsSSHURL(req.To) {
		return "to must not contain a user name or password"
	}
	for _, b := range req.BranchMap {
		if b == "" || strings.ContainsAny(b, " \t\n~^:?*[\\") || strings.HasPrefix(b, "-") {
			return "branch_map holds an invalid branch name"
		}
	}
	return ""
}

// handleRepointGitSources points git sources at a moved repository. It never deploys.
func (rt *Router) handleRepointGitSources(w http.ResponseWriter, r *http.Request) {
	if rt.gitSourceSecrets == nil {
		writeError(w, http.StatusNotImplemented, "git sources are not configured on this control plane (no master key set)")
		return
	}
	var req repointRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if msg := validateRepointRequest(&req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ctx := r.Context()
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: git repoint: resolve caller failed", err)
		return
	}
	sources, err := rt.loadGitSources(ctx)
	if err != nil {
		rt.internalError(w, "api: git repoint failed", err)
		return
	}
	res := repointResponse{DryRun: req.DryRun, Rows: []repointRow{}}
	var planned []repointPlanned
	hidden, memo := 0, map[string]gitLookup{}
	for _, gs := range sources {
		if gitRepoKey(gs.RepoURL) != gitRepoKey(req.From) {
			continue
		}
		if !canSee(gs.ServiceName) {
			hidden++
			continue
		}
		if len(req.Apps) > 0 && !slices.Contains(req.Apps, gs.ServiceName) {
			continue
		}
		p, err := rt.planRepointRow(r, gs, req, memo)
		if err != nil {
			rt.internalError(w, "api: git repoint: plan failed", err, slog.String("name", gs.ServiceName))
			return
		}
		planned = append(planned, p)
	}
	// The count must not confirm a guessed app name or repository.
	if len(req.Apps) == 0 && len(planned) > 0 {
		res.HiddenApps = hidden
	}
	if res.PlanHash, err = repointPlanHash(planned); err != nil {
		rt.internalError(w, "api: git repoint failed", err)
		return
	}
	if req.DryRun {
		if sr, ok := w.(*statusRecorder); ok {
			sr.auditAction = auditActionGitRepointPlan
		}
	} else if req.PlanHash == "" || req.PlanHash != res.PlanHash {
		writeError(w, http.StatusConflict, "the plan changed since it was shown; run a dry run again and confirm the new plan")
		return
	}
	actor := rt.accessActor(r)
	for _, p := range planned {
		// A caller that left gets no further apps moved; the one being saved is finished.
		if ctx.Err() != nil {
			break
		}
		row := p.row
		if !req.DryRun {
			rt.applyRepointRow(r, p, req, actor, &row)
		}
		res.Rows = append(res.Rows, row)
	}
	if !req.DryRun {
		rt.gitHealth.forget()
	}
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) applyRepointRow(r *http.Request, p repointPlanned, req repointRequest, actor accessActor, row *repointRow) {
	switch {
	case row.Blocked != "":
		row.Status = repointSkipped
		return
	case row.NeedsConfirm && !slices.Contains(req.ConfirmUnproven, row.App):
		row.Status, row.Detail = repointSkipped, "the last deployed commit was not found in the new repository; confirm this app to move it anyway"
		return
	}
	root := rt.callerHasAbility(r, AbilityRoot)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(withRequestOrigin(r.Context(), r)), repointRowTimeout)
	defer cancel()
	blocked, err := rt.repointBlockedNow(ctx, p.source)
	if err == nil && blocked == "" {
		err = rt.saveRepoint(ctx, p, req.To, root)
	}
	if errors.Is(err, store.ErrGitSourceChanged) || errors.Is(err, store.ErrGitSourceNotFound) {
		blocked, err = repointChanged, nil
	}
	if blocked != "" {
		row.Status, row.Blocked = repointSkipped, blocked
		return
	}
	if err != nil {
		rt.logger.Error("api: git repoint failed", slog.String("name", row.App), slog.String("error", err.Error()))
		row.Status, row.Detail = repointFailed, "saving the new source failed; see the control plane log"
		return
	}
	row.Status = repointDone
	rt.auditRepoint(ctx, r, actor, *row)
	rt.logger.Info("api: git source repointed", slog.String("name", row.App), slog.String("repo_url", redactURLCredentials(req.To)), slog.String("branch", row.NewBranch))
	gs, err := rt.gitSources.GetGitSource(ctx, row.App)
	if err != nil || gs == nil || effectiveGitSourceTriggerMode(gs.TriggerMode) == spec.TriggerModeManual {
		return
	}
	rt.registerWebhookNow(ctx, row.App, *gs)
	if rt.gitRel != nil {
		if rel, err := rt.gitRel.GetGitSourceReliability(ctx, row.App); err == nil {
			row.Webhook = rel.WebhookState
		}
	}
}

// repointBlockedNow re-checks a planned row right before its save: planning talks to the network, which takes time.
func (rt *Router) repointBlockedNow(ctx context.Context, was store.GitSource) (string, error) {
	cur, err := rt.gitSources.GetGitSource(ctx, was.ServiceName)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		return repointChanged, nil
	}
	if err != nil {
		return "", fmt.Errorf("reload git source: %w", err)
	}
	if !reflect.DeepEqual(*cur, was) {
		return repointChanged, nil
	}
	if rt.appProtectedReason(ctx, was.ServiceName) != "" {
		return repointLocked, nil
	}
	return "", nil
}

// saveRepoint writes the new address, keeping build settings, webhook secret and a same-host credential.
func (rt *Router) saveRepoint(ctx context.Context, p repointPlanned, to string, root bool) error {
	next := p.source
	next.RepoURL, next.Branch, next.ConnectionID = to, p.row.NewBranch, p.cred.connectionID
	next.AppAuth = p.source.AppAuth && gitHubAppTokenAllowed(ctx)
	// A repoint may drop the approval of host bind mounts, never grant it.
	next.BindMountsApproved = root && p.source.BindMountsApproved
	restore := func() {}
	if !sameRepoURL(p.source.RepoURL, to) {
		var err error
		if restore, err = rt.dropRepointSecrets(ctx, p); err != nil {
			return err
		}
	}
	// The poller checks the address under the same lock before it notes or queues a head.
	rt.gitEnqueueMu.Lock()
	err := rt.gitSources.RepointGitSource(ctx, p.source, next, p.head, time.Now())
	rt.gitEnqueueMu.Unlock()
	if err != nil {
		restore()
		return fmt.Errorf("repoint git source: %w", err)
	}
	return nil
}

// dropRepointSecrets removes saved credentials the new address may not receive. It runs before the
// address changes, so a stop in between never leaves them on the new host; restore undoes it.
func (rt *Router) dropRepointSecrets(ctx context.Context, p repointPlanned) (restore func(), err error) {
	key := store.GitSourceSecretsKey(p.source.ServiceName)
	del, ok := rt.gitSourceSecrets.(sshKeyDeleter)
	if !ok {
		return nil, errors.New("clear saved git credentials: secret store cannot delete values")
	}
	dropped := map[string]string{}
	restore = func() {
		// The row's own time may be used up by the step that failed.
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), repointRestoreTimeout)
		defer cancel()
		for k, v := range dropped {
			// A value saved meanwhile is newer than the dropped one.
			if has, err := rt.gitSourceSecrets.Exists(rctx, key, k); err == nil && has {
				continue
			}
			if err := rt.gitSourceSecrets.SetValue(rctx, key, k, v); err != nil {
				rt.logger.Error("api: git repoint: put saved credential back failed", slog.String("name", p.source.ServiceName), slog.String("error", err.Error()))
			}
		}
	}
	for k, keep := range map[string]bool{
		gitSourceTokenKey: p.cred.kind == gitAuthDeployToken,
		gitSSHHostKey:     p.cred.kind == repointAuthSSH,
	} {
		if keep {
			continue
		}
		has, err := rt.gitSourceSecrets.Exists(ctx, key, k)
		if err != nil {
			restore()
			return nil, fmt.Errorf("check saved git credential: %w", err)
		}
		if !has {
			continue
		}
		v, err := rt.gitSourceSecrets.Resolve(ctx, key, k)
		if err != nil {
			restore()
			return nil, fmt.Errorf("read saved git credential: %w", err)
		}
		if err := del.DeleteValue(ctx, key, k); err != nil {
			restore()
			return nil, fmt.Errorf("clear saved git credential: %w", err)
		}
		dropped[k] = v
	}
	return restore, nil
}

// auditRepoint writes one row per moved app; the request's own row only names the bulk call.
func (rt *Router) auditRepoint(ctx context.Context, r *http.Request, actor accessActor, row repointRow) {
	detail, err := json.Marshal(map[string]string{
		"app": row.App, "old_repo_url": row.OldRepoURL, "new_repo_url": redactURLCredentials(row.NewRepoURL),
		"old_branch": row.OldBranch, "new_branch": row.NewBranch,
	})
	if err != nil {
		rt.logger.Warn("api: git repoint: encode audit detail failed", slog.String("name", row.App), slog.String("error", err.Error()))
		return
	}
	clone := r.Clone(ctx)
	clone.URL.Path = appsPathPrefix + row.App + "/git-source/repoint"
	rt.recordAuditDetail(ctx, clone, AbilityWriteSensitive, actor.kind, actor.id, actor.name, http.StatusOK, "", auditActionGitRepoint, string(detail))
}
