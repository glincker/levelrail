package store

import (
	"context"
	"testing"
	"time"
)

func stateStamp(t *testing.T, db *DB, table string) string {
	t.Helper()
	var ts string
	if err := db.QueryRowContext(context.Background(), `SELECT updated_at FROM `+table+` WHERE id = 1`).Scan(&ts); err != nil {
		t.Fatalf("read %s stamp: %v", table, err)
	}
	return ts
}

func TestReplaceServedHosts_SkipsUnchanged(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	write := func(hosts ...string) string {
		if err := db.ReplaceServedHosts(ctx, hosts); err != nil {
			t.Fatalf("ReplaceServedHosts() error = %v", err)
		}
		time.Sleep(2 * time.Millisecond)
		return stateStamp(t, db, "served_hosts_state")
	}
	first := write("a.example.com")
	if got := write("a.example.com"); got != first {
		t.Errorf("unchanged hosts rewrote the row: %s then %s", first, got)
	}
	if got := write("b.example.com"); got == first {
		t.Error("changed hosts did not rewrite the row")
	}
}

func TestReplaceDomainConditions_SkipsUnchanged(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	conds := []DomainCondition{{Domain: "a.example.com", Code: DomainCondTuningDropped, Severity: DomainConditionDegraded, Message: "m"}}
	write := func(c []DomainCondition) string {
		if err := db.ReplaceDomainConditions(ctx, c); err != nil {
			t.Fatalf("ReplaceDomainConditions() error = %v", err)
		}
		time.Sleep(2 * time.Millisecond)
		return stateStamp(t, db, "domain_conditions_state")
	}

	first := write(conds)
	if got := write(conds); got != first {
		t.Errorf("unchanged conditions rewrote the row: %s then %s", first, got)
	}
	changed := write(nil)
	if changed == first {
		t.Error("changed conditions did not rewrite the row")
	}

	// A save after the last record needs fresh evidence even when nothing changed.
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"a.example.com"}}); err != nil {
		t.Fatalf("SaveDesiredService() error = %v", err)
	}
	now := time.Now().UTC()
	if err := db.SetDomainTLSCert(ctx, "a.example.com", now, now.Add(time.Hour)); err != nil {
		t.Fatalf("SetDomainTLSCert() error = %v", err)
	}
	time.Sleep(2 * time.Millisecond)
	afterCert := write(nil)
	if afterCert == changed {
		t.Error("certificate upload did not refresh the record")
	}
	if got := write(nil); got != afterCert {
		t.Error("record kept refreshing after the certificate was covered")
	}
	if err := db.SetDomainTuning(ctx, DomainTuning{Domain: "a.example.com", Preset: "api"}); err != nil {
		t.Fatalf("SetDomainTuning() error = %v", err)
	}
	time.Sleep(2 * time.Millisecond)
	if got := write(nil); got == afterCert {
		t.Error("tuning save did not refresh the record")
	}
}
