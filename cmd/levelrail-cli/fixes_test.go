package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_FixesListAndApply(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"fixes":[{"id":"disk.reclaim","kind":"auto","state":"offer","risk":"safe","title":"Clean up","changes":[],"attempts":[]}]}`))
		default:
			_, _ = w.Write([]byte(`{"fix_id":"disk.reclaim","outcome":"fixed","detail":"check passes"}`))
		}
	}))
	defer srv.Close()

	out, _ := runCLIExpectOK(t, []string{"fixes", "list", "--api-url", srv.URL})
	if !strings.Contains(out, "disk.reclaim") {
		t.Errorf("list output %q", out)
	}
	out, _ = runCLIExpectOK(t, []string{"fixes", "apply", "disk.reclaim", "--yes", "--api-url", srv.URL})
	if !strings.Contains(out, "fixed") || !slices.Contains(paths, "POST /api/v1/fixes/disk.reclaim/apply") {
		t.Errorf("apply output %q paths %v", out, paths)
	}
}

func TestRun_FixesPreviewHealthyCheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"disk.reclaim","kind":"auto","state":"healthy","risk":"safe","title":"Clean up","failing":false,"detail":"","changes":[],"attempts":[]}`))
	}))
	defer srv.Close()
	out, _ := runCLIExpectOK(t, []string{"fixes", "preview", "disk.reclaim", "--api-url", srv.URL})
	if !strings.Contains(out, "check: nothing to fix") {
		t.Errorf("preview output %q", out)
	}
}

func TestBindLogLimitParam(t *testing.T) {
	f := apiclient.Fix{ID: logLimitFixID, Param: &apiclient.FixParam{Name: "rotation.abc", Default: "10:"}}
	if err := bindLogLimitParam(f, paramFlags{}); err == nil {
		t.Fatal("an incomplete value must be refused")
	}
	p := paramFlags{"rotation": "10:3"}
	if err := bindLogLimitParam(f, p); err != nil || p["rotation.abc"] != "10:3" || len(p) != 1 {
		t.Fatalf("bind: %v %v", err, p)
	}
}

// standingServer has two fixes off and one on; enabling "b" is refused.
func standingServer(t *testing.T, puts *[]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/fixes/standing":
			_, _ = w.Write([]byte(`{"fixes":[{"fix_id":"a","title":"A"},{"fix_id":"b","title":"B"},{"fix_id":"c","title":"C","enabled":true}]}`))
		case r.Method == http.MethodPut:
			var body struct {
				FixID string `json:"fix_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			*puts = append(*puts, body.FixID)
			if body.FixID == "b" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"fix_id":"a","enabled":true}`))
		case strings.HasSuffix(r.URL.Path, "/preview"):
			_, _ = w.Write([]byte(`{"id":"a","why":"frees space","changes":[],"attempts":[]}`))
		case strings.HasSuffix(r.URL.Path, "/apply"):
			_, _ = w.Write([]byte(`{"fix_id":"a","outcome":"fixed","detail":"ok"}`))
		case strings.HasSuffix(r.URL.Path, "/fixit.max_per_hour"):
			_, _ = w.Write([]byte(`{"key":"fixit.max_per_hour","value":4}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRun_FixesAutoEnableAll(t *testing.T) {
	tests := []struct {
		name, answer string
		terminal     bool
		extra        []string
		wantPuts     string
		wantOK       bool
		want         []string
	}{
		{name: "no terminal needs yes", want: []string{"pass --yes"}},
		{name: "declined", terminal: true, answer: "n\n", want: []string{"cancelled"}},
		{name: "partial failure", terminal: true, answer: "y\n", wantPuts: "a,b",
			want: []string{"frees space", "at most 4 applies an hour", "turned on: a", "not turned on: b"}},
		{name: "json", extra: []string{"--yes", "--json"}, wantPuts: "a,b", want: []string{`"enabled"`}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var puts []string
			srv := standingServer(t, &puts)
			oldAsks, oldIn := deployFixAsks, stdinSource
			t.Cleanup(func() { deployFixAsks, stdinSource = oldAsks, oldIn })
			deployFixAsks = func(_ io.Reader, _, _ bool) bool { return tc.terminal }
			stdinSource = strings.NewReader(tc.answer)
			args := append([]string{"fixes", "auto", "enable", "--all", "--api-url", srv.URL, "--token", "t"}, tc.extra...)
			var out, errb bytes.Buffer
			code := run("levelrail-cli-test", args, &out, &errb, envMap())
			all := out.String() + errb.String()
			if (code == exitOK) != tc.wantOK || strings.Join(puts, ",") != tc.wantPuts {
				t.Fatalf("code = %d puts = %v\n%s", code, puts, all)
			}
			for _, w := range tc.want {
				if !strings.Contains(all, w) {
					t.Errorf("output lacks %q:\n%s", w, all)
				}
			}
			if tc.name == "json" && !json.Valid(out.Bytes()) {
				t.Errorf("stdout is not one JSON document:\n%s", out.String())
			}
		})
	}
}

func TestRun_FixesApplyHintsAutomatic(t *testing.T) {
	var puts []string
	srv := standingServer(t, &puts)
	_, errOut := runCLIExpectOK(t, []string{"fixes", "apply", "a", "--yes", "--api-url", srv.URL, "--token", "t"})
	if strings.Count(errOut, "fixes auto enable a") != 1 {
		t.Errorf("stderr = %q, want one hint", errOut)
	}
	out, errOut := runCLIExpectOK(t, []string{"fixes", "apply", "a", "--yes", "--json", "--api-url", srv.URL, "--token", "t"})
	if strings.Contains(out+errOut, "fixes auto enable") {
		t.Errorf("JSON output must carry no hint: %q %q", out, errOut)
	}
}
