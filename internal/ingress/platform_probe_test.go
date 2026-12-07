package ingress

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWakeRouteAnswersProbesAndBotsWithoutWaking(t *testing.T) {
	build := func(r WakeRoute) string {
		t.Helper()
		h, err := r.handlers()
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(h)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	open := build(WakeRoute{Hosts: []string{"a.test"}, Dial: "127.0.0.1:1", App: "a"})
	probe, robots, wake := strings.Index(open, "platform_probe"), strings.Index(open, "/robots.txt"), strings.Index(open, WakePath)
	if probe < 0 || robots < probe || wake < robots || !strings.Contains(open, "/favicon.ico") {
		t.Fatalf("order wrong: %s", open)
	}
	gated := build(WakeRoute{Hosts: []string{"a.test"}, Dial: "127.0.0.1:1", App: "a", BasicAuth: &BasicAuthAccount{Username: "u", Password: "h"}})
	if strings.Contains(gated, "/robots.txt") || strings.Index(gated, "platform_probe") < strings.Index(gated, "authentication") {
		t.Fatalf("a gated route must check access first and answer no bot files: %s", gated)
	}
}
