package build

import (
	"context"
	"errors"
	"testing"
)

type platformDriver struct {
	Driver
	have []string
}

func (platformDriver) Describe() DriverInfo { return DriverInfo{Name: DriverBuildKit} }
func (d platformDriver) BuildPlatforms(context.Context) ([]string, error) {
	return d.have, nil
}

func TestTargetPlatform(t *testing.T) {
	native, other := ContainerPlatform(HostPlatform()), "linux/s390x"
	r := &Router{local: platformDriver{have: []string{native}}, query: func(context.Context, string) Query {
		return Query{TargetArch: other}
	}}
	want, err := r.wantPlatform(context.Background(), "web")
	if err != nil || want != other {
		t.Fatalf("want = %q, %v", want, err)
	}
	if _, err := r.localPlatform(context.Background(), want); !errors.Is(err, ErrPlatformUnbuildable) {
		t.Fatalf("no emulation: err = %v", err)
	}
	r.local = platformDriver{have: []string{native, other}}
	if got, err := r.localPlatform(context.Background(), want); err != nil || got != other {
		t.Fatalf("with emulation = %q, %v", got, err)
	}
	if got, err := r.localPlatform(context.Background(), native); err != nil || got != "" {
		t.Fatalf("native = %q, %v", got, err)
	}
	if _, err := r.wantPlatform(WithPlatform(context.Background(), native), "web"); !errors.Is(err, ErrPlatformMismatch) {
		t.Fatalf("pinned mismatch: err = %v", err)
	}
}

func TestChooseBuildNodeFirstStrategyKeepsToTargetArch(t *testing.T) {
	nodes := []NodeInfo{
		{ID: "a", Arch: "linux/amd64", AcceptsBuildWorkloads: true, Online: true},
		{ID: "b", Arch: "linux/arm64", AcceptsBuildWorkloads: true, Online: true},
	}
	if d := ChooseBuildNode(nodes, Query{TargetArch: "linux/arm64"}, Policy{}); d.Node != "b" {
		t.Fatalf("node = %q (%s)", d.Node, d.Reason)
	}
}
