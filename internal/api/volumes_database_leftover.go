package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
)

const (
	databaseVolumePrefix = "db-"

	dbVolumeLive       = "its database still exists, delete the database with delete_data to remove its data"
	dbVolumeRestorable = "its database was deleted recently and can still be restored, try again when its undo window has ended"
	dbVolumeUnnamed    = "its name does not say which database it belongs to, not removed"
	dbVolumeUnproven   = "not proven to belong to this control plane, not removed"
)

func isDatabaseVolume(name string) bool { return strings.HasPrefix(name, databaseVolumePrefix) }

// dbVolumeCopy matches the copies kept before a move (-premove-) or an upgrade
// (-preupgrade-, -pre16-). Greedy, so a database name holding "-data-pre" still parses.
var dbVolumeCopy = lazyre.New(`^(.+)-data-pre[a-z0-9]*-.+$`)

// databaseOfVolume is the database a volume was made for, or "" when the name does not say.
func databaseOfVolume(name string) string {
	rest, ok := strings.CutPrefix(name, databaseVolumePrefix)
	if !ok {
		return ""
	}
	for _, s := range dbVolumeSuffixes {
		if db, ok := strings.CutSuffix(rest, s.suffix); ok {
			return db
		}
	}
	if db, ok := strings.CutSuffix(rest, "-pitr-staging"); ok {
		return db
	}
	if m := dbVolumeCopy.FindStringSubmatch(rest); m != nil {
		return m[1]
	}
	return ""
}

// authorizeDatabaseVolumes gates destroying leftover database data: root, plus no policy
// that denies changing database:<name>. It writes the refusal itself.
func (rt *Router) authorizeDatabaseVolumes(w http.ResponseWriter, r *http.Request, volumes []string) bool {
	var refs []resourceRef
	found := false
	for _, v := range volumes {
		if isDatabaseVolume(v) {
			found = true
			refs = append(refs, databaseRef(databaseOfVolume(v)))
		}
	}
	if !found {
		return true
	}
	if !rt.callerHasAbility(r, AbilityRoot) {
		writeError(w, http.StatusForbidden, "removing the data of a deleted database needs the root ability")
		return false
	}
	// A deny names one ability, and a policy written for the live database says write.
	denial := refDenial{status: http.StatusForbidden, msg: "a policy denies removing the data of this database"}
	for _, ability := range []string{AbilityWrite, AbilityWriteSensitive, AbilityRoot} {
		if !rt.authorizeRefs(w, r, ability, denial, refs...) {
			return false
		}
	}
	return true
}

// lockVolumeDatabases holds the names of the databases behind the volumes, so a
// create or restore cannot take one back between the check and the removal.
func lockVolumeDatabases(volumes []string) func() {
	var names []string
	for _, v := range volumes {
		if db := databaseOfVolume(v); db != "" {
			names = append(names, db)
		}
	}
	slices.Sort(names)
	var unlocks []func()
	for _, n := range slices.Compact(names) {
		unlocks = append(unlocks, lockAppName(n))
	}
	return func() {
		for _, u := range unlocks {
			u()
		}
	}
}

// databaseVolumeOwners is who may still need a db- volume. Only the two operator
// confirmed cleanup routes ask it; automatic paths keep the plain volumeLock.
type databaseVolumeOwners struct {
	live       map[string]bool
	restorable map[string]bool
	// appVolumes are db- volumes a restorable app mounts.
	appVolumes map[string]bool
}

// databaseVolumeOwners fails when any owner cannot be read, so nothing is removed on a guess.
func (rt *Router) databaseVolumeOwners(ctx context.Context) (databaseVolumeOwners, error) {
	o := databaseVolumeOwners{live: map[string]bool{}, restorable: map[string]bool{}, appVolumes: map[string]bool{}}
	st := rt.recentlyDeleted()
	if st == nil {
		return o, errors.New("recently deleted databases cannot be read")
	}
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return o, fmt.Errorf("list desired databases: %w", err)
	}
	for _, d := range dbs {
		o.live[d.Name] = true
	}
	// An expired entry still counts until the sweep drops it: a longer window would make it restorable again.
	deleted, err := st.ListRecentlyDeleted(ctx)
	if err != nil {
		return o, fmt.Errorf("list recently deleted: %w", err)
	}
	for _, e := range deleted {
		if e.Kind == store.RecentlyDeletedDatabase {
			o.restorable[e.Name] = true
			continue
		}
		var svc store.DesiredService
		if err := json.Unmarshal([]byte(e.Snapshot), &svc); err != nil {
			return o, fmt.Errorf("read deleted app %q: %w", e.Name, err)
		}
		for _, v := range svc.Volumes {
			o.appVolumes[v.Name] = true
		}
	}
	return o, nil
}

// held says why a db- volume is still needed, or "".
func (o databaseVolumeOwners) held(volume string) string {
	db := databaseOfVolume(volume)
	switch {
	case db == "":
		return dbVolumeUnnamed
	case o.live[db]:
		return dbVolumeLive
	case o.restorable[db], o.appVolumes[volume]:
		return dbVolumeRestorable
	}
	return ""
}

// refusal says why an unused db- volume must stay, or "" when it may be removed.
func (o databaseVolumeOwners) refusal(v docker.NamedVolume) string {
	if why := o.held(v.Name); why != "" {
		return why
	}
	if !v.InstanceOwned {
		return dbVolumeUnproven
	}
	return ""
}
