package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Covers env, ports, domains, and resource limits across changed and unchanged cases.
// Both sides are seeded deploy attempts, not live state.
func TestHandleCompareDeploys_ConfigSnapshotDiff(t *testing.T) {
	t.Parallel()
	hostPort := func(p int) *int { return &p }

	tests := []struct {
		name           string
		from, to       store.DeployAttemptSnapshot
		wantChangeKeys []string
		wantEnvChanges []deployCompareEnvChange
	}{
		{
			name: "no changes",
			from: store.DeployAttemptSnapshot{
				Env:  []store.DeployAttemptEnvKey{{Key: "FOO", Kind: store.DeployAttemptEnvKindLiteral, Value: "a"}},
				Port: 3000,
			},
			to: store.DeployAttemptSnapshot{
				Env:  []store.DeployAttemptEnvKey{{Key: "FOO", Kind: store.DeployAttemptEnvKindLiteral, Value: "a"}},
				Port: 3000,
			},
			wantChangeKeys: nil,
			wantEnvChanges: nil,
		},
		{
			name: "literal env value changed",
			from: store.DeployAttemptSnapshot{Env: []store.DeployAttemptEnvKey{{Key: "FOO", Kind: store.DeployAttemptEnvKindLiteral, Value: "a"}}},
			to:   store.DeployAttemptSnapshot{Env: []store.DeployAttemptEnvKey{{Key: "FOO", Kind: store.DeployAttemptEnvKindLiteral, Value: "b"}}},
			wantEnvChanges: []deployCompareEnvChange{
				{Key: "FOO", Kind: store.DeployAttemptEnvKindLiteral, Status: deployCompareEnvChanged, From: "a", To: "b"},
			},
		},
		{
			name: "literal env key added",
			from: store.DeployAttemptSnapshot{},
			to:   store.DeployAttemptSnapshot{Env: []store.DeployAttemptEnvKey{{Key: "NEW", Kind: store.DeployAttemptEnvKindLiteral, Value: "x"}}},
			wantEnvChanges: []deployCompareEnvChange{
				{Key: "NEW", Kind: store.DeployAttemptEnvKindLiteral, Status: deployCompareEnvAdded},
			},
		},
		{
			name: "literal env key removed",
			from: store.DeployAttemptSnapshot{Env: []store.DeployAttemptEnvKey{{Key: "OLD", Kind: store.DeployAttemptEnvKindLiteral, Value: "x"}}},
			to:   store.DeployAttemptSnapshot{},
			wantEnvChanges: []deployCompareEnvChange{
				{Key: "OLD", Kind: store.DeployAttemptEnvKindLiteral, Status: deployCompareEnvRemoved},
			},
		},
		{
			name: "secret env key added, value never present",
			from: store.DeployAttemptSnapshot{},
			to:   store.DeployAttemptSnapshot{Env: []store.DeployAttemptEnvKey{{Key: "API_KEY", Kind: store.DeployAttemptEnvKindSecret}}},
			wantEnvChanges: []deployCompareEnvChange{
				{Key: "API_KEY", Kind: store.DeployAttemptEnvKindSecret, Status: deployCompareEnvAdded},
			},
		},
		{
			name:           "secret env key present on both sides is not reported: value change is unknowable",
			from:           store.DeployAttemptSnapshot{Env: []store.DeployAttemptEnvKey{{Key: "API_KEY", Kind: store.DeployAttemptEnvKindSecret}}},
			to:             store.DeployAttemptSnapshot{Env: []store.DeployAttemptEnvKey{{Key: "API_KEY", Kind: store.DeployAttemptEnvKindSecret}}},
			wantEnvChanges: nil,
		},
		{
			name:           "database-backed env key present on both sides is not reported",
			from:           store.DeployAttemptSnapshot{Env: []store.DeployAttemptEnvKey{{Key: "DB_URL", Kind: store.DeployAttemptEnvKindDatabase}}},
			to:             store.DeployAttemptSnapshot{Env: []store.DeployAttemptEnvKey{{Key: "DB_URL", Kind: store.DeployAttemptEnvKindDatabase}}},
			wantEnvChanges: nil,
		},
		{
			name: "vault-backed env key added, value never present",
			from: store.DeployAttemptSnapshot{},
			to:   store.DeployAttemptSnapshot{Env: []store.DeployAttemptEnvKey{{Key: "API_KEY", Kind: store.DeployAttemptEnvKindVault}}},
			wantEnvChanges: []deployCompareEnvChange{
				{Key: "API_KEY", Kind: store.DeployAttemptEnvKindVault, Status: deployCompareEnvAdded},
			},
		},
		{
			name:           "vault-backed env key present on both sides is not reported: value is resolved live, never snapshotted",
			from:           store.DeployAttemptSnapshot{Env: []store.DeployAttemptEnvKey{{Key: "API_KEY", Kind: store.DeployAttemptEnvKindVault}}},
			to:             store.DeployAttemptSnapshot{Env: []store.DeployAttemptEnvKey{{Key: "API_KEY", Kind: store.DeployAttemptEnvKindVault}}},
			wantEnvChanges: nil,
		},
		{
			name:           "port changed",
			from:           store.DeployAttemptSnapshot{Port: 3000},
			to:             store.DeployAttemptSnapshot{Port: 4000},
			wantChangeKeys: []string{"port"},
		},
		{
			name:           "host port changed",
			from:           store.DeployAttemptSnapshot{HostPort: hostPort(8080)},
			to:             store.DeployAttemptSnapshot{HostPort: hostPort(8081)},
			wantChangeKeys: []string{"host_port"},
		},
		{
			name:           "bind address changed",
			from:           store.DeployAttemptSnapshot{BindAddress: "private"},
			to:             store.DeployAttemptSnapshot{BindAddress: "public"},
			wantChangeKeys: []string{"bind_address"},
		},
		{
			name:           "domains changed",
			from:           store.DeployAttemptSnapshot{Domains: []string{"a.example.com"}},
			to:             store.DeployAttemptSnapshot{Domains: []string{"a.example.com", "b.example.com"}},
			wantChangeKeys: []string{"domains"},
		},
		{
			name:           "resource limits changed",
			from:           store.DeployAttemptSnapshot{Resources: &store.ServiceResources{MemoryBytes: 128 << 20, NanoCPUs: 5e8}},
			to:             store.DeployAttemptSnapshot{Resources: &store.ServiceResources{MemoryBytes: 256 << 20, NanoCPUs: 1e9, SwapMemoryBytes: 512 << 20, CPUSetCPUs: "0-1"}},
			wantChangeKeys: []string{"resources.memory_bytes", "resources.nano_cpus", "resources.swap_memory_bytes", "resources.cpuset_cpus"},
		},
		{
			name:           "replicas changed",
			from:           store.DeployAttemptSnapshot{Replicas: 1},
			to:             store.DeployAttemptSnapshot{Replicas: 3},
			wantChangeKeys: []string{"replicas"},
		},
		{
			name:           "strategy changed",
			from:           store.DeployAttemptSnapshot{Strategy: "blue-green"},
			to:             store.DeployAttemptSnapshot{Strategy: "rolling"},
			wantChangeKeys: []string{"strategy"},
		},
		{
			name: "volumes changed",
			from: store.DeployAttemptSnapshot{Volumes: []store.ServiceVolume{{Name: "app-web-data", ContainerPath: "/data"}}},
			to: store.DeployAttemptSnapshot{Volumes: []store.ServiceVolume{
				{Name: "app-web-data", ContainerPath: "/data"},
				{Name: "app-web-cache", ContainerPath: "/cache"},
			}},
			wantChangeKeys: []string{"volumes"},
		},
		{
			name:           "labels changed",
			from:           store.DeployAttemptSnapshot{Labels: map[string]string{"team": "platform"}},
			to:             store.DeployAttemptSnapshot{Labels: map[string]string{"team": "core"}},
			wantChangeKeys: []string{"labels"},
		},
		{
			name: "health check changed",
			from: store.DeployAttemptSnapshot{Health: &store.ServiceHealth{
				Readiness: &store.ServiceProbe{Path: "/healthz", Interval: 5 * time.Second, Timeout: 2 * time.Second, Failures: 3},
			}},
			to: store.DeployAttemptSnapshot{Health: &store.ServiceHealth{
				Readiness: &store.ServiceProbe{Path: "/ready", Interval: 10 * time.Second, Timeout: 5 * time.Second, Failures: 5},
			}},
			wantChangeKeys: []string{"health.readiness.path", "health.readiness.interval", "health.readiness.timeout", "health.readiness.failures"},
		},
		{
			name:           "readyTimeout changed",
			from:           store.DeployAttemptSnapshot{Health: &store.ServiceHealth{ReadyTimeout: 60 * time.Second}},
			to:             store.DeployAttemptSnapshot{Health: &store.ServiceHealth{ReadyTimeout: 90 * time.Second}},
			wantChangeKeys: []string{"health.readyTimeout"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			cookie := loginTestSession(t, rt, db)
			ctx := context.Background()

			if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:2", Port: 3000}); err != nil {
				t.Fatalf("seed app: %v", err)
			}

			base := time.Now().UTC().Truncate(time.Millisecond)
			if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
				ID: "dep_1", ServiceName: "web", Image: "levelrail/web:1",
				Status: store.DeployAttemptStatusSucceeded, StartedAt: base,
				Snapshot: tt.from,
			}); err != nil {
				t.Fatalf("seed from attempt: %v", err)
			}
			if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
				ID: "dep_2", ServiceName: "web", Image: "levelrail/web:1",
				Status: store.DeployAttemptStatusSucceeded, StartedAt: base.Add(time.Minute),
				Snapshot: tt.to,
			}); err != nil {
				t.Fatalf("seed to attempt: %v", err)
			}

			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/deploys/compare?from=dep_1&to=dep_2", ""))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body.String())
			}

			var got deployCompareResource
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode: %v", err)
			}

			// Leak guard: secret- and database-backed values must never appear on the wire, on either side or in env_changes.
			for _, side := range []deployCompareSide{got.From, got.To} {
				for _, e := range side.Env {
					if e.Kind != store.DeployAttemptEnvKindLiteral && e.Value != "" {
						t.Errorf("side env key %q (kind %q) has a non-empty Value on the wire: %q", e.Key, e.Kind, e.Value)
					}
				}
			}
			for _, c := range got.EnvChanges {
				if c.Kind != store.DeployAttemptEnvKindLiteral && (c.From != "" || c.To != "") {
					t.Errorf("env change for key %q (kind %q) has a non-empty From/To on the wire: %q/%q", c.Key, c.Kind, c.From, c.To)
				}
			}

			gotFields := make(map[string]deployCompareField, len(got.Changes))
			for _, c := range got.Changes {
				gotFields[c.Field] = c
			}
			for _, field := range tt.wantChangeKeys {
				if _, ok := gotFields[field]; !ok {
					t.Errorf("Changes missing field %q, got %+v", field, got.Changes)
				}
			}
			nonResourceOrPortWant := map[string]bool{}
			for _, k := range tt.wantChangeKeys {
				nonResourceOrPortWant[k] = true
			}
			for field := range gotFields {
				if field == "image" || field == "commit_sha" || field == "source" {
					continue // not under test here, may legitimately differ
				}
				if !nonResourceOrPortWant[field] {
					t.Errorf("unexpected changed field %q, want only %v", field, tt.wantChangeKeys)
				}
			}

			if len(got.EnvChanges) != len(tt.wantEnvChanges) {
				t.Fatalf("EnvChanges = %+v, want %+v", got.EnvChanges, tt.wantEnvChanges)
			}
			for i, want := range tt.wantEnvChanges {
				if got.EnvChanges[i] != want {
					t.Errorf("EnvChanges[%d] = %+v, want %+v", i, got.EnvChanges[i], want)
				}
			}
		})
	}
}

func TestDiffDeployCompareMounts(t *testing.T) {
	old := deployCompareSide{}
	live := deployCompareSide{mountsRecorded: true}
	next := deployCompareSide{
		mountsRecorded: true,
		bindMounts:     []store.ServiceBindMount{{HostPath: "/srv/data", ContainerPath: "/data", ReadOnly: true}},
		publishedPorts: []store.PublishedPort{{ContainerPort: 25, HostPort: 2525}},
	}
	if got := diffDeployCompareMounts(old, next); got != nil {
		t.Errorf("unrecorded side: %v", got)
	}
	got := diffDeployCompareMounts(live, next)
	if len(got) != 2 || got[0].Field != "bind_mounts" || got[0].To != "/srv/data:/data:ro" || got[1].Field != "published_ports" {
		t.Errorf("changes = %+v", got)
	}
}
