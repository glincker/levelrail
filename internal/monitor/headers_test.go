package monitor

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/kit/netguard"
)

func TestRedirectDropsStoredHeadersOffOrigin(t *testing.T) {
	c := NewChecker(testConfig())
	for _, tt := range []struct {
		name, from, to string
		kept           bool
	}{
		{"same origin", "https://a.example/x", "https://a.example:443/y", true},
		{"other host", "https://a.example/", "https://b.example/", false},
		{"subdomain", "https://a.example/", "https://sub.a.example/", false},
		{"other port", "https://a.example/", "https://a.example:8443/", false},
		{"https to http", "https://a.example/", "http://a.example/", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			names := []string{"Authorization", "Cookie", "X-Api-Key"}
			ctx := context.WithValue(context.Background(), storedHeadersKey{}, names)
			first := httptest.NewRequestWithContext(ctx, http.MethodGet, tt.from, nil)
			next := httptest.NewRequestWithContext(ctx, http.MethodGet, tt.to, nil)
			for _, n := range names {
				next.Header.Set(n, "stored")
			}
			if err := c.follow.CheckRedirect(next, []*http.Request{first}); err != nil {
				t.Fatal(err)
			}
			for _, n := range names {
				if got := next.Header.Get(n) != ""; got != tt.kept {
					t.Errorf("%s kept = %v, want %v", n, got, tt.kept)
				}
			}
		})
	}
}

type memSecrets struct {
	vals map[string]string
	fail string
}

func (s *memSecrets) SetValue(_ context.Context, svc, key, v string) error {
	if s.fail != "" && v == s.fail {
		return errors.New("write failed")
	}
	s.vals[svc+"|"+key] = v
	return nil
}

func (s *memSecrets) Resolve(_ context.Context, svc, key string) (string, error) {
	if v, ok := s.vals[svc+"|"+key]; ok {
		return v, nil
	}
	return "", errors.New("not found")
}

func (s *memSecrets) DeleteValue(_ context.Context, svc, key string) error {
	delete(s.vals, svc+"|"+key)
	return nil
}
func (s *memSecrets) DeleteAll(context.Context, string) error { return nil }

func TestUpdateMovesURLAndHeadersTogether(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "true")
	server := func() (*httptest.Server, *[]string) {
		seen := &[]string{}
		srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			*seen = append(*seen, r.Header.Get("X-Api-Key"))
		}))
		t.Cleanup(srv.Close)
		return srv, seen
	}
	oldSrv, oldSeen := server()
	newSrv, newSeen := server()
	vault := &memSecrets{vals: map[string]string{}}
	st := &memStore{ResultSink: nopSink{}, mons: map[string]Monitor{}}
	svc := New(Options{Config: testConfig(), Store: st, Secrets: vault})
	ctx := context.Background()
	mon := httpMon(oldSrv.URL)
	mon.Name, mon.Enabled = "site", true
	queued, err := svc.Create(ctx, CreateInput{Monitor: mon, Headers: map[string]string{"X-Api-Key": "old"}})
	if err != nil {
		t.Fatal(err)
	}
	moveTo := func(value string) func(Monitor) (CreateInput, error) {
		return func(cur Monitor) (CreateInput, error) {
			cur.Spec.URL = newSrv.URL
			return CreateInput{Monitor: cur, Headers: map[string]string{"X-Api-Key": value}}, nil
		}
	}

	vault.fail = "broken"
	if _, err := svc.Update(ctx, queued.ID, moveTo("broken")); err == nil {
		t.Fatal("update with a failing secret write succeeded")
	}
	svc.probe(ctx, queued)

	linked := make(chan error, 1)
	if _, err := svc.Update(ctx, queued.ID, func(cur Monitor) (CreateInput, error) {
		go func() {
			_, err := svc.SetStatusLink(ctx, queued.ID, StatusLink{Enabled: true})
			linked <- err
		}()
		select {
		case err := <-linked:
			t.Fatalf("a concurrent change ran inside an update: %v", err)
		case <-time.After(50 * time.Millisecond):
		}
		return moveTo("new")(cur)
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-linked; err != nil {
		t.Fatal(err)
	}
	if got := st.mons[queued.ID].Spec; got.URL != newSrv.URL || !got.StatusLink {
		t.Errorf("stored url = %s, status link = %v; want both changes", got.URL, got.StatusLink)
	}
	svc.probe(ctx, queued)
	if got := strings.Join(*oldSeen, ","); got != "old" {
		t.Errorf("old url saw %q, want only the old value", got)
	}
	if got := strings.Join(*newSeen, ","); got != "new" {
		t.Errorf("new url saw %q, want only the new value", got)
	}
}
