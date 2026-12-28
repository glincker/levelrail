package supplychain

import (
	"errors"
	"testing"
	"time"
)

func TestBuildVEX_OmitsExpiredAndCarriesReason(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	list := []Exception{
		{VulnID: "CVE-2026-2", Owner: "o", Reason: "no fix yet", ExpiresAt: now.Add(time.Hour)},
		{VulnID: "CVE-2026-1", Owner: "o", Reason: "old", ExpiresAt: now.Add(-time.Hour)},
	}
	doc, err := BuildVEX("web", "", "", list, now)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Context == "" || doc.ID == "" || doc.Author == "" || doc.Version != 1 || len(doc.Statements) != 1 {
		t.Fatalf("doc = %+v", doc)
	}
	st := doc.Statements[0]
	if st.Vulnerability.Name != "CVE-2026-2" || st.Status != VEXAffected || st.ActionStatement != "Risk accepted: no fix yet" || st.Products[0].ID != "pkg:generic/web" {
		t.Fatalf("statement = %+v", st)
	}
	doc, err = BuildVEX("web", "pkg:oci/web", VEXNotAffected, list, now)
	if err != nil || doc.Statements[0].ImpactStatement != "no fix yet" || doc.Statements[0].Products[0].ID != "pkg:oci/web" {
		t.Fatalf("not_affected = %+v (%v)", doc.Statements, err)
	}
	if _, err := BuildVEX("web", "", "fixed", list, now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad status err = %v", err)
	}
}
