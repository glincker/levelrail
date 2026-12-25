package telemetry

import (
	"slices"
	"time"
)

// drainMaxGaps bounds the holes kept per resource; the two oldest are merged beyond it.
const drainMaxGaps = 16

// DrainGap is one hole in a drain: the log times of the first and last line that never arrived.
type DrainGap struct {
	From  time.Time
	To    time.Time
	Lines int64
	// Expired is true once part of the hole aged out of the log retention.
	Expired bool
	// incarnation keeps a later app of the same name away from these lines.
	incarnation string
	// open is true until a later batch is delivered.
	open bool
}

// Gaps returns the holes of one life of a resource, oldest first. Holes of another life are dropped and
// the start moves up to cutoff, so a hole partly aged out can still be cleared. They live in memory.
func (f *DrainForwarder) Gaps(resourceID, incarnation string, cutoff time.Time) []DrainGap {
	// ref: 01d0f21d9347
	f.mu.Lock()
	defer f.mu.Unlock()
	var keep []DrainGap
	for _, g := range f.gaps[resourceID] {
		if g.incarnation != incarnation || g.To.Before(cutoff) {
			continue
		}
		if g.From.Before(cutoff) {
			g.From, g.Expired = cutoff, true
		}
		keep = append(keep, g)
	}
	f.setGapsLocked(resourceID, keep)
	return slices.Clone(keep)
}

func (f *DrainForwarder) setGapsLocked(resourceID string, gaps []DrainGap) {
	if len(gaps) == 0 {
		delete(f.gaps, resourceID)
		return
	}
	if f.gaps == nil {
		f.gaps = map[string][]DrainGap{}
	}
	f.gaps[resourceID] = gaps
}

// recordGap takes the times of the lines themselves, since send times would miss the range stored.
func (f *DrainForwarder) recordGap(resourceID, incarnation string, lost []LogEntry) {
	if len(lost) == 0 {
		return
	}
	from, to := lost[0].Timestamp, lost[0].Timestamp
	for _, e := range lost[1:] {
		if e.Timestamp.Before(from) {
			from = e.Timestamp
		}
		if e.Timestamp.After(to) {
			to = e.Timestamp
		}
	}
	f.recordHole(resourceID, incarnation, from, to, int64(len(lost)))
}

func (f *DrainForwarder) recordHole(resourceID, incarnation string, from, to time.Time, lines int64) {
	if to.Before(from) {
		from, to = to, from
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	gaps := f.gaps[resourceID]
	if n := len(gaps); n > 0 && gaps[n-1].incarnation != incarnation {
		gaps = nil
	}
	if n := len(gaps); n > 0 && gaps[n-1].open {
		g := &gaps[n-1]
		if from.Before(g.From) {
			g.From = from
		}
		if to.After(g.To) {
			g.To = to
		}
		g.Lines += lines
		return
	}
	gaps = append(gaps, DrainGap{From: from, To: to, Lines: lines, incarnation: incarnation, open: true})
	if len(gaps) > drainMaxGaps {
		gaps[1] = DrainGap{From: gaps[0].From, To: gaps[1].To, Lines: gaps[0].Lines + gaps[1].Lines, incarnation: incarnation}
		gaps = gaps[1:]
	}
	f.setGapsLocked(resourceID, gaps)
}

// dropWatch turns lines skipped for a slow drain into a hole, from the line read when the skip was
// noticed to the first one read after what was already queued.
type dropWatch struct {
	pending bool
	queued  int
	from    time.Time
	lines   int64
}

// received is called for every line read; queued is what still waits in the channel.
func (d *dropWatch) received(at time.Time, queued int, takeDropped func() int64, record func(from, to time.Time, lines int64)) {
	if d.pending {
		if d.queued > 0 {
			d.queued--
			return
		}
		d.pending = false
		record(d.from, at, d.lines)
	}
	if n := takeDropped(); n > 0 {
		*d = dropWatch{pending: true, queued: queued, from: at, lines: n}
	}
}

// flush ends a hole no later line will close.
func (d *dropWatch) flush(now time.Time, takeDropped func() int64, record func(from, to time.Time, lines int64)) {
	if !d.pending {
		return
	}
	d.pending = false
	record(d.from, now, d.lines+takeDropped())
}

func (f *DrainForwarder) closeGap(resourceID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if gaps := f.gaps[resourceID]; len(gaps) > 0 {
		gaps[len(gaps)-1].open = false
	}
}

// trimGaps forgets what a resend of [since, upTo) delivered. A hole that starts before since stays,
// and one that grew past upTo keeps its rest.
func (f *DrainForwarder) trimGaps(resourceID, incarnation string, since, upTo time.Time, sent int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var keep []DrainGap
	for _, g := range f.gaps[resourceID] {
		switch {
		case g.incarnation != incarnation || g.From.Before(since) || !g.From.Before(upTo):
			keep = append(keep, g)
		case g.To.Before(upTo):
			sent -= g.Lines
		default:
			g.From = upTo
			g.Lines = max(g.Lines-max(sent, 0), 0)
			sent = 0
			keep = append(keep, g)
		}
	}
	f.setGapsLocked(resourceID, keep)
}

// NewSink builds the same sink the live drain sends through.
func (f *DrainForwarder) NewSink(cfg DrainConfig) (DrainSink, error) {
	if cfg.CredentialUnavailable {
		return nil, errDrainCredential
	}
	return f.buildSink(cfg)
}
