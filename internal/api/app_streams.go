package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// AppStreamStore is the store surface the app stream handlers need.
type AppStreamStore interface {
	SaveAppStream(ctx context.Context, s store.AppStream) error
	ListAppStreamsForService(ctx context.Context, serviceName string) ([]store.AppStream, error)
	ListAllAppStreams(ctx context.Context) ([]store.AppStream, error)
	DeleteAppStream(ctx context.Context, id string) error
	GetAppStream(ctx context.Context, id string) (store.AppStream, error)
}

// appStreamResource is the wire shape for a stored app stream.
type appStreamResource struct {
	ID            string `json:"id"`
	App           string `json:"app"`
	ContainerPort int    `json:"container_port"`
	HostPort      int    `json:"host_port"`
	Protocol      string `json:"protocol"`
	CreatedAt     string `json:"created_at"`
}

func toAppStreamResource(s store.AppStream) appStreamResource {
	return appStreamResource{
		ID:            s.ID,
		App:           s.ServiceName,
		ContainerPort: s.ContainerPort,
		HostPort:      s.HostPort,
		Protocol:      s.Protocol,
		CreatedAt:     s.CreatedAt,
	}
}

// createAppStreamRequest is handleCreateAppStream's request body.
type createAppStreamRequest struct {
	ContainerPort int    `json:"container_port"`
	HostPort      int    `json:"host_port"`
	Protocol      string `json:"protocol,omitempty"`
}

func validateCreateAppStreamRequest(req createAppStreamRequest) (store.AppStream, error) {
	if req.ContainerPort < 1 || req.ContainerPort > 65535 {
		return store.AppStream{}, errors.New("container_port must be between 1 and 65535")
	}
	if req.HostPort < 1 || req.HostPort > 65535 {
		return store.AppStream{}, errors.New("host_port must be between 1 and 65535")
	}
	protocol := req.Protocol
	if protocol == "" {
		protocol = store.AppStreamProtocolTCP
	}
	if protocol != store.AppStreamProtocolTCP {
		return store.AppStream{}, fmt.Errorf("protocol must be %q, udp is not supported yet", store.AppStreamProtocolTCP)
	}
	return store.AppStream{ContainerPort: req.ContainerPort, HostPort: req.HostPort, Protocol: protocol}, nil
}

// handleListAppStreams handles GET /api/v1/apps/{name}/streams.
func (rt *Router) handleListAppStreams(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, err := rt.apps.GetDesiredService(r.Context(), name); err != nil {
		if errors.Is(err, store.ErrServiceNotFound) {
			writeError(w, http.StatusNotFound, "app not found")
			return
		}
		rt.internalError(w, "api: list app streams: get app failed", err, slog.String("name", name))
		return
	}

	streams, err := rt.appStreams.ListAppStreamsForService(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: list app streams failed", err, slog.String("name", name))
		return
	}
	out := make([]appStreamResource, 0, len(streams))
	for _, s := range streams {
		out = append(out, toAppStreamResource(s))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleCreateAppStream handles POST /api/v1/apps/{name}/streams.
// The port is only published by a recreate, so an app that must not restart refuses the write.
func (rt *Router) handleCreateAppStream(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, err := rt.apps.GetDesiredService(r.Context(), name); err != nil {
		if errors.Is(err, store.ErrServiceNotFound) {
			writeError(w, http.StatusNotFound, "app not found")
			return
		}
		rt.internalError(w, "api: create app stream: get app failed", err, slog.String("name", name))
		return
	}

	var req createAppStreamRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	stream, err := validateCreateAppStreamRequest(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	stream.ServiceName = name

	// Same reserved set as published ports (SSH from APP_FIREWALL_SSH_PORTS):
	// a stream listener on 80, 443 or a control port breaks every tenant's ingress.
	if label, ok := rt.reservedPublishedPorts(r.Context())[stream.HostPort]; ok {
		writeError(w, http.StatusConflict, fmt.Sprintf("host port %d is reserved by the control plane (%s)", stream.HostPort, label))
		return
	}

	svc, ok := rt.loadRestartable(w, r, name)
	if !ok || rt.refuseRestartNow(w, r, *svc) {
		return
	}

	id, err := randomAppStreamID()
	if err != nil {
		rt.internalError(w, "api: create app stream: generate id failed", err)
		return
	}
	stream.ID = id
	stream.CreatedAt = time.Now().UTC().Format(time.RFC3339)

	var held *exposureError
	switch err := rt.claimStreamPort(r.Context(), *svc, stream); {
	case errors.As(err, &held):
		rt.writeExposureError(w, r, held)
		return
	case err != nil:
		rt.internalError(w, "api: create app stream: save failed", err, slog.String("id", id))
		return
	}

	rt.recordAppEvent(r, store.AppEvent{
		AppName: name, Kind: store.AppEventConfigChange, Keys: []string{"streams"},
		Title:  "Config changed: streams",
		Detail: fmt.Sprintf("+ %d/%s -> container %d", stream.HostPort, stream.Protocol, stream.ContainerPort),
	})
	if !rt.applyStreamChange(w, r, *svc, "the stream was saved") {
		return
	}
	writeJSON(w, http.StatusCreated, toAppStreamResource(stream))
}

// claimStreamPort saves stream unless its host port is held, under the lock app and database ports are saved
// under. The lock ends here, so a restart never runs while holding it.
func (rt *Router) claimStreamPort(ctx context.Context, svc store.DesiredService, stream store.AppStream) error {
	rt.publishedPortsMu.Lock()
	defer rt.publishedPortsMu.Unlock()

	held := func(h portHolder) error {
		return &exposureError{status: http.StatusConflict, msg: portHeldMessage(h.Port, h.describeUnnamed()), holder: &h}
	}
	// Streams on any node, then everything else that holds a port on this one.
	existing, err := rt.appStreams.ListAllAppStreams(ctx)
	if err != nil {
		return fmt.Errorf("list streams: %w", err)
	}
	for _, e := range existing {
		if e.HostPort == stream.HostPort {
			return held(portHolder{Port: e.HostPort, Kind: holderKindStream, Holder: e.ServiceName})
		}
	}
	if rt.isLocalNode(svc.NodeID) {
		taken, err := rt.databaseHostHolders(ctx, "")
		if err != nil {
			return fmt.Errorf("check host ports: %w", err)
		}
		if h, ok := taken[stream.HostPort]; ok {
			return held(h)
		}
	}
	return rt.appStreams.SaveAppStream(ctx, stream)
}

// handleDeleteAppStream handles DELETE /api/v1/apps/{name}/streams/{id}, restarting the owning app like a create.
func (rt *Router) handleDeleteAppStream(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	id := r.PathValue("id")

	stream, err := rt.appStreams.GetAppStream(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrAppStreamNotFound) {
			writeError(w, http.StatusNotFound, "app stream not found")
			return
		}
		rt.internalError(w, "api: delete app stream: get failed", err, slog.String("id", id))
		return
	}
	if stream.ServiceName != name {
		writeError(w, http.StatusNotFound, "app stream not found")
		return
	}

	// A cluster or static app has no container here, but a stream it kept must stay deletable.
	_, onCluster := rt.appK8sTargetOf(r.Context(), name)
	var svc *store.DesiredService
	if onCluster || rt.isStaticSiteApp(r.Context(), name) {
		if rt.refuseIfProtected(w, r, name) {
			return
		}
	} else {
		var ok bool
		if svc, ok = rt.loadRestartable(w, r, name); !ok || rt.refuseRestartNow(w, r, *svc) {
			return
		}
	}

	if err := rt.appStreams.DeleteAppStream(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrAppStreamNotFound) {
			writeError(w, http.StatusNotFound, "app stream not found")
			return
		}
		rt.internalError(w, "api: delete app stream failed", err, slog.String("id", id))
		return
	}

	rt.recordAppEvent(r, store.AppEvent{
		AppName: name, Kind: store.AppEventConfigChange, Keys: []string{"streams"},
		Title:  "Config changed: streams",
		Detail: fmt.Sprintf("- %d/%s -> container %d", stream.HostPort, stream.Protocol, stream.ContainerPort),
	})
	if svc == nil {
		rt.nudgeReconciler()
	} else if !rt.applyStreamChange(w, r, *svc, "the stream was deleted") {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// applyStreamChange restarts a running app to apply a stored stream change. A stopped app stays stopped
// and only gets a new restart nonce, so its next start cannot reuse a container made before the change.
func (rt *Router) applyStreamChange(w http.ResponseWriter, r *http.Request, svc store.DesiredService, stored string) bool {
	if svc.Suspended {
		return rt.answerStoredRestart(w, svc.Name, stored, rt.restartRequested(r.Context(), svc.Name, true))
	}
	return rt.restartAfterWrite(w, r, svc.Name, stored)
}

// randomAppStreamID mirrors randomFirewallRuleID's exact shape.
func randomAppStreamID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate app stream id: %w", err)
	}
	return "stream_" + base64.RawURLEncoding.EncodeToString(buf), nil
}
