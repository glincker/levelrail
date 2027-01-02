package compose

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const choicesFile = `
services:
  web:
    image: example/web:1
    ports: ["8080:80", "9001:9000", "53:53/udp"]
    labels:
      traefik.http.services.web.loadbalancer.server.port: "80"
  other:
    image: example/other:1
    ports: ["7000:7000"]
`

func parseChoicesFile(t *testing.T) *File {
	t.Helper()
	f, err := Parse([]byte(choicesFile))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func applied(t *testing.T, opts ChoiceOptions, choices ...PortChoice) (store.DesiredService, *File) {
	t.Helper()
	f := parseChoicesFile(t)
	if err := ApplyChoices(f, choices, opts); err != nil {
		t.Fatal(err)
	}
	services, _, err := ToDesiredServices("app", f)
	if err != nil {
		t.Fatal(err)
	}
	// Services come out in name order, so "web" is the last.
	return services[len(services)-1], f
}

func choice(port int, mode PortMode) PortChoice {
	return PortChoice{Service: "web", ContainerPort: port, Mode: mode}
}

func keep(port int, bind string) PortChoice {
	c := choice(port, PortModeKeep)
	c.Bind = bind
	return c
}

// Break: a second port given the domain stays unrouted, or the old one is dropped silently.
func TestApplyChoicesDomainMovesRoutedPort(t *testing.T) {
	c := choice(9000, PortModeDomain)
	c.Domain = "admin.example.com"
	web, f := applied(t, ChoiceOptions{}, c, keep(80, ""))
	if web.Port != 9000 || f.Domains["web"] != "admin.example.com" {
		t.Fatalf("port %d domains %v", web.Port, f.Domains)
	}
	found := false
	for _, p := range web.PublishedPorts {
		if p.ContainerPort == 80 {
			found = p.HostPort == 8080 && p.Bind == spec.PortBindPrivate
		}
	}
	if !found {
		t.Fatalf("kept port 80 missing: %+v", web.PublishedPorts)
	}
}

// Break: keeping the routed port loses the file's host port, or opens it wider than asked.
func TestApplyChoicesKeepRoutedPort(t *testing.T) {
	web, _ := applied(t, ChoiceOptions{}, keep(80, ""))
	if web.Port != 80 || web.HostPort == nil || *web.HostPort != 8080 || web.BindAddress != spec.PortBindPrivate {
		t.Fatalf("got %d %v %q", web.Port, web.HostPort, web.BindAddress)
	}
}

// Break: an unanswered udp port follows a public routed port onto every interface.
func TestApplyChoicesUnansweredPortsStayPrivate(t *testing.T) {
	web, _ := applied(t, ChoiceOptions{}, keep(80, spec.PortBindPublic))
	if len(web.PublishedPorts) == 0 {
		t.Fatal("udp port dropped")
	}
	for _, p := range web.PublishedPorts {
		if p.Bind != spec.PortBindPrivate {
			t.Fatalf("port %d follows the public bind: %q", p.ContainerPort, p.Bind)
		}
	}
}

// Break: skipping the routed port promotes the next one, which was never reachable.
func TestApplyChoicesSkipRoutedPort(t *testing.T) {
	web, _ := applied(t, ChoiceOptions{}, choice(80, PortModeSkip))
	if web.Port != 0 {
		t.Fatalf("routed %d", web.Port)
	}
}

// Break: "lan" turns into a public bind, or an extra port loses the address.
func TestApplyChoicesLAN(t *testing.T) {
	web, _ := applied(t, ChoiceOptions{LANAddress: "10.0.0.5"}, keep(80, PortBindLAN), keep(9000, PortBindLAN))
	if web.BindAddress != "10.0.0.5" {
		t.Fatalf("bind %q", web.BindAddress)
	}
	for _, p := range web.PublishedPorts {
		want := map[int]string{9000: "", 53: spec.PortBindPrivate}[p.ContainerPort]
		if p.Bind != want {
			t.Fatalf("port %d bind %q want %q", p.ContainerPort, p.Bind, want)
		}
	}
}

// Break: a refused answer is half applied or accepted.
func TestApplyChoicesRefusals(t *testing.T) {
	domain := func(c PortChoice, d string) PortChoice { c.Domain = d; return c }
	host := func(c PortChoice, p int) PortChoice { c.HostPort = p; return c }
	udp := choice(53, PortModeDomain)
	udp.Protocol = spec.PortProtocolUDP
	unknown := choice(80, PortModeKeep)
	unknown.Service = "nope"
	lan := ChoiceOptions{LANAddress: "10.0.0.5"}
	for name, tc := range map[string]struct {
		opts    ChoiceOptions
		choices []PortChoice
	}{
		"two domain ports":        {choices: []PortChoice{choice(80, PortModeDomain), choice(9000, PortModeDomain)}},
		"udp domain":              {choices: []PortChoice{udp}},
		"unknown service":         {choices: []PortChoice{unknown}},
		"unknown port":            {choices: []PortChoice{choice(81, PortModeKeep)}},
		"host port out of range":  {choices: []PortChoice{host(choice(80, PortModeKeep), 70000)}},
		"duplicate host port":     {choices: []PortChoice{host(choice(80, PortModeKeep), 7001), host(choice(9000, PortModeKeep), 7001)}},
		"chosen twice":            {choices: []PortChoice{choice(80, PortModeKeep), choice(80, PortModeSkip)}},
		"unknown mode":            {choices: []PortChoice{choice(80, "open")}},
		"domain on keep":          {choices: []PortChoice{domain(choice(80, PortModeKeep), "a.example.com")}},
		"lan without address":     {choices: []PortChoice{keep(80, PortBindLAN)}},
		"lan with public address": {opts: ChoiceOptions{LANAddress: "203.0.113.9"}, choices: []PortChoice{keep(80, PortBindLAN)}},
		"lan beside routed port":  {opts: lan, choices: []PortChoice{keep(9000, PortBindLAN)}},
		"literal address as bind": {choices: []PortChoice{keep(80, "0.0.0.0")}},
	} {
		t.Run(name, func(t *testing.T) {
			f := parseChoicesFile(t)
			err := ApplyChoices(f, tc.choices, tc.opts)
			if !errors.Is(err, ErrInvalidPortChoice) {
				t.Fatalf("want ErrInvalidPortChoice, got %v", err)
			}
			if !reflect.DeepEqual(f, parseChoicesFile(t)) {
				t.Fatal("refused choices changed the file")
			}
		})
	}
}

// Break: a stored choice for a removed port fails the deploy instead of being set aside.
func TestPartitionPortChoices(t *testing.T) {
	present, missing := parseChoicesFile(t).PartitionPortChoices([]PortChoice{choice(80, PortModeKeep), choice(81, PortModeKeep)})
	if len(present) != 1 || present[0].ContainerPort != 80 || len(missing) != 1 || missing[0].ContainerPort != 81 {
		t.Fatalf("present %+v missing %+v", present, missing)
	}
}

// Break: a suggestion opens a port publicly or offers two domains for one service.
func TestPortSuggestionsNeverPublic(t *testing.T) {
	domains := map[string]int{}
	for _, s := range parseChoicesFile(t).PortSuggestions() {
		for _, c := range s.Ports {
			if c.Exposes() {
				t.Fatalf("suggested exposure: %+v", c)
			}
			if c.Mode == PortModeDomain {
				domains[s.Service]++
			}
		}
	}
	if domains["web"] != 1 {
		t.Fatalf("domain suggestions %v", domains)
	}
}

// Catches a base that loses a secondary port, or is dropped whole because one port needs a choice.
func TestFileExposureKeepsEveryDeclaredPort(t *testing.T) {
	f := &File{Services: map[string]Service{"web": {Ports: []Port{
		{ContainerPort: 80}, {ContainerPort: 53, Protocol: "udp"}, {ContainerPort: 9000},
	}}}}
	got := f.FileExposure("web")
	want := []spec.PublishedPort{{ContainerPort: 53, Protocol: "udp"}, {ContainerPort: 80, Protocol: "tcp"}, {ContainerPort: 9000, Protocol: "tcp"}}
	if got.Port != 80 || len(got.PublishedPorts) != 0 || !slices.Equal(got.Declared, want) {
		t.Fatalf("got %+v", got)
	}
}
