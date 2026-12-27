package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/extdb"
	"github.com/glincker/levelrail/internal/store"
)

func TestExternalDatabase_CreateDropsLeftoverPassword(t *testing.T) {
	rt, db, _, sec, _ := newExternalTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	const svc = "external-database/legacy"
	if err := sec.SetValueGuarded(t.Context(), svc, store.ExternalDatabasePasswordKey, extTestPassword, true); err != nil {
		t.Fatal(err)
	}
	rec := viewerDo(t, rt, cookie, http.MethodPost, "/api/v1/external-databases", `{"name":"legacy","engine":"postgres","host":"other.example.com"}`)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"has_password":false`) {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	if _, ok := sec.vals[svc+"/"+store.ExternalDatabasePasswordKey]; ok {
		t.Error("leftover password was kept")
	}
}

func TestExternalDatabase_StaleRecordProbesCurrentDestination(t *testing.T) {
	for name, source := range map[string]string{"plain": "", "adopted": "coolify-pg"} {
		t.Run(name, func(t *testing.T) {
			_, db, fake, sec, _ := newExternalTestRouter(t)
			stale := store.ExternalDatabase{Name: "legacy", Engine: "postgres", Host: "10.0.9.99", Port: 5432, Network: "coolify", SourceContainer: source}
			if err := db.CreateExternalDatabase(t.Context(), stale); err != nil {
				t.Fatal(err)
			}
			edited := stale
			edited.Host = "other.example.com"
			if err := db.UpdateExternalDatabase(t.Context(), edited); err != nil {
				t.Fatal(err)
			}
			if err := db.MoveExternalDatabase(t.Context(), stale, "coolify-pg", "coolify"); !errors.Is(err, store.ErrExternalDatabaseChanged) {
				t.Errorf("stale move = %v, want changed", err)
			}
			newTestMonitor(db, sec, fake).CheckOne(t.Context(), stale)
			got, err := db.GetExternalDatabase(t.Context(), "legacy")
			if err != nil {
				t.Fatal(err)
			}
			if got.Host != edited.Host || len(fake.created) == 0 {
				t.Fatalf("host = %q, helpers = %d, want the edit kept and probed", got.Host, len(fake.created))
			}
			for _, spec := range fake.created {
				if spec.Env["PGHOST"] != edited.Host {
					t.Errorf("probe went to %q", spec.Env["PGHOST"])
				}
			}
		})
	}
}

func TestExternalDatabase_MonitorWaitsForEditInProgress(t *testing.T) {
	_, db, fake, sec, _ := newExternalTestRouter(t)
	rec := store.ExternalDatabase{Name: "legacy", Engine: "postgres", Host: "old.example.com", Port: 5432}
	if err := db.CreateExternalDatabase(t.Context(), rec); err != nil {
		t.Fatal(err)
	}
	// An edit midway: the new password is stored, the record still says old.
	unlock := LockExternalDatabase(rec.Name)
	if err := sec.SetValueGuarded(t.Context(), store.ExternalDatabaseSecretsKey(rec.Name), store.ExternalDatabasePasswordKey, "next-pw", true); err != nil {
		t.Fatal(err)
	}
	waiting, done := make(chan struct{}), make(chan struct{})
	m := newTestMonitor(db, sec, fake)
	m.Lock = func(name string) func() {
		close(waiting)
		return LockExternalDatabase(name)
	}
	go func() {
		defer close(done)
		m.CheckOne(context.Background(), rec)
	}()
	select {
	case <-waiting:
	case <-done:
		t.Error("probe ran without taking the name lock")
	}
	next := rec
	next.Host = "other.example.com"
	err := db.UpdateExternalDatabase(t.Context(), next)
	unlock()
	<-done
	if err != nil {
		t.Fatal(err)
	}
	if len(fake.created) != 0 {
		t.Errorf("helpers = %d, want no probe", len(fake.created))
	}
}

func newTestMonitor(db *store.DB, sec extdb.PasswordSource, rt docker.Runtime) *extdb.Monitor {
	return &extdb.Monitor{
		Store: db, Secrets: sec, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Runtime: func(string) (docker.Runtime, error) { return rt, nil },
		Lock:    LockExternalDatabase,
	}
}

func TestExternalDatabase_UpdateNeedsPasswordWhenRetargeted(t *testing.T) {
	rt, db, _, sec, _ := newExternalTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	const path = "/api/v1/external-databases/legacy"
	const secretKey = "external-database/legacy/password"
	base := `"host":"coolify-pg","port":5432,"network":"coolify","username":"app","database":"appdb","tls_mode":"require"`
	rec := viewerDo(t, rt, cookie, http.MethodPost, "/api/v1/external-databases", `{"name":"legacy","engine":"postgres",`+base+`,"password":"`+extTestPassword+`"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}

	for name, change := range map[string][2]string{
		"host":             {`"host":"coolify-pg"`, `"host":"other.example.com"`},
		"port":             {`"port":5432`, `"port":6432`},
		"user":             {`"username":"app"`, `"username":"admin"`},
		"network":          {`"network":"coolify"`, `"network":"other"`},
		"tls weakened":     {`"tls_mode":"require"`, `"tls_mode":"disable"`},
		"tls omitted":      {`,"tls_mode":"require"`, ``},
		"source container": {`"port":5432`, `"port":5432,"source_container":"other-pg"`},
	} {
		body := "{" + strings.Replace(base, change[0], change[1], 1) + "}"
		if got := viewerDo(t, rt, cookie, http.MethodPut, path, body); got.Code != http.StatusBadRequest {
			t.Errorf("%s without password = %d %s, want 400", name, got.Code, got.Body.String())
		}
	}
	d, err := db.GetExternalDatabase(t.Context(), "legacy")
	if err != nil {
		t.Fatal(err)
	}
	if d.Host != "coolify-pg" || d.Port != 5432 || d.Username != "app" || d.Network != "coolify" || d.TLSMode != "require" {
		t.Fatalf("refused update changed the record: %+v", d)
	}

	for _, body := range []string{
		"{" + base + "}",
		"{" + strings.Replace(base, `"tls_mode":"require"`, `"tls_mode":"verify-full"`, 1) + "}",
	} {
		if got := viewerDo(t, rt, cookie, http.MethodPut, path, body); got.Code != http.StatusOK {
			t.Errorf("same destination %s = %d %s", body, got.Code, got.Body.String())
		}
	}
	if sec.vals[secretKey] != extTestPassword {
		t.Fatal("stored password was not kept")
	}

	moved := "{" + strings.Replace(base, `"host":"coolify-pg"`, `"host":"other.example.com"`, 1) + `,"password":"next-pw"}`
	if got := viewerDo(t, rt, cookie, http.MethodPut, path, moved); got.Code != http.StatusOK {
		t.Fatalf("move with password = %d %s", got.Code, got.Body.String())
	}
	if sec.vals[secretKey] != "next-pw" {
		t.Error("new password was not stored")
	}
}
