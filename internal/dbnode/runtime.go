// Package dbnode routes container and volume calls for a managed database to
// the node that database lives on, resolved on every call so a moved one follows.
package dbnode

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// ErrRemoteUnsupported marks an operation that only works on the control plane node.
var ErrRemoteUnsupported = errors.New("not supported for a database on another node yet")

// Databases lists the desired databases and their node placement.
type Databases interface {
	ListDesiredDatabases(ctx context.Context) ([]store.DesiredDatabase, error)
}

// Runtime is a docker.Runtime that sends each database's calls to its own node.
// Anything that is not a database container or volume stays local.
type Runtime struct {
	docker.Runtime
	databases Databases
	resolve   func(nodeID string) (docker.Runtime, error)
	localOnly string
	// ids remembers where a container ID was seen, since later calls carry no name.
	ids sync.Map
}

// New routes through resolve, which answers for any node ID.
func New(local docker.Runtime, databases Databases, resolve func(nodeID string) (docker.Runtime, error)) *Runtime {
	return &Runtime{Runtime: local, databases: databases, resolve: resolve}
}

// LocalOnly refuses databases on other nodes, naming the operation in the error.
func LocalOnly(local docker.Runtime, databases Databases, resolve func(nodeID string) (docker.Runtime, error), operation string) *Runtime {
	r := New(local, databases, resolve)
	r.localOnly = operation
	return r
}

type volumeRemover interface {
	RemoveVolume(ctx context.Context, name string) error
}

type volumeChecker interface {
	VolumeExists(ctx context.Context, name string) (bool, error)
}

// containerOf matches a database's own container and its upgrade helpers.
func containerOf(ref, db string) bool {
	return ref == "db-"+db || strings.HasPrefix(ref, "db-"+db+"-upgrade-")
}

// volumeOf matches a database's data, snapshot and WAL archive volumes.
func volumeOf(ref, db string) bool {
	data := "db-" + db + "-data"
	return ref == data || strings.HasPrefix(ref, data+"-pre") || ref == "db-"+db+"-wal-archive"
}

// lookup returns the runtime for ref, or nil when ref is local.
func (r *Runtime) lookup(ctx context.Context, ref string, match func(ref, db string) bool) (docker.Runtime, error) {
	if !strings.HasPrefix(ref, "db-") {
		return nil, nil
	}
	databases, err := r.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, fmt.Errorf("find the node of %q: %w", ref, err)
	}
	for _, d := range databases {
		if !match(ref, d.Name) {
			continue
		}
		if d.NodeID == "" {
			return nil, nil
		}
		rt, err := r.resolve(d.NodeID)
		if err != nil {
			return nil, fmt.Errorf("database %q is on node %q, which is offline or not connected; bring the node back and retry: %w", d.Name, d.NodeID, err)
		}
		if _, local := rt.(agent.Local); local {
			return nil, nil
		}
		if r.localOnly != "" {
			return nil, fmt.Errorf("database %q is on node %q: %s is %w", d.Name, d.NodeID, r.localOnly, ErrRemoteUnsupported)
		}
		return rt, nil
	}
	return nil, nil
}

// container picks the runtime for a container name or a previously seen ID.
func (r *Runtime) container(ctx context.Context, ref string) (docker.Runtime, error) {
	if rt, ok := r.ids.Load(ref); ok {
		return rt.(docker.Runtime), nil
	}
	rt, err := r.lookup(ctx, ref, containerOf)
	if err != nil || rt != nil {
		return rt, err
	}
	return r.Runtime, nil
}

func (r *Runtime) volume(ctx context.Context, name string) (docker.Runtime, error) {
	rt, err := r.lookup(ctx, name, volumeOf)
	if err != nil || rt != nil {
		return rt, err
	}
	return r.Runtime, nil
}

func (r *Runtime) remember(id string, rt docker.Runtime) {
	if id != "" && rt != r.Runtime {
		r.ids.Store(id, rt)
	}
}

// InspectByName implements docker.Runtime.
func (r *Runtime) InspectByName(ctx context.Context, name string) (*docker.ContainerState, error) {
	rt, err := r.container(ctx, name)
	if err != nil {
		return nil, err
	}
	state, err := rt.InspectByName(ctx, name)
	if err == nil && state != nil {
		r.remember(state.ID, rt)
	}
	return state, err
}

// Create places a helper beside the database whose volume it mounts.
func (r *Runtime) Create(ctx context.Context, spec docker.ContainerSpec) (string, error) {
	var target docker.Runtime
	for _, v := range spec.Volumes {
		rt, err := r.lookup(ctx, v.Name, volumeOf)
		if err != nil {
			return "", err
		}
		if rt != nil {
			target = rt
			break
		}
	}
	if target == nil {
		rt, err := r.container(ctx, spec.Name)
		if err != nil {
			return "", err
		}
		target = rt
	}
	id, err := target.Create(ctx, spec)
	if err == nil {
		r.remember(id, target)
	}
	return id, err
}

// Start implements docker.Runtime.
func (r *Runtime) Start(ctx context.Context, id string) error {
	rt, err := r.container(ctx, id)
	if err != nil {
		return err
	}
	return rt.Start(ctx, id)
}

// Stop implements docker.Runtime.
func (r *Runtime) Stop(ctx context.Context, id string, timeout time.Duration) error {
	rt, err := r.container(ctx, id)
	if err != nil {
		return err
	}
	return rt.Stop(ctx, id, timeout)
}

// Remove implements docker.Runtime.
func (r *Runtime) Remove(ctx context.Context, id string, force bool) error {
	rt, err := r.container(ctx, id)
	if err != nil {
		return err
	}
	if err := rt.Remove(ctx, id, force); err != nil {
		return err
	}
	r.ids.Delete(id)
	return nil
}

// Exec implements docker.Runtime.
func (r *Runtime) Exec(ctx context.Context, ref string, cmd []string) (io.ReadCloser, error) {
	rt, err := r.container(ctx, ref)
	if err != nil {
		return nil, err
	}
	return rt.Exec(ctx, ref, cmd)
}

// ExecWithInput implements docker.Runtime.
func (r *Runtime) ExecWithInput(ctx context.Context, ref string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	rt, err := r.container(ctx, ref)
	if err != nil {
		return nil, err
	}
	return rt.ExecWithInput(ctx, ref, cmd, stdin)
}

// EnsureVolume implements docker.Runtime.
func (r *Runtime) EnsureVolume(ctx context.Context, name string) error {
	rt, err := r.volume(ctx, name)
	if err != nil {
		return err
	}
	return rt.EnsureVolume(ctx, name)
}

// RemoveVolume removes a volume on the node that holds it.
func (r *Runtime) RemoveVolume(ctx context.Context, name string) error {
	rt, err := r.volume(ctx, name)
	if err != nil {
		return err
	}
	v, ok := rt.(volumeRemover)
	if !ok {
		return fmt.Errorf("remove volume %q: %w", name, ErrRemoteUnsupported)
	}
	return v.RemoveVolume(ctx, name)
}

// VolumeExists checks the node that holds the volume.
func (r *Runtime) VolumeExists(ctx context.Context, name string) (bool, error) {
	rt, err := r.volume(ctx, name)
	if err != nil {
		return false, err
	}
	v, ok := rt.(volumeChecker)
	if !ok {
		return false, fmt.Errorf("this restore needs to check volume %q, which is %w", name, ErrRemoteUnsupported)
	}
	return v.VolumeExists(ctx, name)
}
