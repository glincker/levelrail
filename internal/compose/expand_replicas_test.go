package compose

import (
	"testing"

	"github.com/glincker/levelrail/internal/spec"
)

func TestExpandBuildService_Replicas(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		want    int
		wantErr bool
	}{
		{name: "unset stays zero"},
		{name: "scale", body: "    scale: 3\n", want: 3},
		{name: "deploy.replicas", body: "    deploy:\n      replicas: 2\n", want: 2},
		{name: "conflict", body: "    scale: 2\n    deploy:\n      replicas: 3\n", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeComposeFile(t, dir, "docker-compose.yml", "services:\n  m:\n    image: x:1\n"+tt.body)
			got, _, err := ExpandBuildService(spec.Service{Build: spec.Build{Type: spec.BuildCompose, Path: "docker-compose.yml"}}, dir)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && got["m"].Replicas != tt.want {
				t.Fatalf("replicas = %d, want %d", got["m"].Replicas, tt.want)
			}
		})
	}
}
