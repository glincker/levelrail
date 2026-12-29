package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/store"
)

func TestStorageDestinationFromConnectionStoresOnlyTheReference(t *testing.T) {
	t.Parallel()
	rt, db, mem := newConnectionTargetEnv(t)
	rt.SetStorage(StorageDeps{Options: db, Archive: db})
	root := testAdminTokenFor(t, db)
	const path = "/api/v1/storage/destinations"
	const body = `{"name":"logs","preset":"aws","region":"us-east-1","bucket":"b1","use_connection":"cloudaccount:prod"}`

	both := strings.Replace(body, `"bucket":"b1"`, `"bucket":"b1","access_key_id":"A","secret_access_key":"B"`, 1)
	if rec := bindingsDo(t, rt, http.MethodPost, path, root, both); rec.Code != http.StatusBadRequest {
		t.Errorf("keys and connection = %d, want 400", rec.Code)
	}
	writer := seedMatrixToken(t, db, "dest-writer", []string{AbilityRead})
	if rec := bindingsDo(t, rt, http.MethodPost, path, writer, body); rec.Code != http.StatusForbidden {
		t.Errorf("read only caller = %d, want 403", rec.Code)
	}
	rec := bindingsDo(t, rt, http.MethodPost, path, root, body)
	if rec.Code != http.StatusCreated || strings.Contains(rec.Body.String(), "accountsecret") {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	targets, err := db.ListBackupTargets(t.Context())
	if err != nil || len(targets) != 1 {
		t.Fatalf("targets = %+v %v", targets, err)
	}
	ns := store.BackupTargetSecretsKey(targets[0].ID)
	if ref, err := mem.Resolve(t.Context(), ns, objectstore.ConnectionRefKey); err != nil || ref != "cloudaccount:prod" {
		t.Errorf("ref = %q %v", ref, err)
	}
	for k, v := range mem.m {
		if strings.HasPrefix(k, ns) && strings.Contains(v, "accountsecret") {
			t.Errorf("%s holds a copy of the key", k)
		}
	}
}

func TestStorageDestinationSavedKeyVerifyAndUpdate(t *testing.T) {
	t.Parallel()
	rt, db, mem := newConnectionTargetEnv(t)
	rt.SetStorage(StorageDeps{Options: db, Archive: db})
	root := testAdminTokenFor(t, db)
	const path = "/api/v1/storage/destinations"
	const endpoint = "https://minio.test.invalid"
	bindingsMust(t, db.SaveBackupTarget(t.Context(), store.BackupTarget{ID: "bt_src", Name: "src", Provider: "custom", Endpoint: endpoint, Bucket: "b0", CreatedAt: "2026-01-01T00:00:00Z"}))
	ns := store.BackupTargetSecretsKey("bt_src")
	bindingsMust(t, mem.SetValue(t.Context(), ns, "access_key_id", "AK"))
	bindingsMust(t, mem.SetValue(t.Context(), ns, "secret_access_key", "SK"))

	body := `{"name":"logs","preset":"minio","endpoint":"` + endpoint + `","bucket":"b1","use_connection":"backup:bt_src","verify":true}`
	rec := bindingsDo(t, rt, http.MethodPost, path, root, body)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "connection test failed") {
		t.Fatalf("verify = %d %s, want a failed probe", rec.Code, rec.Body.String())
	}

	rec = bindingsDo(t, rt, http.MethodPut, path+"/bt_src", root, body)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("update with use_connection = %d %s, want 400", rec.Code, rec.Body.String())
	}

	bindingsMust(t, mem.SetValue(t.Context(), ns, objectstore.ConnectionRefKey, "cloudaccount:prod"))
	own := `{"name":"src","preset":"minio","endpoint":"` + endpoint + `","bucket":"b0","access_key_id":"AK2","secret_access_key":"SK2"}`
	if rec := bindingsDo(t, rt, http.MethodPut, path+"/bt_src", root, own); rec.Code != http.StatusOK {
		t.Fatalf("rotate = %d %s", rec.Code, rec.Body.String())
	}
	if ref, _ := mem.Resolve(t.Context(), ns, objectstore.ConnectionRefKey); ref != "" {
		t.Errorf("stale connection ref %q left behind", ref)
	}
}
