package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func pemFingerprint(t *testing.T, certPEM string) string {
	t.Helper()
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil {
		t.Fatal("no PEM block")
	}
	sum := sha256.Sum256(block.Bytes)
	return hex.EncodeToString(sum[:])
}

func TestTLSLibrarySafeSwap(t *testing.T) {
	var served string
	var dialErr error
	dials := 0
	oldDial, oldUnit, oldPause := tlsSwapDial, tlsSwapTimeUnit, tlsSwapPause
	tlsSwapDial = func(context.Context, string, string) (string, error) { dials++; return served, dialErr }
	tlsSwapTimeUnit, tlsSwapPause = 10*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { tlsSwapDial, tlsSwapTimeUnit, tlsSwapPause = oldDial, oldUnit, oldPause })

	rt, db := newTestRouterWithDomainTLSCertSecrets(t, newFakeDomainTLSCertSecrets())
	rt.doctorHTTPSPort = 8443
	seedAppWithDomains(t, db, "app.example.com", "old.example.com")
	cookie := loginTestSession(t, rt, db)
	now := time.Now()
	pair := func(names ...string) (string, string) {
		return genLibraryPair(t, names, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	}
	cert1, key1 := pair("app.example.com", "old.example.com")
	rec := tlsLibraryDo(t, rt, cookie, http.MethodPost, "/api/v1/tls/library", libraryBody(t, map[string]any{"cert": cert1, "key": key1}))
	var c tlsLibraryCertResource
	_ = json.Unmarshal(rec.Body.Bytes(), &c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add = %d %s", rec.Code, rec.Body.String())
	}
	item := "/api/v1/tls/library/" + c.ID
	active := func() int {
		got, _, err := db.GetTLSLibraryCert(context.Background(), c.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.ActiveVersion
	}

	narrow, narrowKey := pair("app.example.com")
	body := map[string]any{"cert": narrow, "key": narrowKey}
	rec = tlsLibraryDo(t, rt, cookie, http.MethodPut, item, libraryBody(t, body))
	var refused tlsLibraryValidationResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &refused)
	if rec.Code != http.StatusConflict || refused.Code != errCodeTLSLibraryLostHosts ||
		strings.Join(refused.Impact.NoLongerCovered, ",") != "old.example.com" ||
		strings.Join(refused.Impact.MovesToAutomatic, ",") != "old.example.com" || active() != 1 {
		t.Fatalf("unconfirmed replace = %d %s", rec.Code, rec.Body.String())
	}

	full, fullKey := pair("app.example.com", "old.example.com")
	served, dialErr = "", errors.New("connection refused")
	rec = tlsLibraryDo(t, rt, cookie, http.MethodPut, item, libraryBody(t, map[string]any{"cert": full, "key": fullKey}))
	var failed tlsLibrarySwapFailedResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &failed)
	if rec.Code != http.StatusBadGateway || !failed.RolledBack || len(failed.SwapCheck) != 2 || active() != 1 || dials == 0 {
		t.Fatalf("failing check = %d %s (active %d)", rec.Code, rec.Body.String(), active())
	}
	assertTLSLibraryAudit(t, db, auditActionTLSLibrarySwapRolledBack, http.StatusBadGateway)

	served, dialErr = pemFingerprint(t, full), nil
	rec = tlsLibraryDo(t, rt, cookie, http.MethodPut, item, libraryBody(t, map[string]any{"cert": full, "key": fullKey}))
	var ok tlsLibraryCertResource
	_ = json.Unmarshal(rec.Body.Bytes(), &ok)
	if rec.Code != http.StatusOK || len(ok.SwapCheck) != 2 || !ok.SwapCheck[0].OK || active() != 3 {
		t.Fatalf("passing check = %d %s", rec.Code, rec.Body.String())
	}

	dials = 0
	body["confirm_lost_hosts"], body["swap_check"] = true, false
	rec = tlsLibraryDo(t, rt, cookie, http.MethodPut, item, libraryBody(t, body))
	var skipped tlsLibraryCertResource
	_ = json.Unmarshal(rec.Body.Bytes(), &skipped)
	if rec.Code != http.StatusOK || skipped.SwapWarning == "" || dials != 0 || active() != 4 {
		t.Fatalf("skipped check = %d %s", rec.Code, rec.Body.String())
	}

	rec = tlsLibraryDo(t, rt, cookie, http.MethodPost, item+"/rollback", `{"version":3,"dry_run":true}`)
	if rec.Code != http.StatusOK || active() != 4 {
		t.Fatalf("rollback preview = %d %s", rec.Code, rec.Body.String())
	}

	if err := db.AddTLSLibraryVersion(context.Background(), store.TLSLibraryVersion{CertID: c.ID, Version: 5, SANs: []string{"app.example.com"},
		NotBefore: now.AddDate(-1, 0, 0), NotAfter: now.AddDate(0, 0, -1), Fingerprint: "old", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	rec = tlsLibraryDo(t, rt, cookie, http.MethodGet, item, "")
	var expired tlsLibraryCertResource
	_ = json.Unmarshal(rec.Body.Bytes(), &expired)
	if expired.Status != tlsLibraryStatusExpired || !expired.Expired {
		t.Fatalf("expired certificate = %s", rec.Body.String())
	}
}
