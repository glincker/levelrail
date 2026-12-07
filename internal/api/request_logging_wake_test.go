package api

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
)

func TestHeldWakeRedirectIsNotAnError(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(5 * time.Millisecond)
		w.Header().Set(ingress.WakeHeldHeader, "1")
		w.WriteHeader(http.StatusTemporaryRedirect)
	})
	th := requestLogThresholds{slow: time.Millisecond, critical: 2 * time.Millisecond}
	requestLoggingMiddleware(logger, th)(inner).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, ingress.WakePath, nil))
	if out := buf.String(); !strings.Contains(out, "level=DEBUG") || strings.Contains(out, "level=ERROR") {
		t.Fatalf("held wake logged as: %s", out)
	}
}
