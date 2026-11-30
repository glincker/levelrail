package cpbackup

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/glincker/levelrail/internal/secrets"
)

func seedDEK(t *testing.T, e *drEnv, mk *secrets.MasterKey) {
	t.Helper()
	_, wrapped, err := mk.GenerateDEK()
	if err != nil {
		t.Fatal(err)
	}
	if err := e.db.SaveServiceDEK(context.Background(), "web", wrapped); err != nil {
		t.Fatal(err)
	}
}

func keyCheckFor(mk *secrets.MasterKey) *KeyCheck {
	return &KeyCheck{Source: "test", Fingerprint: mk.Fingerprint(), Unwraps: mk.CountUnwrappable}
}

func TestRestoreMasterKeyCheck(t *testing.T) {
	e := newDREnv(t)
	e.configure(nil)
	mk, _ := secrets.GenerateMasterKey()
	other, _ := secrets.GenerateMasterKey()
	seedDEK(t, e, mk)
	e.svc.MasterFingerprint = mk.Fingerprint
	m := e.backup()
	if m.MasterKeyFP != mk.Fingerprint() {
		t.Fatalf("manifest fingerprint = %q", m.MasterKeyFP)
	}
	live := filepath.Join(t.TempDir(), "levelrail.db")

	for name, kc := range map[string]*KeyCheck{
		"mismatched": keyCheckFor(other),
		"unopenable": {Problem: "the key service is not reachable from this shell"},
	} {
		rep, err := restoreFrom(t, e, m.Key, live, func(o *RestoreOptions) { o.DryRun = true; o.MasterKey = kc })
		if err != nil {
			t.Fatalf("%s key must only warn, got %v", name, err)
		}
		c := masterKeyCheck(t, rep)
		if !c.OK || !strings.HasPrefix(c.Detail, "warning:") {
			t.Fatalf("%s key check = %+v", name, c)
		}
	}
	rep, err := restoreFrom(t, e, m.Key, live, func(o *RestoreOptions) { o.DryRun = true; o.MasterKey = keyCheckFor(mk) })
	if err != nil || strings.HasPrefix(masterKeyCheck(t, rep).Detail, "warning:") {
		t.Fatalf("matching key dry run: %v, %+v", err, rep.Checks)
	}
}

func masterKeyCheck(t *testing.T, rep RestoreReport) Check {
	t.Helper()
	for _, c := range rep.Checks {
		if c.Name == "master_key" {
			return c
		}
	}
	t.Fatalf("no master_key check: %+v", rep.Checks)
	return Check{}
}

func TestStatusMasterKeyMissingWarning(t *testing.T) {
	e := newDREnv(t)
	missing := true
	e.svc.MasterKeyMissing = func(context.Context) bool { return missing }
	st, err := e.svc.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Warnings) == 0 || st.Warnings[0].Code != WarningMasterKeyMissing || !strings.Contains(st.Warnings[0].Message, "secrets are unreadable") {
		t.Fatalf("warnings = %+v", st.Warnings)
	}
	missing = false
	st, _ = e.svc.Status(context.Background())
	for _, w := range st.Warnings {
		if w.Code == WarningMasterKeyMissing {
			t.Fatal("warning shown with the original key back")
		}
	}
}

func TestRestoreMasterKeyCheckOldManifestWarns(t *testing.T) {
	e := newDREnv(t)
	e.configure(nil)
	mk, _ := secrets.GenerateMasterKey()
	seedDEK(t, e, mk)
	m := e.backup()
	if m.MasterKeyFP != "" {
		t.Fatal("manifest should omit the fingerprint when none is known")
	}
	live := filepath.Join(t.TempDir(), "levelrail.db")
	rep, err := restoreFrom(t, e, m.Key, live, func(o *RestoreOptions) { o.DryRun = true; o.MasterKey = keyCheckFor(mk) })
	if err != nil {
		t.Fatalf("old manifest restore: %v", err)
	}
	found := false
	for _, c := range rep.Checks {
		if c.Name == "master_key" && c.OK && strings.Contains(c.Detail, "warning") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no warning check: %+v", rep.Checks)
	}
}

func TestEscrowBackupKeyAndStaleness(t *testing.T) {
	e := newDREnv(t)
	e.configure(nil)
	ctx := context.Background()
	mk, _ := secrets.GenerateMasterKey()
	active := mk.Fingerprint()
	e.svc.MasterFingerprint = func() string { return active }
	files := map[string]string{BackupKeyFile: "AGE-SECRET-KEY-backup"}
	b, err := e.svc.BuildEscrow(ctx, EscrowInput{EscrowMaterial: EscrowMaterial{MasterKey: mk.String(), Files: files}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := OpenEscrow([]byte(b.Armored), []age.Identity{e.id})
	if err != nil || p.MissingBackupKey() || p.Files[BackupKeyFile] != "AGE-SECRET-KEY-backup" {
		t.Fatalf("payload = %+v, err = %v", p.Files, err)
	}
	old, err := e.svc.BuildEscrow(ctx, EscrowInput{EscrowMaterial: EscrowMaterial{MasterKey: mk.String()}})
	if err != nil {
		t.Fatal(err)
	}
	if p, err := OpenEscrow([]byte(old.Armored), []age.Identity{e.id}); err != nil || !p.MissingBackupKey() {
		t.Fatalf("bundle without the backup key: err = %v", err)
	}
	if staleWarning(t, e) {
		t.Fatal("fresh escrow flagged stale")
	}
	if err := e.svc.AckEscrow(ctx); err != nil {
		t.Fatal(err)
	}
	// A rotation commits through RotateServiceDEKs, which also clears the acknowledgement.
	next, _ := secrets.GenerateMasterKey()
	seedDEK(t, e, mk)
	if _, err := secrets.NewManager(e.db, mk).RotateMasterKey(ctx, next.String()); err != nil {
		t.Fatal(err)
	}
	active = next.Fingerprint()
	if !staleWarning(t, e) || !e.settings().EscrowAckedAt.IsZero() {
		t.Fatal("rotation did not flag the escrow as stale and clear the acknowledgement")
	}
	if _, err := e.svc.BuildEscrow(ctx, EscrowInput{EscrowMaterial: EscrowMaterial{MasterKey: next.String()}}); err != nil {
		t.Fatal(err)
	}
	if staleWarning(t, e) {
		t.Fatal("regenerated escrow still stale")
	}
}

func staleWarning(t *testing.T, e *drEnv) bool {
	t.Helper()
	st, err := e.svc.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range st.Warnings {
		if w.Code == "escrow_stale" {
			return true
		}
	}
	return false
}
