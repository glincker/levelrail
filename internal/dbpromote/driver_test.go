package dbpromote

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type fakeHost struct {
	running  map[string]bool
	recovery []string
	promote  string
	lag      string
	execErr  error
	stopErr  error
	copyErr  error
	copied   int
	stopped  []string
	promoted bool
}

func (f *fakeHost) Find(_ context.Context, _, name string) (string, bool, error) {
	r, ok := f.running[name]
	if !ok {
		return "", false, nil
	}
	return "id-" + name, r, nil
}

func (f *fakeHost) Exec(_ context.Context, _, _ string, _ []string, stdin string) (string, error) {
	switch {
	case strings.Contains(stdin, "pg_last_wal_receive_lsn"):
		return f.lag + "\n", nil
	case strings.Contains(stdin, "pg_promote"):
		f.promoted = true
		return f.promote, f.execErr
	case strings.Contains(stdin, "pg_is_in_recovery"):
		v := f.recovery[0]
		if len(f.recovery) > 1 {
			f.recovery = f.recovery[1:]
		}
		return v + "\n", nil
	}
	return "3\n", nil
}

func (f *fakeHost) CopyVolume(context.Context, string, string, string) error {
	f.copied++
	return f.copyErr
}

func (f *fakeHost) Stop(_ context.Context, _, id string) error {
	f.stopped = append(f.stopped, id)
	if f.stopErr == nil {
		f.running[strings.TrimPrefix(id, "id-")] = false
	}
	return f.stopErr
}

type fakeCatalog struct {
	engine   string
	fenced   int
	promoted int
	fenceErr error
}

func (c *fakeCatalog) Engine(context.Context, string) (string, error)      { return c.engine, nil }
func (c *fakeCatalog) PrimaryNode(context.Context, string) (string, error) { return "", nil }
func (c *fakeCatalog) FenceWriter(context.Context, string, uint64) (uint64, error) {
	c.fenced++
	return 2, c.fenceErr
}
func (c *fakeCatalog) PromoteCopy(context.Context, string, string, uint64) error {
	c.promoted++
	return nil
}

func TestPromoteReplica(t *testing.T) {
	both := func() map[string]bool { return map[string]bool{"rep": true, "pri": true} }
	cases := []struct {
		name    string
		host    *fakeHost
		engine  string
		wantErr string
		stopped int
		promote bool
		fenced  int
		stored  int
	}{
		{"happy path", &fakeHost{running: both(), recovery: []string{"t", "f"}, promote: "t\n", lag: "3"}, store.EnginePostgres, "", 2, true, 1, 1},
		{"not in recovery", &fakeHost{running: both(), recovery: []string{"f"}, lag: "3"}, store.EnginePostgres, "not in recovery", 0, false, 0, 0},
		{"lag over the limit", &fakeHost{running: both(), recovery: []string{"t"}, lag: "99"}, store.EnginePostgres, "refusing to promote", 0, false, 0, 0},
		{"lag unknown", &fakeHost{running: both(), recovery: []string{"t"}, lag: "-1"}, store.EnginePostgres, "unknown", 0, false, 0, 0},
		{"promote timeout leaves no writer", &fakeHost{running: both(), recovery: []string{"t"}, promote: "f\n", lag: "3"}, store.EnginePostgres, "fenced with no writer", 1, true, 1, 0},
		{"stop failure leaves no writer and no promote", &fakeHost{running: both(), recovery: []string{"t"}, stopErr: errors.New("docker boom"), lag: "3"}, store.EnginePostgres, "docker boom", 1, false, 1, 0},
		{"copy into a non empty volume leaves no writer", &fakeHost{running: both(), recovery: []string{"t", "f"}, promote: "t\n", lag: "3", copyErr: errors.New("the target volume is not empty")}, store.EnginePostgres, "nothing was deleted", 2, true, 1, 0},
		{"replica down", &fakeHost{running: map[string]bool{"rep": false}, recovery: []string{"t"}}, store.EnginePostgres, "not running", 0, false, 0, 0},
		{"other engine", &fakeHost{running: both()}, store.EngineMySQL, ErrNotImplemented.Error(), 0, false, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cat := &fakeCatalog{engine: c.engine}
			d := &Driver{Host: c.host, Catalog: cat, MaxLagSeconds: func(context.Context) int { return 30 },
				ReplicaVolume: func(string, string) string { return "rv" }, DataVolume: func(string) string { return "dv" },
				ReplicaName: func(string, string) string { return "rep" }, PrimaryName: func(string) string { return "pri" }}
			err := d.PromoteReplica(context.Background(), store.DatabasePromotion{Database: "db", Zone: "z"})
			if c.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)) {
				t.Fatalf("error = %v, want %q", err, c.wantErr)
			}
			if cat.fenced != c.fenced || cat.promoted != c.stored {
				t.Fatalf("fenced=%d stored=%d, want %d %d", cat.fenced, cat.promoted, c.fenced, c.stored)
			}
			if c.name == "happy path" && c.host.copied != 1 {
				t.Fatalf("copies = %d, want 1", c.host.copied)
			}
			if len(c.host.stopped) != c.stopped || c.host.promoted != c.promote {
				t.Fatalf("stopped=%d promoted=%v, want %d %v", len(c.host.stopped), c.host.promoted, c.stopped, c.promote)
			}
		})
	}
}
