package k8sconn

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	aksTestTenant = "11111111-2222-3333-4444-555555555555"
	aksTestClient = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
)

// The secret is unique per test, so cached tokens never leak between tests.
func aksTestCreds(t *testing.T) AKSCredentials {
	t.Helper()
	return AKSCredentials{TenantID: aksTestTenant, ClientID: aksTestClient, Secret: "s3cret~" + t.Name()}
}

func setAKSLogin(t *testing.T, u string) {
	t.Helper()
	old := aksLoginBase
	aksLoginBase = u
	t.Cleanup(func() { aksLoginBase = old })
}

func TestAKSMintRequestAndCache(t *testing.T) {
	c := aksTestCreds(t)
	var calls atomic.Int32
	var gotPath, gotCT string
	var form map[string][]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = r.ParseForm()
		gotPath, gotCT, form = r.URL.Path, r.Header.Get("Content-Type"), r.PostForm
		_, _ = w.Write([]byte(`{"access_token":"eyJ.fake","expires_in":3599,"token_type":"Bearer"}`))
	}))
	defer srv.Close()
	setAKSLogin(t, srv.URL)
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	tok, err := AKSTokenCached(context.Background(), c, now, time.Second, 1<<20)
	if err != nil || tok != "eyJ.fake" {
		t.Fatalf("token = %q err = %v", tok, err)
	}
	if gotPath != "/"+aksTestTenant+"/oauth2/v2.0/token" || gotCT != "application/x-www-form-urlencoded" {
		t.Fatalf("path = %q ct = %q", gotPath, gotCT)
	}
	want := map[string]string{
		"grant_type": "client_credentials", "client_id": aksTestClient,
		"client_secret": c.Secret, "scope": aksServerAppScope,
	}
	for k, v := range want {
		if len(form[k]) != 1 || form[k][0] != v {
			t.Fatalf("form[%s] = %v", k, form[k])
		}
	}
	if _, err := AKSTokenCached(context.Background(), c, now.Add(58*time.Minute), time.Second, 1<<20); err != nil || calls.Load() != 1 {
		t.Fatalf("expected cache hit, calls = %d err = %v", calls.Load(), err)
	}
	if _, err := AKSTokenCached(context.Background(), c, now.Add(59*time.Minute+time.Second), time.Second, 1<<20); err != nil || calls.Load() != 2 {
		t.Fatalf("expected a new mint, calls = %d err = %v", calls.Load(), err)
	}
	AKSForget(c)
	if _, err := AKSTokenCached(context.Background(), c, now.Add(59*time.Minute+2*time.Second), time.Second, 1<<20); err != nil || calls.Load() != 3 {
		t.Fatalf("forget should drop the cache, calls = %d", calls.Load())
	}
}

func TestAKSValidateTenantAndFields(t *testing.T) {
	ok := []string{aksTestTenant, "contoso.onmicrosoft.com", "Contoso.com"}
	bad := []string{"", "../x", "a/b", "evil.com/../x", "login.evil.com?x=1", "a b.com", "-a.com", "a..com", "t@x.com", "1111", "contoso", aksTestTenant + "/x"}
	for _, tn := range ok {
		c := aksTestCreds(t)
		c.TenantID = tn
		if err := c.Validate(); err != nil {
			t.Errorf("tenant %q refused: %v", tn, err)
		}
	}
	for _, tn := range bad {
		c := aksTestCreds(t)
		c.TenantID = tn
		if err := c.Validate(); err == nil {
			t.Errorf("tenant %q accepted", tn)
		}
	}
	c := aksTestCreds(t)
	c.ClientID = "not-a-guid"
	if err := c.Validate(); err == nil {
		t.Error("bad client id accepted")
	}
	c = aksTestCreds(t)
	c.Secret = "line\nbreak"
	if err := c.Validate(); err == nil || strings.Contains(err.Error(), "line") {
		t.Errorf("control char secret: %v", err)
	}
	c.Secret = strings.Repeat("a", aksSecretMaxLen+1)
	if err := c.Validate(); err == nil {
		t.Error("oversized secret accepted")
	}
	// A bad tenant never reaches the network.
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer srv.Close()
	setAKSLogin(t, srv.URL)
	c = aksTestCreds(t)
	c.TenantID = "../evil"
	if _, _, err := aksMint(context.Background(), c, time.Second, 1<<20); err == nil || calls.Load() != 0 {
		t.Fatalf("bad tenant minted, calls = %d err = %v", calls.Load(), err)
	}
}

func TestAKSMintRefusesRedirectBadStatusAndBigBody(t *testing.T) {
	c := aksTestCreds(t)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"stolen","expires_in":3600}`))
	}))
	defer target.Close()
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer redir.Close()
	setAKSLogin(t, redir.URL)
	if _, _, err := aksMint(context.Background(), c, time.Second, 1<<20); err == nil {
		t.Fatal("a redirect must not be followed")
	}
	deny := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "secret-detail "+c.Secret, http.StatusUnauthorized)
	}))
	defer deny.Close()
	setAKSLogin(t, deny.URL)
	_, _, err := aksMint(context.Background(), c, time.Second, 1<<20)
	if err == nil || strings.Contains(err.Error(), "secret-detail") || strings.Contains(err.Error(), c.Secret) {
		t.Fatalf("error = %v", err)
	}
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"` + strings.Repeat("a", 5000) + `","expires_in":3600}`))
	}))
	defer big.Close()
	setAKSLogin(t, big.URL)
	if _, _, err := aksMint(context.Background(), c, time.Second, 100); err == nil {
		t.Fatal("an oversized response must be refused")
	}
	for _, body := range []string{`{"access_token":"","expires_in":3600}`, `{"access_token":"t","expires_in":0}`, `{"access_token":"t"}`, `nope`} {
		bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
		setAKSLogin(t, bad.URL)
		if _, _, err := aksMint(context.Background(), c, time.Second, 1<<20); err == nil {
			t.Errorf("malformed body %q accepted", body)
		}
		bad.Close()
	}
}

func TestAKSHostAllowed(t *testing.T) {
	for server, want := range map[string]bool{
		"https://x-abc.hcp.westeurope.azmk8s.io": true,
		"https://x.privatelink.eu.azmk8s.io":     true,
		"https://x.hcp.usgovvirginia.azmk8s.us":  true,
		"https://x.hcp.china.chinacloudapi.cn":   true,
		"https://1.2.3.4":                        false,
		"https://evil.example.com":               false,
		"https://azmk8s.io.evil.com":             false,
		"http://x.azmk8s.io":                     false,
	} {
		if got := AKSHostAllowed(server); got != want {
			t.Errorf("%s = %v", server, got)
		}
	}
}

func TestAKSMintCoalescesClampsAndBacksOff(t *testing.T) {
	c := aksTestCreds(t)
	var calls atomic.Int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		<-release
		_, _ = w.Write([]byte(`{"access_token":"t","expires_in":99999999999999999}`))
	}))
	defer srv.Close()
	setAKSLogin(t, srv.URL)
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = AKSTokenCached(context.Background(), c, now, 5*time.Second, 1<<20)
		}()
	}
	time.Sleep(200 * time.Millisecond)
	close(release)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
	if _, err := AKSTokenCached(context.Background(), c, now.Add(61*time.Minute), time.Second, 1<<20); err != nil || calls.Load() != 2 {
		t.Fatalf("clamp: calls = %d err = %v", calls.Load(), err)
	}
	AKSForget(c)
	fail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		http.Error(w, "no", http.StatusInternalServerError)
	}))
	defer fail.Close()
	setAKSLogin(t, fail.URL)
	base := calls.Load()
	_, _ = AKSTokenCached(context.Background(), c, now, time.Second, 1<<20)
	_, err := AKSTokenCached(context.Background(), c, now.Add(time.Second), time.Second, 1<<20)
	if err == nil || calls.Load() != base+1 {
		t.Fatalf("backoff: calls = %d err = %v", calls.Load()-base, err)
	}
	_, _ = AKSTokenCached(context.Background(), c, now.Add(AKSFailureBackoff+time.Second), time.Second, 1<<20)
	if calls.Load() != base+2 {
		t.Fatal("should retry after the backoff")
	}
}

func TestAKSForgetBlocksInFlightRecache(t *testing.T) {
	c := aksTestCreds(t)
	in := make(chan struct{})
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(in)
		<-release
		_, _ = w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
	}))
	defer srv.Close()
	setAKSLogin(t, srv.URL)
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	done := make(chan struct{})
	go func() {
		_, _ = AKSTokenCached(context.Background(), c, now, 5*time.Second, 1<<20)
		close(done)
	}()
	<-in
	AKSForget(c)
	close(release)
	<-done
	aksCacheMu.Lock()
	_, cached := aksCache[aksCacheKey(c)]
	aksCacheMu.Unlock()
	if cached {
		t.Fatal("a forgotten identity must not be re-cached")
	}
}
