package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
)

// portTakenResponse is a port refusal that also offers a free port to use instead.
type portTakenResponse struct {
	apiError
	SuggestedPort int `json:"suggested_port"`
}

// writePortSuggestion answers the refusal of port want together with a free one. It writes nothing and
// returns false when there is none, so the caller answers as usual.
func (rt *Router) writePortSuggestion(w http.ResponseWriter, r *http.Request, status int, code, msg string, want int) bool {
	// ref: 516c57a1f198
	port, err := rt.suggestHostPort(r.Context(), want)
	if err != nil {
		rt.logger.Warn("api: suggest host port failed", slog.Int("port", want), slog.String("error", err.Error()))
	}
	if port == 0 {
		return false
	}
	writeJSON(w, status, portTakenResponse{
		apiError:      apiError{Error: msg, Code: code, RequestID: w.Header().Get(requestIDHeader)},
		SuggestedPort: port,
	})
	return true
}

// suggestHostPort returns the first port from want up that nothing holds or reserves, 0 when there is none.
// It skips both protocols, so the answer is usable for tcp and udp alike.
func (rt *Router) suggestHostPort(ctx context.Context, want int) (int, error) {
	if want < 1 || want > 65535 {
		return 0, nil
	}
	holders, err := rt.databaseHostHolders(ctx, "")
	if err != nil {
		return 0, err
	}
	busy := map[int]bool{}
	for p := range holders {
		busy[p] = true
	}
	for p := range rt.reservedPublishedPorts(ctx) {
		busy[p] = true
	}
	for _, s := range hostBoundUDP() {
		busy[s.Port] = true
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return 0, fmt.Errorf("list apps: %w", err)
	}
	for _, s := range svcs {
		if !rt.isLocalNode(s.NodeID) {
			continue
		}
		for _, p := range s.PublishedPorts {
			busy[p.HostPort] = true
		}
	}
	if rt.appStreams != nil {
		streams, err := rt.appStreams.ListAllAppStreams(ctx)
		if err != nil {
			return 0, fmt.Errorf("list streams: %w", err)
		}
		for _, st := range streams {
			busy[st.HostPort] = true
		}
	}
	if rt.databases != nil {
		dbs, err := rt.databases.ListDesiredDatabases(ctx)
		if err != nil {
			return 0, fmt.Errorf("list databases: %w", err)
		}
		for _, d := range dbs {
			busy[d.PublicPort] = true
		}
	}
	return nextFreePort(want, busy), nil
}

func nextFreePort(want int, busy map[int]bool) int {
	for p := want; p <= 65535; p++ {
		if !busy[p] {
			return p
		}
	}
	return 0
}
