// Package rehearsal replays captured reads against the old and new release and gives a verdict.
// A report carries statuses, timings and JSON key paths only, never bodies, headers or queries.
package rehearsal

import (
	"context"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/prpreview"
	"github.com/glincker/levelrail/internal/reqinspect"
	"github.com/glincker/levelrail/internal/secretmask"
)

// Verdict is the outcome of a rehearsal.
type Verdict string

// The possible verdicts. Inconclusive means nothing proved the releases alike.
const (
	VerdictSame         Verdict = "same"
	VerdictDifferent    Verdict = "different"
	VerdictInconclusive Verdict = "inconclusive"
)

// Reasons an item differs.
const (
	ReasonStatus      = "status"
	ReasonShape       = "shape"
	ReasonContentType = "content_type"
	ReasonNoAnswer    = "new_release_no_answer"
)

const maxReportedKeys = 20

// Replayer sends one safe replay; *reqinspect.Store is the real one.
type Replayer interface {
	ReplaySafe(ctx context.Context, rec *reqinspect.Record, target reqinspect.SafeTarget, ownerOf func(host string) string, clientIPHeaders ...string) (reqinspect.ReplayResult, error)
}

// Run describes one rehearsal: the captured traffic and where each release answers.
type Run struct {
	Records         []*reqinspect.Record
	Old             reqinspect.SafeTarget
	New             reqinspect.SafeTarget
	OwnerOf         func(host string) string
	ClientIPHeaders []string
}

// Side is one release's answer.
type Side struct {
	Status     int     `json:"status"`
	DurationMs float64 `json:"duration_ms"`
	Error      string  `json:"error,omitempty"`
}

// Item is one replayed request.
type Item struct {
	Method       string   `json:"method"`
	Path         string   `json:"path"`
	Old          Side     `json:"old"`
	New          Side     `json:"new"`
	Reasons      []string `json:"reasons,omitempty"`
	ShapeAdded   []string `json:"shape_added,omitempty"`
	ShapeRemoved []string `json:"shape_removed,omitempty"`
	// Compared is false when the old release gave no answer or both refused the request.
	Compared bool `json:"compared"`
	// Refused means both releases answered 401 or 403, as signed in pages do without credentials.
	Refused bool `json:"refused,omitempty"`
	Slower  bool `json:"slower,omitempty"`
}

// Counts are the numbers behind a verdict. Eligible over Captured is the coverage.
type Counts struct {
	Captured int `json:"captured"`
	Eligible int `json:"eligible"`
	Selected int `json:"selected"`
	Replayed int `json:"replayed"`
	Compared int `json:"compared"`
	Refused  int `json:"refused"`
	Differs  int `json:"differs"`
	Slower   int `json:"slower"`
}

// Report is the deterministic result. Slower requests never change the verdict.
type Report struct {
	Verdict Verdict `json:"verdict"`
	Counts  Counts  `json:"counts"`
	Items   []Item  `json:"items"`
}

// Select keeps the newest distinct safe reads that reached the app, up to limit.
// eligible counts every safe read, repeats included.
func Select(records []*reqinspect.Record, limit int) (selected []*reqinspect.Record, eligible int) {
	// ref: 488bc60621e7
	seen := map[string]bool{}
	for _, rec := range records {
		if !safe(rec) {
			continue
		}
		eligible++
		key := rec.Method + " " + rec.Path + "?" + reqinspect.SafeQuery(rec.RawQuery)
		if seen[key] || len(selected) >= limit {
			continue
		}
		seen[key] = true
		selected = append(selected, rec)
	}
	return selected, eligible
}

func safe(rec *reqinspect.Record) bool {
	return (rec.Method == http.MethodGet || rec.Method == http.MethodHead) &&
		!rec.Replayed && !rec.Rejected && !rec.Upgrade && !rec.Truncated
}

// Do replays the selected requests, old release first. A cancelled context
// stops the run, and a run cut short is never reported as the same.
func Do(ctx context.Context, r Replayer, run Run, opts Options) Report {
	selected, eligible := Select(run.Records, opts.MaxRequests)
	rep := Report{
		Counts: Counts{Captured: len(run.Records), Eligible: eligible, Selected: len(selected)},
		Items:  make([]Item, 0, len(selected)),
	}
	for _, rec := range selected {
		if ctx.Err() != nil {
			break
		}
		old, oldErr := r.ReplaySafe(ctx, rec, run.Old, run.OwnerOf, run.ClientIPHeaders...)
		next, nextErr := r.ReplaySafe(ctx, rec, run.New, run.OwnerOf, run.ClientIPHeaders...)
		if ctx.Err() != nil {
			break
		}
		item := compare(old, oldErr, next, nextErr, opts)
		item.Method, item.Path = rec.Method, secretmask.Mask(rec.Path)
		rep.add(item)
	}
	rep.Verdict = verdict(rep.Counts)
	return rep
}

func (r *Report) add(item Item) {
	r.Items = append(r.Items, item)
	r.Counts.Replayed++
	if item.Compared {
		r.Counts.Compared++
	}
	if item.Refused {
		r.Counts.Refused++
	}
	if len(item.Reasons) > 0 {
		r.Counts.Differs++
	}
	if item.Slower {
		r.Counts.Slower++
	}
}

func verdict(c Counts) Verdict {
	switch {
	case c.Differs > 0:
		return VerdictDifferent
	case c.Compared == 0 || c.Replayed < c.Selected:
		return VerdictInconclusive
	}
	return VerdictSame
}

func compare(old reqinspect.ReplayResult, oldErr error, next reqinspect.ReplayResult, nextErr error, opts Options) Item {
	item := Item{Old: side(old, oldErr), New: side(next, nextErr)}
	if oldErr != nil {
		return item
	}
	if nextErr != nil {
		item.Compared = true
		item.Reasons = []string{ReasonNoAnswer}
		return item
	}
	if old.Status == next.Status && (old.Status == http.StatusUnauthorized || old.Status == http.StatusForbidden) {
		item.Refused = true
		return item
	}
	item.Compared = true
	item.Slower = next.DurationMs >= old.DurationMs*float64(opts.SlowPercent)/100 &&
		next.DurationMs-old.DurationMs > float64(opts.SlowFloor)/float64(time.Millisecond)
	if old.Status != next.Status {
		item.Reasons = append(item.Reasons, ReasonStatus)
	}
	if mediaType(old.Headers) != mediaType(next.Headers) {
		item.Reasons = append(item.Reasons, ReasonContentType)
	}
	if !old.Truncated && !next.Truncated {
		added, removed := prpreview.ShapeDiff(shape(old.Body, opts.IgnoreKeys), shape(next.Body, opts.IgnoreKeys))
		if len(added)+len(removed) > 0 {
			item.Reasons = append(item.Reasons, ReasonShape)
			item.ShapeAdded, item.ShapeRemoved = reportKeys(added), reportKeys(removed)
		}
	}
	return item
}

func side(res reqinspect.ReplayResult, err error) Side {
	if err != nil {
		return Side{Error: secretmask.Mask(err.Error())}
	}
	return Side{Status: res.Status, DurationMs: res.DurationMs}
}

func mediaType(h map[string][]string) string {
	t, _, err := mime.ParseMediaType(http.Header(h).Get("Content-Type"))
	if err != nil {
		return ""
	}
	return t
}

func shape(body string, ignore []string) []string {
	return slices.DeleteFunc(prpreview.Shape(body), func(entry string) bool {
		path := entry
		if i := strings.LastIndexByte(entry, ':'); i >= 0 {
			path = entry[:i]
		}
		return ignored(path, ignore)
	})
}

// ignored matches a $ path with everything below it, or a key name at any depth.
func ignored(path string, ignore []string) bool {
	segments := strings.Split(strings.ReplaceAll(path, "[]", ""), ".")
	for _, key := range ignore {
		if strings.HasPrefix(key, "$") {
			rest, ok := strings.CutPrefix(path, key)
			if ok && (rest == "" || rest[0] == '.' || rest[0] == '[') {
				return true
			}
		} else if slices.Contains(segments[1:], key) {
			return true
		}
	}
	return false
}

// reportKeys masks and bounds key paths, since a JSON key can itself be a value.
func reportKeys(keys []string) []string {
	keys = keys[:min(len(keys), maxReportedKeys)]
	for i, k := range keys {
		keys[i] = secretmask.Mask(k)
	}
	return keys
}
