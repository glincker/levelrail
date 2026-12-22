package deploy

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestRebaseBuiltEnvPendingOnlyWhenImageStays(t *testing.T) {
	base := store.DesiredService{Image: "app:pending"}
	mine := store.DesiredService{Image: "app:v1", Env: map[string]string{"PORT": "80"}}
	if rebaseBuiltEnv(base, mine, base).EnvDirty {
		t.Error("first build: env reaches the new containers, want not pending")
	}
	live := store.DesiredService{Image: "app:v1", EnvDirty: true}
	if !rebaseBuiltEnv(base, mine, live).EnvDirty {
		t.Error("same image: nothing recreates the containers, want still pending")
	}
}
