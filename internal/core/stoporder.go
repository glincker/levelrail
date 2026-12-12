package core

import (
	"slices"
	"sync/atomic"

	"github.com/glincker/levelrail/internal/startorder"
)

// StopPlanner groups resources into stages to stop, first stage first.
// Starting again runs the stages in reverse.
type StopPlanner interface {
	StopStages(nodes []startorder.Ref, graph startorder.Graph) [][]startorder.Ref
}

var stopPlanner atomic.Pointer[StopPlanner]

// Stops returns the active stop planner.
func Stops() StopPlanner {
	// ref: 5e78f31afa36
	if p := stopPlanner.Load(); p != nil {
		return *p
	}
	return basicStopPlanner{}
}

// SetStopPlanner installs a planner; nil restores the built-in one.
func SetStopPlanner(p StopPlanner) {
	if p == nil {
		stopPlanner.Store(nil)
		return
	}
	stopPlanner.Store(&p)
}

type basicStopPlanner struct{}

// StopStages stops apps before what they depend on, and every database last.
func (basicStopPlanner) StopStages(nodes []startorder.Ref, graph startorder.Graph) [][]startorder.Ref {
	var apps, databases []startorder.Ref
	for _, n := range nodes {
		if n.Kind == startorder.KindDatabase {
			databases = append(databases, n)
		} else {
			apps = append(apps, n)
		}
	}
	stages := graph.StartLevels(apps)
	slices.Reverse(stages)
	if len(databases) > 0 {
		stages = append(stages, databases)
	}
	return stages
}
