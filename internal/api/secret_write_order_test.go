package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

var errRowWrite = errors.New("row write failed")

// failingRegistryRow records the stored password at the moment the row changes.
type failingRegistryRow struct {
	RegistryCredentialStore
	atWrite func()
}

func (f failingRegistryRow) UpdateRegistryCredential(context.Context, string, string, string, string, *time.Time) error {
	f.atWrite()
	return errRowWrite
}

type failingTargetRow struct {
	BackupTargetStore
	atWrite func()
}

func (f failingTargetRow) UpdateBackupTarget(context.Context, string, string, string, string, string, string) error {
	f.atWrite()
	return errRowWrite
}

func TestRegistryMoveNeverPairsNewPasswordWithOldHost(t *testing.T) {
	t.Parallel()
	secrets := newFakeGitConnSecrets()
	rt, db := newGitConnTestRouter(t, secrets, WithRegistryCredentialSecrets(secrets))
	root := testAdminTokenFor(t, db)
	rec := bindingsDo(t, rt, http.MethodPost, "/api/v1/registry-credentials", root,
		`{"name":"r","registry_host":"ghcr.io","username":"u","password":"old"}`)
	var created registryCredentialResource
	bindingsMust(t, json.Unmarshal(rec.Body.Bytes(), &created))
	ns := store.RegistryCredentialSecretsKey(created.ID)
	password := func() string {
		v, err := secrets.Resolve(t.Context(), ns, "password")
		bindingsMust(t, err)
		return v
	}

	during := "unset"
	rt.registryCredentials = failingRegistryRow{RegistryCredentialStore: rt.registryCredentials, atWrite: func() { during = password() }}
	rec = bindingsDo(t, rt, http.MethodPut, "/api/v1/registry-credentials/"+created.ID, root,
		`{"name":"r","registry_host":"registry.example.com","username":"u","password":"new"}`)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("update = %d %s", rec.Code, rec.Body.String())
	}
	if during != "" || password() != "old" {
		t.Errorf("password during write %q, after failure %q; want blank then old", during, password())
	}
}

func TestStorageMoveNeverPairsNewKeyWithOldEndpoint(t *testing.T) {
	t.Parallel()
	rt, db, mem := newConnectionTargetEnv(t)
	rt.SetStorage(StorageDeps{Options: db, Archive: db})
	root := testAdminTokenFor(t, db)
	bindingsMust(t, db.SaveBackupTarget(t.Context(), store.BackupTarget{ID: "bt_move", Name: "m", Provider: "custom", Endpoint: "https://old.test.invalid", Bucket: "b", CreatedAt: "2026-01-01T00:00:00Z"}))
	ns := store.BackupTargetSecretsKey("bt_move")
	bindingsMust(t, mem.SetValue(t.Context(), ns, "access_key_id", "OLD"))
	bindingsMust(t, mem.SetValue(t.Context(), ns, "secret_access_key", "OLDSECRET"))
	secret := func() string {
		v, err := mem.Resolve(t.Context(), ns, "secret_access_key")
		bindingsMust(t, err)
		return v
	}

	during := "unset"
	rt.backupTargets = failingTargetRow{BackupTargetStore: rt.backupTargets, atWrite: func() { during = secret() }}
	rec := bindingsDo(t, rt, http.MethodPut, "/api/v1/storage/destinations/bt_move", root,
		`{"name":"m","preset":"custom","endpoint":"https://new.test.invalid","bucket":"b","access_key_id":"NEW","secret_access_key":"NEWSECRET"}`)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("update = %d %s", rec.Code, rec.Body.String())
	}
	if during != "" || secret() != "OLDSECRET" {
		t.Errorf("secret during write %q, after failure %q; want blank then old", during, secret())
	}
}
