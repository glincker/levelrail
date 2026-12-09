package appwizard

import "testing"

func TestChooseStart(t *testing.T) {
	pkg := `{"scripts":{"start":"node server.js"}}`
	if got := chooseStart(Build{Type: buildRailpack}, pkg); got.Value != "npm start" {
		t.Fatalf("railpack with start script: %+v", got)
	}
	if got := chooseStart(Build{Type: buildDockerfile}, pkg); got.Value != "" {
		t.Fatalf("dockerfile build must not suggest: %+v", got)
	}
	if got := chooseStart(Build{Type: buildRailpack}, `{"scripts":{"build":"x"}}`); got.Value != "" {
		t.Fatalf("no start script: %+v", got)
	}
	if got := chooseStart(Build{Type: buildRailpack}, `not json`); got.Value != "" {
		t.Fatalf("bad json: %+v", got)
	}
}
