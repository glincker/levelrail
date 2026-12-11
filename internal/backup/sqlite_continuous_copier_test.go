package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/dockerguard"
)

type sqliteCopyFake struct {
	stat  string
	delay time.Duration
}

func (s *sqliteCopyFake) runtime() *fakeResticRuntime {
	return &fakeResticRuntime{reply: func(cmd []string) (string, error) {
		switch cmd[2] {
		case sqliteStatScript:
			return s.stat, nil
		case sqliteCopyScript:
			time.Sleep(s.delay)
			return "copy-bytes", nil
		}
		return "", nil
	}}
}

func countScript(cmds [][]string, script string) int {
	n := 0
	for _, c := range cmds {
		if c[2] == script {
			n++
		}
	}
	return n
}

var testCopyLimits = SqliteCopyLimits{MaxBytes: 1000, Timeout: time.Minute}

func TestSqliteContinuousCopier(t *testing.T) {
	fake := &sqliteCopyFake{stat: "db 100 7 t1\nwal 50 8 t1\nmode 2\n"}
	rt := fake.runtime()
	c := &SqliteContinuousCopier{Runtime: rt}
	tick := func() (SqliteCopyResult, string) {
		t.Helper()
		var buf bytes.Buffer
		res, err := c.Copy(context.Background(), "vol", "app/data.db", testCopyLimits, &buf)
		if err != nil {
			t.Fatal(err)
		}
		return res, buf.String()
	}

	if res, out := tick(); res.Skipped || out != "copy-bytes" {
		t.Fatalf("first tick: %+v %q", res, out)
	}
	if res, out := tick(); !res.Skipped || out != "" {
		t.Fatalf("unchanged tick: %+v %q", res, out)
	}
	fake.stat = "db 100 7 t1\nwal 50 8 t2\nmode 2\n"
	if res, _ := tick(); res.Skipped {
		t.Fatal("changed wal was skipped")
	}

	if len(rt.specs) != 1 || countScript(rt.cmds, sqliteInstallScript) != 1 || countScript(rt.cmds, sqliteCopyScript) != 2 {
		t.Fatalf("creates=%d installs=%d copies=%d", len(rt.specs), countScript(rt.cmds, sqliteInstallScript), countScript(rt.cmds, sqliteCopyScript))
	}
	if m := rt.specs[0].Volumes; len(m) != 1 || !m[0].ReadOnly {
		t.Fatalf("mounts = %+v, want read-only", m)
	}
	if !strings.Contains(sqliteCopyScript, "VACUUM INTO") || strings.Contains(sqliteCopyScript, "journal_mode") || strings.Contains(sqliteCopyScript, "checkpoint") {
		t.Fatal("copy script must be VACUUM INTO only")
	}
	c.Close()
	if rt.removed != 1 {
		t.Fatalf("removed = %d, want 1", rt.removed)
	}
}

func TestSqliteContinuousCopierRefusals(t *testing.T) {
	cases := []struct {
		name    string
		fake    sqliteCopyFake
		limits  SqliteCopyLimits
		want    error
		removed int
	}{
		{"size cap", sqliteCopyFake{stat: "db 900 7 t\nwal 200 8 t\nmode 2\n"}, testCopyLimits, ErrSqliteTooLarge, 0},
		{"timeout", sqliteCopyFake{stat: "db 1 7 t\nmode 1\n", delay: 200 * time.Millisecond}, SqliteCopyLimits{MaxBytes: 1000, Timeout: 50 * time.Millisecond}, context.DeadlineExceeded, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt := tc.fake.runtime()
			c := &SqliteContinuousCopier{Runtime: rt}
			_, err := c.Copy(context.Background(), "vol", "a.db", tc.limits, &bytes.Buffer{})
			if !errors.Is(err, tc.want) || rt.removed != tc.removed {
				t.Fatalf("err = %v removed = %d", err, rt.removed)
			}
		})
	}
}

// The helper spec must pass the Docker guard, or no copy is ever written.
func TestSqliteCopierHelperPassesDockerGuard(t *testing.T) {
	rt := (&sqliteCopyFake{stat: "db 1 7 t\nmode 1\n"}).runtime()
	c := &SqliteContinuousCopier{Runtime: rt}
	if err := c.ensureHelper(context.Background(), c.volume("vol"), "vol"); err != nil {
		t.Fatal(err)
	}
	spec := rt.specs[0]
	caps := spec.CapAdd
	if spec.Hardened {
		caps = spec.HardenedCapAdd
	}
	body, _ := json.Marshal(map[string]any{
		"Image":      spec.Image,
		"HostConfig": map[string]any{"CapDrop": spec.CapDrop, "CapAdd": caps},
	})
	tun, _ := dockerguard.TunablesFromEnv(func(string) (string, bool) { return "", false })
	g := dockerguard.New(dockerguard.Config{
		Mode: dockerguard.ModeEnforce, Upstream: t.TempDir() + "/none.sock", Grants: dockerguard.NewGrants(), Tunables: tun,
		Policy: dockerguard.PolicyFromHardening(docker.HardeningConfig{Mode: docker.HardeningEnforce}, tun),
	})
	defer g.Close()
	req := httptest.NewRequest(http.MethodPost, "/v1.47/containers/create", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	g.ServeHTTP(rec, req)
	// Allowed requests reach the missing upstream (502); denied ones stop at 403.
	if rec.Code == http.StatusForbidden {
		t.Fatalf("guard denied the copy helper: %s", rec.Body.String())
	}
}
