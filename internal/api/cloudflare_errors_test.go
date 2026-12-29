package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
)

func TestCloudflareRejectedInputIsNotAGatewayError(t *testing.T) {
	rt := &Router{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for status, want := range map[int]int{http.StatusBadRequest: http.StatusBadRequest, http.StatusUnprocessableEntity: http.StatusBadRequest, http.StatusInternalServerError: http.StatusBadGateway} {
		err := &cloudflarehub.APIError{Status: status, Message: "no"}
		console, tunnel := httptest.NewRecorder(), httptest.NewRecorder()
		rt.cloudflareConsoleError(console, "x", err)
		rt.cloudflareTunnelError(tunnel, "x", err)
		if console.Code != want || tunnel.Code != want {
			t.Errorf("upstream %d: console %d tunnel %d, want %d", status, console.Code, tunnel.Code, want)
		}
	}
}

func TestOverviewSectionPastDeadlineIsATimeout(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(context.Background())
	run := startOverviewSection(r, time.Millisecond, 30, func(rq *http.Request, _ *overviewData, degraded *bool) {
		<-rq.Context().Done()
		*degraded = true
	})()
	if !run.timedOut {
		t.Fatalf("a source cut off at the deadline must report a timeout: %+v", run)
	}
}

func TestProtectAppOriginIsTheHTTPSIngress(t *testing.T) {
	rt, _ := newTestRouter(t)
	app := rt.protectApplier(context.Background(), cloudflarehub.NewConsole("t"), cloudflarehub.ProtectTargetApp)
	tls := app.OriginTLS(context.Background(), "a.example.com")
	if !strings.HasPrefix(app.Origin, "https://") || tls.ServerName != "a.example.com" || tls.HostHeader != "a.example.com" || !tls.NoTLSVerify {
		t.Fatalf("origin %q tls %+v", app.Origin, tls)
	}
	if d := rt.protectApplier(context.Background(), cloudflarehub.NewConsole("t"), cloudflarehub.ProtectTargetDashboard); d.OriginTLS != nil || !strings.HasPrefix(d.Origin, "http://") {
		t.Fatalf("the dashboard stays plain HTTP: %q", d.Origin)
	}
}
