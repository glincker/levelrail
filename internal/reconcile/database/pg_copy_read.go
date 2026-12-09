package database

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/meshpath"
	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/store"
)

// CopyReaderStore is the slice of the store read routing needs.
type CopyReaderStore interface {
	ListDatabaseCopies(ctx context.Context, name string) ([]store.DatabaseCopy, error)
	ListNodeLabels(ctx context.Context) (map[string]map[string]string, error)
	GetDatabaseMeshPort(ctx context.Context, databaseName string) (int, error)
}

// CopyReader picks the read copy an app on a given node should use.
type CopyReader struct {
	Store         CopyReaderStore
	Endpoints     meshpath.EndpointResolver
	LocalNodeID   string
	MaxLagSeconds func(context.Context) int
	Secrets       CopySecrets
}

// ReadLogin returns the read only credentials while the database has a copy.
// It errors rather than let a caller fall back to the owner's login.
func (r CopyReader) ReadLogin(ctx context.Context, dbName string) (user, password string, ok bool, err error) {
	copies, err := r.Store.ListDatabaseCopies(ctx, dbName)
	if err != nil {
		return "", "", false, fmt.Errorf("read database copies: %w", err)
	}
	active := false
	for _, c := range copies {
		active = active || (c.Role == store.DatabaseCopyReplica &&
			c.State != store.DatabaseCopyRemoving && c.State != store.DatabaseCopyRemovingForced)
	}
	if !active {
		return "", "", false, nil
	}
	notReady := errors.New("the read only login of this database's copies is not ready yet")
	if r.Secrets == nil {
		return "", "", false, notReady
	}
	exists, err := r.Secrets.Exists(ctx, dbName, CopyReadSecretKey)
	if err != nil {
		return "", "", false, fmt.Errorf("check the read password: %w", err)
	}
	if !exists {
		return "", "", false, notReady
	}
	password, err = r.Secrets.Resolve(ctx, dbName, CopyReadSecretKey)
	if err != nil {
		return "", "", false, fmt.Errorf("resolve the read password: %w", err)
	}
	return CopyReadUser, password, true, nil
}

// ReadEndpoint returns the mesh address of a healthy copy in the zone of
// appNodeID, or ok=false when the app should read from the primary.
func (r CopyReader) ReadEndpoint(ctx context.Context, appNodeID, dbName string) (string, int, bool, error) {
	// ref: ca1d68669b5d
	copies, err := r.Store.ListDatabaseCopies(ctx, dbName)
	if err != nil || len(copies) == 0 {
		return "", 0, false, err
	}
	if appNodeID == "" {
		appNodeID = r.LocalNodeID
	}
	labels, err := r.Store.ListNodeLabels(ctx)
	if err != nil {
		return "", 0, false, fmt.Errorf("read node zones: %w", err)
	}
	zone := placement.ZoneOf(labels[appNodeID])
	if zone == "" || r.Endpoints == nil {
		return "", 0, false, nil
	}
	maxLag := int64(r.MaxLagSeconds(ctx))
	for _, c := range copies {
		if c.Role != store.DatabaseCopyReplica || c.Zone != zone || c.State != store.DatabaseCopyStreaming ||
			c.LagSeconds == nil || *c.LagSeconds > maxLag {
			continue
		}
		// The app's own node has to be on the mesh to dial the copy.
		for _, node := range []string{appNodeID, c.NodeID} {
			path, err := r.Endpoints.Endpoint(ctx, node)
			if err != nil {
				return "", 0, false, err
			}
			if !path.Usable || meshpath.ValidateBindIP(path.Address) != nil {
				return "", 0, false, nil
			}
			if node != c.NodeID {
				continue
			}
			port, err := r.Store.GetDatabaseMeshPort(ctx, dbName)
			if err != nil || port == 0 {
				return "", 0, false, err
			}
			return path.Address, port, true, nil
		}
	}
	return "", 0, false, nil
}
