package ingress

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

type keyGateFake struct {
	ServiceStore
	rows []store.DomainKeyGate
	err  error
}

func (f keyGateFake) ListDomainKeyGates(context.Context) ([]store.DomainKeyGate, error) {
	return f.rows, f.err
}

func keyedController(f keyGateFake, secret string) *Controller {
	return &Controller{store: f, logger: slog.New(slog.NewTextHandler(io.Discard, nil)), dashboardDial: "127.0.0.1:1", gateSecret: secret}
}

func TestAppKeyGatesGuardEveryRouteOfAHost(t *testing.T) {
	rows := []store.DomainKeyGate{{Domain: "a.test", Enabled: true, HeaderName: "X-API-Key"}, {Domain: "off.test"}}
	gates, err := keyedController(keyGateFake{rows: rows}, "s").appKeyGates(context.Background())
	if err != nil || len(gates) != 1 || gates["a.test"] == nil {
		t.Fatalf("gates = %v, %v", gates, err)
	}
	// Two routes for one host, as a path forwarder beside the app route would be.
	routes := attachAppKeys([]ingress.ProxyRoute{{Hosts: []string{"a.test", "off.test"}}, {Hosts: []string{"a.test"}}}, gates)
	wake := attachWakeAppKeys([]ingress.WakeRoute{{Hosts: []string{"a.test"}}}, gates)
	keyed := 0
	for _, r := range routes {
		if r.Hosts[0] == "a.test" && r.AppKey == nil {
			t.Fatalf("unguarded route %+v", r)
		}
		if r.AppKey != nil {
			keyed++
		}
	}
	if keyed != 2 || len(routes) != 3 || len(wake) != 1 || wake[0].AppKey == nil {
		t.Fatalf("routes = %+v wake = %+v", routes, wake)
	}
	if static := dropKeyedStatic([]ingress.StaticRoute{{Hosts: []string{"a.test"}}}, gates); len(static) != 0 {
		t.Fatalf("static route serves a keyed host: %+v", static)
	}
}

func TestAppKeyGatesFailClosed(t *testing.T) {
	rows := []store.DomainKeyGate{{Domain: "a.test", Enabled: true, HeaderName: "X-API-Key"}}
	gates, err := keyedController(keyGateFake{rows: rows}, "").appKeyGates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := attachAppKeys([]ingress.ProxyRoute{{Hosts: []string{"a.test"}}}, gates); len(got) != 0 {
		t.Fatalf("host routed without a check: %+v", got)
	}
	if _, err := keyedController(keyGateFake{err: errors.New("down")}, "s").appKeyGates(context.Background()); err == nil {
		t.Fatal("store error was swallowed")
	}
}
