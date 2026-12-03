package proxycoexist

import (
	"fmt"
	"strings"
)

// Builtin names the embedded ingress as a proxy choice.
const Builtin Kind = "builtin"

// Ports the installer's coexist mode moves the built-in ingress to.
const (
	CoexistHTTPPort  = 8088
	CoexistHTTPSPort = 8443
)

// State is what is known about this server when offering proxy choices.
type State struct {
	// CLI and Service are the client binary and the systemd service names.
	CLI     string
	Service string
	// Detected is the proxy holding ports 80 or 443, empty when none.
	Detected Kind
	// Current is the proxy serving traffic now.
	Current Kind
	// HTTPPort and HTTPSPort are where the built-in ingress listens.
	HTTPPort  int
	HTTPSPort int
	// TLSUpstream is true once the ingress expects a proxy in front to own TLS.
	TLSUpstream bool
}

// OnWebPorts reports whether the built-in ingress holds 80 or 443.
func (s State) OnWebPorts() bool { return s.HTTPPort == 80 || s.HTTPSPort == 443 }

// Option is one proxy choice and what it changes.
type Option struct {
	Kind        Kind   `json:"kind"`
	Title       string `json:"title"`
	Recommended bool   `json:"recommended"`
	Selected    bool   `json:"selected"`
	Detected    bool   `json:"detected"`
	HTTPS       string `json:"https"`
	Deploys     string `json:"deploys"`
	// RestartRequired is true when switching to this choice moves the ingress ports, which needs a restart.
	RestartRequired bool `json:"restart_required"`
}

// Command is one step to run, and why.
type Command struct {
	Run string `json:"run"`
	Why string `json:"why"`
}

// Switch is how to move to one choice. Nothing in it is run by this server.
type Switch struct {
	Use             Kind      `json:"use"`
	RestartRequired bool      `json:"restart_required"`
	Commands        []Command `json:"commands"`
	Notes           []string  `json:"notes"`
	Plan            *Plan     `json:"plan,omitempty"`
}

const (
	externalDeploys = "unchanged: the proxy forwards to the built-in ingress, which still switches traffic between releases and applies auth, WAF, limits and maintenance mode"
	managedNote     = " This server writes one route file per domain into the proxy's directory; no other file is touched."
)

// Options lists the choices, the built-in proxy first and recommended.
func Options(s State) []Option {
	// ref: 76eb53f682e0
	out := []Option{
		{Kind: Builtin, Title: "Built-in proxy", Recommended: true,
			HTTPS:   "certificates are issued and renewed by this server for every domain",
			Deploys: "routes switch to a new release automatically, with every domain feature applied"},
		{Kind: Nginx, Title: "Your nginx in front",
			HTTPS:   "nginx terminates TLS with certbot's certificates, which you issue and renew; this server stops requesting certificates." + managedNote,
			Deploys: externalDeploys + ". A new domain gets its file on the next pass, then nginx -t and a reload"},
		{Kind: Traefik, Title: "Your Traefik in front",
			HTTPS:   "Traefik terminates TLS through its certificate resolver; this server stops requesting certificates." + managedNote,
			Deploys: externalDeploys + ". A new domain gets its file on the next pass"},
		{Kind: Caddy, Title: "Your Caddy in front",
			HTTPS:   "your Caddy terminates TLS and issues the certificates; this server stops requesting them",
			Deploys: externalDeploys + ". Every new domain needs its block added to your Caddyfile by hand"},
	}
	for i := range out {
		k := out[i].Kind
		out[i].Selected, out[i].Detected = k == s.Current, k == s.Detected
		out[i].RestartRequired = needsRestart(s, k)
	}
	return out
}

func needsRestart(s State, use Kind) bool {
	if use == Builtin {
		return !s.OnWebPorts()
	}
	return s.OnWebPorts()
}

// ParseChoice validates a proxy choice, the built-in one included.
func ParseChoice(v string) (Kind, error) {
	if Kind(strings.ToLower(strings.TrimSpace(v))) == Builtin {
		return Builtin, nil
	}
	k, err := ParseKind(v)
	if err != nil {
		return "", fmt.Errorf("proxy must be builtin, nginx, traefik or caddy")
	}
	return k, nil
}

// SwitchTo returns the commands that move this server to use. plan, when not
// nil, is the configuration for one domain.
func SwitchTo(s State, use Kind, plan *Plan) Switch {
	sw := Switch{Use: use, RestartRequired: needsRestart(s, use), Commands: []Command{}, Notes: []string{}, Plan: plan}
	add := func(run, why string) { sw.Commands = append(sw.Commands, Command{Run: run, Why: why}) }
	dropIn := "/etc/systemd/system/" + s.Service + ".service.d/20-behind-proxy.conf"
	restart := "sudo systemctl daemon-reload && sudo systemctl restart " + s.Service
	if use == Builtin {
		if s.Current == Builtin && !s.TLSUpstream && !sw.RestartRequired {
			sw.Notes = append(sw.Notes, "the built-in proxy is already in use, nothing to do")
			return sw
		}
		if s.Current == Nginx || s.Current == Traefik {
			add(s.CLI+" proxy disable", "removes the route files this server wrote into your proxy")
		}
		if sw.RestartRequired {
			add("sudo rm -f "+dropIn+" && "+restart, "moves the ingress back to 80 and 443; restart required")
			sw.Notes = append(sw.Notes, fmt.Sprintf("stop your own proxy first so 80 and 443 are free, and if the installer chose coexist mode also set the ports in %s.service.d/10-install.conf back to :80 and :443", s.Service))
		}
		add(s.CLI+" settings ingress set --tls-terminated-upstream=false", "this server issues certificates again; applies without a restart")
		add(s.CLI+" settings ingress https status", "checks the certificate")
		return sw
	}
	if sw.RestartRequired {
		add(fmt.Sprintf("sudo mkdir -p /etc/systemd/system/%s.service.d && printf '[Service]\\nEnvironment=APP_INGRESS_HTTP_ADDR=:%d\\nEnvironment=APP_INGRESS_HTTPS_ADDR=:%d\\n' | sudo tee %s && %s",
			s.Service, CoexistHTTPPort, CoexistHTTPSPort, dropIn, restart),
			"frees 80 and 443 for your proxy; restart required")
		sw.Notes = append(sw.Notes,
			"sites are unreachable from the moment the ingress leaves 80 and 443 until your proxy forwards to it",
			"to go back: sudo rm -f "+dropIn+" && "+restart)
	}
	if s.Detected != use {
		sw.Notes = append(sw.Notes, fmt.Sprintf("no %s was detected on ports 80 and 443: start yours there before the next steps. This server never installs, stops or reconfigures it", use))
	}
	switch use {
	case Nginx, Traefik:
		add(fmt.Sprintf("%s proxy setup --provider %s", s.CLI, use), "dry run: shows what would change")
		add(fmt.Sprintf("%s proxy setup --provider %s --confirm", s.CLI, use), "writes the route files and sets TLS to your proxy; applies without a restart and is rolled back if the proxy refuses the files")
		add(s.CLI+" proxy verify", "requests every domain over HTTPS")
	default:
		add(fmt.Sprintf("%s proxy setup --provider %s", s.CLI, use), "prints the Caddyfile block for every routed domain; add them to your Caddyfile")
		add("caddy validate --config /etc/caddy/Caddyfile && caddy reload --config /etc/caddy/Caddyfile", "loads them into your Caddy")
		add(s.CLI+" settings ingress set --tls-terminated-upstream", "this server stops requesting certificates; applies without a restart")
		check := s.CLI + " proxy --proxy caddy --verify --domain YOUR_DOMAIN"
		if plan != nil {
			check = s.CLI + " proxy --proxy caddy --verify --domain " + plan.Domain
		}
		add(check, "checks that the domain reaches this server")
	}
	if plan == nil {
		sw.Notes = append(sw.Notes, "pass a domain or an app to see the configuration for it")
	}
	return sw
}
