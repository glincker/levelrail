package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/integrity"
	"github.com/glincker/levelrail/internal/orphans"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spec"
)

// No test of this package may ask a real Docker daemon what runs on the machine.
func init() {
	listLocalContainers = func(context.Context) ([]docker.ContainerState, error) { return nil, nil }
}

func holdStateIn(t *testing.T, dataDir string) *orphans.Hold {
	t.Helper()
	h, err := orphans.NewHoldStore(dataDir).Read()
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestSwapWithHold(t *testing.T) {
	boom := errors.New("boom")
	live := func(dir string) string { return filepath.Join(dir, storeFilename) }
	tests := map[string]struct {
		swap     func(dir string) error
		wantErr  bool
		wantHeld bool
	}{
		"swapped":                    {func(string) error { return nil }, false, true},
		"failed, old database stays": {func(string) error { return boom }, true, false},
		"failed, database is gone":   {func(dir string) error { return errors.Join(boom, os.Remove(live(dir))) }, true, true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(live(dir), []byte("db"), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := swapWithHold(dir, orphans.HoldKindRestoreDB, nil, func() error {
				if holdStateIn(t, dir) == nil {
					t.Error("the marker must exist before the swap")
				}
				return tc.swap(dir)
			})
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error %v", err, tc.wantErr)
			}
			if held := holdStateIn(t, dir) != nil; held != tc.wantHeld {
				t.Fatalf("held = %v, want %v", held, tc.wantHeld)
			}
		})
	}
}

func TestSwapWithHold_NoMarkerNoRestore(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, orphans.HoldFilename), 0o750); err != nil {
		t.Fatal(err)
	}
	_, err := swapWithHold(dir, orphans.HoldKindRestoreDB, nil, func() error {
		t.Error("swapped without a marker")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "nothing was restored") {
		t.Fatalf("err = %v", err)
	}
}

func TestRestoreSnapshot_LeavesOneMarkerAndDryRunNone(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	_, info := seedSnapshot(t, dataDir)
	var out bytes.Buffer
	if err := runRestoreSnapshot(ctx, []string{"--dry-run", info.Name}, dataDir, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if h := holdStateIn(t, dataDir); h != nil {
		t.Fatalf("a dry run left the marker %+v", h)
	}
	if err := runRestoreSnapshot(ctx, []string{"--yes", info.Name}, dataDir, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	h := holdStateIn(t, dataDir)
	if h == nil || h.ClosedAt != nil || h.BackupAt == nil || !h.BackupAt.Equal(info.CreatedAt.Truncate(time.Second)) {
		t.Fatalf("hold = %+v, want it open with the snapshot's time %s", h, info.CreatedAt)
	}
}

func TestApplyStagedRestore_LeavesAMarker(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	if applied, err := applyStagedRestore(ctx, dataDir); applied != nil || err != nil || holdStateIn(t, dataDir) != nil {
		t.Fatalf("nothing staged: applied = %+v, err = %v, want no marker", applied, err)
	}
	_, info := seedSnapshot(t, dataDir)
	if _, err := integrity.Stage(ctx, dataDir, info.Name, "ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	applied, err := applyStagedRestore(ctx, dataDir)
	if err != nil || applied == nil {
		t.Fatalf("applied = %+v, err = %v", applied, err)
	}
	if h := holdStateIn(t, dataDir); h == nil || h.Kind != orphans.HoldKindStaged {
		t.Fatalf("hold = %+v, want a staged restore", h)
	}
}

// A stage that stays behind would swap the database on some later restart.
func TestApplyStagedRestore_DropsTheStageWithoutAMarker(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	_, info := seedSnapshot(t, dataDir)
	if _, err := integrity.Stage(ctx, dataDir, info.Name, "ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dataDir, orphans.HoldFilename), 0o750); err != nil {
		t.Fatal(err)
	}
	applied, err := applyStagedRestore(ctx, dataDir)
	if applied != nil || err == nil || !strings.Contains(err.Error(), "stage it again") {
		t.Fatalf("applied = %+v, err = %v, want a refusal that says so", applied, err)
	}
	if p, err := integrity.ReadPending(dataDir); p != nil || err != nil {
		t.Fatalf("pending = %+v, %v, want none", p, err)
	}
}

func TestWarnRestorePoint(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none.db")
	for name, tc := range map[string]struct {
		current int
		warns   bool
	}{"database kept": {5, false}, "database replaced": {6, true}, "schema unknown": {-1, true}} {
		var out bytes.Buffer
		warnRestorePoint(context.Background(), &out, tc.current, 5, missing)
		if got := strings.Contains(out.String(), "APP_ORPHAN_REAPER=off"); got != tc.warns {
			t.Errorf("%s: output = %q", name, out.String())
		}
	}
}

func TestRestoreContainerLists(t *testing.T) {
	at := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	c := func(name, instance string, created time.Time) docker.ContainerState {
		return docker.ContainerState{Name: name, Created: created, Labels: map[string]string{spec.InstanceLabelKey: instance}}
	}
	known := application.ContainerName("web", "img:v1", "")
	newer := application.ContainerName("newer", "img:v1", "")
	all := []docker.ContainerState{
		c(known, "inst", at.Add(-time.Hour)), c(newer, "inst", at.Add(time.Hour)),
		c("db-pg", "inst", at.Add(-time.Hour)), c("db-late", "inst", at.Add(time.Hour)),
		c(newer, "someone-else", at.Add(time.Hour)),
	}
	names := func(list []docker.ContainerState) string {
		var out []string
		for _, s := range list {
			out = append(out, s.Name)
		}
		return strings.Join(out, " ")
	}
	want := newer + " db-late"
	k := knownNames{instanceID: "inst", apps: map[string]bool{"web": true}, databases: map[string]bool{"pg": true}}
	if got := names(unknownContainers(all, k)); got != want {
		t.Errorf("unknown = %q, want %q", got, want)
	}
	if got := names(newerContainers(all, "inst", at)); got != want {
		t.Errorf("newer = %q, want %q", got, want)
	}
	if got := unknownContainers(all, knownNames{}); len(got) != 0 {
		t.Errorf("without an instance id = %q, want no guess", names(got))
	}
}
