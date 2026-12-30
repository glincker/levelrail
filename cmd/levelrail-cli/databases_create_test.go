package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestPlanDatabaseCreate(t *testing.T) {
	tests := []struct {
		name    string
		flags   createDatabaseFlags
		wantErr string // substring; empty means no error
		want    databaseResource
	}{
		{
			name:    "missing everything",
			flags:   createDatabaseFlags{},
			wantErr: "--name, --engine",
		},
		{
			name:    "missing name",
			flags:   createDatabaseFlags{engine: "postgres", version: "16"},
			wantErr: "--name",
		},
		{
			name:    "missing engine",
			flags:   createDatabaseFlags{name: "main", version: "16"},
			wantErr: "--engine",
		},
		{
			name:  "version omitted is resolved by the control plane",
			flags: createDatabaseFlags{name: "main", engine: "postgres"},
			want:  databaseResource{Name: "main", Engine: "postgres"},
		},
		{
			name:  "search engine accepts latest for server side resolution",
			flags: createDatabaseFlags{name: "search", engine: "meilisearch", version: "latest"},
			want:  databaseResource{Name: "search", Engine: "meilisearch", Version: "latest"},
		},
		{
			name:    "unsupported engine",
			flags:   createDatabaseFlags{name: "main", engine: "cassandra", version: "5"},
			wantErr: "--engine must be one of",
		},
		{
			name:    "qdrant tag needs its v prefix",
			flags:   createDatabaseFlags{name: "vec", engine: "qdrant", version: "1.19"},
			wantErr: "pinned release tag",
		},
		{
			name:    "typesense tag has no v prefix",
			flags:   createDatabaseFlags{name: "ts", engine: "typesense", version: "v30.2"},
			wantErr: "pinned release tag",
		},
		{
			name:  "node-id omitted leaves NodeID unset",
			flags: createDatabaseFlags{name: "main", engine: "postgres", version: "16"},
			want:  databaseResource{Name: "main", Engine: "postgres", Version: "16"},
		},
		{
			name:  "node-id explicitly set applies an override",
			flags: createDatabaseFlags{name: "main", engine: "postgres", version: "16", nodeID: "node_a", nodeIDSet: true},
			want:  databaseResource{Name: "main", Engine: "postgres", Version: "16", NodeID: "node_a"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := planDatabaseCreate(tt.flags)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("planDatabaseCreate() error = nil, want substring %q", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("error = %q, want substring %q", err.Error(), tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("planDatabaseCreate() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("planDatabaseCreate() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// Table of (name, engine, version) tuples covering every supported engine's happy path.
func TestPlanDatabaseCreate_ValidEngines(t *testing.T) {
	cases := [][3]string{
		{"main", "postgres", "16"},
		{"cache", "redis", "7"},
		{"orders", "mysql", "8"},
		{"events", "mongodb", "7"},
		{"orders", "mariadb", "11"},
		{"cache", "keydb", "latest"},
		{"hotcache", "dragonfly", "v1.27.1"},
		{"cache", "valkey", "8"},
		{"search", "meilisearch", "v1.55"},
		{"vectors", "qdrant", "v1.19.2"},
		{"catalog", "typesense", "30.2"},
		{"sessions", "memcached", "1.6"},
		{"geo", "postgres", "17-postgis"},
		{"metrics", "postgres", "17-timescaledb"},
		{"analytics", "clickhouse", "24.8"},
	}

	for _, c := range cases {
		name, engine, version := c[0], c[1], c[2]
		t.Run("valid "+engine, func(t *testing.T) {
			got, err := planDatabaseCreate(createDatabaseFlags{name: name, engine: engine, version: version})
			if err != nil {
				t.Fatalf("planDatabaseCreate() error = %v", err)
			}
			want := databaseResource{Name: name, Engine: engine, Version: version}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("planDatabaseCreate() = %+v, want %+v", got, want)
			}
		})
	}
}

func TestPlanDatabaseCreate_ExistingVolume(t *testing.T) {
	tests := []struct {
		choice  string
		wantErr bool
	}{{"", false}, {"reuse", false}, {"discard", false}, {"maybe", true}}
	for _, tt := range tests {
		plan, err := planDatabaseCreate(createDatabaseFlags{name: "main", engine: "postgres", version: "16", existingVolume: tt.choice})
		if (err != nil) != tt.wantErr {
			t.Fatalf("choice %q: err = %v, wantErr %v", tt.choice, err, tt.wantErr)
		}
		if err == nil && plan.ExistingVolume != tt.choice {
			t.Errorf("choice %q: ExistingVolume = %q", tt.choice, plan.ExistingVolume)
		}
	}
}

func TestRunDatabasesCreate_PositionalName(t *testing.T) {
	var sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			sent = string(body)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"name":"pg","engine":"postgres"}`)
	}))
	defer srv.Close()
	tests := []struct {
		name string
		args []string
		ok   bool
	}{
		{"positional before flags", []string{"pg", "--engine", "postgres"}, true},
		{"positional after flags", []string{"--engine", "postgres", "pg"}, true},
		{"same name twice", []string{"pg", "--name", "pg", "--engine", "postgres"}, true},
		{"conflicting names", []string{"pg", "--name", "other", "--engine", "postgres"}, false},
		{"two positionals", []string{"pg", "extra", "--engine", "postgres"}, false},
		{"positional with wizard", []string{"pg", "--interactive"}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sent = ""
			var stdout, stderr bytes.Buffer
			args := append([]string{"--api-url", srv.URL, "--no-wait"}, tc.args...)
			got := runDatabasesCreate("levelrail-cli-test", args, &stdout, &stderr, envMap(), strings.NewReader(""))
			if tc.ok && (got != exitOK || !strings.Contains(sent, `"name":"pg"`)) {
				t.Fatalf("exit = %d sent = %q stderr = %q, want pg created", got, sent, stderr.String())
			}
			if !tc.ok && (got != exitValidation || sent != "") {
				t.Fatalf("exit = %d sent = %q, want a refusal", got, sent)
			}
		})
	}
}

func TestPlanDatabaseCreateCacheAccess(t *testing.T) {
	plan, err := planDatabaseCreate(createDatabaseFlags{name: "c", engine: "redis", version: "7", tls: "optional", auth: "auto"})
	if err != nil || plan.TLS != "optional" || plan.Auth != "auto" {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	for _, f := range []createDatabaseFlags{
		{name: "c", engine: "postgres", version: "16", auth: "auto"},
		{name: "c", engine: "redis", version: "7", tls: "maybe"},
		{name: "c", engine: "redis", version: "7", auth: "yes"},
	} {
		if _, err := planDatabaseCreate(f); err == nil {
			t.Fatalf("%+v: want a validation error", f)
		}
	}
}

func TestRunDatabasesCreate_NextNamesLinkCommand(t *testing.T) {
	tests := []struct {
		name     string
		status   string
		apps     string
		extra    []string
		wantLink string
	}{
		{name: "ready with one app", status: "ready", apps: `[{"name":"web"}]`, wantLink: "databases link pg web --apply"},
		{name: "ready with two apps", status: "ready", apps: `[{"name":"web"},{"name":"api"}]`, wantLink: "databases link pg APP --apply"},
		{name: "failed", status: "failed", apps: `[]`},
		{name: "no wait", status: "ready", apps: `[]`, extra: []string{"--no-wait"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/databases/pg/provision":
					_, _ = io.WriteString(w, `{"status":"`+tc.status+`"}`)
				case "/api/v1/apps":
					_, _ = io.WriteString(w, tc.apps)
				default:
					w.WriteHeader(http.StatusCreated)
					_, _ = io.WriteString(w, `{"name":"pg","engine":"postgres"}`)
				}
			}))
			defer srv.Close()
			args := append([]string{"databases", "create", "--name", "pg", "--engine", "postgres", "--api-url", srv.URL}, tc.extra...)
			var stdout, stderr bytes.Buffer
			run("levelrail-cli-test", args, &stdout, &stderr, envMap())
			got := stderr.String()
			if tc.wantLink == "" && strings.Contains(got, "databases link") {
				t.Errorf("stderr = %q, want no link command", got)
			}
			if !strings.Contains(got, tc.wantLink) {
				t.Errorf("stderr = %q, want %q", got, tc.wantLink)
			}
		})
	}
}
