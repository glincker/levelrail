package spec

import (
	"strings"
	"testing"
)

func specWithService(extra string) []byte {
	return []byte(`version: 1
services:
  web:
    build: { type: dockerfile, path: ./Dockerfile }
    port: 8080
` + extra)
}

func TestParse_StartupAndTCPProbe(t *testing.T) {
	s, err := Parse(specWithService("    health:\n      startup: { tcp: true, interval: 2s, failures: 30 }\n      liveness: { path: /live }\n"))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	h := s.Services["web"].Health
	if h.Startup == nil || !h.Startup.TCP || h.Startup.Failures != 30 {
		t.Fatalf("startup = %+v, want a tcp probe with 30 failures", h.Startup)
	}
	if cfg, err := h.Startup.ProbeConfig(); err != nil || !cfg.TCP {
		t.Fatalf("ProbeConfig() = %+v, %v, want TCP", cfg, err)
	}
}

func TestParse_ProbeKindsCannotMix(t *testing.T) {
	_, err := Parse(specWithService("    health:\n      startup: { tcp: true, path: /x }\n"))
	if err == nil || !strings.Contains(err.Error(), "tcp probe cannot also set path, headers or exec") {
		t.Fatalf("Parse() error = %v, want the tcp mix rejection", err)
	}
}

func TestParse_ResourceRequests(t *testing.T) {
	ok := "    resources:\n      memory: 512Mi\n      cpu: 1\n      requests: { memory: 256Mi, cpu: 0.25 }\n"
	s, err := Parse(specWithService(ok))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if r := s.Services["web"].Resources.Requests; r == nil || r.Memory != "256Mi" || r.CPU != 0.25 {
		t.Fatalf("requests = %+v", r)
	}
	for name, tc := range map[string]struct{ yaml, want string }{
		"memory above limit": {"    resources:\n      memory: 256Mi\n      requests: { memory: 1Gi }\n", "above resources.memory"},
		"cpu above limit":    {"    resources:\n      cpu: 0.5\n      requests: { cpu: 2 }\n", "above resources.cpu"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(specWithService(tc.yaml)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Parse() error = %v, want containing %q", err, tc.want)
			}
		})
	}
	if _, err := Parse(specWithService("    resources:\n      requests: { memory: 1Gi }\n")); err != nil {
		t.Fatalf("requests without a limit must be allowed: %v", err)
	}
}

func TestParse_RolloutDeadlines(t *testing.T) {
	s, err := Parse(specWithService("    rollout: { progress_deadline: 10m, min_ready: 30s }\n"))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	p := s.Services["web"].Rollout.Policy()
	if p.ProgressDeadline != "10m" || p.MinReady != "30s" {
		t.Fatalf("policy = %+v", p)
	}
	for name, tc := range map[string]struct{ yaml, want string }{
		"not a duration":      {"    rollout: { progress_deadline: soon }\n", "progress_deadline"},
		"ready beyond budget": {"    rollout: { progress_deadline: 30s, min_ready: 1m }\n", "must be shorter than progress_deadline"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(specWithService(tc.yaml)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Parse() error = %v, want containing %q", err, tc.want)
			}
		})
	}
}
