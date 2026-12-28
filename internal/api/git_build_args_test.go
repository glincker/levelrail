package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestBuildInputsReachTheBuildAndAreValidated(t *testing.T) {
	gs := store.GitSource{ServiceName: "web", BuildType: spec.BuildDockerfile, BuildArgs: map[string]string{"A": "b"}, BuildSecrets: []string{"NPM_TOKEN"}}
	b, err := gs.SpecBuild()
	if err != nil || b.Args["A"] != "b" || len(b.Secrets) != 1 {
		t.Fatalf("build = %+v err = %v", b, err)
	}
	if err := checkBuildInputs(gs, gitBuildInputsRequest{Args: map[string]string{"bad name": "x"}}); err == nil {
		t.Fatal("an invalid name was accepted")
	}
	gs.BuildType = spec.BuildRailpack
	if err := checkBuildInputs(gs, gitBuildInputsRequest{Args: map[string]string{"A": "b"}}); err == nil {
		t.Fatal("railpack ignores build arguments, so they must be refused")
	}
}
