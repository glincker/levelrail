package catalog

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

//go:embed access.json
var accessJSON []byte

// Access kinds: how the first person gets into an installed template.
const (
	// AccessFirstVisitor: whoever opens the setup page first becomes the administrator.
	AccessFirstVisitor = "first_visitor"
	// AccessSignup: anyone may create an account, and none is an administrator.
	AccessSignup = "signup"
	// AccessGenerated: the login is set from env vars of the app.
	AccessGenerated = "generated"
	// AccessDefault: a login published by the project, the same on every install.
	AccessDefault = "default"
	// AccessLogs: the app writes a one-time password to its log or to File.
	AccessLogs = "logs"
	// AccessNone: the app has no login of its own.
	AccessNone = "none"
)

// Access says how to get into a template after an install. It never carries a
// generated password, only the name of the env var that holds it.
type Access struct {
	Kind string `yaml:"kind" json:"kind"`
	// Service is the compose key of the service that serves the login page.
	Service string `yaml:"service" json:"service"`
	// Path is the login or setup page; empty means the root page.
	Path        string `yaml:"path,omitempty" json:"path,omitempty"`
	Username    string `yaml:"username,omitempty" json:"username,omitempty"`
	UsernameEnv string `yaml:"username_env,omitempty" json:"username_env,omitempty"`
	PasswordEnv string `yaml:"password_env,omitempty" json:"password_env,omitempty"`
	// Password is only for AccessDefault: a value the project publishes in its docs.
	Password string `yaml:"password,omitempty" json:"password,omitempty"` //nolint:gosec // a published default, never a secret
	File     string `yaml:"file,omitempty" json:"file,omitempty"`
	// Source is the project's own page that states this.
	Source string `yaml:"source" json:"source"`
}

var accessByID = mustDecodeSidecar[Access]("access.json", accessJSON)

func mustDecodeSidecar[T any](name string, body []byte) map[string]T {
	// ref: 2c33a4c0e301
	var m map[string]T
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		panic("catalog: " + name + ": " + err.Error())
	}
	return m
}

// AccessFor returns how to get into t, or nil when it is not recorded. The manifest wins.
func AccessFor(t Template) *Access {
	if t.Manifest != nil && t.Manifest.Access != nil {
		return t.Manifest.Access
	}
	if a, ok := accessByID[t.ID]; ok {
		return &a
	}
	return nil
}

func (a Access) validate() error {
	var errs []error
	switch a.Kind {
	case AccessFirstVisitor, AccessSignup, AccessNone, AccessLogs:
	case AccessGenerated:
		if a.PasswordEnv == "" {
			errs = append(errs, errors.New("access: generated needs password_env"))
		}
	case AccessDefault:
		if a.Username == "" || a.Password == "" {
			errs = append(errs, errors.New("access: default needs the published username and password"))
		}
	default:
		errs = append(errs, fmt.Errorf("access: unknown kind %q", a.Kind))
	}
	if a.Kind != AccessDefault && a.Password != "" {
		errs = append(errs, errors.New("access: password is only for a published default login"))
	}
	if a.Service == "" {
		errs = append(errs, errors.New("access: service is required"))
	}
	if a.Path != "" && (!strings.HasPrefix(a.Path, "/") || strings.HasPrefix(a.Path, "//")) {
		errs = append(errs, fmt.Errorf("access: path %q must start with one /", a.Path))
	}
	if !strings.HasPrefix(a.Source, "https://") {
		errs = append(errs, errors.New("access: source must be the https page that states this login"))
	}
	return errors.Join(errs...)
}

// validateAccessAndMail checks the optional access and mail blocks of a manifest.
func (m Manifest) validateAccessAndMail() []error {
	var checks []error
	if m.Access != nil {
		checks = append(checks, m.Access.validate(), checkAccessCompose(*m.Access, m.Compose))
	}
	if m.Mail != nil {
		checks = append(checks, m.Mail.validate(), checkMailCompose(*m.Mail, m.Compose))
	}
	return slices.DeleteFunc(checks, func(err error) bool { return err == nil })
}
