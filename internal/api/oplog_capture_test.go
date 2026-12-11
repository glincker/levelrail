package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

type oplogShipStub struct{}

func (oplogShipStub) WALShipStatus(string) (backup.WALShipStatus, bool) {
	return backup.WALShipStatus{}, false
}

func (oplogShipStub) OplogWindow(context.Context, string, string, time.Time) (backup.OplogWindow, error) {
	return backup.OplogWindow{}, nil
}

func TestEnableOplogCaptureRejectsNonS3Targets(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), testBrand(), db)
	rt.SetWALShipStatus(oplogShipStub{})
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "m", Engine: store.EngineMongoDB, Version: "7"}); err != nil {
		t.Fatalf("seed database: %v", err)
	}
	for id, target := range map[string]store.BackupTarget{
		"local":   {Endpoint: store.LocalEndpointScheme},
		"agent":   {Endpoint: store.AgentEndpointScheme + "n1"},
		"builtin": {Provider: store.ProviderBuiltin, Endpoint: "http://127.0.0.1:9000"},
	} {
		target.ID, target.Name, target.Bucket = id, id, "b"
		if target.Provider == "" {
			target.Provider = "aws"
		}
		if err := db.SaveBackupTarget(ctx, target); err != nil {
			t.Fatalf("seed target %s: %v", id, err)
		}
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/m/oplog-capture", `{"target_id":"`+id+`"}`))
		if rec.Code != http.StatusBadRequest && rec.Code != http.StatusNotFound {
			t.Errorf("%s target: status = %d, body %s", id, rec.Code, rec.Body)
		}
	}
	got, err := db.GetDesiredDatabase(ctx, "m")
	if err != nil || got.OplogTargetID != "" {
		t.Fatalf("capture enabled on %q, err %v", got.OplogTargetID, err)
	}
}
