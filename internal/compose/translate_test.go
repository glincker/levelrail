package compose

import (
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestToDesiredServices(t *testing.T) {
	f, err := Parse([]byte(`
services:
  web:
    image: nginx:1.27
    ports: ["8080:80"]
    environment:
      NODE_ENV: production
    volumes:
      - web-data:/usr/share/nginx/html
  redis:
    image: redis:7
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	got, _, err := ToDesiredServices("myapp", f)
	if err != nil {
		t.Fatalf("ToDesiredServices() error = %v", err)
	}

	sort.Slice(got, func(i, j int) bool { return got[i].Name < got[j].Name })
	if len(got) != 2 {
		t.Fatalf("got %d services, want 2", len(got))
	}

	redis := got[0]
	if redis.Name != "myapp-redis" || redis.AppID != "myapp" || redis.Image != "redis:7" {
		t.Errorf("redis = %+v, want Name=myapp-redis AppID=myapp Image=redis:7", redis)
	}
	if redis.Port != 0 {
		t.Errorf("redis.Port = %d, want 0 (no ports: declared)", redis.Port)
	}

	web := got[1]
	if web.Name != "myapp-web" || web.AppID != "myapp" || web.Image != "nginx:1.27" {
		t.Errorf("web = %+v, want Name=myapp-web AppID=myapp Image=nginx:1.27", web)
	}
	if web.Port != 80 {
		t.Errorf("web.Port = %d, want 80 (the container port, not the host port)", web.Port)
	}
	if web.Env["NODE_ENV"] != "production" {
		t.Errorf("web.Env[NODE_ENV] = %q, want production", web.Env["NODE_ENV"])
	}
	wantVolumes := []store.ServiceVolume{{Name: "app-myapp-web-web-data", ContainerPath: "/usr/share/nginx/html"}}
	if !reflect.DeepEqual(web.Volumes, wantVolumes) {
		t.Errorf("web.Volumes = %+v, want %+v", web.Volumes, wantVolumes)
	}
}

func TestToDesiredServices_StrategyPropagatesAndValidates(t *testing.T) {
	f, err := Parse([]byte(`
services:
  gw:
    image: gw:1
    x-levelrail-strategy: recreate
    x-levelrail-strategy-reason: locks its volume
  db:
    image: db:1
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	got, _, err := ToDesiredServices("app", f)
	if err != nil {
		t.Fatalf("ToDesiredServices() error = %v", err)
	}
	byName := map[string]string{}
	for _, s := range got {
		byName[s.Name] = s.Strategy
	}
	if byName["app-gw"] != "recreate" || byName["app-db"] != "" {
		t.Errorf("strategies = %v, want recreate on gw only", byName)
	}
	if f.Services["gw"].StrategyReason != "locks its volume" {
		t.Errorf("reason = %q", f.Services["gw"].StrategyReason)
	}

	bad, err := Parse([]byte("services:\n  gw:\n    image: gw:1\n    x-levelrail-strategy: yolo\n"))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if _, _, err := ToDesiredServices("app", bad); err == nil {
		t.Error("an unknown strategy was accepted")
	}
}

func TestToDesiredServices_CommandPropagates(t *testing.T) {
	f, err := Parse([]byte(`
services:
  minio:
    image: minio/minio:latest
    command: ["server", "/data", "--console-address", ":9001"]
  redis:
    image: redis:7
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	got, _, err := ToDesiredServices("myapp", f)
	if err != nil {
		t.Fatalf("ToDesiredServices() error = %v", err)
	}
	sort.Slice(got, func(i, j int) bool { return got[i].Name < got[j].Name })

	minio := got[0]
	wantCommand := []string{"server", "/data", "--console-address", ":9001"}
	if !reflect.DeepEqual(minio.Command, wantCommand) {
		t.Errorf("minio.Command = %v, want %v", minio.Command, wantCommand)
	}

	redis := got[1]
	if redis.Command != nil {
		t.Errorf("redis.Command = %v, want nil (no command: declared)", redis.Command)
	}
}

func TestToDesiredServices_EntrypointPropagates(t *testing.T) {
	f, err := Parse([]byte(`
services:
  postgres:
    image: postgres:16
    entrypoint: ["docker-entrypoint.sh", "-c", "config_file=/etc/postgresql.conf"]
  redis:
    image: redis:7
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	got, _, err := ToDesiredServices("myapp", f)
	if err != nil {
		t.Fatalf("ToDesiredServices() error = %v", err)
	}
	sort.Slice(got, func(i, j int) bool { return got[i].Name < got[j].Name })

	postgres := got[0]
	wantEntrypoint := []string{"docker-entrypoint.sh", "-c", "config_file=/etc/postgresql.conf"}
	if !reflect.DeepEqual(postgres.Entrypoint, wantEntrypoint) {
		t.Errorf("postgres.Entrypoint = %v, want %v", postgres.Entrypoint, wantEntrypoint)
	}

	redis := got[1]
	if redis.Entrypoint != nil {
		t.Errorf("redis.Entrypoint = %v, want nil (no entrypoint: declared)", redis.Entrypoint)
	}
}

func TestToDesiredServices_BindMountsPropagate(t *testing.T) {
	f, err := Parse([]byte(`
services:
  web:
    image: nginx:1.27
    volumes:
      - web-data:/usr/share/nginx/html
      - /srv/myapp/uploads:/uploads
      - /srv/myapp/config:/config:ro
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	got, _, err := ToDesiredServices("myapp", f)
	if err != nil {
		t.Fatalf("ToDesiredServices() error = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d services, want 1", len(got))
	}
	web := got[0]

	wantVolumes := []store.ServiceVolume{{Name: "app-myapp-web-web-data", ContainerPath: "/usr/share/nginx/html"}}
	if !reflect.DeepEqual(web.Volumes, wantVolumes) {
		t.Errorf("web.Volumes = %+v, want %+v: a bind mount must never land in the named-volume list", web.Volumes, wantVolumes)
	}

	wantBindMounts := []store.ServiceBindMount{
		{HostPath: "/srv/myapp/uploads", ContainerPath: "/uploads"},
		{HostPath: "/srv/myapp/config", ContainerPath: "/config", ReadOnly: true},
	}
	if !reflect.DeepEqual(web.BindMounts, wantBindMounts) {
		t.Errorf("web.BindMounts = %+v, want %+v", web.BindMounts, wantBindMounts)
	}
}

func TestToDesiredServices_DomainsPropagate(t *testing.T) {
	f, err := Parse([]byte(`
x-levelrail-domains:
  web: app.example.com
services:
  web:
    image: nginx:1.27
  worker:
    image: worker:latest
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	got, _, err := ToDesiredServices("myapp", f)
	if err != nil {
		t.Fatalf("ToDesiredServices() error = %v", err)
	}
	sort.Slice(got, func(i, j int) bool { return got[i].Name < got[j].Name })

	if !reflect.DeepEqual(got[0].Domains, []string{"app.example.com"}) {
		t.Errorf("web.Domains = %+v, want [app.example.com]", got[0].Domains)
	}
	if len(got[1].Domains) != 0 {
		t.Errorf("worker.Domains = %+v, want none", got[1].Domains)
	}
}

func TestToDesiredServices_TranslatableHealthcheck_PopulatesReadiness(t *testing.T) {
	f, err := Parse([]byte(`
services:
  web:
    image: nginx:1.27
    healthcheck:
      test: ["CMD-SHELL", "curl -f http://localhost:80/health || exit 1"]
      interval: 15s
      timeout: 3s
      retries: 2
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	got, warnings, err := ToDesiredServices("myapp", f)
	if err != nil {
		t.Fatalf("ToDesiredServices() error = %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none", warnings)
	}
	if len(got) != 1 {
		t.Fatalf("got %d services, want 1", len(got))
	}
	health := got[0].Health
	if health == nil || health.Readiness == nil {
		t.Fatal("Health.Readiness = nil, want a populated readiness probe")
	}
	noFollow := false
	want := store.ServiceProbe{Path: "/health", FollowRedirects: &noFollow, ExpectedStatus: "200-399", Interval: 15 * time.Second, Timeout: 3 * time.Second, Failures: 2}
	if !reflect.DeepEqual(*health.Readiness, want) {
		t.Errorf("Health.Readiness = %+v, want %+v", *health.Readiness, want)
	}
}

func TestToDesiredServices_NonHTTPHealthcheck_BecomesExecProbe(t *testing.T) {
	f, err := Parse([]byte(`
services:
  db:
    image: postgres:16
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U postgres"]
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	got, warnings, err := ToDesiredServices("myapp", f)
	if err != nil {
		t.Fatalf("ToDesiredServices() error = %v", err)
	}
	if len(got) != 1 || got[0].Health == nil || strings.Join(got[0].Health.Readiness.Exec, "|") != "/bin/sh|-c|pg_isready -U postgres" {
		t.Errorf("got[0].Health = %+v, want an exec readiness probe", got[0].Health)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v, want none", warnings)
	}
}

func TestToDesiredServices_TCPOnlyHealthcheck_LeavesHealthUnsetAndWarns(t *testing.T) {
	f, err := Parse([]byte(`
services:
  web:
    image: nginx
    healthcheck:
      test: ["CMD-SHELL", "sh -c ': < /dev/tcp/127.0.0.1/80' || exit 1"]
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	got, warnings, err := ToDesiredServices("myapp", f)
	if err != nil {
		t.Fatalf("ToDesiredServices() error = %v", err)
	}
	if len(got) != 1 || got[0].Health != nil {
		t.Errorf("got[0].Health = %+v, want nil", got[0].Health)
	}
	if len(warnings) != 1 {
		t.Fatalf("warnings = %v, want exactly one", warnings)
	}
}

func TestToDesiredServices_NoHealthcheck_StaysNil(t *testing.T) {
	f, err := Parse([]byte(`
services:
  web:
    image: nginx:1.27
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	got, warnings, err := ToDesiredServices("myapp", f)
	if err != nil {
		t.Fatalf("ToDesiredServices() error = %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none", warnings)
	}
	if got[0].Health != nil {
		t.Errorf("Health = %+v, want nil (status quo: no healthcheck declared)", got[0].Health)
	}
}

func TestToDesiredServices_InvalidFileFails(t *testing.T) {
	f, err := Parse([]byte(`
services:
  web:
    build: .
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if _, _, err := ToDesiredServices("myapp", f); err == nil {
		t.Fatal("ToDesiredServices() error = nil, want an error for build:")
	}
}

func TestToDesiredServices_InvalidLabelsFail(t *testing.T) {
	f, err := Parse([]byte(`
services:
  web:
    image: nginx:1.27
    labels:
      "platform-reserved.foo": "not-allowed"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if _, _, err := ToDesiredServices("myapp", f); err == nil {
		t.Fatal("ToDesiredServices() error = nil, want an error for a reserved label prefix")
	}
}

func TestToDesiredServices_PullPolicyPropagates(t *testing.T) {
	f, err := Parse([]byte(`
services:
  web:
    image: nginx:latest
    pull_policy: always
  redis:
    image: redis:7
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	got, _, err := ToDesiredServices("myapp", f)
	if err != nil {
		t.Fatalf("ToDesiredServices() error = %v", err)
	}
	sort.Slice(got, func(i, j int) bool { return got[i].Name < got[j].Name })

	redis, web := got[0], got[1]
	if web.PullPolicy != "always" {
		t.Errorf("web.PullPolicy = %q, want %q", web.PullPolicy, "always")
	}
	if redis.PullPolicy != "" {
		t.Errorf("redis.PullPolicy = %q, want empty (no pull_policy: declared)", redis.PullPolicy)
	}
}

// TestToDesiredServices_PullPolicyNormalizes checks that Compose's other
// recognized "default" spellings normalize to the same empty value an
// unset field produces, not their own literal string.
func TestToDesiredServices_PullPolicyNormalizes(t *testing.T) {
	f, err := Parse([]byte(`
services:
  web:
    image: nginx:1.27
    pull_policy: if_not_present
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	got, _, err := ToDesiredServices("myapp", f)
	if err != nil {
		t.Fatalf("ToDesiredServices() error = %v", err)
	}
	if got[0].PullPolicy != "" {
		t.Errorf("PullPolicy = %q, want empty (if_not_present normalizes to the default)", got[0].PullPolicy)
	}
}

func TestToDesiredServices_InvalidPullPolicyFails(t *testing.T) {
	f, err := Parse([]byte(`
services:
  web:
    image: nginx:1.27
    pull_policy: never
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if _, _, err := ToDesiredServices("myapp", f); err == nil {
		t.Fatal("ToDesiredServices() error = nil, want an error for an unsupported pull_policy")
	}
}

func TestToDesiredServices_RequireMountMarksOnlyListedBindMount(t *testing.T) {
	f, err := Parse([]byte(`
services:
  web:
    image: nginx:1.27
    x-levelrail-require-mount: [/mnt/disk/data]
    volumes:
      - /mnt/disk/data:/data
      - /srv/other:/other
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	got, _, err := ToDesiredServices("myapp", f)
	if err != nil {
		t.Fatalf("ToDesiredServices() error = %v", err)
	}
	want := []store.ServiceBindMount{
		{HostPath: "/mnt/disk/data", ContainerPath: "/data", RequireMount: true},
		{HostPath: "/srv/other", ContainerPath: "/other"},
	}
	if !reflect.DeepEqual(got[0].BindMounts, want) {
		t.Errorf("BindMounts = %+v, want %+v", got[0].BindMounts, want)
	}
}

func TestParse_RequireMountUnknownPathRejected(t *testing.T) {
	f, perr := Parse([]byte(`
services:
  web:
    image: nginx:1.27
    x-levelrail-require-mount: [/nope]
    volumes:
      - /srv/a:/a
`))
	if perr != nil {
		t.Fatalf("Parse() error = %v", perr)
	}
	err := f.Validate()
	if err == nil || !strings.Contains(err.Error(), "x-levelrail-require-mount") {
		t.Fatalf("err = %v, want x-levelrail-require-mount error", err)
	}
}
