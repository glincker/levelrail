package queueview

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
)

// RefPrefix starts the string an autoscale policy or alert rule names a queue with.
const RefPrefix = "queue:"

const defaultPrefix = "bull"

// ErrNoQueue means the database holds no queue of that name and prefix.
var ErrNoQueue = errors.New("queueview: no such queue")

// Ref names one queue of one database.
type Ref struct {
	Database string
	Prefix   string
	Queue    string
}

// ParseRef reads "queue:<database>/<queue>" or "queue:<database>/<prefix>:<queue>".
func ParseRef(s string) (Ref, bool) {
	// ref: 3d54588611e8
	rest, ok := strings.CutPrefix(s, RefPrefix)
	if !ok {
		return Ref{}, false
	}
	database, queue, ok := strings.Cut(rest, "/")
	if !ok {
		return Ref{}, false
	}
	ref := Ref{Database: database, Prefix: defaultPrefix, Queue: queue}
	// Queue names cannot hold a colon, prefixes can.
	if i := strings.LastIndex(queue, ":"); i >= 0 {
		ref.Prefix, ref.Queue = queue[:i], queue[i+1:]
	}
	if ref.Database == "" || ref.Prefix == "" || ref.Queue == "" {
		return Ref{}, false
	}
	return ref, true
}

// Depth counts one known queue without scanning for others. Workers and Status stay unset.
func Depth(ctx context.Context, src Source, prefix, name string, now time.Time) (Queue, error) {
	found, err := confirm(ctx, src, []queueKey{{prefix: prefix, name: name}})
	if err != nil {
		return Queue{}, err
	}
	if len(found) == 0 {
		return Queue{}, ErrNoQueue
	}
	rows, err := count(ctx, src, found, now)
	if err != nil {
		return Queue{}, err
	}
	return rows[0], nil
}

// FailedSince counts the jobs that failed at or after since, looking at the newest limit
// failures only, so a result equal to limit means "at least limit".
func FailedSince(ctx context.Context, src Source, prefix, name string, since time.Time, limit int) (int64, error) {
	q := queueKey{prefix: prefix, name: name}
	found, err := confirm(ctx, src, []queueKey{q})
	if err != nil {
		return 0, err
	}
	if len(found) == 0 {
		return 0, ErrNoQueue
	}
	// Replies are id and score pairs, newest first; the score is the finish time.
	lines, err := src.Replies(ctx, [][]string{{"ZREVRANGE", q.key("failed"), "0", strconv.Itoa(limit - 1), "WITHSCORES"}})
	if err != nil {
		return 0, err
	}
	if len(lines)%2 != 0 {
		return 0, errors.New("queueview: unreadable failed set")
	}
	var n int64
	for i := 1; i < len(lines); i += 2 {
		ms, err := strconv.ParseFloat(strings.TrimSpace(lines[i]), 64)
		if err != nil {
			return 0, errors.New("queueview: unreadable failed set")
		}
		if int64(ms) >= since.UnixMilli() {
			n++
		}
	}
	return n, nil
}
