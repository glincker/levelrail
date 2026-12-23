package synology

import (
	"slices"
	"strings"
)

// KeyUnreachable marks a NAS that could not be read at all.
const KeyUnreachable = "unreachable"

// AlertKeys names each active problem without its readings, so a drifting value is not a new state.
func AlertKeys(r Report, reachable bool) []string {
	// ref: 3cd86a99d39b
	if !reachable {
		return []string{KeyUnreachable}
	}
	keys := []string{}
	add := func(what, level string) {
		if level != LevelOK {
			keys = append(keys, what+":"+level)
		}
	}
	add("system", r.System.Status)
	for _, d := range r.Disks {
		add("disk "+d.Name, d.Level)
	}
	for _, v := range r.Volumes {
		add(v.Name, v.Level)
	}
	if len(r.Disks) == 0 {
		add("disk data", LevelUnknown)
	}
	if len(r.Volumes) == 0 {
		add("volume data", LevelUnknown)
	}
	if len(keys) == 0 {
		add("status", r.Status)
	}
	slices.Sort(keys)
	return keys
}

// AlertState is what was last announced for a host and the change waiting to be confirmed.
type AlertState struct {
	Alerted      string
	Pending      string
	PendingCount int
}

// Advance counts readings of a changed state; due is true once it held for confirm readings.
func (s AlertState) Advance(keys []string, confirm int) (next AlertState, due bool) {
	sig := strings.Join(keys, "\n")
	if sig == s.Alerted {
		return AlertState{Alerted: s.Alerted}, false
	}
	next = s
	if sig != s.Pending || s.PendingCount == 0 {
		next.Pending, next.PendingCount = sig, 0
	}
	next.PendingCount++
	return next, next.PendingCount >= confirm
}

// Announced is the state after the pending change was delivered.
func (s AlertState) Announced() AlertState { return AlertState{Alerted: s.Pending} }
