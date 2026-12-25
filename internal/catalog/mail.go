package catalog

import (
	_ "embed"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/compose"
)

//go:embed mail.json
var mailJSON []byte

// Mail maps a sending provider onto the env vars a template reads.
type Mail struct {
	// Services are the compose keys that send mail.
	Services []string `yaml:"services" json:"services"`
	// Env maps the app's variable to a value with placeholders, see mailToken.
	Env map[string]string `yaml:"env" json:"env"`
	// Source is the project's own page that lists these variables.
	Source string `yaml:"source" json:"source"`
}

// MailConn is one resolved SMTP connection.
type MailConn struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
	// TLSMode is "", "starttls", "tls" or "none"; empty follows the port.
	TLSMode string
}

const implicitTLSPort = 465

var mailByID = mustDecodeSidecar[Mail]("mail.json", mailJSON)

// mailToken matches one placeholder. {tls:A|B|C} picks A for STARTTLS, B for
// implicit TLS and C for no encryption; {has_auth:A|B} picks A with a username.
var mailToken = regexp.MustCompile(`\{(host|port|username|password|from|from_local|from_domain|scheme|auth|tls:[^{}|]*\|[^{}|]*\|[^{}|]*|has_auth:[^{}|]*\|[^{}|]*)\}`)

// MailFor returns t's mail map, or nil when it is not recorded. The manifest wins.
func MailFor(t Template) *Mail {
	// ref: 5b6ef801a2d6
	if t.Manifest != nil && t.Manifest.Mail != nil {
		return t.Manifest.Mail
	}
	if m, ok := mailByID[t.ID]; ok {
		return &m
	}
	return nil
}

// MailEnvNames returns the sorted variable names of a mail map.
func MailEnvNames(env map[string]string) []string {
	out := make([]string, 0, len(env))
	for k := range env {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// MailValueIsSecret reports whether a mapped value contains the password.
func MailValueIsSecret(value string) bool {
	return strings.Contains(value, "{password}") || strings.Contains(value, "{auth}")
}

// RenderMailEnv fills a mail map with a connection. A variable that ends up empty is
// left out, so the app keeps its own default. Placeholders inside a value are never expanded again.
func RenderMailEnv(env map[string]string, c MailConn) map[string]string {
	out := make(map[string]string, len(env))
	for k, tpl := range env {
		if v := mailToken.ReplaceAllStringFunc(tpl, c.token); v != "" {
			out[k] = v
		}
	}
	return out
}

func (c MailConn) token(raw string) string {
	name, arg, _ := strings.Cut(strings.Trim(raw, "{}"), ":")
	switch name {
	case "host":
		return c.Host
	case "port":
		return strconv.Itoa(c.Port)
	case "username":
		return c.Username
	case "password":
		return c.Password
	case "from":
		return c.sender()
	case "from_local":
		local, _, _ := strings.Cut(c.sender(), "@")
		return local
	case "from_domain":
		_, domain, _ := strings.Cut(c.sender(), "@")
		return domain
	case "scheme":
		if c.tlsChoice() == 1 {
			return "smtps"
		}
		return "smtp"
	case "auth":
		if c.Username == "" {
			return ""
		}
		return urlUserPart(c.Username) + ":" + urlUserPart(c.Password) + "@"
	case "tls":
		return strings.Split(arg, "|")[c.tlsChoice()]
	default: // has_auth, per mailToken
		with, without, _ := strings.Cut(arg, "|")
		if c.Username != "" {
			return with
		}
		return without
	}
}

// urlUserPart encodes everything but unreserved characters: some URL parsers read + as a space.
func urlUserPart(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

func (c MailConn) sender() string {
	if a, err := mail.ParseAddress(c.From); err == nil {
		return a.Address
	}
	return c.From
}

// tlsChoice is 0 for STARTTLS, 1 for implicit TLS and 2 for none.
func (c MailConn) tlsChoice() int {
	switch {
	case c.TLSMode == "tls", c.TLSMode == "" && c.Port == implicitTLSPort:
		return 1
	case c.TLSMode == "none":
		return 2
	}
	return 0
}

func (m Mail) validate() error {
	var errs []error
	if len(m.Services) == 0 || len(m.Env) == 0 {
		errs = append(errs, errors.New("mail: services and env are required"))
	}
	if !strings.HasPrefix(m.Source, "https://") {
		errs = append(errs, errors.New("mail: source must be the https page that lists these variables"))
	}
	host := false
	for k, v := range m.Env {
		if strings.ContainsAny(mailToken.ReplaceAllString(v, ""), "{}") {
			errs = append(errs, fmt.Errorf("mail: %s has an unknown placeholder in %q", k, v))
		}
		host = host || strings.Contains(v, "{host}")
	}
	if !host {
		errs = append(errs, errors.New("mail: no variable takes {host}"))
	}
	return errors.Join(errs...)
}

// checkMailCompose refuses a map for a service that is missing or already sets one of the names.
func checkMailCompose(m Mail, body string) error {
	file, err := compose.Parse([]byte(body))
	if err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	var errs []error
	for _, key := range m.Services {
		svc, ok := file.Services[key]
		if !ok {
			errs = append(errs, fmt.Errorf("mail: service %q is not in the compose file", key))
			continue
		}
		for name := range m.Env {
			if _, set := svc.Environment[name]; set {
				errs = append(errs, fmt.Errorf("mail: service %s already sets %s", key, name))
			}
		}
	}
	return errors.Join(errs...)
}

// checkAccessCompose refuses facts about a service or env var the compose file does not have.
func checkAccessCompose(a Access, body string) error {
	file, err := compose.Parse([]byte(body))
	if err != nil {
		return fmt.Errorf("access: %w", err)
	}
	svc, ok := file.Services[a.Service]
	if !ok {
		return fmt.Errorf("access: service %q is not in the compose file", a.Service)
	}
	var errs []error
	for _, name := range []string{a.UsernameEnv, a.PasswordEnv} {
		if _, set := svc.Environment[name]; name != "" && !set {
			errs = append(errs, fmt.Errorf("access: service %s does not set %s", a.Service, name))
		}
	}
	return errors.Join(errs...)
}
