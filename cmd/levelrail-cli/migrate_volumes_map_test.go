package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
)

func TestDokployMountsAreImportedOrReported(t *testing.T) {
	app := dokployApplication{Name: "shop", SourceType: "github", BuildType: "dockerfile", Mounts: []dokployAppMount{
		{Type: "volume", VolumeName: "Shop_Data", MountPath: "/data"},
		{Type: "bind", HostPath: "/srv/up", MountPath: "/uploads"},
		{Type: "nfs", MountPath: "/remote"},
	}}
	got := mapDokployApplication(app, nil, false)
	want := []mappedVolume{{Name: "shop-data", Path: "/data"}}
	if !reflect.DeepEqual(got.Service.Volumes, want) {
		t.Fatalf("Volumes = %+v, want %+v", got.Service.Volumes, want)
	}
	report := ""
	for _, iss := range got.Issues {
		if iss.Field == "volumes" {
			report += iss.Detail + "\n"
		}
	}
	for _, s := range []string{"/srv/up", "/remote", "created empty"} {
		if !strings.Contains(report, s) {
			t.Errorf("volume report misses %q: %s", s, report)
		}
	}
	data, err := buildAppYAML(got)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := spec.Parse(data)
	if err != nil || len(doc.Services["shop"].Volumes) != 1 {
		t.Fatalf("app.yaml volumes: %v\n%s", err, data)
	}
	if body := migrationAppBody(&got); len(body.Volumes) != 1 || body.Volumes[0].ContainerPath != "/data" {
		t.Fatalf("create body volumes = %+v", body.Volumes)
	}
}

func TestCoolifyRunOptionsNodePinAndTags(t *testing.T) {
	app, _ := fakeBuildApp()
	app.BuildPack, app.PortsExposes = "railpack", "3000"
	app.DockerRunOptions = "--ulimit nofile=1024:2048 --dns=1.1.1.1 --shm-size 128mb --cap-add SYS_ADMIN -e TOKEN=fake-option-value --privileged"
	got := mapCoolifyApplication(app, []coolifyEnvVar{{Key: "NODE_VERSION", RealValue: "20"}}, false)

	rt := got.Service.Runtime
	if rt == nil || rt.Ulimits["nofile"] != (spec.Ulimit{Soft: 1024, Hard: 2048}) || len(rt.DNS) != 1 || rt.ShmSize != "128m" || len(rt.CapAdd) != 0 {
		t.Fatalf("runtime = %+v", rt)
	}
	if got.Service.EnvLiteral[railpackNodeKey] != "20" {
		t.Fatalf("node pin = %v", got.Service.EnvLiteral)
	}
	if !reflect.DeepEqual(got.Tags, []string{"blue", "web"}) {
		t.Fatalf("tags = %v", got.Tags)
	}
	report := ""
	for _, iss := range got.Issues {
		report += iss.Detail + "\n"
	}
	if !strings.Contains(report, "--privileged") || !strings.Contains(report, "SYS_ADMIN") || strings.Contains(report, "fake-option-value") {
		t.Fatalf("report = %s", report)
	}
	if _, err := buildAppYAML(got); err != nil {
		t.Fatal(err)
	}
}
