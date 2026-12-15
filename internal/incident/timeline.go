package incident

import (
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
}

// BuildTimeline keeps the entries inside [from, to] sorted oldest first. The probable
// cause is only the earliest entry; ranking causes is a separate decision.
func BuildTimeline(entries []TimelineEntry, from, to time.Time) (sorted []TimelineEntry, probable *TimelineEntry) {
	// ref: 8345f81827fb
	for _, e := range entries {
		if !e.At.Before(from) && !e.At.After(to) {
			sorted = append(sorted, e)
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].At.Before(sorted[j].At) })
	if len(sorted) > 0 {
		first := sorted[0]
		probable = &first
	}
	return sorted, probable
}
