package cleanstop

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type memEvents struct{ got []store.AppEvent }

func (m *memEvents) AddAppEvent(_ context.Context, e store.AppEvent) error {
	m.got = append(m.got, e)
	return nil
}

func TestRecorderEventOrder(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ev := func(a docker.EventAction, sec int) docker.Event {
		return docker.Event{Action: a, ContainerName: "web-1", Time: base.Add(time.Duration(sec) * time.Second)}
	}
	die := func(sec, code int, has bool) docker.Event {
		e := ev(docker.EventDie, sec)
		e.ExitCode, e.HasExitCode = code, has
		return e
	}
	kill, stop := docker.EventKill, docker.EventStop
	for _, tc := range []struct {
		name      string
		unhealthy bool
		events    []docker.Event
		want      string // "", "forced" or "clean"
	}{
		{"137 then stop", false, []docker.Event{ev(kill, 0), ev(kill, 10), die(10, 137, true), ev(stop, 10)}, "forced"},
		{"killed long before the wait", false, []docker.Event{ev(kill, 0), die(1, 137, true), ev(stop, 1)}, ""},
		{"exit on the signal", false, []docker.Event{ev(kill, 0), die(1, 0, true), ev(stop, 1)}, "clean"},
		{"out of memory", false, []docker.Event{ev(docker.EventOOM, 1), die(1, 137, true), ev(stop, 1)}, ""},
		{"kill by a user has no stop", false, []docker.Event{ev(kill, 0), die(0, 137, true)}, ""},
		{"restart after a failed health check", true, []docker.Event{ev(kill, 0), die(10, 137, true), ev(stop, 10)}, ""},
		{"agent server without a code", false, []docker.Event{ev(kill, 0), die(10, 0, false), ev(stop, 10)}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &memEvents{}
			r := NewRecorder(m, Policy{
				Wait:            func(context.Context, string) int { return 10 },
				UnhealthyWindow: func(context.Context) time.Duration { return time.Minute },
			}, nil)
			if tc.unhealthy {
				r.NoteHealth("web-1", true, base)
			}
			for _, e := range tc.events {
				r.ObserveStop(context.Background(), "web", e)
			}
			got := ""
			if len(m.got) == 1 {
				s, ok := FromEvent(m.got[0])
				if !ok {
					t.Fatalf("unreadable detail %q", m.got[0].Detail)
				}
				got = map[bool]string{true: "forced", false: "clean"}[s.Forced]
			}
			if got != tc.want {
				t.Errorf("recorded %q, want %q (%+v)", got, tc.want, m.got)
			}
		})
	}
}

// The order Docker 28 sends, stop before die, and what can go wrong around it.
func TestRecorderRealEventOrder(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ev := func(name string, a docker.EventAction, sec int) docker.Event {
		e := docker.Event{Action: a, ContainerName: name, Time: base.Add(time.Duration(sec) * time.Second)}
		if a == docker.EventDie {
			e.ExitCode, e.HasExitCode = 137, true
		}
		return e
	}
	kill, stop, die, destroy := docker.EventKill, docker.EventStop, docker.EventDie, docker.EventAction("destroy")
	exited := func(context.Context, string) (*docker.ExitState, error) {
		return &docker.ExitState{ExitCode: 137, FinishedAt: base.Add(10 * time.Second)}, nil
	}
	gone := func(context.Context, string) (*docker.ExitState, error) { return nil, nil }
	full := []docker.Event{ev("a", kill, 0), ev("a", kill, 10), ev("a", stop, 10), ev("a", die, 10), ev("a", destroy, 11)}
	for _, tc := range []struct {
		name    string
		inspect func(context.Context, string) (*docker.ExitState, error)
		// restarted gets its events from a new recorder, as after a control plane restart.
		events, restarted []docker.Event
		want              []string
	}{
		{"kill stop die destroy", exited, full, nil, []string{"a"}},
		{"every event twice", exited, append(append([]docker.Event{}, full...), ev("a", stop, 12), ev("a", die, 12)), nil, []string{"a"}},
		{"die missing, container still there", exited, full[:3], nil, []string{"a"}},
		{"die missing, container removed", gone, full[:3], nil, nil},
		{"crash then stop of the restarting container", exited, []docker.Event{ev("a", die, 0), ev("a", stop, 2)}, nil, nil},
		{"two containers mixed", exited, []docker.Event{ev("a", kill, 0), ev("b", kill, 1), ev("a", stop, 10), ev("b", stop, 11), ev("b", die, 11), ev("a", die, 10)}, nil, []string{"b", "a"}},
		// The new recorder never saw the stop, so it says nothing rather than guess.
		{"restart between stop and die", exited, full[:3], full[3:], nil},
		{"restart between kill and stop", exited, full[:2], full[2:], []string{"a"}},
		{"restart after the record", exited, full[:4], full[4:], []string{"a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &memEvents{}
			var later []func()
			run := func(events []docker.Event) {
				r := NewRecorder(m, Policy{
					Wait:            func(context.Context, string) int { return 10 },
					UnhealthyWindow: func(context.Context) time.Duration { return time.Minute },
					Inspect:         tc.inspect,
				}, nil)
				r.after = func(_ time.Duration, f func()) { later = append(later, f) }
				for _, e := range events {
					r.ObserveStop(context.Background(), "web", e)
				}
				for _, f := range later {
					f()
				}
				later = nil
			}
			// The old recorder dies with its timers when the control plane restarts.
			if tc.restarted != nil {
				inspect := tc.inspect
				tc.inspect = gone
				run(tc.events)
				tc.inspect = inspect
				run(tc.restarted)
			} else {
				run(tc.events)
			}
			var got []string
			for _, e := range m.got {
				s, ok := FromEvent(e)
				if !ok || !s.Forced {
					t.Fatalf("recorded %q", e.Detail)
				}
				got = append(got, s.Container)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("recorded %v, want %v", got, tc.want)
			}
		})
	}
}

func TestExplain(t *testing.T) {
	for _, tc := range []struct {
		name  string
		facts Facts
		want  string
		field string
		line  string
	}{
		{"node re-raises, init first", Facts{Process: ParseProcess("node\x00server.js\x00", "SigCgt:\t0000000000004002\n"), Wait: 10, MaxWait: 600, WaitFactor: 3}, ReasonInitFirst, FieldInit, ""},
		{"python catches INT only", Facts{Process: ParseProcess("python\x00app.py\x00", "SigCgt:\t0000000000000002\n"), Wait: 10, MaxWait: 600, WaitFactor: 3}, ReasonNoHandler, FieldInit, ""},
		{"raise not measured yet", Facts{Process: ParseProcess("/app\x00", "SigCgt:\t0000000000004000\n"), InitTried: true, Wait: 30, LastWait: 10, MaxWait: 600, WaitFactor: 3}, ReasonUnmeasured, "", ""},
		{"no handler", Facts{Process: ParseProcess("/app\x00", "SigCgt:\t0000000000000000\n"), Wait: 10, MaxWait: 600, WaitFactor: 3}, ReasonNoHandler, FieldInit, ""},
		{"slow handler", Facts{Process: ParseProcess("/app\x00", "SigCgt:\t0000000000004000\n"), InitTried: true, Wait: 10, MaxWait: 20, WaitFactor: 3}, ReasonSlowHandler, FieldStopTimeout, ""},
		{"shell wrapper", Facts{Command: []string{"sh", "-c", "migrate && server -p 80"}}, ReasonShellWrapper, "", "migrate && exec server -p 80"},
		{"unreadable", Facts{Command: []string{"/app"}}, ReasonUnknown, "", ""},
	} {
		got := Explain(tc.facts)
		field := ""
		if got.Fix != nil {
			field = got.Fix.Field
		}
		if got.Reason != tc.want || field != tc.field || got.ExecLine != tc.line {
			t.Errorf("%s: got %q %q %q", tc.name, got.Reason, field, got.ExecLine)
		}
	}
}
