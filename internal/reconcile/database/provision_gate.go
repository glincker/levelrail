package database

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/dbprovision"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// Environment variables for the waiting steps of creating a database.
const (
	EnvDockerWaitInterval    = "APP_DB_DOCKER_WAIT_INTERVAL"
	EnvReadyProbeInterval    = "APP_DB_READY_PROBE_INTERVAL"
	EnvReadyTimeout          = "APP_DB_READY_TIMEOUT"
	defaultDockerWait        = 3 * time.Second
	defaultReadyProbe        = 2 * time.Second
	defaultReadyTimeout      = 2 * time.Minute
	reasonWaitingForDocker   = "WaitingForDocker"
	reasonNotAccepting       = "NotAcceptingConnections"
	reasonVolumeIncompatible = "VolumeIncompatible"
	reasonVolumeFailed       = "VolumeFailed"
	probeDialTimeout         = time.Second
)

func durationFromEnv(key string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(os.Getenv(key)); err == nil && d > 0 {
		return d
	}
	return def
}

// volumeAdmin is what the local Docker client offers for finding and removing
// a leftover volume; runtimes without it (remote nodes) skip that check.
type volumeAdmin interface {
	ListNamedVolumes(ctx context.Context) ([]docker.NamedVolume, error)
	RemoveVolume(ctx context.Context, name string) error
}

type volumeResolver interface {
	SetDatabaseVolumeResolved(ctx context.Context, name string) error
}

// waitForDocker reports a Docker that does not answer as a waiting state, not a
// failure: the engine asks for another pass and backs off by itself.
func (c *Controller) waitForDocker(err error) reconcile.Result {
	c.prov.Start(dbprovision.StepDockerCheck, "Waiting for Docker: "+err.Error())
	res := notReady(reasonWaitingForDocker, err)
	res.RequeueAfter = durationFromEnv(EnvDockerWaitInterval, defaultDockerWait)
	return res
}

// settleVolume decides what to do with a data volume that already exists when a
// brand new database is created. stop is true when this pass must end with res.
// Discard deletes data, so it runs only while the database has never had a container of its own.
func (c *Controller) settleVolume(ctx context.Context, desired *store.DesiredDatabase, volName string, fresh bool) (res reconcile.Result, stop bool) {
	if desired.VolumeResolved {
		return reconcile.Result{}, false
	}
	if !fresh {
		// The container may hold the only copy of its data, so it is never removed for the owner.
		if desired.ExistingVolume == "discard" {
			return notReady(reasonVolumeFailed, fmt.Errorf("container %s already exists, so volume %s was not discarded and nothing was changed; if you remove that container, the volume and its data will then be deleted", containerName(c.dbName), volName)), true
		}
		// A database with a container has its volume settled: latch it so no later pass can block or discard.
		if err := c.markVolumeResolved(ctx, desired, true); err != nil {
			return notReady(reasonVolumeFailed, err), true
		}
		return reconcile.Result{}, false
	}
	adm, ok := c.runtime.(volumeAdmin)
	if !ok {
		return reconcile.Result{}, false
	}
	vols, err := adm.ListNamedVolumes(ctx)
	if err != nil {
		if c.prov != nil {
			return c.waitForDocker(err), true
		}
		return notReady(reasonVolumeFailed, err), true
	}
	var found *docker.NamedVolume
	for i := range vols {
		if vols[i].Name == volName {
			found = &vols[i]
		}
	}
	if found == nil {
		return reconcile.Result{}, false
	}
	volMajor := ""
	if desired.ExistingVolume != "discard" {
		if rd, ok := c.runtime.(VolumeFileReader); ok {
			volMajor = DetectVolumeMajor(ctx, rd, desired.Engine, volName)
		}
		if !VolumeCompatible(desired.Engine, volMajor, desired.Version) {
			return notReady(reasonVolumeIncompatible, errors.New(IncompatibleVolumeMessage(volName, volMajor, desired.Version))), true
		}
	}
	switch desired.ExistingVolume {
	case "reuse":
		return reconcile.Result{}, false
	case "discard":
		if found.Mounted {
			return notReady(reasonVolumeFailed, fmt.Errorf("volume %s is still attached to a container; wait for the old database to stop and retry", volName)), true
		}
		if err := adm.RemoveVolume(ctx, volName); err != nil {
			return notReady(reasonVolumeFailed, fmt.Errorf("remove leftover volume %s: %w", volName, err)), true
		}
		return reconcile.Result{}, false
	}
	return notReady(dbprovision.ReasonLeftoverVolume, &dbprovision.LeftoverVolumeError{Name: volName, SizeBytes: found.SizeBytes, Version: volMajor}), true
}

// markVolumeResolved must succeed before a container is created: an unmarked database can still discard.
func (c *Controller) markVolumeResolved(ctx context.Context, desired *store.DesiredDatabase, fresh bool) error {
	if !fresh || desired.VolumeResolved {
		return nil
	}
	if r, ok := c.store.(volumeResolver); ok {
		if err := r.SetDatabaseVolumeResolved(ctx, c.dbName); err != nil {
			return fmt.Errorf("database/%s: record volume decision: %w", c.dbName, err)
		}
	}
	return nil
}

// WithReadyProbe replaces the TCP connect probe, for tests.
func WithReadyProbe(fn func(ctx context.Context, addr string) error) Option {
	return func(c *Controller) { c.probe = fn }
}

func dialProbe(ctx context.Context, addr string) error {
	d := net.Dialer{Timeout: probeDialTimeout}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("connect %s: %w", addr, err)
	}
	return conn.Close()
}

// probeReady checks that the engine port accepts connections on the container
// address. ok is false when the pass must end with res (still starting, or timed out).
func (c *Controller) probeReady(ctx context.Context, state *docker.ContainerState, engine string, port int) (res reconcile.Result, ok bool) {
	_, watching := c.watchFor(state)
	if state == nil {
		return reconcile.Result{}, true
	}
	if c.prov == nil && !watching {
		res, unstable := c.unstableResult(ctx, containerName(c.dbName))
		return res, !unstable
	}
	ip := ""
	for _, n := range state.Networks {
		if n.IPAddress != "" {
			ip = n.IPAddress
			break
		}
	}
	// Docker Desktop does not route container IPs to the host, so a host-side
	// dial can never succeed there.
	// DocumentDB is probed by exec, so it needs no address and works on every host OS.
	execProbe := engine == store.EngineDocumentDB
	if !execProbe && (ip == "" || (c.probe == nil && runtime.GOOS != "linux")) {
		if res, unstable := c.unstableResult(ctx, containerName(c.dbName)); unstable {
			return res, false
		}
		c.shared.clearWatch(c.dbName)
		c.prov.Done(dbprovision.StepWaitReady, "container is running")
		return reconcile.Result{}, true
	}
	probe := c.probe
	if probe == nil {
		probe = dialProbe
	}
	if execProbe {
		probe = func(ctx context.Context, _ string) error { return c.documentDBReady(ctx, state.ID) }
	}
	addr := net.JoinHostPort(ip, strconv.Itoa(port))
	err := probe(ctx, addr)
	if err == nil {
		c.shared.clearWatch(c.dbName)
		c.prov.Done(dbprovision.StepWaitReady, "accepting connections on port "+strconv.Itoa(port))
		return reconcile.Result{}, true
	}
	if w, ok := c.watchFor(state); ok {
		if c.clock().Sub(w.started) > durationFromEnv(EnvReadyTimeout, defaultReadyTimeout) {
			return notReady(reasonNotAccepting, fmt.Errorf("the database did not accept connections on port %d in time after new engine parameters: %w", port, c.withLastOutput(ctx, err))), false
		}
	} else if !state.Created.IsZero() && time.Since(state.Created) > durationFromEnv(EnvReadyTimeout, defaultReadyTimeout) {
		return notReady(reasonNotAccepting, fmt.Errorf("the database did not accept connections on port %d in time: %w", port, c.withLastOutput(ctx, err))), false
	}
	if res, loop := c.crashLoopResult(ctx, containerName(c.dbName)); loop {
		return res, false
	}
	c.prov.Start(dbprovision.StepWaitReady, "waiting for port "+strconv.Itoa(port)+" to accept connections")
	res = notReady("Starting", errors.New("waiting for the database to accept connections"))
	res.RequeueAfter = durationFromEnv(EnvReadyProbeInterval, defaultReadyProbe)
	if execProbe {
		// Each check starts a Node process inside the container, so poll it less often.
		res.RequeueAfter = durationFromEnv(EnvDocumentDBProbeInterval, defaultDocumentDBProbeInterval)
	}
	return res, false
}

func settingsSummary(d *store.DesiredDatabase) string {
	size := "default size"
	if d.Resources != nil && d.Resources.MemoryBytes > 0 {
		size = fmt.Sprintf("%d MiB memory", d.Resources.MemoryBytes>>20)
	}
	if d.BackupSchedule != "" {
		return size + ", backups " + d.BackupSchedule
	}
	return size + ", no scheduled backups"
}
