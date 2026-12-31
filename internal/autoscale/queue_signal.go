package autoscale

import (
	"errors"
	"strings"
)

// RefPrefix starts the string an autoscale policy or alert rule names a queue with.
const RefPrefix = "queue:"

const defaultQueuePrefix = "bull"

// Ref names one queue of one database.
type Ref struct {
	Database string
	Prefix   string
	Queue    string
}

// ParseRef reads "queue:<database>/<queue>" or "queue:<database>/<prefix>:<queue>".
func ParseRef(s string) (Ref, bool) {
	rest, ok := strings.CutPrefix(s, RefPrefix)
	if !ok {
		return Ref{}, false
	}
	database, queue, ok := strings.Cut(rest, "/")
	if !ok {
		return Ref{}, false
	}
	ref := Ref{Database: database, Prefix: defaultQueuePrefix, Queue: queue}
	// Queue names cannot hold a colon, prefixes can.
	if i := strings.LastIndex(queue, ":"); i >= 0 {
		ref.Prefix, ref.Queue = queue[:i], queue[i+1:]
	}
	if ref.Database == "" || ref.Prefix == "" || ref.Queue == "" {
		return Ref{}, false
	}
	return ref, true
}

// IsQueueMetric reports whether the metric reads a job queue, as "queue:<database>/<queue>".
func IsQueueMetric(metric string) bool {
	// ref: 2700df40a8be
	return strings.HasPrefix(metric, RefPrefix)
}

func validQueueMetric(metric string) error {
	if _, ok := ParseRef(metric); !ok {
		return errors.New("a queue metric must look like queue:<database>/<queue>")
	}
	return nil
}
