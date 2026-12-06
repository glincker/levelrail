package api

import (
	"context"

	"github.com/glincker/levelrail/internal/store"
)

// lastServingImage returns the image of the newest confirmed-serving attempt, for when the newest attempt is not serving yet.
func (rt *Router) lastServingImage(ctx context.Context, svc store.DesiredService) (image string, ok bool) {
	if rt.deployAttempts == nil {
		return "", false
	}
	p, ok := rt.deployAttempts.(deployAttemptPager)
	if !ok {
		attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, svc.Name)
		if err != nil || len(attempts) == 0 {
			return "", false
		}
		return pickServingImage(attempts, svc.Image)
	}
	// Newest row first: it usually settles the answer, and older rows are read in small pages only when needed.
	var after *store.DeployAttemptKey
	first := true
	for {
		rows, err := p.ListDeployAttemptsPage(ctx, svc.Name, after, lastServingPage)
		if err != nil || len(rows) == 0 {
			return "", false
		}
		k := store.KeyOf(rows[len(rows)-1])
		more := len(rows) == lastServingPage
		if first {
			first = false
			if !newestNotServing(rows[0], svc.Image) {
				return "", false
			}
			rows = rows[1:]
		}
		if img, ok := firstOtherServingImage(rows, svc.Image); ok {
			return img, true
		}
		if !more {
			return "", false
		}
		after = &k
	}
}

// lastServingPage is the page size of the older-attempt scan.
const lastServingPage = 25

// newestNotServing reports whether the newest attempt is built for desired but not serving yet.
func newestNotServing(newest store.DeployAttempt, desired string) bool {
	if newest.Image != desired || newest.RolloutState == store.RolloutStateServing || isStaticAttempt(newest) {
		return false
	}
	return newest.Status == store.DeployAttemptStatusSucceeded || newest.Status == store.DeployAttemptStatusRunning
}

func firstOtherServingImage(older []store.DeployAttempt, desired string) (string, bool) {
	for _, a := range older {
		if a.RolloutState == store.RolloutStateServing && a.Image != "" && a.Image != desired {
			return a.Image, true
		}
	}
	return "", false
}

// pickServingImage expects attempts newest first.
func pickServingImage(attempts []store.DeployAttempt, desired string) (string, bool) {
	if !newestNotServing(attempts[0], desired) {
		return "", false
	}
	return firstOtherServingImage(attempts[1:], desired)
}
