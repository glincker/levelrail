// tag: cec7561b018b

package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/orphans"
	"github.com/glincker/levelrail/internal/secrets"
)

const restoreUsage = `usage: levelrail restore --from <s3://bucket/key | s3://bucket/prefix/ | file> --identity <file> [flags]

Restores an encrypted off-box control plane backup into the data directory.
Stop the control plane first. The current database is kept as levelrail.db.pre-restore.
A standby copy needs only the bucket: --from s3://bucket/cp-standby/ picks the newest copy that verifies.

Flags:
  --from string          backup to restore: an s3:// key, an s3:// prefix ending in / (newest backup or copy), or a local .db.age file
  --identity string      age identity file (the private key matching a backup recipient)
  --yes                  confirm a real restore from a cp-standby/ or cp-replica/ prefix
  --install-id string    install to restore from a copy prefix; needed when this server has no database
  --allow-skipped        restore from a prefix although some copies were passed over
  --allow-unsigned       restore a picked copy that the master key in place did not sign
  --clock-skew duration  how far in the future a backup time may be (default 10m)
  --dry-run              download, verify and decrypt only; never touch the live database
  --force-install-id     accept a backup taken by a different install
  --endpoint string      S3 endpoint URL (default: AWS_ENDPOINT_URL, then the AWS default)
  --region string        S3 region (default: AWS_REGION, then auto)
  --path-style           use path-style S3 addressing (MinIO and most self-hosted stores)
  --json                 print the report as JSON

Credentials for s3:// sources come from AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY.
The master key is not in a backup: restore it separately from your escrow bundle.
`

// runRestore implements "levelrail restore": verify, decrypt and atomically
// install an encrypted off-box control plane backup.
func runRestore(ctx context.Context, args []string, dataDir string, stdout io.Writer, lookup func(string) (string, bool)) error {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	from := fs.String("from", "", "")
	identity := fs.String("identity", "", "")
	dryRun := fs.Bool("dry-run", false, "")
	force := fs.Bool("force-install-id", false, "")
	endpoint := fs.String("endpoint", "", "")
	region := fs.String("region", "", "")
	pathStyle := fs.Bool("path-style", false, "")
	asJSON := fs.Bool("json", false, "")
	yes := fs.Bool("yes", false, "")
	installID := fs.String("install-id", "", "")
	allowSkipped := fs.Bool("allow-skipped", false, "")
	allowUnsigned := fs.Bool("allow-unsigned", false, "")
	skew := fs.Duration("clock-skew", cpbackup.DefaultClockSkew, "")
	if err := fs.Parse(args); err != nil {
		_, _ = fmt.Fprint(stdout, restoreUsage)
		return errors.New("invalid flags")
	}
	if *from == "" || *identity == "" {
		_, _ = fmt.Fprint(stdout, restoreUsage)
		return errors.New("--from and --identity are required")
	}
	ids, err := cpbackup.ParseIdentityFile(*identity)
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
	opts := cpbackup.RestoreOptions{LivePath: live, Identities: ids, DryRun: *dryRun, ForceInstallID: *force, MasterKey: restoreKeyCheck(ctx, dataDir), ClockSkew: *skew}
	pick, err := restoreSource(ctx, *from, *endpoint, *region, *pathStyle, *installID, lookup, opts)
	if !*asJSON {
		for _, n := range pick.notes {
			_, _ = fmt.Fprintln(stdout, n)
		}
	}
	if err == nil && pick.copy != nil && !*dryRun {
		err = confirmCopy(ctx, *pick.copy, live, confirmation{named: pick.named, yes: *yes, allowSkipped: *allowSkipped, allowUnsigned: *allowUnsigned, keyLoaded: opts.MasterKey.MAC != nil})
	}
	if err != nil {
		if *asJSON {
			refused := cpbackup.RestoreReport{DryRun: *dryRun, Skipped: pick.skipped}
			if pick.copy != nil {
				refused.Source = pick.copy.Key
			}
			err = errors.Join(err, json.NewEncoder(stdout).Encode(refused))
		}
		return err
	}
	src := pick.src
	if pick.copy != nil {
		opts.Pin = pick.copy.Pin
	} else if !*dryRun {
		// Warn before the swap, and hold the restore to the manifest just described.
		m, err := src.ReadManifest(ctx)
		if err != nil {
			return err
		}
		_, signed, err := cpbackup.Origin(m, opts.MasterKey)
		if err != nil {
			return err
		}
		opts.Pin = cpbackup.PinOf(m)
		if !signed && !*asJSON {
			_, _ = fmt.Fprintln(stdout, "WARNING: NOT SIGNED by a master key in place: its origin and time are unverified.")
		}
	}
	if !*dryRun {
		if inUse(ctx, live) {
			return errors.New("the control plane database is in use: stop the control plane before restoring, or use --dry-run")
		}
		_, _ = fmt.Fprintln(stdout, "WARNING: the control plane must be stopped while restoring.")
	}
	var hold *restoreHold
	opts.BeforeInstall = func() error {
		if inUse(ctx, live) {
			return errors.New("the control plane database became busy during the restore: stop the control plane and retry")
		}
		var holdErr error
		hold, holdErr = openRestoreHold(ctx, dataDir, orphans.HoldKindRestore, src)
		return holdErr
	}
	rep, err := cpbackup.Restore(ctx, src, opts)
	rep.Skipped = pick.skipped
	if err != nil {
		err = errors.Join(err, hold.failed())
	}
	if *asJSON {
		if encErr := json.NewEncoder(stdout).Encode(rep); encErr != nil && err == nil {
			err = encErr
		}
	} else {
		printRestoreReport(stdout, rep, err == nil)
		switch {
		case err != nil:
		case rep.DryRun:
			printNewerContainers(ctx, stdout, live, rep.Manifest.CreatedAt)
		default:
			printUnknownContainers(ctx, stdout, live, false)
		}
	}
	return err
}

// openRestoreHold leaves the after restore marker for an encrypted backup, with the time its manifest names.
func openRestoreHold(ctx context.Context, dataDir, kind string, src cpbackup.Source) (*restoreHold, error) {
	var at *time.Time
	if m, err := src.ReadManifest(ctx); err == nil {
		at = &m.CreatedAt
	}
	return openHold(dataDir, kind, at)
}

func printRestoreReport(w io.Writer, rep cpbackup.RestoreReport, ok bool) {
	for _, c := range rep.Checks {
		_, _ = fmt.Fprintf(w, "ok      %s: %s\n", c.Name, c.Detail)
	}
	switch {
	case !ok:
	case rep.DryRun:
		_, _ = fmt.Fprintln(w, "dry run complete: the backup downloads, decrypts and passes every check. The live database was not touched.")
	default:
		if rep.PreRestore != "" {
			_, _ = fmt.Fprintf(w, "previous database kept as %s\n", rep.PreRestore)
		}
		if rep.PreRestoreAlerting != "" {
			_, _ = fmt.Fprintf(w, "previous alerting database kept as %s\n", rep.PreRestoreAlerting)
		}
		_, _ = fmt.Fprintln(w, "restored. Make sure the master key is in place (master.key in the data directory or APP_MASTER_KEY), then start the control plane.")
		_, _ = fmt.Fprintf(w, "source %s, taken %s\n", rep.Source, rep.Manifest.CreatedAt.UTC().Format(time.RFC3339))
		_, _ = fmt.Fprintln(w, "warning: tokens, sessions and users removed after that time are valid again. Rotate or revoke them after the server starts.")
	}
}

// restorePick is what --from resolved to.
type restorePick struct {
	src cpbackup.Source
	// notes tell the operator what was picked and what else exists.
	notes   []string
	skipped []string
	// copy is set when a standby or replica copy was chosen from a prefix.
	copy *cpbackup.SlotCopy
	// named is true when the operator named the install, in the prefix or by flag.
	named bool
}

func restoreSource(ctx context.Context, from, endpoint, region string, pathStyle bool, installID string, lookup func(string) (string, bool), opts cpbackup.RestoreOptions) (restorePick, error) {
	if !strings.HasPrefix(from, "s3://") {
		return restorePick{src: cpbackup.NewFileSource(from)}, nil
	}
	u, err := url.Parse(from)
	if err != nil || u.Host == "" {
		return restorePick{}, fmt.Errorf("invalid s3 URL %q", from)
	}
	client, err := openRestoreBucket(u.Host, endpoint, region, pathStyle, lookup)
	if err != nil {
		return restorePick{}, err
	}
	key := strings.TrimPrefix(u.Path, "/")
	if key != "" && !strings.HasSuffix(key, "/") {
		return restorePick{src: cpbackup.NewBucketSource(client, key)}, nil
	}
	if cpbackup.IsSlotPrefix(key) {
		return pickCopy(ctx, client, key, installID, opts)
	}
	if key == "" {
		key = cpbackup.Prefix + "/"
	}
	latest, err := cpbackup.LatestKey(ctx, client, key)
	if errors.Is(err, cpbackup.ErrNoBackups) {
		return restorePick{notes: newerCopyNotes(ctx, client, u.Host, "", time.Time{})}, err
	}
	if err != nil {
		return restorePick{}, err
	}
	pick := restorePick{src: cpbackup.NewBucketSource(client, latest)}
	if id, ts, err := cpbackup.ParseKey(latest); err == nil {
		pick.notes = newerCopyNotes(ctx, client, u.Host, id, ts)
	}
	return pick, nil
}

func pickCopy(ctx context.Context, b cpbackup.Bucket, prefix, installID string, opts cpbackup.RestoreOptions) (restorePick, error) {
	parts := strings.Split(strings.TrimSuffix(prefix, "/"), "/")
	named := len(parts) > 1 || installID != ""
	if installID != "" {
		if len(parts) > 1 && parts[1] != installID {
			return restorePick{}, fmt.Errorf("--install-id %s differs from the install in the prefix", installID)
		}
		prefix = parts[0] + "/" + installID + "/"
	}
	slot, err := cpbackup.LatestSlot(ctx, b, prefix, opts)
	pick := restorePick{skipped: slot.Skipped, named: named}
	for _, why := range slot.Skipped {
		pick.notes = append(pick.notes, "skipped a copy: "+why)
	}
	if err != nil {
		return pick, err
	}
	pick.copy, pick.src = &slot, cpbackup.NewBucketSource(b, slot.Key)
	signed := "signed by this master key"
	if !slot.Authenticated {
		signed = "NOT SIGNED"
	}
	pick.notes = append(pick.notes, "install id: "+slot.InstallID,
		fmt.Sprintf("source: %s, claimed time %s (%s ago), %s", slot.Key, slot.CreatedAt.UTC().Format(time.RFC3339), time.Since(slot.CreatedAt).Round(time.Second), signed))
	return pick, nil
}

// confirmation is what the operator agreed to on the command line.
type confirmation struct {
	named, yes, allowSkipped, allowUnsigned, keyLoaded bool
}

// lockRestore takes the restore lock of dataDir, creating the directory on a fresh server.
func lockRestore(dataDir string) (func(), error) {
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	return cpbackup.LockRestore(dataDir)
}

// confirmCopy refuses a real restore of a picked copy until the operator has confirmed the pick.
func confirmCopy(ctx context.Context, slot cpbackup.SlotCopy, live string, c confirmation) error {
	switch {
	case c.keyLoaded && !slot.Authenticated && !c.allowUnsigned:
		return fmt.Errorf("%s is NOT SIGNED by the master key in place: rerun with --allow-unsigned only if you trust the bucket", slot.Key)
	case !c.named && cpbackup.LocalInstallID(ctx, live) == "":
		return fmt.Errorf("this server has no database to compare with: check the install id and rerun with --install-id %s", slot.InstallID)
	case len(slot.Skipped) > 0 && !c.allowSkipped:
		return fmt.Errorf("%d copies were passed over (listed by --dry-run): rerun with --allow-skipped to restore %s anyway", len(slot.Skipped), slot.Key)
	case !c.yes:
		return fmt.Errorf("nothing was changed: check the source %s and its claimed time, then rerun with --yes", slot.Key)
	}
	return nil
}

// newerCopyNotes names standby or replica copies taken after the backup about to be used.
// It only informs, so a listing error says nothing.
func newerCopyNotes(ctx context.Context, b cpbackup.Bucket, bucket, installID string, after time.Time) []string {
	var notes []string
	for _, prefix := range []string{cpbackup.StandbyPrefix + "/", cpbackup.ReplicaPrefix + "/"} {
		if installID != "" {
			prefix += installID + "/"
		}
		copies, _, err := cpbackup.ListSlots(ctx, b, prefix)
		if err != nil || len(copies) == 0 || !copies[0].CreatedAt.After(after) {
			continue
		}
		notes = append(notes, fmt.Sprintf("note: a copy claiming time %s is newer than the newest full backup; to use it run with --from s3://%s/%s",
			copies[0].CreatedAt.UTC().Format(time.RFC3339), bucket, prefix))
	}
	return notes
}

// openRestoreBucket opens an s3 bucket with credentials from the environment, for offline restores.
func openRestoreBucket(bucket, endpoint, region string, pathStyle bool, lookup func(string) (string, bool)) (*objectstore.Client, error) {
	get := func(k string) string { v, _ := lookup(k); return v }
	if endpoint == "" {
		endpoint = get("AWS_ENDPOINT_URL")
	}
	if region == "" {
		region = get("AWS_REGION")
	}
	if region == "" {
		region = "auto"
	}
	if get("AWS_ACCESS_KEY_ID") == "" || get("AWS_SECRET_ACCESS_KEY") == "" {
		return nil, errors.New("set AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY to read from s3://")
	}
	client, err := objectstore.New(objectstore.Config{
		Endpoint: endpoint, Region: region, Bucket: bucket,
		AccessKeyID: get("AWS_ACCESS_KEY_ID"), SecretAccessKey: get("AWS_SECRET_ACCESS_KEY"),
		PathStyle: pathStyle || endpoint != "", HTTPClient: &http.Client{Timeout: 30 * time.Minute},
	})
	if err != nil {
		return nil, fmt.Errorf("open bucket: %w", err)
	}
	return client, nil
}

// inUse reports whether another process holds the database open for writing.
func inUse(ctx context.Context, path string) bool {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=rw&_pragma=busy_timeout(0)")
	if err != nil {
		return false
	}
	defer func() { _ = db.Close() }()
	conn, err := db.Conn(ctx)
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, "BEGIN EXCLUSIVE"); err != nil {
		return strings.Contains(err.Error(), "locked") || strings.Contains(err.Error(), "busy")
	}
	_, _ = conn.ExecContext(ctx, "ROLLBACK")
	return false
}

// restoreKeyCheck loads the master key the restored database will start with, the
// same way boot does. Any failure becomes a warning: the restore never stops on it.
func restoreKeyCheck(ctx context.Context, dataDir string) *cpbackup.KeyCheck {
	source := "APP_MASTER_KEY"
	var serialized string
	if v := os.Getenv("APP_MASTER_KEY"); v != "" {
		serialized = v
	} else {
		path, err := masterKeyPath(dataDir)
		if err != nil {
			return &cpbackup.KeyCheck{Problem: err.Error()}
		}
		raw, err := os.ReadFile(path) //nolint:gosec // operator-controlled data directory path
		if os.IsNotExist(err) {
			return &cpbackup.KeyCheck{}
		}
		if err != nil {
			return &cpbackup.KeyCheck{Problem: fmt.Sprintf("read %s: %v", path, err)}
		}
		serialized, source = string(raw), path
	}
	plain, err := openMasterKeyMaterial(ctx, serialized, os.Getenv)
	if err != nil {
		return &cpbackup.KeyCheck{Problem: fmt.Sprintf("open the key from %s: %v", source, err)}
	}
	mk, err := secrets.LoadMasterKey(plain)
	if err != nil {
		return &cpbackup.KeyCheck{Problem: fmt.Sprintf("load the key from %s: %v", source, err)}
	}
	return &cpbackup.KeyCheck{Source: source, Fingerprint: mk.Fingerprint(), Unwraps: mk.CountUnwrappable, MAC: mk.ManifestMAC}
}
