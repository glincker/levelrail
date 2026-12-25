package api

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/extdb"
	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/store"
)

// Mount paths where a database keeps files that another CPU type may not read.
var databaseDataPaths = []string{
	"/var/lib/postgresql", "/var/lib/pgsql", "/var/lib/mysql", "/data/db", "/var/lib/mongodb",
	"/var/lib/clickhouse", "/var/lib/influxdb", "/var/lib/influxdb2", "/var/lib/couchdb", "/opt/couchdb/data",
	"/usr/share/elasticsearch/data", "/usr/share/opensearch/data", "/var/lib/cassandra", "/var/lib/neo4j",
	"/meili_data", "/qdrant/storage", "/var/lib/weaviate",
	"/bitnami/postgresql", "/bitnami/mysql", "/bitnami/mariadb", "/bitnami/mongodb",
}

// Database images beyond the adoptable engines of extdb.EngineForImage.
var embeddedStoreImages = []string{
	"clickhouse", "clickhouse-server", "elasticsearch", "opensearch", "couchdb", "influxdb", "meilisearch",
	"neo4j", "cassandra", "scylla", "cockroach", "timescaledb-ha", "qdrant", "weaviate", "chroma",
}

// databaseImage names the database an image runs when its files are CPU dependent, else "".
func databaseImage(image string) string {
	// ref: 11bb4eb56a2a
	if engine := extdb.EngineForImage(image); engine != "" {
		// Redis and Valkey snapshot files are portable.
		if engine == extdb.EngineRedis {
			return ""
		}
		return engine
	}
	ref, _, _ := strings.Cut(image, "@")
	base := path.Base(ref)
	base, _, _ = strings.Cut(strings.ToLower(base), ":")
	if slices.Contains(embeddedStoreImages, base) {
		return base
	}
	return ""
}

func databaseDataPath(containerPath string) bool {
	p := path.Clean(containerPath)
	return slices.ContainsFunc(databaseDataPaths, func(d string) bool { return p == d || strings.HasPrefix(p, d+"/") })
}

// databaseFilesVolume returns the first of svc's volumes (or only the named one) holding database
// files, judged by the mount path and image of every service that mounts it.
func (rt *Router) databaseFilesVolume(ctx context.Context, svc store.DesiredService, only string) (string, error) {
	if len(svc.Volumes) == 0 {
		return "", nil
	}
	all, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return "", fmt.Errorf("list apps sharing volumes: %w", err)
	}
	for _, v := range svc.Volumes {
		if only != "" && v.Name != only {
			continue
		}
		if databaseImage(svc.Image) != "" || databaseDataPath(v.ContainerPath) {
			return v.Name, nil
		}
		for _, other := range all {
			for _, o := range other.Volumes {
				if o.Name == v.Name && (databaseImage(other.Image) != "" || databaseDataPath(o.ContainerPath)) {
					return v.Name, nil
				}
			}
		}
	}
	return "", nil
}

// rawCopyRefusal explains why app's database files must not be copied from one node to
// another, "" when the copy is safe. An unknown CPU type is refused.
func (rt *Router) rawCopyRefusal(ctx context.Context, svc store.DesiredService, only, from, to string) (string, error) {
	exec := rt.moveExec()
	if exec.sameNode(from, to) {
		return "", nil
	}
	volume, err := rt.databaseFilesVolume(ctx, svc, only)
	if err != nil || volume == "" {
		return "", err
	}
	src, err := exec.nodeArch(ctx, from)
	if err != nil {
		return "", fmt.Errorf("read source CPU type: %w", err)
	}
	dst, err := exec.nodeArch(ctx, to)
	if err != nil {
		return "", fmt.Errorf("read target CPU type: %w", err)
	}
	if src != "" && src == dst {
		return "", nil
	}
	why := "the CPU type of the source or target node is not known (update or reconnect the agent there, on the control plane server check that Docker answers)"
	if src != "" && dst != "" {
		why = "the source node is " + src + " and the target is " + dst
	}
	return fmt.Sprintf("volume %q of app %q holds database files, which cannot be copied between CPU types: %s. Dump the database from the running app, restore it on the new node, or pick a node with the same CPU type", volume, svc.Name, why), nil
}

// appDataMethod copies an app's volumes unless they hold database files the target cannot read.
func (e *moveExecutor) appDataMethod(ctx context.Context, name, from, to string) (string, error) {
	svc, err := e.rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return "", err
	}
	moving, why, err := e.rt.withReleasedMounts(ctx, *svc)
	if err == nil && why == "" {
		why, err = e.rt.rawCopyRefusal(ctx, moving, "", from, to)
	}
	if err != nil {
		return "", err
	}
	if why != "" {
		return "", nodemove.Permanent(fmt.Errorf("%s", why))
	}
	return nodemove.MethodVolumeCopy, nil
}
