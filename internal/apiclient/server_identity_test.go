package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFetchInstanceInfo_RefusesUnprintableOrOversizedFields(t *testing.T) {
	good := InstanceInfo{InstanceID: "inst_1", Name: "Zoë's Büro 東京", ShortName: "zoe", Version: "2.0.3", Fingerprint: "ab-cd"}
	cases := map[string]struct {
		edit func(*InstanceInfo)
		ok   bool
	}{
		"plain":              {func(*InstanceInfo) {}, true},
		"longest name":       {func(i *InstanceInfo) { i.Name = strings.Repeat("é", 256) }, true},
		"name too long":      {func(i *InstanceInfo) { i.Name = strings.Repeat("é", 257) }, false},
		"newline in name":    {func(i *InstanceInfo) { i.Name = "Alpha\n[work]\nAPP_API_URL=http://b" }, false},
		"escape in name":     {func(i *InstanceInfo) { i.Name = "Alpha\x1b[2J" }, false},
		"bidi in name":       {func(i *InstanceInfo) { i.Name = "Alpha\u202e" }, false},
		"line separator":     {func(i *InstanceInfo) { i.Name = "Alpha\u2028Beta" }, false},
		"newline in id":      {func(i *InstanceInfo) { i.InstanceID = "inst_1\nx" }, false},
		"newline in print":   {func(i *InstanceInfo) { i.Fingerprint = "ab\rcd" }, false},
		"newline in short":   {func(i *InstanceInfo) { i.ShortName = "a\nb" }, false},
		"newline in version": {func(i *InstanceInfo) { i.Version = "1\n2" }, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			info := good
			c.edit(&info)
			body, err := json.Marshal(info)
			if err != nil {
				t.Fatal(err)
			}
			var hits atomic.Int32
			srv := identityServer(t, string(body), &hits)
			defer srv.Close()
			got, err := FetchInstanceInfo(context.Background(), nil, srv.URL)
			if c.ok && (err != nil || got == nil || *got != info) {
				t.Fatalf("got %+v, %v, want %+v", got, err, info)
			}
			if !c.ok && (err == nil || got != nil) {
				t.Fatalf("got %+v, %v, want a refusal", got, err)
			}
		})
	}
}

func TestWriteCredentialsFile_RefusesLineBreaksAndKeepsTheFile(t *testing.T) {
	setTestHome(t, t.TempDir())
	if err := WriteCredentialsFile("cli", "work", Credentials{APIURL: "https://a", Token: "t"}, noProtect); err != nil {
		t.Fatal(err)
	}
	dir, err := ConfigDir("cli")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, CredentialsFileName)
	before, err := os.ReadFile(path) //nolint:gosec // test path
	if err != nil {
		t.Fatal(err)
	}
	refused := func(t *testing.T, profile string, c Credentials) {
		t.Helper()
		if err := WriteCredentialsFile("cli", profile, c, noProtect); err == nil {
			t.Error("write accepted a line break")
		}
		if after, _ := os.ReadFile(path); string(after) != string(before) { //nolint:gosec // test path
			t.Errorf("file changed to %q", after)
		}
	}
	// Every field is covered, so a new one cannot be added without the check.
	for i := range reflect.TypeFor[Credentials]().NumField() {
		for _, br := range []string{"\n", "\r"} {
			var c Credentials
			reflect.ValueOf(&c).Elem().Field(i).SetString("x" + br + "[work]")
			t.Run(reflect.TypeFor[Credentials]().Field(i).Name, func(t *testing.T) { refused(t, "default", c) })
		}
	}
	t.Run("profile name", func(t *testing.T) { refused(t, "a]\n[work", Credentials{APIURL: "https://b"}) })
}

// redirectingServer answers every path with a redirect to the same path on target.
func redirectingServer(t *testing.T, target string, status int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target+r.URL.Path, status) //nolint:gosec // test server redirecting to another test server
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetchInstanceInfo_RedirectStaysOnTheSameOrigin(t *testing.T) {
	var hits atomic.Int32
	other := identityServer(t, serverAInfo, &hits)
	defer other.Close()
	away := redirectingServer(t, other.URL, http.StatusFound)
	for name, hc := range map[string]*http.Client{"default client": nil, "caller client": {}} {
		if info, err := FetchInstanceInfo(context.Background(), hc, away.URL); err == nil || info != nil {
			t.Errorf("%s: got %+v, %v, want a refusal", name, info, err)
		}
	}

	same := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == instancePath {
			http.Redirect(w, r, "/moved", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte(serverAInfo))
	}))
	defer same.Close()
	if info, err := FetchInstanceInfo(context.Background(), nil, same.URL); err != nil || info == nil {
		t.Errorf("same origin: got %+v, %v, want the identity", info, err)
	}
}

func TestClient_SignInCodesDoNotFollowARedirectElsewhere(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer other.Close()
	c := NewClient(redirectingServer(t, other.URL, http.StatusTemporaryRedirect).URL, "")
	if _, err := c.RedeemCLIPairing(context.Background(), CLIPairRequest{Code: "ABCD-1234"}); err == nil {
		t.Error("pairing followed the redirect")
	}
	if _, err := c.PollDeviceAuthToken(context.Background(), "device-code"); err == nil {
		t.Error("device sign-in followed the redirect")
	}
	if hits.Load() != 0 {
		t.Fatalf("other address got %d requests, want 0", hits.Load())
	}
}
