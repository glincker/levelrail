package incident

import (
	"slices"
	"sort"
	"time"
)

// Timeline entry sources.
const (
	TimelineAlert  = "alert"
	TimelineDeploy = "deploy"
	TimelineEvent  = "event"
	TimelineNode   = "node"
)

// TimelineEntry is one thing that happened to an app inside the window.
type TimelineEntry struct {
	At     time.Time `json:"at"`
	Source string    `json:"source"`
	Title  string    `json:"title"`
	Detail string    `json:"detail,omitempty"`
	// Trouble marks a failure, alert or outage; routine changes leave it false.
	Trouble bool `json:"-"`
}

// BuildTimeline keeps the entries inside [from, to] sorted oldest first. The probable
// cause is the earliest trouble entry, and there is none when nothing in the window is trouble.
func BuildTimeline(entries []TimelineEntry, from, to time.Time) (sorted []TimelineEntry, probable *TimelineEntry) {
	// ref: 8345f81827fb
	for _, e := range entries {
		if !e.At.Before(from) && !e.At.After(to) {
			sorted = append(sorted, e)
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].At.Before(sorted[j].At) })
	if i := slices.IndexFunc(sorted, func(e TimelineEntry) bool { return e.Trouble }); i >= 0 {
		first := sorted[i]
		probable = &first
	}
	return sorted, probable
}
