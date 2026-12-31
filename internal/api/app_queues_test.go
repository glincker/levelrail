package api

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// queueRuntime answers redis-cli for one queue with a failed job, recording every script sent.
type queueRuntime struct {
	docker.Runtime
	scripts []string
	down    bool
}

func (q *queueRuntime) InspectByName(context.Context, string) (*docker.ContainerState, error) {
	return &docker.ContainerState{ID: "c1", Running: !q.down}, nil
}

func (q *queueRuntime) ExecWithInput(_ context.Context, _ string, _ []string, stdin io.Reader) (io.ReadCloser, error) {
	raw, err := io.ReadAll(stdin)
	if err != nil {
		return nil, err
	}
	script := string(raw)
	q.scripts = append(q.scripts, script)
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(script), "\n") {
		switch command, _, _ := strings.Cut(line, " "); command {
		case "SCAN":
			out = append(out, `1) "0"`, `2) 1) "bull:emails:meta"`)
		case "HEXISTS":
			out = append(out, "(integer) 1")
		case "ZREVRANGE":
			out = append(out, `1) "9"`)
		case "HMGET":
			out = append(out, `1) "zzjobname"`, `2) "zzreason"`, `3) "3"`, `4) (nil)`, `5) "1700000000000"`)
		case "LINDEX", "HGET":
			out = append(out, "(nil)")
		case "CLIENT":
			out = append(out, "id=1 name= cmd=client|list")
		default:
			out = append(out, "(integer) 0")
		}
	}
	return io.NopCloser(strings.NewReader(strings.Join(out, "\n") + "\n")), nil
}

func TestAppQueues(t *testing.T) {
	t.Parallel()
	const list, failed = "/api/v1/apps/web/queues", "/api/v1/apps/web/queues/cache/emails/failed"
	tests := []struct {
		name, ability, path string
		down                bool
		want, never         []string
		noExec              bool
	}{
		{"counts", AbilityRoot, list, false, []string{`"state":"ok"`, `"name":"emails"`}, nil, false},
		{"failures with access", AbilityRoot, failed, false, []string{"zzreason", "zzjobname"}, nil, false},
		{"failures hidden", AbilityRead, failed, false, []string{`"details_hidden":true`, `"jobs":[]`}, []string{"zzreason", "zzjobname"}, true},
		{"counts without database value access", AbilityRead, list, false, []string{`"details_hidden":true`, `"name":"emails"`}, []string{"zzreason"}, false},
		{"unreachable", AbilityRoot, list, true, []string{`"state":"unreachable"`, `"queues":[]`}, []string{`"waiting"`}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rt, db := newTestRouter(t)
			ctx := context.Background()
			if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "cache", Engine: store.EngineRedis, Version: "7"}); err != nil {
				t.Fatal(err)
			}
			if err := db.SaveDesiredService(ctx, store.DesiredService{
				Name: "web", Image: "web:1", Port: 80,
				DatabaseEnv: map[string]store.DatabaseEnvRef{"REDIS_URL": {Database: "cache", Field: "url"}},
			}); err != nil {
				t.Fatal(err)
			}
			run := &queueRuntime{down: tt.down}
			rt.execRuntime = func(string) (docker.Runtime, error) { return run, nil }

			rec := bearerGet(rt, tt.path, seedMatrixToken(t, db, "queues", []string{tt.ability}))

			body := rec.Body.String()
			for _, s := range tt.want {
				if !strings.Contains(body, s) {
					t.Errorf("body misses %s: %d %s", s, rec.Code, body)
				}
			}
			for _, s := range tt.never {
				if strings.Contains(body, s) {
					t.Errorf("body holds %s: %s", s, body)
				}
			}
			if tt.noExec && len(run.scripts) != 0 {
				t.Errorf("commands sent: %q", run.scripts)
			}
		})
	}
}
