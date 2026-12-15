package dohub

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/glincker/levelrail/internal/secrets"
	"time"
)

const testToken = "dop_v1_testtoken"

type memSecrets map[string]string

func (m memSecrets) SetValue(_ context.Context, s, k, v string) error { m[s+"/"+k] = v; return nil }
func (m memSecrets) Resolve(_ context.Context, s, k string) (string, error) {
	if v, ok := m[s+"/"+k]; ok {
		return v, nil
	}
	return "", secrets.ErrValueNotFound
}
func (m memSecrets) DeleteAll(_ context.Context, s string) error {
	for k := range m {
		if strings.HasPrefix(k, s+"/") {
			delete(m, k)
		}
	}
	return nil
}

func TestFetchFollowsNextLinkAndRetriesRateLimit(t *testing.T) {
	var limited atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Query().Get("page") == "2" {
			if limited.Add(1) == 1 {
				w.Header().Set("RateLimit-Reset", fmt.Sprint(time.Now().Add(time.Second).Unix()))
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_, _ = fmt.Fprint(w, `{"firewalls":[{"id":"b","name":"two","status":"succeeded","inbound_rules":[],"outbound_rules":[]}],"links":{}}`)
			return
		}
		// An absolute next link on another host must still be fetched from the configured base.
		_, _ = fmt.Fprint(w, `{"firewalls":[{"id":"a","name":"one","status":"succeeded","inbound_rules":[{}],"outbound_rules":[]}],"links":{"pages":{"next":"https://evil.example/v2/firewalls?page=2&per_page=200"}}}`)
	}))
	defer srv.Close()
	var slept atomic.Int32
	c := NewClient(testToken).WithBase(srv.URL).WithSleep(func(context.Context, time.Duration) { slept.Add(1) })
	items, err := c.Fetch(context.Background(), KindFirewalls, "")
	if err != nil || len(items) != 2 || items[0].Attrs["rules_in"] != "1" || slept.Load() != 1 {
		t.Fatalf("items %v err %v slept %d", items, err, slept.Load())
	}
}

func TestStatusMapping(t *testing.T) {
	for status, want := range map[int]error{http.StatusUnauthorized: ErrInvalidToken, http.StatusForbidden: ErrForbidden} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		_, err := NewClient(testToken).WithBase(srv.URL).Fetch(context.Background(), KindDroplets, "")
		srv.Close()
		if !errors.Is(err, want) {
			t.Fatalf("status %d gave %v", status, err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	c := NewClient(testToken).WithBase(srv.URL).WithSleep(func(context.Context, time.Duration) {})
	if _, err := c.Fetch(context.Background(), KindDroplets, ""); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("429 gave %v", err)
	}
}

func TestInspectScopedTokenWithoutAccount(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/account", "/v2/volumes":
			w.WriteHeader(http.StatusForbidden)
		case "/v2/droplets":
			_, _ = fmt.Fprint(w, `{"droplets":[{"id":1}],"meta":{"total":3}}`)
		default:
			_, _ = fmt.Fprint(w, `{"meta":{"total":0}}`)
		}
	}))
	defer srv.Close()
	chk, err := New(memSecrets{}, secrets.ErrValueNotFound).WithBase(srv.URL).Inspect(context.Background(), testToken)
	if err != nil || !chk.Valid || chk.AccountReadable || chk.Status != StatusLimited || chk.Counts[KindDroplets] != 3 {
		t.Fatalf("check %+v err %v", chk, err)
	}
	if len(chk.Missing) != 1 || chk.Missing[0] != KindVolumes || len(chk.NotReadable) != 1 || chk.NotReadable[0] != KindSpaces {
		t.Fatalf("kinds %+v", chk)
	}
}

func TestConnectInvalidTokenStoresNothing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer srv.Close()
	mem := memSecrets{}
	if _, err := New(mem, secrets.ErrValueNotFound).WithBase(srv.URL).Connect(context.Background(), testToken); !errors.Is(err, ErrInvalidToken) || len(mem) != 0 {
		t.Fatalf("err %v stored %v", err, mem)
	}
}
