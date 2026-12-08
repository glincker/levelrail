package api

import (
	"context"
	"encoding/base64"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/spec"
)

type fakeTunnelLogRuntime struct {
	docker.Runtime
	labels map[string]string
	logs   string
}

func (f fakeTunnelLogRuntime) InspectByName(context.Context, string) (*docker.ContainerState, error) {
	return &docker.ContainerState{Labels: f.labels}, nil
}

func (f fakeTunnelLogRuntime) TailLogs(context.Context, string, int) (string, error) {
	return f.logs, nil
}

func TestHandleCloudflareTunnelLogs(t *testing.T) {
	// Built at run time so it does not read as a real credential.
	token := base64.StdEncoding.EncodeToString([]byte(`{"a":"account","t":"tunnel","s":"x"}`))
	owned := map[string]string{spec.ReservedLabelPrefix + "role": "cloudflare-tunnel"}
	tests := []struct {
		name      string
		query     string
		labels    map[string]string
		wantCode  int
		wantLogs  bool
		wantEmpty bool
	}{
		{name: "redacts the token", labels: owned, wantCode: http.StatusOK, wantLogs: true},
		{name: "ignores a foreign container", labels: nil, wantCode: http.StatusOK, wantEmpty: true},
		{name: "rejects bad lines", query: "?lines=-1", labels: owned, wantCode: http.StatusBadRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt := &Router{
				logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
				brand:  &brand.Brand{ShortName: "acme"},
				execRuntime: func(string) (docker.Runtime, error) {
					return fakeTunnelLogRuntime{labels: tc.labels, logs: "INF token " + token + "\nERR TUNNEL_TOKEN=abc123\n"}, nil
				},
			}
			rec := httptest.NewRecorder()
			rt.handleCloudflareTunnelLogs(rec, httptest.NewRequest(http.MethodGet, "/api/v1/settings/cloudflare-tunnel/logs"+tc.query, nil))
			body := rec.Body.String()
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, body %s", rec.Code, body)
			}
			if strings.Contains(body, token) || strings.Contains(body, "abc123") {
				t.Fatalf("token leaked: %s", body)
			}
			if tc.wantLogs && !strings.Contains(body, "[redacted]") {
				t.Errorf("body = %s, want redacted logs", body)
			}
			if tc.wantEmpty && !strings.Contains(body, `"available":false`) {
				t.Errorf("body = %s, want unavailable", body)
			}
		})
	}
}
