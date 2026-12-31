package application

import (
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestApplySecretFiles(t *testing.T) {
	env := map[string]string{"TOKEN": "v", "OTHER": "o"}
	spec := docker.ContainerSpec{Env: env}
	c := &Controller{}
	if err := c.applySecretFiles(&store.DesiredService{SecretFileEnv: []string{"TOKEN"}}, &spec); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if _, ok := spec.Env["TOKEN"]; ok {
		t.Errorf("value still in env")
	}
	if spec.Env["TOKEN_FILE"] != "/run/secrets/TOKEN" || len(spec.SecretFiles) != 1 {
		t.Errorf("env = %v, files = %d", spec.Env, len(spec.SecretFiles))
	}
	if env["TOKEN"] != "v" {
		t.Errorf("caller's env was changed")
	}

	remote := docker.ContainerSpec{Env: env}
	err := c.applySecretFiles(&store.DesiredService{SecretFileEnv: []string{"TOKEN"}, NodeID: "other"}, &remote)
	if !errors.Is(err, errSecretFilesRemote) {
		t.Errorf("remote node: error = %v", err)
	}
}
