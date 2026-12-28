package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func namesEnv(extra map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := extra[k]
		return v, ok
	}
}

func isolateHome(t *testing.T) {
	t.Helper()
	setTestHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
}

// stubSpawn replaces the refresh seam and returns the kinds it was asked to refresh.
func stubSpawn(t *testing.T) *[]string {
	t.Helper()
	var calls []string
	old := spawnNamesRefresh
	spawnNamesRefresh = func(_, kind string) { calls = append(calls, kind) }
	t.Cleanup(func() { spawnNamesRefresh = old })
	return &calls
}

func TestCompleteNames_AnswersFromCacheWithoutNetwork(t *testing.T) {
	isolateHome(t)
	calls := stubSpawn(t)
	env := namesEnv(map[string]string{"APP_API_URL": "http://127.0.0.1:1"})
	now := time.Now()
	recordSuggestNames("lr", suggestKey("lr", "default", env), kindNodes, []string{"n2", "n1"}, now)

	var out bytes.Buffer
	if code := runHiddenComplete("lr", []string{"nodes", "get", "n"}, &out, env); code != exitOK {
		t.Fatalf("code = %d", code)
	}
	if out.String() != "n1\nn2\n" {
		t.Errorf("out = %q", out.String())
	}
	if len(*calls) != 0 {
		t.Errorf("a fresh cache must not refresh, got %v", *calls)
	}
}

func TestCompleteNames_StaleCacheRefreshesInBackground(t *testing.T) {
	isolateHome(t)
	calls := stubSpawn(t)
	env := namesEnv(nil)
	now := time.Now()
	key := suggestKey("lr", "default", env)
	recordSuggestNames("lr", key, kindApps, []string{"web"}, now.Add(-time.Hour))

	if got := cachedNames("lr", kindApps, env, now); !reflect.DeepEqual(got, []string{"web"}) {
		t.Fatalf("stale cache must still answer, got %v", got)
	}
	if !reflect.DeepEqual(*calls, []string{kindApps}) {
		t.Fatalf("refresh calls = %v", *calls)
	}
	// A refresh already tried moments ago is not started again.
	cachedNames("lr", kindApps, env, now.Add(time.Second))
	if len(*calls) != 1 {
		t.Errorf("repeat Tab must not respawn, got %v", *calls)
	}
	// A missing cache answers nothing and still asks for a refresh.
	if got := cachedNames("lr", kindDomains, env, now); len(got) != 0 || len(*calls) != 2 {
		t.Errorf("missing cache: got %v calls %v", got, *calls)
	}
	// Off switches stop the refresh only.
	for name, e := range map[string]map[string]string{"ci": {"CI": "1"}, "off": {envNoCompletionRefresh: "1"}} {
		before := len(*calls)
		if got := cachedNames("lr", kindApps, namesEnv(e), now.Add(time.Hour)); !reflect.DeepEqual(got, []string{"web"}) || len(*calls) != before {
			t.Errorf("%s: got %v calls %v", name, got, *calls)
		}
	}
}

func TestCompleteNames_CacheKeyedByProfileAndServer(t *testing.T) {
	isolateHome(t)
	stubSpawn(t)
	a := namesEnv(map[string]string{"APP_API_URL": "https://a.example", "APP_PROFILE": "prod"})
	recordSuggestNames("lr", suggestKey("lr", "prod", a), kindApps, []string{"alpha"}, time.Now())

	otherServer := namesEnv(map[string]string{"APP_API_URL": "https://b.example", "APP_PROFILE": "prod"})
	otherProfile := namesEnv(map[string]string{"APP_API_URL": "https://a.example", "APP_PROFILE": "stage"})
	if got := cachedNames("lr", kindApps, otherServer, time.Now()); len(got) != 0 {
		t.Errorf("other server saw %v", got)
	}
	if got := cachedNames("lr", kindApps, otherProfile, time.Now()); len(got) != 0 {
		t.Errorf("other profile saw %v", got)
	}
	if got := cachedNames("lr", kindApps, a, time.Now()); !reflect.DeepEqual(got, []string{"alpha"}) {
		t.Errorf("same context got %v", got)
	}
}

func TestCompleteNames_HostileNamesSanitized(t *testing.T) {
	env := namesEnv(nil)
	got := sanitizeNames([]string{"ok", "bad\x1b[31m", "two words", "new\nline", "", strings.Repeat("a", 400), "tab\there", "fine-2"}, env)
	if want := []string{"ok", "fine-2"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	// A cache file written by hand with escapes is cleaned on the way out too.
	isolateHome(t)
	stubSpawn(t)
	recordSuggestNames("lr", suggestKey("lr", "default", env), kindApps, []string{"web", "evil\x1b]0;x\x07"}, time.Now())
	var out bytes.Buffer
	runHiddenComplete("lr", []string{"logs", ""}, &out, env)
	if out.String() != "web\n" {
		t.Errorf("out = %q", out.String())
	}
}

func TestCompleteNames_OfflineIsSilent(t *testing.T) {
	isolateHome(t)
	stubSpawn(t)
	denied := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer denied.Close()
	for name, url := range map[string]string{"401": denied.URL, "offline": "http://127.0.0.1:1"} {
		env := namesEnv(map[string]string{"APP_API_URL": url, "APP_API_TOKEN": "t"})
		var out bytes.Buffer
		if code := runHiddenComplete("lr", []string{refreshArg, kindApps}, &out, env); code != exitOK || out.Len() != 0 {
			t.Errorf("%s refresh: code=%d out=%q", name, code, out.String())
		}
		if code := runHiddenComplete("lr", []string{"logs", ""}, &out, env); code != exitOK || out.Len() != 0 {
			t.Errorf("%s tab: code=%d out=%q", name, code, out.String())
		}
	}
}

func TestCompleteNames_RefreshWritesPrivateNamesOnly(t *testing.T) {
	isolateHome(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"secret-id","name":"web","token":"s3cr3t"},{"id":"x","name":"bad\u001b[0m"}]`))
	}))
	defer srv.Close()
	env := namesEnv(map[string]string{"APP_API_URL": srv.URL, "APP_API_TOKEN": "t"})
	refreshNames("lr", kindApps, env, time.Now())

	dir, _ := configDir("lr")
	path := filepath.Join(dir, suggestNamesFile)
	raw, err := os.ReadFile(path) //nolint:gosec // test reads its own temp config dir
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "secret-id") || strings.Contains(string(raw), "s3cr3t") || !strings.Contains(string(raw), `"web"`) {
		t.Errorf("cache = %s", raw)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", st.Mode().Perm())
	}
}

func TestCompleteNames_VerbTableCoversKinds(t *testing.T) {
	allowed := map[string]bool{kindApps: true, kindNodes: true, kindDomains: true, kindDatabases: true, kindEnvs: true}
	seen := map[string]bool{}
	for verb, kind := range completeVerbKinds {
		if !allowed[kind] {
			t.Errorf("verb %q maps to kind %q", verb, kind)
		}
		// A verb the command tree does not know can never be reached by the cursor logic.
		if got, _ := completionKindFor(append(strings.Fields(verb), "")); got != kind {
			t.Errorf("verb %q resolves to %q, want %q", verb, got, kind)
		}
		seen[kind] = true
	}
	for k := range allowed {
		if !seen[k] {
			t.Errorf("no verb takes kind %q", k)
		}
	}
	if kind, _ := completionKindFor([]string{"domains", "check", "ex"}); kind != kindDomains {
		t.Errorf("domains remove = %q", kind)
	}
	if kind, _ := completionKindFor([]string{"environments", "delete", ""}); kind != kindEnvs {
		t.Errorf("environments delete = %q", kind)
	}
}
