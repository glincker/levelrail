package probe

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRedirectStaysOnProbedTarget(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/", http.StatusFound)
	}))
	defer srv.Close()
	for name, p := range map[string]*Prober{"control plane": New(nil, nil, Limits{}), "agent": loopbackProber()} {
		err := p.Check(context.Background(), Target{Addr: strings.TrimPrefix(srv.URL, "http://")}, Config{Path: "/"})
		var failure *Failure
		if !errors.As(err, &failure) || failure.Kind != FailureRedirect || !strings.Contains(failure.Reason, "public domain") {
			t.Errorf("%s: want a refused redirect, got %v", name, err)
		}
	}
	if hits.Load() != 0 {
		t.Errorf("other target reached %d times", hits.Load())
	}
}

func TestSameTarget(t *testing.T) {
	for _, tt := range []struct {
		probed, next string
		want         bool
	}{
		{"http://10.0.0.1:80/", "http://10.0.0.1/a", true},
		{"http://10.0.0.1:8080/", "https://10.0.0.1:8080/", true},
		{"https://10.0.0.1:8443/", "http://10.0.0.1:8443/", false},
		{"http://10.0.0.1:8080/", "http://10.0.0.1:8081/", false},
		{"http://10.0.0.1:8080/", "http://10.0.0.2:8080/", false},
		{"http://10.0.0.1:80/", "https://10.0.0.1/", false},
	} {
		probed, err := url.Parse(tt.probed)
		if err != nil {
			t.Fatal(err)
		}
		next, err := url.Parse(tt.next)
		if err != nil {
			t.Fatal(err)
		}
		if got := sameTarget(probed, next); got != tt.want {
			t.Errorf("sameTarget(%s, %s) = %v, want %v", tt.probed, tt.next, got, tt.want)
		}
	}
}
