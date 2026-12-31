package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"filippo.io/age"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/orphans"
	"github.com/glincker/levelrail/internal/rehydrate"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const rebuildUsage = `usage: levelrail rebuild --from s3://bucket --identity <file> [flags]

Rebuilds a lost server from its backup target: restores the keys and the control
plane database, then lists the app data to pull back. Stop the control plane
first. Credentials come from AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY.

Flags:
  --from string        the backup bucket, as s3://bucket
  --identity string    age identity file matching a backup and escrow recipient
  --escrow string      escrow bundle: a file or an s3://bucket/key (default: newest in the --from bucket)
  --install string     install id to rebuild, needed when the bucket holds several (see --list)
  --list               show the installs and backups in the bucket, change nothing
  --dry-run            verify the keys and the backup, change nothing
  --overwrite          replace an install that already holds users, apps or databases
  --force-install-id   accept a backup whose install id differs from this data directory
  --endpoint string    S3 endpoint URL (default: AWS_ENDPOINT_URL, then the AWS default)
  --region string      S3 region (default: AWS_REGION, then auto)
  --path-style         use path-style S3 addressing
`

type rebuildOptions struct {
	from, identity, escrow, install, endpoint, region string
	list, dryRun, overwrite, force, pathStyle         bool
}

func parseRebuildFlags(args []string) (rebuildOptions, error) {
	var o rebuildOptions
	fs := flag.NewFlagSet("rebuild", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	for p, name := range map[*string]string{&o.from: "from", &o.identity: "identity", &o.escrow: "escrow", &o.install: "install", &o.endpoint: "endpoint", &o.region: "region"} {
		fs.StringVar(p, name, "", "")
	}
	for p, name := range map[*bool]string{&o.list: "list", &o.dryRun: "dry-run", &o.overwrite: "overwrite", &o.force: "force-install-id", &o.pathStyle: "path-style"} {
		fs.BoolVar(p, name, false, "")
	}
	if err := fs.Parse(args); err != nil {
		return o, errors.New("invalid flags")
	}
	if !strings.HasPrefix(o.from, "s3://") || (!o.list && o.identity == "") {
		return o, errors.New("--from s3://bucket and --identity are required")
	}
	return o, nil
}

// runRebuild implements "levelrail rebuild". Nothing is written until the
// identity, the keys and the backup have all been verified together.
func runRebuild(ctx context.Context, args []string, dataDir string, stdout io.Writer, lookup func(string) (string, bool)) error {
	o, err := parseRebuildFlags(args)
	if err != nil {
		_, _ = fmt.Fprint(stdout, rebuildUsage)
		return err
	}
	say := func(format string, a ...any) { _, _ = fmt.Fprintf(stdout, format+"\n", a...) }
	u, err := url.Parse(o.from)
	if err != nil || u.Host == "" {
		return fmt.Errorf("invalid s3 URL %q", o.from)
	}
	bucket, err := openRestoreBucket(u.Host, o.endpoint, o.region, o.pathStyle, lookup)
	if err != nil {
		return err
	}
	installs, err := cpbackup.ListInstalls(ctx, bucket)
	if err != nil {
		return err
	}
	if o.list {
		for _, in := range installs {
			esc, err := cpbackup.LatestEscrowKey(ctx, bucket, in.InstallID)
			if err != nil {
				return err
			}
			say("%s: %d backups, newest %s, escrow bundle here: %t", in.InstallID, len(in.Backups), in.Backups[0].CreatedAt.Format(time.RFC3339), esc != "")
		}
		if len(installs) == 0 {
			return cpbackup.ErrNoBackups
		}
		return nil
	}
	chosen, err := pickInstall(installs, o.install)
	if err != nil {
		return err
	}
	cpbackup.SweepRestoreWork(dataDir)
	unlock, err := lockRestore(dataDir)
	if err != nil {
		return err
	}
	defer unlock()
	live := filepath.Join(dataDir, storeFilename)
	if inUse(ctx, live) {
		return errors.New("the control plane database is in use: stop the control plane first")
	}
	if !o.overwrite && !installEmpty(ctx, live) {
		return fmt.Errorf("%s already holds an install: nothing was changed. Pass --overwrite to replace it (the current files are kept beside it)", dataDir)
	}
	ids, err := cpbackup.ParseIdentityFile(o.identity)
	if err != nil {
		return err
	}
	escrow, err := loadRebuildEscrow(ctx, o, bucket, chosen.InstallID, ids, lookup)
	if err != nil {
		return err
	}
	check, tally, err := rebuildKeyCheck(ctx, dataDir, escrow, lookup)
	if err != nil {
		return err
	}
	src := cpbackup.NewBucketSource(bucket, chosen.Backups[0].Key)
	opts := cpbackup.RestoreOptions{LivePath: live, Identities: ids, DryRun: true, ForceInstallID: o.force, MasterKey: check}
	rep, err := cpbackup.Restore(ctx, src, opts)
	if err != nil {
		return err
	}
	if tally.total > 0 && tally.ok == 0 {
		return fmt.Errorf("the master key does not open any of the %d stored secrets in this backup (or none was supplied, see --escrow): nothing was changed", tally.total)
	}
	printRestoreReport(stdout, rep, false)
	if o.dryRun {
		say("dry run complete: the keys and the backup check out. Nothing was changed.")
		return nil
	}

	files := rebuildKeyFiles(escrow, dataDir, lookup)
	undo, err := installKeyFiles(files)
	if err != nil {
		return err
	}
	opts.DryRun = false
	var hold *restoreHold
	opts.BeforeInstall = func() error {
		if inUse(ctx, live) {
			return errors.New("the control plane started during the rebuild: stop it and retry")
		}
		var holdErr error
		hold, holdErr = openRestoreHold(ctx, dataDir, orphans.HoldKindRebuild, src)
		return holdErr
	}
	rep, err = cpbackup.Restore(ctx, src, opts)
	if err != nil {
		undo()
		return errors.Join(err, hold.failed())
	}
	say("")
	say("restored from install %s, backup %s", chosen.InstallID, rep.Manifest.CreatedAt.Format(time.RFC3339))
	say("  control plane database")
	if rep.Manifest.IncludesAlerting {
		say("  alerting database")
	}
	for _, f := range files {
		say("  %s", f.path)
	}
	say("")
	say("not restored:")
	say("  metrics history and logs: never part of a backup")
	if !rep.Manifest.IncludesAlerting {
		say("  alerting history: not in this backup")
	}
	if escrow == nil {
		say("  agent CA and app data backup key: no escrow bundle, so nodes must re-enroll and sealed app backups need the old key")
	} else {
		if _, ok := escrow.Files[agentCAKeyFilename]; !ok {
			say("  agent CA: not in the escrow bundle, nodes must re-enroll")
		}
		if escrow.MissingBackupKey() {
			say("  app data backup key: not in the escrow bundle, sealed app backups cannot be opened without the old key")
		}
	}
	reportRebuildData(ctx, live, say, lookup)
	say("")
	printUnknownContainers(ctx, stdout, live, false)
	say("")
	say("next, in order:")
	say("  1. start the control plane and sign in with your old account")
	say("  2. levelrail-cli control-plane rehydrate plan")
	say("  3. levelrail-cli control-plane rehydrate run --yes   (app data; failures are listed per resource)")
	say("  4. redeploy apps whose images were built on the old server")
	return nil
}

func pickInstall(installs []cpbackup.InstallBackups, want string) (cpbackup.InstallBackups, error) {
	for _, in := range installs {
		if in.InstallID == want {
			return in, nil
		}
	}
	switch {
	case len(installs) == 0:
		return cpbackup.InstallBackups{}, cpbackup.ErrNoBackups
	case want != "":
		return cpbackup.InstallBackups{}, fmt.Errorf("no backups of install %s in this bucket (see --list)", want)
	case len(installs) > 1:
		return cpbackup.InstallBackups{}, errors.New("the bucket holds backups of several installs: choose one with --install (see --list)")
	}
	return installs[0], nil
}

// installEmpty is true for no database or one nobody has used. Anything unreadable counts as in use.
func installEmpty(ctx context.Context, path string) bool {
	if _, err := os.Stat(path); err != nil {
		return os.IsNotExist(err)
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return false
	}
	defer func() { _ = db.Close() }()
	var n int
	err = db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM users) + (SELECT COUNT(*) FROM desired_services) + (SELECT COUNT(*) FROM desired_databases)`).Scan(&n)
	return err == nil && n == 0
}

// loadRebuildEscrow returns nil when no bundle was named and the bucket has none.
func loadRebuildEscrow(ctx context.Context, o rebuildOptions, bucket cpbackup.Bucket, installID string, ids []age.Identity, lookup func(string) (string, bool)) (*cpbackup.EscrowPayload, error) {
	from, key := o.escrow, ""
	switch {
	case from == "":
		var err error
		if key, err = cpbackup.LatestEscrowKey(ctx, bucket, installID); err != nil || key == "" {
			return nil, err
		}
	case strings.HasPrefix(from, "s3://"):
		u, err := url.Parse(from)
		if err != nil || u.Host == "" {
			return nil, fmt.Errorf("invalid s3 URL %q", from)
		}
		if bucket, err = openRestoreBucket(u.Host, o.endpoint, o.region, o.pathStyle, lookup); err != nil {
			return nil, err
		}
		key = strings.TrimPrefix(u.Path, "/")
	}
	var raw []byte
	if key == "" {
		data, err := os.ReadFile(from) //nolint:gosec // operator-supplied path
		if err != nil {
			return nil, fmt.Errorf("read escrow bundle: %w", err)
		}
		raw = data
	} else {
		rc, _, err := bucket.Get(ctx, key)
		if err != nil {
			return nil, fmt.Errorf("download escrow bundle: %w", err)
		}
		defer func() { _ = rc.Close() }()
		var buf bytes.Buffer
		if _, err := io.Copy(&buf, io.LimitReader(rc, 2<<20)); err != nil {
			return nil, fmt.Errorf("download escrow bundle: %w", err)
		}
		raw = buf.Bytes()
	}
	p, err := cpbackup.OpenEscrow(raw, ids)
	if err != nil {
		return nil, fmt.Errorf("open escrow bundle: %w", err)
	}
	if p.InstallID != installID {
		return nil, fmt.Errorf("the escrow bundle belongs to install %s, not %s", p.InstallID, installID)
	}
	return &p, nil
}

type keyTally struct{ ok, total int }

// rebuildKeyCheck checks the key the server will boot with, and records the outcome so rebuild can refuse.
func rebuildKeyCheck(ctx context.Context, dataDir string, escrow *cpbackup.EscrowPayload, lookup func(string) (string, bool)) (*cpbackup.KeyCheck, *keyTally, error) {
	check := restoreKeyCheck(ctx, dataDir)
	if escrow != nil {
		mk, err := secrets.LoadMasterKey(escrow.MasterKey)
		if err != nil {
			return nil, nil, errors.New("the master key in the escrow bundle is not readable")
		}
		if env, _ := lookup("APP_MASTER_KEY"); env != "" && check.Fingerprint != mk.Fingerprint() {
			return nil, nil, errors.New("APP_MASTER_KEY differs from the key in the escrow bundle: unset it or correct it")
		}
		check = &cpbackup.KeyCheck{Source: "the escrow bundle", Fingerprint: mk.Fingerprint(), Unwraps: mk.CountUnwrappable, MAC: mk.ManifestMAC}
	}
	tally := &keyTally{}
	unwrap := check.Unwraps
	if check.Source == "" || check.Problem != "" {
		// Still count the stored secrets, so a backup with secrets and no usable key is refused.
		check = &cpbackup.KeyCheck{Source: "nowhere"}
		unwrap = nil
	}
	check.Unwraps = func(wrapped [][]byte) int {
		tally.total, tally.ok = len(wrapped), 0
		if unwrap != nil {
			tally.ok = unwrap(wrapped)
		}
		return tally.ok
	}
	return check, tally, nil
}

type keyFile struct {
	path    string
	content string
}

// rebuildKeyFiles maps known escrow entries to their paths; unknown names are never written.
func rebuildKeyFiles(escrow *cpbackup.EscrowPayload, dataDir string, lookup func(string) (string, bool)) []keyFile {
	if escrow == nil {
		return nil
	}
	var out []keyFile
	if env, _ := lookup("APP_MASTER_KEY"); env == "" {
		if path, err := masterKeyPath(dataDir); err == nil {
			out = append(out, keyFile{path, escrow.MasterKey + "\n"})
		}
	}
	for _, name := range []string{agentCACertFilename, agentCAKeyFilename} {
		if v, ok := escrow.Files[name]; ok {
			out = append(out, keyFile{filepath.Join(dataDir, name), v})
		}
	}
	if v, ok := escrow.Files[cpbackup.BackupKeyFile]; ok {
		if path := backup.KeyFilePath(lookup, dataDir); path != "" {
			out = append(out, keyFile{path, v})
		}
	}
	return out
}

// installKeyFiles writes each file 0600, keeping an existing one as .pre-rebuild; undo puts them back.
func installKeyFiles(files []keyFile) (func(), error) {
	var done []func()
	undo := func() {
		for i := len(done) - 1; i >= 0; i-- {
			done[i]()
		}
	}
	stamp := time.Now().UTC().Format("20060102T150405.000")
	for _, f := range files {
		path, kept := f.path, ""
		if _, err := os.Stat(path); err == nil {
			kept = path + ".pre-rebuild-" + stamp
			if err := os.Rename(path, kept); err != nil {
				undo()
				return nil, fmt.Errorf("keep existing %s: %w", filepath.Base(path), err)
			}
		}
		done = append(done, func() {
			_ = os.Remove(path)
			if kept != "" {
				_ = os.Rename(kept, path)
			}
		})
		if err := os.WriteFile(path, []byte(f.content), 0o600); err != nil {
			undo()
			return nil, fmt.Errorf("write %s: %w", filepath.Base(path), err)
		}
	}
	return undo, nil
}

// reportRebuildData lists resources with nothing to restore, reading a copy so the restored file stays untouched.
func reportRebuildData(ctx context.Context, live string, say func(string, ...any), lookup func(string) (string, bool)) {
	rep, err := offlineDataPlan(ctx, live, lookup)
	if err != nil {
		say("  app data: could not be listed here (%v), use the rehydrate plan below", err)
		return
	}
	for _, it := range rep.Items {
		if it.Status != rehydrate.StatusPlanned {
			name := it.Database
			if it.Kind == rehydrate.KindVolume {
				name = it.App + "/" + it.Volume
			}
			say("  %s %s: %s", it.Kind, name, it.Reason)
		}
	}
	say("app data waiting to be restored: %d of %d databases and volumes", rep.Summary.Restorable, rep.Summary.Total)
}

func offlineDataPlan(ctx context.Context, live string, lookup func(string) (string, bool)) (rehydrate.Report, error) {
	cfg, err := rehydrate.ConfigFromEnv(lookup)
	if err != nil {
		return rehydrate.Report{}, err
	}
	data, err := os.ReadFile(live) //nolint:gosec // path built from the operator data dir
	if err != nil {
		return rehydrate.Report{}, err
	}
	dir, err := os.MkdirTemp(filepath.Dir(live), ".rebuild-plan-*")
	if err != nil {
		return rehydrate.Report{}, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	copied := filepath.Join(dir, storeFilename)
	if err := os.WriteFile(copied, data, 0o600); err != nil { //nolint:gosec // temp dir beside the operator's own database
		return rehydrate.Report{}, err
	}
	db, err := store.Open(ctx, copied)
	if err != nil {
		return rehydrate.Report{}, err
	}
	defer func() { _ = db.Close() }()
	return api.OfflineRehydratePlan(ctx, db, cfg, time.Now())
}
