package cloudflarehub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const zid = "0123456789abcdef0123456789abcdef"

type consoleFake struct {
	mu       sync.Mutex
	settings map[string]string
	writes   []string
	limited  int
	forbid   bool
}

func (f *consoleFake) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		ok := func(result any, info string) {
			b, _ := json.Marshal(result)
			_, _ = fmt.Fprintf(w, `{"success":true,"result":%s%s}`, b, info)
		}
		if r.Header.Get("Authorization") != "Bearer tok-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if f.limited > 0 {
			f.limited--
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			if n := r.URL.Query().Get("name"); n != "" && n != "example.com" {
				ok([]any{}, "")
				return
			}
			z := map[string]any{"id": zid, "name": "example.com", "status": "active", "name_servers": []string{"a.ns", "b.ns"}, "plan": map[string]string{"name": "Free"}}
			if r.URL.Query().Get("page") == "1" && r.URL.Query().Get("name") == "" {
				ok([]any{z}, `,"result_info":{"page":1,"per_page":1,"total_pages":2}`)
				return
			}
			z2 := map[string]any{"id": strings.Repeat("a", 32), "name": "two.dev", "status": "active"}
			if r.URL.Query().Get("name") != "" {
				ok([]any{z}, "")
				return
			}
			ok([]any{z2}, `,"result_info":{"page":2,"per_page":1,"total_pages":2}`)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/settings"):
			if f.forbid {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":9109,"message":"Missing permission: Zone Settings Read"}]}`))
				return
			}
			var items []map[string]any
			for k, v := range f.settings {
				items = append(items, map[string]any{"id": k, "value": v})
			}
			ok(items, "")
		case r.Method == http.MethodGet && r.URL.Path == "/zones/"+zid:
			ok(map[string]any{"id": zid, "name": "example.com", "status": "active"}, "")
		case r.Method == http.MethodPatch && strings.Contains(r.URL.Path, "/settings/"):
			var b struct{ Value string }
			_ = json.NewDecoder(r.Body).Decode(&b)
			id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			f.settings[id] = b.Value
			f.writes = append(f.writes, id+"="+b.Value)
			ok(map[string]string{"id": id, "value": b.Value}, "")
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func newConsoleFake(t *testing.T) (*Console, *consoleFake, *[]time.Duration) {
	f := &consoleFake{settings: map[string]string{"ssl": "full", "always_use_https": "off", "min_tls_version": "1.2", "development_mode": "off", "cache_level": "aggressive"}}
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	var waited []time.Duration
	c := NewConsole("tok-test").WithBase(srv.URL).WithSleep(func(d time.Duration) { waited = append(waited, d) })
	return c, f, &waited
}

func TestConsoleListFollowsPages(t *testing.T) {
	c, _, _ := newConsoleFake(t)
	zs, err := c.Zones(context.Background())
	if err != nil || len(zs) != 2 || zs[0].Plan != "Free" || zs[0].Settings.SSL != "full" {
		t.Fatalf("zones=%+v err=%v", zs, err)
	}
}

func TestConsoleForbiddenNamesGroup(t *testing.T) {
	c, f, _ := newConsoleFake(t)
	f.forbid = true
	_, err := c.ZoneSettings(context.Background(), zid)
	var fe *ForbiddenError
	if !errors.As(err, &fe) || fe.Permission != "Zone Settings Read" {
		t.Fatalf("err=%v", err)
	}
	if strings.Contains(err.Error(), "tok-test") {
		t.Fatal("token leaked")
	}
}

func TestConsoleRateLimitRetriesOnce(t *testing.T) {
	c, f, waited := newConsoleFake(t)
	f.limited = 1
	if _, err := c.ZoneSettings(context.Background(), zid); err != nil {
		t.Fatal(err)
	}
	if len(*waited) != 1 || (*waited)[0] < 2*time.Second || (*waited)[0] > 3*time.Second {
		t.Fatalf("waited=%v", *waited)
	}
	f.limited = 5
	if _, err := c.ZoneSettings(context.Background(), zid); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("err=%v", err)
	}
}

func TestConsoleNotConnected(t *testing.T) {
	if _, err := NewConsole("").Zones(context.Background()); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("err=%v", err)
	}
}

func TestPatchDryRunMakesNoWrite(t *testing.T) {
	c, f, _ := newConsoleFake(t)
	ssl := "strict"
	out, err := c.PatchZoneSettings(context.Background(), "example.com", ZoneSettingsPatch{SSL: &ssl}, true)
	if err != nil || !out.DryRun || out.Applied || len(f.writes) != 0 {
		t.Fatalf("out=%+v err=%v writes=%v", out, err, f.writes)
	}
	if !out.Plan.Critical || out.Plan.Reason == "" {
		t.Fatalf("ssl change must be critical: %+v", out.Plan)
	}
	if len(out.Plan.Diff) != 1 || out.Plan.Diff[0].Field != "ssl" || out.Plan.Diff[0].Before != "full" || out.Plan.Diff[0].After != "strict" {
		t.Fatalf("diff=%+v", out.Plan.Diff)
	}
}

func TestPatchAppliesOnlyChangedSettings(t *testing.T) {
	c, f, _ := newConsoleFake(t)
	ssl, tls := "strict", "1.2"
	out, err := c.PatchZoneSettings(context.Background(), zid, ZoneSettingsPatch{SSL: &ssl, MinTLSVersion: &tls}, false)
	if err != nil || !out.Applied || len(f.writes) != 1 || f.writes[0] != "ssl=strict" {
		t.Fatalf("out=%+v err=%v writes=%v", out, err, f.writes)
	}
	bad := "weird"
	if _, err := c.PatchZoneSettings(context.Background(), zid, ZoneSettingsPatch{SSL: &bad}, false); !errors.Is(err, ErrInvalidSetting) {
		t.Fatalf("err=%v", err)
	}
}

type memOwn map[string]bool

func (m memOwn) IsOwned(_ context.Context, r, id string) (bool, error) { return m[r+"/"+id], nil }
func (m memOwn) MarkOwned(_ context.Context, r, id string) error       { m[r+"/"+id] = true; return nil }

func TestOwnershipGuardRefusesForeignResources(t *testing.T) {
	ctx := context.Background()
	if err := Guard(ctx, nil, "dns_record", "r1", "made by hand", nil, false); !errors.Is(err, ErrNotManaged) {
		t.Fatalf("err=%v", err)
	}
	if err := Guard(ctx, nil, "dns_record", "r1", WithMarker("x"), nil, false); err != nil {
		t.Fatal(err)
	}
	if err := Guard(ctx, nil, "dns_record", "r1", "", []string{ManagedMarker}, false); err != nil {
		t.Fatal(err)
	}
	own := memOwn{}
	_ = own.MarkOwned(ctx, "tunnel", "t1")
	if err := Guard(ctx, own, "tunnel", "t1", "", nil, false); err != nil {
		t.Fatal(err)
	}
	if err := Guard(ctx, own, "tunnel", "t2", "", nil, true); err != nil {
		t.Fatal("force must pass")
	}
	if WithMarker(WithMarker("a")) != "a "+ManagedMarker {
		t.Fatal("marker added twice")
	}
}
