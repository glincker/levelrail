package hetznerhub

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testToken = "tok-secret-value-123"

func TestFetchPaginatesAndRetriesRateLimit(t *testing.T) {
	var limited atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Query().Get("page") == "2" && limited.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if r.URL.Query().Get("page") == "2" {
			_, _ = fmt.Fprint(w, `{"firewalls":[{"id":2,"name":"b","rules":[],"applied_to":[]}],"meta":{"pagination":{"page":2,"next_page":null}}}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"firewalls":[{"id":1,"name":"a","rules":[{"direction":"in"}],"applied_to":[{"type":"server"}]}],"meta":{"pagination":{"page":1,"next_page":2}}}`)
	}))
	defer srv.Close()

	var slept time.Duration
	c := NewClient(testToken).WithBase(srv.URL).WithSleep(func(_ context.Context, d time.Duration) { slept = d })
	items, err := c.Fetch(context.Background(), KindFirewalls)
	if err != nil || len(items) != 2 || items[0].Name != "a" || items[1].ID != "2" {
		t.Fatalf("items %+v err %v", items, err)
	}
	if slept <= 0 {
		t.Fatalf("429 was not waited out")
	}
}

func TestErrorsNeverCarryToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = fmt.Fprint(w, `{"error":{"code":"x","message":"bad `+testToken+`"}}`)
	}))
	defer srv.Close()
	_, err := NewClient(testToken).WithBase(srv.URL).Fetch(context.Background(), KindServers)
	if err == nil || strings.Contains(err.Error(), testToken) {
		t.Fatalf("err %v", err)
	}
	if _, err := NewClient(testToken).WithBase("http://127.0.0.1:1").Fetch(context.Background(), KindServers); err == nil || strings.Contains(err.Error(), testToken) {
		t.Fatalf("unreachable err %v", err)
	}
}

func TestWritesReturnActionsAndNeverLeakToken(t *testing.T) {
	var methods []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method+" "+r.URL.Path)
		switch r.Method + " " + r.URL.Path {
		case "POST /servers/7/actions/reboot":
			_, _ = fmt.Fprint(w, `{"action":{"id":42,"command":"reboot_server","status":"running","progress":0,"started":"2026-12-14T10:00:00Z","finished":null}}`)
		case "DELETE /servers/7":
			_, _ = fmt.Fprint(w, `{"action":{"id":43,"command":"delete_server","status":"running","progress":0,"started":"2026-12-14T10:01:00Z","finished":null}}`)
		case "GET /actions/43":
			_, _ = fmt.Fprint(w, `{"action":{"id":43,"command":"delete_server","status":"success","progress":100,"started":"x","finished":"2026-12-14T10:01:09Z"}}`)
		default:
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = fmt.Fprint(w, `{"error":{"code":"invalid_input","message":"bad `+testToken+`"}}`)
		}
	}))
	defer srv.Close()
	c := NewClient(testToken).WithBase(srv.URL)
	ctx := context.Background()

	act, err := c.ServerAction(ctx, "7", ActionReboot)
	if err != nil || act.ID != "42" || act.Status != "running" || act.Finished != "" {
		t.Fatalf("reboot %+v err %v", act, err)
	}
	if _, err := c.DeleteServer(ctx, "7"); err != nil {
		t.Fatalf("delete %v", err)
	}
	if got, err := c.GetAction(ctx, "43"); err != nil || got.Status != "success" || got.Finished == "" {
		t.Fatalf("action %+v err %v", got, err)
	}
	if _, err := c.ServerAction(ctx, "7", "poweroff"); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("bad verb %v", err)
	}
	if _, err := c.DeleteServer(ctx, "../7"); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("bad id %v", err)
	}
	if _, err := c.ServerAction(ctx, "9", ActionPowerOn); err == nil || strings.Contains(err.Error(), testToken) {
		t.Fatalf("err %v", err)
	}
	if len(methods) != 4 {
		t.Fatalf("calls %v", methods)
	}
}
