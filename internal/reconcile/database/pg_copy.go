package database

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"log/slog"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/dbaccess"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

const (
	copyContainerPrefix = "dbcopy-"
	copyConfigLabel     = "levelrail.dbcopy-config"
	copyMajorLabel      = "levelrail.dbcopy-major"
	copyOwnerLabel      = "levelrail.dbcopy"
	copyRoleKeyPrefix   = "REPLICATION_PASSWORD_"
	copyErrorLimit      = 600
	// CopyMinPostgresMajor is the first release with pg_read_all_data.
	CopyMinPostgresMajor = 14
)

// replicaGuardScript refuses to start a data directory that would accept writes.
const replicaGuardScript = `test -f "$PGDATA/standby.signal" || { echo "refusing to start: this data directory is not a standby" >&2; exit 1; }; exec docker-entrypoint.sh "$@"`

// seedScript runs detached from the reconcile pass and leaves its result in /tmp.
const seedScript = `rm -f /tmp/seed.rc
{ find "$PGDATA" -mindepth 1 -delete && chown postgres:postgres "$PGDATA" && chmod 700 "$PGDATA" &&
gosu postgres pg_basebackup -h "$LR_PRIMARY_HOST" -p "$LR_PRIMARY_PORT" -U "$LR_REPL_USER" -D "$PGDATA" -Fp -Xstream -S "$LR_SLOT" -c fast --no-password &&
gosu postgres touch "$PGDATA/standby.signal"; } >/tmp/seed.log 2>&1
echo $? >/tmp/seed.rc
exec sleep 86400`

var copyPsql = []string{"sh", "-c", `exec psql -X -q --no-password --csv -t -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" "$POSTGRES_USER"`}

// CopyStore is the slice of the store a copy controller needs.
type CopyStore interface {
	GetDesiredDatabase(ctx context.Context, name string) (*store.DesiredDatabase, error)
	ListDatabaseCopies(ctx context.Context, name string) ([]store.DatabaseCopy, error)
	ReportDatabaseCopy(ctx context.Context, name, nodeID string, r store.DatabaseCopyReport) error
	DeleteDatabaseCopy(ctx context.Context, name, nodeID string) error
	GetDatabaseMeshPort(ctx context.Context, databaseName string) (int, error)
}

// CopySecrets holds the passwords the copies use.
type CopySecrets interface {
	Exists(ctx context.Context, namespace, key string) (bool, error)
	Resolve(ctx context.Context, namespace, key string) (string, error)
	SetValue(ctx context.Context, namespace, key, plaintext string) error
	DeleteValue(ctx context.Context, namespace, key string) error
}

// CopyConfig wires one read copy. A nil Runtime or Primary means that node is unreachable.
type CopyConfig struct {
	Database          string
	NodeID            string
	Zone              string
	Store             CopyStore
	Runtime           docker.Runtime
	Primary           docker.Runtime
	Endpoints         meshEndpointResolver
	Secrets           CopySecrets
	TLS               *TLSMaterial
	SlowQueryMs       int
	MaxLagSeconds     func(context.Context) int
	SlotMaxWALMB      func(context.Context) int
	SlotFreePercent   func(context.Context) int
	ParamsMaxMemoryMB func() int
}

// CopyController converges one streaming replica. It never promotes it and
// never touches the writer fence.
type CopyController struct{ cfg CopyConfig }

// NewCopyController builds the controller of one read copy.
func NewCopyController(cfg CopyConfig) *CopyController { return &CopyController{cfg: cfg} }

// Name implements reconcile.Controller.
func (c *CopyController) Name() string {
	// ref: 8ac530c9360f
	return "database-copy/" + c.cfg.Database + "/" + c.cfg.Zone
}

type copyNames struct {
	container, seed, data, certs, auth, network, role, slot, secretKey string
}

func namesForCopy(db, zone string) copyNames {
	clean := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			return r
		}
		return '_'
	}, strings.ToLower(zone))
	if len(clean) > 20 {
		clean = clean[:20]
	}
	// The hash keeps zones that sanitize to the same text apart.
	h := fnv.New32a()
	_, _ = h.Write([]byte(zone))
	token := fmt.Sprintf("%s_%08x", clean, h.Sum32())
	base := copyContainerPrefix + db + "." + strings.ReplaceAll(token, "_", "-")
	return copyNames{
		container: base, seed: base + "-seed", data: base + "-data", certs: base + "-certs", auth: base + "-auth",
		network: copyContainerPrefix + db,
		role:    "lr_repl_" + token, slot: copySlotPrefix + token,
		secretKey: copyRoleKeyPrefix + strings.ToUpper(token),
	}
}

// copyPrimary is what a replica needs from a running writer.
type copyPrimary struct {
	id   string
	ip   string
	port int
}

// Reconcile implements reconcile.Controller.
func (c *CopyController) Reconcile(ctx context.Context) (reconcile.Result, error) {
	copies, err := c.cfg.Store.ListDatabaseCopies(ctx, c.cfg.Database)
	if err != nil {
		return notReady("ListCopiesFailed", err), fmt.Errorf("%s: %w", c.Name(), err)
	}
	var row *store.DatabaseCopy
	for i := range copies {
		if copies[i].NodeID == c.cfg.NodeID && copies[i].Role == store.DatabaseCopyReplica {
			row = &copies[i]
		}
	}
	if row == nil {
		return ready("Removed"), nil
	}
	res, err := c.converge(ctx, row)
	if err != nil {
		return notReady("CopyFailed", err), fmt.Errorf("%s: %w", c.Name(), err)
	}
	return res, nil
}

func (c *CopyController) converge(ctx context.Context, row *store.DatabaseCopy) (reconcile.Result, error) {
	names := namesForCopy(c.cfg.Database, row.Zone)
	desired, err := c.cfg.Store.GetDesiredDatabase(ctx, c.cfg.Database)
	if err != nil {
		return reconcile.Result{}, err
	}
	switch row.State {
	case store.DatabaseCopyRemoving, store.DatabaseCopyRemovingForced:
		return c.remove(ctx, row, names)
	}
	if c.cfg.Runtime == nil {
		return c.hold(ctx, row, store.DatabaseCopyUnreachable, "the copy's node is not connected")
	}
	switch row.State {
	case store.DatabaseCopySeedingFailed, store.DatabaseCopyNeedsReseed:
		// Kept until the owner removes the copy; cleanup retries here.
		if err := c.discard(ctx, names); err != nil {
			return reconcile.Result{}, err
		}
		if err := c.dropSlot(ctx, names); err != nil {
			return reconcile.Result{}, err
		}
		return notReady("CopyNeedsAttention", errors.New(row.Message)), nil
	}
	if desired.Suspended {
		if err := c.stopCopy(ctx, names); err != nil {
			return reconcile.Result{}, err
		}
		return c.hold(ctx, row, store.DatabaseCopyDisconnected, "the database is suspended")
	}

	if !tooOldForCopy(desired.Version) {
		if err := c.ensureReadLogin(ctx); err != nil {
			return c.hold(ctx, row, store.DatabaseCopyDisconnected, err.Error())
		}
	}
	primary, why, err := c.primaryReady(ctx, desired)
	if err != nil {
		return reconcile.Result{}, err
	}
	if primary == nil {
		return c.hold(ctx, row, store.DatabaseCopyDisconnected, why)
	}
	path, err := c.cfg.Endpoints.Endpoint(ctx, c.cfg.NodeID)
	if err != nil {
		return reconcile.Result{}, fmt.Errorf("mesh path of the copy node: %w", err)
	}
	if !path.Usable || validMeshBindIP(path.Address) != nil {
		return c.hold(ctx, row, store.DatabaseCopyUnreachable, "the copy's node has no usable mesh address: "+path.Reason)
	}

	seed, err := c.cfg.Runtime.InspectByName(ctx, names.seed)
	if err != nil {
		return c.hold(ctx, row, store.DatabaseCopyUnreachable, "the copy's node did not answer")
	}
	seeding := row.State == store.DatabaseCopyPending || row.State == store.DatabaseCopySeeding
	if seed != nil {
		if !seeding {
			if err := c.cfg.Runtime.Remove(ctx, seed.ID, true); err != nil {
				return reconcile.Result{}, fmt.Errorf("remove finished seed container: %w", err)
			}
		} else {
			done, res, err := c.pollSeed(ctx, row, names, seed)
			if !done || err != nil {
				return res, err
			}
			row.State = store.DatabaseCopyDisconnected
			seeding = false
		}
	}
	if seeding {
		return c.startSeed(ctx, row, desired, names, primary, path.Address)
	}
	if err := c.allowReplication(ctx, names, primary, path.Address); err != nil {
		return c.hold(ctx, row, store.DatabaseCopyDisconnected, err.Error())
	}
	replica, err := c.cfg.Runtime.InspectByName(ctx, names.container)
	if err != nil {
		return c.hold(ctx, row, store.DatabaseCopyUnreachable, "the copy's node did not answer")
	}
	if replica == nil {
		standby, err := c.hasStandbyData(ctx, desired, names)
		if err != nil {
			return reconcile.Result{}, err
		}
		if !standby {
			return c.report(ctx, row, store.DatabaseCopyReport{State: store.DatabaseCopyPending, Message: "the copy's data is gone, seeding again"})
		}
	}
	replica, wait, err := c.ensureReplica(ctx, row, desired, names, replica, primary, path.Address)
	if err != nil || wait != nil {
		if wait != nil {
			return *wait, err
		}
		return reconcile.Result{}, err
	}
	return c.checkHealth(ctx, row, names, replica, primary)
}

// hold records why nothing could be done. A copy that was never seeded stays
// pending, so a later pass still knows it has to seed.
func (c *CopyController) hold(ctx context.Context, row *store.DatabaseCopy, state, message string) (reconcile.Result, error) {
	if row.State == store.DatabaseCopyPending || row.State == store.DatabaseCopySeeding {
		state = row.State
	}
	if row.State == store.DatabaseCopySeedingFailed || row.State == store.DatabaseCopyNeedsReseed {
		state, message = row.State, row.Message
	}
	return c.report(ctx, row, store.DatabaseCopyReport{State: state, Message: message})
}

func (c *CopyController) report(ctx context.Context, row *store.DatabaseCopy, r store.DatabaseCopyReport) (reconcile.Result, error) {
	if len(r.Message) > copyErrorLimit {
		r.Message = r.Message[len(r.Message)-copyErrorLimit:]
	}
	if err := c.cfg.Store.ReportDatabaseCopy(ctx, c.cfg.Database, row.NodeID, r); err != nil {
		return reconcile.Result{}, err
	}
	if r.State == store.DatabaseCopyStreaming {
		return ready("Streaming"), nil
	}
	return notReady(r.State, errors.New(r.Message)), nil
}

// primaryReady returns the writer once it runs and publishes the database's mesh port on a mesh address.
func (c *CopyController) primaryReady(ctx context.Context, desired *store.DesiredDatabase) (*copyPrimary, string, error) {
	if c.cfg.Primary == nil {
		return nil, "the primary's node is not connected", nil
	}
	state, err := c.cfg.Primary.InspectByName(ctx, containerName(c.cfg.Database))
	if err != nil {
		return nil, "the primary's node did not answer", nil
	}
	if state == nil || !state.Running {
		return nil, "the primary is not running", nil
	}
	port, err := c.cfg.Store.GetDatabaseMeshPort(ctx, desired.Name)
	if err != nil {
		return nil, "", fmt.Errorf("read the mesh port: %w", err)
	}
	for _, p := range state.Ports {
		if port != 0 && p.HostPort == port && validMeshBindIP(p.HostIP) == nil {
			return &copyPrimary{id: state.ID, ip: p.HostIP, port: port}, "", nil
		}
	}
	return nil, "the primary is not published on the mesh yet", nil
}

func (c *CopyController) replPassword(ctx context.Context, names copyNames) (string, error) {
	password, stored, err := c.storedPassword(ctx, names.secretKey)
	if err != nil || stored {
		return password, err
	}
	if err := c.cfg.Secrets.SetValue(ctx, c.cfg.Database, names.secretKey, password); err != nil {
		return "", fmt.Errorf("store replication password: %w", err)
	}
	return password, nil
}

func execOutput(ctx context.Context, rt docker.Runtime, id string, cmd []string, stdin string) (string, error) {
	rc, err := rt.ExecWithInput(ctx, id, cmd, strings.NewReader(stdin))
	if err != nil {
		return "", err
	}
	defer func() { _ = rc.Close() }()
	out, err := io.ReadAll(rc)
	return string(out), err
}

func queryRow(ctx context.Context, rt docker.Runtime, id, sql string) ([]string, error) {
	out, err := execOutput(ctx, rt, id, copyPsql, sql+"\n")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(out) == "" {
		return nil, nil
	}
	rows, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("parse query result: %w", err)
	}
	return rows[len(rows)-1], nil
}

func (c *CopyController) volumeOwner(vol string) docker.VolumeOwner {
	return docker.VolumeOwner{App: "database/" + c.cfg.Database, Name: vol}
}

func (c *CopyController) prepareNode(ctx context.Context, names copyNames, version string) error {
	if err := docker.EnsureVolumeFor(ctx, c.cfg.Runtime, names.data, c.volumeOwner(names.data)); err != nil {
		return fmt.Errorf("ensure copy data volume: %w", err)
	}
	if _, err := c.cfg.Runtime.EnsureNetwork(ctx, names.network); err != nil {
		return fmt.Errorf("ensure copy network: %w", err)
	}
	if c.cfg.TLS == nil {
		return nil
	}
	if err := docker.EnsureVolumeFor(ctx, c.cfg.Runtime, names.certs, c.volumeOwner(names.certs)); err != nil {
		return fmt.Errorf("ensure copy certs volume: %w", err)
	}
	id, err := createCertsHelper(ctx, c.cfg.Runtime, names.certs, []string{"sleep", "300"})
	if err != nil {
		return fmt.Errorf("provision copy certs: %w", err)
	}
	defer func() { _ = docker.RemoveDetached(context.Background(), c.cfg.Runtime, id) }()
	archive, err := tlsTarArchive(c.cfg.TLS, tlsOwner(store.EnginePostgres, version))
	if err != nil {
		return fmt.Errorf("provision copy certs: %w", err)
	}
	rc, err := c.cfg.Runtime.ExecWithInput(ctx, id, []string{"tar", "-xf", "-", "-C", certsHelperMountPath}, archive)
	if err != nil {
		return fmt.Errorf("provision copy certs: %w", err)
	}
	defer func() { _ = rc.Close() }()
	if _, err := io.Copy(io.Discard, rc); err != nil {
		return fmt.Errorf("provision copy certs: %w", err)
	}
	return nil
}

func (c *CopyController) baseSpec(desired *store.DesiredDatabase, names copyNames, name string) docker.ContainerSpec {
	spec := docker.ContainerSpec{
		Name:        name,
		Image:       ImageRef(desired.Engine, desired.Version),
		Env:         map[string]string{"PGDATA": postgresDataPath},
		Labels:      map[string]string{copyOwnerLabel: c.cfg.Database},
		Volumes:     []docker.VolumeMount{{Name: names.data, ContainerPath: postgresDataPath}},
		CapAdd:      []string{"SETPCAP"},
		NetworkMode: names.network,
		Network:     &docker.NetworkAttachment{Name: names.network, Alias: name},
	}
	if c.cfg.TLS != nil {
		spec.Volumes = append(spec.Volumes, docker.VolumeMount{Name: names.certs, ContainerPath: certsMountPath, ReadOnly: true})
	}
	return spec
}

func (c *CopyController) sslSettings() map[string]string {
	if c.cfg.TLS == nil {
		return nil
	}
	return map[string]string{"sslmode": "verify-ca", "sslrootcert": certsMountPath + "/" + tlsCertFile}
}

func (c *CopyController) startSeed(ctx context.Context, row *store.DatabaseCopy, desired *store.DesiredDatabase, names copyNames, primary *copyPrimary, copyIP string) (reconcile.Result, error) {
	if tooOldForCopy(desired.Version) {
		return c.failSeed(ctx, row, names, fmt.Sprintf("read copies need PostgreSQL %d or newer", CopyMinPostgresMajor))
	}
	password, err := c.replPassword(ctx, names)
	if err != nil {
		return reconcile.Result{}, err
	}
	if err := c.preparePrimary(ctx, names, primary, password, copyIP); err != nil {
		return c.hold(ctx, row, store.DatabaseCopyPending, err.Error())
	}
	// A leftover replica from an earlier copy of this zone must not hold the volume.
	if err := c.removeContainer(ctx, names.container); err != nil {
		return reconcile.Result{}, err
	}
	if err := c.prepareNode(ctx, names, desired.Version); err != nil {
		return c.hold(ctx, row, store.DatabaseCopyPending, c.execFailed("preparing the copy's node", err).Error())
	}
	if err := c.writePassfile(ctx, desired, names, password); err != nil {
		return c.hold(ctx, row, store.DatabaseCopyPending, err.Error())
	}
	spec := c.baseSpec(desired, names, names.seed)
	spec.Entrypoint = []string{"sh", "-c", seedScript}
	spec.Volumes = append(spec.Volumes, docker.VolumeMount{Name: names.auth, ContainerPath: copyAuthMount, ReadOnly: true})
	spec.Env["PGPASSFILE"] = copyPassfile
	spec.Env["PGCONNECT_TIMEOUT"] = "15"
	spec.Env["LR_PRIMARY_HOST"] = primary.ip
	spec.Env["LR_PRIMARY_PORT"] = strconv.Itoa(primary.port)
	spec.Env["LR_REPL_USER"] = names.role
	spec.Env["LR_SLOT"] = names.slot
	for k, v := range c.sslSettings() {
		spec.Env["PG"+strings.ToUpper(k)] = v
	}
	id, err := c.cfg.Runtime.Create(ctx, spec)
	if err != nil {
		return c.hold(ctx, row, store.DatabaseCopyPending, c.execFailed("creating the seed container", err).Error())
	}
	if err := c.cfg.Runtime.Start(ctx, id); err != nil {
		_ = c.cfg.Runtime.Remove(ctx, id, true)
		return c.hold(ctx, row, store.DatabaseCopyPending, c.execFailed("starting the seed container", err).Error())
	}
	return c.report(ctx, row, store.DatabaseCopyReport{State: store.DatabaseCopySeeding, Message: "copying the primary's data"})
}

// pollSeed reports done once the base backup succeeded and its helper is gone.
func (c *CopyController) pollSeed(ctx context.Context, row *store.DatabaseCopy, names copyNames, seed *docker.ContainerState) (bool, reconcile.Result, error) {
	if !seed.Running {
		if err := c.cfg.Runtime.Remove(ctx, seed.ID, true); err != nil {
			return false, reconcile.Result{}, fmt.Errorf("remove interrupted seed container: %w", err)
		}
		res, err := c.report(ctx, row, store.DatabaseCopyReport{State: store.DatabaseCopyPending, Message: "seeding was interrupted, starting again"})
		return false, res, err
	}
	rc, err := execOutput(ctx, c.cfg.Runtime, seed.ID, []string{"sh", "-c", "cat /tmp/seed.rc 2>/dev/null || true"}, "")
	if err != nil {
		res, herr := c.hold(ctx, row, store.DatabaseCopySeeding, "cannot read the seed progress")
		return false, res, herr
	}
	switch strings.TrimSpace(rc) {
	case "":
		res, err := c.report(ctx, row, store.DatabaseCopyReport{State: store.DatabaseCopySeeding, Message: "copying the primary's data"})
		return false, res, err
	case "0":
		// Recorded before the helper goes away, so a crash here never seeds twice.
		if _, err := c.report(ctx, row, store.DatabaseCopyReport{State: store.DatabaseCopyDisconnected, Message: "seeded, starting the copy"}); err != nil {
			return false, reconcile.Result{}, err
		}
		if err := c.cfg.Runtime.Remove(ctx, seed.ID, true); err != nil {
			return false, reconcile.Result{}, fmt.Errorf("remove seed container: %w", err)
		}
		return true, reconcile.Result{}, nil
	}
	tail, err := execOutput(ctx, c.cfg.Runtime, seed.ID, []string{"sh", "-c", "tail -c " + strconv.Itoa(copyErrorLimit) + " /tmp/seed.log"}, "")
	if err != nil {
		tail = "pg_basebackup failed, its log could not be read"
	}
	why := c.execFailed("copying the primary's data", errors.New(strings.TrimSpace(tail)))
	res, err := c.failSeed(ctx, row, names, why.Error())
	return false, res, err
}

// failSeed removes every partial piece and leaves the primary as it was.
func (c *CopyController) failSeed(ctx context.Context, row *store.DatabaseCopy, names copyNames, why string) (reconcile.Result, error) {
	res, err := c.report(ctx, row, store.DatabaseCopyReport{State: store.DatabaseCopySeedingFailed, Message: why})
	if err != nil {
		return res, err
	}
	if err := errors.Join(c.discard(ctx, names), c.dropSlot(ctx, names)); err != nil {
		return reconcile.Result{}, fmt.Errorf("clean up the failed seed: %w", err)
	}
	return res, nil
}

func (c *CopyController) removeContainer(ctx context.Context, name string) error {
	state, err := c.cfg.Runtime.InspectByName(ctx, name)
	if err != nil {
		return fmt.Errorf("inspect %q: %w", name, err)
	}
	if state == nil {
		return nil
	}
	if state.Running {
		if err := c.cfg.Runtime.Stop(ctx, state.ID, defaultStopTimeout); err != nil {
			slog.Warn("reconcile: stop of a database copy failed, removing it anyway", slog.String("container", name), slog.String("error", err.Error()))
		}
	}
	if err := c.cfg.Runtime.Remove(ctx, state.ID, true); err != nil {
		return fmt.Errorf("remove %q: %w", name, err)
	}
	return nil
}

type volumeRemover interface {
	RemoveVolume(ctx context.Context, name string) error
}

// discard removes the copy's containers and data on its node.
func (c *CopyController) discard(ctx context.Context, names copyNames) error {
	if c.cfg.Runtime == nil {
		return errors.New("the copy's node is not connected")
	}
	for _, n := range []string{names.seed, names.container} {
		if err := c.removeContainer(ctx, n); err != nil {
			return err
		}
	}
	remover, ok := c.cfg.Runtime.(volumeRemover)
	if !ok {
		return nil
	}
	for _, v := range []string{names.data, names.certs, names.auth} {
		if err := remover.RemoveVolume(ctx, v); err != nil && !strings.Contains(strings.ToLower(err.Error()), "no such volume") {
			return fmt.Errorf("remove volume %q: %w", v, err)
		}
	}
	return nil
}

func (c *CopyController) stopCopy(ctx context.Context, names copyNames) error {
	if err := c.removeContainer(ctx, names.seed); err != nil {
		return err
	}
	return c.removeContainer(ctx, names.container)
}

func (c *CopyController) remove(ctx context.Context, row *store.DatabaseCopy, names copyNames) (reconcile.Result, error) {
	if err := c.discard(ctx, names); err != nil {
		if row.State != store.DatabaseCopyRemovingForced {
			return notReady("RemovePending", err), nil
		}
		slog.Warn("reconcile: forgetting a database copy whose node could not be cleaned",
			slog.String("database", c.cfg.Database), slog.String("node_id", row.NodeID), slog.String("error", err.Error()))
	}
	forced := row.State == store.DatabaseCopyRemovingForced
	for _, step := range []func() error{
		func() error { return c.dropSlot(ctx, names) },
		func() error { return c.cleanPrimary(ctx, row, names) },
	} {
		err := step()
		if forced && errors.Is(err, errPrimaryAbsent) {
			slog.Warn("reconcile: forgetting a database copy while the primary is down",
				slog.String("database", c.cfg.Database), slog.String("slot", names.slot))
			continue
		}
		if err != nil {
			return notReady("RemovePending", err), nil
		}
	}
	if err := c.deleteSecret(ctx, names.secretKey); err != nil {
		return reconcile.Result{}, err
	}
	if err := c.cfg.Store.DeleteDatabaseCopy(ctx, c.cfg.Database, row.NodeID); err != nil && !errors.Is(err, store.ErrDatabaseCopyNotFound) {
		return reconcile.Result{}, err
	}
	return ready("Removed"), nil
}

// hasStandbyData reports whether the data volume holds a seeded standby.
func (c *CopyController) hasStandbyData(ctx context.Context, desired *store.DesiredDatabase, names copyNames) (bool, error) {
	probe := names.seed + "-probe"
	if err := c.removeContainer(ctx, probe); err != nil {
		return false, err
	}
	if err := c.prepareNode(ctx, names, desired.Version); err != nil {
		return false, err
	}
	spec := c.baseSpec(desired, names, probe)
	spec.Entrypoint = []string{"sleep", "60"}
	id, err := c.cfg.Runtime.Create(ctx, spec)
	if err != nil {
		return false, fmt.Errorf("create standby probe: %w", err)
	}
	defer func() { _ = docker.RemoveDetached(context.Background(), c.cfg.Runtime, id) }()
	if err := c.cfg.Runtime.Start(ctx, id); err != nil {
		return false, fmt.Errorf("start standby probe: %w", err)
	}
	out, err := execOutput(ctx, c.cfg.Runtime, id, []string{"sh", "-c", "test -f " + postgresDataPath + "/standby.signal && echo yes || echo no"}, "")
	if err != nil {
		return false, fmt.Errorf("probe standby data: %w", err)
	}
	return strings.TrimSpace(out) == "yes", nil
}

func tooOldForCopy(version string) bool {
	major := PostgresMajor(version)
	return major != 0 && major < CopyMinPostgresMajor
}

// PostgresMajor reads the major release from a version tag, 0 when it has none.
func PostgresMajor(version string) int {
	end := 0
	for end < len(version) && version[end] >= '0' && version[end] <= '9' {
		end++
	}
	n, err := strconv.Atoi(version[:end])
	if err != nil {
		return 0
	}
	return n
}

// replicaSpec is the running replica: bound to the node's mesh address only.
func (c *CopyController) replicaSpec(desired *store.DesiredDatabase, names copyNames, primary *copyPrimary, bindIP string) (docker.ContainerSpec, error) {
	if err := validMeshBindIP(bindIP); err != nil {
		return docker.ContainerSpec{}, err
	}
	spec := c.baseSpec(desired, names, names.container)
	spec.Entrypoint = []string{"sh", "-c", replicaGuardScript, "sh"}
	spec.Env["POSTGRES_USER"] = c.cfg.Database
	spec.Volumes = append(spec.Volumes, docker.VolumeMount{Name: names.auth, ContainerPath: copyAuthMount, ReadOnly: true})
	slow := c.cfg.SlowQueryMs
	if slow <= 0 {
		slow = defaultSlowQueryThresholdMs
	}
	spec.Command = postgresCommand(c.cfg.TLS, slow, false)
	(&Controller{dbName: c.cfg.Database, paramsMaxMemoryMB: c.cfg.ParamsMaxMemoryMB}).engineParamsSpec(desired)(&spec)
	conninfo := fmt.Sprintf("host=%s port=%d user=%s application_name=%s connect_timeout=15 passfile=%s", primary.ip, primary.port, names.role, names.slot, copyPassfile)
	if c.cfg.TLS != nil {
		conninfo += " sslmode=verify-ca sslrootcert=" + certsMountPath + "/" + tlsCertFile
	}
	spec.Command = append(spec.Command,
		"-c", "hot_standby=on",
		"-c", "primary_conninfo="+conninfo,
		"-c", "primary_slot_name="+names.slot,
	)
	spec.Ports = []docker.PortBinding{{ContainerPort: postgresContainerPort, HostPort: primary.port, HostIP: bindIP}}
	if desired.Resources != nil {
		spec.Resources = &docker.Resources{
			MemoryBytes:     desired.Resources.MemoryBytes,
			NanoCPUs:        desired.Resources.NanoCPUs,
			SwapMemoryBytes: desired.Resources.SwapMemoryBytes,
			CPUSetCPUs:      desired.Resources.CPUSetCPUs,
		}
	}
	// Set only for a non-default key owner, so other copies keep their fingerprint.
	keyOwner := 0
	if c.cfg.TLS != nil && tlsOwner(store.EnginePostgres, desired.Version) == postgresAlpineUID {
		keyOwner = postgresAlpineUID
	}
	shape, err := json.Marshal(struct {
		Image     string
		Command   []string
		Ports     []docker.PortBinding
		Resources *docker.Resources
		TLS       bool
		KeyOwner  int `json:",omitempty"`
	}{spec.Image, spec.Command, spec.Ports, spec.Resources, c.cfg.TLS != nil, keyOwner})
	if err != nil {
		return docker.ContainerSpec{}, fmt.Errorf("fingerprint copy spec: %w", err)
	}
	sum := sha256.Sum256(shape)
	spec.Labels[copyConfigLabel] = hex.EncodeToString(sum[:8])
	spec.Labels[copyMajorLabel] = strconv.Itoa(PostgresMajor(desired.Version))
	return spec, nil
}

func (c *CopyController) ensureReplica(ctx context.Context, row *store.DatabaseCopy, desired *store.DesiredDatabase, names copyNames, state *docker.ContainerState, primary *copyPrimary, bindIP string) (*docker.ContainerState, *reconcile.Result, error) {
	spec, err := c.replicaSpec(desired, names, primary, bindIP)
	if err != nil {
		return nil, nil, err
	}
	if state != nil && !state.LabelsUnknown && state.Labels[copyConfigLabel] != spec.Labels[copyConfigLabel] {
		if old := state.Labels[copyMajorLabel]; old != "" && old != spec.Labels[copyMajorLabel] {
			res, err := c.report(ctx, row, store.DatabaseCopyReport{State: store.DatabaseCopyNeedsReseed, Message: "the primary changed major version, remove and add the copy again"})
			return nil, &res, errors.Join(err, c.discard(ctx, names), c.dropSlot(ctx, names))
		}
		if err := c.removeContainer(ctx, names.container); err != nil {
			return nil, nil, err
		}
		state = nil
	}
	if state == nil {
		if err := c.prepareNode(ctx, names, desired.Version); err != nil {
			return nil, nil, c.execFailed("preparing the copy's node", err)
		}
		password, err := c.replPassword(ctx, names)
		if err != nil {
			return nil, nil, err
		}
		if err := c.writePassfile(ctx, desired, names, password); err != nil {
			return nil, nil, err
		}
		id, err := c.cfg.Runtime.Create(ctx, spec)
		if err != nil {
			return nil, nil, c.execFailed("creating the copy", err)
		}
		if err := c.cfg.Runtime.Start(ctx, id); err != nil {
			return nil, nil, c.execFailed("starting the copy", err)
		}
	} else if !state.Running {
		if err := c.cfg.Runtime.Start(ctx, state.ID); err != nil {
			return nil, nil, c.execFailed("starting the copy", err)
		}
	}
	fresh, err := c.cfg.Runtime.InspectByName(ctx, names.container)
	if err != nil {
		return nil, nil, fmt.Errorf("inspect the copy: %w", err)
	}
	if fresh == nil || !fresh.Running {
		res, err := c.report(ctx, row, store.DatabaseCopyReport{State: store.DatabaseCopyDisconnected, Message: "the copy's container is not running, see its logs"})
		return nil, &res, err
	}
	return fresh, nil, nil
}

// mirrorTLS keeps the copy refusing plaintext whenever the primary does.
func (c *CopyController) mirrorTLS(ctx context.Context, replica *docker.ContainerState, primary *copyPrimary) {
	if c.cfg.TLS == nil {
		return
	}
	want, err := dbaccess.Postgres{Exec: c.cfg.Primary, ContainerID: primary.id, Admin: c.cfg.Database, Database: c.cfg.Database}.TLSState(ctx)
	if err != nil {
		return
	}
	copyPG := dbaccess.Postgres{Exec: c.cfg.Runtime, ContainerID: replica.ID, Admin: c.cfg.Database, Database: c.cfg.Database}
	have, err := copyPG.TLSState(ctx)
	if err != nil || have == want {
		return
	}
	if err := copyPG.SetRequireTLS(ctx, want == dbaccess.TLSRequired); err != nil {
		slog.Warn("reconcile: could not mirror TLS enforcement to a database copy", slog.String("database", c.cfg.Database), slog.String("error", err.Error()))
	}
}

func (c *CopyController) checkHealth(ctx context.Context, row *store.DatabaseCopy, names copyNames, replica *docker.ContainerState, primary *copyPrimary) (reconcile.Result, error) {
	slot := dbaccess.QuoteLiteral(names.slot)
	onPrimary, err := queryRow(ctx, c.cfg.Primary, primary.id, fmt.Sprintf(`SELECT COALESCE(s.wal_status, ''), COALESCE(r.state, ''),
COALESCE(pg_wal_lsn_diff(pg_current_wal_lsn(), r.replay_lsn)::bigint::text, ''),
COALESCE(ceil(extract(epoch FROM r.replay_lag))::bigint::text, ''),
(SELECT setting FROM pg_settings WHERE name = 'max_slot_wal_keep_size')
FROM pg_replication_slots s LEFT JOIN pg_stat_replication r ON r.pid = s.active_pid WHERE s.slot_name = %s;`, slot))
	if err != nil {
		return c.hold(ctx, row, store.DatabaseCopyDisconnected, "cannot read replication state from the primary")
	}
	if onPrimary == nil || onPrimary[0] == "lost" {
		res, err := c.report(ctx, row, store.DatabaseCopyReport{State: store.DatabaseCopyNeedsReseed,
			Message: "the primary no longer keeps the WAL this copy needs, remove and add the copy again"})
		return res, errors.Join(err, c.discard(ctx, names), c.dropSlot(ctx, names))
	}
	current, err := strconv.Atoi(onPrimary[4])
	if err != nil {
		current = -1
	}
	if err := c.applySlotCap(ctx, primary.id, current); err != nil {
		return reconcile.Result{}, err
	}
	onCopy, err := queryRow(ctx, c.cfg.Runtime, replica.ID, `SELECT pg_is_in_recovery(),
CASE WHEN pg_last_wal_receive_lsn() = pg_last_wal_replay_lsn() THEN 0
ELSE COALESCE(ceil(extract(epoch FROM now() - pg_last_xact_replay_timestamp()))::bigint, -1) END;`)
	if err != nil || onCopy == nil {
		return c.hold(ctx, row, store.DatabaseCopyDisconnected, "the copy is not accepting connections yet")
	}
	if onCopy[0] != "t" {
		// Never leave a second writer running.
		res, err := c.report(ctx, row, store.DatabaseCopyReport{State: store.DatabaseCopyNeedsReseed, Message: "the copy left recovery and was stopped"})
		return res, errors.Join(err, c.removeContainer(ctx, names.container))
	}
	c.mirrorTLS(ctx, replica, primary)
	return c.report(ctx, row, copyHealth(onPrimary[1], onPrimary[2], onPrimary[3], onCopy[1], c.cfg.MaxLagSeconds(ctx)))
}

func optionalInt(s string) *int64 {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		return nil
	}
	return &n
}

// copyHealth turns what both servers say into a state. Unknown lag is never healthy.
func copyHealth(senderState, lagBytes, primaryLag, copyAge string, maxLag int) store.DatabaseCopyReport {
	if senderState == "" {
		return store.DatabaseCopyReport{State: store.DatabaseCopyDisconnected, Message: "the copy is not connected to the primary"}
	}
	r := store.DatabaseCopyReport{State: store.DatabaseCopyLagging, LagBytes: optionalInt(lagBytes)}
	seconds := optionalInt(copyAge)
	if p := optionalInt(primaryLag); p != nil && seconds != nil && *p > *seconds {
		seconds = p
	}
	r.LagSeconds = seconds
	switch {
	case senderState != "streaming":
		r.Message = "the copy is catching up (" + senderState + ")"
	case seconds == nil:
		r.Message = "replay lag is unknown"
	case *seconds > int64(maxLag):
		r.Message = fmt.Sprintf("replay lag %ds is past the limit of %ds", *seconds, maxLag)
	default:
		r.State = store.DatabaseCopyStreaming
	}
	return r
}

// CopyContainerName is the container of a replica in a zone.
func CopyContainerName(db, zone string) string { return namesForCopy(db, zone).container }

// CopyDataVolumeName is the data volume of a replica in a zone.
func CopyDataVolumeName(db, zone string) string { return namesForCopy(db, zone).data }
