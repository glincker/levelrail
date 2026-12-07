package cpbackup

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCopyBackup_SecondDestinationHoldsSameObjects(t *testing.T) {
	e := newDREnv(t)
	e.configure(func(u *ConfigUpdate) { u.CopyTargetID = "esc" })
	m := e.backup()

	got := e.srv2.Keys()
	if len(got) != 2 || got[0] != m.Key || got[1] != ManifestKey(m.Key) {
		t.Fatalf("second destination keys = %v", got)
	}
	a, _ := e.srv.Data(m.Key)
	b, _ := e.srv2.Data(m.Key)
	if string(a) != string(b) {
		t.Fatal("copy differs from the primary ciphertext")
	}
	s := e.settings()
	if s.CopyTargetID != "esc" || s.LastCopyKey != m.Key || s.LastCopyError != "" || s.LastCopyAt.IsZero() {
		t.Fatalf("settings = %+v", s)
	}
	st, err := e.svc.Status(context.Background())
	if err != nil || st.Copy == nil || st.Copy.Behind || st.Copy.TargetName != "esc" {
		t.Fatalf("status copy = %+v err %v", st.Copy, err)
	}
}

func TestCopyBackup_FailureKeepsPrimaryAndRaisesProblem(t *testing.T) {
	e := newDREnv(t)
	e.configure(func(u *ConfigUpdate) { u.CopyTargetID = "esc" })
	e.srv2.Close()
	m := e.backup()
	if m.Key == "" || e.settings().LastBackupError != "" {
		t.Fatal("primary backup must succeed when the copy fails")
	}
	s := e.settings()
	if s.LastCopyError == "" {
		t.Fatal("copy failure was not recorded")
	}
	if p := e.svc.Problem(e.clock.Now()); !strings.Contains(p, "second destination") {
		t.Fatalf("problem = %q", p)
	}
}

func TestCopyBackup_LagAlertAfterThreshold(t *testing.T) {
	e := newDREnv(t)
	e.configure(func(u *ConfigUpdate) { u.CopyTargetID = "esc" })
	e.backup()
	cfg := e.settings()
	cfg.LastCopyAt = cfg.LastBackupAt.Add(-time.Hour)
	if p := e.svc.copyProblem(cfg, cfg.LastBackupAt.Add(e.svc.Opts.CopyLag/2)); p != "" {
		t.Fatalf("inside the allowance: %q", p)
	}
	if p := e.svc.copyProblem(cfg, cfg.LastBackupAt.Add(e.svc.Opts.CopyLag*2)); p == "" {
		t.Fatal("expected a lag problem past the allowance")
	}
}

func TestUpdateConfig_RejectsSameCopyDestination(t *testing.T) {
	e := newDREnv(t)
	for _, id := range []string{"main", "alias"} {
		err := e.svc.UpdateConfig(context.Background(), ConfigUpdate{TargetID: "main", CopyTargetID: id})
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("copy to %q: err = %v", id, err)
		}
	}
}

func TestGameDayPreflight_ListsNewestAndChecksKey(t *testing.T) {
	e := newDREnv(t)
	e.svc.DrillIdentities = append(e.svc.DrillIdentities, e.id)
	e.configure(nil)
	e.backup()
	res, err := e.svc.GameDayPreflight(context.Background(), 1000, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Snapshots) != 1 || res.KeyCheck != KeyOpens {
		t.Fatalf("preflight = %+v", res)
	}
}
