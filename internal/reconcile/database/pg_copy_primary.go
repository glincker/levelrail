package database

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/dbaccess"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// CopyReadUser is the login read_url carries: it can read and nothing else.
	CopyReadUser = "lr_read"
	// CopyReadSecretKey exists only once that login does.
	CopyReadSecretKey = "READ_PASSWORD"

	copyAuthMount  = "/lr-auth"
	copyPassfile   = copyAuthMount + "/pgpass"
	copySlotPrefix = "lr_copy_"
	copyMinCapMB   = 64
)

var errPrimaryAbsent = errors.New("the primary is not running, its replication slot cannot be dropped yet")

var copySecretText = regexp.MustCompile(`(?i)SCRAM-SHA-256\$[^'\s]*|password\s+'[^']*'`)

// execFailed logs the engine's own output and returns text that is safe to show.
func (c *CopyController) execFailed(what string, err error) error {
	// ref: 620ab3822aca
	slog.Warn("reconcile: database copy step failed", slog.String("database", c.cfg.Database), slog.String("zone", c.cfg.Zone),
		slog.String("step", what), slog.String("error", copySecretText.ReplaceAllString(err.Error(), "[redacted]")))
	return errors.New(what + " failed, see the server log")
}

func (c *CopyController) primarySQL(ctx context.Context, id, what, sql string) (string, error) {
	out, err := execOutput(ctx, c.cfg.Primary, id, copyPsql, sql)
	if err != nil {
		return "", c.execFailed(what, err)
	}
	return out, nil
}

func (c *CopyController) storedPassword(ctx context.Context, key string) (password string, stored bool, err error) {
	if c.cfg.Secrets == nil {
		return "", false, errors.New("secrets are not configured, a copy needs them for its passwords")
	}
	if stored, err = c.cfg.Secrets.Exists(ctx, c.cfg.Database, key); err != nil {
		return "", false, fmt.Errorf("check %s: %w", key, err)
	}
	if !stored {
		password, err = dbaccess.GeneratePassword()
		return password, false, err
	}
	if password, err = c.cfg.Secrets.Resolve(ctx, c.cfg.Database, key); err != nil {
		return "", false, fmt.Errorf("resolve %s: %w", key, err)
	}
	return password, true, nil
}

// ensureReadLogin keeps the read only login on the writer. The secret is stored
// after the role exists, so its presence means the login works.
func (c *CopyController) ensureReadLogin(ctx context.Context) error {
	if c.cfg.Primary == nil {
		return nil
	}
	state, err := c.cfg.Primary.InspectByName(ctx, containerName(c.cfg.Database))
	if err != nil || state == nil || !state.Running {
		return nil //nolint:nilerr // primaryReady reports why the writer is unavailable
	}
	password, stored, err := c.storedPassword(ctx, CopyReadSecretKey)
	if err != nil {
		return err
	}
	if stored {
		found, err := c.primarySQL(ctx, state.ID, "checking the read login", "SELECT 1 FROM pg_roles WHERE rolname = "+dbaccess.QuoteLiteral(CopyReadUser)+";\n")
		if err != nil || strings.TrimSpace(found) == "1" {
			return err
		}
	}
	verifier, err := dbaccess.ScramVerifier(password)
	if err != nil {
		return err
	}
	role := dbaccess.QuoteIdent(CopyReadUser)
	sql := fmt.Sprintf(`DO $do$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = %[2]s) THEN CREATE ROLE %[1]s; END IF; END $do$;
ALTER ROLE %[1]s WITH LOGIN INHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD %[3]s;
ALTER ROLE %[1]s SET default_transaction_read_only = on;
GRANT pg_read_all_data TO %[1]s;
`, role, dbaccess.QuoteLiteral(CopyReadUser), dbaccess.QuoteLiteral(verifier))
	if _, err := c.primarySQL(ctx, state.ID, "creating the read login", sql); err != nil {
		return err
	}
	if stored {
		return nil
	}
	if err := c.cfg.Secrets.SetValue(ctx, c.cfg.Database, CopyReadSecretKey, password); err != nil {
		return fmt.Errorf("store the read password: %w", err)
	}
	return nil
}

// preparePrimary creates the replication-only role, its access rule and the slot. It never restarts the writer.
func (c *CopyController) preparePrimary(ctx context.Context, names copyNames, primary *copyPrimary, password, copyIP string) error {
	verifier, err := dbaccess.ScramVerifier(password)
	if err != nil {
		return err
	}
	if err := c.applySlotCap(ctx, primary.id, -1); err != nil {
		return err
	}
	role := dbaccess.QuoteIdent(names.role)
	sql := fmt.Sprintf(`DO $do$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = %[2]s) THEN CREATE ROLE %[1]s; END IF; END $do$;
ALTER ROLE %[1]s WITH LOGIN REPLICATION NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOBYPASSRLS PASSWORD %[3]s;
SELECT pg_create_physical_replication_slot(%[4]s, true) WHERE NOT EXISTS (SELECT 1 FROM pg_replication_slots WHERE slot_name = %[4]s);
`, role, dbaccess.QuoteLiteral(names.role), dbaccess.QuoteLiteral(verifier), dbaccess.QuoteLiteral(names.slot))
	if _, err := c.primarySQL(ctx, primary.id, "preparing the primary", sql); err != nil {
		return err
	}
	return c.allowReplication(ctx, names, primary, copyIP)
}

func hbaPath() string {
	return `HBA="$PGDATA/pg_hba.conf"; [ -n "$PGDATA" ] || HBA=` + postgresDataPath + `/pg_hba.conf`
}

// replicationRule admits the role from the copy node's mesh address only.
func (c *CopyController) replicationRule(role, copyIP string) (string, error) {
	addr, err := netip.ParseAddr(copyIP)
	if err != nil {
		return "", fmt.Errorf("copy node mesh address: %w", err)
	}
	conn := "host"
	if c.cfg.TLS != nil {
		conn = "hostssl"
	}
	// "all" as a database never matches replication, so the role needs its own rule.
	return conn + " replication " + role + " " + netip.PrefixFrom(addr, addr.BitLen()).String() + " scram-sha-256", nil
}

// allowReplication replaces any other rule of this role, so a moved mesh address is followed.
func (c *CopyController) allowReplication(ctx context.Context, names copyNames, primary *copyPrimary, copyIP string) error {
	rule, err := c.replicationRule(names.role, copyIP)
	if err != nil {
		return err
	}
	script := fmt.Sprintf(`%s; grep -qxF '%s' "$HBA" && exit 0; TMP="$(mktemp)"; grep -v ' replication %s ' "$HBA" > "$TMP"; printf '%%s\n' '%s' >> "$TMP"; cat "$TMP" > "$HBA"; rm -f "$TMP"; echo changed`,
		hbaPath(), rule, names.role, rule)
	out, err := execOutput(ctx, c.cfg.Primary, primary.id, []string{"sh", "-c", script}, "")
	if err != nil {
		return c.execFailed("allowing replication on the primary", err)
	}
	if !strings.Contains(out, "changed") {
		return nil
	}
	_, err = c.primarySQL(ctx, primary.id, "reloading the primary", "SELECT pg_reload_conf();\n")
	return err
}

// slotCap keeps retained WAL within a share of what the volume can still hold.
// Counting WAL already there keeps the cap steady while a slot retains it.
func slotCap(settingMB int, freeKB, walKB int64, percent int) int {
	room := (freeKB + walKB) / 1024 * int64(percent) / 100
	return int(max(int64(copyMinCapMB), min(int64(settingMB), room)))
}

// applySlotCap sets max_slot_wal_keep_size; current is the value in effect in MB, -1 when unknown.
func (c *CopyController) applySlotCap(ctx context.Context, id string, current int) error {
	out, err := execOutput(ctx, c.cfg.Primary, id, []string{"sh", "-c",
		`D="${PGDATA:-` + postgresDataPath + `}"; df -Pk "$D" | awk 'NR==2{print $4}'; du -sk "$D/pg_wal" | awk '{print $1}'`}, "")
	if err != nil {
		return c.execFailed("reading free space on the primary", err)
	}
	fields := strings.Fields(out)
	if len(fields) != 2 {
		return c.execFailed("reading free space on the primary", fmt.Errorf("unexpected output %q", out))
	}
	free, errFree := strconv.ParseInt(fields[0], 10, 64)
	wal, errWAL := strconv.ParseInt(fields[1], 10, 64)
	if err := errors.Join(errFree, errWAL); err != nil {
		return c.execFailed("reading free space on the primary", err)
	}
	want := slotCap(c.cfg.SlotMaxWALMB(ctx), free, wal, c.cfg.SlotFreePercent(ctx))
	// Small drifts in free space are not worth a rewrite and a reload.
	if current > 0 && want >= current-current/20 && want <= current+current/20 {
		return nil
	}
	_, err = c.primarySQL(ctx, id, "capping the replication slot", fmt.Sprintf("ALTER SYSTEM SET max_slot_wal_keep_size = '%dMB';\nSELECT pg_reload_conf();\n", want))
	return err
}

// dropSlot frees the WAL the primary holds for this copy.
func (c *CopyController) dropSlot(ctx context.Context, names copyNames) error {
	state, err := c.runningPrimary(ctx)
	if err != nil {
		return err
	}
	slot := dbaccess.QuoteLiteral(names.slot)
	_, err = c.primarySQL(ctx, state.ID, "dropping the replication slot", fmt.Sprintf(`SELECT pg_terminate_backend(active_pid) FROM pg_replication_slots WHERE slot_name = %[1]s AND active_pid IS NOT NULL;
SELECT pg_sleep(0.5);
SELECT pg_drop_replication_slot(slot_name) FROM pg_replication_slots WHERE slot_name = %[1]s;
`, slot))
	return err
}

func (c *CopyController) runningPrimary(ctx context.Context) (*docker.ContainerState, error) {
	if c.cfg.Primary == nil {
		return nil, errors.New("the primary's node is not connected, its replication slot cannot be dropped yet")
	}
	state, err := c.cfg.Primary.InspectByName(ctx, containerName(c.cfg.Database))
	if err != nil {
		return nil, c.execFailed("inspecting the primary", err)
	}
	// The slot and the settings live in the volume, so an absent primary still holds them.
	if state == nil || !state.Running {
		return nil, errPrimaryAbsent
	}
	return state, nil
}

func (c *CopyController) dropReplicationRole(ctx context.Context, id string, names copyNames) error {
	if _, err := c.primarySQL(ctx, id, "dropping the replication role", "DROP ROLE IF EXISTS "+dbaccess.QuoteIdent(names.role)+";\n"); err != nil {
		return err
	}
	script := fmt.Sprintf(`%s; TMP="$(mktemp)"; grep -v ' replication %s ' "$HBA" > "$TMP"; cat "$TMP" > "$HBA"; rm -f "$TMP"`, hbaPath(), names.role)
	if _, err := execOutput(ctx, c.cfg.Primary, id, []string{"sh", "-c", script}, ""); err != nil {
		return c.execFailed("removing the replication access rule", err)
	}
	_, err := c.primarySQL(ctx, id, "reloading the primary", "SELECT pg_reload_conf();\n")
	return err
}

func (c *CopyController) otherCopies(ctx context.Context, nodeID string) (int, error) {
	rows, err := c.cfg.Store.ListDatabaseCopies(ctx, c.cfg.Database)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range rows {
		if r.Role == store.DatabaseCopyReplica && r.NodeID != nodeID &&
			r.State != store.DatabaseCopyRemoving && r.State != store.DatabaseCopyRemovingForced {
			n++
		}
	}
	return n, nil
}

// cleanPrimary removes this copy's login and, with the last copy, the shared
// read login and the slot cap.
func (c *CopyController) cleanPrimary(ctx context.Context, row *store.DatabaseCopy, names copyNames) error {
	others, err := c.otherCopies(ctx, row.NodeID)
	if err != nil {
		return err
	}
	state, err := c.runningPrimary(ctx)
	if err != nil {
		return err
	}
	if err := c.dropReplicationRole(ctx, state.ID, names); err != nil {
		return err
	}
	if others > 0 {
		return nil
	}
	owner := dbaccess.QuoteIdent(c.cfg.Database)
	read := dbaccess.QuoteIdent(CopyReadUser)
	if _, err := c.primarySQL(ctx, state.ID, "dropping the read login", fmt.Sprintf(`DO $do$ BEGIN IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = %[3]s) THEN
REASSIGN OWNED BY %[1]s TO %[2]s; DROP OWNED BY %[1]s; DROP ROLE %[1]s; END IF; END $do$;
`, read, owner, dbaccess.QuoteLiteral(CopyReadUser))); err != nil {
		return err
	}
	// A slot of a copy still being removed must stay capped.
	left, err := c.primarySQL(ctx, state.ID, "counting replication slots", "SELECT count(*) FROM pg_replication_slots WHERE starts_with(slot_name::text, "+dbaccess.QuoteLiteral(copySlotPrefix)+");\n")
	if err != nil {
		return err
	}
	if strings.TrimSpace(left) == "0" {
		if _, err := c.primarySQL(ctx, state.ID, "resetting the slot cap", "ALTER SYSTEM RESET max_slot_wal_keep_size;\nSELECT pg_reload_conf();\n"); err != nil {
			return err
		}
	}
	return c.deleteSecret(ctx, CopyReadSecretKey)
}

func (c *CopyController) deleteSecret(ctx context.Context, key string) error {
	if c.cfg.Secrets == nil {
		return nil
	}
	exists, err := c.cfg.Secrets.Exists(ctx, c.cfg.Database, key)
	if err != nil {
		return fmt.Errorf("check %s: %w", key, err)
	}
	if !exists {
		return nil
	}
	if err := c.cfg.Secrets.DeleteValue(ctx, c.cfg.Database, key); err != nil {
		return fmt.Errorf("delete %s: %w", key, err)
	}
	return nil
}

// writePassfile puts the replication password in a 0600 file on the copy's node,
// never in container env. The same image runs it, so the owner id matches.
func (c *CopyController) writePassfile(ctx context.Context, desired *store.DesiredDatabase, names copyNames, password string) error {
	if err := docker.EnsureVolumeFor(ctx, c.cfg.Runtime, names.auth, c.volumeOwner(names.auth)); err != nil {
		return c.execFailed("creating the copy's credential volume", err)
	}
	helper := names.seed + "-auth"
	if err := c.removeContainer(ctx, helper); err != nil {
		return c.execFailed("removing an old credential helper", err)
	}
	id, err := c.cfg.Runtime.Create(ctx, docker.ContainerSpec{
		Name:       helper,
		Image:      ImageRef(desired.Engine, desired.Version),
		Entrypoint: []string{"sleep", "60"},
		Labels:     map[string]string{copyOwnerLabel: c.cfg.Database},
		Volumes:    []docker.VolumeMount{{Name: names.auth, ContainerPath: copyAuthMount}},
	})
	if err != nil {
		return c.execFailed("creating the credential helper", err)
	}
	defer func() { _ = docker.RemoveDetached(context.Background(), c.cfg.Runtime, id) }()
	if err := c.cfg.Runtime.Start(ctx, id); err != nil {
		return c.execFailed("starting the credential helper", err)
	}
	escape := strings.NewReplacer(`\`, `\\`, `:`, `\:`)
	script := "umask 077; cat > " + copyPassfile + " && chown postgres:postgres " + copyPassfile + " && chmod 600 " + copyPassfile
	if _, err := execOutput(ctx, c.cfg.Runtime, id, []string{"sh", "-c", script}, "*:*:*:"+names.role+":"+escape.Replace(password)+"\n"); err != nil {
		return c.execFailed("writing the password file", err)
	}
	return nil
}
