package hardening

import (
	"slices"
	"testing"
	"time"
)

func TestSuggest(t *testing.T) {
	old := 2 * time.Hour
	tests := []struct {
		name                    string
		in                      Input
		reason                  string
		tmpfs, volumes, blocked []string
	}{
		{name: "tmpfs", in: Input{Age: old, Paths: []string{"/tmp", "/tmp/a", "/var/run", "/var/run/app.pid", "/proc/1/x"}},
			tmpfs: []string{"/run", "/tmp"}},
		{name: "volume", in: Input{Age: old, Paths: []string{"/data", "/data/db", "/data/db/x", "/data/y"}},
			volumes: []string{"/data"}},
		{name: "already mounted", in: Input{Age: old, Mounts: []string{"/data", "/tmp"}, Paths: []string{"/data/y", "/tmp/a"}}},
		{name: "blocked", in: Input{Age: old, WorkingDirs: []string{"/app"}, Paths: []string{"/etc/app.conf", "/app/state", "/root.log"}},
			blocked: []string{"/", "/app", "/etc"}},
		{name: "too young", in: Input{Age: time.Minute, Paths: []string{"/tmp/a"}}, reason: ReasonTooYoung},
		{name: "age unknown", in: Input{Paths: []string{"/tmp/a"}}, reason: ReasonAgeUnknown},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.in.MinAge = time.Hour
			got := Suggest(tc.in)
			if got.Reason != tc.reason || got.Available != (tc.reason == "") {
				t.Fatalf("available=%v reason=%q, want reason %q", got.Available, got.Reason, tc.reason)
			}
			if !slices.Equal(got.Tmpfs, tc.tmpfs) || !slices.Equal(got.Volumes, tc.volumes) || !slices.Equal(got.Blocked, tc.blocked) {
				t.Errorf("got tmpfs=%v volumes=%v blocked=%v", got.Tmpfs, got.Volumes, got.Blocked)
			}
		})
	}
}
