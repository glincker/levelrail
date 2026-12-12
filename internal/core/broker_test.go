package core

import (
	"errors"
	"testing"
)

func TestDecideBrokerRoute(t *testing.T) {
	cases := []struct {
		name string
		r    BrokerRoute
		ok   bool
	}{
		{"public https", BrokerRoute{Upstream: "https://api.example.com/v1", Header: "Authorization"}, true},
		{"http", BrokerRoute{Upstream: "http://api.example.com", Header: "Authorization"}, false},
		{"userinfo", BrokerRoute{Upstream: "https://u:p@api.example.com", Header: "Authorization"}, false}, //nolint:gosec // refusal fixture
		{"loopback ip", BrokerRoute{Upstream: "https://127.0.0.1", Header: "Authorization"}, false},
		{"private ip", BrokerRoute{Upstream: "https://10.0.0.5", Header: "Authorization"}, false},
		{"localhost", BrokerRoute{Upstream: "https://localhost", Header: "Authorization"}, false},
		{"internal name", BrokerRoute{Upstream: "https://db.internal", Header: "Authorization"}, false},
		{"dotless", BrokerRoute{Upstream: "https://intranet", Header: "Authorization"}, false},
		{"host header", BrokerRoute{Upstream: "https://api.example.com", Header: "Host"}, false},
		{"empty header", BrokerRoute{Upstream: "https://api.example.com", Header: ""}, false},
		{"header with space", BrokerRoute{Upstream: "https://api.example.com", Header: "X Key"}, false},
		{"header with colon", BrokerRoute{Upstream: "https://api.example.com", Header: "X-Key:"}, false},
		{"header with newline", BrokerRoute{Upstream: "https://api.example.com", Header: "X-Key\nEvil"}, false},
		{"query", BrokerRoute{Upstream: "https://api.example.com?a=1", Header: "Authorization"}, false},
	}
	for _, c := range cases {
		host, err := DecideBrokerRoute(c.r)
		if c.ok && (err != nil || host != "api.example.com") {
			t.Errorf("%s: host %q err %v", c.name, host, err)
		}
		if !c.ok && !errors.Is(err, ErrBrokerRefused) {
			t.Errorf("%s: err = %v, want refusal", c.name, err)
		}
	}
}
