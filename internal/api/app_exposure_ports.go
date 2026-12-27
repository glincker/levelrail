package api

import (
	"context"
	"fmt"
	"hash/fnv"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// envExposurePortRange overrides the host port range auto-picked for direct
// exposure ("lo-hi"). The default stays below Docker's ephemeral range so an
// auto-picked port never fights a Docker-assigned one.
const envExposurePortRange = "APP_EXPOSURE_PORT_RANGE"

const (
	defaultExposurePortLo = 20000
	defaultExposurePortHi = 29999
)

// Kinds of holder a host port can have, shown verbatim in refusal messages.
const (
	holderKindControl  = "control plane"
	holderKindApp      = "app"
	holderKindStream   = "stream"
	holderKindListener = "listener"
	holderKindDatabase = "database"
)

// hiddenPortHolder stands in for the name of a holder the caller cannot read.
const hiddenPortHolder = "not visible to you"

// portHolder says who owns a host port on this node.
type portHolder struct {
	Port   int    `json:"port"`
	Kind   string `json:"kind"`
	Holder string `json:"holder"`
	// published means the holder declares the port in published_ports, which has its own refusal code.
	published bool
}

func (h portHolder) describe() string {
	if h.Kind == holderKindListener {
		return "another process on this server (a stream or app deleted a moment ago may still be releasing it, retry in a few seconds)"
	}
	return h.Kind + " " + h.Holder
}

// describeUnnamed is describe without the name of an app or database.
func (h portHolder) describeUnnamed() string {
	switch h.Kind {
	case holderKindApp, holderKindStream, holderKindDatabase:
		return "another " + h.Kind
	}
	return h.describe()
}

func portHeldMessage(port int, by string) string {
	return fmt.Sprintf("host port %d is held by %s", port, by)
}

func (rt *Router) portConflict(port int, h portHolder) *exposureError {
	return &exposureError{status: http.StatusConflict, msg: portHeldMessage(port, h.describeUnnamed()), holder: &h}
}

// localDatabasePorts lists the public ports of this node's databases, running or not.
func (rt *Router) localDatabasePorts(ctx context.Context) ([]portHolder, error) {
	if rt.databases == nil {
		return nil, nil
	}
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, fmt.Errorf("list databases for port check: %w", err)
	}
	var out []portHolder
	for _, d := range dbs {
		if d.PubliclyAccessible && d.PublicPort != 0 && rt.isLocalNode(d.NodeID) {
			out = append(out, portHolder{Port: d.PublicPort, Kind: holderKindDatabase, Holder: d.Name})
		}
	}
	return out, nil
}

// portHolderVisible reports whether the caller may read what holds a port; an unresolved caller sees no names.
func (rt *Router) portHolderVisible(r *http.Request) func(portHolder) bool {
	canSeeApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		canSeeApp = func(string) bool { return false }
	}
	canSeeDatabase := rt.databaseCanSee(r)
	return func(h portHolder) bool {
		switch h.Kind {
		case holderKindApp, holderKindStream:
			return canSeeApp(h.Holder)
		case holderKindDatabase:
			return canSeeDatabase(h.Holder)
		}
		return true
	}
}

// writeExposureError answers with e, naming the holder of a taken port only when the caller can read it.
func (rt *Router) writeExposureError(w http.ResponseWriter, r *http.Request, e *exposureError) {
	msg, code := e.msg, errorCodeForStatus(e.status)
	if e.holder != nil && e.holder.published {
		code = codePublishedPortConflict
	}
	if e.holder != nil && rt.portHolderVisible(r)(*e.holder) {
		msg = portHeldMessage(e.holder.Port, e.holder.describe())
	}
	if e.holder != nil && rt.writePortSuggestion(w, r, e.status, code, msg, e.holder.Port) {
		return
	}
	writeCodedError(w, e.status, code, msg)
}

// exposurePortRange reads APP_EXPOSURE_PORT_RANGE, falling back to the
// default on a missing or malformed value.
func exposurePortRange(getenv func(string) string) (lo, hi int) {
	raw := strings.TrimSpace(getenv(envExposurePortRange))
	if raw == "" {
		return defaultExposurePortLo, defaultExposurePortHi
	}
	a, b, ok := strings.Cut(raw, "-")
	l, errL := strconv.Atoi(strings.TrimSpace(a))
	h, errH := strconv.Atoi(strings.TrimSpace(b))
	if !ok || errL != nil || errH != nil || l < 1024 || h > 65535 || l > h {
		return defaultExposurePortLo, defaultExposurePortHi
	}
	return l, h
}

func osGetenv(k string) string { return os.Getenv(k) }

func validateExposurePort(field string, p int) error {
	if p < 1 || p > 65535 {
		return fmt.Errorf("%s must be between 1 and 65535", field)
	}
	return nil
}

// pickHostPort returns the first free port in [lo, hi], scanning from a
// start derived from the app name so an app keeps a stable suggestion.
func pickHostPort(app string, lo, hi int, taken map[int]portHolder) (int, bool) {
	span := hi - lo + 1
	if span <= 0 {
		return 0, false
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(app))
	start := int(h.Sum32() % uint32(span)) //nolint:gosec // span is bounded by 65535
	for i := 0; i < span; i++ {
		p := lo + (start+i)%span
		if _, busy := taken[p]; !busy {
			return p, true
		}
	}
	return 0, false
}

// hostPortConflict refuses a pinned host port another app, the control plane
// or a local process already holds, naming the holder. existing is nil on
// create; an unchanged pin on update is never re-checked.
func (rt *Router) hostPortConflict(ctx context.Context, name, nodeID string, hostPort *int, existing *store.DesiredService) *exposureError {
	if hostPort == nil || nodeID != "" {
		return nil
	}
	if existing != nil && existing.HostPort != nil && *existing.HostPort == *hostPort {
		return nil
	}
	taken := rt.takenHostPorts(ctx, name)
	if existing != nil {
		for _, p := range rt.selfHostPorts(ctx, existing) {
			if h, ok := taken[p]; ok && h.Kind == holderKindListener {
				delete(taken, p)
			}
		}
	}
	if h, busy := taken[*hostPort]; busy {
		return rt.portConflict(*hostPort, h)
	}
	return nil
}
