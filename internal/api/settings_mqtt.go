package api

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/mqttpub"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/ups"
)

const (
	mqttSecretsService = "_cp/mqtt" //nolint:gosec // a namespace, not a credential
	mqttPasswordKey    = "password"
	// mqttExpiryIntervals is how many missed publishes mark a sensor unavailable.
	mqttExpiryIntervals = 3
)

// mqttState is the outcome of the last publish of this process.
var mqttState struct {
	sync.Mutex
	at    time.Time
	err   string
	count int
}

type mqttStatusResource struct {
	Enabled     bool              `json:"enabled"`
	Broker      string            `json:"broker,omitempty"`
	HasPassword bool              `json:"has_password"`
	PublishedAt *time.Time        `json:"published_at,omitempty"`
	Entities    int               `json:"entities"`
	Error       string            `json:"error,omitempty"`
	Topics      []mqttpub.Message `json:"states"`
}

func (rt *Router) registerMQTTRoutes(mux *http.ServeMux) {
	// ref: efb5fdd26047
	// Reports the publisher and previews the state topics it would send.
	mux.HandleFunc("GET /api/v1/mqtt", rt.requireAbility(AbilityRoot, rt.handleGetMQTT))
	// Stores the broker password encrypted; it is never returned.
	mux.HandleFunc("PUT /api/v1/mqtt/password", rt.requireAbility(AbilityRoot, rt.handleSetMQTTPassword))
	// Publishes once now.
	mux.HandleFunc("POST /api/v1/mqtt/publish", rt.requireAbility(AbilityRoot, rt.handlePublishMQTT))
}

// MQTTNeeded reports whether publishing is switched on and has a broker.
func (rt *Router) MQTTNeeded(ctx context.Context) bool {
	s := rt.runtimeSettings
	return s != nil && s.Bool(ctx, runtimesettings.KeyMQTTEnabled) && s.String(ctx, runtimesettings.KeyMQTTHost) != ""
}

// RunMQTT publishes state on the configured interval until ctx ends.
func (rt *Router) RunMQTT(ctx context.Context) {
	for {
		if rt.MQTTNeeded(ctx) {
			if err := rt.publishMQTT(ctx); err != nil {
				rt.logger.Warn("api: mqtt publish failed", slog.String("error", err.Error()))
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(max(rt.runtimeSettings.Duration(ctx, runtimesettings.KeyMQTTInterval), time.Second)):
		}
	}
}

func (rt *Router) mqttConfig(ctx context.Context) (mqttpub.Config, error) {
	s := rt.runtimeSettings
	cfg := mqttpub.Config{
		Addr:     net.JoinHostPort(s.String(ctx, runtimesettings.KeyMQTTHost), strconv.Itoa(s.Int(ctx, runtimesettings.KeyMQTTPort))),
		TLS:      s.Bool(ctx, runtimesettings.KeyMQTTTLS),
		Username: s.String(ctx, runtimesettings.KeyMQTTUsername),
		ClientID: rt.brand.BinaryName + "-state",
		Timeout:  s.Duration(ctx, runtimesettings.KeyMQTTTimeout),
	}
	if rt.secrets == nil {
		return cfg, nil
	}
	ok, err := rt.secrets.Exists(ctx, mqttSecretsService, mqttPasswordKey)
	if err != nil || !ok {
		return cfg, err
	}
	cfg.Password, err = rt.secrets.Resolve(ctx, mqttSecretsService, mqttPasswordKey)
	return cfg, err
}

func (rt *Router) publishMQTT(ctx context.Context) error {
	entities, err := rt.mqttEntities(ctx)
	if err == nil {
		var cfg mqttpub.Config
		if cfg, err = rt.mqttConfig(ctx); err == nil {
			s := rt.runtimeSettings
			err = mqttpub.Publish(ctx, cfg, mqttpub.Messages(mqttpub.Options{
				Discovery:   s.String(ctx, runtimesettings.KeyMQTTDiscoveryPrefix),
				Prefix:      s.String(ctx, runtimesettings.KeyMQTTTopicPrefix),
				Device:      rt.brand.BinaryName,
				ExpireAfter: mqttExpiryIntervals * s.Duration(ctx, runtimesettings.KeyMQTTInterval),
			}, entities))
		}
	}
	mqttState.Lock()
	defer mqttState.Unlock()
	mqttState.err = ""
	if err != nil {
		mqttState.err = err.Error()
		return err
	}
	mqttState.at, mqttState.count = time.Now().UTC(), len(entities)
	return nil
}

// mqttEntities reads stored state only; names and states are published, never config or secrets.
func (rt *Router) mqttEntities(ctx context.Context) ([]mqttpub.Entity, error) {
	var out []mqttpub.Entity
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	for _, n := range nodes {
		state := "OFF"
		if n.Status == store.NodeStatusOnline {
			state = "ON"
		}
		out = append(out, mqttpub.Entity{Kind: mqttpub.KindServer, ID: n.ID, Name: "Server " + n.Name, State: state, Binary: true, Class: "connectivity"})
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, err
	}
	controllers := make([]string, 0, len(svcs))
	for _, s := range svcs {
		controllers = append(controllers, applicationControllerName(s.Name))
	}
	conds, err := rt.deploys.GetConditionsForControllers(ctx, controllers)
	if err != nil {
		return nil, err
	}
	for _, s := range svcs {
		state := summarizeAppConditions(conds[applicationControllerName(s.Name)]).Label
		if s.Suspended {
			state = "Stopped"
		}
		out = append(out, mqttpub.Entity{Kind: mqttpub.KindApp, ID: s.Name, Name: "App " + s.Name, State: state})
	}
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(dbs))
	for i, db := range dbs {
		names[i] = db.Name
	}
	latest, err := rt.recentBackupsByDatabase(ctx, names, 1)
	if err != nil {
		return nil, err
	}
	for _, db := range dbs {
		history := latest[db.Name]
		state := "none"
		if len(history) > 0 {
			state = history[0].Status
		}
		out = append(out, mqttpub.Entity{Kind: mqttpub.KindBackup, ID: db.Name, Name: "Backup " + db.Name, State: state})
	}
	return append(out, rt.mqttUPSEntities()...), nil
}

func (rt *Router) mqttUPSEntities() []mqttpub.Entity {
	if rt.ups == nil {
		return nil
	}
	st := rt.ups.Status()
	if st.Phase == ups.PhaseDisabled || st.Reading == nil {
		return nil
	}
	battery := "OFF"
	if st.Reading.OnBattery {
		battery = "ON"
	}
	out := []mqttpub.Entity{{Kind: mqttpub.KindUPS, ID: "on_battery", Name: "UPS on battery", State: battery, Binary: true}}
	if c := st.Reading.ChargePercent; c != nil {
		out = append(out, mqttpub.Entity{Kind: mqttpub.KindUPS, ID: "charge", Name: "UPS charge", State: strconv.Itoa(*c), Class: "battery", Unit: "%"})
	}
	return out
}

func (rt *Router) mqttStatus(ctx context.Context) (mqttStatusResource, error) {
	res := mqttStatusResource{Topics: []mqttpub.Message{}}
	if rt.runtimeSettings == nil {
		return res, errors.New("runtime settings are not available")
	}
	res.Enabled = rt.runtimeSettings.Bool(ctx, runtimesettings.KeyMQTTEnabled)
	if host := rt.runtimeSettings.String(ctx, runtimesettings.KeyMQTTHost); host != "" {
		res.Broker = net.JoinHostPort(host, strconv.Itoa(rt.runtimeSettings.Int(ctx, runtimesettings.KeyMQTTPort)))
	}
	if rt.secrets != nil {
		ok, err := rt.secrets.Exists(ctx, mqttSecretsService, mqttPasswordKey)
		if err != nil {
			return res, err
		}
		res.HasPassword = ok
	}
	entities, err := rt.mqttEntities(ctx)
	if err != nil {
		return res, err
	}
	prefix := rt.runtimeSettings.String(ctx, runtimesettings.KeyMQTTTopicPrefix)
	for _, e := range entities {
		res.Topics = append(res.Topics, mqttpub.Message{Topic: prefix + "/" + e.Kind + "/" + mqttpub.Slug(e.ID) + "/state", Payload: e.State})
	}
	mqttState.Lock()
	defer mqttState.Unlock()
	res.Error, res.Entities = mqttState.err, mqttState.count
	if !mqttState.at.IsZero() {
		at := mqttState.at
		res.PublishedAt = &at
	}
	return res, nil
}

func (rt *Router) handleGetMQTT(w http.ResponseWriter, r *http.Request) {
	res, err := rt.mqttStatus(r.Context())
	if err != nil {
		rt.internalError(w, "api: get mqtt failed", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) handleSetMQTTPassword(w http.ResponseWriter, r *http.Request) {
	if rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if !decodeReq(w, r, &req) {
		return
	}
	if err := rt.secrets.SetValueGuarded(r.Context(), mqttSecretsService, mqttPasswordKey, req.Password, false); err != nil {
		rt.internalError(w, "api: set mqtt password failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (rt *Router) handlePublishMQTT(w http.ResponseWriter, r *http.Request) {
	if !rt.MQTTNeeded(r.Context()) {
		writeError(w, http.StatusConflict, "turn mqtt.enabled on and set mqtt.host first")
		return
	}
	if err := rt.publishMQTT(r.Context()); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	rt.handleGetMQTT(w, r)
}
