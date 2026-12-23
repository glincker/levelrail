package importplan

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
)

func planPorts(t *testing.T, text string) *DeploymentPlan {
	t.Helper()
	p, err := Plan(context.Background(), Input{Text: text}, Deps{})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func warningText(p *DeploymentPlan, code string) string {
	var out []string
	for _, w := range p.Warnings {
		if w.Code == code {
			out = append(out, w.Message)
		}
	}
	return strings.Join(out, "\n")
}

func TestPortsSingleImageApp(t *testing.T) {
	p := planPorts(t, "docker run -p 8123:80 -p 9000:9000 -p 5353:53/udp -p 7000 nginx:1.27")
	s := p.Services[0]
	want := []spec.PublishedPort{
		{ContainerPort: 9000, HostPort: 9000, Protocol: "tcp", Bind: "private"},
		{ContainerPort: 53, HostPort: 5353, Protocol: "udp"},
	}
	if p.Deploy != DeployApp || s.Port != 80 || s.HostPort != 8123 || !slices.Equal(s.PublishedPorts, want) {
		t.Fatalf("deploy=%s port=%d host=%d published=%v", p.Deploy, s.Port, s.HostPort, s.PublishedPorts)
	}
	if got := warningText(p, "extra_ports"); !strings.Contains(got, "7000") || !strings.Contains(got, "Compose app") {
		t.Fatalf("unpublished port not reported: %q", got)
	}
}

func TestPortsDockerRunCompose(t *testing.T) {
	p := planPorts(t, "docker run --restart always -p 8123:80 -p 9000:9000 -p 5353:53/udp -p 7000 nginx:1.27")
	for _, want := range []string{"x-levelrail-published-ports", "9000:9000", "5353:53/udp"} {
		if !strings.Contains(p.ComposeYAML, want) {
			t.Fatalf("compose lacks %q:\n%s", want, p.ComposeYAML)
		}
	}
	if got := warningText(p, "host_port"); !strings.Contains(got, "8123") {
		t.Fatalf("dropped host port not reported: %q", got)
	}
	if got := warningText(p, "extra_ports"); !strings.Contains(got, "7000") || strings.Contains(got, "9000") {
		t.Fatalf("wrong unpublished ports: %q", got)
	}
}

func TestPortsPastedCompose(t *testing.T) {
	p := planPorts(t, "services:\n  web:\n    image: nginx:1.27\n    ports:\n      - \"8080:80\"\n      - \"9000:9000\"\n")
	if got := warningText(p, "host_port"); !strings.Contains(got, "8080") {
		t.Fatalf("dropped host port not reported: %q", got)
	}
	if got := warningText(p, "extra_ports"); !strings.Contains(got, "9000") || !strings.Contains(got, "x-levelrail-published-ports") {
		t.Fatalf("dropped port not reported: %q", got)
	}
}
