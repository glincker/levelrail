package main

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/store"
)

func TestRunRebuild(t *testing.T) {
	f := newDRFixture(t)
	other, err := cpbackup.GenerateIdentity(false)
	if err != nil {
		t.Fatal(err)
	}
	wrong := filepath.Join(t.TempDir(), "wrong.txt")
	if err := os.WriteFile(wrong, []byte(other.Secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	used := t.TempDir()
	if err := os.WriteFile(filepath.Join(used, storeFilename), []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	empty := t.TempDir()
	db, err := store.Open(context.Background(), filepath.Join(empty, storeFilename))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name, dir, identity string
		extra               []string
		wantErr, wantOut    string
		wantDB              bool
	}{
		{name: "list", dir: t.TempDir(), extra: []string{"--list"}, wantOut: "1 backups"},
		{name: "wrong key", dir: t.TempDir(), identity: wrong, wantErr: "identities"},
		{name: "non-empty refused", dir: used, identity: f.identity, wantErr: "--overwrite"},
		{name: "dry run", dir: t.TempDir(), identity: f.identity, extra: []string{"--dry-run"}, wantOut: "Nothing was changed"},
		{name: "fresh", dir: t.TempDir(), identity: f.identity, wantOut: "not restored:", wantDB: true},
		{name: "started but unused", dir: empty, identity: f.identity, wantOut: "next, in order", wantDB: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"--from", "s3://bk", "--endpoint", f.srv.URL, "--identity", tc.identity}, tc.extra...)
			live := filepath.Join(tc.dir, storeFilename)
			before, _ := os.ReadFile(live) //nolint:gosec // test path
			var out bytes.Buffer
			err := runRebuild(context.Background(), args, tc.dir, &out, s3Env)
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("err = %v, want %q\n%s", err, tc.wantErr, out.String())
			}
			if !strings.Contains(out.String(), tc.wantOut) {
				t.Errorf("output = %q, want %q", out.String(), tc.wantOut)
			}
			after, _ := os.ReadFile(live) //nolint:gosec // test path
			if changed := !bytes.Equal(before, after); changed != tc.wantDB {
				t.Errorf("database changed = %t, want %t", changed, tc.wantDB)
			}
		})
	}
}

func TestRunRebuildEscrowKeys(t *testing.T) {
	ctx := context.Background()
	f := newDRFixture(t)
	restored := t.TempDir()
	var out bytes.Buffer
	if err := runRestore(ctx, []string{"--from", "s3://bk/" + f.key, "--identity", f.identity, "--endpoint", f.srv.URL}, restored, &out, s3Env); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, filepath.Join(restored, storeFilename))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	master, err := cpbackup.GenerateIdentity(true)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(f.identity) //nolint:gosec // test path
	if err != nil {
		t.Fatal(err)
	}
	ids, err := cpbackup.ParseIdentityFile(f.identity)
	if err != nil || len(ids) == 0 || len(raw) == 0 {
		t.Fatal("identity fixture unusable", err)
	}
	svc := cpbackup.NewService(db, db, nil, restored, "v-test", cpbackup.DefaultOptions(), slog.New(slog.DiscardHandler))
	cfg, err := db.GetCPDRSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := svc.BuildEscrow(ctx, cpbackup.EscrowInput{
		EscrowMaterial: cpbackup.EscrowMaterial{MasterKey: master.Secret, Files: map[string]string{agentCAKeyFilename: "ca", "../evil": "x"}},
		Recipients:     cfg.Recipients,
	})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "escrow.age")
	if err := os.WriteFile(file, []byte(bundle.Armored), 0o600); err != nil {
		t.Fatal(err)
	}
	fresh := t.TempDir()
	if err := os.WriteFile(filepath.Join(fresh, masterKeyFilename), []byte("generated at first boot"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runRebuild(ctx, []string{"--from", "s3://bk", "--endpoint", f.srv.URL, "--identity", f.identity, "--escrow", file}, fresh, &out, s3Env); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	got, err := os.ReadFile(filepath.Join(fresh, masterKeyFilename)) //nolint:gosec // test path
	if err != nil || strings.TrimSpace(string(got)) != master.Secret {
		t.Fatal("master key not restored from escrow", err)
	}
	if kept, _ := filepath.Glob(filepath.Join(fresh, masterKeyFilename+".pre-rebuild-*")); len(kept) != 1 {
		t.Errorf("earlier master key not kept: %v", kept)
	}
	if strings.Contains(out.String(), master.Secret) {
		t.Error("output leaks the master key")
	}
	if _, err := os.Stat(filepath.Join(fresh, "..", "evil")); err == nil {
		t.Error("unknown escrow entry was written")
	}

	check, tally, err := rebuildKeyCheck(ctx, t.TempDir(), nil, s3Env)
	if err != nil {
		t.Fatal(err)
	}
	check.Unwraps([][]byte{{1}})
	if tally.total != 1 || tally.ok != 0 {
		t.Errorf("tally with no key = %+v, want a refusal", *tally)
	}
}
