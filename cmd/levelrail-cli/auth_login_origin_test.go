package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPasswordLogin_DoesNotFollowARedirectElsewhere(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"username":"admin"}`))
	}))
	defer other.Close()
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect) //nolint:gosec // test server, fixed target
	}))
	defer front.Close()
	c, err := newAuthSessionClient(front.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Login(context.Background(), "admin", "pw"); err == nil {
		t.Error("login followed the redirect")
	}
	if hits.Load() != 0 {
		t.Fatalf("other address got %d requests, want 0", hits.Load())
	}
}

func TestLogin_StopsBeforeThePasswordWhenTheIdentityIsUnusable(t *testing.T) {
	other := newReuseServer(t, "live-token")
	identities := map[string]http.HandlerFunc{
		"line break in name": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"instance_id":"inst-1","name":"a\n[work]\nAPP_API_URL=http://b","fingerprint":"fp-1"}`))
		},
		"redirect elsewhere": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.srv.URL+r.URL.Path, http.StatusFound) //nolint:gosec // test server, fixed target
		},
	}
	for name, identity := range identities {
		t.Run(name, func(t *testing.T) {
			setTestHome(t, t.TempDir())
			var rest atomic.Int32
			mux := http.NewServeMux()
			mux.HandleFunc("GET /api/v1/instance", identity)
			mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
				rest.Add(1)
				w.WriteHeader(http.StatusNotFound)
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()
			if code, _, e := runLoginCmd(t, "lr-test-identity", "--api-url", srv.URL); code == exitOK || !strings.Contains(e, "server identity") {
				t.Errorf("exit %d err %q, want the identity refusal", code, e)
			}
			if rest.Load() != 0 {
				t.Errorf("server got %d requests after the identity check, want 0", rest.Load())
			}
		})
	}
}

func TestLogin_EnvTokenIsNotReusedForATypedAddress(t *testing.T) {
	for _, c := range []struct{ name, flag string }{{envAPIToken, "--api-url"}, {envLevelrailToken, "--api-url"}, {envAPIToken, ""}} {
		t.Run(c.name+" "+c.flag, func(t *testing.T) {
			setTestHome(t, t.TempDir())
			var withEnvToken atomic.Int32
			rs := newReuseServer(t, "fresh-token")
			inner := rs.srv.Config.Handler
			rs.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") == "Bearer env-token" {
					withEnvToken.Add(1)
				}
				inner.ServeHTTP(w, r)
			})
			args := []string{"auth", "login", "--username", "admin", "--password", "pw"}
			if c.flag != "" {
				args = append(args, c.flag)
			}
			args = append(args, rs.srv.URL)
			var out, errb strings.Builder
			if code := run("lr-test-env-typed", args, &out, &errb, envOf(map[string]string{c.name: "env-token"})); code != exitOK {
				t.Fatalf("exit %d: %s", code, errb.String())
			}
			if withEnvToken.Load() != 0 || rs.logins.Load() != 1 {
				t.Errorf("env token sent %d times, logins %d, want 0 and 1", withEnvToken.Load(), rs.logins.Load())
			}
		})
	}
}

func TestLogin_EnvTokenIsReusedForTheEnvAddress(t *testing.T) {
	setTestHome(t, t.TempDir())
	rs := newReuseServer(t, "env-token")
	var out, errb strings.Builder
	env := envOf(map[string]string{envAPIToken: "env-token", envAPIURL: rs.srv.URL})
	if code := run("lr-test-env-pair", []string{"auth", "login"}, &out, &errb, env); code != exitOK || !strings.Contains(out.String(), "already signed in") {
		t.Fatalf("exit %d out %q err %q, want a reuse", code, out.String(), errb.String())
	}
	if rs.logins.Load() != 0 {
		t.Errorf("logins = %d, want 0", rs.logins.Load())
	}
}
