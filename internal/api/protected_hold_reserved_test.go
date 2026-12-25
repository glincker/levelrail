package api

import (
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/secrets"
)

// A legacy app or stack named like a control plane namespace must not seal or open held values under it.
func TestHeldValuesRefuseReservedNames(t *testing.T) {
	rt := &Router{}
	const name = "vault"
	if _, err := rt.sealHeldVariables(name, map[string]string{"A": "b"}); !errors.Is(err, secrets.ErrReservedNamespace) {
		t.Errorf("sealHeldVariables: err = %v, want reserved", err)
	}
	if _, err := rt.openHeldBuildArgs(name, deploy.HeldRequest{BuildSealed: []byte("x")}); !errors.Is(err, secrets.ErrReservedNamespace) {
		t.Errorf("openHeldBuildArgs: err = %v, want reserved", err)
	}
}
