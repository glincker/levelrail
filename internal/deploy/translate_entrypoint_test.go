package deploy

import (
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
)

func TestToDesiredService_Entrypoint(t *testing.T) {
	got, err := toDesiredService("web", "img:sha", spec.Service{Port: 3000, Entrypoint: []string{"/app/start.sh"}})
	if err != nil {
		t.Fatalf("toDesiredService() error = %v", err)
	}
	if !slices.Equal(got.Entrypoint, []string{"/app/start.sh"}) {
		t.Fatalf("entrypoint = %v", got.Entrypoint)
	}
}

func TestApplySpecTarget_FileWinsOverSavedSetting(t *testing.T) {
	req := Request{Target: "saved", Service: spec.Service{Build: spec.Build{Target: "runtime"}}}
	req.applySpecTarget()
	if req.Target != "runtime" {
		t.Fatalf("target = %q, want the file's", req.Target)
	}
	req = Request{Target: "saved"}
	req.applySpecTarget()
	if req.Target != "saved" {
		t.Fatalf("target = %q, want the saved one", req.Target)
	}
}
