package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestScanException_CreateListDeleteWithAuditEvents(t *testing.T) {
	rt, db, _, _ := newSupplyChainTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "web")
	base := "/api/v1/apps/web/supply-chain/exceptions"
	exp := time.Now().Add(72 * time.Hour).UTC().Format(time.RFC3339)

	if rec := scCall(t, rt, cookie, http.MethodPost, base, `{"vuln_id":"CVE-2024-1","owner":"","reason":"r","expires_at":"`+exp+`"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing owner status = %d", rec.Code)
	}
	late := time.Now().AddDate(1, 0, 0).UTC().Format(time.RFC3339)
	if rec := scCall(t, rt, cookie, http.MethodPost, base, `{"vuln_id":"CVE-2024-1","owner":"o","reason":"r","expires_at":"`+late+`"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("too long status = %d", rec.Code)
	}
	rec := scCall(t, rt, cookie, http.MethodPost, base, `{"vuln_id":"CVE-2024-1","owner":"sec","reason":"no fix","expires_at":"`+exp+`"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	var made scanExceptionResource
	_ = json.Unmarshal(rec.Body.Bytes(), &made)
	rec = scCall(t, rt, cookie, http.MethodGet, base, "")
	var list scanExceptionList
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Exceptions) != 1 || list.MaxDays != 90 {
		t.Fatalf("list = %+v (%v)", list, err)
	}
	if rec := scCall(t, rt, cookie, http.MethodDelete, base+"/nope", ""); rec.Code != http.StatusNotFound {
		t.Errorf("delete unknown = %d", rec.Code)
	}
	if rec := scCall(t, rt, cookie, http.MethodDelete, base+"/"+made.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d", rec.Code)
	}
	events, _ := db.ListAppEvents(context.Background(), "web", nil, time.Time{}, nil, 10)
	var added, removed bool
	for _, e := range events {
		added = added || e.Kind == store.AppEventScanExceptionAdded
		removed = removed || e.Kind == store.AppEventScanExceptionRemoved
	}
	if !added || !removed {
		t.Errorf("audit events missing: %+v", events)
	}
}
