package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/network"
	"github.com/glincker/levelrail/internal/oidc"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

func TestRotationAudit(t *testing.T) {
	const newKeyValue = "fixture-new-key-value"
	cases := []struct {
		name   string
		action string
		path   string
		body   string
		setup  func(t *testing.T, rt *Router, db *store.DB)
		target string
		// want is the expected response and row status, 200 when zero.
		want   int
		stepUp bool
		// masterStepUp grants the master key scope instead of the encryption key one.
		masterStepUp bool
	}{
		{
			name: "master key", action: auditActionMasterKeyRotate, path: "/api/v1/system/master-key/rotate",
			body: `{"newMasterKey":"` + newKeyValue + `"}`, masterStepUp: true,
			setup: func(_ *testing.T, rt *Router, _ *store.DB) {
				WithMasterKeyRotation(&fakeMasterKeyRotator{rotatedAt: time.Now()}, "")(rt)
			},
		},
		{
			name: "pipeline oidc key", action: auditActionPipelineOIDCRotate, path: "/api/v1/pipelines/oidc/rotate-key",
			setup: func(_ *testing.T, rt *Router, _ *store.DB) {
				rt.SetOIDCRotator(&fakeOIDCRotator{res: oidc.RotationResult{OldKID: "old1", NewKID: "new1"}})
			},
			target: "new1",
		},
		{
			name: "node mesh key", action: auditActionMeshKeyRotate, path: "/api/v1/nodes/node_a/mesh/rotate-key",
			setup: func(t *testing.T, rt *Router, db *store.DB) {
				seedNode(t, db, "node_a", "alpha")
				k, _ := network.GeneratePrivateKey()
				pub, _ := k.PublicKey()
				rt.SetMesh(nil, &fakeMeshRotator{result: network.RotationResult{NodeID: "node_a", OldPublicKey: pub, NewPublicKey: pub}})
			},
			target: "node_a",
		},
		{
			name: "dek busy", action: auditActionEncryptionKeyRotate, path: "/api/v1/system/encryption-keys/rotate",
			body: `{"service":"web"}`, want: http.StatusConflict, stepUp: true, target: "web",
			setup: func(_ *testing.T, rt *Router, db *store.DB) {
				rt.SetEncryptionKeys(&fakeKeyRotator{rotateErr: secrets.ErrDEKRotationBusy}, db)
			},
		},
		{
			name: "mesh not supported", action: auditActionMeshKeyRotate, path: "/api/v1/nodes/node_a/mesh/rotate-key",
			want: http.StatusNotImplemented, target: "node_a",
			setup: func(t *testing.T, rt *Router, db *store.DB) {
				seedNode(t, db, "node_a", "alpha")
				rt.SetMesh(nil, &fakeMeshRotator{err: network.ErrRotationNotSupported})
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			tc.setup(t, rt, db)
			cookie := loginTestSession(t, rt, db)
			if tc.stepUp {
				keysStepUp(t, rt, cookie)
			}
			if tc.masterStepUp {
				masterKeyStepUp(t, rt, cookie)
			}
			want := tc.want
			if want == 0 {
				want = http.StatusOK
			}

			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, tc.path, tc.body))
			if rec.Code != want {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			entries, err := db.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
			if err != nil {
				t.Fatal(err)
			}
			var rows []store.AuditEntry
			for _, e := range entries {
				if e.Action == tc.action {
					rows = append(rows, e)
				}
			}
			if len(rows) != 1 {
				t.Fatalf("rows for %s = %d, want 1", tc.action, len(rows))
			}
			row := rows[0]
			if row.StatusCode != want || row.ActorID == "" {
				t.Errorf("row = %+v", row)
			}
			if tc.target != "" && !strings.Contains(row.Detail, tc.target) {
				t.Errorf("detail %q missing target %q", row.Detail, tc.target)
			}
			if strings.Contains(row.Detail+row.Path, newKeyValue) {
				t.Errorf("row leaks key material: %+v", row)
			}
		})
	}
}

func TestRotationAuditPerAppSecrets(t *testing.T) {
	const leak = "leaked-fixture-value"
	cases := []struct {
		name, action, target string
		run                  func(t *testing.T) (*store.DB, *httptest.ResponseRecorder)
	}{
		{
			name: "status webhook", action: auditActionStatusHookRotate,
			run: func(t *testing.T) (*store.DB, *httptest.ResponseRecorder) {
				webhookEnv(t)
				rt, db, cookie := newStatusRouter(t, 100)
				enableStatusPage(t, rt, cookie)
				recv := newStatusHookReceiver(t, http.StatusOK)
				id, _ := createStatusHook(t, rt, cookie, recv.srv.URL, `["incident_opened"]`)
				return db, apiDo(t, rt, cookie, http.MethodPost, "/api/v1/status-page/webhooks/"+id+"/rotate", "")
			},
		},
		{
			name: "vitals key", action: auditActionVitalsKeyRotate, target: "vitalsrot",
			run: func(t *testing.T) (*store.DB, *httptest.ResponseRecorder) {
				rt, db := newTestRouter(t)
				cookie := loginTestSession(t, rt, db)
				seedApp(t, db, "vitalsrot")
				return db, apiDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/vitalsrot/vitals/rotate-key", "")
			},
		},
		{
			name: "shared env secret", action: "shared_env.project.secret.rotate", target: "proj_1/DB_PASS",
			run: func(t *testing.T) (*store.DB, *httptest.ResponseRecorder) {
				rt, db, _, cookie := newRotationRouter(t)
				if err := db.SaveProject(t.Context(), store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-12-01T00:00:00Z"}); err != nil {
					t.Fatal(err)
				}
				if rec := rotationDo(t, rt, cookie, http.MethodPut, "/api/v1/projects/proj_1/env/secrets/DB_PASS", `{"value":"`+leak+`"}`); rec.Code != http.StatusNoContent {
					t.Fatalf("set = %d: %s", rec.Code, rec.Body.String())
				}
				return db, rotationDo(t, rt, cookie, http.MethodPost, "/api/v1/projects/proj_1/env/secrets/DB_PASS/rotate", `{"value":"`+leak+`-next"}`)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, rec := tc.run(t)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			entries, err := db.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
			if err != nil {
				t.Fatal(err)
			}
			var rows []store.AuditEntry
			for _, e := range entries {
				if e.Action == tc.action {
					rows = append(rows, e)
				}
			}
			if len(rows) != 1 {
				t.Fatalf("rows for %s = %d, want 1", tc.action, len(rows))
			}
			row := rows[0]
			if row.StatusCode != http.StatusOK || !strings.Contains(row.Detail, `"outcome":"ok"`) || row.ActorID == "" {
				t.Errorf("row = %+v", row)
			}
			if tc.target != "" && !strings.Contains(row.Detail, tc.target) {
				t.Errorf("detail %q missing target %q", row.Detail, tc.target)
			}
			if strings.Contains(row.Detail+row.Path, leak) {
				t.Errorf("row leaks a secret value: %+v", row)
			}
		})
	}
}
