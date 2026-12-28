// Package hostkernel finds host kernel faults (OOM kills, disk errors,
// read-only remounts) in the kernel log, so an app failure can be explained.
package hostkernel

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Event kinds.
const (
	KindOOMKill         = "oom_kill"
	KindDiskError       = "disk_error"
	KindReadOnlyRemount = "read_only_remount"
)

// MaxEvents bounds the answer, newest kept.
const MaxEvents = 100

// maxMessageLen bounds one stored kernel line.
const maxMessageLen = 300

// Record is one kernel log line.
type Record struct {
	At      time.Time
	Message string
}

// Event is one fault. Repeats of the same kind and subject are folded into Count.
type Event struct {
	Kind        string    `json:"kind"`
	At          time.Time `json:"at"`
	Count       int       `json:"count"`
	Process     string    `json:"process,omitempty"`
	ContainerID string    `json:"container_id,omitempty"`
	Device      string    `json:"device,omitempty"`
	Message     string    `json:"message"`
}

// Report is the kernel faults seen since Since.
type Report struct {
	Available bool      `json:"available"`
	Reason    string    `json:"reason,omitempty"`
	Since     time.Time `json:"since"`
	Events    []Event   `json:"events"`
}

var (
	oomScopeRe = regexp.MustCompile(`^oom-kill:.*task_memcg=[^,]*?(?:docker[-/]|libpod-)([0-9a-f]{12,64})[^,]*,.*pid=(\d+)`)
	oomKillRe  = regexp.MustCompile(`(?:[Oo]ut of memory:|oom_reaper:)? ?Killed process (\d+) \(([^)]*)\)`)
	readOnlyRe = regexp.MustCompile(`(?:\(device ([\w.-]+)\)|\(([\w.-]+)\)):.*(?:Remounting filesystem read-only|forced readonly)|Remounting filesystem read-only|forced readonly`)
	diskRes    = []*regexp.Regexp{
		regexp.MustCompile(`I/O error, dev ([\w.-]+)`),
		regexp.MustCompile(`Buffer I/O error on dev(?:ice)? ([\w.-]+)`),
		regexp.MustCompile(`(?:EXT4-fs|BTRFS|EXT4-fs warning) (?:error|critical) \(device ([\w.-]+)`),
		regexp.MustCompile(`XFS \(([\w.-]+)\): .*(?:I/O error|[Cc]orruption)`),
	}
)

// Parse turns kernel lines, oldest first, into events newest first, keeping
// those at or after since.
func Parse(records []Record, since time.Time) []Event {
	// ref: 3091e777c746
	scopes := map[string]string{} // pid -> container id from the oom-kill summary line
	folded := map[string]int{}
	out := []Event{}
	for _, r := range records {
		if m := oomScopeRe.FindStringSubmatch(r.Message); m != nil {
			scopes[m[2]] = m[1]
			continue
		}
		if r.At.Before(since) {
			continue
		}
		ev, ok := classify(r.Message, scopes)
		if !ok {
			continue
		}
		ev.At, ev.Count, ev.Message = r.At, 1, truncate(r.Message)
		key := strings.Join([]string{ev.Kind, ev.ContainerID, ev.Process, ev.Device}, "|")
		if i, seen := folded[key]; seen {
			ev.Count = out[i].Count + 1
			out[i] = ev
			continue
		}
		folded[key] = len(out)
		out = append(out, ev)
	}
	slices.SortStableFunc(out, func(a, b Event) int { return b.At.Compare(a.At) })
	if len(out) > MaxEvents {
		out = out[:MaxEvents]
	}
	return out
}

func classify(msg string, scopes map[string]string) (Event, bool) {
	if strings.Contains(msg, "Killed process") {
		if m := oomKillRe.FindStringSubmatch(msg); m != nil && !strings.HasPrefix(msg, "oom_reaper") {
			return Event{Kind: KindOOMKill, Process: m[2], ContainerID: scopes[m[1]]}, true
		}
	}
	if m := readOnlyRe.FindStringSubmatch(msg); m != nil {
		dev := m[1]
		if dev == "" {
			dev = m[2]
		}
		return Event{Kind: KindReadOnlyRemount, Device: dev}, true
	}
	for _, re := range diskRes {
		if m := re.FindStringSubmatch(msg); m != nil {
			return Event{Kind: KindDiskError, Device: m[1]}, true
		}
	}
	return Event{}, false
}

func truncate(s string) string {
	if len(s) <= maxMessageLen {
		return s
	}
	return strings.ToValidUTF8(s[:maxMessageLen], "")
}

// parseKmsg reads one /dev/kmsg record: "prio,seq,usec,flags;message".
func parseKmsg(raw string, boot time.Time) (Record, bool) {
	head, msg, ok := strings.Cut(raw, ";")
	if !ok {
		return Record{}, false
	}
	fields := strings.Split(head, ",")
	if len(fields) < 3 {
		return Record{}, false
	}
	usec, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil {
		return Record{}, false
	}
	msg, _, _ = strings.Cut(msg, "\n") // continuation lines carry device metadata
	return Record{At: boot.Add(time.Duration(usec) * time.Microsecond), Message: msg}, true
}
