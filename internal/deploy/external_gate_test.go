package deploy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCallGate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get(GateSignatureHeader) != SignGate("s", r.Header.Get(GateTimestampHeader), body) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/no" {
			_, _ = w.Write([]byte(`{"pass":false,"reason":"error budget spent"}`))
		}
	}))
	defer srv.Close()
	call := func(path, onTimeout string) GateResult {
		return CallGate(context.Background(), srv.Client(), srv.URL+path, "s", time.Second, onTimeout, GatePayload{App: "web"})
	}
	if got := call("/yes", GatePolicyFail); !got.Allowed || got.Status != GatePassed {
		t.Errorf("yes = %+v", got)
	}
	if got := call("/no", GatePolicyPass); got.Allowed || got.Reason != "error budget spent" {
		t.Errorf("no = %+v", got)
	}
	srv.Close()
	if got := call("/yes", GatePolicyFail); got.Allowed || got.Status != GateTimeout {
		t.Errorf("down, fail closed = %+v", got)
	}
	if got := call("/yes", GatePolicyPass); !got.Allowed {
		t.Errorf("down, pass policy = %+v", got)
	}
}
