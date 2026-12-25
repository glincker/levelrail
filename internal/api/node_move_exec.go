package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/eventhook"
	"github.com/glincker/levelrail/internal/gpu"
	"github.com/glincker/levelrail/internal/models"
	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// moveExecutor implements nodemove.Executor and nodemove.DrainPlanner
// against the router's stores and node runtimes.
type moveExecutor struct {
	rt *Router
	// dry makes target choice and preflight a preview: nothing is written.
	dry bool
	// leaving maps each database a drain preview already sends off the node to its target.
	leaving map[string]string
}

var (
	_ nodemove.Executor     = (*moveExecutor)(nil)
	_ nodemove.DrainPlanner = (*moveExecutor)(nil)
	_ nodemove.StopGuard    = (*moveExecutor)(nil)
)

func (e *moveExecutor) sameNode(a, b string) bool {
	return application.SameNode(a, b, e.rt.localNodeID)
}

func (e *moveExecutor) meshEnabled() bool { return e.rt.localNodeID != "" }

// notify hands a move or drain event to webhooks and the change stream.
// Neither blocks, and nothing here reports back to the runner.
func (e *moveExecutor) notify(ev nodemove.Event) {
	status := http.StatusOK
	topic, name := changeNodes, ""
	switch {
	case ev.Move != nil:
		name, topic = ev.Move.Resource, changeApps
		if ev.Move.Kind == store.NodeMoveKindDatabase {
			topic = changeDatabases
		}
		if ev.Move.Status == store.NodeMoveStatusFailed {
			status = http.StatusInternalServerError
		}
	case ev.Drain != nil:
		name = ev.Drain.NodeID
		if ev.Drain.Status == store.NodeMoveStatusFailed {
			status = http.StatusInternalServerError
		}
	}
	e.rt.changes.PublishDetail(topic, name, ev.Type, status)
	if ev.Move != nil {
		e.rt.changes.Publish(changeNodes, "")
	}
	if e.rt.eventWebhooks != nil {
		e.rt.eventWebhooks.Emit(eventhook.Event{Type: ev.Type, Data: ev.Data()})
	}
}

// Preflight refuses moves that cannot work and prepares database mesh
// endpoints for any connection the move makes cross-node.
func (e *moveExecutor) Preflight(ctx context.Context, m store.NodeMove) error {
	current, err := e.rt.currentNode(ctx, m.Kind, m.Resource)
	if isResourceNotFound(err) {
		return nodemove.Permanent(fmt.Errorf("%s %q no longer exists", m.Kind, m.Resource))
	} else if err != nil {
		return err
	}
	if !e.sameNode(current, m.FromNodeID) {
		return nodemove.Permanent(fmt.Errorf("%s %q was placed elsewhere since this move started", m.Kind, m.Resource))
	}
	if err := e.rt.checkPlacement(ctx, m.Kind, m.Resource, m.ToNodeID); err != nil {
		return nodemove.Permanent(err)
	}
	if m.Kind == store.NodeMoveKindDatabase {
		if err := e.rt.databaseMoveBlock(ctx, m.Resource); err != nil {
			return err
		}
	}
	inDrain := m.DrainID != ""
	if m.Kind == store.NodeMoveKindApp {
		svc, err := e.rt.apps.GetDesiredService(ctx, m.Resource)
		if err != nil {
			return err
		}
		if len(svc.BindMounts) > 0 {
			return nodemove.Permanent(fmt.Errorf("app %q mounts host directories, which cannot be copied between nodes: replace them with named volumes or move the data by hand", m.Resource))
		}
		if _, why, err := e.rt.withReleasedMounts(ctx, *svc); err != nil {
			return err
		} else if why != "" {
			return nodemove.Permanent(errors.New(why))
		}
		if err := e.checkImageDelivery(ctx, svc, m.ToNodeID); err != nil {
			return err
		}
		for _, dbName := range serviceDatabaseRefs(svc) {
			db, err := e.rt.databases.GetDesiredDatabase(ctx, dbName)
			if errors.Is(err, store.ErrDatabaseNotFound) {
				continue
			} else if err != nil {
				return err
			}
			// Databases go first in a drain, so one still on the source is staying there.
			if inDrain && !e.meshEnabled() && e.sameNode(e.databaseNode(db), m.FromNodeID) {
				return nodemove.Permanent(fmt.Errorf("app %q uses database %q, which stays on this server, and reaching it from another server needs mesh networking (APP_MESH_ENABLED=1)", m.Resource, db.Name))
			}
			if err := e.prepareCrossNode(ctx, db.Name, !e.sameNode(db.NodeID, m.ToNodeID), inDrain); err != nil {
				return err
			}
		}
	} else {
		dependents, err := e.dependents(ctx, m.Resource)
		if err != nil {
			return err
		}
		cross := false
		for _, svc := range dependents {
			cross = cross || !e.sameNode(svc.NodeID, m.ToNodeID)
		}
		if err := e.prepareCrossNode(ctx, m.Resource, cross, inDrain); err != nil {
			return err
		}
	}
	if m.Stateful {
		if _, err := e.rt.execRuntime(m.FromNodeID); err != nil {
			return fmt.Errorf("source node is not reachable, its data cannot be copied yet: %w", err)
		}
		if err := e.checkDataMethod(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

// imageReceiver is a remote node the control plane can send its own builds to.
type imageReceiver interface {
	CheckImageDelivery(ctx context.Context, ref string) error
}

// checkImageDelivery refuses a move whose image was built here and cannot get to the target.
func (e *moveExecutor) checkImageDelivery(ctx context.Context, svc *store.DesiredService, toNodeID string) error {
	if svc.LocalImageID() == "" {
		return nil
	}
	runtime, err := e.rt.execRuntimeFor(toNodeID)
	if err != nil {
		return fmt.Errorf("the target node is not reachable, so the image of app %q cannot be sent to it yet: %w", svc.Name, err)
	}
	if node, ok := runtime.(imageReceiver); ok {
		err = node.CheckImageDelivery(ctx, svc.Image)
	} else if images, ok := runtime.(docker.ImageInspector); ok {
		var id string
		if id, err = images.InspectImageID(ctx, svc.Image); err == nil && id == "" {
			err = agent.ErrImageSourceMissing
		}
	}
	if err == nil {
		return nil
	}
	err = fmt.Errorf("the image of app %q cannot be sent to the target node: %w", svc.Name, err)
	if errors.Is(err, agent.ErrImageDeliveryUnsupported) || errors.Is(err, agent.ErrImageSourceMissing) {
		return nodemove.Permanent(err)
	}
	return err
}

// PrePull puts the image on the target while the source still serves, so a
// large image adds no downtime. An image behind a stored login is skipped, and
// one built here is always sent, because the target has no other way to get it.
func (e *moveExecutor) PrePull(ctx context.Context, m store.NodeMove) (string, error) {
	rs := e.rt.RuntimeSettings()
	if m.Kind == store.NodeMoveKindApp {
		svc, err := e.rt.apps.GetDesiredService(ctx, m.Resource)
		if err != nil {
			return "", err
		}
		if svc.LocalImageID() != "" {
			return e.sendBuiltImage(ctx, svc.Image, m.ToNodeID)
		}
	}
	if !rs.Bool(ctx, runtimesettings.KeyNodeMovePrepull) {
		return "pre-pull is turned off", nil
	}
	var ref string
	if m.Kind == store.NodeMoveKindDatabase {
		db, err := e.rt.databases.GetDesiredDatabase(ctx, m.Resource)
		if err != nil {
			return "", err
		}
		ref = database.ImageRef(db.Engine, db.Version)
	} else {
		svc, err := e.rt.apps.GetDesiredService(ctx, m.Resource)
		if err != nil {
			return "", err
		}
		switch {
		case svc.Image == "":
			return "no image to pull", nil
		case svc.RegistryCredentialID != "":
			return "image needs a stored registry login, so the target pulls it on start", nil
		}
		ref = svc.Image
	}
	runtime, err := e.rt.execRuntime(m.ToNodeID)
	if err != nil {
		return "", fmt.Errorf("resolve target runtime: %w", err)
	}
	puller, ok := runtime.(docker.ImagePuller)
	if !ok {
		return "target node cannot pre-pull", nil
	}
	pullCtx, cancel := context.WithTimeout(ctx, rs.Duration(ctx, runtimesettings.KeyNodeMovePrepullTimeout))
	defer cancel()
	if err := puller.PullImage(pullCtx, ref, nil); err != nil {
		if errors.Is(err, agent.ErrAgentLacksCapability) {
			return "target agent is too old to pre-pull", nil
		}
		return "", err
	}
	return "pulled " + ref + " on the target node", nil
}

// sendBuiltImage has its own time limit (image_delivery.timeout), applied by the transport.
func (e *moveExecutor) sendBuiltImage(ctx context.Context, ref, toNodeID string) (string, error) {
	runtime, err := e.rt.execRuntimeFor(toNodeID)
	if err != nil {
		return "", fmt.Errorf("%w: resolve target runtime: %w", nodemove.ErrImageUndelivered, err)
	}
	puller, ok := runtime.(docker.ImagePuller)
	if _, remote := runtime.(imageReceiver); !ok || !remote {
		return "image was built on the control plane and is already there", nil
	}
	if err := puller.PullImage(ctx, ref, nil); err != nil {
		return "", fmt.Errorf("%w: %w", nodemove.ErrImageUndelivered, err)
	}
	return "sent " + ref + " to the target node", nil
}

// prepareCrossNode allocates dbName's mesh port when a connection to it
// becomes cross-node. Without the mesh such a move is refused, except
// inside a drain, where the app follows its database onto the same node.
func (e *moveExecutor) prepareCrossNode(ctx context.Context, dbName string, cross, inDrain bool) error {
	if !cross {
		return nil
	}
	if !e.meshEnabled() {
		if inDrain {
			return nil
		}
		return nodemove.Permanent(fmt.Errorf("this move puts database %q and an app that uses it on different nodes, which needs mesh networking (APP_MESH_ENABLED=1); move them together instead", dbName))
	}
	if err := e.meshPort(ctx, dbName); err != nil {
		return nodemove.Permanent(fmt.Errorf("allocate a mesh port for database %q: %w", dbName, err))
	}
	return nil
}

// meshPort reserves dbName's mesh port, or only checks one is free on a dry run.
func (e *moveExecutor) meshPort(ctx context.Context, dbName string) error {
	s, lo, hi := e.rt.multiNode.store, e.rt.multiNode.portMin, e.rt.multiNode.portMax
	if e.dry {
		return s.CheckDatabaseMeshPort(ctx, dbName, lo, hi)
	}
	_, err := s.EnsureDatabaseMeshPort(ctx, dbName, lo, hi)
	return err
}

func serviceDatabaseRefs(svc *store.DesiredService) []string {
	seen := map[string]bool{}
	var out []string
	for _, ref := range svc.DatabaseEnv {
		if !seen[ref.Database] {
			seen[ref.Database] = true
			out = append(out, ref.Database)
		}
	}
	if att := svc.DatabaseAttachment; att != nil && !seen[att.DatabaseName] {
		out = append(out, att.DatabaseName)
	}
	sort.Strings(out)
	return out
}

func (e *moveExecutor) dependents(ctx context.Context, dbName string) ([]store.DesiredService, error) {
	all, err := e.rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, err
	}
	var out []store.DesiredService
	for i := range all {
		for _, ref := range serviceDatabaseRefs(&all[i]) {
			if ref == dbName {
				out = append(out, all[i])
				break
			}
		}
	}
	return out, nil
}

// fenced stamps ctx with the app's token as recorded now, so call it after any placement change.
func (rt *Router) fenced(ctx context.Context, name string) context.Context {
	if r, ok := rt.apps.(interface {
		ServiceFenceToken(ctx context.Context, name string) (uint64, error)
	}); ok {
		return agent.FenceCtx(ctx, r.ServiceFenceToken, name)
	}
	return ctx
}

// BeforeStop implements nodemove.StopGuard.
func (e *moveExecutor) BeforeStop(ctx context.Context, m store.NodeMove) error {
	if m.Kind != store.NodeMoveKindDatabase {
		hold, err := e.rt.volumeWorkHold(ctx, m.Resource)
		if err == nil && hold != "" {
			err = errors.New(hold)
		}
		return err
	}
	return e.rt.databaseMoveBlock(ctx, m.Resource)
}

func (e *moveExecutor) Stop(ctx context.Context, kind, name, nodeID string) error {
	runtime, err := e.rt.execRuntime(nodeID)
	if err != nil {
		return fmt.Errorf("resolve node runtime: %w", err)
	}
	if kind == store.NodeMoveKindDatabase {
		if err := e.rt.databases.UpdateDatabaseSuspended(ctx, name, true); err != nil {
			return err
		}
		return database.New(name, e.rt.databases, runtime).Teardown(ctx)
	}
	if err := e.rt.endSleepOnHandStop(ctx, name); err != nil {
		return err
	}
	if err := e.rt.apps.UpdateServiceSuspended(ctx, name, true); err != nil {
		return err
	}
	return application.New(name, e.rt.apps, runtime, e.rt.teardownOpts...).Teardown(e.rt.fenced(ctx, name))
}

func (e *moveExecutor) CopyVolume(ctx context.Context, fromNodeID, toNodeID, volume string) error {
	src, err := e.rt.execRuntime(fromNodeID)
	if err != nil {
		return fmt.Errorf("resolve source runtime: %w", err)
	}
	dst, err := e.rt.execRuntime(toNodeID)
	if err != nil {
		return fmt.Errorf("resolve target runtime: %w", err)
	}
	if e.rt.runtimeSettings.Bool(ctx, runtimesettings.KeyVolumesRestoreSkipSafetyCopy) {
		ctx = backup.WithoutSafetyCopy(ctx)
	}
	// Created through the runtime so it carries the labels volume lists filter on.
	if err := dst.EnsureVolume(ctx, volume); err != nil {
		return fmt.Errorf("create volume on the target: %w", err)
	}
	ctx = backup.WithByteCounter(ctx, nodemove.ByteCounter(ctx))
	return backup.MoveVolume(ctx, &backup.ContainerVolumeArchiver{Runtime: src}, &backup.ContainerVolumeRestorer{Runtime: dst}, volume)
}

// VolumeSizes reads the sizes the source node's Docker reports, all or nothing.
func (e *moveExecutor) VolumeSizes(ctx context.Context, nodeID string, volumes []string) (int64, bool) {
	runtime, err := e.rt.execRuntime(nodeID)
	if err != nil {
		return 0, false
	}
	var list []docker.NamedVolume
	switch l := runtime.(type) {
	case interface {
		ListNodeVolumes(context.Context) ([]docker.NamedVolume, error)
	}:
		list, err = l.ListNodeVolumes(ctx)
	case interface {
		ListNamedVolumes(context.Context) ([]docker.NamedVolume, error)
	}:
		list, err = l.ListNamedVolumes(ctx)
	default:
		return 0, false
	}
	if err != nil {
		return 0, false
	}
	sizes := make(map[string]int64, len(list))
	for _, v := range list {
		sizes[v.Name] = v.SizeBytes
	}
	var total int64
	for _, name := range volumes {
		size, ok := sizes[name]
		if !ok || size < 0 {
			return 0, false
		}
		total += size
	}
	return total, true
}

func (e *moveExecutor) Place(ctx context.Context, kind, name, nodeID string) error {
	var err error
	if kind == store.NodeMoveKindDatabase {
		err = e.rt.databases.UpdateDatabaseNode(ctx, name, nodeID)
	} else {
		err = e.rt.apps.UpdateServiceNode(ctx, name, nodeID)
	}
	e.rt.nudgeReconciler()
	return err
}

func (e *moveExecutor) Resume(ctx context.Context, kind, name string) error {
	var err error
	if kind == store.NodeMoveKindDatabase {
		err = e.rt.databases.StartDatabaseUnlessUpgrading(ctx, name)
	} else if err = backup.CheckNoImport(name); err == nil {
		err = e.rt.apps.UpdateServiceSuspended(ctx, name, false)
	}
	e.rt.nudgeReconciler()
	return err
}

// Ready needs both a fresh Ready=True condition (reported after since)
// and a running container on nodeID, so a stale report from the source
// node can never pass for the target, nor can a leftover container in stale.
func (e *moveExecutor) Ready(ctx context.Context, kind, name, nodeID string, since time.Time, stale []string) (bool, string, error) {
	controller := applicationControllerName(name)
	if kind == store.NodeMoveKindDatabase {
		controller = databaseControllerName(name)
	}
	conds, err := e.rt.deploys.GetConditions(ctx, controller)
	if err != nil {
		return false, "", err
	}
	// reconcile_status stores milliseconds.
	since = since.Truncate(time.Millisecond)
	reason := "waiting for the first report from the target node"
	fresh := false
	for _, c := range conds {
		if c.Type != reconcile.ConditionTypeReady || c.LastTransitionTime.Before(since) {
			continue
		}
		fresh = c.Status == reconcile.ConditionTrue
		if !fresh {
			reason = strings.TrimSpace(c.Reason + ": " + c.Message)
		}
	}
	if !fresh {
		return false, reason, nil
	}
	runtime, err := e.rt.execRuntime(nodeID)
	if err != nil {
		return false, "", fmt.Errorf("resolve target runtime: %w", err)
	}
	if kind == store.NodeMoveKindDatabase {
		st, err := runtime.InspectByName(ctx, database.ContainerName(name))
		if err != nil {
			return false, "", err
		}
		if st == nil || !st.Running {
			return false, "database container is not running on the target node", nil
		}
		if slices.Contains(stale, st.ID) {
			return false, "the container on the target node is left over from an earlier move", nil
		}
		return true, "", nil
	}
	containers, err := runtime.ListByPrefix(ctx, name+"-")
	if err != nil {
		return false, "", err
	}
	for _, c := range containers {
		if svc, ok := application.ParseContainerName(c.Name); ok && svc == name && c.Running && !slices.Contains(stale, c.ID) {
			return true, "", nil
		}
	}
	return false, "no running container on the target node yet", nil
}

// RemoveFrom tears down an app's containers on one node. A failure is returned so the move runner
// retries with a freshly read token; an unfenced background retry could outrun a newer placement.
func (e *moveExecutor) RemoveFrom(ctx context.Context, kind, name, nodeID string) error {
	runtime, err := e.rt.execRuntime(nodeID)
	if err == nil {
		if kind == store.NodeMoveKindDatabase {
			err = database.New(name, e.rt.databases, runtime).Teardown(ctx)
		} else {
			err = application.New(name, e.rt.apps, runtime, e.rt.teardownOpts...).Teardown(e.rt.fenced(ctx, name))
		}
	}
	return err
}

// sweepSource removes what a pass already in flight created on the source after a stateful move
// stopped it there. It leaves the node alone when the resource runs there again.
func (e *moveExecutor) sweepSource(ctx context.Context, m store.NodeMove) error {
	if !m.Stateful {
		return nil
	}
	home, err := e.rt.currentNode(ctx, m.Kind, m.Resource)
	if isResourceNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check the source node for leftovers: %w", err)
	}
	if e.sameNode(home, m.FromNodeID) {
		return nil
	}
	if m.Kind == store.NodeMoveKindApp {
		svc, err := e.rt.apps.GetDesiredService(ctx, m.Resource)
		if err != nil {
			return fmt.Errorf("check the source node for leftovers: %w", err)
		}
		if slices.ContainsFunc(svc.ReplicaNodes, func(n string) bool { return e.sameNode(n, m.FromNodeID) }) {
			return nil
		}
	}
	if err := e.RemoveFrom(ctx, m.Kind, m.Resource, m.FromNodeID); err != nil {
		return fmt.Errorf("remove leftovers on the source node: %w", err)
	}
	return nil
}

// Finalize clears the source node, then restarts a moved database's dependents so they
// pick up its new address; their connection name and port stay the same.
func (e *moveExecutor) Finalize(ctx context.Context, m store.NodeMove) error {
	return errors.Join(e.sweepSource(ctx, m), e.restartDependents(ctx, m))
}

func (e *moveExecutor) restartDependents(ctx context.Context, m store.NodeMove) error {
	if m.Kind != store.NodeMoveKindDatabase {
		return nil
	}
	dependents, err := e.dependents(ctx, m.Resource)
	if err != nil {
		return err
	}
	var failed []string
	for _, svc := range dependents {
		if err := e.rt.restartKeepingPending(ctx, svc.Name); err != nil {
			failed = append(failed, svc.Name)
		}
	}
	e.rt.nudgeReconciler()
	if len(failed) > 0 {
		return fmt.Errorf("restart dependents %s", strings.Join(failed, ", "))
	}
	return nil
}

func (e *moveExecutor) Cordon(ctx context.Context, nodeID string) error {
	return e.rt.nodes.SetNodeSchedulable(ctx, nodeID, false)
}

// Remaining lists databases first, then apps, so apps can follow.
func (e *moveExecutor) Remaining(ctx context.Context, nodeID string) ([]nodemove.Resource, error) {
	ids := []string{nodeID}
	if nodeID == e.rt.localNodeID && nodeID != "" {
		ids = append(ids, "")
	}
	var out []nodemove.Resource
	for _, id := range ids {
		dbs, err := e.rt.databases.ListDesiredDatabasesByNode(ctx, id)
		if err != nil {
			return nil, err
		}
		for _, d := range dbs {
			out = append(out, nodemove.Resource{Kind: store.NodeMoveKindDatabase, Name: d.Name, Volumes: databaseVolumes(d)})
		}
	}
	for _, id := range ids {
		svcs, err := e.rt.apps.ListDesiredServicesByNode(ctx, id)
		if err != nil {
			return nil, err
		}
		for _, s := range svcs {
			volumes, err := e.rt.volumesToMove(ctx, s)
			if err != nil {
				return nil, err
			}
			out = append(out, nodemove.Resource{Kind: store.NodeMoveKindApp, Name: s.Name, Volumes: volumes})
		}
	}
	return out, nil
}

func databaseVolumes(d store.DesiredDatabase) []string {
	vols := []string{database.DataVolumeName(d.Name)}
	if d.PITREnabled {
		vols = append(vols, database.WALArchiveVolumeName(d.Name))
	}
	return vols
}

func serviceVolumes(s store.DesiredService) []string {
	out := make([]string, 0, len(s.Volumes))
	for _, v := range s.Volumes {
		out = append(out, v.Name)
	}
	return out
}

// PickTarget honors an explicit drain target, keeps linked resources together when there is no
// mesh, sends GPU apps through the GPU planner, and otherwise spreads.
func (e *moveExecutor) PickTarget(ctx context.Context, res nodemove.Resource, fromNodeID, explicit string) (string, error) {
	group, err := e.drainGroup(ctx, res, fromNodeID)
	if err != nil {
		return "", err
	}
	target, err := e.pickTarget(ctx, res, group, fromNodeID, explicit)
	if err != nil {
		return "", err
	}
	// A drain skips what cannot cross architectures and says why, instead of failing on it.
	if _, err := e.dataMethod(ctx, res.Kind, res.Name, fromNodeID, target); nodemove.IsPermanent(err) {
		return "", &nodemove.BlockedError{Reason: err.Error()}
	} else if err != nil {
		return "", err
	}
	if err := e.drainPreflight(ctx, res, fromNodeID, target); err != nil {
		return "", err
	}
	return target, e.groupFits(ctx, res, group, fromNodeID, target)
}

// preflightFor runs the move's own preflight without starting it. It reserves nothing.
func (e *moveExecutor) preflightFor(ctx context.Context, res nodemove.Resource, from, to string, leaving map[string]string) error {
	if e.rt.execRuntime == nil {
		return nil
	}
	check := &moveExecutor{rt: e.rt, dry: true, leaving: leaving}
	return check.Preflight(ctx, store.NodeMove{
		Kind: res.Kind, Resource: res.Name, FromNodeID: from, ToNodeID: to, Volumes: res.Volumes,
		Stateful: res.Kind == store.NodeMoveKindDatabase || len(res.Volumes) > 0, DrainID: "preflight",
	})
}

// drainPreflight skips a resource that cannot move, with a reason, while its source still runs.
func (e *moveExecutor) drainPreflight(ctx context.Context, res nodemove.Resource, from, to string) error {
	err := e.preflightFor(ctx, res, from, to, e.leaving)
	switch {
	case err == nil:
		return nil
	case nodemove.IsPermanent(err):
		return &nodemove.BlockedError{Reason: err.Error()}
	case e.dry:
		return e.uncheckedBlock(res, err)
	default:
		// The started move retries this and then stops the drain.
		return nil
	}
}

func (e *moveExecutor) uncheckedBlock(res nodemove.Resource, err error) error {
	e.rt.logger.Warn("api: drain: move checks could not finish", slog.String("kind", res.Kind), slog.String("name", res.Name), slog.String("error", err.Error()))
	return &nodemove.BlockedError{Reason: "the checks before the move could not finish: make sure both servers are online, then try again"}
}

func (e *moveExecutor) pickTarget(ctx context.Context, res nodemove.Resource, group drainGroup, fromNodeID, explicit string) (string, error) {
	pinned := explicit != ""
	switch {
	case len(group.pins) > 1:
		return "", &nodemove.BlockedError{Reason: "its databases already run on different servers, and reaching both needs mesh networking (APP_MESH_ENABLED=1)"}
	case len(group.pins) == 1 && pinned && !e.sameNode(explicit, group.pins[0]):
		return "", &nodemove.BlockedError{Reason: "a database it is linked to already runs on another server than the drain target, and reaching it needs mesh networking (APP_MESH_ENABLED=1)"}
	case len(group.pins) == 1:
		explicit, pinned = group.pins[0], true
	}
	if res.Kind == store.NodeMoveKindApp {
		svc, err := e.rt.apps.GetDesiredService(ctx, res.Name)
		if err != nil {
			return "", err
		}
		if claim, ok := models.ServiceClaim(*svc); ok && e.rt.models != nil {
			return e.pickGPU(ctx, fromNodeID, explicit, pinned, claim)
		}
	}
	if pinned {
		if err := e.rt.checkPlacement(ctx, res.Kind, res.Name, explicit); err != nil {
			return "", &nodemove.BlockedError{Reason: err.Error()}
		}
		return explicit, nil
	}
	return e.decideTarget(ctx, res, fromNodeID)
}

// decideTarget asks the decision engine seam for the destination: next to a database that fits, else
// the spread choice. A paused decider freezes the drain step instead of picking another way.
func (e *moveExecutor) decideTarget(ctx context.Context, res nodemove.Resource, fromNodeID string) (string, error) {
	cands, req, err := e.rt.placementInput(ctx, res.Kind, res.Name, fromNodeID, true)
	if err != nil {
		return "", &nodemove.BlockedError{Reason: err.Error()}
	}
	var dbNodes []string
	if res.Kind == store.NodeMoveKindApp {
		if svc, err := e.rt.apps.GetDesiredService(ctx, res.Name); err == nil {
			dbNodes = e.databaseNodes(ctx, svc, fromNodeID)
		}
	}
	d, followed, err := core.PickTarget(ctx, res.Kind, res.Name, fromNodeID, cands, req, dbNodes)
	if errors.Is(err, core.ErrPaused) {
		return "", nodemove.ErrPaused
	}
	if err != nil {
		if e.rt.controlHostCanTake(ctx, res.Kind, res.Name, fromNodeID) {
			return "", nil
		}
		return "", &nodemove.BlockedError{Reason: err.Error()}
	}
	if !followed && !e.dry {
		e.rt.recordPlacement(ctx, res.Kind, res.Name, placementTriggerDrain, d)
	}
	return d.NodeID, nil
}

// databaseNodes lists where the app's databases run, leaving out the node being drained.
func (e *moveExecutor) databaseNodes(ctx context.Context, svc *store.DesiredService, fromNodeID string) []string {
	var out []string
	for _, dbName := range serviceDatabaseRefs(svc) {
		db, err := e.rt.databases.GetDesiredDatabase(ctx, dbName)
		if err != nil || e.sameNode(db.NodeID, fromNodeID) {
			continue
		}
		out = append(out, db.NodeID)
	}
	return out
}

func (e *moveExecutor) pickGPU(ctx context.Context, fromNodeID, explicit string, pinned bool, claim gpu.Claim) (string, error) {
	placer := &drainPlacer{rt: e.rt, fromID: fromNodeID, explicit: pinned, target: explicit}
	target, err := placer.next(ctx, &claim, drainRef{})
	var noGPU *errNoGPUTarget
	if errors.As(err, &noGPU) {
		return "", &nodemove.BlockedError{Reason: noGPU.reason}
	}
	return target, err
}

func (e *moveExecutor) Blocked(ctx context.Context, nodeID string) ([]store.NodeDrainBlocked, error) {
	blocks, err := e.rt.drainModelBlocks(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	copies, err := e.rt.drainCopyBlocks(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	blocks = append(blocks, copies...)
	out := make([]store.NodeDrainBlocked, 0, len(blocks))
	for _, b := range blocks {
		out = append(out, store.NodeDrainBlocked{Kind: b.Kind, Name: b.Name, Reason: b.Reason})
	}
	return out, nil
}
