package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/supplychain"
)

func TestScanExceptionsVEX(t *testing.T) {
	rt, db, _, _ := newSupplyChainTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "web")
	exp := time.Now().Add(72 * time.Hour).UTC().Format(time.RFC3339)
	scCall(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/supply-chain/exceptions", `{"vuln_id":"CVE-2024-1","owner":"sec","reason":"no fix","expires_at":"`+exp+`"}`)

	rec := scCall(t, rt, cookie, http.MethodGet, "/api/v1/apps/web/supply-chain/vex", "")
	var doc supplychain.VEXDocument
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil || rec.Code != http.StatusOK || len(doc.Statements) != 1 {
		t.Fatalf("vex = %d %s (%v)", rec.Code, rec.Body.String(), err)
	}
	if rec := scCall(t, rt, cookie, http.MethodGet, "/api/v1/apps/web/supply-chain/vex?status=fixed", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad status = %d", rec.Code)
	}
}
