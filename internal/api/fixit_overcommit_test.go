package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/hostsysctl"
	"github.com/glincker/levelrail/internal/store"
)

func TestOvercommitFixOnlyWhereRedisRuns(t *testing.T) {
	cases := []struct {
		name, engine, live, want string
	}{
		{"redis on the default", store.EngineRedis, "0", "1"},
		{"no redis", store.EnginePostgres, "0", "0"},
		{"strict mode is left alone", store.EngineValkey, "2", "2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			prev := hostSysctl
			hostSysctl = hostsysctl.Host{ProcSys: t.TempDir(), Dir: t.TempDir()}
			t.Cleanup(func() { hostSysctl = prev })
			live := filepath.Join(hostSysctl.ProcSys, "vm", "overcommit_memory")
			if err := os.MkdirAll(filepath.Dir(live), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(live, []byte(c.live+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			rt, db := newTestRouter(t)
			if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "cache", Engine: c.engine, Version: "8"}); err != nil {
				t.Fatal(err)
			}
			f := rt.overcommitFix(func() fixit.HostEnv { return fixit.HostEnv{Mode: fixit.RunSystemd, Root: true} })
			if err := f.Run(context.Background(), fixit.Input{}); err != nil {
				t.Fatal(err)
			}
			got, _ := os.ReadFile(live) //nolint:gosec // G304: test temp file
			if strings.TrimSpace(string(got)) != c.want {
				t.Errorf("value = %s, want %s", got, c.want)
			}
		})
	}
}
