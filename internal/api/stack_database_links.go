package api

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// What a stack copy or move does with one database link.
const (
	stackLinkRelink   = "relink"
	stackLinkSkip     = "skip"
	stackLinkKeep     = "keep"
	stackLinkOverMesh = "reachable_over_mesh"
	stackLinkMoveDB   = "move_database"
)

type stackDatabaseLink struct {
	Service  string `json:"service"`
	EnvVar   string `json:"env_var"`
	Database string `json:"database_name"`
	Action   string `json:"action"`
}

// memberDatabaseRefs is every env var a member resolves from a database.
func memberDatabaseRefs(m store.DesiredService) map[string]store.DatabaseEnvRef {
	// ref: 6179b87a8cf8
	refs := maps.Clone(m.DatabaseEnv)
	if refs == nil {
		refs = map[string]store.DatabaseEnvRef{}
	}
	if a := m.DatabaseAttachment; a != nil {
		refs[a.EnvVar] = store.DatabaseEnvRef{Database: a.DatabaseName, Field: a.Field}
	}
	return refs
}

func stackDatabaseLinks(appID string, members []store.DesiredService, action func(store.DatabaseEnvRef) string) []stackDatabaseLink {
	var out []stackDatabaseLink
	for _, m := range members {
		refs := memberDatabaseRefs(m)
		for _, envVar := range slices.Sorted(maps.Keys(refs)) {
			out = append(out, stackDatabaseLink{
				Service: strings.TrimPrefix(m.Name, appID+"-"), EnvVar: envVar,
				Database: refs[envVar].Database, Action: action(refs[envVar]),
			})
		}
	}
	return out
}

// A link with its own login is not shared with a copy: that would hand over the same role.
func cloneLinkAction(ref store.DatabaseEnvRef) string {
	if ref.Login != "" {
		return stackLinkSkip
	}
	return stackLinkRelink
}

// moveLinkAction says whether a moved service still reaches the database.
func (rt *Router) moveLinkAction(ctx context.Context, toNode string) func(store.DatabaseEnvRef) string {
	return func(ref store.DatabaseEnvRef) string {
		d, external, err := rt.lookupAppDatabase(ctx, ref.Database)
		switch {
		case errors.Is(err, store.ErrDatabaseNotFound):
			return stackLinkSkip
		case err != nil:
			return stackLinkMoveDB
		case external || rt.moveExec().sameNode(d.NodeID, toNode):
			return stackLinkKeep
		case rt.meshDatabaseZone != "":
			return stackLinkOverMesh
		}
		return stackLinkMoveDB
	}
}

// authorizeStackRelink needs what connecting a copy of one app needs: the
// source's values and write on each database.
func (rt *Router) authorizeStackRelink(w http.ResponseWriter, r *http.Request, members []store.DesiredService) bool {
	var apps []resourceRef
	var names []string
	for _, m := range members {
		apps = append(apps, appRef(m.Name))
		for _, ref := range memberDatabaseRefs(m) {
			if !slices.Contains(names, ref.Database) {
				names = append(names, ref.Database)
			}
		}
	}
	if len(names) == 0 {
		return true
	}
	if !rt.authorizeRefs(w, r, AbilityReadSensitive, notFoundAs(http.StatusForbidden, "connecting databases requires read:sensitive on the source stack"), apps...) {
		return false
	}
	denied, err := rt.firstDeniedRef(r, AbilityWrite, databaseRefs(names))
	if err != nil {
		rt.internalError(w, "api: compose clone: database authz failed", err)
		return false
	}
	if denied != nil {
		writeError(w, http.StatusForbidden, "connecting the copy needs write access to each database")
		return false
	}
	return true
}

// relinkCloneDatabases connects the copy of m to the same databases, not a copy of them.
func (rt *Router) relinkCloneDatabases(ctx context.Context, m store.DesiredService, name string) error {
	for envVar, ref := range m.DatabaseEnv {
		if cloneLinkAction(ref) != stackLinkRelink {
			continue
		}
		if err := rt.apps.SetServiceDatabaseEnvVar(ctx, name, envVar, &ref); err != nil {
			return fmt.Errorf("connect %s to %s: %w", envVar, ref.Database, err)
		}
	}
	if a := m.DatabaseAttachment; a != nil {
		att := *a
		if err := rt.apps.UpdateServiceDatabaseAttachment(ctx, name, &att); err != nil {
			return fmt.Errorf("attach database %s: %w", att.DatabaseName, err)
		}
	}
	return nil
}
