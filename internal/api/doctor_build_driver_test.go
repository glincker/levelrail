package api

import (
	"context"
	"errors"
	"testing"
)

func TestDoctorBuildDriverDefaultIsOK(t *testing.T) {
	got := (&Router{}).doctorCheckBuildDriver(context.Background())
	if got.Status != doctorStatusOK || got.Code != "build_driver" {
		t.Fatalf("default check: %+v", got)
	}
}

func TestDoctorBuildDriverBuildah(t *testing.T) {
	old := buildahProbe
	t.Cleanup(func() { buildahProbe = old })
	buildahProbe = func(context.Context, string) (string, error) { return "", errors.New("not found") }
	if got := doctorBuildDriverFor(context.Background(), BuildDriverBuildah); got.Status != doctorStatusWarn {
		t.Fatalf("missing binary must warn: %+v", got)
	}
	buildahProbe = func(context.Context, string) (string, error) { return "buildah version 1.37.0", nil }
	if got := doctorBuildDriverFor(context.Background(), BuildDriverBuildah); got.Status != doctorStatusOK {
		t.Fatalf("usable binary must be ok: %+v", got)
	}
}

func TestDoctorBuildDriverKo(t *testing.T) {
	old := koProbe
	t.Cleanup(func() { koProbe = old })
	koProbe = func(context.Context, string) (string, error) { return "", errors.New("not found") }
	if got := doctorBuildDriverFor(context.Background(), BuildDriverKo); got.Status != doctorStatusWarn {
		t.Fatalf("missing binary must warn: %+v", got)
	}
	koProbe = func(context.Context, string) (string, error) { return "0.17.1", nil }
	if got := doctorBuildDriverFor(context.Background(), BuildDriverKo); got.Status != doctorStatusOK {
		t.Fatalf("usable binary must be ok: %+v", got)
	}
}
