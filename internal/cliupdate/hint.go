package cliupdate

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	stateFile = "update-check.json"
	day       = 24 * time.Hour
	// retryAfter spaces attempts so an offline or slow network costs one try an hour, not one per command.
	retryAfter = time.Hour
)

type hintState struct {
	CheckedAt   time.Time `json:"checked_at"`
	AttemptedAt time.Time `json:"attempted_at"`
	Latest      string    `json:"latest"`
	NoticedAt   time.Time `json:"noticed_at"`
	// ServerVersions and SkewShown share this file so the skew warning adds no second cache.
	ServerVersions map[string]string    `json:"server_versions,omitempty"`
	SkewShown      map[string]time.Time `json:"skew_shown,omitempty"`
}

// Hinter prints a one-line notice at most once per Interval days.
type Hinter struct {
	Source  Source
	Current string
	// Dir is the CLI's config directory, where the check result is cached.
	Dir string
	// IntervalDays of 0 or less disables the hint.
	IntervalDays int
	// Method is the install method; empty means a plain binary.
	Method string
	Now    func() time.Time
}

// Check returns the line to print, or "" when there is nothing to say. It
// never returns an error: every failure just means no hint this time.
func (h Hinter) Check(ctx context.Context) string {
	if h.IntervalDays <= 0 || h.Current == "dev" || h.Dir == "" {
		return ""
	}
	now := time.Now
	if h.Now != nil {
		now = h.Now
	}
	path := filepath.Join(h.Dir, stateFile)
	st := readState(path)
	t := now()
	if !st.CheckedAt.IsZero() && t.Sub(st.CheckedAt) < time.Duration(h.IntervalDays)*day {
		return ""
	}
	if !st.AttemptedAt.IsZero() && t.Sub(st.AttemptedAt) < retryAfter {
		return ""
	}
	// Recorded before the fetch so a command that exits first still counts as an attempt.
	mergeState(path, func(s *hintState) { s.AttemptedAt = t })
	latest, err := h.Source.Latest(ctx)
	if err != nil || latest == "" {
		return ""
	}
	mergeState(path, func(s *hintState) { s.CheckedAt, s.Latest = t, latest })
	if !Newer(h.Current, latest) {
		return ""
	}
	return fmt.Sprintf("A newer release is available: %s (you have %s).", latest, h.Current)
}

func readState(path string) hintState {
	var st hintState
	data, err := os.ReadFile(path) //nolint:gosec // path is under the CLI's own config directory
	if err != nil {
		return st
	}
	if json.Unmarshal(data, &st) != nil {
		return hintState{}
	}
	return st
}

// mergeState re-reads the file and changes only the fields fn owns, so a slow update check
// never writes back a stale copy that drops server versions recorded meanwhile.
func mergeState(path string, fn func(*hintState)) {
	st := readState(path)
	fn(&st)
	writeState(path, st)
}

func writeState(path string, st hintState) {
	data, err := json.Marshal(st)
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	// A fresh temp name per write, so a planted file or link at a fixed path is never followed.
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return
	}
	tmp := f.Name()
	if _, werr := f.Write(data); werr != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return
	}
	if f.Close() != nil || os.Rename(tmp, path) != nil {
		_ = os.Remove(tmp)
	}
}

// Notice reads only the cached check result, never the network, and returns
// the hint line when a newer release is known and none was shown within every.
func (h Hinter) Notice(every time.Duration) string {
	if h.Current == "dev" || h.Dir == "" || every <= 0 {
		return ""
	}
	now := time.Now
	if h.Now != nil {
		now = h.Now
	}
	path := filepath.Join(h.Dir, stateFile)
	st := readState(path)
	t := now()
	if st.Latest == "" || !Newer(h.Current, st.Latest) {
		return ""
	}
	if !st.NoticedAt.IsZero() && t.Sub(st.NoticedAt) < every {
		return ""
	}
	mergeState(path, func(s *hintState) { s.NoticedAt = t })
	return fmt.Sprintf("A newer release is available: %s (you have %s).", st.Latest, h.Current)
}

// Cached returns the last stored check result without touching the network;
// ok is false when no check has succeeded yet.
func (h Hinter) Cached() (latest string, checkedAt time.Time, ok bool) {
	if h.Dir == "" {
		return "", time.Time{}, false
	}
	st := readState(filepath.Join(h.Dir, stateFile))
	if st.Latest == "" || st.CheckedAt.IsZero() {
		return "", time.Time{}, false
	}
	return st.Latest, st.CheckedAt, true
}
