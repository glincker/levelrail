// Package cleanstop notices apps that are killed on every stop, says why and plans one fix.
package cleanstop

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Stop is one measured stop of an app container.
type Stop struct {
	App       string
	Container string
	At        time.Time
	Forced    bool
	// Seconds is how long the stop took, negative when the signal time is unknown.
	Seconds float64
	// Wait is how long the container was allowed to take.
	Wait int
}

// EventReader is the slice of the app event store a summary reads.
type EventReader interface {
	ListAppEvents(ctx context.Context, name string, before *store.AppEventCursor, after time.Time, kinds []string, limit int) ([]store.AppEvent, error)
}

const (
	wordForced = "killed"
	wordClean  = "exited"
)

var detailRe = regexp.MustCompile(`^(killed|exited) after (unknown|[0-9.]+) s, allowed (\d+) s, container (\S+)$`)

// workerRe splits PROCESS-HASH[-rN], what follows SERVICE_p_ in a worker container name.
var workerRe = regexp.MustCompile(`^(.+)-[0-9a-f]+(?:-r[0-9]+)?$`)

// workerProcess names the worker process of container, empty for the web process.
func workerProcess(app, container string) string {
	rest, ok := strings.CutPrefix(container, app+"_p_")
	if !ok {
		return ""
	}
	if m := workerRe.FindStringSubmatch(rest); m != nil {
		return m[1]
	}
	return ""
}

// Event renders s as a timeline event. The detail is also how it is read back.
func (s Stop) Event() store.AppEvent {
	// ref: 82e4b2b53a85
	word, took := wordClean, "unknown"
	if s.Forced {
		word = wordForced
	}
	if s.Seconds >= 0 {
		took = strconv.FormatFloat(s.Seconds, 'f', 1, 64)
	}
	title := "The old version stopped cleanly"
	switch {
	case s.Forced:
		title = fmt.Sprintf("%d s waiting for the old version to stop, then killed", s.Wait)
	case s.Seconds >= 0:
		title = fmt.Sprintf("The old version stopped cleanly in %s s", took)
	}
	// A worker gets its own kind, so the app's state and fix stay about the web process.
	kind := store.AppEventContainerStop
	if name := workerProcess(s.App, s.Container); name != "" {
		kind, title = store.AppEventWorkerStop, "Worker "+name+": "+strings.ToLower(title[:1])+title[1:]
	}
	return store.AppEvent{
		AppName: s.App, Kind: kind, Actor: "system", Title: title, CreatedAt: s.At,
		Detail: fmt.Sprintf("%s after %s s, allowed %d s, container %s", word, took, s.Wait, s.Container),
	}
}

// FromEvent reads a stop back from its event, false for a detail it does not understand.
func FromEvent(e store.AppEvent) (Stop, bool) {
	m := detailRe.FindStringSubmatch(e.Detail)
	if m == nil {
		return Stop{}, false
	}
	s := Stop{App: e.AppName, At: e.CreatedAt, Forced: m[1] == wordForced, Seconds: -1, Container: m[4]}
	if v, err := strconv.ParseFloat(m[2], 64); err == nil {
		s.Seconds = v
	}
	s.Wait, _ = strconv.Atoi(m[3])
	return s, true
}

// Recent returns app's newest measured stops, newest first.
func Recent(ctx context.Context, r EventReader, app string, limit int) ([]Stop, error) {
	events, err := r.ListAppEvents(ctx, app, nil, time.Time{}, []string{store.AppEventContainerStop}, limit)
	if err != nil {
		return nil, fmt.Errorf("cleanstop: list stops of %q: %w", app, err)
	}
	return FromEvents(events), nil
}

// FromEvents reads the stops among events, keeping their order.
func FromEvents(events []store.AppEvent) []Stop {
	out := make([]Stop, 0, len(events))
	for _, e := range events {
		if s, ok := FromEvent(e); ok {
			out = append(out, s)
		}
	}
	return out
}

// States of an app. "Not measured" and "no data" are never "clean".
const (
	StateForced      = "forced"
	StateClean       = "clean"
	StateNoData      = "no_data"
	StateNotMeasured = "not_measured"
)

// Summary counts recent stops.
type Summary struct {
	State  string
	Stops  int
	Forced int
	Last   *Stop
}

// Summarize judges stops, newest first. The newest decides the state, so a fix that worked shows at once.
func Summarize(stops []Stop) Summary {
	s := Summary{State: StateNoData, Stops: len(stops)}
	if len(stops) == 0 {
		return s
	}
	for _, st := range stops {
		if st.Forced {
			s.Forced++
		}
	}
	s.Last, s.State = &stops[0], StateClean
	if stops[0].Forced {
		s.State = StateForced
	}
	return s
}
