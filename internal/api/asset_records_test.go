package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestParseAssetCSV(t *testing.T) {
	known := map[string]bool{"device/dev_1": true}
	head := strings.Join(assetCSVHeader, ",") + "\n"
	rows, problems, err := parseAssetCSV(strings.NewReader(head+
		"device,dev_1,router,'=SN1,2026-01-02,2028-01-02,R1,ops,100\n"+
		"device,dev_2,gone,,,,,,\n"+
		"device,dev_1,router,x,02/01/2026,,,,\n"), known, "now")
	if err != nil || len(rows) != 1 || rows[0].Serial != "=SN1" || len(problems) != 2 {
		t.Fatalf("rows = %+v, problems = %v, err = %v", rows, problems, err)
	}
	if _, _, err := parseAssetCSV(strings.NewReader("a,b\n"), known, "now"); err == nil {
		t.Fatal("wrong header accepted")
	}
}

func TestAssetRecordsGoWithTheirDevice(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)
	if err := f.db.CreateNetworkDevice(ctx, store.NetworkDevice{ID: "dev_1", Name: "r", Address: "10.0.0.1", Kind: "router", Status: store.NetworkDeviceUnknown, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SaveAssetRecords(ctx, []store.AssetRecord{{Kind: store.AssetDevice, ID: "dev_1", Serial: "SN", UpdatedAt: now}}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.DeleteNetworkDevice(ctx, "dev_1"); err != nil {
		t.Fatal(err)
	}
	if got, err := f.db.ListAssetRecords(ctx); err != nil || len(got) != 0 {
		t.Fatalf("records = %v, err = %v", got, err)
	}
}

func TestImportAssetRecordsSavesAllRowsOrNone(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveNode(ctx, store.Node{ID: "n1", Name: "n1", Status: store.NodeStatusOnline}); err != nil {
		t.Fatalf("seed node: %v", err)
	}
	head := strings.Join(assetCSVHeader, ",") + "\n"
	good := "server,n1,n1,SN1,,,,,\n"
	for _, tt := range []struct {
		name, body  string
		code, saved int
	}{
		{"one bad row", head + good + "server,missing,x,,,,,,\n", http.StatusUnprocessableEntity, 0},
		{"all good", head + good, http.StatusOK, 1},
	} {
		rec := patchDo(t, rt, cookie, http.MethodPost, "/api/v1/asset-records/import", tt.body)
		got, err := db.ListAssetRecords(ctx)
		if err != nil || rec.Code != tt.code || len(got) != tt.saved {
			t.Errorf("%s: status %d, records %v, err %v, body %s", tt.name, rec.Code, got, err, rec.Body.String())
		}
	}
}
