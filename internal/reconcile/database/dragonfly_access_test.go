package database

import (
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

func TestDragonflyAccessEnvAndLabel(t *testing.T) {
	spec := docker.ContainerSpec{Labels: map[string]string{}, Env: map[string]string{"A": "b"}}
	dragonflyAccess("pw1")(&spec)
	if spec.Env["DFLY_requirepass"] != "pw1" || spec.Env["REDISCLI_AUTH"] != "pw1" || spec.Env["A"] != "b" {
		t.Fatalf("env = %v", spec.Env)
	}
	first := spec.Labels[redisAccessLabelKey]
	other := docker.ContainerSpec{Labels: map[string]string{}}
	dragonflyAccess("pw2")(&other)
	if first == "" || first == other.Labels[redisAccessLabelKey] {
		t.Fatalf("labels %q vs %q must differ per password", first, other.Labels[redisAccessLabelKey])
	}
	plain := docker.ContainerSpec{Labels: map[string]string{}}
	dragonflyAccess("")(&plain)
	if len(plain.Labels) != 0 || len(plain.Env) != 0 {
		t.Fatalf("passwordless spec changed: %+v", plain)
	}
}
