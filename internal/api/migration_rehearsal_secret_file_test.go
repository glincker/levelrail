package api

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/scheduledtask"
	"github.com/glincker/levelrail/internal/store"
)

// fileSpecs delivers the given variables as files, the way the application controller does.
type fileSpecs struct{ keys []string }

func (f fileSpecs) BuildJobSpec(ctx context.Context, svc *store.DesiredService, rt docker.Runtime, name string, command []string, res *docker.Resources) (application.JobSpec, error) {
	built, err := linkSpecs{}.BuildJobSpec(ctx, svc, rt, name, command, res)
	for _, k := range f.keys {
		v := built.Spec.Env[k]
		delete(built.Spec.Env, k)
		built.Spec.Env[k+"_FILE"] = docker.SecretFilePath(k)
		built.Spec.SecretFiles = append(built.Spec.SecretFiles, docker.SecretFile{Name: k, Value: []byte(v)})
	}
	return built, err
}

func (fileSpecs) JobSecretValues(context.Context, *store.DesiredService, docker.Runtime) ([]string, error) {
	return nil, nil
}

func TestMigrationRehearsalChecksAndMasksSecretFiles(t *testing.T) {
	for _, tc := range []struct {
		name, key, body, refusal string
		env                      map[string]string
		files                    int
	}{
		{name: "copy address is masked", key: "DATABASE_URL", body: `{}`, files: 1},
		{name: "live address is refused", key: "REPORT", body: `{}`, env: map[string]string{"REPORT": "tcp(db-main:5432)"}, refusal: "REPORT"},
		{name: "skipped file is not delivered", key: "REPORT", body: `{"skip_env":["REPORT"]}`, env: map[string]string{"REPORT": "tcp(db-main:5432)"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, _, fake, cookie := newRehearsalRouter(t, tc.env)
			rt.scheduledTaskRunner = &scheduledtask.Runner{NamePrefix: "lr", Specs: fileSpecs{keys: []string{tc.key}}}
			got := runRehearsal(t, rt, cookie, tc.body)
			if tc.refusal != "" {
				if got.Status != store.MigrationRehearsalError || !strings.Contains(got.Reason, tc.refusal) || len(fake.specs) != 0 {
					t.Fatalf("result = %+v, containers = %d", got, len(fake.specs))
				}
				return
			}
			if got.Status != store.MigrationRehearsalPassed || strings.Contains(got.Output, "copypassword1") {
				t.Fatalf("result = %+v", got)
			}
			for _, s := range fake.specs {
				if len(s.SecretFiles) != tc.files {
					t.Errorf("secret files = %d, want %d", len(s.SecretFiles), tc.files)
				}
				if _, ok := s.Env["REPORT_FILE"]; ok {
					t.Error("the path of a skipped file reached the container")
				}
			}
		})
	}
}

func TestMigrationRehearsalBootMountsNoSecretFiles(t *testing.T) {
	t.Setenv(envRehearsalHealthSeconds, "1")
	rt, _, fake, _, cookie := newBootRouter(t)
	// The builder adds the file whatever the app says, so the spec itself must be cleared.
	rt.scheduledTaskRunner = &scheduledtask.Runner{NamePrefix: "lr", Specs: fileSpecs{keys: []string{"API_TOKEN"}}}
	runRehearsal(t, rt, cookie, bootBody)
	if len(fake.specs) == 0 {
		t.Fatal("no container was created")
	}
	for name, s := range fake.specs {
		if len(s.SecretFiles) != 0 {
			t.Errorf("container %s got %d secret files", name, len(s.SecretFiles))
		}
	}
}
