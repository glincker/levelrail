package api

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestRebuildKeepsStoredAppFields(t *testing.T) {
	hostPort := 8090
	stored := store.DesiredService{
		Name: "ntfy", Image: "binwiederhier/ntfy:v2", Port: 80, HostPort: &hostPort, Strategy: "recreate", Replicas: 1,
		Entrypoint: []string{"sh", "-c", "ntfy serve"}, Command: []string{"serve"}, User: "1000", WorkingDir: "/data",
		PullPolicy: store.PullPolicyAlways, GrantedCaps: []string{"NET_BIND_SERVICE"},
		DependsOn: []string{"db"}, DependsOnHealthy: []string{"db"},
		Volumes:    []store.ServiceVolume{{Name: "app-ntfy-cache", ContainerPath: "/var/cache"}},
		BindMounts: []store.ServiceBindMount{{HostPath: "/srv/ntfy", ContainerPath: "/etc/ntfy"}},
		Hooks:      &store.ServiceHooks{PostDeploy: "true"},
	}
	for _, tc := range []struct {
		name, image string
		keeps       bool
		preview     bool
	}{
		{name: "same image", image: "binwiederhier/ntfy:v2", keeps: true},
		{name: "newer tag", image: "binwiederhier/ntfy:v3", keeps: true},
		{name: "other image", image: "nginx:1"},
		{name: "preview", image: "binwiederhier/ntfy:v2", keeps: true, preview: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			db, err := store.Open(ctx, filepath.Join(t.TempDir(), "db.sqlite"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			if err := db.SaveDesiredService(ctx, stored); err != nil {
				t.Fatal(err)
			}
			existing, err := db.GetDesiredService(ctx, "ntfy")
			if err != nil {
				t.Fatal(err)
			}
			req := manualBuildRequest("ntfy", *existing, triggerBuildRequest{Build: triggerBuildBuildInput{Image: tc.image}}, spec.BuildImage)
			if tc.preview {
				req.ServiceName, req.Preview, req.Service.Domains = "ntfy-pr-1", true, nil
			}
			if _, err := deploy.New(nil, db).Deploy(ctx, req, nil); err != nil {
				t.Fatal(err)
			}
			got, err := db.GetDesiredService(ctx, req.ServiceName)
			if err != nil {
				t.Fatal(err)
			}
			want := *existing
			if !tc.keeps {
				want.Entrypoint, want.Command, want.User, want.WorkingDir = got.Entrypoint, got.Command, got.User, got.WorkingDir
				if len(got.Entrypoint)+len(got.Command)+len(got.GrantedCaps) != 0 {
					t.Errorf("other image inherited entrypoint %v command %v caps %v", got.Entrypoint, got.Command, got.GrantedCaps)
				}
			}
			if tc.preview {
				if len(got.Volumes)+len(got.BindMounts) != 0 || got.HostPort != nil || !reflect.DeepEqual(got.Entrypoint, want.Entrypoint) {
					t.Errorf("preview = entrypoint %v volumes %v binds %v port %v", got.Entrypoint, got.Volumes, got.BindMounts, got.HostPort)
				}
				return
			}
			for _, f := range []string{"Entrypoint", "Command", "User", "WorkingDir", "HostPort", "Strategy", "PullPolicy", "DependsOn", "DependsOnHealthy", "Volumes", "BindMounts", "Hooks"} {
				g, w := reflect.ValueOf(*got).FieldByName(f).Interface(), reflect.ValueOf(want).FieldByName(f).Interface()
				if !reflect.DeepEqual(g, w) {
					t.Errorf("%s = %v, want %v", f, g, w)
				}
			}
			if tc.name == "same image" && !reflect.DeepEqual(got.GrantedCaps, stored.GrantedCaps) {
				t.Errorf("GrantedCaps = %v", got.GrantedCaps)
			}
		})
	}
}
