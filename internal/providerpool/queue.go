package providerpool

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sort"
	"sync"
	"time"
)

// Job and item states.
const (
	JobQueued    = "queued"
	JobRunning   = "running"
	JobDone      = "done"
	JobCancelled = "cancelled"
)

// ErrJobNotFound is returned for an unknown adoption job id.
var ErrJobNotFound = errors.New("providerpool: adoption job not found")

// JobItem is one machine inside a job.
type JobItem struct {
	MachineID string       `json:"machine_id"`
	State     string       `json:"state"`
	Result    *AdoptResult `json:"result,omitempty"`
}

// Job is a bulk adoption. Items run one after another.
type Job struct {
	ID         string     `json:"id"`
	AccountID  string     `json:"account_id"`
	State      string     `json:"state"`
	Items      []JobItem  `json:"items"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

type queuedJob struct {
	job    Job
	reqs   []AdoptRequest
	cancel context.CancelFunc
	ctx    context.Context
}

// Queue runs adoption jobs one at a time for the whole install, so a bulk run never
// opens many SSH sessions or provider calls at once.
type Queue struct {
	ad *Adopter
	// Keep is how many finished jobs stay listed; read on each submit so a setting applies live.
	Keep func(ctx context.Context) int
	now  func() time.Time

	mu      sync.Mutex
	jobs    map[string]*queuedJob
	order   []string
	pending []string
	active  bool
}

// NewQueue builds a queue over the adopter.
func NewQueue(ad *Adopter, keep func(ctx context.Context) int) *Queue {
	// ref: 10feee87652d
	return &Queue{ad: ad, Keep: keep, now: time.Now, jobs: map[string]*queuedJob{}}
}

func newJobID() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "adopt_" + hex.EncodeToString(b), nil
}

// Submit queues the machines of one account and returns the job at once.
func (q *Queue) Submit(ctx context.Context, accountID string, reqs []AdoptRequest) (Job, error) {
	if len(reqs) == 0 {
		return Job{}, errors.New("providerpool: no machines to adopt")
	}
	id, err := newJobID()
	if err != nil {
		return Job{}, err
	}
	jctx, cancel := context.WithCancel(context.Background())
	j := &queuedJob{job: Job{ID: id, AccountID: accountID, State: JobQueued, CreatedAt: q.now()}, reqs: reqs, cancel: cancel, ctx: jctx}
	for _, r := range reqs {
		j.job.Items = append(j.job.Items, JobItem{MachineID: r.MachineID, State: JobQueued})
	}
	keep := 0
	if q.Keep != nil {
		keep = q.Keep(ctx)
	}
	q.mu.Lock()
	q.jobs[id] = j
	q.order = append(q.order, id)
	q.pending = append(q.pending, id)
	q.prune(keep)
	start := !q.active
	q.active = true
	snap := copyJob(j.job)
	q.mu.Unlock()
	if start {
		go q.work()
	}
	return snap, nil
}

// prune drops the oldest finished jobs beyond keep. Callers hold mu.
func (q *Queue) prune(keep int) {
	if keep <= 0 {
		return
	}
	finished := 0
	for _, id := range q.order {
		if s := q.jobs[id].job.State; s == JobDone || s == JobCancelled {
			finished++
		}
	}
	kept := q.order[:0]
	for _, id := range q.order {
		s := q.jobs[id].job.State
		if (s == JobDone || s == JobCancelled) && finished > keep {
			finished--
			delete(q.jobs, id)
			continue
		}
		kept = append(kept, id)
	}
	q.order = kept
}

func (q *Queue) work() {
	for {
		q.mu.Lock()
		if len(q.pending) == 0 {
			q.active = false
			q.mu.Unlock()
			return
		}
		id := q.pending[0]
		q.pending = q.pending[1:]
		j := q.jobs[id]
		if j == nil || j.job.State == JobCancelled {
			q.mu.Unlock()
			continue
		}
		j.job.State = JobRunning
		q.mu.Unlock()
		q.run(j)
	}
}

func (q *Queue) run(j *queuedJob) {
	for i, req := range j.reqs {
		if j.ctx.Err() != nil {
			q.setItem(j, i, JobCancelled, &AdoptResult{Status: StatusCancelled, AccountID: req.AccountID, MachineID: req.MachineID})
			continue
		}
		q.setItem(j, i, JobRunning, nil)
		res, _ := q.ad.Adopt(j.ctx, req)
		state := res.Status
		if j.ctx.Err() != nil && res.Status == StatusFailed {
			state = StatusCancelled
			res.Status = StatusCancelled
		}
		q.setItem(j, i, state, &res)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	t := q.now()
	j.job.FinishedAt = &t
	if j.ctx.Err() != nil {
		j.job.State = JobCancelled
	} else {
		j.job.State = JobDone
	}
	j.cancel()
}

func (q *Queue) setItem(j *queuedJob, i int, state string, res *AdoptResult) {
	q.mu.Lock()
	defer q.mu.Unlock()
	j.job.Items[i].State = state
	if res != nil {
		cp := *res
		j.job.Items[i].Result = &cp
	}
}

func copyJob(j Job) Job {
	j.Items = append([]JobItem(nil), j.Items...)
	return j
}

// Get returns a snapshot of one job.
func (q *Queue) Get(id string) (Job, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	j, ok := q.jobs[id]
	if !ok {
		return Job{}, ErrJobNotFound
	}
	return copyJob(j.job), nil
}

// List returns the jobs of an account (all when empty), newest first.
func (q *Queue) List(accountID string) []Job {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]Job, 0, len(q.jobs))
	for _, j := range q.jobs {
		if accountID == "" || j.job.AccountID == accountID {
			out = append(out, copyJob(j.job))
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].CreatedAt.After(out[b].CreatedAt) })
	return out
}

// Cancel stops a job: queued machines are skipped and the running one is aborted.
func (q *Queue) Cancel(id string) (Job, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	j, ok := q.jobs[id]
	if !ok {
		return Job{}, ErrJobNotFound
	}
	if j.job.State == JobQueued {
		// Never started: finish it here, the worker skips cancelled jobs.
		j.job.State = JobCancelled
		t := q.now()
		j.job.FinishedAt = &t
		for i := range j.job.Items {
			j.job.Items[i].State = JobCancelled
		}
	}
	j.cancel()
	return copyJob(j.job), nil
}
