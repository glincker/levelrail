package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestValidateHeaders(t *testing.T) {
	t.Parallel()
	if err := ValidateHeaders(map[string]string{"X-Forwarded-Proto": "https"}); err != nil {
		t.Fatalf("valid header refused: %v", err)
	}
	many := map[string]string{}
	for i := range DefaultMaxHeaders + 1 {
		many["X-H"+strings.Repeat("a", i)] = "v"
	}
	for name, headers := range map[string]map[string]string{
		"authorization": {"authorization": "Bearer x"},
		"cookie":        {"Cookie": "s=1"},
		"host":          {"Host": "a.test"},
		"bad name":      {"X Bad": "v"},
		"newline":       {"X-A": "v\r\nX-B: w"},
		"duplicate":     {"X-A": "1", "x-a": "2"},
		"too long":      {"X-A": strings.Repeat("v", DefaultMaxHeaderBytes)},
		"too many":      many,
	} {
		if err := ValidateHeaders(headers); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestProbeSendsHeaders(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Forwarded-Proto") != "https" {
			w.WriteHeader(http.StatusMovedPermanently)
		}
	}))
	t.Cleanup(srv.Close)
	follow := false
	cfg := Config{Path: "/", Headers: map[string]string{"X-Forwarded-Proto": "https"}, FollowRedirects: &follow, Timeout: 5 * time.Second}
	if err := New(nil, nil, Limits{}).Check(context.Background(), Target{Addr: srv.Listener.Addr().String()}, cfg); err != nil {
		t.Fatalf("Check() = %v", err)
	}
}
