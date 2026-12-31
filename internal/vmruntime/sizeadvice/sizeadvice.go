// Package sizeadvice suggests a VM memory size from a history of readings. It never changes it.
package sizeadvice

import (
	"fmt"
	"time"
)

// Reading is one sample of the guest.
type Reading struct {
	At       time.Time `json:"at"`
	UsedMiB  int       `json:"used_mib"`
	OOMKills int       `json:"oom_kills"` // counter since guest boot
	SizeMiB  int       `json:"size_mib,omitempty"`
}

// Limits come from env in the caller.
type Limits struct {
	Window      time.Duration
	MinReadings int
	LowPercent  int // peak use under this share of the size is "far less"
	StepMiB     int
	MinMiB      int
	MaxMiB      int
}

// Advise returns the suggested size and why, or ok false. One reading is never enough.
func Advise(history []Reading, sizeMiB int, l Limits, now time.Time) (suggest int, why string, ok bool) {
	// ref: a12d20b5707c
	var recent []Reading
	for _, r := range history {
		if now.Sub(r.At) <= l.Window {
			recent = append(recent, r)
		}
	}
	if len(recent) < 2 {
		return 0, "", false
	}
	peak := 0
	for i, r := range recent {
		peak = max(peak, r.UsedMiB)
		if i > 0 && r.OOMKills > recent[i-1].OOMKills {
			if up := min(sizeMiB+l.StepMiB, l.MaxMiB); up > sizeMiB {
				return up, "an app was stopped for lack of memory", true
			}
			return 0, "", false
		}
	}
	long := recent[len(recent)-1].At.Sub(recent[0].At) >= l.Window/2
	if len(recent) >= l.MinReadings && long && peak*100 < sizeMiB*l.LowPercent {
		if down := max(sizeMiB-l.StepMiB, l.MinMiB); down < sizeMiB && peak < down {
			return down, fmt.Sprintf("use peaked at %d MiB", peak), true
		}
	}
	return 0, "", false
}

// Append adds a reading and drops those older than the window.
func Append(history []Reading, r Reading, window time.Duration) []Reading {
	out := history[:0:0]
	for _, h := range history {
		if r.At.Sub(h.At) <= window {
			out = append(out, h)
		}
	}
	return append(out, r)
}

// Record keeps at most one reading per interval, holding the highest use seen in it, and at most
// keep readings. A changed VM size starts over. A new out of memory kill is always its own entry.
func Record(history []Reading, r Reading, window, interval time.Duration, keep int) []Reading {
	if n := len(history); n > 0 && history[n-1].SizeMiB != r.SizeMiB {
		history = nil
	}
	if n := len(history); n > 0 {
		if last := history[n-1]; r.At.Sub(last.At) < interval && r.OOMKills <= last.OOMKills {
			merged := append(history[:0:0], history...)
			merged[n-1].UsedMiB = max(last.UsedMiB, r.UsedMiB)
			return merged
		}
	}
	out := Append(history, r, window)
	if keep > 0 && len(out) > keep {
		out = out[len(out)-keep:]
	}
	return out
}
