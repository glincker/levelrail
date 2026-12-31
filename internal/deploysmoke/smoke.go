// Package deploysmoke asks a running app for a list of paths and reports
// whether each one answered as expected. It only ever dials the app itself.
package deploysmoke

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/meshpath"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/probe"
)

// DefaultStatus is what a check expects when it names no status. Redirects
// count as an answer because they are never followed.
const DefaultStatus = "200-399"

// maxContainsBytes bounds the body text a check may ask for.
const maxContainsBytes = 256

// Normalize validates checks and fills in the default status.
func Normalize(checks []store.SmokeCheck, limit int) ([]store.SmokeCheck, error) {
	if len(checks) > limit {
		return nil, fmt.Errorf("at most %d smoke checks per app, got %d", limit, len(checks))
	}
	out := make([]store.SmokeCheck, 0, len(checks))
	seen := map[string]bool{}
	for _, c := range checks {
		path := strings.TrimSpace(c.Path)
		if err := validatePath(path); err != nil {
			return nil, err
		}
		if seen[path] {
			return nil, fmt.Errorf("path %q is listed twice", path)
		}
		seen[path] = true
		status := strings.TrimSpace(c.Status)
		if status == "" {
			status = DefaultStatus
		}
		if _, err := probe.ParseStatusSet(status); err != nil {
			return nil, fmt.Errorf("path %q: %w", path, err)
		}
		if err := validateContains(c.Contains); err != nil {
			return nil, fmt.Errorf("path %q: %w", path, err)
		}
		out = append(out, store.SmokeCheck{Path: path, Status: status, Contains: c.Contains})
	}
	return out, nil
}

func validateContains(text string) error {
	if len(text) > maxContainsBytes {
		return fmt.Errorf("contains must be at most %d bytes, got %d", maxContainsBytes, len(text))
	}
	if secretmask.Mask(text) != text {
		return errors.New("contains looks like it holds a credential: everyone who can read the app can read its smoke checks")
	}
	return nil
}

// validatePath keeps a check on the app: no host, no scheme, no credential.
func validatePath(path string) error {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return fmt.Errorf("path %q must start with a single / and name a path of this app, not a URL", path)
	}
	if strings.ContainsFunc(path, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) || strings.ContainsAny(path, `\#`) {
		return fmt.Errorf("path %q must not contain spaces, control characters, a backslash or #", path)
	}
	if _, err := url.ParseRequestURI(path); err != nil {
		return fmt.Errorf("path %q is not a valid URL path", path)
	}
	if secretmask.Mask(path) != path {
		return errors.New("a path looks like it contains a credential: everyone who can read the app can read its smoke checks")
	}
	return nil
}

// Runner resolves an app's container and asks it.
type Runner struct {
	Runtime     func(nodeID string) (docker.Runtime, error)
	Paths       meshpath.Resolver
	LocalNodeID string
}

// Report is the outcome of one pass over an app's checks.
type Report struct {
	Status  string
	Message string
	Results []store.SmokeResult
}

// Run asks svc for every check once. A container other than containerID is
// not the release that was judged, so it is skipped; empty turns that off.
// The report is masked: an error can quote what the app answered.
func (r *Runner) Run(ctx context.Context, svc store.DesiredService, checks []store.SmokeCheck, timeout time.Duration, containerID string) Report {
	rep := r.ask(ctx, svc, checks, timeout, containerID)
	rep.Message = secretmask.Mask(rep.Message)
	for i := range rep.Results {
		rep.Results[i].Error = secretmask.Mask(rep.Results[i].Error)
	}
	return rep
}

func (r *Runner) ask(ctx context.Context, svc store.DesiredService, checks []store.SmokeCheck, timeout time.Duration, containerID string) Report {
	target, unproven, err := r.target(ctx, svc, timeout, containerID)
	if err != nil {
		return Report{Status: store.SmokeSkipped, Message: err.Error()}
	}
	results := make([]store.SmokeResult, len(checks))
	kinds := make([]probe.FailureKind, len(checks))
	var wg sync.WaitGroup
	for i, c := range checks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], kinds[i] = checkOne(ctx, target, c, timeout)
		}()
	}
	wg.Wait()
	if unproven {
		excuseUnreached(results, kinds)
	}
	return summarize(results)
}

// target finds the app's first container. unproven is true when the dial goes
// over the mesh, where a refused connection can also be a broken tunnel.
func (r *Runner) target(ctx context.Context, svc store.DesiredService, timeout time.Duration, containerID string) (t probe.Target, unproven bool, err error) {
	if svc.Port == 0 {
		return t, false, errors.New("the app has no port, so there is nothing to ask")
	}
	nodeID := svc.NodeID
	if nodeID == r.LocalNodeID {
		nodeID = ""
	}
	rt, err := r.Runtime(nodeID)
	if err != nil {
		return t, false, fmt.Errorf("the app's server is not reachable: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	state, err := rt.InspectByName(ctx, application.ReplicaContainerName(svc.Name, application.NameImage(svc), svc.RestartNonce, 0))
	if err != nil {
		return t, false, fmt.Errorf("read the app's container: %w", err)
	}
	if state == nil || !state.Running || state.Paused {
		return t, false, errors.New("the app has no running container")
	}
	if containerID != "" && state.ID != containerID {
		return t, false, errors.New("the container was replaced after this deploy took traffic")
	}
	t, err = application.PortProbeTarget(ctx, r.Paths, rt, state, svc.Port, nodeID)
	if err != nil {
		return t, false, err
	}
	if t.Remote != nil {
		t.Remote = RemoteOnly{t.Remote}
	}
	return t, nodeID != "" && t.Remote == nil, nil
}

// RemoteOnly hides ErrRemoteUnsupported, which would make the prober dial this host's loopback instead.
type RemoteOnly struct{ probe.RemoteChecker }

// CheckRemote implements probe.RemoteChecker.
func (c RemoteOnly) CheckRemote(ctx context.Context, addr string, cfg probe.Config) error {
	err := c.RemoteChecker.CheckRemote(ctx, addr, cfg)
	if errors.Is(err, probe.ErrRemoteUnsupported) {
		return errors.New("the node's agent can no longer run probes")
	}
	return err
}

func checkOne(ctx context.Context, target probe.Target, c store.SmokeCheck, timeout time.Duration) (store.SmokeResult, probe.FailureKind) {
	res := store.SmokeResult{Path: c.Path, Expected: c.Status, Outcome: store.SmokePassed}
	prober := probe.New(nil, nil, probe.Limits{}, probe.WithOnAttempt(func(a probe.Attempt) {
		res.Code, res.LatencyMs = a.StatusCode, a.Latency.Milliseconds()
	}))
	follow := false
	err := prober.Check(ctx, target, probe.Config{Path: c.Path, ExpectedStatus: c.Status, BodyContains: c.Contains, Timeout: timeout, FollowRedirects: &follow})
	if err == nil {
		// The node's agent answers with a status only, so a pass would claim too much.
		if c.Contains != "" && target.Remote != nil {
			res.Outcome, res.Error = store.SmokeSkipped, "the status matched, but the body text cannot be checked through the node's agent"
		}
		return res, ""
	}
	var failure *probe.Failure
	// Only an answer about the app counts: an agent that is gone or a
	// canceled run says nothing about the release.
	if !errors.As(err, &failure) || ctx.Err() != nil {
		res.Outcome, res.Error = store.SmokeSkipped, err.Error()
		return res, ""
	}
	res.Outcome, res.Error = store.SmokeFailed, failure.Reason
	if failure.Kind == probe.FailureRedirect {
		// The probe hint names settings a smoke check does not have.
		reason, _, _ := strings.Cut(failure.Reason, "; set ")
		res.Error = reason + ", expected " + c.Status
	}
	return res, failure.Kind
}

// excuseUnreached turns connection failures into skips unless another path
// answered, which proves the way to the app works.
func excuseUnreached(results []store.SmokeResult, kinds []probe.FailureKind) {
	unreached := func(k probe.FailureKind) bool { return k == probe.FailureConnect || k == probe.FailureTimeout }
	for i, r := range results {
		if r.Outcome == store.SmokePassed || (r.Outcome == store.SmokeFailed && !unreached(kinds[i])) {
			return
		}
	}
	for i := range results {
		results[i].Outcome = store.SmokeSkipped
	}
}

func summarize(results []store.SmokeResult) Report {
	rep := Report{Status: store.SmokePassed, Results: results}
	failed, first := 0, ""
	for _, r := range results {
		switch r.Outcome {
		case store.SmokeFailed:
			if failed == 0 {
				first = r.Path + ": " + r.Error
			}
			failed++
			rep.Status = store.SmokeFailed
		case store.SmokeSkipped:
			if rep.Status == store.SmokePassed {
				rep.Status, rep.Message = store.SmokeSkipped, "the app could not be asked: "+r.Error
			}
		}
	}
	switch rep.Status {
	case store.SmokeFailed:
		rep.Message = fmt.Sprintf("%d of %d smoke checks failed, first %s", failed, len(results), first)
	case store.SmokePassed:
		rep.Message = fmt.Sprintf("%d of %d smoke checks passed", len(results), len(results))
	}
	return rep
}
