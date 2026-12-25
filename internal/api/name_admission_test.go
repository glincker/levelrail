package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/store"
)

// deletingSetter also records deletions so rollback is observable.
type deletingSetter struct {
	*fakeSecretSetter
	deleted []fakeSecretSetterCall
}

func (d *deletingSetter) DeleteValue(_ context.Context, svc, key string) error {
	d.deleted = append(d.deleted, fakeSecretSetterCall{service: svc, key: key})
	return nil
}

func admissionRouter(t *testing.T) (*Router, *store.DB, *deletingSetter, *http.Cookie) {
	t.Helper()
	setter := &deletingSetter{fakeSecretSetter: &fakeSecretSetter{}}
	rt, db := newTestRouterWithBuilderAndSecrets(t, &fakeBuilder{tag: "img:sha"}, newFakeFetch("/tmp/checkout", nil), setter)
	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "teamdb", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	return rt, db, setter, loginTestSession(t, rt, db)
}

func deploySpecSecretBody(single, key string) string {
	body := `{"repo_url":"https://example.com/x.git","ref":"main",`
	if single != "" {
		body += `"single_service_name":"` + single + `",`
	}
	return body + `"services":{"` + key + `":{"build":{"type":"dockerfile"},"port":3000,"env":{"API_KEY":{"secret":true,"value":"sk-abc"}}}}}`
}

func TestDeploySpecRefusedNamesWriteNoSecret(t *testing.T) {
	cases := []struct {
		name, app, single, key string
	}{
		{"reserved single name", "myapp", "vault", "web"},
		{"database single name", "myapp", "teamdb", "web"},
		{"reserved derived name", "dns", "", "cloudflare"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rt, _, setter, cookie := admissionRouter(t)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/"+c.app+"/deploy-spec", deploySpecSecretBody(c.single, c.key)))
			if rec.Code < 400 || rec.Code >= 500 {
				t.Fatalf("status = %d, want 4xx; body = %s", rec.Code, rec.Body.String())
			}
			if setter.calls != 0 || len(setter.sets) != 0 {
				t.Fatalf("a refused name must not write a secret, got %+v", setter.sets)
			}
		})
	}
}

func TestDeploySpecOwnRedeployStillWritesSecret(t *testing.T) {
	rt, db, setter, cookie := admissionRouter(t)
	seedApp(t, db, "myapp-web")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/myapp/deploy-spec", deploySpecSecretBody("", "web")))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d; body = %s", rec.Code, rec.Body.String())
	}
	if setter.calls != 1 || setter.lastService != "myapp-web" {
		t.Fatalf("own redeploy must write its secret, calls=%d service=%q", setter.calls, setter.lastService)
	}
}

func TestPlatformImportAppNamedLikeDatabaseWritesNoSecret(t *testing.T) {
	rt, _, setter, _ := admissionRouter(t)
	a := &importApplier{rt: rt, providerRefs: true}
	_, err := a.CreateApp(context.Background(), platformimport.AppPlan{
		Name: "teamdb", Image: "nginx:1", Port: 80, Replicas: 1,
		Secrets: map[string]string{"POSTGRES_PASSWORD": "stolen"}, Labels: map[string]string{},
	})
	if err == nil {
		t.Fatal("an app named like a database must be refused")
	}
	if setter.calls != 0 {
		t.Fatalf("refused import wrote %d secrets", setter.calls)
	}
}

func TestAdmitNewServiceNameReservedAndDatabase(t *testing.T) {
	rt, _, _, _ := admissionRouter(t)
	for _, n := range []string{"vault", "dns-cloudflare", "teamdb"} {
		if err := rt.AdmitNewServiceName(context.Background(), n); err == nil {
			t.Errorf("%q must be refused", n)
		}
	}
	if err := rt.AdmitNewServiceName(context.Background(), "fresh-app"); err != nil {
		t.Errorf("a free name must pass: %v", err)
	}
}

func TestDeployGateDoesNotWipeInlineSecretsOfFreshService(t *testing.T) {
	rt, _, setter, _ := admissionRouter(t)
	ctx := withAdmittedNames(context.Background(), []string{"fresh-app"})
	if err := rt.admitNewServiceName(ctx, "fresh-app"); err != nil {
		t.Fatal(err)
	}
	if err := setter.SetValueGuarded(ctx, "fresh-app", "K", "v", false); err != nil {
		t.Fatal(err)
	}
	if err := rt.AdmitNewServiceName(ctx, "fresh-app"); err != nil {
		t.Fatal(err)
	}
	if n := len(setter.deletedNamespaces); n != 1 {
		t.Fatalf("DeleteAll ran %d times for a first deploy, want 1", n)
	}
}

func TestAdmitNewServiceNamePipelineOnlyClearsLeftover(t *testing.T) {
	rt, _, setter, _ := admissionRouter(t)
	if err := rt.AdmitNewServiceName(context.Background(), "fresh-app"); err != nil {
		t.Fatal(err)
	}
	if n := len(setter.deletedNamespaces); n != 1 || setter.deletedNamespaces[0] != "fresh-app" {
		t.Fatalf("unmarked admit wiped %v, want fresh-app once", setter.deletedNamespaces)
	}
}

func TestBuiltInAlertNameIsKeptFromNewApps(t *testing.T) {
	const name = "platform"
	rt, db, _, cookie := admissionRouter(t)
	ctx := context.Background()
	refused := func(target, body string) {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, target, body))
		if rec.Code != http.StatusConflict {
			t.Errorf("POST %s = %d %s, want 409", target, rec.Code, rec.Body.String())
		}
	}
	refused("/api/v1/apps", `{"name":"platform","image":"nginx:1","port":80}`)
	refused("/api/v1/apps/myapp/deploy-spec", deploySpecSecretBody(name, "web"))
	plan := platformimport.AppPlan{Name: name, Image: "nginx:1", Port: 80, Replicas: 1, Labels: map[string]string{}}
	if _, err := (&importApplier{rt: rt, providerRefs: true}).CreateApp(ctx, plan); err == nil {
		t.Error("an import created the app")
	}
	for path, check := range map[string]func(context.Context, string) error{
		"deploy": rt.AdmitNewServiceName, "final names": rt.checkNewServiceName, "clone and create": rt.appNameFree,
	} {
		if err := check(ctx, name); !errors.Is(err, errAppNameTaken) {
			t.Errorf("%s: %v, want the name refused", path, err)
		}
	}
	// Compose namespaces ask this directly, a restore asks without parked names.
	if taken, err := rt.nameTakenByOtherKind(ctx, name, store.NameKindApp, true); err != nil || !taken {
		t.Errorf("new app = %t, %v, want taken", taken, err)
	}
	if taken, err := rt.nameTakenByOtherKind(ctx, name, store.NameKindApp, false); err != nil || taken {
		t.Errorf("restore = %t, %v, want allowed", taken, err)
	}

	seedApp(t, db, name)
	if err := rt.AdmitNewServiceName(ctx, name); err != nil {
		t.Errorf("an existing app was refused: %v", err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/platform/deploy-spec", deploySpecSecretBody(name, "web")))
	if rec.Code != http.StatusCreated {
		t.Errorf("redeploy of an existing app = %d %s, want 201", rec.Code, rec.Body.String())
	}
}
