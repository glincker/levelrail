package application

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type oneSharedVar struct{}

func (oneSharedVar) ListProjectEnvVars(context.Context, string) (map[string]string, error) {
	return map[string]string{"SHARED": "project"}, nil
}

func (oneSharedVar) ListOrganizationEnvVarsForProject(context.Context, string) (map[string]string, error) {
	return map[string]string{"ORG_SHARED": "org"}, nil
}

func TestResolveEnvSkipsSharedEnvForMarkedService(t *testing.T) {
	c := &Controller{projectEnv: oneSharedVar{}, orgEnv: oneSharedVar{}}
	d := &store.DesiredService{ProjectID: "p", Labels: map[string]string{spec.NoSharedEnvLabel: "true"}}
	env, err := c.resolveEnv(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	if env["SHARED"] != "" || env["ORG_SHARED"] != "" {
		t.Fatalf("shared env reached a marked service: %v", env)
	}
}

type sharedDatabaseVars struct{}

func (sharedDatabaseVars) ListProjectEnvVars(context.Context, string) (map[string]string, error) {
	return map[string]string{"SHARED": "project", "DIRECT_URL": "postgres://prod"}, nil
}

func (sharedDatabaseVars) ListOrganizationEnvVarsForProject(context.Context, string) (map[string]string, error) {
	return map[string]string{"DATABASE_URL": "postgres://prod", "LEDGER": "mysql://prod"}, nil
}

func TestResolveEnvKeepsSharedDatabaseSettingsOutOfPreviews(t *testing.T) {
	c := &Controller{projectEnv: sharedDatabaseVars{}, orgEnv: sharedDatabaseVars{}}
	d := &store.DesiredService{ProjectID: "p", Env: map[string]string{"DIRECT_URL": "postgres://own"}, Labels: map[string]string{spec.NoSharedDatabaseEnvLabel: "true"}}
	env, err := c.resolveEnv(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	if len(env) != 2 || env["SHARED"] != "project" || env["DIRECT_URL"] != "postgres://own" {
		t.Fatalf("want the plain shared variable and the copy's own setting only, got %v", env)
	}
}
