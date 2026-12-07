package deploytimeline

import (
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Marker kinds drawn as vertical lines on metric charts.
const (
	MarkerDeploy   = "deploy"
	MarkerRollback = "rollback"
	MarkerConfig   = "config"
)

// Marker is one change in a chart window.
type Marker struct {
	At       time.Time `json:"at"`
	Kind     string    `json:"kind"`
	DeployID string    `json:"deploy_id"`
	Commit   string    `json:"commit,omitempty"`
	Actor    string    `json:"actor,omitempty"`
}

// Markers lists the attempts that changed the running app inside [from, to],
// oldest first, keeping the newest limit when the window holds more.
func Markers(attempts []store.DeployAttempt, from, to time.Time, limit int) []Marker {
	// ref: eb4b07f47897
	out := make([]Marker, 0, len(attempts))
	for _, a := range attempts {
		kind, ok := markerKind(a)
		if !ok || a.StartedAt.Before(from) || a.StartedAt.After(to) {
			continue
		}
		commit := a.CommitSHA
		if len(commit) > 7 {
			commit = commit[:7]
		}
		out = append(out, Marker{At: a.StartedAt.UTC(), Kind: kind, DeployID: a.ID, Commit: commit, Actor: a.Author})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

// markerKind skips attempts that never reached the app (queued, held,
// refused, canceled) and treats a same-image restart as a config change.
func markerKind(a store.DeployAttempt) (string, bool) {
	switch a.Status {
	case store.DeployAttemptStatusRunning, store.DeployAttemptStatusSucceeded, store.DeployAttemptStatusFailed:
	default:
		return "", false
	}
	switch a.Source {
	case store.DeployAttemptSourceAutoRollback:
		return MarkerRollback, true
	case store.DeployAttemptSourceRestart:
		return MarkerConfig, true
	case store.DeployAttemptSourceStart, store.DeployAttemptSourceStop:
		return "", false
	}
	return MarkerDeploy, true
}
