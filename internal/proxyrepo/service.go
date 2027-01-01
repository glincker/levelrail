package proxyrepo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// Fetch error codes stored on the repository. The raw error is never stored.
const (
	ErrCodeFetch = "fetch_failed"
	ErrCodeAuth  = "credential_unavailable"
	ErrCodeNoRef = "branch_not_found"
	ErrCodeDeny  = "access_denied"
	ErrCodeNoGit = "repository_not_found"
)

// ErrCredential means the saved connection can no longer be used for this repository.
var ErrCredential = errors.New("the saved git connection cannot be used for this repository")

// Fetch failures a Fetch func can name so the user is told which part is wrong.
var (
	ErrBranchNotFound = errors.New("the branch is not in the repository")
	ErrAccessDenied   = errors.New("the git host refused access to the repository")
	ErrRepoNotFound   = errors.New("the repository was not found at that address")
)

// fetchCode is the stored form of a fetch failure.
func fetchCode(err error) string {
	switch {
	case errors.Is(err, ErrCredential):
		return ErrCodeAuth
	case errors.Is(err, ErrBranchNotFound):
		return ErrCodeNoRef
	case errors.Is(err, ErrAccessDenied):
		return ErrCodeDeny
	case errors.Is(err, ErrRepoNotFound):
		return ErrCodeNoGit
	}
	return ErrCodeFetch
}

// Store is the persistence the service needs.
type Store interface {
	LatestProxyRelease(ctx context.Context, repoID string) (Release, bool, error)
	InsertProxyRelease(ctx context.Context, r Release) error
	PruneProxyReleases(ctx context.Context, repoID string, keep int) error
	SetProxyRepoChecked(ctx context.Context, id, commit, errCode string, at time.Time) error
}

// Checkout is one fetched commit on disk.
type Checkout struct {
	Dir     string
	Commit  string
	Cleanup func()
}

// Settings are the runtime tunables for one sync.
type Settings struct {
	Tree  TreeLimits
	Check CheckConfig
	Keep  int
	// MaxParallel is the most checks running at once over all repositories.
	MaxParallel int
}

// Service fetches, checks and records releases.
type Service struct {
	Store    Store
	Fetch    func(ctx context.Context, r Repo) (Checkout, error)
	Runtime  func() Runtime
	Settings func(ctx context.Context) Settings
	NewID    func() string

	mu       sync.Mutex
	running  map[string]bool
	failures map[string]int
}

// Refusals of Reserve.
var (
	ErrAlreadyRunning = errors.New("a check of this repository is already running")
	ErrBusy           = errors.New("too many proxy repository checks are running")
)

// Reserve claims the one running check of a repository and a place under the
// global limit. Every caller of Sync holds it, and calls release once after.
func (s *Service) Reserve(ctx context.Context, repoID string) (release func(), err error) {
	limit := max(1, s.Settings(ctx).MaxParallel)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running[repoID] {
		return nil, ErrAlreadyRunning
	}
	if len(s.running) >= limit {
		return nil, ErrBusy
	}
	if s.running == nil {
		s.running = map[string]bool{}
	}
	s.running[repoID] = true
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.running, repoID)
	}, nil
}

// RetryWait is the interval of a repository, doubled for each fetch that failed
// in a row up to limit. The count restarts with the process.
func (s *Service) RetryWait(repoID string, every, limit time.Duration) time.Duration {
	s.mu.Lock()
	failed := s.failures[repoID]
	s.mu.Unlock()
	wait := every
	for ; failed > 0 && wait < limit; failed-- {
		wait = min(wait*2, limit)
	}
	return wait
}

// Forget drops what is remembered about a deleted repository.
func (s *Service) Forget(repoID string) { s.noteFetch(repoID, nil) }

func (s *Service) noteFetch(repoID string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		delete(s.failures, repoID)
		return
	}
	if s.failures == nil {
		s.failures = map[string]int{}
	}
	s.failures[repoID]++
}

// Trigger names what asked for a sync.
const (
	TriggerManual   = "manual"
	TriggerWebhook  = "webhook"
	TriggerInterval = "interval"
)

// Push is what a git host said about a commit.
type Push struct {
	Commit string
	Author string
}

// Sync records the evidence for the branch head. It returns the newest release
// and whether it is new. A manual sync always re-checks. The author is kept only
// when the fetched commit is the one push named. The caller holds Reserve.
func (s *Service) Sync(ctx context.Context, repo Repo, trigger string, push Push) (Release, bool, error) {
	// ref: 27d4908b633f
	co, err := s.Fetch(ctx, repo)
	// A shutdown or a caller that gave up says nothing about the repository.
	if ctx.Err() == nil {
		s.noteFetch(repo.ID, err)
	}
	if err != nil {
		if serr := s.Store.SetProxyRepoChecked(ctx, repo.ID, repo.LastCommit, fetchCode(err), time.Now().UTC()); serr != nil {
			return Release{}, false, fmt.Errorf("record fetch failure: %w", serr)
		}
		return Release{}, false, fmt.Errorf("fetch repository: %w", err)
	}
	defer co.Cleanup()

	set := s.Settings(ctx)
	rel := Release{ID: s.NewID(), RepoID: repo.ID, Commit: co.Commit, Trigger: trigger, CreatedAt: time.Now().UTC()}
	if push.Commit == co.Commit {
		rel.Author = push.Author
	}
	files, treeErr := LoadTree(co.Dir, repo.Path, set.Tree)
	if treeErr == nil {
		rel.FileHash = TreeHash(files)
	}
	prev, found, err := s.Store.LatestProxyRelease(ctx, repo.ID)
	if err != nil {
		return Release{}, false, fmt.Errorf("read latest release: %w", err)
	}
	// An unchanged commit with a real answer is not recorded twice.
	if trigger != TriggerManual && found && prev.Commit == co.Commit && prev.FileHash == rel.FileHash && prev.Verdict != VerdictCouldNotCheck {
		return prev, false, s.Store.SetProxyRepoChecked(ctx, repo.ID, co.Commit, "", rel.CreatedAt)
	}

	var te *TreeError
	switch {
	case errors.As(treeErr, &te):
		rel.State, rel.Verdict = StateRejected, VerdictFailed
		rel.Findings = []Finding{{File: te.File, Message: te.Message}}
	case treeErr != nil:
		rel.State, rel.Verdict = StateFetched, VerdictCouldNotCheck
		rel.Findings = []Finding{{Message: "the files could not be read"}}
	default:
		if leaked := ScanSecrets(files); len(leaked) > 0 {
			// The validator is not run, so a secret cannot reach its output.
			rel.State, rel.Verdict, rel.Findings = StateRejected, VerdictFailed, leaked
			break
		}
		res := Check(ctx, s.Runtime(), set.Check, repo.Engine, files)
		rel.Verdict, rel.Findings, rel.Output, rel.Image = res.Verdict, withSnippets(res.Findings, files), res.Output, res.Image
		switch res.Verdict {
		case VerdictPassed:
			rel.State = StateChecked
		case VerdictFailed:
			rel.State = StateRejected
		default:
			rel.State = StateFetched
		}
	}
	if trigger != TriggerManual && found && sameEvidence(prev, rel) {
		return prev, false, s.Store.SetProxyRepoChecked(ctx, repo.ID, co.Commit, "", rel.CreatedAt)
	}
	if err := s.Store.InsertProxyRelease(ctx, rel); err != nil {
		return Release{}, false, fmt.Errorf("save release: %w", err)
	}
	if err := s.Store.SetProxyRepoChecked(ctx, repo.ID, co.Commit, "", rel.CreatedAt); err != nil {
		return Release{}, false, fmt.Errorf("save repository status: %w", err)
	}
	if err := s.Store.PruneProxyReleases(ctx, repo.ID, set.Keep); err != nil {
		return rel, true, fmt.Errorf("prune releases: %w", err)
	}
	return rel, true, nil
}

// sameEvidence reports whether a check repeated what is already recorded.
// Snippets are left out: the same files and lines give the same ones.
func sameEvidence(a, b Release) bool {
	// The stored text went through JSON, which replaces bytes that are not UTF-8.
	same := func(x, y string) bool { return string([]rune(x)) == string([]rune(y)) }
	return a.Commit == b.Commit && a.FileHash == b.FileHash && a.Verdict == b.Verdict &&
		slices.EqualFunc(a.Findings, b.Findings, func(x, y Finding) bool {
			return x.Line == y.Line && same(x.File, y.File) && same(x.Message, y.Message)
		})
}

const (
	snippetContext = 2
	snippetWidth   = 200
)

// withSnippets copies the lines around each finding from the checked files.
func withSnippets(findings []Finding, files []File) []Finding {
	for i, f := range findings {
		for _, file := range files {
			if file.Name != f.File || f.Line < 1 {
				continue
			}
			lines := strings.Split(strings.TrimSuffix(string(file.Body), "\n"), "\n")
			if f.Line > len(lines) {
				continue
			}
			start := max(1, f.Line-snippetContext)
			for _, l := range lines[start-1 : min(len(lines), f.Line+snippetContext)] {
				if r := []rune(l); len(r) > snippetWidth {
					l = string(r[:snippetWidth]) + "..."
				}
				findings[i].Snippet = append(findings[i].Snippet, l)
			}
			findings[i].SnippetStart = start
		}
	}
	return findings
}
