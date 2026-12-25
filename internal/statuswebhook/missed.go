package statuswebhook

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// missedKeep caps the events kept for a paused subscriber; older ones are dropped.
const missedKeep = 200

// Catch-up actions a person may pick for missed or failed events.
const (
	CatchUpSend   = "send"
	CatchUpLatest = "latest"
	CatchUpSkip   = "skip"
)

// ErrPaused means events cannot be queued for a subscriber that is still paused.
var ErrPaused = errors.New("statuswebhook: resume the webhook first")

// Backlog is what a subscriber did not receive. Capped means older missed events may have been dropped.
type Backlog struct {
	Missed []store.StatusWebhookDelivery
	Failed []store.StatusWebhookDelivery
	Capped bool
}

// CatchUpResult counts what one catch-up did.
type CatchUpResult struct {
	Queued      int `json:"queued"`
	Skipped     int `json:"skipped"`
	Unpublished int `json:"unpublished"`
}

// Hold turns queued deliveries into missed ones. Call it before a resume.
func (s *Service) Hold(ctx context.Context, id string) error {
	// ref: 2326c8c849fd
	return s.st.MarkStatusWebhookPendingMissed(ctx, id)
}

// Backlog lists a subscriber's missed and failed events, oldest first.
func (s *Service) Backlog(ctx context.Context, id string) (Backlog, error) {
	if _, err := s.st.GetStatusWebhook(ctx, id); err != nil {
		return Backlog{}, err
	}
	missed, err := s.st.ListStatusWebhookDeliveriesByState(ctx, id, store.WebhookMissed, missedKeep)
	if err != nil {
		return Backlog{}, err
	}
	failed, err := s.st.ListStatusWebhookDeliveriesByState(ctx, id, store.WebhookFailed, missedKeep)
	if err != nil {
		return Backlog{}, err
	}
	failed = slices.DeleteFunc(failed, func(d store.StatusWebhookDelivery) bool { return d.EventType == Ping })
	return Backlog{Missed: missed, Failed: failed, Capped: len(missed) >= missedKeep}, nil
}

// Subject returns what an event is about: the incident or component id and its public name.
func Subject(payload string) (id, name string) {
	var env Envelope
	if err := json.Unmarshal([]byte(payload), &env); err != nil {
		return "", ""
	}
	switch {
	case env.Incident != nil:
		return env.Incident.ID, env.Incident.Title
	case env.Component != nil:
		return env.Component.ID, env.Component.Name
	}
	return "", ""
}

// CatchUp queues or skips the listed deliveries, which are the ones the person saw. Rows that
// visible rejects (unpublished since) are skipped, never sent.
func (s *Service) CatchUp(ctx context.Context, id, action string, ids []string, visible func(Envelope) bool) (CatchUpResult, error) {
	var res CatchUpResult
	if action != CatchUpSend && action != CatchUpLatest && action != CatchUpSkip {
		return res, ValidationError("action must be send, latest or skip")
	}
	if len(ids) == 0 {
		return res, ValidationError("ids is required")
	}
	w, err := s.st.GetStatusWebhook(ctx, id)
	if err != nil {
		return res, err
	}
	if w.Paused && action != CatchUpSkip {
		return res, ErrPaused
	}
	backlog, err := s.Backlog(ctx, id)
	if err != nil {
		return res, err
	}
	rows := slices.DeleteFunc(append(backlog.Missed, backlog.Failed...), func(d store.StatusWebhookDelivery) bool { return !slices.Contains(ids, d.ID) })
	slices.SortStableFunc(rows, func(a, b store.StatusWebhookDelivery) int { return a.CreatedAt.Compare(b.CreatedAt) })
	newest := map[string]string{}
	for _, d := range rows {
		subject, _ := Subject(d.Payload)
		newest[subject] = d.ID
	}
	// Whole seconds in the past keep the stored text order equal to the time order.
	base := s.now().UTC().Truncate(time.Second).Add(-time.Duration(len(rows)+1) * time.Second)
	for i, d := range rows {
		send := action != CatchUpSkip
		if send && action == CatchUpLatest {
			subject, _ := Subject(d.Payload)
			send = newest[subject] == d.ID
		}
		if send {
			var env Envelope
			if json.Unmarshal([]byte(d.Payload), &env) != nil || !visible(env) {
				res.Unpublished++
				send = false
			}
		}
		if send {
			ok, err := s.st.RequeueStatusWebhookDelivery(ctx, id, d.ID, base.Add(time.Duration(i)*time.Second))
			if err != nil {
				return res, err
			}
			if ok {
				res.Queued++
			}
			continue
		}
		ok, err := s.st.SkipStatusWebhookDelivery(ctx, id, d.ID)
		if err != nil {
			return res, err
		}
		if ok {
			res.Skipped++
		}
	}
	return res, nil
}
