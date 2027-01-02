package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	replayedPromotionNotice = "already promoted by an earlier identical request, following that deploy"
	// The history row is written after the last app of a promotion, so an attempt can be a little older.
	replayHistorySlack = 5 * time.Minute
	// Tolerated clock difference when only this machine's clock is known.
	replayClockSkew = 30 * time.Second
	// History rows read to find the replayed promotion; the server caps the page size itself.
	replayHistoryRows = 100
)

// replayedPromotion dates the promotion an earlier identical request made.
type replayedPromotion struct {
	history []apiclient.EnvironmentPromotion
	sentAt  time.Time
}

// loadReplayedPromotion reads the target environment's promotion history. Without it only an attempt
// made since sentAt, just before this command's own request, is accepted.
func loadReplayedPromotion(client *Client, envID string, sentAt, deadline time.Time) *replayedPromotion {
	// ref: b54f233273ac
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	p := &replayedPromotion{sentAt: sentAt}
	if list, err := client.ListEnvironmentPromotions(ctx, envID, replayHistoryRows, ""); err == nil {
		p.history = list.Items
	}
	return p
}

// window returns the oldest start time the replayed attempt can have, and the time after which
// a different image is a newer deploy.
func (p *replayedPromotion) window(t promotionTarget) (oldest, newer time.Time) {
	digest := imageRefDigest(t.image)
	for _, promo := range p.history {
		at, err := time.Parse(time.RFC3339Nano, promo.At)
		if err != nil {
			continue
		}
		for _, a := range promo.Apps {
			// A failed or blocked row carries a reason and never started an attempt.
			if a.App == t.app && a.Reason == "" && sameDeployedImage(t.image, digest, &deployAttemptResource{Image: a.ToImage, ImageDigest: a.ToDigest}) {
				return at.Add(-replayHistorySlack), at
			}
		}
	}
	return p.sentAt.Add(-replayClockSkew), p.sentAt.Add(replayClockSkew)
}

type promotionTarget struct{ app, image string }

// promotionWait waits for the apps of one promotion or undo under a shared deadline.
type promotionWait struct {
	client         deployAttemptFetcher
	replay         *replayedPromotion // nil unless the server answered with a stored replay
	deadline       time.Time
	what           string
	stdout, stderr io.Writer
	jsonOut        bool
}

// all waits for every target and returns the worst exit code.
func (w promotionWait) all(targets []promotionTarget, prior map[string]string) int {
	worst := exitOK
	for i, t := range targets {
		rc := w.one(t, prior[t.app], len(targets)-i)
		if rc != exitOK && (worst == exitOK || rc == exitDeployFailed) {
			worst = rc
		}
	}
	return worst
}

func (w promotionWait) one(t promotionTarget, priorID string, appsLeft int) int {
	attemptID := ""
	if w.replay != nil && t.image != "" {
		// An even share of the time left, so one lookup cannot starve the other apps.
		id, superseded := w.findReplayed(t, time.Now().Add(time.Until(w.deadline)/time.Duration(appsLeft)))
		if superseded {
			_, _ = fmt.Fprintf(w.stderr, "%s of %q was superseded by a newer deploy with a different image\n", w.what, t.app)
			return exitDeployFailed
		}
		if id == "" {
			_, _ = fmt.Fprintf(w.stderr, "timed out looking for the deploy the earlier %s of %q made\n", w.what, t.app)
			return exitDeployTimeout
		}
		attemptID = id
	}
	return waitForAppRollout(w.client, t.app, priorID, attemptID, time.Until(w.deadline), w.what, w.stdout, w.stderr, w.jsonOut)
}

// findReplayed polls for the attempt the replayed promotion made. superseded means a later deploy
// with another image replaced it.
func (w promotionWait) findReplayed(t promotionTarget, limit time.Time) (id string, superseded bool) {
	ctx, cancel := context.WithDeadline(context.Background(), limit)
	defer cancel()
	oldest, newer := w.replay.window(t)
	for {
		if attempts, err := w.attemptsSince(ctx, t.app, oldest); err == nil {
			if id, superseded = matchReplayed(attempts, t.image, oldest, newer); id != "" || superseded {
				return id, superseded
			}
		}
		select {
		case <-ctx.Done():
			return "", false
		case <-time.After(waitPollInterval):
		}
	}
}

// attemptsSince reads newest first pages until one reaches back past oldest.
func (w promotionWait) attemptsSince(ctx context.Context, app string, oldest time.Time) ([]deployAttemptResource, error) {
	var rows []deployAttemptResource
	filter := apiclient.DeployAttemptFilter{Limit: deployPollPage}
	for range rolloutHistoryMaxPages {
		page, next, err := w.client.ListDeployAttemptsPage(ctx, app, filter)
		if err != nil {
			return nil, fmt.Errorf("list deploy attempts for app %q: %w", app, err)
		}
		rows = append(rows, page...)
		if next == "" || (len(page) > 0 && page[len(page)-1].StartedAt.Before(oldest)) {
			break
		}
		filter.Cursor = next
	}
	return rows, nil
}

// matchReplayed scans attempts, newest first, down to oldest.
func matchReplayed(attempts []deployAttemptResource, image string, oldest, newer time.Time) (id string, superseded bool) {
	digest := imageRefDigest(image)
	otherAbove, otherNewer := false, false
	for i := range attempts {
		a := &attempts[i]
		if a.StartedAt.Before(oldest) {
			break
		}
		if sameDeployedImage(image, digest, a) {
			return a.ID, otherAbove
		}
		switch a.Status {
		case "failed", "canceled", "superseded", "refused":
			// Never went live, so it replaced nothing.
			continue
		}
		otherAbove = true
		otherNewer = otherNewer || a.StartedAt.After(newer)
	}
	return "", otherNewer
}
