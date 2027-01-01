package installping

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
)

func noEnv(string) string { return "" }

func TestBlocked(t *testing.T) {
	on := Config{Enabled: true, Endpoint: "https://ping.example.test/v1"}
	off := t.TempDir()
	if err := OptOut(off); err != nil {
		t.Fatal(err)
	}
	env := func(k, v string) func(string) string {
		return func(got string) string {
			if got == k {
				return v
			}
			return ""
		}
	}
	for name, tc := range map[string]struct {
		cfg    Config
		dir    string
		ver    string
		getenv func(string) string
		send   bool
	}{
		"release":      {on, "", "v1.2.3", noEnv, true},
		"prerelease":   {on, "", "v1.2.3-beta.1", noEnv, true},
		"empty url":    {Config{Enabled: true}, "", "v1.2.3", noEnv, false},
		"http url":     {Config{Enabled: true, Endpoint: "http://ping.example.test"}, "", "v1.2.3", noEnv, false},
		"setting off":  {Config{Endpoint: on.Endpoint}, "", "v1.2.3", noEnv, false},
		"do not track": {on, "", "v1.2.3", env("DO_NOT_TRACK", "1"), false},
		"env off":      {on, "", "v1.2.3", env("LEVELRAIL_TELEMETRY", "off"), false},
		"ci":           {on, "", "v1.2.3", env("CI", "true"), false},
		"demo":         {on, "", "v1.2.3", env("APP_DEMO_MODE", "1"), false},
		"dev":          {on, "", "dev", noEnv, false},
		"dev commit":   {on, "", "v1.2.3-dev.abc1234", noEnv, false},
		"git describe": {on, "", "v1.2.3-4-gabc1234", noEnv, false},
		"host opt out": {on, off, "v1.2.3", noEnv, false},
	} {
		dir := tc.dir
		if dir == "" {
			dir = t.TempDir()
		}
		if reason := Blocked(tc.cfg, dir, tc.ver, tc.getenv); (reason == "") != tc.send {
			t.Errorf("%s: Blocked = %q, want send %v", name, reason, tc.send)
		}
	}
}

func TestReporterSendsOnlyDocumentedFields(t *testing.T) {
	var bodies []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
	}))
	defer srv.Close()
	dir := t.TempDir()
	r := &Reporter{
		DataDir: dir, Client: srv.Client(), Getenv: noEnv, Version: "v1.2.3",
		InContainer: func() bool { return false },
		Config:      func(context.Context) Config { return Config{Enabled: true, Endpoint: srv.URL} },
	}
	for range 2 {
		if err := r.Tick(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if len(bodies) != 1 {
		t.Fatalf("sends = %d, want 1 (second tick is inside the gap)", len(bodies))
	}
	var got map[string]string
	if err := json.Unmarshal([]byte(bodies[0]), &got); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(got))
	for k := range got {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if want := "arch,event,install_method,instance_id,os,version"; strings.Join(keys, ",") != want {
		t.Fatalf("fields = %v, want %s", keys, want)
	}
	id, err := InstanceID(dir)
	if err != nil || got["instance_id"] != id || got["event"] != EventHeartbeat || got["install_method"] != "binary" {
		t.Fatalf("payload = %v, id = %q, err = %v", got, id, err)
	}
}

func TestReporterIgnoresEndpointFailure(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	r := &Reporter{
		DataDir: t.TempDir(), Client: srv.Client(), Getenv: noEnv, Version: "v1.2.3",
		Config: func(context.Context) Config { return Config{Enabled: true, Endpoint: srv.URL} },
	}
	if err := r.Tick(t.Context()); err != nil {
		t.Fatalf("Tick = %v, want nil", err)
	}
}
