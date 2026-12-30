package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBucketsLsAllFollowsEveryPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, "p2") {
			_, _ = w.Write([]byte(`{"objects":[{"key":"second"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"objects":[{"key":"first"}],"next":"p2"}`))
	}))
	defer srv.Close()
	env := func(string) (string, bool) { return "", false }
	for _, tt := range []struct {
		name string
		all  []string
		want []string
		deny []string
	}{
		{"default", nil, []string{"first", "use --all"}, []string{"second"}},
		{"all", []string{"--all"}, []string{"first", "second"}, []string{"use --all"}},
		{"all json", []string{"--all", "--json"}, []string{"first", "second"}, []string{`"next"`}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			args := append([]string{"storage", "buckets", "ls", "sb_b", "--api-url", srv.URL, "--token", "t"}, tt.all...)
			if code := run("lr", args, &stdout, &stderr, env); code != exitOK {
				t.Fatalf("exit = %d stderr = %s", code, stderr.String())
			}
			for _, w := range tt.want {
				if !strings.Contains(stdout.String(), w) {
					t.Errorf("stdout lacks %q: %s", w, stdout.String())
				}
			}
			for _, d := range tt.deny {
				if strings.Contains(stdout.String(), d) {
					t.Errorf("stdout has %q: %s", d, stdout.String())
				}
			}
		})
	}
}
