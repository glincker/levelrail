package api

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

type brokenTrustList struct{ *store.DB }

func (brokenTrustList) ListTrustAnchors(context.Context) ([]store.TrustAnchor, error) {
	return nil, errors.New("disk error")
}

func TestTLSTrustRestartPushSettingAndFailClosedRemoval(t *testing.T) {
	t.Cleanup(func() { _, _ = netguard.DefaultTrust.Set(nil) })
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	body, _ := json.Marshal(addTLSTrustRequest{Name: "corp", PEM: tlsTrustTestPEM(t, true)})
	rec := tlsLibraryDo(t, rt, cookie, http.MethodPost, "/api/v1/tls/trust", string(body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("add = %d %s", rec.Code, rec.Body.String())
	}
	var added addTLSTrustResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &added)

	if _, err := netguard.DefaultTrust.Set(nil); err != nil {
		t.Fatal(err)
	}
	restarted, _ := newTestRouter(t)
	restarted.apps = db
	if err := restarted.LoadTrustAnchors(ctx); err != nil || netguard.DefaultTrust.Count() != 1 {
		t.Fatalf("anchors after restart = %d, %v", netguard.DefaultTrust.Count(), err)
	}

	if len(rt.AgentTrustBundle(ctx)) == 0 {
		t.Fatal("agents must receive the anchor by default")
	}
	if err := db.SetRuntimeSetting(ctx, runtimesettings.KeyTLSTrustPushToAgents, "false", "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	off, _ := newTestRouter(t)
	off.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	if off.AgentTrustBundle(ctx) != nil {
		t.Fatal("the push setting must turn the agent bundle off")
	}

	rt.apps = brokenTrustList{db}
	if rec := tlsLibraryDo(t, rt, cookie, http.MethodDelete, "/api/v1/tls/trust/"+added.Anchor.ID, ""); rec.Code != http.StatusInternalServerError {
		t.Fatalf("delete with a failing reapply = %d, want 500", rec.Code)
	}
	if netguard.DefaultTrust.Count() != 0 || netguard.DefaultTrust.Roots() != nil {
		t.Fatal("a removed CA must not stay trusted")
	}
}

func TestTrustAnchorProblemAndUploadCap(t *testing.T) {
	now := time.Now()
	p224, _ := ecdsa.GenerateKey(elliptic.P224(), rand.Reader)
	p256, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	cert := func(from, to time.Duration, key *ecdsa.PrivateKey) *x509.Certificate {
		return &x509.Certificate{NotBefore: now.Add(from), NotAfter: now.Add(to), PublicKey: &key.PublicKey}
	}
	for name, tc := range map[string]struct {
		c    *x509.Certificate
		want string
	}{
		"ok":            {cert(-time.Hour, time.Hour, p256), ""},
		"not yet valid": {cert(time.Hour, 2*time.Hour, p256), "not valid before"},
		"expired":       {cert(-2*time.Hour, -time.Hour, p256), "expired"},
		"weak key":      {cert(-time.Hour, time.Hour, p224), "weaker than EC 256"},
	} {
		if got := trustAnchorProblem(tc.c, now); (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: problem = %q, want %q", name, got, tc.want)
		}
	}

	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	body, _ := json.Marshal(addTLSTrustRequest{Name: "big", PEM: strings.Repeat("x", maxTLSTrustBody)})
	if rec := tlsLibraryDo(t, rt, cookie, http.MethodPost, "/api/v1/tls/trust", string(body)); rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized upload = %d, want 400", rec.Code)
	}
}
