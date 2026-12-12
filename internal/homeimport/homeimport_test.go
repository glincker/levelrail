package homeimport

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func appByDir(t *testing.T, r Report, dir string) AppReport {
	t.Helper()
	for _, a := range r.Apps {
		if a.Dir == dir {
			return a
		}
	}
	t.Fatalf("app %q not in report", dir)
	return AppReport{}
}

func hasWarn(a AppReport, code, subject string) bool {
	for _, w := range a.Warnings {
		if w.Code == code && (subject == "" || strings.Contains(w.Subject, subject)) {
			return true
		}
	}
	return false
}

func TestCasaOSFixtures(t *testing.T) {
	t.Setenv("TZ", "")
	r, err := Plan(CasaOS, "testdata/casaos", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Apps) != 3 {
		t.Fatalf("apps = %d", len(r.Apps))
	}
	jf := appByDir(t, r, "jellyfin")
	if jf.Title != "Jellyfin" || jf.WebPort != 8096 || jf.Image == "" || jf.Blocked {
		t.Fatalf("jellyfin: %+v", jf)
	}
	if !hasWarn(jf, "not_applied", "devices") || !hasWarn(jf, "assumed_value", "PUID") {
		t.Fatalf("jellyfin warnings: %+v", jf.Warnings)
	}
	body := string(jf.ComposeYAML())
	if strings.Contains(body, "/dev/dri") || strings.Contains(body, "/DATA/AppData") || !strings.Contains(body, "source: config") {
		t.Fatalf("body: %s", body)
	}
	if !jf.NeedsRoot || !strings.Contains(body, "source: /DATA/Media") {
		t.Fatalf("shared media should stay a host bind needing root: %+v", jf)
	}
	if !strings.HasPrefix(firstPort(t, jf.ComposeYAML(), "jellyfin"), "target: 8096") && !strings.Contains(firstPort(t, jf.ComposeYAML(), "jellyfin"), "8096") {
		t.Fatalf("web port not first: %s", body)
	}
	nc := appByDir(t, r, "nextcloud")
	var secrets int
	for _, s := range nc.Services {
		for _, e := range s.Env {
			if e.Secret {
				secrets++
				if e.Value != "" {
					t.Fatalf("secret value leaked: %+v", e)
				}
			}
		}
	}
	if secrets == 0 {
		t.Fatal("no secret env detected")
	}
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "nextcloud-db-pass") || strings.Contains(string(raw), "nextcloud-root-pass") {
		t.Fatal("secret value in JSON report")
	}
	ha := appByDir(t, r, "homeassistant")
	for _, code := range []string{"privileged", "cap_add", "network_mode"} {
		if !hasWarn(ha, "not_applied", code) {
			t.Fatalf("missing warning %s: %+v", code, ha.Warnings)
		}
	}
	if !hasWarn(ha, "volume_dropped", "/backups") || !hasWarn(ha, "volume_dropped", "docker.sock") && !hasWarn(ha, "volume_dropped", "/var/run/docker.sock") {
		t.Fatalf("ha warnings: %+v", ha.Warnings)
	}
	if strings.Contains(string(ha.ComposeYAML()), "docker.sock") {
		t.Fatal("docker socket kept")
	}
}

func TestUmbrelFixtures(t *testing.T) {
	r, err := Plan(Umbrel, "testdata/umbrel", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Apps) != 4 {
		t.Fatalf("apps = %d", len(r.Apps))
	}
	uk := appByDir(t, r, "uptime-kuma")
	if uk.WebPort != 3001 || uk.MainService != "server" || uk.Blocked {
		t.Fatalf("uptime-kuma: %+v", uk)
	}
	if strings.Contains(string(uk.ComposeYAML()), "app_proxy") {
		t.Fatal("app_proxy kept")
	}
	vw := appByDir(t, r, "vaultwarden")
	if !vw.Blocked || len(vw.Missing) == 0 {
		t.Fatalf("vaultwarden should be blocked on missing values: %+v", vw)
	}
	if !hasWarn(vw, "volume_dropped", "downloads") {
		t.Fatalf("vaultwarden warnings: %+v", vw.Warnings)
	}
	if !strings.Contains(string(uk.ComposeYAML()), "data:/app/data") || uk.NeedsRoot || !strings.Contains(firstPort(t, uk.ComposeYAML(), "server"), "3001") {
		t.Fatalf("uptime-kuma body: %s", uk.ComposeYAML())
	}
	if !strings.Contains(string(uk.ComposeYAML()), "restart: unless-stopped") || !hasWarn(uk, "restart_normalized", "server") {
		t.Fatalf("on-failure should become unless-stopped: %s", uk.ComposeYAML())
	}
	rpc := appByDir(t, r, "btc-rpc-explorer")
	if rpc.Blocked || !strings.Contains(string(rpc.ComposeYAML()), "10.21.21.8") {
		t.Fatalf("explorer should read bitcoin exports: %+v", rpc)
	}
}

func TestEnvSatisfiesMissing(t *testing.T) {
	r, err := Plan(Umbrel, "testdata/umbrel", Options{Env: map[string]string{
		"DEVICE_DOMAIN_NAME": "box.example.test", "APP_PASSWORD": "x", "APP_VAULTWARDEN_SERVER_IP": "10.0.0.5",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if vw := appByDir(t, r, "vaultwarden"); vw.Blocked {
		t.Fatalf("still blocked: %+v", vw.Warnings)
	}
}

func TestSymlinkEscapeRefused(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "docker-compose.yml"), []byte("services:\n  a:\n    image: x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "evil")); err != nil {
		t.Skip("symlinks unavailable")
	}
	_, err := Plan(CasaOS, root, Options{})
	if err == nil {
		t.Fatal("escaping app folder was read")
	}
}

func TestComposeFileSymlinkEscapeRefused(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secret.yml")
	if err := os.WriteFile(outside, []byte("services:\n  a:\n    image: x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "docker-compose.yml")); err != nil {
		t.Skip("symlinks unavailable")
	}
	r, err := Plan(CasaOS, root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Apps) != 1 || !r.Apps[0].Blocked || len(r.Apps[0].Services) != 0 {
		t.Fatalf("escaping compose file was read: %+v", r.Apps)
	}
}

func TestExpandForms(t *testing.T) {
	look := func(n string) (string, bool) {
		if n == "A" {
			return "1", true
		}
		return "", false
	}
	var miss []string
	got := expand("$A ${A} ${B:-d} ${B} $$ ${A:+x}", look, func(n string) { miss = append(miss, n) })
	if got != "1 1 d ${B} $$ x" || len(miss) != 1 || miss[0] != "B" {
		t.Fatalf("got %q miss %v", got, miss)
	}
}

func TestExportsNeverExecuted(t *testing.T) {
	v, skipped := parseExports([]byte("export A=\"1\"\nexport B=\"$(touch /tmp/x)\"\nexport C=2\n"))
	if v["A"] != "1" || v["C"] != "2" || skipped != 1 {
		t.Fatalf("%v %d", v, skipped)
	}
}

// firstPort returns the first ports entry of a service in a compose body.
func firstPort(t *testing.T, body []byte, svc string) string {
	t.Helper()
	var doc struct {
		Services map[string]struct {
			Ports []any `yaml:"ports"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(body, &doc); err != nil || len(doc.Services[svc].Ports) == 0 {
		t.Fatalf("no ports for %s: %v\n%s", svc, err, body)
	}
	return fmt.Sprint(doc.Services[svc].Ports[0])
}

func TestFolderIsNeverAMountSource(t *testing.T) {
	old := validateHostPath
	t.Cleanup(func() { validateHostPath = old })
	var seen []string
	validateHostPath = func(p string) error {
		seen = append(seen, p)
		return errors.New("protected")
	}
	src, err := filepath.Abs("testdata/umbrel")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Plan(Umbrel, src, Options{})
	if err != nil {
		t.Fatal(err)
	}
	uk := appByDir(t, r, "uptime-kuma")
	if uk.Blocked || !strings.Contains(string(uk.ComposeYAML()), "data:/app/data") {
		t.Fatalf("data volume lost: %+v", uk)
	}
	for _, p := range seen {
		if strings.HasPrefix(p, filepath.Join(src, "app-data", "uptime-kuma")) {
			t.Fatalf("the source folder was policed as a mount: %s", p)
		}
	}
	noted := false
	for _, n := range r.Notes {
		noted = noted || n.Code == "folder_not_mounted"
	}
	if !noted {
		t.Fatal("dry run does not say the folder is not a mount source")
	}
}

func TestWebPortCarried(t *testing.T) {
	cr, err := Plan(CasaOS, "testdata/casaos", Options{})
	if err != nil {
		t.Fatal(err)
	}
	ha := appByDir(t, cr, "homeassistant")
	if ha.WebPort != 8123 || !strings.Contains(firstPort(t, ha.ComposeYAML(), ha.MainService), "8123") {
		t.Fatalf("host network app: %+v", ha)
	}
	ur, err := Plan(Umbrel, "testdata/umbrel", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if x := appByDir(t, ur, "btc-rpc-explorer"); firstPort(t, x.ComposeYAML(), x.MainService) != "3002" {
		t.Fatalf("explorer port: %s", x.ComposeYAML())
	}
}

func TestRestartKeepsClearJob(t *testing.T) {
	dir := t.TempDir()
	compose := `services:
  web:
    image: example/web:1
    restart: "no"
    ports: ["8080:80"]
    depends_on:
      migrate:
        condition: service_completed_successfully
  migrate:
    image: example/web:1
    restart: on-failure
`
	if err := os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte(compose), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := Plan(CasaOS, dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	body := string(r.Apps[0].ComposeYAML())
	if strings.Count(body, "restart: unless-stopped") != 1 || !strings.Contains(body, "restart: on-failure") {
		t.Fatalf("web should be long running, migrate a job: %s", body)
	}
}
