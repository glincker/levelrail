package rolloutpolicy

import (
	"testing"
	"time"
)

func TestResolveWindows(t *testing.T) {
	env := func(m map[string]string) Env { return func(k string) string { return m[k] } }
	got := Resolve(Policy{}, env(map[string]string{EnvProgressDeadline: "10m", EnvMinReady: "20s"}), 2)
	if got.ProgressDeadline != 10*time.Minute || got.MinReady != 20*time.Second {
		t.Fatalf("env defaults = %+v", got)
	}
	got = Resolve(Policy{ProgressDeadline: "5m"}, env(map[string]string{EnvProgressDeadline: "10m", EnvMinReady: "bogus"}), 2)
	if got.ProgressDeadline != 5*time.Minute || got.MinReady != 0 {
		t.Fatalf("own value must win and a bad env value must be ignored: %+v", got)
	}
	if got := Resolve(Policy{}, env(nil), 2); got.ProgressDeadline != 0 || got.MinReady != 0 {
		t.Fatalf("unset must stay off: %+v", got)
	}
}

func TestDeadlineAndMinReady(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if DeadlineExceeded(start, start.Add(time.Hour), 0) {
		t.Fatal("a zero deadline never expires")
	}
	if DeadlineExceeded(start, start.Add(9*time.Minute), 10*time.Minute) {
		t.Fatal("inside the deadline")
	}
	if !DeadlineExceeded(start, start.Add(11*time.Minute), 10*time.Minute) {
		t.Fatal("past the deadline")
	}
	if !ReadyLongEnough(time.Time{}, start, 0) {
		t.Fatal("no min ready is always satisfied")
	}
	if ReadyLongEnough(start, start.Add(5*time.Second), 10*time.Second) {
		t.Fatal("ready too briefly")
	}
	if !ReadyLongEnough(start, start.Add(10*time.Second), 10*time.Second) {
		t.Fatal("ready long enough")
	}
}

func TestValidateWindows(t *testing.T) {
	for _, p := range []Policy{{ProgressDeadline: "x"}, {MinReady: "-5s"}, {ProgressDeadline: "1m", MinReady: "1m"}} {
		if err := p.Validate(); err == nil {
			t.Fatalf("%+v should be rejected", p)
		}
	}
	if err := (Policy{ProgressDeadline: "10m", MinReady: "30s"}).Validate(); err != nil {
		t.Fatal(err)
	}
}
