package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/sync/singleflight"

	"github.com/glincker/levelrail/internal/erroringest"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/repolayout"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// How the deploy was picked.
const (
	suspectMatchRelease = "release"
	suspectMatchTime    = "time"
)

const (
	suspectTextMax     = 200
	suspectFileWorkers = 4
	// suspectGitCacheMax bounds memory; one error uses about 20 entries.
	suspectGitCacheMax = 1024
)

// suspectNotes explain what is missing or uncertain. Clients translate the code and fall back to the text.
var suspectNotes = map[string]string{
	"no_deploy":           "No recorded deploy was live when this error first appeared.",
	"deploy_in_progress":  "Another deploy was in progress when this error first appeared, so it may belong to that one.",
	"no_previous":         "This is the oldest recorded deploy, so there is nothing to compare it with.",
	"same_commit":         "This deploy runs the same commit as the one before it. Look at its settings and variables instead.",
	"no_commit":           "One of the two deploys has no recorded commit, so commits cannot be listed.",
	"no_source":           "This app has no connected git source, so commits cannot be listed.",
	"history_unavailable": "The git provider did not return the commit history.",
	"out_of_range":        "The previous deploy's commit is not in the recent history of this one, so commits cannot be listed.",
	"files_unavailable":   "The changed files could not be read from the git provider, so commits are in date order only.",
	"no_stack_files":      "The stack trace names no file of this app, so commits are in date order only.",
	"no_match":            "No listed commit changes a file in the stack trace.",
	"commits_truncated":   "Only the newest commits of this deploy are listed.",
}

type suspectNote struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type suspectDeploy struct {
	DeployID  string    `json:"deploy_id"`
	Image     string    `json:"image"`
	CommitSHA string    `json:"commit_sha,omitempty"`
	LiveAt    time.Time `json:"live_at"`
	Live      bool      `json:"live"`
}

type suspectCommit struct {
	SHA        string    `json:"sha"`
	Summary    string    `json:"summary"`
	Author     string    `json:"author,omitempty"`
	AuthoredAt time.Time `json:"authored_at"`
	URL        string    `json:"url,omitempty"`
	// Likely means the commit changes a file in the stack trace; Files lists them.
	Likely bool     `json:"likely"`
	Files  []string `json:"files,omitempty"`
}

type errorSuspectsResource struct {
	Fingerprint string    `json:"fingerprint"`
	FirstSeen   time.Time `json:"first_seen"`
	// MatchedBy is "release" when the SDK's release names the deploy, else "time".
	MatchedBy    string          `json:"matched_by,omitempty"`
	Deploy       *suspectDeploy  `json:"deploy,omitempty"`
	Previous     *suspectDeploy  `json:"previous,omitempty"`
	Commits      []suspectCommit `json:"commits"`
	CommitsTotal int             `json:"commits_total"`
	StackFiles   []string        `json:"stack_files"`
	Notes        []suspectNote   `json:"notes"`
	// Markdown is a ready to paste issue. It leaves out request data.
	Markdown string `json:"markdown"`
}

func (s *errorSuspectsResource) note(code string) {
	s.Notes = append(s.Notes, suspectNote{Code: code, Message: suspectNotes[code]})
}

// suspectLookup reads git data; tests replace it.
type suspectLookup struct {
	// commits lists fromSHA (exclusive) to toSHA newest first; a non-empty note code explains why it cannot.
	commits func(ctx context.Context, app, fromSHA, toSHA string) ([]repolayout.Commit, string)
	files   func(ctx context.Context, app string) (func(ctx context.Context, base, head string) ([]string, error), error)
}

// suspectGitCache shares provider answers between requests, failures included,
// so read access alone cannot spend the provider's rate limit.
type suspectGitCache struct {
	mu      sync.Mutex
	entries map[string]suspectGitEntry
	flights singleflight.Group
}

// suspectGitEntry holds one answer; its slices are shared and must not be modified.
type suspectGitEntry struct {
	commits []repolayout.Commit
	note    string
	files   []string
	err     error
	at      time.Time
}

func (c *suspectGitCache) get(key string, ttl time.Duration) (suspectGitEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	return e, ok && time.Since(e.at) < ttl
}

func (c *suspectGitCache) put(key string, ttl time.Duration, e suspectGitEntry) {
	if ttl <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= suspectGitCacheMax {
		maps.DeleteFunc(c.entries, func(_ string, old suspectGitEntry) bool { return time.Since(old.at) >= ttl })
	}
	if c.entries == nil || len(c.entries) >= suspectGitCacheMax {
		c.entries = map[string]suspectGitEntry{}
	}
	e.at = time.Now()
	c.entries[key] = e
}

// do answers from the cache or runs load once for all waiting callers. The load
// outlives a caller that gives up, so a retry finds its answer.
func (c *suspectGitCache) do(ctx context.Context, key string, ttl, timeout time.Duration, load func(ctx context.Context) suspectGitEntry) (suspectGitEntry, error) {
	if e, ok := c.get(key, ttl); ok {
		return e, nil
	}
	if err := ctx.Err(); err != nil {
		return suspectGitEntry{}, err
	}
	ch := c.flights.DoChan(key, func() (v any, err error) {
		// This goroutine is outside the per request recover.
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("api: error suspects: git lookup panicked: %v", p)
			}
		}()
		if e, ok := c.get(key, ttl); ok {
			return e, nil
		}
		lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()
		e := load(lctx)
		c.put(key, ttl, e)
		return e, nil
	})
	select {
	case res := <-ch:
		e, _ := res.Val.(suspectGitEntry)
		return e, res.Err
	case <-ctx.Done():
		return suspectGitEntry{}, ctx.Err()
	}
}

// cachedSuspectLookup keys answers by repository and by which credentials the
// caller may use, so a team scoped caller never reads what the shared git
// connection fetched for someone else.
func (rt *Router) cachedSuspectLookup(git suspectLookup) suspectLookup {
	do := func(ctx context.Context, app, kind, from, to string, load func(ctx context.Context) suspectGitEntry) (suspectGitEntry, error) {
		gs, err := rt.gitSources.GetGitSource(ctx, app)
		if err != nil {
			// Without a source the lookup stops before any provider call.
			return load(ctx), nil
		}
		settings := rt.changesSettings()
		key := strings.Join([]string{
			kind, app, gs.RepoURL, from, to, gitCredentialKey(ctx, gs),
			strconv.Itoa(settings.Limit(ctx, runtimesettings.KeyErrorsSuspectHistory)),
		}, "\x00")
		timeout := time.Duration(settings.Limit(ctx, runtimesettings.KeyErrorsSuspectTimeout)) * time.Second
		return rt.suspectGit.do(ctx, key, rt.gitCommits.ttl, timeout, load)
	}
	return suspectLookup{
		commits: func(ctx context.Context, app, fromSHA, toSHA string) ([]repolayout.Commit, string) {
			e, err := do(ctx, app, "commits", fromSHA, toSHA, func(ctx context.Context) suspectGitEntry {
				commits, note := git.commits(ctx, app, fromSHA, toSHA)
				return suspectGitEntry{commits: commits, note: note}
			})
			if err != nil {
				return nil, "history_unavailable"
			}
			return e.commits, e.note
		},
		files: func(ctx context.Context, app string) (func(ctx context.Context, base, head string) ([]string, error), error) {
			// Connecting can mint a token, so wait until an answer is missing.
			connect := sync.OnceValues(func() (func(ctx context.Context, base, head string) ([]string, error), error) {
				return git.files(context.WithoutCancel(ctx), app)
			})
			return func(ctx context.Context, base, head string) ([]string, error) {
				e, err := do(ctx, app, "files", base, head, func(ctx context.Context) suspectGitEntry {
					changed, err := connect()
					if err != nil {
						return suspectGitEntry{err: err}
					}
					files, err := changed(ctx, base, head)
					return suspectGitEntry{files: files, err: err}
				})
				if err != nil {
					return nil, err
				}
				return e.files, e.err
			}, nil
		},
	}
}

// handleErrorSuspects handles GET /api/v1/apps/{name}/errors/{fingerprint}/suspects.
func (rt *Router) handleErrorSuspects(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !rt.requireReadableApp(w, r, name) {
		return
	}
	st, ok := rt.errorStoreOr501(w)
	if !ok {
		return
	}
	issue, samples, err := st.GetErrorIssue(r.Context(), "service:"+name, r.PathValue("fingerprint"))
	if errors.Is(err, telemetry.ErrNoErrorIssue) {
		writeError(w, http.StatusNotFound, "error issue not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: error suspects: load issue", err, slog.String("name", name))
		return
	}
	out, err := rt.errorSuspects(r.Context(), name, issue, samples, rt.cachedSuspectLookup(suspectLookup{commits: rt.suspectCommits, files: rt.suspectFiles}))
	if err != nil {
		rt.internalError(w, "api: error suspects", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) errorSuspects(ctx context.Context, app string, issue telemetry.ErrorIssue, samples []telemetry.ErrorSample, git suspectLookup) (errorSuspectsResource, error) {
	out := errorSuspectsResource{
		Fingerprint: issue.Fingerprint, FirstSeen: time.Unix(0, issue.FirstSeenNs).UTC(),
		Commits: []suspectCommit{}, StackFiles: []string{}, Notes: []suspectNote{},
	}
	exceptions := rt.latestStack(ctx, app, samples)
	for _, f := range erroringest.StackFiles(exceptions) {
		out.StackFiles = append(out.StackFiles, safeGitText(f))
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, app)
	if err != nil {
		return out, fmt.Errorf("list deploy attempts: %w", err)
	}
	tripped, err := rt.watchFailed(ctx, attempts)
	if err != nil {
		return out, fmt.Errorf("list gate events: %w", err)
	}
	releases := liveReleases(attempts, time.Now().UTC(), tripped)
	i, by := pickSuspectRelease(releases, out.FirstSeen, firstRelease(issue, samples))
	if i < 0 {
		out.note("no_deploy")
	} else {
		out.MatchedBy, out.Deploy = by, toSuspectDeploy(releases[i])
		if i > 0 {
			out.Previous = toSuspectDeploy(releases[i-1])
		}
	}
	if by != suspectMatchRelease && deployingAt(attempts, out.FirstSeen) {
		out.note("deploy_in_progress")
	}
	if out.Deploy != nil {
		cctx, cancel := context.WithTimeout(ctx, time.Duration(rt.changesSettings().Limit(ctx, runtimesettings.KeyErrorsSuspectTimeout))*time.Second)
		defer cancel()
		rt.addSuspectCommits(cctx, app, &out, git)
	}
	out.Markdown = suspectsMarkdown(app, issue, exceptions, out)
	return out, nil
}

// latestStack returns the newest event's stack, mapped to original sources.
func (rt *Router) latestStack(ctx context.Context, app string, samples []telemetry.ErrorSample) []erroringest.Exception {
	if len(samples) == 0 {
		return nil
	}
	events := make([]errorEventResource, 1)
	rt.resolveErrorStacks(ctx, "service:"+app, samples[:1], events)
	out := make([]erroringest.Exception, 0, len(events[0].Exceptions))
	for _, ex := range events[0].Exceptions {
		e := erroringest.Exception{Type: ex.Type, Value: ex.Value}
		for _, f := range ex.Frames {
			e.Frames = append(e.Frames, erroringest.Frame{
				Filename: f.Filename, AbsPath: f.AbsPath, Module: f.Module, Function: f.Function,
				Lineno: f.Lineno, Colno: f.Colno, InApp: f.InApp,
			})
		}
		out = append(out, e)
	}
	return out
}

// firstRelease is the release the first event reported, or "" once that event
// aged out: a later event can name a later release.
func firstRelease(issue telemetry.ErrorIssue, samples []telemetry.ErrorSample) string {
	for _, s := range samples {
		if s.TimestampNs <= issue.FirstSeenNs {
			return s.Release
		}
	}
	return ""
}

// pickSuspectRelease prefers the deploy the SDK named, because an old browser
// tab reports an older build than the one that is live.
func pickSuspectRelease(releases []liveRelease, firstSeen time.Time, reported string) (index int, matchedBy string) {
	for i, r := range releases {
		if releaseNames(reported, r) {
			return i, suspectMatchRelease
		}
	}
	index = -1
	for i, r := range releases {
		if !r.release.From.After(firstSeen) {
			index = i
		}
	}
	if index < 0 {
		return -1, ""
	}
	return index, suspectMatchTime
}

// releaseNames reports whether an SDK release such as "web@4f2a91c" names this deploy.
func releaseNames(reported string, r liveRelease) bool {
	reported = strings.TrimSpace(reported)
	if i := strings.LastIndexAny(reported, "@+"); i >= 0 {
		reported = reported[i+1:]
	}
	if reported == "" {
		return false
	}
	if validCommitSHA(reported) == nil && shaMatches(strings.ToLower(reported), strings.ToLower(r.release.CommitSHA)) {
		return true
	}
	if slices.Contains(r.attempts, reported) {
		return true
	}
	repo, tag, ok := strings.Cut(r.release.Image[strings.LastIndex(r.release.Image, "/")+1:], ":")
	return ok && repo != "" && tag != "latest" && tag == reported
}

// deployingAt reports a deploy that had started but not finished at t: its new
// container can report errors before the deploy counts as live.
func deployingAt(attempts []store.DeployAttempt, t time.Time) bool {
	return slices.ContainsFunc(attempts, func(a store.DeployAttempt) bool {
		return a.Source != store.DeployAttemptSourceStop && !a.StartedAt.After(t) && (a.FinishedAt == nil || a.FinishedAt.After(t))
	})
}

func toSuspectDeploy(r liveRelease) *suspectDeploy {
	return &suspectDeploy{
		DeployID: r.release.DeployID, Image: r.release.Image, CommitSHA: r.release.CommitSHA,
		LiveAt: r.release.From, Live: r.release.Live,
	}
}

// addSuspectCommits lists the commits the deploy brought in, those touching a stack file first.
func (rt *Router) addSuspectCommits(ctx context.Context, app string, out *errorSuspectsResource, git suspectLookup) {
	if out.Previous == nil {
		out.note("no_previous")
		return
	}
	from, to := out.Previous.CommitSHA, out.Deploy.CommitSHA
	if validCommitSHA(from) != nil || validCommitSHA(to) != nil {
		out.note("no_commit")
		return
	}
	if shaMatches(from, to) {
		out.note("same_commit")
		return
	}
	commits, note := git.commits(ctx, app, from, to)
	if note != "" {
		out.note(note)
		return
	}
	out.CommitsTotal = len(commits)
	// The commit before each one is its base, so keep the list whole until files are read.
	limit := min(len(commits), rt.changesSettings().Limit(ctx, runtimesettings.KeyErrorsSuspectCommits))
	if limit < len(commits) {
		out.note("commits_truncated")
	}
	bases := make([]string, limit)
	for i := range limit {
		out.Commits = append(out.Commits, toSuspectCommit(commits[i]))
		bases[i] = from
		if i+1 < len(commits) {
			bases[i] = commits[i+1].SHA
		}
	}
	if len(out.Commits) == 0 {
		return
	}
	if len(out.StackFiles) == 0 {
		out.note("no_stack_files")
		return
	}
	rt.markLikelyCommits(ctx, app, out, bases, git)
	slices.SortStableFunc(out.Commits, func(a, b suspectCommit) int { return boolRank(a.Likely) - boolRank(b.Likely) })
}

func boolRank(first bool) int {
	if first {
		return 0
	}
	return 1
}

func (rt *Router) markLikelyCommits(ctx context.Context, app string, out *errorSuspectsResource, bases []string, git suspectLookup) {
	changed, err := git.files(ctx, app)
	if err != nil {
		out.note("files_unavailable")
		return
	}
	// One call for the whole range usually answers the question for unrelated deploys.
	if all, err := changed(ctx, out.Previous.CommitSHA, out.Deploy.CommitSHA); err == nil && len(erroringest.MatchFiles(out.StackFiles, all)) == 0 {
		out.note("no_match")
		return
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, suspectFileWorkers)
	failed := make([]bool, len(bases))
	for i := range bases {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			c := &out.Commits[i]
			files, err := changed(ctx, bases[i], c.SHA)
			if err != nil {
				failed[i] = true
				return
			}
			for _, f := range erroringest.MatchFiles(out.StackFiles, files) {
				c.Files = append(c.Files, safeGitText(f))
			}
			c.Likely = len(c.Files) > 0
		})
	}
	wg.Wait()
	switch {
	case slices.Contains(failed, true):
		out.note("files_unavailable")
	case !slices.ContainsFunc(out.Commits, func(c suspectCommit) bool { return c.Likely }):
		out.note("no_match")
	}
}

func toSuspectCommit(c repolayout.Commit) suspectCommit {
	subject, _, _ := strings.Cut(strings.TrimSpace(c.Message), "\n")
	return suspectCommit{
		SHA: c.SHA, Summary: safeGitText(subject), Author: safeGitText(c.Author),
		AuthoredAt: c.AuthoredAt, URL: safeCommitURL(c.URL),
	}
}

// safeGitText is cleanGitText cut to a length that fits a list.
func safeGitText(s string) string {
	s = cleanGitText(s)
	if r := []rune(s); len(r) > suspectTextMax {
		return string(r[:suspectTextMax]) + "..."
	}
	return s
}

// cleanGitText masks known secrets and drops control and direction characters,
// because anyone who can push writes this text and a terminal may print it.
// The second mask catches a secret that such characters had split.
func cleanGitText(s string) string {
	return secretmask.Mask(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, secretmask.Mask(s)))
}

func safeCommitURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return ""
	}
	return u.String()
}

// suspectCommits reads history starting at the deploy's own commit, so a branch
// that has moved on since does not push the range out of the window.
func (rt *Router) suspectCommits(ctx context.Context, app, fromSHA, toSHA string) ([]repolayout.Commit, string) {
	gs, err := rt.gitSources.GetGitSource(ctx, app)
	if err != nil {
		if !errors.Is(err, store.ErrGitSourceNotFound) {
			rt.logger.Error("api: error suspects: load git source failed", slog.String("error", err.Error()), slog.String("name", app))
		}
		return nil, "no_source"
	}
	if requireHTTPOrHTTPSScheme(gs.RepoURL) != nil {
		return nil, "no_source"
	}
	open := rt.repoLayoutSource
	if open == nil {
		open = func(_ context.Context, repoURL, ref, tok string, hosts repolayout.Hosts) (repolayout.Source, error) {
			return repolayout.NewAPISource(gitprovider.NewGuardedClient(), repoURL, ref, tok, hosts)
		}
	}
	token := rt.tokenForRepo(ctx, app, gs.RepoURL, gitHubAppTokenAllowed(ctx))
	src, err := open(ctx, gs.RepoURL, toSHA, token, rt.repoLayoutHosts(ctx))
	if err != nil {
		return nil, "history_unavailable"
	}
	cs, ok := src.(repolayout.CommitSource)
	if !ok {
		return nil, "history_unavailable"
	}
	commits, err := cs.Commits(ctx, rt.changesSettings().Limit(ctx, runtimesettings.KeyErrorsSuspectHistory))
	if err != nil {
		rt.logger.Warn("api: error suspects: load commits failed", slog.String("error", err.Error()), slog.String("name", app))
		return nil, "history_unavailable"
	}
	between, ok := commitsBetween(commits, fromSHA, toSHA)
	if !ok {
		return nil, "out_of_range"
	}
	return between, ""
}

// suspectFiles resolves the app's git connection once for many comparisons.
func (rt *Router) suspectFiles(ctx context.Context, app string) (func(ctx context.Context, base, head string) ([]string, error), error) {
	gs, err := rt.gitSources.GetGitSource(ctx, app)
	if err != nil {
		return nil, fmt.Errorf("load git source: %w", err)
	}
	f, err := rt.resolveForge(ctx, gs)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, base, head string) ([]string, error) {
		return f.changedFiles(ctx, changeQuery{Base: base, Head: head})
	}, nil
}

// mdCode renders untrusted text as a code span, so it cannot add links, images or mentions.
func mdCode(s string) string {
	s = strings.ReplaceAll(safeGitText(s), "`", "'")
	if strings.TrimSpace(s) == "" {
		return "(none)"
	}
	return "`" + s + "`"
}

func suspectsMarkdown(app string, issue telemetry.ErrorIssue, exceptions []erroringest.Exception, s errorSuspectsResource) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Error in %s\n\n%s\n\n", mdCode(app), mdCode(issue.Title))
	fmt.Fprintf(&b, "- First seen: %s\n- Events: %d\n- Fingerprint: %s\n", s.FirstSeen.Format(time.RFC3339), issue.Count, mdCode(issue.Fingerprint))
	if d := s.Deploy; d != nil {
		fmt.Fprintf(&b, "- Likely introduced in deploy: %s, live %s", mdCode(d.DeployID), d.LiveAt.UTC().Format(time.RFC3339))
		if d.CommitSHA != "" {
			fmt.Fprintf(&b, ", commit %s", mdCode(shortSHA(d.CommitSHA)))
		}
		b.WriteString("\n")
	}
	if len(s.Commits) > 0 {
		b.WriteString("\n### Commits in that deploy\n\n")
		for _, c := range s.Commits {
			fmt.Fprintf(&b, "- %s %s", mdCode(shortSHA(c.SHA)), mdCode(c.Summary))
			if c.Likely {
				files := make([]string, len(c.Files))
				for i, f := range c.Files {
					files[i] = mdCode(f)
				}
				fmt.Fprintf(&b, " (likely, changes %s)", strings.Join(files, ", "))
			}
			b.WriteString("\n")
		}
	}
	if len(exceptions) > 0 {
		b.WriteString("\n### Stack trace\n\n```text\n")
		for _, ex := range exceptions {
			fmt.Fprintf(&b, "%s: %s\n", mdFenced(ex.Type), mdFenced(ex.Value))
			for _, f := range slices.Backward(ex.Frames) {
				file := f.Filename
				if file == "" {
					file = f.AbsPath
				}
				fmt.Fprintf(&b, "  at %s (%s:%d)\n", mdFenced(f.Function), mdFenced(displayFrameURL(file)), f.Lineno)
			}
		}
		b.WriteString("```\n")
	}
	if len(s.Notes) > 0 {
		b.WriteString("\n")
		for _, n := range s.Notes {
			fmt.Fprintf(&b, "Note: %s\n", n.Message)
		}
	}
	return b.String()
}

// displayFrameURL drops the parts of a browser frame URL that can carry user data:
// query, fragment and userinfo. It cleans first, since a hidden character
// could mask the URL's shape.
func displayFrameURL(file string) string {
	file = cleanGitText(file)
	if i := strings.IndexAny(file, "?#"); i >= 0 {
		file = file[:i]
	}
	scheme, rest, ok := strings.Cut(file, "://")
	if !ok {
		return file
	}
	host, path, hasPath := strings.Cut(rest, "/")
	host = host[strings.LastIndex(host, "@")+1:]
	if hasPath {
		path = "/" + path
	}
	return scheme + "://" + host + path
}

func mdFenced(s string) string { return strings.ReplaceAll(safeGitText(s), "`", "'") }
