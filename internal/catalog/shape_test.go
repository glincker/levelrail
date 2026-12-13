package catalog

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Probe paths that answer 2xx without a session. A login or admin page redirects (307) and fails the probe.
var probePathOK = regexp.MustCompile(`(?i)^/$|health|healthy|healthz|livez|readyz|alive|ping|ready|live|status|/up$|version|heartbeat|/api/?$|/v2/?$|/_up$`)

// A new template is judged by the shape rules; the frozen baseline predates them and is listed in the registry.
func frozenTemplateIDs(t *testing.T) map[string]bool {
	t.Helper()
	f, err := os.Open("../../registry/baseline-ids.txt")
	if err != nil {
		t.Fatalf("open baseline ids: %v", err)
	}
	defer func() { _ = f.Close() }()
	ids := map[string]bool{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" && !strings.HasPrefix(line, "#") {
			ids[line] = true
		}
	}
	return ids
}

// Probe paths of API reads that are not named like a health route; each needs a vps3 proof row before it leaves this list.
var unprovenProbePaths = map[string]bool{
	"/canvas/": true, "/rest/": true, "/api/v1/settings": true, "/api/siteurl": true, "/v3/config/global/get": true,
}

func privateHostPort(p string) bool {
	return strings.HasPrefix(p, "127.0.0.1:") || strings.HasPrefix(p, "[::1]:") || strings.HasPrefix(p, "localhost:")
}

// publishesHostPort is true for "host:container" and "0.0.0.0:host:container" forms.
func publishesHostPort(p string) bool {
	if privateHostPort(p) {
		return false
	}
	// UDP ports (VPN, game servers) must be reachable from outside, so a private bind makes no sense.
	return strings.Count(p, ":") >= 1 && !strings.HasSuffix(p, "/udp")
}

var probeURL = regexp.MustCompile(`https?://[^/\s'"]*(/[^\s'"\]?]*)?`)

type shapeSvc struct {
	Ports       []any `yaml:"ports"`
	Healthcheck struct {
		Test any `yaml:"test"`
	} `yaml:"healthcheck"`
}

func shapeViolations(compose string) []string {
	var doc struct {
		Services map[string]shapeSvc `yaml:"services"`
	}
	if yaml.Unmarshal([]byte(compose), &doc) != nil {
		return nil
	}
	var out []string
	for name, s := range doc.Services {
		for _, p := range s.Ports {
			if str, ok := p.(string); ok && publishesHostPort(strings.Trim(str, `"`)) {
				out = append(out, fmt.Sprintf("service %s binds host port %q without a private bind", name, str))
			}
		}
		if m := probeURL.FindStringSubmatch(fmt.Sprint(s.Healthcheck.Test)); m != nil && m[1] != "" && !probePathOK.MatchString(m[1]) && !unprovenProbePaths[m[1]] {
			out = append(out, fmt.Sprintf("service %s probes %q, not a known 2xx path", name, m[1]))
		}
	}
	return out
}

func TestTemplateShapeRules(t *testing.T) {
	frozen := frozenTemplateIDs(t)
	for _, tpl := range Templates() {
		if frozen[tpl.ID] {
			continue
		}
		for _, v := range shapeViolations(tpl.Compose) {
			t.Errorf("template %q: %s", tpl.ID, v)
		}
	}
}

func TestTemplateShapeRulesCatchBadShapes(t *testing.T) {
	bad := "services:\n  a:\n    ports:\n      - \"8080:80\"\n    healthcheck:\n      test: [\"CMD\", \"curl\", \"-f\", \"http://localhost/admin/login\"]\n"
	if got := shapeViolations(bad); len(got) != 2 {
		t.Fatalf("violations = %v, want a public port and a bad probe path", got)
	}
	good := "services:\n  a:\n    ports:\n      - \"127.0.0.1:8080:80\"\n    healthcheck:\n      test: [\"CMD\", \"curl\", \"-f\", \"http://localhost/health\"]\n"
	if got := shapeViolations(good); len(got) != 0 {
		t.Fatalf("violations = %v, want none", got)
	}
}
