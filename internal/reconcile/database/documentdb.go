package database

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// Env seeds for the DocumentDB container limits and its readiness probe.
const (
	EnvDocumentDBStopTimeout   = "APP_DOCUMENTDB_STOP_TIMEOUT"
	EnvDocumentDBPidsLimit     = "APP_DOCUMENTDB_PIDS_LIMIT"
	EnvDocumentDBProbeTimeout  = "APP_DOCUMENTDB_PROBE_TIMEOUT"
	EnvDocumentDBProbeInterval = "APP_DOCUMENTDB_PROBE_INTERVAL"
)

const (
	defaultDocumentDBStopTimeout   = time.Minute
	defaultDocumentDBPidsLimit     = 512
	defaultDocumentDBProbeTimeout  = 20 * time.Second
	defaultDocumentDBProbeInterval = 10 * time.Second
	defaultVolumeChownTimeout      = 2 * time.Minute
	chownPollInterval              = 200 * time.Millisecond

	// documentdbUID is the unprivileged user the image runs as.
	documentdbUID = 1000
	// documentdbUserLabelKey records the admin user the volume was served with.
	documentdbUserLabelKey = "db.documentdb-user"
	reasonUsernameChange   = "UsernameChangeRefused"
)

// DocumentDBConnectJS is a mongosh expression opening the in-container gateway; both arguments are JS expressions.
func DocumentDBConnectJS(userExpr, passwordExpr string) string {
	return `connect("mongodb://"+encodeURIComponent(` + userExpr + `)+":"+encodeURIComponent(` + passwordExpr + `)+"@127.0.0.1:10260/admin?tls=true&tlsAllowInvalidCertificates=true&directConnection=true&serverSelectionTimeoutMS=5000")`
}

// DocumentDBPingCommand is the authenticated in-container check; onOK, when set, is printed on success.
func DocumentDBPingCommand(onOK string) []string {
	// ref: ac3cad72b34c
	// The password is read from the process environment inside mongosh, so it never reaches argv.
	js := "const c=" + DocumentDBConnectJS("process.env.USERNAME", "process.env.PASSWORD") + "; " + `if(c.runCommand({ping:1}).ok!==1){quit(1)}`
	if onOK != "" {
		js += `; print(` + strconv.Quote(onOK) + `)`
	}
	return []string{"mongosh", "--quiet", "--nodb", "--eval", js}
}

func documentDBPidsLimit() int64 {
	if n, err := strconv.ParseInt(os.Getenv(EnvDocumentDBPidsLimit), 10, 64); err == nil && n > 0 {
		return n
	}
	return defaultDocumentDBPidsLimit
}

// documentDBSpec runs the image with no capabilities and no privilege gain, and gives Postgres time to stop.
func documentDBSpec(user, password string) func(*docker.ContainerSpec) {
	return func(spec *docker.ContainerSpec) {
		spec.CapAdd = nil
		spec.CapDrop = []string{"ALL"}
		spec.SecurityOpt = []string{"no-new-privileges"}
		spec.PidsLimit = documentDBPidsLimit()
		grace := int(durationFromEnv(EnvDocumentDBStopTimeout, defaultDocumentDBStopTimeout).Seconds())
		spec.StopTimeoutSeconds = &grace
		spec.Labels[documentdbUserLabelKey] = user
		spec.Labels[engineConfigLabelKey] = engineConfigRevision(spec) + "-" + documentDBCredentialRevision(user, password)
	}
}

func (c *Controller) reconcileDocumentDB(ctx context.Context, desired *store.DesiredDatabase) (reconcile.Result, error) {
	if c.mongoCreds == nil {
		return credentialsBlockedResult(), nil
	}
	state, err := c.runtime.InspectByName(ctx, containerName(c.dbName))
	if err == nil && state != nil {
		// The image creates a second admin for a new USERNAME on an existing volume.
		if had := state.Labels[documentdbUserLabelKey]; had != "" && had != c.mongoCreds.Username {
			return notReady(reasonUsernameChange, fmt.Errorf("the data volume was served for admin user %q and cannot be switched to %q; only the password can be rotated", had, c.mongoCreds.Username)), nil
		}
	}
	// PASSWORD only seeds a fresh volume; changing it later is a rotation inside the database.
	env := map[string]string{
		"USERNAME": c.mongoCreds.Username,
		"PASSWORD": c.mongoCreds.Password,
		// Both telemetry switches off: a self-hosted platform sends nothing upstream.
		"ENABLE_TELEMETRY":           "false",
		"DOCUMENTDB_USAGE_TELEMETRY": "false",
		"TLS_MODE":                   "requireTLS",
	}
	return c.reconcileEngine(ctx, desired, env, nil, documentdbDataPath, documentdbContainerPort, nil, documentDBSpec(c.mongoCreds.Username, c.mongoCreds.Password))
}

// A rotated password replaces the container so its probes carry it. Generated passwords are too long to guess from this.
func documentDBCredentialRevision(user, password string) string {
	sum := sha256.Sum256([]byte("documentdb-credential\x00" + user + "\x00" + password))
	return hex.EncodeToString(sum[:6])
}

// volumeExists is false when the runtime cannot list volumes.
func (c *Controller) volumeExists(ctx context.Context, name string) bool {
	adm, ok := c.runtime.(volumeAdmin)
	if !ok {
		return false
	}
	vols, err := adm.ListNamedVolumes(ctx)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(vols, func(v docker.NamedVolume) bool { return v.Name == name })
}

// chownScript exits when done and stays running on failure, so every runtime can tell them apart without an
// exit code. The volume root changes last, which makes it a safe "already done" marker.
const chownScript = `{ [ "$(stat -c %u "$1")" = "$2" ] || { find "$1" -mindepth 1 -exec chown -h "$2:$2" {} + && chown "$2:$2" "$1"; }; } || exec sleep 3600`

// WithVolumeChownTimeout supplies the live limit on the one-shot data volume ownership helper.
func WithVolumeChownTimeout(fn func() time.Duration) Option {
	return func(c *Controller) { c.chownTimeout = fn }
}

func (c *Controller) volumeChownTimeout() time.Duration {
	if c.chownTimeout != nil {
		if d := c.chownTimeout(); d > 0 {
			return d
		}
	}
	return defaultVolumeChownTimeout
}

// chownVolume hands a data volume to the engine user from a one-shot helper, so the engine itself needs no capability.
func (c *Controller) chownVolume(ctx context.Context, volName string) error {
	ctx, cancel := context.WithTimeout(ctx, c.volumeChownTimeout())
	defer cancel()
	id, err := createCertsHelper(ctx, c.runtime, volName, []string{"sh", "-c", chownScript, "sh", certsHelperMountPath, strconv.Itoa(documentdbUID)})
	if err != nil {
		return err
	}
	defer func() { _ = docker.RemoveDetached(context.Background(), c.runtime, id) }()
	tick := time.NewTicker(chownPollInterval)
	defer tick.Stop()
	for {
		helpers, err := c.runtime.ListByPrefix(ctx, certsHelperPrefix)
		if err != nil {
			return fmt.Errorf("chown volume %s: %w", volName, err)
		}
		i := slices.IndexFunc(helpers, func(s docker.ContainerState) bool { return s.ID == id })
		if i < 0 {
			return fmt.Errorf("chown volume %s: the helper container disappeared", volName)
		}
		if !helpers[i].Running {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("chown volume %s did not finish: %w", volName, ctx.Err())
		case <-tick.C:
		}
	}
}

// documentDBReady runs the authenticated ping inside the container, which works without a route to its address.
func (c *Controller) documentDBReady(ctx context.Context, containerID string) error {
	ctx, cancel := context.WithTimeout(ctx, durationFromEnv(EnvDocumentDBProbeTimeout, defaultDocumentDBProbeTimeout))
	defer cancel()
	rc, err := c.runtime.Exec(ctx, containerID, DocumentDBPingCommand(""))
	if err != nil {
		return fmt.Errorf("readiness check: %w", err)
	}
	defer func() { _ = rc.Close() }()
	if _, err := io.Copy(io.Discard, rc); err != nil {
		return fmt.Errorf("readiness check: %w", err)
	}
	return nil
}

// withLastOutput adds the container's last log line, where a boot failure explains itself.
func (c *Controller) withLastOutput(ctx context.Context, err error) error {
	lt, ok := c.runtime.(logTailer)
	if !ok {
		return err
	}
	tail, terr := lt.TailLogs(ctx, containerName(c.dbName), crashTailLines)
	if terr != nil || lastLine(tail) == "" {
		return err
	}
	return fmt.Errorf("%w. Last output: %s", err, lastLine(tail))
}
