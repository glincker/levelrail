package main

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestGenerateSecretValueFormats(t *testing.T) {
	cases := []struct {
		format, prefix string
		size           int
		decode         func(string) ([]byte, error)
	}{
		{"laravel", "base64:", 32, base64.StdEncoding.DecodeString},
		{"hex", "", 64, hex.DecodeString},
		{"base64", "", 48, base64.StdEncoding.DecodeString},
	}
	for _, tc := range cases {
		v, err := generateSecretValue(tc.format)
		if err != nil {
			t.Fatal(err)
		}
		raw, ok := strings.CutPrefix(v, tc.prefix)
		b, err := tc.decode(raw)
		if !ok || err != nil || len(b) != tc.size {
			t.Errorf("%s: wrong shape", tc.format)
		}
	}
	if _, err := generateSecretValue("rsa"); err == nil {
		t.Error("unknown format accepted")
	}
}

func TestSecretsSetGenerateKeepsAnExistingKey(t *testing.T) {
	writes := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method != http.MethodGet:
			writes++
			_, _ = io.WriteString(w, `{}`)
		case strings.HasSuffix(r.URL.Path, "/secrets"):
			_, _ = io.WriteString(w, `[{"key":"APP_KEY"}]`)
		default:
			_, _ = io.WriteString(w, `{"name":"web"}`)
		}
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	code := runAppsSecretsSet("cli", []string{"web", "APP_KEY", "--generate", "laravel", "--api-url", srv.URL}, &stdout, &stderr, func(string) (string, bool) { return "", false }, strings.NewReader(""))
	if code == exitOK || writes != 0 || !strings.Contains(stderr.String(), "--force") {
		t.Fatalf("code=%d writes=%d stderr=%q", code, writes, stderr.String())
	}
	if strings.Contains(stdout.String()+stderr.String(), "base64:") {
		t.Error("the generated value was printed")
	}
}

// The key is saved by someone else after the first check: the server refuses and nothing retries or overwrites.
func TestSecretsSetGenerateIsCreateOnly(t *testing.T) {
	for _, tc := range []struct {
		name    string
		extra   []string
		refused bool
	}{
		{"new key", nil, false},
		{"taken in between", nil, true},
		{"taken in between, build time", []string{"--build-time"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var bodies []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method != http.MethodGet:
					b, _ := io.ReadAll(r.Body)
					bodies = append(bodies, r.Method+" "+r.URL.Path+" "+string(b))
					if tc.refused {
						w.WriteHeader(http.StatusConflict)
						_, _ = io.WriteString(w, `{"error":"this key already has a value","code":"secret_exists"}`)
						return
					}
					w.WriteHeader(http.StatusNoContent)
				case strings.HasSuffix(r.URL.Path, "/secrets"):
					_, _ = io.WriteString(w, `[]`)
				default:
					_, _ = io.WriteString(w, `{"name":"web"}`)
				}
			}))
			defer srv.Close()
			args := append([]string{"web", "APP_KEY", "--generate", "laravel", "--api-url", srv.URL}, tc.extra...)
			var stdout, stderr bytes.Buffer
			code := runAppsSecretsSet("cli", args, &stdout, &stderr, func(string) (string, bool) { return "", false }, strings.NewReader(""))
			if len(bodies) != 1 || !strings.HasPrefix(bodies[0], "PUT ") || !strings.Contains(bodies[0], `"only_if_absent":true`) {
				t.Fatalf("want one create-only write, got %d", len(bodies))
			}
			if tc.refused != (code != exitOK) || tc.refused != strings.Contains(stderr.String(), "not replaced") {
				t.Errorf("code=%d stderr=%q", code, stderr.String())
			}
			if strings.Contains(stdout.String()+stderr.String(), "base64:") {
				t.Error("the generated value was printed")
			}
		})
	}
}

func TestChangedPlanKeysSeesVaultReferences(t *testing.T) {
	ref := func(path string) apiclient.AppResource {
		return apiclient.AppResource{VaultEnv: map[string]apiclient.AppVaultEnvRef{"K": {Path: path, Key: "k"}}}
	}
	for _, tc := range []struct {
		name          string
		before, after apiclient.AppResource
		want          int
	}{
		{"added", apiclient.AppResource{}, ref("a"), 1},
		{"removed", ref("a"), apiclient.AppResource{}, 1},
		{"moved", ref("a"), ref("b"), 1},
		{"same", ref("a"), ref("a"), 0},
	} {
		if got := changedPlanKeys(tc.before, tc.after, []string{"K"}); len(got) != tc.want {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
}

func TestChangedPlanKeysSeesDatabaseValues(t *testing.T) {
	env := func(db string) apiclient.AppResource {
		return apiclient.AppResource{DatabaseEnv: map[string]apiclient.AppDatabaseEnvRef{"K": {Database: db, Field: "url"}}}
	}
	attached := func(db, envVar string) apiclient.AppResource {
		return apiclient.AppResource{DatabaseAttachment: &apiclient.AppDatabaseResource{DatabaseName: db, EnvVar: envVar, Field: "url"}}
	}
	for _, tc := range []struct {
		name          string
		before, after apiclient.AppResource
		want          int
	}{
		{"connection added", apiclient.AppResource{}, env("a"), 1},
		{"connection removed", env("a"), apiclient.AppResource{}, 1},
		{"connection moved", env("a"), env("b"), 1},
		{"connection same", env("a"), env("a"), 0},
		{"attachment added", apiclient.AppResource{}, attached("a", "K"), 1},
		{"attachment removed", attached("a", "K"), apiclient.AppResource{}, 1},
		{"attachment moved", attached("a", "K"), attached("b", "K"), 1},
		{"attachment same", attached("a", "K"), attached("a", "K"), 0},
		{"attachment on another key", apiclient.AppResource{}, attached("a", "OTHER"), 0},
	} {
		if got := changedPlanKeys(tc.before, tc.after, []string{"K"}); len(got) != tc.want {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
}
