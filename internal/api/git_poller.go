package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envGitPollJitter = "APP_GIT_POLL_JITTER"

	defaultGitPollInterval    = 5 * time.Minute
	defaultGitPollJitter      = 0.2
	defaultGitPollConcurrency = 4
	defaultGitPollMaxBackoff  = time.Hour
	gitPollHeadTimeout        = 30 * time.Second
	gitPollSourceTimeout      = 2 * time.Minute

	gitPollReason = "detected by poll, webhook not received"
)

type gitPollConfig struct {
	Enabled     bool
	Interval    time.Duration
	Jitter      float64
	Concurrency int
	MaxBackoff  time.Duration
}

// gitPollConfig resolves the poller settings on every tick so a change in
// settings applies live. Jitter stays env-only because it is a safety spread.
func (rt *Router) gitPollConfig(ctx context.Context) gitPollConfig {
	c := gitPollConfig{Enabled: true, Interval: defaultGitPollInterval, Jitter: defaultGitPollJitter, Concurrency: defaultGitPollConcurrency, MaxBackoff: defaultGitPollMaxBackoff}
	if f, err := strconv.ParseFloat(os.Getenv(envGitPollJitter), 64); err == nil && f >= 0 && f <= 1 {
		c.Jitter = f
	}
	rs := rt.runtimeSettings
	if rs == nil {
		return c
	}
	c.Enabled = rs.Bool(ctx, runtimesettings.KeyGitPollEnabled)
	if d := rs.Duration(ctx, runtimesettings.KeyGitPollInterval); d > 0 {
		c.Interval = d
	}
	if n := rs.Int(ctx, runtimesettings.KeyGitPollConcurrency); n > 0 {
		c.Concurrency = n
	}
	if d := rs.Duration(ctx, runtimesettings.KeyGitPollMaxBackoff); d > 0 {
		c.MaxBackoff = d
	}
	return c
}

// gitPollState is the poller's per-source memory: when to look again and how
// many failures in a row, so a failing or rate limited host is backed off.
type gitPollState struct {
	mu       sync.Mutex
	next     map[string]time.Time
	failures map[string]int
}

func newGitPollState() *gitPollState {
	return &gitPollState{next: map[string]time.Time{}, failures: map[string]int{}}
}

func (s *gitPollState) due(name string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !now.Before(s.next[name])
}

func (s *gitPollState) schedule(name string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next[name] = at
}

func (s *gitPollState) fail(name string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failures[name]++
	return s.failures[name]
}

func (s *gitPollState) ok(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.failures, name)
}

func (c gitPollConfig) jittered(base time.Duration) time.Duration {
	if c.Jitter <= 0 {
		return base
	}
	spread := float64(base) * c.Jitter
	return base + time.Duration((rand.Float64()*2-1)*spread) //nolint:gosec,forbidigo // jitter only spreads polls in time
}

func (c gitPollConfig) backoff(failures int, retryAfter time.Duration) time.Duration {
	d := c.Interval
	for range min(failures, 10) {
		d *= 2
		if d >= c.MaxBackoff {
			d = c.MaxBackoff
			break
		}
	}
	return max(d, retryAfter)
}

// RunGitPoller periodically compares each git source's remote branch head
// with what it last saw and queues a deploy when a webhook was missed. It
// returns at once and polls until ctx is cancelled. Builds never run here: a
// missed head is queued like a webhook push and the deploy queue runs it.
func (rt *Router) RunGitPoller(ctx context.Context) {
	state := newGitPollState()
	cfg := rt.gitPollConfig(ctx)
	loop := footprint.Track("git-poller", cfg.Interval)
	context.AfterFunc(ctx, loop.Active())
	// A disabled poller keeps this cheap tick so enabling it later needs no restart.
	wait := func(context.Context) time.Duration { return max(cfg.Interval/4, time.Second) }
	footprint.AfterVar(ctx, 0, wait, func(ctx context.Context) {
		cfg = rt.gitPollConfig(ctx)
		if cfg.Enabled {
			start := time.Now()
			rt.pollGitSourcesOnce(ctx, cfg, state, start)
			loop.Observe(start, nil)
		}
	})
}

// pollGitSourcesOnce polls every due auto-deploy git source with bounded concurrency.
func (rt *Router) pollGitSourcesOnce(ctx context.Context, cfg gitPollConfig, state *gitPollState, now time.Time) {
	if rt.gitSources == nil || ctx.Err() != nil {
		return
	}
	sources, err := rt.gitSources.ListGitSources(ctx)
	if err != nil {
		rt.logger.Warn("api: git poller: list git sources failed", slog.String("error", err.Error()))
		return
	}
	sem := make(chan struct{}, cfg.Concurrency)
	var wg sync.WaitGroup
	for _, s := range sources {
		if !state.due(s.ServiceName, now) {
			continue
		}
		state.schedule(s.ServiceName, now.Add(cfg.jittered(cfg.Interval)))
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			sctx, cancel := context.WithTimeout(ctx, gitPollSourceTimeout)
			defer cancel()
			rt.pollGitSource(sctx, cfg, state, s.ServiceName)
		}()
	}
	wg.Wait()
}

// gitPollProviderRateLimited reports a provider connection that is rate limited right now.
func (rt *Router) gitPollProviderRateLimited(ctx context.Context, gs store.GitSource) (time.Duration, bool) {
	host, _ := repoHostAndPath(gs.RepoURL)
	var keys []string
	if rt.githubInstanceHost(ctx) == host {
		keys = append(keys, gitProviderGitHub)
	}
	for _, p := range connectionGitProviders {
		if c, err := rt.gitConnForRepo(ctx, p, gs.RepoURL, gs.ConnectionID); err == nil {
			keys = append(keys, c.ID)
		}
	}
	for _, k := range keys {
		if h := rt.gitConnHealth(ctx, k); h.Status == store.GitConnRateLimited && h.NextCheckAt != nil {
			return time.Until(*h.NextCheckAt), true
		}
	}
	return 0, false
}

func (rt *Router) githubInstanceHost(ctx context.Context) string {
	conn, err := rt.githubApp.GetGitHubAppConnection(ctx)
	if err != nil {
		return ""
	}
	if conn.InstanceURL == "" {
		return "github.com"
	}
	return repoURLHost(conn.InstanceURL)
}

// gitPollerFollows reports whether the poller watches gs. A compose source deploys from
// webhooks and deploy-now only, and one head cannot stand for a pattern of branches.
func gitPollerFollows(gs store.GitSource) bool {
	return effectiveGitSourceTriggerMode(gs.TriggerMode) == spec.TriggerModePush && gs.BranchPattern == "" && gs.ComposePath == ""
}

// pollGitSource looks at one source's remote head. It never polls a source
// whose auto-deploy is off (release mode), and records the poll either way.
func (rt *Router) pollGitSource(ctx context.Context, cfg gitPollConfig, state *gitPollState, name string) {
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil || gs == nil {
		return
	}
	if !gitPollerFollows(*gs) {
		return
	}
	now := time.Now()
	if wait, limited := rt.gitPollProviderRateLimited(ctx, *gs); limited {
		state.schedule(name, now.Add(cfg.backoff(0, wait)))
		return
	}

	head, usedToken, err := rt.gitPollHead(ctx, name, *gs)
	if err != nil {
		retry := time.Duration(0)
		if rl, ok := gitprovider.AsRateLimit(err); ok {
			retry = time.Until(rl.NextCheck)
		}
		state.schedule(name, now.Add(cfg.backoff(state.fail(name), retry)))
		cause := ""
		if _, limited := gitprovider.AsRateLimit(err); !limited {
			cause = pollCausePrefix(err, usedToken)
		}
		rt.recordPoll(ctx, name, now, cause+clipError(err))
		rt.logger.Warn("api: git poller: resolve branch head failed", slog.String("name", name), slog.String("error", err.Error()))
		return
	}
	state.ok(name)
	rt.recordPoll(ctx, name, now, "")
	if err := rt.handlePolledHead(ctx, name, *gs, head); err != nil {
		rt.logger.Warn("api: git poller: queue missed deploy failed", slog.String("name", name), slog.String("head", webhookShortSHA(head)), slog.String("error", err.Error()))
	}
}

// gitPollHead also reports whether a token was sent, which decides what a refusal means.
func (rt *Router) gitPollHead(ctx context.Context, name string, gs store.GitSource) (head string, usedToken bool, err error) {
	token, err := rt.resolveGitSourceDeployToken(ctx, name)
	if err != nil {
		return "", false, fmt.Errorf("resolve deploy token: %w", err)
	}
	hctx, cancel := context.WithTimeout(ctx, gitPollHeadTimeout)
	defer cancel()
	head, err = rt.resolveBranchSHA(rt.gitAuthCtx(hctx, name, gs.RepoURL), gs.RepoURL, gs.Branch, token)
	if err != nil {
		return "", token != "", fmt.Errorf("resolve head: %w", err)
	}
	return head, token != "", nil
}

// polledSourceUnmoved reports whether name still follows the address gs was polled at. A failed
// lookup counts as moved, so the head stays unseen for the next poll. Callers hold gitEnqueueMu.
func (rt *Router) polledSourceUnmoved(ctx context.Context, name string, gs store.GitSource) bool {
	cur, err := rt.gitSources.GetGitSource(ctx, name)
	return err == nil && cur != nil && cur.RepoURL == gs.RepoURL && cur.Branch == gs.Branch
}

// notePolledHead remembers head unless the source moved to another address meanwhile.
func (rt *Router) notePolledHead(ctx context.Context, name string, gs store.GitSource, head string) error {
	rt.gitEnqueueMu.Lock()
	defer rt.gitEnqueueMu.Unlock()
	if !rt.polledSourceUnmoved(ctx, name, gs) {
		return nil
	}
	return rt.gitRel.NoteGitSourceHead(ctx, name, head, time.Now(), false)
}

func (rt *Router) recordPoll(ctx context.Context, name string, at time.Time, pollErr string) {
	if rt.gitRel == nil {
		return
	}
	if err := rt.gitRel.SetGitSourcePollResult(ctx, name, at, pollErr); err != nil {
		rt.logger.Warn("api: git poller: record poll failed", slog.String("name", name), slog.String("error", err.Error()))
	}
}

// handlePolledHead queues a deploy for head when nothing has seen it yet. The
// first head seen for a source is only remembered: it cannot be told apart
// from a deliberate rollback, so it is never deployed. Later heads that no
// webhook delivered are deployed once, deduped by commit SHA against webhooks.
func (rt *Router) handlePolledHead(ctx context.Context, name string, gs store.GitSource, head string) error {
	// One polled branch head cannot stand for a pattern of branches; it would undo pattern deploys.
	if rt.gitRel == nil || head == "" || gs.BranchPattern != "" {
		return nil
	}
	rel, err := rt.gitRel.GetGitSourceReliability(ctx, name)
	if err != nil {
		return fmt.Errorf("load poll state: %w", err)
	}
	if rel.LastSeenHead == head {
		return nil
	}
	if rel.LastSeenHead == "" {
		return rt.notePolledHead(ctx, name, gs, head)
	}
	if rt.builder == nil || rt.deploySafety == nil {
		return nil
	}

	if ciGateApplies(gs, head) {
		before := rel.LastSeenHead
		// The head is noted only after a decision, so a shutdown, a DB error or a failed
		// enqueue leaves it for the next poll to retry.
		noteDecided := func(c context.Context) {
			if err := rt.notePolledHead(context.WithoutCancel(c), name, gs, head); err != nil {
				rt.logger.Warn("api: git poller: remember head failed", slog.String("name", name), slog.String("error", err.Error()))
			}
		}
		rt.startGatedJob(ctx, ciGateJob{
			name: name, gs: gs, gateSHA: head, tag: "", sha: head, before: before, label: webhookShortSHA(head),
			source:    store.DeployAttemptSourcePoll,
			ref:       gateRef(gs.Branch),
			onDecided: func() { noteDecided(ctx) },
			// The head stays un-noted, so the next poll retries it.
			onShutdown: func() {},
			run: func(c context.Context) {
				if err := rt.enqueuePolledHead(c, name, gs, head, before); err != nil {
					rt.logger.Warn("api: git poller: gated head not queued", slog.String("name", name), slog.String("error", err.Error()))
				}
			},
		})
		return nil
	}
	return rt.enqueuePolledHead(ctx, name, gs, head, rel.LastSeenHead)
}

// enqueuePolledHead dedupes, holds and queues a polled head, after the CI gate when one applies.
func (rt *Router) enqueuePolledHead(ctx context.Context, name string, gs store.GitSource, head, before string) error {
	rt.gitEnqueueMu.Lock()
	defer rt.gitEnqueueMu.Unlock()
	// A repoint during the poll or the CI wait makes head belong to the old address.
	if !rt.polledSourceUnmoved(ctx, name, gs) {
		return nil
	}
	pending, err := rt.pendingCommit(ctx, name, head)
	if err != nil {
		return fmt.Errorf("check pending deploys: %w", err)
	}
	state, err := rt.commitDeployState(ctx, name, head)
	if err != nil {
		return fmt.Errorf("check deployed commit: %w", err)
	}
	if pending || state != "" {
		return rt.gitRel.NoteGitSourceHead(ctx, name, head, time.Now(), false)
	}
	reason, err := rt.staleGitDelivery(ctx, name, head, before, time.Time{})
	if err != nil {
		// Leave the head unseen so the next poll retries.
		return fmt.Errorf("check deploy order: %w", err)
	}
	if reason != "" {
		rt.logger.Info("api: git poller: head is older than what is deployed or queued", slog.String("name", name), slog.String("reason", reason))
		return rt.gitRel.NoteGitSourceHead(ctx, name, head, time.Now(), false)
	}
	hr := deploy.HeldRequest{Kind: deploy.HeldKindGit, CheckoutRef: head, CommitLabel: head, CommitSHA: head, Before: before, Branch: gs.Branch}
	if held, msg := rt.holdIfFrozen(ctx, name, hr, name+":"+head, store.DeployAttemptSourcePoll); held {
		if holdCheckFailed(msg) {
			// Leave the head unseen so the next poll retries once the freeze check works.
			return errors.New(strings.TrimSpace(msg))
		}
		return rt.gitRel.NoteGitSourceHead(ctx, name, head, time.Now(), false)
	}
	if handled, status, msg := rt.holdIfProtected(ctx, name, hr, name+":"+head, store.DeployAttemptSourcePoll, SystemApprovalActor); handled {
		if status >= http.StatusBadRequest {
			return errors.New(strings.TrimSpace(msg))
		}
		return rt.gitRel.NoteGitSourceHead(ctx, name, head, time.Now(), false)
	}
	existing, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return fmt.Errorf("load app: %w", err)
	}
	rt.buildStartMu.Lock()
	id, err := rt.enqueueDeploy(ctx, *existing, store.DeployAttemptSourcePoll, name+":"+head, hr)
	rt.buildStartMu.Unlock()
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return fmt.Errorf("enqueue deploy: %w", err)
	}
	if err := rt.gitRel.NoteGitSourceHead(ctx, name, head, time.Now(), false); err != nil {
		return fmt.Errorf("remember head: %w", err)
	}
	rt.logger.Info("api: git poller: missed webhook, deploy queued", slog.String("name", name), slog.String("attempt_id", id), slog.String("head", webhookShortSHA(head)), slog.String("reason", gitPollReason))
	rt.kickDeployQueue(ctx)
	return nil
}
