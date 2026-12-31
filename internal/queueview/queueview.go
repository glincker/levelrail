// Package queueview reads job queues out of a Redis compatible server without writing to it.
// It understands the BullMQ key layout. Job data, return values, options and stack traces are never read.
package queueview

import (
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Source runs read commands. Replies returns one line per single value reply, arrays flattened.
type Source interface {
	Replies(ctx context.Context, commands [][]string) ([]string, error)
	// ClientList returns CLIENT LIST lines; complete is false when the list was cut off.
	ClientList(ctx context.Context) (lines []string, complete bool, err error)
}

// Codes for the one thing most worth saying about a queue. Empty means nothing is wrong.
const (
	StatusPaused        = "paused"
	StatusNoWorker      = "no_worker"
	StatusNotProcessing = "not_processing"
	StatusHasFailures   = "has_failures"
)

// Queue is one queue. A nil number is unknown, which is never the same as zero.
type Queue struct {
	Name                 string `json:"name"`
	Prefix               string `json:"prefix"`
	Waiting              *int64 `json:"waiting"`
	Active               *int64 `json:"active"`
	Delayed              *int64 `json:"delayed"`
	Failed               *int64 `json:"failed"`
	WaitingChildren      *int64 `json:"waiting_children"`
	KeptCompleted        *int64 `json:"kept_completed"`
	Paused               *bool  `json:"paused"`
	OldestWaitingSeconds *int64 `json:"oldest_waiting_seconds"`
	Workers              *int64 `json:"workers"`
	Status               string `json:"status,omitempty"`
}

// Options bound one read.
type Options struct {
	Cursor    string
	ScanCount int
	ScanSteps int
	Budget    time.Duration
	MaxQueues int
	// StalledAfter is how old the oldest waiting job must be before idleness is reported.
	StalledAfter time.Duration
	Now          func() time.Time
}

// Reading is the queues found. NextCursor is set when the scan was cut off and can be resumed.
type Reading struct {
	Queues     []Queue
	Partial    bool
	NextCursor string
}

type queueKey struct{ prefix, name string }

func (k queueKey) key(suffix string) string { return k.prefix + ":" + k.name + ":" + suffix }

// Read finds the queues and counts their jobs.
func Read(ctx context.Context, src Source, o Options) (Reading, error) {
	// ref: 09af0b3ace6d
	found, next, err := scan(ctx, src, o)
	if err != nil {
		return Reading{}, err
	}
	out := Reading{Queues: []Queue{}, NextCursor: next, Partial: next != ""}
	if len(found) > o.MaxQueues {
		found, out.Partial = found[:o.MaxQueues], true
	}
	found, err = confirm(ctx, src, found)
	if err != nil || len(found) == 0 {
		return out, err
	}
	if out.Queues, err = count(ctx, src, found, o.Now()); err != nil {
		return Reading{}, err
	}
	workers(ctx, src, out.Queues)
	for i := range out.Queues {
		out.Queues[i].Status = status(out.Queues[i], o.StalledAfter)
	}
	return out, nil
}

func scan(ctx context.Context, src Source, o Options) ([]queueKey, string, error) {
	cursor := o.Cursor
	if _, err := strconv.ParseUint(cursor, 10, 64); err != nil {
		cursor = "0"
	}
	deadline := o.Now().Add(o.Budget)
	seen := map[queueKey]bool{}
	var found []queueKey
	for step := 0; ; step++ {
		lines, err := src.Replies(ctx, [][]string{{"SCAN", cursor, "MATCH", "*:meta", "COUNT", strconv.Itoa(o.ScanCount), "TYPE", "hash"}})
		if err != nil {
			return nil, "", err
		}
		if len(lines) == 0 {
			return nil, "", fmt.Errorf("queueview: empty scan reply")
		}
		cursor = strings.TrimSpace(lines[0])
		if _, err := strconv.ParseUint(cursor, 10, 64); err != nil {
			return nil, "", fmt.Errorf("queueview: scan refused by the server")
		}
		for _, k := range lines[1:] {
			base, ok := strings.CutSuffix(k, ":meta")
			// Queue names cannot hold a colon, prefixes can.
			i := strings.LastIndex(base, ":")
			if !ok || i <= 0 || i == len(base)-1 || !utf8.ValidString(base) {
				continue
			}
			if q := (queueKey{prefix: base[:i], name: base[i+1:]}); !seen[q] {
				seen[q] = true
				found = append(found, q)
			}
		}
		if cursor == "0" {
			cursor = ""
			break
		}
		if step+1 >= o.ScanSteps || !o.Now().Before(deadline) || len(found) >= o.MaxQueues {
			break
		}
	}
	slices.SortFunc(found, func(a, b queueKey) int {
		return strings.Compare(a.name+"\x00"+a.prefix, b.name+"\x00"+b.prefix)
	})
	return found, cursor, nil
}

// replies runs commands that each answer with exactly width lines.
func replies(ctx context.Context, src Source, commands [][]string, width int) ([]string, error) {
	lines, err := src.Replies(ctx, commands)
	if err != nil {
		return nil, err
	}
	if len(lines) != len(commands)*width {
		return nil, fmt.Errorf("queueview: got %d replies, want %d", len(lines), len(commands)*width)
	}
	return lines, nil
}

// confirm drops meta hashes that are not a queue: a queue also has its option field or a sibling key.
func confirm(ctx context.Context, src Source, found []queueKey) ([]queueKey, error) {
	if len(found) == 0 {
		return found, nil
	}
	commands := make([][]string, 0, 2*len(found))
	for _, q := range found {
		commands = append(commands,
			[]string{"HEXISTS", q.key("meta"), "opts.maxLenEvents"},
			[]string{"EXISTS", q.key("id"), q.key("events"), q.key("stalled-check")})
	}
	lines, err := replies(ctx, src, commands, 1)
	if err != nil {
		return nil, err
	}
	out := found[:0]
	for i, q := range found {
		if number(lines[2*i]) != nil && *number(lines[2*i]) > 0 || number(lines[2*i+1]) != nil && *number(lines[2*i+1]) > 0 {
			out = append(out, q)
		}
	}
	return out, nil
}

func number(s string) *int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || n < 0 {
		return nil
	}
	return &n
}

// isMarker is the entry workers block on; it is not a job.
func isMarker(id string) bool { return strings.HasPrefix(id, "0:") }

const countWidth = 13

func count(ctx context.Context, src Source, found []queueKey, now time.Time) ([]Queue, error) {
	commands := make([][]string, 0, countWidth*len(found))
	for _, q := range found {
		commands = append(commands,
			[]string{"LLEN", q.key("wait")}, []string{"LLEN", q.key("paused")}, []string{"LLEN", q.key("active")},
			[]string{"ZCARD", q.key("prioritized")}, []string{"ZCARD", q.key("delayed")}, []string{"ZCARD", q.key("failed")},
			[]string{"ZCARD", q.key("waiting-children")}, []string{"ZCARD", q.key("completed")},
			[]string{"HEXISTS", q.key("meta"), "paused"},
			[]string{"LINDEX", q.key("wait"), "-1"}, []string{"LINDEX", q.key("wait"), "-2"},
			[]string{"LINDEX", q.key("paused"), "-1"}, []string{"LINDEX", q.key("paused"), "-2"})
	}
	lines, err := replies(ctx, src, commands, 1)
	if err != nil {
		return nil, err
	}
	out := make([]Queue, len(found))
	oldest := make([]string, len(found))
	for i, q := range found {
		l := lines[i*countWidth : (i+1)*countWidth]
		wait, held, prioritized := number(l[0]), number(l[1]), number(l[3])
		// A marker sits at the tail: it is not a job, and the job before it is the oldest.
		tail := func(n *int64, last, before string) string {
			if !isMarker(last) {
				return last
			}
			if n != nil && *n > 0 {
				*n--
			}
			return before
		}
		oldestWait := tail(wait, l[9], l[10])
		oldestHeld := tail(held, l[11], l[12])
		row := Queue{
			Name: q.name, Prefix: q.prefix, Active: number(l[2]), Delayed: number(l[4]), Failed: number(l[5]),
			WaitingChildren: number(l[6]), KeptCompleted: number(l[7]),
		}
		flag := number(l[8])
		if flag != nil && held != nil {
			paused := *flag > 0 || *held > 0
			row.Paused = &paused
		}
		if wait != nil && held != nil && prioritized != nil {
			total := *wait + *held + *prioritized
			row.Waiting = &total
			// Prioritized jobs are not in arrival order, so with any of them the oldest is unknown.
			if *prioritized == 0 {
				oldest[i] = oldestHeld
				if oldest[i] == "" {
					oldest[i] = oldestWait
				}
			}
		}
		out[i] = row
	}
	return out, ages(ctx, src, found, oldest, out, now)
}

func ages(ctx context.Context, src Source, found []queueKey, ids []string, out []Queue, now time.Time) error {
	var commands [][]string
	var rows []int
	for i, id := range ids {
		if id != "" {
			commands = append(commands, []string{"HGET", found[i].key(id), "timestamp"})
			rows = append(rows, i)
		}
	}
	if len(commands) == 0 {
		return nil
	}
	lines, err := replies(ctx, src, commands, 1)
	if err != nil {
		return err
	}
	for n, i := range rows {
		if ms := number(lines[n]); ms != nil && *ms > 0 {
			if age := int64(now.Sub(time.UnixMilli(*ms)) / time.Second); age >= 0 {
				out[i].OldestWaitingSeconds = &age
			}
		}
	}
	return nil
}

// workers counts the named worker connections of each queue. A list that cannot be read or
// that shows no sign of names leaves the count unknown.
func workers(ctx context.Context, src Source, queues []Queue) {
	lines, complete, err := src.ClientList(ctx)
	if err != nil || !complete {
		return
	}
	var names []string
	seen, others := 0, 0
	for _, l := range lines {
		fields := map[string]string{}
		for _, f := range strings.Fields(l) {
			if k, v, ok := strings.Cut(f, "="); ok {
				fields[k] = v
			}
		}
		if fields["id"] == "" {
			continue
		}
		seen++
		// Our own connection is the one asking for the list.
		if !strings.HasPrefix(fields["cmd"], "client") {
			others++
		}
		if fields["name"] != "" {
			names = append(names, fields["name"])
		}
	}
	// Not even our own connection listed: the command was refused, which proves nothing.
	if seen == 0 {
		return
	}
	for i := range queues {
		worker := queues[i].Prefix + ":" + base64.StdEncoding.EncodeToString([]byte(queues[i].Name))
		var n int64
		named := false
		for _, name := range names {
			if name == worker || strings.HasPrefix(name, worker+":w:") {
				n++
			}
			named = named || strings.HasPrefix(name, queues[i].Prefix+":")
		}
		if n > 0 || named || others == 0 {
			queues[i].Workers = &n
		}
	}
}

func status(q Queue, stalledAfter time.Duration) string {
	idle := q.Waiting != nil && *q.Waiting > 0 && q.Active != nil && *q.Active == 0
	switch {
	case q.Paused != nil && *q.Paused:
		return StatusPaused
	case idle && q.Workers != nil && *q.Workers == 0:
		return StatusNoWorker
	case idle && q.OldestWaitingSeconds != nil && time.Duration(*q.OldestWaitingSeconds)*time.Second > stalledAfter:
		return StatusNotProcessing
	case q.Failed != nil && *q.Failed > 0:
		return StatusHasFailures
	}
	return ""
}

// Failure is one failed job. It never carries the job's data.
type Failure struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Attempts *int64 `json:"attempts"`
	FailedAt string `json:"failed_at,omitempty"`
}

var failureFields = []string{"name", "failedReason", "attemptsMade", "atm", "finishedOn"}

// Failures reads the newest limit failed jobs of a queue, reasons cut to reasonBytes.
func Failures(ctx context.Context, src Source, prefix, name string, limit, reasonBytes int) ([]Failure, error) {
	q := queueKey{prefix: prefix, name: name}
	ids, err := src.Replies(ctx, [][]string{{"ZREVRANGE", q.key("failed"), "0", strconv.Itoa(limit - 1)}})
	if err != nil {
		return nil, err
	}
	out := []Failure{}
	if len(ids) == 0 {
		return out, nil
	}
	commands := make([][]string, 0, len(ids))
	for _, id := range ids {
		commands = append(commands, append([]string{"HMGET", q.key(id)}, failureFields...))
	}
	lines, err := replies(ctx, src, commands, len(failureFields))
	if err != nil {
		return nil, err
	}
	for i, id := range ids {
		v := lines[i*len(failureFields) : (i+1)*len(failureFields)]
		f := Failure{ID: id, Name: cut(v[0], reasonBytes), Reason: cut(v[1], reasonBytes), Attempts: number(v[2])}
		if f.Attempts == nil {
			f.Attempts = number(v[3])
		}
		if ms := number(v[4]); ms != nil && *ms > 0 {
			f.FailedAt = time.UnixMilli(*ms).UTC().Format(time.RFC3339)
		}
		out = append(out, f)
	}
	return out, nil
}

func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "..."
}
