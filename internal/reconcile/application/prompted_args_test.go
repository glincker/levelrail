package application

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestFillPromptedArgs_ValueOnlyInContainerArgv(t *testing.T) {
	key := compose.PromptedArgSecretKey("WEB_COMMAND_SECRET_1")
	c := New("app-web", &fakeStore{}, newFakeRuntime(0), WithSecretResolver(newFakeSecretResolver(map[string]string{"app-web/" + key: "hunter2"})))
	cmd := []string{"serve", "--token", "${SERVICE_SECRET_WEB_COMMAND_SECRET_1}"}
	spec := docker.ContainerSpec{Command: cmd}
	if err := c.fillPromptedArgs(context.Background(), &spec); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(spec.Command, []string{"serve", "--token", "hunter2"}) {
		t.Fatalf("argv = %v", spec.Command)
	}
	if cmd[2] != "${SERVICE_SECRET_WEB_COMMAND_SECRET_1}" {
		t.Fatal("desired command was mutated")
	}

	missing := New("app-web", &fakeStore{}, newFakeRuntime(0), WithSecretResolver(newFakeSecretResolver(nil)))
	if err := missing.fillPromptedArgs(context.Background(), &docker.ContainerSpec{Command: cmd}); err == nil {
		t.Fatal("a missing sealed value must fail the create")
	}
}

func TestCreateAndStart_MissingPromptedValueFailsConfigStep(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:1", Command: []string{"serve", "${SERVICE_SECRET_WEB_COMMAND_SECRET_1}"}}
	c := New("web", &fakeStore{svc: desired}, rt, WithSecretResolver(newFakeSecretResolver(nil)))
	err := c.createAndStart(context.Background(), "web-1", desired, nil)
	if err == nil || !strings.Contains(err.Error(), "install prompt") {
		t.Fatalf("err = %v, want a hint to fill the install prompt", err)
	}
}
