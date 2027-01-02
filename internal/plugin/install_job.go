package plugin

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
	"sort"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/safego"
)

// Install job states and the stage names an install walks through.
const (
	JobQueued      = "queued"
	JobDownloading = "downloading"
	JobVerifying   = "verifying"
	JobInstalling  = "installing"
	JobStarting    = "starting"
	JobReady       = "ready"
	JobFailed      = "failed"
	JobRolledBack  = "rolled_back"

	StepDownload = JobDownloading
	StepVerify   = JobVerifying
	StepInstall  = JobInstalling
	StepStart    = JobStarting

	stepPending = "pending"
	stepRunning = "running"
	stepDone    = "done"
	stepFailed  = "failed"
	stepSkipped = "skipped"

	// AuditInstallJob* record job start, finish and failure. Details never carry secrets.
	AuditInstallJobStart  = "plugin.install_job_start"
	AuditInstallJobFinish = "plugin.install_job_finish"
	AuditInstallJobFail   = "plugin.install_job_fail"

	maxJobError = 300
)

var (
	// ErrInstallInProgress means another install job already runs for that plugin id.
	ErrInstallInProgress = errors.New("plugin: an install for this plugin is already running")
	// ErrTooManyInstalls means the concurrent job cap is reached.
	ErrTooManyInstalls = errors.New("plugin: too many installs are running, try again shortly")
	// ErrJobNotFound means the job id is unknown or was evicted.
	ErrJobNotFound = errors.New("plugin: install job not found")
)

// JobLimits are the live knobs of the job table. Zero fields take defaults.
type JobLimits struct {
	Retention     time.Duration
	MaxConcurrent int
	ListLimit     int
	// ImagePull is the longest one job may spend on the image download.
	ImagePull time.Duration
}

func (l JobLimits) withDefaults() JobLimits {
	// ref: c08d9e55367c
	if l.Retention <= 0 {
		l.Retention = time.Hour
	}
	if l.MaxConcurrent <= 0 {
		l.MaxConcurrent = 2
	}
	if l.ListLimit <= 0 {
		l.ListLimit = 20
	}
	if l.ImagePull <= 0 {
		l.ImagePull = 10 * time.Minute
	}
	return l
}

// InstallJobRequest starts an install of one signed listing.
type InstallJobRequest struct {
	SourceID string `json:"source"`
	PluginID string `json:"plugin_id"`
	Version  string `json:"version,omitempty"`
	// Digest, Abilities and TrustKeyID repeat what the confirm sheet showed. All are optional.
	Digest     string   `json:"digest,omitempty"`
	Abilities  []string `json:"abilities,omitempty"`
	TrustKeyID string   `json:"trust_key_id,omitempty"`
	// OutboundHosts are the hosts the person reviewed. Absent means not checked, empty means none.
	OutboundHosts []string `json:"outbound_hosts,omitempty"`
}

// JobStep is one stage of a job.
type JobStep struct {
	Name       string `json:"name"`
	State      string `json:"state"`
	StartedAt  string `json:"started_at,omitempty"`
	FinishedAt string `json:"finished_at,omitempty"`
	Error      string `json:"error,omitempty"`
}

// InstallJob is the public view of one job.
type InstallJob struct {
	ID       string    `json:"id"`
	PluginID string    `json:"plugin_id"`
	Version  string    `json:"version"`
	State    string    `json:"state"`
	Steps    []JobStep `json:"steps"`
	Error    string    `json:"error,omitempty"`
	// UndoFailed is true when a failed job could not be taken back in full; Error says what is stored now.
	UndoFailed bool   `json:"undo_failed,omitempty"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
}

type jobEntry struct {
	view InstallJob
	done chan struct{}
	end  time.Time
}

// InstallJobs runs installs in the background with progress and rollback.
type InstallJobs struct {
	mk     *Marketplace
	now    func() time.Time
	limits func() JobLimits

	mu     sync.Mutex
	jobs   map[string]*jobEntry
	active map[string]string
}

func newInstallJobs(mk *Marketplace) *InstallJobs {
	return &InstallJobs{mk: mk, now: time.Now, limits: func() JobLimits { return JobLimits{} }, jobs: map[string]*jobEntry{}, active: map[string]string{}}
}

// Jobs returns the install job table of this marketplace.
func (m *Marketplace) Jobs() *InstallJobs {
	m.jobsOnce.Do(func() {
		m.jobs = newInstallJobs(m)
		if m.mgr != nil {
			m.mgr.SetInstallBusy(m.jobs.busy)
		}
	})
	return m.jobs
}

// SetLimits sets the live limit source, read on every call.
func (j *InstallJobs) SetLimits(fn func() JobLimits) {
	j.mu.Lock()
	j.limits = fn
	j.mu.Unlock()
}

// runLimit is the longest one run, or taking one back, may last.
func (j *InstallJobs) runLimit() time.Duration {
	j.mu.Lock()
	limits := j.limits
	j.mu.Unlock()
	return j.mk.mgr.cfg.StartTimeout*5 + limits().withDefaults().ImagePull
}

func (j *InstallJobs) busy(id string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	_, ok := j.active[id]
	return ok
}

func (j *InstallJobs) stamp() string { return stamp(j.now()) }

func newJobID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Start queues a job and runs it in the background. It never blocks on the install.
func (j *InstallJobs) Start(req InstallJobRequest, actor string) (InstallJob, error) {
	pctx, pcancel := context.WithTimeout(context.Background(), indexFetchTimeout)
	defer pcancel()
	if err := j.mk.precheckHosts(pctx, req); err != nil {
		return InstallJob{}, err
	}
	e, err := j.begin(req.SourceID, req.PluginID, req.Version, actor)
	if err != nil {
		return InstallJob{}, err
	}
	out := j.snapshot(e)
	mreq := MarketInstallRequest{SourceID: req.SourceID, ID: req.PluginID, Version: req.Version, Digest: req.Digest, Abilities: req.Abilities, TrustKeyID: req.TrustKeyID, ReviewedHosts: req.OutboundHosts}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), j.runLimit())
		defer cancel()
		_, _ = j.run(ctx, e, mreq, actor, installOpts{fill: true, waitStart: true})
	}()
	return out, nil
}

// RunAndWait runs one confirmed install through the job table and waits for it, so
// the blocking route and the async one share one path and one concurrency rule.
func (j *InstallJobs) RunAndWait(ctx context.Context, req MarketInstallRequest, actor string) (MarketInstallResult, error) {
	e, err := j.begin(req.SourceID, req.ID, req.Version, actor)
	if err != nil {
		return MarketInstallResult{}, err
	}
	return j.run(ctx, e, req, actor, installOpts{})
}

func (j *InstallJobs) snapshot(e *jobEntry) InstallJob {
	j.mu.Lock()
	defer j.mu.Unlock()
	return copyJob(e.view)
}

func (j *InstallJobs) begin(sourceID, pluginID, version, actor string) (*jobEntry, error) {
	if sourceID == "" || !namePattern().MatchString(pluginID) {
		return nil, invalid("source and a valid plugin_id are required")
	}
	if j.mk.mgr == nil {
		return nil, ErrNoRuntime
	}
	j.mu.Lock()
	lim := j.limits().withDefaults()
	j.evictLocked(lim)
	if _, busy := j.active[pluginID]; busy {
		j.mu.Unlock()
		return nil, ErrInstallInProgress
	}
	if len(j.active) >= lim.MaxConcurrent {
		j.mu.Unlock()
		return nil, ErrTooManyInstalls
	}
	now := j.stamp()
	e := &jobEntry{done: make(chan struct{}), view: InstallJob{
		ID: newJobID(), PluginID: pluginID, Version: version, State: JobQueued, CreatedAt: now, UpdatedAt: now,
		Steps: []JobStep{{Name: StepDownload, State: stepPending}, {Name: StepVerify, State: stepPending}, {Name: StepInstall, State: stepPending}, {Name: StepStart, State: stepPending}},
	}}
	j.jobs[e.view.ID], j.active[pluginID] = e, e.view.ID
	j.mu.Unlock()
	j.audit(AuditInstallJobStart, actor, pluginID, map[string]string{"job": e.view.ID, "source": sourceID, "version": version})
	return e, nil
}

func (j *InstallJobs) audit(action, actor, id string, d map[string]string) {
	if j.mk.mgr == nil {
		return
	}
	if err := j.mk.mgr.audit.Record(context.Background(), AuditEvent{Action: action, Actor: actor, Plugin: id, Detail: d}); err != nil {
		j.mk.mgr.log.Warn("plugin install job audit failed", "plugin", id, "error", sanitizeJobError(err))
	}
}

func (j *InstallJobs) run(ctx context.Context, e *jobEntry, req MarketInstallRequest, actor string, o installOpts) (MarketInstallResult, error) {
	rolled, cur := false, ""
	o.rolledBack = &rolled
	o.version = func(v string) {
		j.mu.Lock()
		e.view.Version = v
		j.mu.Unlock()
	}
	o.step = func(name string) {
		cur = name
		j.advance(e, name)
	}
	res, err := j.installRecovered(ctx, req, actor, o)
	j.finish(e, cur, err, rolled, actor)
	return res, err
}

// installRecovered turns a panic into a failed install, so the job ends and the server stays up.
func (j *InstallJobs) installRecovered(ctx context.Context, req MarketInstallRequest, actor string, o installOpts) (res MarketInstallResult, err error) {
	defer safego.RecoverThen("plugin install", func() {
		err = errors.New("plugin: the install stopped unexpectedly, check the plugin list before retrying")
	})
	return j.mk.installStaged(ctx, req, actor, o)
}

func (j *InstallJobs) advance(e *jobEntry, name string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	now := j.stamp()
	for i := range e.view.Steps {
		s := &e.view.Steps[i]
		if s.State == stepRunning {
			s.State, s.FinishedAt = stepDone, now
		}
		if s.Name == name {
			s.State, s.StartedAt = stepRunning, now
		}
	}
	e.view.State, e.view.UpdatedAt = name, now
}

func (j *InstallJobs) finish(e *jobEntry, cur string, err error, rolled bool, actor string) {
	j.mu.Lock()
	now := j.stamp()
	for i := range e.view.Steps {
		s := &e.view.Steps[i]
		switch {
		case err == nil && s.State == stepRunning:
			s.State, s.FinishedAt = stepDone, now
		case err != nil && s.Name == cur:
			s.State, s.FinishedAt, s.Error = stepFailed, now, sanitizeJobError(err)
		case s.State == stepPending:
			s.State = stepSkipped
		}
	}
	e.view.UpdatedAt = now
	var undo *undoError
	e.view.UndoFailed = errors.As(err, &undo)
	action, detail := AuditInstallJobFinish, map[string]string{"job": e.view.ID, "version": e.view.Version}
	switch {
	case err == nil:
		e.view.State = JobReady
	case rolled:
		e.view.State, e.view.Error = JobRolledBack, sanitizeJobError(err)
		action = AuditInstallJobFail
	default:
		e.view.State, e.view.Error = JobFailed, sanitizeJobError(err)
		action = AuditInstallJobFail
	}
	detail["state"], detail["error"] = e.view.State, e.view.Error
	e.end = j.now()
	delete(j.active, e.view.PluginID)
	id := e.view.PluginID
	close(e.done)
	j.mu.Unlock()
	j.audit(action, actor, id, detail)
}

// Wait blocks until the job ends or ctx is done, then returns its view.
func (j *InstallJobs) Wait(ctx context.Context, id string) (InstallJob, error) {
	j.mu.Lock()
	e, ok := j.jobs[id]
	j.mu.Unlock()
	if !ok {
		return InstallJob{}, ErrJobNotFound
	}
	select {
	case <-e.done:
	case <-ctx.Done():
		return InstallJob{}, ctx.Err()
	}
	return j.Get(id)
}

// Get returns one job.
func (j *InstallJobs) Get(id string) (InstallJob, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.evictLocked(j.limits().withDefaults())
	e, ok := j.jobs[id]
	if !ok {
		return InstallJob{}, ErrJobNotFound
	}
	return copyJob(e.view), nil
}

// List returns the most recent jobs first, at most limit (the setting when zero).
func (j *InstallJobs) List(limit int) []InstallJob {
	j.mu.Lock()
	defer j.mu.Unlock()
	lim := j.limits().withDefaults()
	j.evictLocked(lim)
	if limit <= 0 || limit > lim.ListLimit {
		limit = lim.ListLimit
	}
	out := make([]InstallJob, 0, len(j.jobs))
	for _, e := range j.jobs {
		out = append(out, copyJob(e.view))
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].CreatedAt != out[b].CreatedAt {
			return out[a].CreatedAt > out[b].CreatedAt
		}
		return out[a].ID > out[b].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func copyJob(v InstallJob) InstallJob {
	v.Steps = append([]JobStep(nil), v.Steps...)
	return v
}

// evictLocked drops finished jobs older than the retention window.
func (j *InstallJobs) evictLocked(lim JobLimits) {
	cut := j.now().Add(-lim.Retention)
	for id, e := range j.jobs {
		if !e.end.IsZero() && e.end.Before(cut) {
			delete(j.jobs, id)
		}
	}
}

var (
	urlPattern  = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://\S+`)
	pathPattern = regexp.MustCompile(`(?:^|[\s(=:])(/[^\s:;,)]+)`)
)

// sanitizeJobError strips URLs (which may carry credentials) and absolute paths, and caps the length.
func sanitizeJobError(err error) string {
	if err == nil {
		return ""
	}
	s := urlPattern.ReplaceAllString(err.Error(), "[url]")
	s = pathPattern.ReplaceAllStringFunc(s, func(m string) string {
		loc := pathPattern.FindStringSubmatchIndex(m)
		return m[:loc[2]] + "[path]"
	})
	if len(s) > maxJobError {
		s = s[:maxJobError]
	}
	return s
}
