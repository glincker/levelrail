package k8sconn

import (
	"os"
	"strings"
	"testing"
)

func baseSpec() AppSpec {
	uid := int64(10001)
	return AppSpec{
		Name: "whoami", Namespace: "apps", Image: "traefik/whoami:v1.10", Port: 80,
		Replicas: 2, Env: map[string]string{"B": "2", "A": "1"},
		Host: "whoami.example.com", IngressClass: "traefik", RunAsUser: &uid,
		Resources: Resources{CPURequest: "50m", MemoryRequest: "64Mi", CPULimit: "500m", MemoryLimit: "256Mi"},
	}
}

func TestRenderGolden(t *testing.T) {
	noHost := baseSpec()
	noHost.Host, noHost.IngressClass, noHost.RunAsUser, noHost.Env = "", "", nil, nil
	tls := baseSpec()
	tls.TLSIssuer = "letsencrypt"
	root := baseSpec()
	root.RunAsUser, root.AllowRoot = nil, true

	envSecret := baseSpec()
	envSecret.EnvAsSecret, envSecret.EnvRevision = true, "rev1"
	probe := baseSpec()
	probe.ReadinessPath, probe.ReadinessPeriod = "/healthz", 10

	cases := map[string]AppSpec{"basic": baseSpec(), "nohost": noHost, "tls": tls, "allowroot": root, "envsecret": envSecret, "probe": probe}
	for name, spec := range cases {
		t.Run(name, func(t *testing.T) {
			r, err := Render(spec)
			if err != nil {
				t.Fatal(err)
			}
			got, err := r.YAML()
			if err != nil {
				t.Fatal(err)
			}
			path := "testdata/" + name + ".golden.yaml"
			if os.Getenv("UPDATE_GOLDEN") == "1" {
				if err := os.WriteFile(path, got, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path) //nolint:gosec // fixed testdata path
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(want) {
				t.Fatalf("golden mismatch for %s:\n%s", name, got)
			}
			s := string(got)
			for _, bad := range []string{"hostPath", "hostNetwork: true", "privileged: true"} {
				if strings.Contains(s, bad) {
					t.Fatalf("unsafe field %q rendered", bad)
				}
			}
			if strings.Count(s, LabelManagedBy+": levelrail") < 2 {
				t.Fatal("objects missing managed-by label")
			}
		})
	}
}

func TestRenderValidation(t *testing.T) {
	bad := []func(*AppSpec){
		func(s *AppSpec) { s.Name = "Bad_Name" },
		func(s *AppSpec) { s.Image = " " },
		func(s *AppSpec) { s.Port = 0 },
		func(s *AppSpec) { s.Resources.MemoryLimit = "" },
		func(s *AppSpec) { s.Namespace = "" },
	}
	for i, mut := range bad {
		s := baseSpec()
		mut(&s)
		if _, err := Render(s); err == nil {
			t.Fatalf("case %d: expected error", i)
		}
	}
}

func TestRenderCapabilitiesDropAllThenAddOnlyWithAllowRoot(t *testing.T) {
	r, err := Render(baseSpec())
	if err != nil {
		t.Fatal(err)
	}
	y, _ := r.YAML()
	if strings.Contains(string(y), "add:") {
		t.Fatalf("no capability may be added without allow_root:\n%s", y)
	}
	spec := baseSpec()
	spec.AllowRoot = true
	r, err = Render(spec)
	if err != nil {
		t.Fatal(err)
	}
	y, _ = r.YAML()
	for _, want := range []string{"- ALL", "CHOWN", "DAC_OVERRIDE", "FOWNER", "FSETID", "KILL", "NET_BIND_SERVICE", "SETGID", "SETUID"} {
		if !strings.Contains(string(y), want) {
			t.Fatalf("missing %s:\n%s", want, y)
		}
	}
	for _, bad := range []string{"SYS_ADMIN", "NET_RAW", "privileged: true"} {
		if strings.Contains(string(y), bad) {
			t.Fatalf("%s must not appear", bad)
		}
	}
}

func TestEnvSecretKeepsValuesOutOfYAML(t *testing.T) {
	spec := baseSpec()
	spec.EnvAsSecret = true
	spec.Env = map[string]string{"TOKEN": "hunter2-value"}
	r, err := Render(spec)
	if err != nil {
		t.Fatal(err)
	}
	y, _ := r.YAML()
	if strings.Contains(string(y), "hunter2-value") || strings.Contains(string(y), "kind: Secret") {
		t.Fatalf("env value or secret leaked into yaml:\n%s", y)
	}
	if r.EnvSecret == nil || len(r.Refs("apps")) != 4 || r.Refs("apps")[0].Name != "whoami-env" {
		t.Fatal("env secret must be applied first under its own name")
	}
}

func TestQuantityParsing(t *testing.T) {
	if v, err := CPUMillis("1.5"); err != nil || v != 1500 {
		t.Fatalf("cpu %d %v", v, err)
	}
	if v, err := MemoryBytes("2Mi"); err != nil || v != 2<<20 {
		t.Fatalf("mem %d %v", v, err)
	}
	if _, err := MemoryBytes("5m"); err == nil {
		t.Fatal("memory must refuse m")
	}
	if _, err := CPUMillis("2Gi"); err == nil {
		t.Fatal("cpu must refuse Gi")
	}
}
