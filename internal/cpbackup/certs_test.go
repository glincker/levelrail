package cpbackup

import (
	"context"
	"path/filepath"
	"testing"

	"filippo.io/age"

	"github.com/glincker/levelrail/internal/store"
)

func seedCertStore(t *testing.T, e *drEnv) {
	t.Helper()
	ctx := context.Background()
	for k, v := range map[string]string{
		"acme/test-ca/users/ops@example.test/ops.key":                "account-placeholder",
		"certificates/test-ca/app.example.test/app.example.test.crt": "cert-placeholder",
	} {
		if err := e.db.SaveCertStorageValue(ctx, k, []byte(v)); err != nil {
			t.Fatal(err)
		}
	}
}

func restoreStats(t *testing.T, e *drEnv, key string) (store.CertStats, RestoreReport) {
	t.Helper()
	live := filepath.Join(t.TempDir(), "levelrail.db")
	rep, err := Restore(context.Background(), NewBucketSource(newBucket(t, e.srv), key), RestoreOptions{LivePath: live, Identities: []age.Identity{e.id}})
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	st, err := store.CertStorageStatsFile(context.Background(), live)
	if err != nil {
		t.Fatal(err)
	}
	return st, rep
}

func TestBackupCarriesCertStoreAndRestoreReturnsIt(t *testing.T) {
	e := newDREnv(t)
	e.configure(nil)
	seedCertStore(t, e)

	m := e.backup()
	if m.Certs == nil || !m.Certs.Included || m.Certs.Entries != 2 || !m.Certs.ACMEAccount || m.Certs.Bytes == 0 {
		t.Fatalf("manifest certs = %+v", m.Certs)
	}
	st, rep := restoreStats(t, e, m.Key)
	if st.Entries != 2 || !st.ACMEAccount {
		t.Fatalf("restored cert store = %+v", st)
	}
	found := false
	for _, c := range rep.Checks {
		found = found || (c.Name == "certificates" && c.OK)
	}
	if !found {
		t.Error("restore report has no certificates check")
	}
}

func TestBackupLeavesCertStoreOutWhenSwitchedOff(t *testing.T) {
	e := newDREnv(t)
	e.configure(func(u *ConfigUpdate) { u.ExcludeCerts = true })
	seedCertStore(t, e)

	m := e.backup()
	if m.Certs == nil || m.Certs.Included || m.Certs.Entries != 0 {
		t.Fatalf("manifest certs = %+v", m.Certs)
	}
	if st, _ := restoreStats(t, e, m.Key); st.Entries != 0 {
		t.Fatalf("restored cert store = %+v, want empty", st)
	}
	if live, err := e.db.CertStorageStats(context.Background()); err != nil || live.Entries != 2 {
		t.Fatalf("live cert store = %+v, err %v; the running server must keep its certificates", live, err)
	}
}

func TestStatusAndPreflightReportCertStore(t *testing.T) {
	e := newDREnv(t)
	e.configure(nil)
	seedCertStore(t, e)
	m := e.backup()

	st, err := e.svc.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !st.IncludeCerts || st.Certs == nil || st.Certs.Entries != 2 || st.Certs.Bytes == 0 {
		t.Fatalf("status certs = include %v, %+v", st.IncludeCerts, st.Certs)
	}
	res, err := Preflight(context.Background(), newBucket(t, e.srv), PreflightOptions{MaxObjects: 100, MaxSnapshots: 5, Now: e.clock.Now(), Identities: []age.Identity{e.id}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Snapshots) != 1 || res.Snapshots[0].Key != m.Key || res.Snapshots[0].Certs == nil || !res.Snapshots[0].Certs.ACMEAccount {
		t.Fatalf("preflight snapshots = %+v", res.Snapshots)
	}
}
