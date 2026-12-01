package network

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

const queryLogFileMode = 0o600

type queryLogSnapshot struct {
	Records []QueryRecord   `json:"records"`
	Apps    []savedCounters `json:"apps"`
}

type savedCounters struct {
	AppDNSCounters
	LastSeen time.Time `json:"last_seen"`
}

// SaveFile writes the records newer than now-retention and the counters to
// path, so an egress dry run can span a restart. A zero retention writes nothing.
func (l *QueryLog) SaveFile(path string, retention time.Duration, now time.Time) error {
	if l == nil || retention <= 0 {
		return nil
	}
	l.mu.Lock()
	snap := queryLogSnapshot{}
	for _, r := range l.ordered() {
		if now.Sub(r.Time) <= retention {
			snap.Records = append(snap.Records, r)
		}
	}
	for _, c := range l.counters {
		if seen := l.seen[c.App]; now.Sub(seen) <= retention {
			snap.Apps = append(snap.Apps, savedCounters{AppDNSCounters: *c, LastSeen: seen})
		}
	}
	l.mu.Unlock()
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	if err := os.WriteFile(tmp, data, queryLogFileMode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// LoadFile restores a saved snapshot, dropping records older than the
// retention. A missing file is not an error.
func (l *QueryLog) LoadFile(path string, retention time.Duration, now time.Time) error {
	if l == nil || retention <= 0 {
		return nil
	}
	data, err := os.ReadFile(path) //nolint:gosec // path is the control plane's own data file
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var snap queryLogSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, r := range snap.Records {
		if now.Sub(r.Time) <= retention {
			l.push(r)
		}
	}
	for i := range snap.Apps {
		if now.Sub(snap.Apps[i].LastSeen) > retention {
			continue
		}
		c := snap.Apps[i].AppDNSCounters
		l.counters[c.App] = &c
		l.seen[c.App] = snap.Apps[i].LastSeen
	}
	return nil
}
