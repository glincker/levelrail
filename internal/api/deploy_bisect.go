package api

import (
	"fmt"
	"log/slog"
	"math/bits"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type bisectRelease struct {
	DeployID  string    `json:"deploy_id"`
	Image     string    `json:"image"`
	CommitSHA string    `json:"commit_sha,omitempty"`
	StartedAt time.Time `json:"started_at"`
}

// deployBisectResource carries no server state: the caller sends every mark on each call.
type deployBisectResource struct {
	LastGood  bisectRelease   `json:"last_good"`
	FirstBad  bisectRelease   `json:"first_bad"`
	Next      *bisectRelease  `json:"next,omitempty"`
	Culprit   *bisectRelease  `json:"culprit,omitempty"`
	Suspects  []bisectRelease `json:"suspects,omitempty"`
	Remaining int             `json:"remaining"`
	StepsLeft int             `json:"steps_left"`
}

type bisectMarks struct{ good, bad, skip []string }

// bisectReleases lists each image that once ran, oldest first. A redeploy or rollback
// of an image already listed is the same release.
func bisectReleases(attempts []store.DeployAttempt) (releases []bisectRelease, indexByID map[string]int) {
	// ref: 1239c3a2c198
	ordered := slices.Clone(attempts)
	slices.SortStableFunc(ordered, func(a, b store.DeployAttempt) int { return a.StartedAt.Compare(b.StartedAt) })
	byImage := map[string]int{}
	indexByID = map[string]int{}
	for _, a := range ordered {
		if a.Status != store.DeployAttemptStatusSucceeded {
			continue
		}
		i, seen := byImage[a.Image]
		if !seen {
			i = len(releases)
			byImage[a.Image] = i
			releases = append(releases, bisectRelease{DeployID: a.ID, Image: a.Image, CommitSHA: a.CommitSHA, StartedAt: a.StartedAt})
		}
		indexByID[a.ID] = i
	}
	return releases, indexByID
}

// planBisect narrows the range between the newest good and the oldest bad release.
func planBisect(attempts []store.DeployAttempt, m bisectMarks) (deployBisectResource, error) {
	releases, index := bisectReleases(attempts)
	at := func(id string) (int, error) {
		i, ok := index[id]
		if !ok {
			return 0, fmt.Errorf("deploy %q is not a successful deploy of this app", id)
		}
		return i, nil
	}
	lo, hi := -1, len(releases)
	for _, id := range m.good {
		i, err := at(id)
		if err != nil {
			return deployBisectResource{}, err
		}
		lo = max(lo, i)
	}
	for _, id := range m.bad {
		i, err := at(id)
		if err != nil {
			return deployBisectResource{}, err
		}
		hi = min(hi, i)
	}
	if lo < 0 || hi == len(releases) {
		return deployBisectResource{}, fmt.Errorf("mark at least one good and one bad deploy")
	}
	if lo >= hi {
		return deployBisectResource{}, fmt.Errorf("the good release must be older than the bad one")
	}
	skipped := map[int]bool{}
	for _, id := range m.skip {
		i, err := at(id)
		if err != nil {
			return deployBisectResource{}, err
		}
		skipped[i] = true
	}
	var open, passed []bisectRelease
	for i := lo + 1; i < hi; i++ {
		if skipped[i] {
			passed = append(passed, releases[i])
		} else {
			open = append(open, releases[i])
		}
	}
	out := deployBisectResource{LastGood: releases[lo], FirstBad: releases[hi], Remaining: len(open), StepsLeft: bits.Len(uint(len(open)))}
	switch {
	case len(open) > 0:
		out.Next = &open[len(open)/2]
	case len(passed) > 0:
		// Untestable releases sit between the marks, so any of them could be the one.
		out.Suspects = append(passed, releases[hi])
	default:
		out.Culprit = &releases[hi]
	}
	return out, nil
}

// handleDeployBisect suggests the next release to try. It never deploys anything itself.
func (rt *Router) handleDeployBisect(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !rt.requireReadableApp(w, r, name) {
		return
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: deploy bisect: list attempts failed", err, slog.String("name", name))
		return
	}
	q := r.URL.Query()
	out, err := planBisect(attempts, bisectMarks{good: q["good"], bad: q["bad"], skip: q["skip"]})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}
