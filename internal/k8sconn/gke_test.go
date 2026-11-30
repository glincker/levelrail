package k8sconn

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func gkeTestKey(t *testing.T) (GKECredentials, *rsa.PrivateKey) {
	t.Helper()
	rk, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(rk)
	if err != nil {
		t.Fatal(err)
	}
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	return GKECredentials{ClientEmail: "lr@proj.iam.gserviceaccount.com", PrivateKey: pemKey, KeyID: "kid1"}, rk
}

func setGKEEndpoint(t *testing.T, u string) {
	t.Helper()
	old := gkeEndpoint
	gkeEndpoint = u
	t.Cleanup(func() { gkeEndpoint = old })
}

func TestGKEAssertionAndExchange(t *testing.T) {
	c, rk := gkeTestKey(t)
	var calls atomic.Int32
	var assertion string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != gkeGrantType {
			http.Error(w, "bad grant", 400)
			return
		}
		assertion = r.Form.Get("assertion")
		_, _ = w.Write([]byte(`{"access_token":"ya29.fake","expires_in":3600,"token_type":"Bearer"}`))
	}))
	defer srv.Close()
	setGKEEndpoint(t, srv.URL)
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	tok, err := GKETokenCached(context.Background(), c, now, time.Second, 1<<20)
	if err != nil || tok != "ya29.fake" {
		t.Fatalf("token = %q err = %v", tok, err)
	}
	parts := strings.Split(assertion, ".")
	if len(parts) != 3 {
		t.Fatalf("assertion = %q", assertion)
	}
	dec := func(s string) map[string]any {
		b, err := base64.RawURLEncoding.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]any{}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	hdr, cl := dec(parts[0]), dec(parts[1])
	if hdr["alg"] != "RS256" || hdr["typ"] != "JWT" || hdr["kid"] != "kid1" {
		t.Fatalf("header = %v", hdr)
	}
	iat, exp := int64(cl["iat"].(float64)), int64(cl["exp"].(float64))
	if cl["iss"] != c.ClientEmail || cl["scope"] != gkeScope || cl["aud"] != gkeTokenURI || iat != now.Add(-30*time.Second).Unix() || exp-iat != 3600 || exp > now.Add(time.Hour).Unix() {
		t.Fatalf("claims = %v", cl)
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&rk.PublicKey, crypto.SHA256, sum[:], sig); err != nil {
		t.Fatalf("signature: %v", err)
	}
	// Cached until 60s before expiry.
	if _, err := GKETokenCached(context.Background(), c, now.Add(58*time.Minute), time.Second, 1<<20); err != nil || calls.Load() != 1 {
		t.Fatalf("expected cache hit, calls = %d err = %v", calls.Load(), err)
	}
	if _, err := GKETokenCached(context.Background(), c, now.Add(59*time.Minute+time.Second), time.Second, 1<<20); err != nil || calls.Load() != 2 {
		t.Fatalf("expected a new mint, calls = %d err = %v", calls.Load(), err)
	}
	GKEForget(c)
	if _, err := GKETokenCached(context.Background(), c, now.Add(59*time.Minute+2*time.Second), time.Second, 1<<20); err != nil || calls.Load() != 3 {
		t.Fatalf("forget should drop the cache, calls = %d", calls.Load())
	}
}

func TestGKEExchangeRefusesRedirectAndBadStatus(t *testing.T) {
	c, _ := gkeTestKey(t)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"stolen","expires_in":3600}`))
	}))
	defer target.Close()
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer redir.Close()
	setGKEEndpoint(t, redir.URL)
	if _, _, err := gkeMint(context.Background(), c, time.Now(), time.Second, 1<<20); err == nil {
		t.Fatal("a redirect must not be followed")
	}
	deny := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "secret-detail "+c.PrivateKey, http.StatusUnauthorized)
	}))
	defer deny.Close()
	setGKEEndpoint(t, deny.URL)
	_, _, err := gkeMint(context.Background(), c, time.Now(), time.Second, 1<<20)
	if err == nil || strings.Contains(err.Error(), "secret-detail") || strings.Contains(err.Error(), "PRIVATE") {
		t.Fatalf("error = %v", err)
	}
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"` + strings.Repeat("a", 5000) + `","expires_in":3600}`))
	}))
	defer big.Close()
	setGKEEndpoint(t, big.URL)
	if _, _, err := gkeMint(context.Background(), c, time.Now(), time.Second, 100); err == nil {
		t.Fatal("an oversized response must be refused")
	}
}

func TestParseGKEKeyPinsTokenURIAndNeverEchoes(t *testing.T) {
	c, _ := gkeTestKey(t)
	mk := func(uri string) string {
		b, _ := json.Marshal(map[string]string{
			"type": "service_account", "client_email": c.ClientEmail, "private_key": c.PrivateKey,
			"private_key_id": "kid1", "token_uri": uri,
		})
		return string(b)
	}
	got, err := ParseGKEKey(mk(gkeTokenURI))
	if err != nil || got.ClientEmail != c.ClientEmail {
		t.Fatalf("parse = %v", err)
	}
	for _, uri := range []string{"https://evil.example/token", "http://oauth2.googleapis.com/token", ""} {
		_, err := ParseGKEKey(mk(uri))
		if err == nil || strings.Contains(err.Error(), "evil.example") || strings.Contains(err.Error(), "PRIVATE") {
			t.Fatalf("token_uri %q: err = %v", uri, err)
		}
	}
	if _, err := ParseGKEKey(`{"client_email":"x","private_key":"nope","token_uri":"` + gkeTokenURI + `"}`); err == nil {
		t.Fatal("bad key must be refused")
	}
	if kj, err := got.KeyJSON(); err != nil || strings.Contains(kj, "client_id") {
		t.Fatalf("key json = %v", err)
	}
}

func TestGKEHostAllowed(t *testing.T) {
	for server, want := range map[string]bool{
		"https://1.2.3.4":                  true,
		"https://abc.us-central1.gke.goog": true,
		"https://evil.example.com":         false,
		"https://gke.goog.evil.com":        false,
		"http://1.2.3.4":                   false,
	} {
		if got := GKEHostAllowed(server); got != want {
			t.Errorf("%s = %v", server, got)
		}
	}
}

func TestGKEMintCoalescesAndBacksOff(t *testing.T) {
	c, _ := gkeTestKey(t)
	var calls atomic.Int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		<-release
		_, _ = w.Write([]byte(`{"access_token":"t","expires_in":99999999999999999}`))
	}))
	defer srv.Close()
	setGKEEndpoint(t, srv.URL)
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = GKETokenCached(context.Background(), c, now, 5*time.Second, 1<<20)
		}()
	}
	time.Sleep(200 * time.Millisecond)
	close(release)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
	// A huge expires_in is clamped to an hour: expired 61 minutes later.
	if _, err := GKETokenCached(context.Background(), c, now.Add(61*time.Minute), time.Second, 1<<20); err != nil || calls.Load() != 2 {
		t.Fatalf("clamp: calls = %d err = %v", calls.Load(), err)
	}
	GKEForget(c)
	fail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		http.Error(w, "no", http.StatusInternalServerError)
	}))
	defer fail.Close()
	setGKEEndpoint(t, fail.URL)
	base := calls.Load()
	_, _ = GKETokenCached(context.Background(), c, now, time.Second, 1<<20)
	_, err := GKETokenCached(context.Background(), c, now.Add(time.Second), time.Second, 1<<20)
	if err == nil || calls.Load() != base+1 {
		t.Fatalf("backoff: calls = %d err = %v", calls.Load()-base, err)
	}
	_, _ = GKETokenCached(context.Background(), c, now.Add(GKEFailureBackoff+time.Second), time.Second, 1<<20)
	if calls.Load() != base+2 {
		t.Fatal("should retry after the backoff")
	}
}

func TestGKEForgetBlocksInFlightRecache(t *testing.T) {
	c, _ := gkeTestKey(t)
	in := make(chan struct{})
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(in)
		<-release
		_, _ = w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
	}))
	defer srv.Close()
	setGKEEndpoint(t, srv.URL)
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	done := make(chan struct{})
	go func() {
		_, _ = GKETokenCached(context.Background(), c, now, 5*time.Second, 1<<20)
		close(done)
	}()
	<-in
	GKEForget(c)
	close(release)
	<-done
	gkeCacheMu.Lock()
	_, cached := gkeCache[gkeCacheKey(c)]
	gkeCacheMu.Unlock()
	if cached {
		t.Fatal("a forgotten identity must not be re-cached")
	}
}

func TestGKERefusesOversizedRSAKey(t *testing.T) {
	rk, err := rsa.GenerateKey(rand.Reader, 4104)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(rk)
	c := GKECredentials{ClientEmail: "a@b.c", PrivateKey: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))}
	if err := c.Validate(); err == nil {
		t.Fatal("an over 4096 bit key must be refused")
	}
}
