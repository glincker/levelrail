package api

import (
	"errors"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strconv"

	"github.com/glincker/levelrail/internal/dbadvisor"
	"github.com/glincker/levelrail/internal/dbparams"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

const (
	connectionBudgetMaxReplicas = 10000
	// postgresReservedConnections is the server default of superuser_reserved_connections.
	postgresReservedConnections = 3
)

type connectionBudgetResponse struct {
	App             string                       `json:"app"`
	CurrentReplicas int                          `json:"current_replicas"`
	Replicas        int                          `json:"replicas"`
	Databases       []dbadvisor.ConnectionBudget `json:"databases"`
}

// handleGetAppConnectionBudget does the sum of replicas times pool size of every app linked to this
// app's databases, for ?replicas=N or the current count. It returns totals only, no other app's name.
func (rt *Router) handleGetAppConnectionBudget(w http.ResponseWriter, r *http.Request) {
	// ref: 68aa6305de89
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: connection budget: load app failed", err, slog.String("name", name))
		return
	}
	out := connectionBudgetResponse{App: name, CurrentReplicas: max(svc.Replicas, 1), Databases: []dbadvisor.ConnectionBudget{}}
	out.Replicas = out.CurrentReplicas
	if raw := r.URL.Query().Get("replicas"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > connectionBudgetMaxReplicas {
			writeError(w, http.StatusBadRequest, "replicas must be a whole number from 1")
			return
		}
		out.Replicas = n
	}
	names := budgetDatabaseNames(svc)
	if len(names) == 0 || rt.databases == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	services, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: connection budget: list apps failed", err, slog.String("name", name))
		return
	}
	for _, dbName := range names {
		d, err := rt.databases.GetDesiredDatabase(r.Context(), dbName)
		if errors.Is(err, store.ErrDatabaseNotFound) {
			continue
		}
		if err != nil {
			rt.internalError(w, "api: connection budget: load database failed", err, slog.String("name", dbName))
			return
		}
		budget, ok := databaseConnectionLimit(d)
		if !ok {
			continue
		}
		var others []dbadvisor.BudgetApp
		for i := range services {
			o := &services[i]
			if o.Name == name || !linksDatabase(o, dbName) {
				continue
			}
			replicas := max(o.Replicas, 1)
			if o.Suspended {
				replicas = 0
			}
			others = append(others, dbadvisor.BudgetApp{Replicas: replicas, PoolSize: dbadvisor.PoolSizeFromEnv(o.Env)})
		}
		// Only plain env is read: a pool size kept as a secret stays unknown.
		out.Databases = append(out.Databases, budget.Fill(dbadvisor.BudgetApp{Replicas: out.Replicas, PoolSize: dbadvisor.PoolSizeFromEnv(svc.Env)}, others))
	}
	writeJSON(w, http.StatusOK, out)
}

func budgetDatabaseNames(svc *store.DesiredService) []string {
	var names []string
	for _, ref := range svc.DatabaseEnv {
		names = append(names, ref.Database)
	}
	if svc.DatabaseAttachment != nil {
		names = append(names, svc.DatabaseAttachment.DatabaseName)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// databaseConnectionLimit is what apps connect to and how much it accepts, false for engines
// without a connection limit setting.
func databaseConnectionLimit(d *store.DesiredDatabase) (dbadvisor.ConnectionBudget, bool) {
	b := dbadvisor.ConnectionBudget{Database: d.Name, Engine: d.Engine, Via: "direct"}
	specs := dbparams.Specs(d.Engine)
	i := slices.IndexFunc(specs, func(s dbparams.Spec) bool { return s.Name == "max_connections" })
	if i < 0 {
		return b, false
	}
	if database.PoolerActive(d) {
		b.Via, b.LimitSource, b.Limit = "pooler", "pooler", d.PoolerMaxClientConn
		if b.Limit <= 0 {
			// Unset leaves the pooler image's own default, which is not known here.
			b.Limit, _ = strconv.Atoi(os.Getenv(database.EnvPoolerMaxClientConn))
		}
		return b, true
	}
	b.LimitSource, b.Limit = "default", 0
	if n, err := strconv.Atoi(d.EngineParams.Map()["max_connections"]); err == nil && n > 0 {
		b.LimitSource, b.Limit = "configured", n
	} else {
		b.Limit, _ = strconv.Atoi(specs[i].Default)
	}
	if d.Engine == store.EnginePostgres {
		b.Reserved = postgresReservedConnections
	}
	return b, true
}
