package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/nodepreflight"
	"github.com/glincker/levelrail/internal/runtimecve"
	"github.com/glincker/levelrail/internal/store"
)

type fakeComponentPinger struct {
	comps []docker.EngineComponent
	os    string
	err   error
}

func (fakeComponentPinger) Ping(context.Context) error { return nil }

// Pinned so the host running the test never changes the fix command.
func (fakeComponentPinger) Runtime() docker.RuntimeInfo {
	return docker.RuntimeInfo{Kind: docker.RuntimeKindDocker}
}

func (f fakeComponentPinger) EngineComponents(context.Context) ([]docker.EngineComponent, string, error) {
	return f.comps, f.os, f.err
}

func TestDoctorCheckRuntimeCVE(t *testing.T) {
	t.Setenv(runtimecve.EnvFile, "")
	runc := func(v string) []docker.EngineComponent { return []docker.EngineComponent{{Name: "runc", Version: v}} }
	cases := []struct {
		name string
		p    fakeComponentPinger
		want string
		msg  string
		fix  string
	}{
		{"old", fakeComponentPinger{comps: runc("1.1.11"), os: "Ubuntu 24.04"}, doctorStatusWarn, "CVE-2024-21626", "apt-get"},
		{"fixed", fakeComponentPinger{comps: runc("1.6.1"), os: "Ubuntu 24.04"}, doctorStatusOK, "advisory data", ""},
		{"distro", fakeComponentPinger{comps: runc("1.1.12-0ubuntu3"), os: "Ubuntu 24.04"}, doctorStatusUnknown, "backports", "only-upgrade runc"},
		{"crun", fakeComponentPinger{comps: []docker.EngineComponent{{Name: "OCI Runtime (crun)", Version: "crun version 1.14"}}}, doctorStatusUnknown, "crun", "runc --version"},
		{"none", fakeComponentPinger{}, doctorStatusUnknown, "cannot tell", "runc --version"},
		{"error", fakeComponentPinger{err: errors.New("down")}, doctorStatusUnknown, "cannot tell", "runc --version"},
	}
	for _, c := range cases {
		rt, _ := newDoctorTestRouter(t)
		rt.dockerPinger = c.p
		got := rt.doctorCheckRuntimeCVE(context.Background())[0]
		if got.Status != c.want || !strings.Contains(got.Message, c.msg) || !strings.Contains(got.Fix, c.fix) {
			t.Errorf("%s: %s %q fix %q", c.name, got.Status, got.Message, got.Fix)
		}
	}
}

func TestDoctorNodeRuntimeCVEVerdict(t *testing.T) {
	table, err := runtimecve.Parse([]byte(`{"checked_on":"2026-01-01","source":"src","newest_line":"1.5",
		"advisories":[{"id":"CVE-X","summary":"escape","introduced":"1.0.0","fixed":["1.1.12"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0)
	cases := []struct {
		name string
		rt   nodepreflight.EngineRuntime
		age  time.Duration
		want string
		msg  string
	}{
		{"old agent", nodepreflight.EngineRuntime{}, 0, doctorStatusUnknown, "does not report"},
		{"affected", nodepreflight.EngineRuntime{Runc: "1.1.11", Engine: "docker"}, 0, doctorStatusWarn, "CVE-X"},
		{"fixed", nodepreflight.EngineRuntime{Runc: "1.1.12", Engine: "docker"}, 0, doctorStatusOK, "no escape"},
		{"stale", nodepreflight.EngineRuntime{Runc: "1.1.12", Engine: "docker"}, time.Hour, doctorStatusUnknown, "out of date"},
		{"crun", nodepreflight.EngineRuntime{OCIRuntime: "crun"}, 0, doctorStatusUnknown, "crun"},
	}
	for _, c := range cases {
		reports := agent.NewOnboardingStore()
		reports.SetNodeOnboarding("n1", agent.OnboardingReport{Facts: nodepreflight.Facts{Runtime: c.rt}}, now.Add(-c.age))
		rt, _ := newDoctorTestRouter(t)
		rt.SetNodeOnboarding(reports, nodepreflight.Config{})
		rt.nodeOnb.now = func() time.Time { return now }
		got := rt.nodeRuntimeCVE(table, &store.Node{ID: "n1", Name: "edge"})
		if got.Status != c.want || !strings.Contains(got.Message, c.msg) || got.Code != "runtime_cve_node_n1" {
			t.Errorf("%s: %s %q", c.name, got.Status, got.Message)
		}
	}
}
