package backup

import (
	"context"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// VolumeNodeFunc returns the runtime of the node an app's volumes live on, nil for this server.
type VolumeNodeFunc func(ctx context.Context, serviceName string) (docker.Runtime, error)

// ServiceGetter loads an app's desired state.
type ServiceGetter interface {
	GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
}

// AppVolumeNodes resolves each app to its node's runtime, failing rather than falling back to this server.
func AppVolumeNodes(apps ServiceGetter, resolve func(nodeID string) (docker.Runtime, error)) VolumeNodeFunc {
	// ref: 979b0811725f
	return func(ctx context.Context, serviceName string) (docker.Runtime, error) {
		// External apps run on this server and have no app record.
		if IsExternalOwner(serviceName) {
			return nil, nil
		}
		svc, err := apps.GetDesiredService(ctx, serviceName)
		if err != nil {
			return nil, fmt.Errorf("backup: find the node of app %q: %w", serviceName, err)
		}
		if svc.NodeID == "" {
			return nil, nil
		}
		rt, err := resolve(svc.NodeID)
		if err != nil {
			return nil, fmt.Errorf("backup: app %q runs on node %q, which is not reachable: %w", serviceName, svc.NodeID, err)
		}
		return rt, nil
	}
}

func (f VolumeNodeFunc) runtime(ctx context.Context, serviceName string) (docker.Runtime, error) {
	if f == nil {
		return nil, nil
	}
	return f(ctx, serviceName)
}

// externalOwnerPrefix marks history of an external app's volume. App names cannot hold a colon.
const externalOwnerPrefix = "external:"

// ExternalOwner is the service name an external app's volume backups are recorded under.
func ExternalOwner(app string) string { return externalOwnerPrefix + app }

// IsExternalOwner reports whether a backup service name stands for an external app.
func IsExternalOwner(service string) bool { return strings.HasPrefix(service, externalOwnerPrefix) }

type nodeVolumeLister interface {
	ListNodeVolumes(ctx context.Context) ([]docker.NamedVolume, error)
}

// requireNodeVolume stops a node backup from mounting, and so creating, a volume that is not there.
func requireNodeVolume(ctx context.Context, rt docker.Runtime, serviceName, volume string) error {
	lister, ok := rt.(nodeVolumeLister)
	if !ok {
		return nil
	}
	vols, err := lister.ListNodeVolumes(ctx)
	if err != nil {
		return fmt.Errorf("backup: cannot list volumes on the node of app %q (upgrade the node agent if it is too old): %w", serviceName, err)
	}
	for _, v := range vols {
		if v.Name == volume {
			return nil
		}
	}
	return fmt.Errorf("backup: volume %q does not exist on the node of app %q", volume, serviceName)
}

// onAppNode returns r, or a copy that reads serviceName's volume on the node holding it.
func (r *Runner) onAppNode(ctx context.Context, serviceName, dockerVolumeName string) (*Runner, error) {
	rt, err := r.Nodes.runtime(ctx, serviceName)
	if err != nil || rt == nil {
		return r, err
	}
	if err := requireNodeVolume(ctx, rt, serviceName, dockerVolumeName); err != nil {
		return r, err
	}
	node := *r
	node.nodeRuntime = rt
	node.VolumeArchiver = opsArchiver{ops: NewLocalVolumeOps(rt)}
	node.SqliteSnapshotter = &ContainerSqliteSnapshotter{Runtime: rt}
	return &node, nil
}
