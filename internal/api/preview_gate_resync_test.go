package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const (
	gateBranchDomain   = "feature-web.example.test"
	gateExtraDomain    = "api-web-pr-9.example.test"
	gateOperatorDomain = "admin-web-pr-9.example.test"
)

func TestPreviewGateResync_OperatorSetAndRotateReachPreviewsAndBranchDeploys(t *testing.T) {
	f, _ := unconfiguredGateFixture(t)
	f.rt.domainBasicAuthSecrets = f.rt.secrets.(*secrets.Manager)
	f.send("opened", 9, "sha1")
	ctx := context.Background()
	p, err := f.db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 9)
	if err != nil || p.Domain == "" {
		t.Fatalf("preview = %+v err %v", p, err)
	}
	now := "2026-01-01T00:00:00Z"
	if err := f.db.SaveBranchDeploy(ctx, store.BranchDeploy{
		ID: "bd1", AppName: "web", Branch: "feature", Slug: "feature", DeployAppID: "web-br-feature",
		Domain: gateBranchDomain, Status: store.BranchDeployActive, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SaveDesiredService(ctx, store.DesiredService{Name: "web-br-feature", Image: "img:1", Domains: []string{gateBranchDomain}}); err != nil {
		t.Fatal(err)
	}
	// A second service fanned out under the preview, with a host the preview row does not record.
	if err := f.db.SaveDesiredService(ctx, store.DesiredService{Name: p.PreviewAppID + "-api", AppID: p.PreviewAppID, Image: "img:1", Domains: []string{gateExtraDomain}}); err != nil {
		t.Fatal(err)
	}
	gate := func(domain, password string) {
		t.Helper()
		if err := f.rt.domainBasicAuthSecrets.SetValue(ctx, store.DomainBasicAuthSecretsKey(domain), store.DomainBasicAuthPasswordEnvKey, password); err != nil {
			t.Fatal(err)
		}
		if err := f.rt.domainBasicAuth.SetDomainBasicAuth(ctx, domain, store.DefaultPreviewGateUsername); err != nil {
			t.Fatal(err)
		}
	}
	gate(gateBranchDomain, generatedGatePassword(t, f))
	gate(gateExtraDomain, generatedGatePassword(t, f))
	// Root set its own password on one preview host before any of the changes below.
	adminService := p.PreviewAppID + "-admin"
	if err := f.db.SaveDesiredService(ctx, store.DesiredService{Name: adminService, AppID: p.PreviewAppID, Image: "img:1", Domains: []string{gateOperatorDomain}}); err != nil {
		t.Fatal(err)
	}
	gate(gateOperatorDomain, "one-domain-only-pw")
	assertOperator := func(step string) {
		t.Helper()
		_, gated, err := f.db.GetDomainBasicAuth(ctx, gateOperatorDomain)
		got, rerr := f.rt.secrets.Resolve(ctx, store.DomainBasicAuthSecretsKey(gateOperatorDomain), store.DomainBasicAuthPasswordEnvKey)
		if err != nil || rerr != nil || !gated || got != "one-domain-only-pw" {
			t.Errorf("%s: the operator's own domain password was touched (gated %v)", step, gated)
		}
	}
	assertCopies := func(step, want string) {
		t.Helper()
		for _, d := range []string{p.Domain, gateBranchDomain, gateExtraDomain} {
			got, err := f.rt.secrets.Resolve(ctx, store.DomainBasicAuthSecretsKey(d), store.DomainBasicAuthPasswordEnvKey)
			if err != nil || got != want {
				t.Errorf("%s: %s holds a stale password (err %v)", step, d, err)
			}
		}
	}
	cookie := loginTestSession(t, f.rt, f.db)

	put := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/preview-policy", body))
		return rec
	}
	if rec := put(`{"gate_password":"operator-chosen-pw"}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), gateOperatorDomain) {
		t.Fatalf("set own password: %d %s", rec.Code, rec.Body.String())
	}
	assertCopies("operator set", "operator-chosen-pw")
	assertOperator("operator set")

	if rec := put(`{"gate_password":"rejected-pw","head_include":["["]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid policy: %d %s", rec.Code, rec.Body.String())
	}
	assertCopies("rejected policy", "operator-chosen-pw")

	gateStepUp(t, f, cookie, stepUpActionManage)
	if rec := gateCall(t, f, cookie, gateRotatePath, `{}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"kept_domains":["`+gateOperatorDomain) {
		t.Fatalf("rotate: %d %s", rec.Code, rec.Body.String())
	}
	assertCopies("rotate", generatedGatePassword(t, f))
	assertOperator("rotate")

	if rec := put(`{"gate_username":"reviewer"}`); rec.Code != http.StatusOK {
		t.Fatalf("set username: %d %s", rec.Code, rec.Body.String())
	}
	for _, d := range []string{p.Domain, gateBranchDomain, gateExtraDomain, gateOperatorDomain} {
		want := "reviewer"
		if d == gateOperatorDomain {
			want = store.DefaultPreviewGateUsername
		}
		if auth, _, err := f.db.GetDomainBasicAuth(ctx, d); err != nil || auth.Username != want {
			t.Errorf("username of %s = %q err %v, want %q", d, auth.Username, err, want)
		}
	}

	if err := f.rt.gatePreviewDomain(ctx, "web", gateOperatorDomain, f.rt.previewSettings(ctx, "web")); err != nil {
		t.Fatal(err)
	}
	assertOperator("redeploy")

	// Operator password writes wait for the gate lock.
	authPath := "/api/v1/apps/" + adminService + "/domains/" + gateOperatorDomain + "/auth"
	unlock := store.LockPreviewGate()
	done := make(chan int, 1)
	go func() {
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, authPath, `{"username":"preview","password":"one-domain-only-pw"}`))
		done <- rec.Code
	}()
	select {
	case code := <-done:
		t.Errorf("domain password write ignored the gate lock: %d", code)
		done <- code
	case <-time.After(200 * time.Millisecond):
	}
	unlock()
	if code := <-done; code != http.StatusOK {
		t.Fatalf("domain password write: %d", code)
	}

	// A secret left behind without its row is removed by gate off.
	if err := f.db.DeleteDomainBasicAuth(ctx, gateBranchDomain); err != nil {
		t.Fatal(err)
	}
	off := put(`{"gate_basic_auth":false}`)
	if off.Code != http.StatusOK || !strings.Contains(off.Body.String(), `"gate_kept_domains":["`+gateOperatorDomain) {
		t.Fatalf("gate off: %d %s", off.Code, off.Body.String())
	}
	assertOperator("gate off")
	for _, d := range []string{p.Domain, gateBranchDomain, gateExtraDomain} {
		if _, gated, err := f.db.GetDomainBasicAuth(ctx, d); err != nil || gated {
			t.Errorf("gate off left the gate on %s (err %v)", d, err)
		}
		if ok, _ := f.rt.secrets.Exists(ctx, store.DomainBasicAuthSecretsKey(d), store.DomainBasicAuthPasswordEnvKey); ok {
			t.Errorf("gate off left the password of %s", d)
		}
	}
}

// failingGateSecrets fails one domain secret key until it is cleared.
type failingGateSecrets struct {
	DomainBasicAuthSecrets
	failKey string
}

func (s *failingGateSecrets) SetValue(ctx context.Context, service, key, value string) error {
	if key == s.failKey {
		return errors.New("write failed")
	}
	return s.DomainBasicAuthSecrets.SetValue(ctx, service, key, value)
}

func TestPreviewGateResync_FailedWritesRetryAndHandSetCopiesStay(t *testing.T) {
	f, _ := unconfiguredGateFixture(t)
	f.send("opened", 9, "sha1")
	ctx := context.Background()
	p, err := f.db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 9)
	if err != nil || p.Domain == "" {
		t.Fatalf("preview = %+v err %v", p, err)
	}
	key := store.DomainBasicAuthSecretsKey(p.Domain)
	// A copy from before the marker existed.
	if err := f.rt.secrets.(*secrets.Manager).DeleteAll(ctx, key); err != nil {
		t.Fatal(err)
	}
	first := generatedGatePassword(t, f)
	if err := f.rt.domainBasicAuthSecrets.SetValue(ctx, key, store.DomainBasicAuthPasswordEnvKey, first); err != nil {
		t.Fatal(err)
	}
	working := f.rt.domainBasicAuthSecrets
	failing := &failingGateSecrets{DomainBasicAuthSecrets: working, failKey: store.PreviewGateCopyEnvKey}
	f.rt.domainBasicAuthSecrets = failing
	cookie := loginTestSession(t, f.rt, f.db)
	gateStepUp(t, f, cookie, stepUpActionManage)

	if rec := gateCall(t, f, cookie, gateRotatePath, `{}`); rec.Code != http.StatusInternalServerError || generatedGatePassword(t, f) != first {
		t.Fatalf("rotate that cannot mark must change nothing: %d %s", rec.Code, rec.Body.String())
	}
	failing.failKey = store.DomainBasicAuthPasswordEnvKey
	gateStepUp(t, f, cookie, stepUpActionManage)
	if rec := gateCall(t, f, cookie, gateRotatePath, `{}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"failed_domains":["`+p.Domain) {
		t.Fatalf("rotate with a failing host: %d %s", rec.Code, rec.Body.String())
	}
	f.rt.domainBasicAuthSecrets = working
	gateStepUp(t, f, cookie, stepUpActionManage)
	if rec := gateCall(t, f, cookie, gateRotatePath, `{}`); rec.Code != http.StatusOK {
		t.Fatalf("retry: %d %s", rec.Code, rec.Body.String())
	}
	current := generatedGatePassword(t, f)
	if got, err := f.rt.secrets.Resolve(ctx, key, store.DomainBasicAuthPasswordEnvKey); err != nil || got != current {
		t.Fatalf("retry left the host on an old password (err %v)", err)
	}

	// Root sets the very same value by hand: it is theirs, and gate off keeps it.
	service, found, err := f.db.DomainOwnerOf(ctx, p.Domain)
	if err != nil || !found {
		t.Fatalf("owner: %v %v", found, err)
	}
	put := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(put, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/"+service+"/domains/"+p.Domain+"/auth", `{"username":"preview","password":"`+current+`"}`))
	if put.Code != http.StatusOK {
		t.Fatalf("hand set: %d %s", put.Code, put.Body.String())
	}
	off := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(off, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/preview-policy", `{"gate_basic_auth":false}`))
	if _, gated, err := f.db.GetDomainBasicAuth(ctx, p.Domain); off.Code != http.StatusOK || err != nil || !gated {
		t.Errorf("gate off removed a hand set password: %d %s (err %v)", off.Code, off.Body.String(), err)
	}
}
