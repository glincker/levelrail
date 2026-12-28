package fixit

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeClock struct {
	show, active string
	missing      bool
	writes       []string
}

func (f *fakeClock) exec(_ context.Context, argv ...string) ([]byte, error) {
	switch {
	case f.missing:
		return nil, errors.New("executable not found")
	case argv[0] == "systemctl":
		return []byte(f.active), errors.New("exit status 3")
	case argv[1] == "show":
		return []byte(f.show), nil
	}
	f.writes = append(f.writes, strings.Join(argv, " "))
	f.show = "CanNTP=yes\nNTP=yes\n"
	return nil, nil
}

func TestTimeSyncFix(t *testing.T) {
	t.Parallel()
	const off = "CanNTP=yes\nNTP=no\n"
	idle := strings.Repeat("inactive\n", len(timeDaemons))
	root := HostEnv{Mode: RunSystemd, Root: true}
	cases := []struct {
		name  string
		goos  string
		host  HostEnv
		clock fakeClock
		offer bool
		kind  Kind
	}{
		{"off", "linux", root, fakeClock{show: off, active: idle}, true, ""},
		{"not root", "linux", HostEnv{Mode: RunSystemd}, fakeClock{show: off, active: idle}, true, KindGuided},
		{"on", "linux", root, fakeClock{show: "CanNTP=yes\nNTP=yes\n", active: idle}, false, ""},
		{"no service", "linux", root, fakeClock{show: "CanNTP=no\nNTP=no\n", active: idle}, false, ""},
		{"container", "linux", HostEnv{Mode: RunDocker, Root: true}, fakeClock{show: off, active: idle}, false, ""},
		{"macos", "darwin", root, fakeClock{show: off, active: idle}, false, ""},
		{"no timedatectl", "linux", root, fakeClock{missing: true}, false, ""},
		{"chrony running", "linux", root, fakeClock{show: off, active: "active\n" + strings.Repeat("inactive\n", len(timeDaemons)-1)}, false, ""},
		{"ntpd running", "linux", root, fakeClock{show: off, active: strings.Repeat("inactive\n", 3) + "active\ninactive\ninactive\n"}, false, ""},
		{"states unreadable", "linux", root, fakeClock{show: off}, false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			clock := c.clock
			fix := TimeSyncFix(TimeSyncDeps{Host: func() HostEnv { return c.host }, GOOS: c.goos, Exec: clock.exec})
			a, err := fix.Detect(context.Background())
			if err != nil || a.Failing != c.offer || a.Kind != c.kind {
				t.Fatalf("detect = %+v, %v", a, err)
			}
			err = fix.Run(context.Background(), Input{Params: map[string]string{"x": "y"}})
			if c.offer && c.kind == "" {
				if err != nil || len(clock.writes) != 1 || clock.writes[0] != "timedatectl set-ntp true" {
					t.Fatalf("run = %v, writes %v", err, clock.writes)
				}
				return
			}
			if !errors.Is(err, ErrCannotFixHere) || len(clock.writes) != 0 {
				t.Fatalf("refused run = %v, writes %v", err, clock.writes)
			}
		})
	}
}
