package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/cigate"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitlabapp"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

const (
	maxCIRequiredChecks = 50
	maxCICheckNameLen   = 200
	zeroGitSHA          = "0000000000000000000000000000000000000000"
)

// ciGateSetter is what a git source store needs to persist the CI gate;
// *store.DB satisfies it, test fakes need not.
type ciGateSetter interface {
	SetGitSourceCIGate(ctx context.Context, serviceName string, wait bool, checks []string) error
}

// gitSHAPattern accepts a full SHA-1 or SHA-256 object name.
var gitSHAPattern = lazyre.New(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

func trimCIChecks(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, strings.TrimSpace(n))
	}
	return out
}

func validateCIChecks(names []string) error {
	if len(names) > maxCIRequiredChecks {
		return fmt.Errorf("at most %d required checks", maxCIRequiredChecks)
	}
	for _, n := range names {
		if strings.TrimSpace(n) == "" || len(n) > maxCICheckNameLen {
			return fmt.Errorf("check names must be 1 to %d characters", maxCICheckNameLen)
		}
	}
	return nil
}

func (rt *Router) saveCIGate(w http.ResponseWriter, r *http.Request, name string, next gitDeploySettings) bool {
	setter, ok := rt.gitSources.(ciGateSetter)
	if !ok {
		writeError(w, http.StatusNotImplemented, "CI gate is not available on this control plane")
		return false
	}
	if next.WaitForCI {
		if status, msg := rt.ciGateUnavailable(r.Context(), name); status != 0 {
			writeError(w, status, msg)
			return false
		}
	}
	if err := setter.SetGitSourceCIGate(r.Context(), name, next.WaitForCI, trimCIChecks(next.CIRequiredChecks)); err != nil {
		rt.internalError(w, "api: set git source ci gate failed", err, slog.String("name", name))
		return false
	}
	return true
}

// newGitLabCIClient is a variable so tests can swap the SSRF-guarded client.
var newGitLabCIClient = gitlabapp.NewClient

// ciReaderFor builds the status reader for a forge, or nil when the kind has
// none. The GitLab project path comes from the stored repo URL (f.repo), never
// from the webhook body.
func ciReaderFor(f *forge, ref string) cigate.Provider {
	switch f.kind {
	case forgeGitHub:
		owner, repo := f.ownerName()
		ghc := githubapp.NewClient()
		return &cigate.GitHub{HTTP: ghc.HTTP, BaseURL: ghc.APIBaseURL(f.instanceURL), Token: f.token, Owner: owner, Repo: repo}
	case forgeGitLab:
		return &cigate.GitLab{Client: newGitLabCIClient(), InstanceURL: f.instanceURL, Token: f.token, ProjectPath: f.repo, Ref: ref}
	}
	return nil
}

// gateOnCIAs holds a deploy until the commit's CI checks conclude and returns a
// non-empty skip message when it must not start; a gated source whose provider
// cannot be read does not deploy. Its audit row carries the trigger's source.
// interrupted is true when the wait ended without a verdict (shutdown, a newer
// push, a cancelled context), so the caller can retry later.
func (rt *Router) gateOnCIAs(ctx context.Context, name string, gs store.GitSource, sha, tag, source string) (msg string, interrupted bool) {
	if !ciGateApplies(gs, sha) {
		return "", false
	}
	if !gitSHAPattern.MatchString(sha) {
		return rt.skipForCIGate(ctx, name, sha, "commit id is not a full SHA", source), false
	}
	// A resolve or token-mint failure is retried inside the wait budget.
	reader := &lazyCIReader{build: func(c context.Context) (cigate.Provider, error) {
		// The forge token must never travel over plain http.
		if !ciGateHTTPS(gs.RepoURL) {
			return nil, &cigate.TerminalError{Reason: msgCIProviderUnreadable}
		}
		f, err := rt.resolveForge(c, &gs)
		if err != nil {
			return nil, err
		}
		r := ciReaderFor(f, ciGateRef(c, gs, tag))
		if r == nil {
			return nil, &cigate.TerminalError{Reason: msgCIProviderUnreadable}
		}
		return r, nil
	}}
	cfg := cigate.ConfigFromEnv()
	pol := cigate.Policy{Required: trimCIChecks(gs.CIRequiredChecks)}
	if rt.brand != nil && rt.brand.Name != "" {
		pol.IgnorePrefixes = []string{rt.brand.Name + " deploy"}
	}
	res, err := cigate.Wait(ctx, reader, sha, pol, cfg)
	if err == nil && res.Outcome == cigate.OutcomePass {
		return "", false
	}
	reason := "CI gate interrupted"
	interrupted = err != nil
	if err == nil {
		reason = res.Reason()
		if reader.p == nil {
			rt.logger.Warn("api: ci gate: provider cannot be read, deploy held back", slog.String("name", name))
			reason = msgCIProviderUnreadable
		}
	} else if cause := context.Cause(ctx); errors.Is(cause, errCIGateSuperseded) || errors.Is(cause, errCIGateShutdown) {
		reason = gateCauseReason(ctx, cause)
	}
	return rt.skipForCIGate(ctx, name, sha, reason, source), interrupted
}

func ciGateHTTPS(repoURL string) bool { return strings.HasPrefix(repoURL, "https://") }

func (rt *Router) skipForCIGate(ctx context.Context, name, sha, reason, source string) string {
	// The wait may end because its context was cancelled; the audit row must still land.
	ctx = context.WithoutCancel(ctx)
	rt.logger.Info("api: ci gate: deploy skipped", slog.String("name", name), slog.String("commit", sha), slog.String("reason", reason))
	if strings.HasPrefix(reason, errCIGateSuperseded.Error()) {
		rt.recordCIGateSuperseded(ctx, name, sha, reason, source)
	} else {
		rt.recordCIGateSkip(ctx, name, sha, reason, source)
	}
	return "not deployed: " + reason + "\n"
}

// ciGateRef is the ref the pipeline ran on. A tag push names its tag; release
// mode without one reads every ref and relies on the worst-state merge.
func ciGateRef(ctx context.Context, gs store.GitSource, tag string) string {
	if tag != "" {
		return tag
	}
	if b := commitMetaFrom(ctx).Branch; b != "" {
		return b
	}
	if effectiveGitSourceTriggerMode(gs.TriggerMode) == spec.TriggerModeRelease {
		return ""
	}
	return gs.Branch
}

// recordCIGateSkip adds a failed attempt to the deploy history, which also
// fires the app's deploy notification channels.
func (rt *Router) recordCIGateSkip(ctx context.Context, name, sha, reason, source string) {
	rt.recordUndeployedCommit(ctx, name, sha, "skipped by CI gate: "+reason, source)
}

// recordUndeployedCommit adds a failed attempt for a deploy that was refused before it had one.
func (rt *Router) recordUndeployedCommit(ctx context.Context, name, sha, reason, source string) {
	if rt.deployAttempts == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	existing, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		if errors.Is(err, store.ErrServiceNotFound) {
			if _, merr := rt.composeMembers(ctx, name); errors.Is(merr, store.ErrServiceNotFound) {
				rt.logger.Warn("api: record refused deploy: app not found", slog.String("name", name))
				return
			}
		}
		// A compose app has no service row, and an unreadable one must still show the refusal.
		if id, ok := rt.saveComposeAttempt(ctx, name, sha, source); ok {
			rt.finishComposeAttempt(ctx, id, store.DeployAttemptStatusFailed, reason)
		}
		return
	}
	if st, _ := rt.checkFinalImageRepo(ctx, name, rt.ownImageRepo(ctx, name, existing.Image), false); st != 0 {
		// Recorded without the repo so the history still shows the skip and its reason.
		rt.logger.Warn("api: record refused deploy: image repo check failed, recorded without repo", slog.String("name", name), slog.Int("status", st))
		_, _, finish, _ := rt.beginBuildDeployAttempt(ctx, deploy.Request{ServiceName: name, CommitSHA: sha}, *existing, source, "")
		finish(errors.New(reason + " (image repo unavailable)"))
		return
	}
	_, _, finish, _ := rt.beginBuildDeployAttempt(ctx, deploy.Request{
		ServiceName: name,
		CommitSHA:   sha,
		ImageRepo:   rt.ownImageRepo(ctx, name, existing.Image),
	}, *existing, source, "")
	finish(errors.New(reason))
}

// recordCIGateSuperseded notes a wait that a newer push replaced as an info row.
// It never notifies: on a busy repo every push but the last would otherwise read as a failed deploy.
func (rt *Router) recordCIGateSuperseded(ctx context.Context, name, sha, reason, source string) {
	existing, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		rt.logger.Warn("api: ci gate: record superseded wait failed", slog.String("name", name), slog.String("error", err.Error()))
		return
	}
	id, err := store.NewDeployAttemptID()
	if err != nil {
		return
	}
	now := time.Now()
	if err := rt.deployAttempts.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: id, ServiceName: name, Image: rt.ownImageRepo(ctx, name, existing.Image) + ":" + sha,
		CommitSHA: sha, Source: source, Status: store.DeployAttemptStatusRunning, StartedAt: now,
		Snapshot: store.NewDeployAttemptSnapshot(*existing),
	}); err != nil {
		rt.logger.Warn("api: ci gate: record superseded wait failed", slog.String("name", name), slog.String("error", err.Error()))
		return
	}
	if rt.deploySafety != nil {
		if _, err := rt.deploySafety.TransitionDeployAttempt(ctx, id, store.DeployAttemptStatusRunning, store.DeployAttemptStatusSuperseded, reason); err == nil {
			return
		}
	}
	if err := rt.deployAttempts.FinishDeployAttempt(ctx, id, store.DeployAttemptStatusSuperseded, now, reason); err != nil {
		rt.logger.Warn("api: ci gate: finish superseded wait failed", slog.String("name", name), slog.String("error", err.Error()))
	}
}

const gatedAcceptedPrefix = "accepted: "

const msgCIProviderUnreadable = "cannot read provider status"

// lazyCIReader builds the provider reader on first use and keeps retrying the
// build while it fails, so a flaky token mint reads as pending, not as a skip.
type lazyCIReader struct {
	build func(ctx context.Context) (cigate.Provider, error)
	p     cigate.Provider
}

func (l *lazyCIReader) Checks(ctx context.Context, sha string) ([]cigate.Check, error) {
	if l.p == nil {
		p, err := l.build(ctx)
		if err != nil {
			return nil, err
		}
		l.p = p
	}
	return l.p.Checks(ctx, sha)
}

// ciGateUnavailable says why wait_for_ci cannot be enabled: 422 when no reader
// is possible for the source, 503 when the check itself failed and may pass later.
func (rt *Router) ciGateUnavailable(ctx context.Context, name string) (int, string) {
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil {
		return http.StatusServiceUnavailable, msgCIAccessUnconfirmed
	}
	return rt.ciGateUnavailableFor(ctx, gs)
}

const msgCIAccessUnconfirmed = "could not confirm CI access right now (provider connection or token unavailable); try again"

// ciGateUnavailableFor is ciGateUnavailable for a source that may not be saved yet.
func (rt *Router) ciGateUnavailableFor(ctx context.Context, gs *store.GitSource) (int, string) {
	const never = "wait_for_ci needs a GitHub App or GitLab connection that can read this repository's CI status"
	if !ciGateHTTPS(gs.RepoURL) {
		return http.StatusUnprocessableEntity, never
	}
	f, err := rt.resolveForge(ctx, gs)
	if err != nil {
		return http.StatusServiceUnavailable, msgCIAccessUnconfirmed
	}
	if ciReaderFor(f, "") == nil {
		return http.StatusUnprocessableEntity, never
	}
	return 0, ""
}

func ciGateApplies(gs store.GitSource, sha string) bool {
	return gs.WaitForCI && sha != "" && sha != zeroGitSHA
}

// gateCommitSHA is the commit whose statuses the gate reads. An annotated tag's
// `after` is the tag object; GitLab names the commit in checkout_sha, GitHub in head_commit.id.
// A tag push naming neither yields "": the tag object is never gated.
func gateCommitSHA(body []byte, ev webhook.PushEvent) string {
	if !strings.HasPrefix(ev.Ref, "refs/tags/") {
		return ev.After
	}
	var p struct {
		CheckoutSHA string `json:"checkout_sha"`
		HeadCommit  struct {
			ID string `json:"id"`
		} `json:"head_commit"`
	}
	if json.Unmarshal(body, &p) != nil {
		return ""
	}
	for _, c := range []string{p.CheckoutSHA, p.HeadCommit.ID} {
		if gitSHAPattern.MatchString(c) {
			return c
		}
	}
	return ""
}

var (
	errCIGateSuperseded = errors.New("superseded by a newer push")
	errCIGateShutdown   = errors.New("interrupted by shutdown")
)

// ciGateTracker keeps at most one waiting gate per app and ref.
type ciGateTracker struct {
	mu     sync.Mutex
	slots  map[string]*ciGateSlot
	closed bool
	root   context.Context
	stop   context.CancelFunc
	// wg counts gate goroutines, kept apart from preview deploys so shutdown waits on gates alone.
	wg sync.WaitGroup
}

// ciGateSlot remembers the waiting push so a later delivery can be ordered against it.
type ciGateSlot struct {
	cancel   context.CancelCauseFunc
	key      string
	sha      string
	before   string
	commitAt time.Time
	source   string
}

func ciGateKey(name, ref string) string { return name + "\x00" + ref }

func (rt *Router) ciGates() *ciGateTracker {
	if t := rt.ciGate.Load(); t != nil {
		return t
	}
	root, stop := context.WithCancel(context.Background())
	fresh := &ciGateTracker{slots: map[string]*ciGateSlot{}, root: root, stop: stop}
	if rt.ciGate.CompareAndSwap(nil, fresh) {
		return fresh
	}
	stop()
	return rt.ciGate.Load()
}

// ciGateMaxWaits is the live per-app cap on refs waiting for CI at once.
func (rt *Router) ciGateMaxWaits(ctx context.Context) int {
	if rt.runtimeSettings == nil {
		return 1
	}
	return max(rt.runtimeSettings.Int(ctx, runtimesettings.KeyDeployCIGateMaxWaits), 1)
}

// CancelCIGates ends every waiting CI gate and refuses new ones, so a webhook
// that arrives during shutdown gets a 503; the forge may not redeliver it, so the
// webhook restores the poller's head and the next poll gates the commit again.
func (rt *Router) CancelCIGates() {
	t := rt.ciGates()
	t.mu.Lock()
	t.closed = true
	t.mu.Unlock()
	t.stop()
}

// ShutdownCIGates cancels waiting gates and waits for their skip rows, so a
// restart never leaves a delivery stuck at 202. It reports whether all finished by ctx.
func (rt *Router) ShutdownCIGates(ctx context.Context) bool {
	rt.CancelCIGates()
	done := make(chan struct{})
	go func() {
		rt.ciGates().wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

// begin makes job the waiting gate of its app and ref. It refuses, returning a
// status and why, when the waiting push is the same commit or provably newer,
// when the app already waits on the maximum number of refs, or at shutdown.
func (t *ciGateTracker) begin(job ciGateJob, cancel context.CancelCauseFunc, maxWaits int) (*ciGateSlot, int, string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil, http.StatusServiceUnavailable, "shutting down: the poller gates this commit again after restart\n"
	}
	key := ciGateKey(job.name, job.ref)
	if old := t.slots[key]; old != nil {
		if old.sha == job.sha {
			return nil, http.StatusOK, "ignored: commit " + webhookShortSHA(job.sha) + " is already waiting for CI\n"
		}
		// A push whose parent is the waiting commit is newer by construction,
		// even when a force push makes its own timestamp look older.
		if job.before == "" || job.before != old.sha {
			cur := store.DeployCursor{CommitSHA: old.sha, Before: old.before, CommitAt: old.commitAt}
			ord := store.DeployOrder{Automatic: true, CommitSHA: job.sha, Before: job.before, CommitAt: job.commitAt}
			if deploy.CheckOrder(cur, ord) != nil {
				return nil, http.StatusOK, "ignored: older than the push already waiting\n"
			}
		}
		cause := errCIGateSuperseded
		if old.source != job.source {
			cause = fmt.Errorf("%w (replaced by a %s trigger)", errCIGateSuperseded, job.source)
		}
		old.cancel(cause)
	} else {
		// Release mode gives every tag its own wait, so a holder of the webhook secret or tag
		// rights can fill the cap with never-finishing tags; a known limit, documented.
		waiting := 0
		for _, s := range t.slots {
			if strings.HasPrefix(s.key, job.name+"\x00") {
				waiting++
			}
		}
		if waiting >= maxWaits {
			return nil, http.StatusTooManyRequests, "too many refs of this app are waiting for CI, retry later\n"
		}
	}
	s := &ciGateSlot{cancel: cancel, key: key, sha: job.sha, before: job.before, commitAt: job.commitAt, source: job.source}
	t.slots[key] = s
	t.wg.Add(1)
	return s, 0, ""
}

// claim reports whether s is still the newest gate; the winner leaves the table
// so a later push starts a fresh wait instead of cancelling a running deploy.
func (t *ciGateTracker) claim(s *ciGateSlot) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.slots[s.key] != s {
		return false
	}
	delete(t.slots, s.key)
	return true
}

type ciGateMarkKey struct{}

// withCIGateMark lets the webhook handler see that a push moved to a background
// wait, so it keeps the replay claim for it.
func withCIGateMark(ctx context.Context) (context.Context, *atomic.Bool) {
	b := &atomic.Bool{}
	return context.WithValue(ctx, ciGateMarkKey{}, b), b
}

func markCIGateAccepted(ctx context.Context) {
	if b, _ := ctx.Value(ciGateMarkKey{}).(*atomic.Bool); b != nil {
		b.Store(true)
	}
}

// ciGateJob is one gated trigger: wait for gateSHA's CI, then run on the detached context.
type ciGateJob struct {
	name     string
	gs       store.GitSource
	gateSHA  string
	tag      string
	sha      string
	before   string
	commitAt time.Time
	label    string
	// source labels the audit rows the gate writes for this trigger.
	source string
	// ref is the git ref being deployed; only a wait for the same ref is superseded.
	ref string
	// onShutdown, when set, makes a shutdown interruption retryable (it rolls the poller's head back).
	onShutdown func()
	// resolve, when set, finds gateSHA inside the job and is retried within the wait budget.
	resolve func(ctx context.Context) (string, error)
	// onDecided runs when the gate ended with a final skip, so the trigger can remember the commit.
	onDecided func()
	run       func(ctx context.Context)
	// hadSource and onSavedBranch are set at the start and say what sourceMovedReason compares.
	hadSource     bool
	onSavedBranch bool
}

// startGatedJob acknowledges now and waits for CI in the background, so the
// forge's short delivery timeout cannot disable the hook.
func (rt *Router) startGatedJob(ctx context.Context, job ciGateJob) (int, string) {
	if job.source == "" {
		job.source = store.DeployAttemptSourceWebhook
	}
	saved, err := rt.gitSources.GetGitSource(ctx, job.name)
	job.hadSource = !errors.Is(err, store.ErrGitSourceNotFound)
	job.onSavedBranch = err == nil && gateRef(saved.Branch) == job.ref
	bg, _ := withWebhookOutcome(context.WithoutCancel(ctx))
	gctx, cancel := context.WithCancelCause(bg)
	tracker := rt.ciGates()
	slot, refusedStatus, refused := tracker.begin(job, cancel, rt.ciGateMaxWaits(ctx))
	if slot == nil {
		cancel(nil)
		return refusedStatus, refused
	}
	stopRoot := context.AfterFunc(tracker.root, func() { cancel(errCIGateShutdown) })
	markCIGateAccepted(ctx)
	go func() {
		defer tracker.wg.Done()
		defer stopRoot()
		defer cancel(nil)
		defer tracker.claim(slot)
		defer func() {
			if r := recover(); r != nil {
				rt.logger.Error("api: ci gate: background job panicked", slog.String("name", job.name), slog.Any("panic", r))
			}
		}()
		rt.runGatedJob(gctx, bg, tracker, slot, job)
	}()
	return http.StatusAccepted, "accepted: waiting for CI before deploying " + job.label + "\n"
}

// resolveGateSHA retries job.resolve inside the wait budget. A non-empty reason
// means the job must not run; interrupted says no final verdict was reached.
func (rt *Router) resolveGateSHA(ctx context.Context, job ciGateJob) (sha, reason string, interrupted bool) {
	cfg := cigate.ConfigFromEnv()
	var lastErr error
	rctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()
	for {
		got, err := job.resolve(rctx)
		if err == nil && gitSHAPattern.MatchString(got) {
			return got, "", false
		}
		lastErr = err
		var terminal *cigate.TerminalError
		if errors.As(err, &terminal) {
			return "", "the release tag cannot be resolved for the CI gate", false
		}
		timer := time.NewTimer(cfg.PollInterval)
		select {
		case <-rctx.Done():
			timer.Stop()
			if cause := context.Cause(ctx); errors.Is(cause, errCIGateSuperseded) || errors.Is(cause, errCIGateShutdown) {
				return "", gateCauseReason(ctx, cause), true
			}
			if lastErr != nil {
				rt.logger.Warn("api: ci gate: release tag could not be resolved", slog.String("name", job.name), slog.String("tag", job.tag), slog.String("error", strings.ReplaceAll(lastErr.Error(), job.gs.RepoURL, "<repo>")))
			}
			return "", "the release tag could not be resolved in time", false
		case <-timer.C:
		}
	}
}

type ciGateRetryKey struct{}

// gateCauseReason words why a wait ended; a shutdown with no head to restore says nothing retries it.
func gateCauseReason(ctx context.Context, cause error) string {
	if errors.Is(cause, errCIGateShutdown) && ctx.Value(ciGateRetryKey{}) == nil {
		return cause.Error() + ", and nothing retries it automatically"
	}
	return cause.Error()
}

// endedWait handles a gate that ended without deploying: a final verdict is
// remembered, a shutdown interruption is handed back for a retry.
func endedWait(gctx context.Context, job ciGateJob, interrupted bool) {
	switch {
	case !interrupted && job.onDecided != nil:
		job.onDecided()
	case interrupted && errors.Is(context.Cause(gctx), errCIGateShutdown) && job.onShutdown != nil:
		job.onShutdown()
	}
}

func (rt *Router) runGatedJob(gctx, bg context.Context, tracker *ciGateTracker, slot *ciGateSlot, job ciGateJob) {
	if job.onShutdown != nil {
		gctx = context.WithValue(gctx, ciGateRetryKey{}, true)
	}
	if job.resolve != nil {
		sha, reason, interrupted := rt.resolveGateSHA(gctx, job)
		if reason != "" {
			rt.skipForCIGate(bg, job.name, job.label, reason, job.source)
			endedWait(gctx, job, interrupted)
			return
		}
		job.gateSHA = sha
	}
	msg, interrupted := rt.gateOnCIAs(gctx, job.name, job.gs, job.gateSHA, job.tag, job.source)
	if msg != "" {
		endedWait(gctx, job, interrupted)
		return
	}
	// Passing is not enough: a newer push that arrived meanwhile owns the app now.
	if !tracker.claim(slot) {
		rt.skipForCIGate(bg, job.name, job.gateSHA, errCIGateSuperseded.Error(), job.source)
		return
	}
	if reason := rt.sourceMovedReason(bg, job); reason != "" {
		rt.skipForCIGate(bg, job.name, job.gateSHA, reason, job.source)
		return
	}
	job.run(bg)
	if o := webhookOutcomeFrom(bg); o != nil && o.AttemptID != "" {
		rt.kickDeployQueue(bg)
	}
}

// sourceMovedReason says why a finished wait must not deploy: its commit belongs to an address
// or branch the app no longer uses. A deploy of another branch picked on purpose keeps running.
func (rt *Router) sourceMovedReason(ctx context.Context, job ciGateJob) string {
	if !job.hadSource {
		return ""
	}
	cur, err := rt.gitSources.GetGitSource(ctx, job.name)
	switch {
	case errors.Is(err, store.ErrGitSourceNotFound):
		return "the repository was disconnected while CI ran"
	case err != nil:
		return "the git source could not be read"
	case !sameRepoURL(cur.RepoURL, job.gs.RepoURL):
		return "the repository address changed while CI ran"
	case job.onSavedBranch && gateRef(cur.Branch) != job.ref:
		return "the deploy branch changed while CI ran"
	}
	return ""
}

// startGatedBranchDeploy gates a deploy of a branch head that a schedule, build
// hook or PR comment resolved. Rollbacks, previews, branch deploys and the
// built-in git push remote stay ungated: they deploy a commit someone picked
// on purpose or never reach production.
func (rt *Router) startGatedBranchDeploy(ctx context.Context, name string, gs store.GitSource, sha, source string) (int, string) {
	return rt.startGatedJob(ctx, ciGateJob{
		name: name, gs: gs, gateSHA: sha, sha: sha, label: webhookShortSHA(sha), source: source, ref: gateRef(gs.Branch),
		run: func(c context.Context) {
			hr := gatedBranchHeldRequest(c, gs, sha)
			if held, msg := rt.holdIfFrozen(c, name, hr, name+":"+sha, source); held {
				if strings.HasPrefix(msg, "refused:") {
					// Nothing noted a head for this trigger, so a visible failed attempt is the retry cue.
					rt.logger.Warn("api: ci gate: gated branch deploy refused", slog.String("name", name), slog.String("message", strings.TrimSpace(msg)))
					rt.recordCIGateSkip(c, name, sha, gatedRefusalReason(msg), source)
				}
				return
			}
			if held, _, herr := rt.holdGitProtected(c, name, hr, sha, source); held {
				if herr != nil {
					rt.logger.Warn("api: ci gate: gated branch deploy not filed for approval", slog.String("name", name), slog.String("error", herr.Error()))
					rt.recordCIGateSkip(c, name, sha, "the deploy approval could not be filed", source)
				}
				return
			}
			handled, _, msg, release := rt.queueIfBusy(c, name, gs, hr, name+":"+sha)
			defer release()
			if handled {
				if holdCheckFailed(msg) {
					rt.recordCIGateSkip(c, name, sha, gatedRefusalReason(msg), source)
				}
				return
			}
			status, msg := rt.deployFromGitSourceAs(withStartRelease(c, release), name, gs, sha, sha, rt.nextOrder(c, name, sha, "", time.Time{}), source)
			if status >= http.StatusBadRequest {
				rt.logger.Warn("api: ci gate: gated branch deploy failed", slog.String("name", name), slog.Int("status", status), slog.String("message", strings.TrimSpace(msg)))
			}
		},
	})
}

// gatedBranchHeldRequest carries an accepted freeze override, so a deploy
// queued behind a running one does not wait for the freeze to end.
func gatedBranchHeldRequest(ctx context.Context, gs store.GitSource, sha string) deploy.HeldRequest {
	return deploy.HeldRequest{Kind: deploy.HeldKindGit, CheckoutRef: sha, CommitLabel: sha, CommitSHA: sha, Branch: gs.Branch, BuildArgs: extraBuildArgsFrom(ctx), FreezeNote: freezeOverrideNoteFrom(ctx)}
}

// gatedPushEvent makes a tag push deploy the very commit that was gated, never
// a different object the payload names.
func gatedPushEvent(ev webhook.PushEvent, gateSHA string) webhook.PushEvent {
	if strings.HasPrefix(ev.Ref, "refs/tags/") {
		ev.After = gateSHA
	}
	return ev
}

// startGatedPush gates a push already adjusted by gatedPushEvent.
// prevHead is the head the poller had before this push, or "" when none can be restored.
func (rt *Router) startGatedPush(ctx context.Context, name string, gs store.GitSource, ev webhook.PushEvent, gateSHA, prevHead string) (int, string) {
	tag, isTag := strings.CutPrefix(ev.Ref, "refs/tags/")
	if !isTag {
		tag = ""
	}
	return rt.startGatedJob(ctx, ciGateJob{
		name: name, gs: gs, gateSHA: gateSHA, tag: tag,
		sha: ev.After, before: ev.Before, commitAt: ev.HeadCommitAt, label: ev.After, ref: gateRef(ev.Ref),
		onShutdown: rt.headRollback(name, gs, ev.Ref, ev.After, prevHead),
		run:        func(c context.Context) { rt.deployGatedPush(c, name, gs, ev, prevHead) },
	})
}

// headRollback returns what restores the poller's previous head after a shutdown
// interruption, so the next poll gates the push again; nil when no poller covers the ref.
func (rt *Router) headRollback(name string, gs store.GitSource, ref, after, prevHead string) func() {
	if rt.gitRel == nil || prevHead == "" || prevHead == after || !gitPollerFollows(gs) || gateRef(ref) != gateRef(gs.Branch) {
		return nil
	}
	return func() { rt.rollbackHead(context.Background(), name, after, prevHead) }
}

// startGatedTagResolve gates a tag push that names no commit: the tag is resolved
// inside the job and that commit is gated and deployed, never the tag object.
func (rt *Router) startGatedTagResolve(ctx context.Context, name string, gs store.GitSource, ev webhook.PushEvent) (int, string) {
	tag := strings.TrimPrefix(ev.Ref, "refs/tags/")
	var pinned string
	return rt.startGatedJob(ctx, ciGateJob{
		name: name, gs: gs, tag: tag, sha: "tag:" + tag, label: tag, ref: ev.Ref,
		resolve: rt.tagPinner(name, gs, tag, &pinned),
		run:     func(c context.Context) { rt.deployGatedPush(c, name, gs, gatedPushEvent(ev, pinned), "") },
	})
}

// tagPinner resolves tag to its commit over https only, storing it in pinned.
func (rt *Router) tagPinner(name string, gs store.GitSource, tag string, pinned *string) func(context.Context) (string, error) {
	return func(c context.Context) (string, error) {
		if !ciGateHTTPS(gs.RepoURL) {
			return "", &cigate.TerminalError{Reason: msgCIProviderUnreadable}
		}
		token, _, err := rt.deployCredentialAt(c, name, gs.RepoURL)
		if errors.Is(err, errGitSourceMoved) {
			return "", &cigate.TerminalError{Reason: err.Error()}
		}
		if err != nil {
			return "", fmt.Errorf("resolve deploy token: %w", err)
		}
		sha, err := resolveReleaseTagSHA(c, gs.RepoURL, tag, token)
		*pinned = sha
		return sha, err
	}
}

// deployGatedPush runs the hold-and-enqueue half of admission after the gate
// passed, so a freeze or approval requirement that began during the wait applies.
func (rt *Router) deployGatedPush(ctx context.Context, name string, gs store.GitSource, ev webhook.PushEvent, prevHead string) {
	if status, msg, handled := rt.admitGitPush(ctx, name, ev); handled {
		if status >= http.StatusBadRequest {
			rt.deferGatedPush(ctx, name, gs, ev, prevHead, msg)
			rt.logger.Warn("api: ci gate: gated push not admitted", slog.String("name", name), slog.Int("status", status), slog.String("message", msg))
		}
		return
	}
	handled, status, msg, release := rt.queueIfBusy(ctx, name, gs, deploy.HeldRequest{Kind: deploy.HeldKindGit, CheckoutRef: ev.After, CommitLabel: ev.After, CommitSHA: ev.After, Before: ev.Before, CommitAt: ev.HeadCommitAt, Branch: strings.TrimPrefix(ev.Ref, "refs/heads/")}, name+":"+ev.After)
	defer release()
	if handled {
		if status >= http.StatusBadRequest {
			rt.deferGatedPush(ctx, name, gs, ev, prevHead, msg)
		}
		return
	}
	status, msg = rt.deployFromGitSource(withStartRelease(ctx, release), name, gs, ev.After, ev.After, rt.nextOrder(ctx, name, ev.After, ev.Before, ev.HeadCommitAt))
	if status >= http.StatusBadRequest {
		rt.logger.Warn("api: ci gate: gated deploy failed", slog.String("name", name), slog.Int("status", status), slog.String("message", msg))
	}
}

// deferGatedPush records why a gated push did not start and leaves its commit to the poller.
func (rt *Router) deferGatedPush(ctx context.Context, name string, gs store.GitSource, ev webhook.PushEvent, prevHead, msg string) {
	// Record the attempt before restoring the head, so a poll in between never sees a pending commit and drops it.
	rt.recordCIGateSkip(ctx, name, ev.After, gatedRefusalReason(msg), store.DeployAttemptSourceWebhook)
	if undo := rt.headRollback(name, gs, ev.Ref, ev.After, prevHead); undo != nil {
		undo()
	}
}

// gateRef is the one spelling of a wait's ref: a branch name or full ref, or an
// empty branch (the default), all map to refs/heads/<branch>; tags pass through.
func gateRef(ref string) string {
	if strings.HasPrefix(ref, "refs/tags/") {
		return ref
	}
	b := strings.TrimPrefix(ref, "refs/heads/")
	if b == "" {
		b = webhook.DefaultBranch
	}
	return "refs/heads/" + b
}

// gatedRefusalReason names why a gated deploy was refused after CI passed, so the skip record explains it.
func gatedRefusalReason(msg string) string {
	if strings.HasPrefix(msg, freezeCheckFailedPrefix) {
		return "the deploy freeze could not be checked"
	}
	if strings.HasPrefix(msg, serverCheckFailedPrefix) {
		return "the app's server could not be checked"
	}
	if strings.HasPrefix(msg, orderCheckFailedPrefix) {
		return "the deploy history could not be read"
	}
	if strings.HasPrefix(msg, queueFailedPrefix) {
		return "the deploy could not be queued behind the running one"
	}
	if strings.HasPrefix(msg, emergencyLockRefusal) {
		return "deploys are locked by an emergency lock"
	}
	return "the deploy could not be started, push again or deploy it by hand"
}
