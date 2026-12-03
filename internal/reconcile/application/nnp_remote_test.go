package application

import (
	"testing"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestRefuseRemoteNoNewPrivilegesOff(t *testing.T) {
	f, tr := false, true
	c := &Controller{}
	remote := func(v *bool) *store.DesiredService {
		return &store.DesiredService{NodeID: "node-b", Runtime: &spec.RuntimeOptions{NoNewPrivileges: v}}
	}
	if err := c.refuseRemoteNoNewPrivilegesOff(remote(&f)); err == nil {
		t.Fatal("false on a remote node must be refused")
	}
	if err := c.refuseRemoteNoNewPrivilegesOff(remote(&tr)); err != nil {
		t.Fatalf("true must pass: %v", err)
	}
	if err := c.refuseRemoteNoNewPrivilegesOff(remote(nil)); err != nil {
		t.Fatalf("unset must pass: %v", err)
	}
}
