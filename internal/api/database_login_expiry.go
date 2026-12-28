package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/dbaccess"
	"github.com/glincker/levelrail/internal/store"
)

type loginExpiryStore interface {
	DueDatabaseLoginExpiries(ctx context.Context, now time.Time) ([]store.DatabaseAccessUser, error)
	MarkDatabaseLoginExpired(ctx context.Context, id string, now time.Time) error
}

// engineExpiresLogins lists engines with no expiry of their own, where the sweeper blocks the login.
func engineExpiresLogins(engine string) bool {
	// ref: 63be228a1699
	switch engine {
	case store.EngineRedis, store.EngineValkey, store.EngineMongoDB:
		return true
	}
	return false
}

// loginExpired reports whether a tracked login's time has passed.
func loginExpired(u *store.DatabaseAccessUser, now time.Time) bool {
	if u == nil || u.ExpiresAt == "" {
		return false
	}
	t, err := time.Parse(store.DatabaseAccessTimeLayout, u.ExpiresAt)
	return err == nil && !t.After(now)
}

// ExpireLogins blocks logins past their expiry on engines that cannot do it
// themselves. A failure leaves the row due, so the next sweep retries it.
func (rt *Router) ExpireLogins(ctx context.Context, now time.Time) {
	st, ok := rt.dbAccess.(loginExpiryStore)
	if !ok {
		return
	}
	due, err := st.DueDatabaseLoginExpiries(ctx, now)
	if err != nil {
		rt.logger.Warn("api: list expired database logins failed", slog.String("error", err.Error()))
		return
	}
	for _, u := range due {
		err := rt.expireLoginLocked(ctx, u)
		if err != nil {
			rt.logger.Warn("api: block expired database login failed, will retry",
				slog.String("database", u.Database), slog.String("role", u.Role), slog.String("error", err.Error()))
			continue
		}
		if err := st.MarkDatabaseLoginExpired(ctx, u.ID, now); err != nil {
			rt.logger.Warn("api: mark expired database login failed", slog.String("database", u.Database), slog.String("error", err.Error()))
		}
	}
}

// lockDatabaseLogins keeps "has it expired" and "switch it on" together, so an enable that
// started before the expiry cannot land after the sweeper blocked the login.
func lockDatabaseLogins(database string) func() { return lockAppName("logins/" + database) }

func (rt *Router) expireLoginLocked(ctx context.Context, u store.DatabaseAccessUser) error {
	defer lockDatabaseLogins(u.Database)()
	// One hung database must not hold back the logins after it.
	ctx, cancel := context.WithTimeout(ctx, defaultExecTimeout)
	defer cancel()
	return rt.expireLogin(ctx, u)
}

func (rt *Router) expireLogin(ctx context.Context, u store.DatabaseAccessUser) error {
	desired, err := rt.databases.GetDesiredDatabase(ctx, u.Database)
	if err != nil {
		return fmt.Errorf("load database %q: %w", u.Database, err)
	}
	if !engineExpiresLogins(desired.Engine) {
		return nil
	}
	if rt.execRuntime == nil {
		return fmt.Errorf("exec is not configured")
	}
	nodeRuntime, err := rt.execRuntime(desired.NodeID)
	if err != nil {
		return fmt.Errorf("resolve runtime for database %q: %w", u.Database, err)
	}
	inspectCtx, cancel := context.WithTimeout(ctx, dockerInspectTimeout)
	defer cancel()
	state, err := nodeRuntime.InspectByName(inspectCtx, databaseContainerName(u.Database))
	if err != nil {
		return fmt.Errorf("inspect database %q: %w", u.Database, err)
	}
	if state == nil || !state.Running {
		return fmt.Errorf("database %q is not running", u.Database)
	}
	users, ok := rt.databaseUserManager(desired, nodeRuntime, state.ID)
	if !ok {
		return fmt.Errorf("database %q: %w", u.Database, dbaccess.ErrUnsupported)
	}
	if err := users.SetLogin(ctx, u.Role, false); err != nil {
		return fmt.Errorf("disable login %q: %w", u.Role, err)
	}
	rt.recordLoginExpiryAudit(ctx, u)
	return nil
}

func (rt *Router) recordLoginExpiryAudit(ctx context.Context, u store.DatabaseAccessUser) {
	rt.RecordRevoked(ctx, dbaccess.TempCredential{ID: u.ID, Database: u.Database, Role: u.Role})
}

// refuseExpiredEnable stops a login the sweeper blocked from being switched back on.
func (rt *Router) refuseExpiredEnable(w http.ResponseWriter, r *http.Request, d *store.DesiredDatabase, role string) bool {
	if !engineExpiresLogins(d.Engine) {
		return false
	}
	recs, err := rt.dbAccess.ListDatabaseAccessUsers(r.Context(), d.Name, store.DatabaseAccessKindUser)
	if err != nil {
		rt.internalError(w, "api: enable database user: load records failed", err, slog.String("name", d.Name))
		return true
	}
	for i := range recs {
		if recs[i].Role == role && loginExpired(&recs[i], time.Now()) {
			writeError(w, http.StatusConflict, "this login has expired: delete it and create a new one")
			return true
		}
	}
	return false
}
