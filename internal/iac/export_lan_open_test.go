package iac

import (
	"context"
	"encoding/json"
	"testing"
)

type lanOpenDoer struct{}

func (lanOpenDoer) Do(_ context.Context, _, _ string, _, out any) error {
	return json.Unmarshal([]byte(`{"active":true,"address":"192.168.1.20","restore":{"bind_address":"private"}}`), out)
}

func TestExportWithoutLANOpen(t *testing.T) {
	hp := 21000
	a := wireApp{Name: "web", BindAddress: "192.168.1.20", HostPort: &hp}
	e := &exporter{d: lanOpenDoer{}}
	if err := e.withoutLANOpen(context.Background(), &a); err != nil || a.HostPort != nil || a.BindAddress != "private" {
		t.Fatalf("temporary opening exported: %v %q %v", err, a.BindAddress, a.HostPort)
	}
}
