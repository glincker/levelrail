package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/store"
)

func TestInstallTemplateWithManagedDatabase(t *testing.T) {
	rt, db := newTestRouterWithComposeSecrets(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	const path = "/api/v1/service-templates/wikijs/install"

	var resp templateInstallResponse
	_ = json.Unmarshal(composeDo(t, rt, cookie, http.MethodPost, path,
		`{"name":"wiki","managed_database":true}`, http.StatusOK), &resp)
	if resp.ManagedDatabase != "wikidb" || len(resp.Services) != 1 {
		t.Fatalf("install = %+v", resp)
	}
	if _, err := db.GetDesiredDatabase(ctx, "wikidb"); err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	checkLinked := func() {
		t.Helper()
		wiki, err := db.GetDesiredService(ctx, "wiki-wiki")
		if err != nil {
			t.Fatalf("GetDesiredService() error = %v", err)
		}
		if ref := wiki.DatabaseEnv["DB_PASS"]; ref.Database != "wikidb" || ref.Field != "password" {
			t.Errorf("DB_PASS ref = %+v", ref)
		}
		if _, ok := wiki.Env["DB_PASS"]; ok {
			t.Error("DB_PASS landed in plain env")
		}
		if _, err := db.GetDesiredService(ctx, "wiki-db"); err == nil {
			t.Error("bundled database service was deployed")
		}
	}
	checkLinked()

	composeDo(t, rt, cookie, http.MethodPost, path, `{"name":"other","managed_database":true,"database_name":"wikidb"}`, http.StatusConflict)
	composeDo(t, rt, cookie, http.MethodPost, path, `{"name":"other","database_name":"x"}`, http.StatusBadRequest)
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/service-templates/pairdrop/install", `{"managed_database":true}`, http.StatusBadRequest)

	// A failed deploy (taken app name) must not leave the database it created.
	composeDo(t, rt, cookie, http.MethodPost, path, `{"name":"wiki","managed_database":true,"database_name":"spare"}`, http.StatusConflict)
	if _, err := db.GetDesiredDatabase(ctx, "spare"); err == nil {
		t.Error("database of a failed install was kept")
	}
	if _, err := db.GetDesiredDatabase(ctx, "wikidb"); err != nil {
		t.Errorf("existing database was removed: %v", err)
	}
	checkLinked()
}

func TestDatabaseBindingVersionsAreSupported(t *testing.T) {
	rt, db := newTestRouterWithComposeSecrets(t)
	cookie := loginTestSession(t, rt, db)
	seen := map[string]bool{}
	for _, b := range catalog.DatabaseBindings() {
		key := b.Engine + b.Version
		if seen[key] {
			continue
		}
		seen[key] = true
		body, err := json.Marshal(map[string]string{"name": "v" + b.Engine + strings.ReplaceAll(b.Version, ".", ""), "engine": b.Engine, "version": b.Version})
		if err != nil {
			t.Fatal(err)
		}
		composeDo(t, rt, cookie, http.MethodPost, "/api/v1/databases", string(body), http.StatusCreated)
	}
}

func TestManagedDatabaseCannotTakeExternalName(t *testing.T) {
	rt, db := newTestRouterWithComposeSecrets(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.CreateExternalDatabase(context.Background(), store.ExternalDatabase{Name: "ledger", Engine: "postgres", Host: "db.example.com", Port: 5432}); err != nil {
		t.Fatal(err)
	}
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/databases", `{"name":"ledger","engine":"postgres","version":"16"}`, http.StatusConflict)
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/service-templates/wikijs/install", `{"name":"wiki","managed_database":true,"database_name":"ledger"}`, http.StatusConflict)
	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "ledger", Engine: "postgres", Version: "16"}); !errors.Is(err, store.ErrNameTaken) {
		t.Errorf("SaveDesiredDatabase() error = %v, want ErrNameTaken", err)
	}
}

func TestKeepManagedDatabaseNeedsABindingVariable(t *testing.T) {
	tpl, _ := catalog.TemplateByID("wikijs")
	for _, tt := range []struct {
		envVar string
		strips bool
	}{{"DB_PASS", true}, {"OTHER_URL", false}} {
		previous := []store.DesiredService{{Name: "wiki-wiki", DatabaseEnv: map[string]store.DatabaseEnvRef{tt.envVar: {Database: "x", Field: "url"}}}}
		out, err := keepManagedDatabase("wiki", "wikijs", []byte(tpl.Compose), previous)
		if err != nil {
			t.Fatal(err)
		}
		if got := string(out) != tpl.Compose; got != tt.strips {
			t.Errorf("%s: stripped = %v, want %v", tt.envVar, got, tt.strips)
		}
	}
}
