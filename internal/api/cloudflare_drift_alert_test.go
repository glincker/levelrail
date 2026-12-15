package api

import (
	"testing"
	"time"
)

func TestCloudflareDriftAlertDecision(t *testing.T) {
	on := driftAlertConfig{Enabled: true, MinTotal: 3, CriticalKinds: []string{"dns"}, Cooldown: time.Hour}
	cases := []struct {
		name   string
		cfg    driftAlertConfig
		counts map[string]int
		want   string
	}{
		{"disabled", driftAlertConfig{MinTotal: 1}, map[string]int{"dns": 9}, ""},
		{"below min", on, map[string]int{"tunnel": 2}, ""},
		{"at min is warning", on, map[string]int{"tunnel": 2, "access": 1}, "warning"},
		{"critical kind ignores min", on, map[string]int{"dns": 1}, "critical"},
		{"clean", on, map[string]int{"dns": 0}, ""},
	}
	for _, c := range cases {
		a, ok := driftAlertFor(c.cfg, c.counts)
		if (c.want == "") == ok || a.Severity != c.want {
			t.Errorf("%s: got %q ok=%v, want %q", c.name, a.Severity, ok, c.want)
		}
	}
}

func TestCloudflareDriftCooldown(t *testing.T) {
	var c driftCooldown
	now := time.Now()
	a := driftAlert{Total: 3, ByKind: map[string]int{"dns": 3}}
	if !c.allow(a, time.Hour, now) {
		t.Fatal("first alert must go out")
	}
	if c.allow(a, time.Hour, now.Add(10*time.Minute)) {
		t.Fatal("same counts inside the cooldown must be suppressed")
	}
	changed := driftAlert{Total: 3, ByKind: map[string]int{"dns": 2, "tunnel": 1}}
	if !c.allow(changed, time.Hour, now.Add(11*time.Minute)) {
		t.Fatal("changed by_kind must re-emit")
	}
	if !c.allow(changed, time.Hour, now.Add(2*time.Hour)) {
		t.Fatal("same counts after the cooldown must re-emit")
	}
	c.reset()
	if !c.allow(changed, time.Hour, now.Add(2*time.Hour+time.Minute)) {
		t.Fatal("drift after a clean sync must re-emit")
	}
}
