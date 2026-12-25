package catalog

import (
	"maps"
	"strings"
	"testing"
)

func TestAccessAndMailRecordsMatchTheCatalog(t *testing.T) {
	for id, a := range accessByID {
		tpl, ok := TemplateByID(id)
		if !ok {
			t.Errorf("access for %q: not in the catalog", id)
			continue
		}
		if err := a.validate(); err != nil {
			t.Errorf("%s: %v", id, err)
		}
		if err := checkAccessCompose(a, tpl.Compose); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
	for id, m := range mailByID {
		tpl, ok := TemplateByID(id)
		if !ok {
			t.Errorf("mail for %q: not in the catalog", id)
			continue
		}
		if err := m.validate(); err != nil {
			t.Errorf("%s: %v", id, err)
		}
		if err := checkMailCompose(m, tpl.Compose); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
}

// loginNotRecorded names the templates that send mail but whose first login the project's docs do not settle.
var loginNotRecorded = map[string]string{
	"flowise": "the docs cover the first account only for upgrades of a password protected install",
	"outline": "it needs a sign-in provider, which the template does not set up",
}

// An app that sends mail has accounts, so its template has to say how the first person gets in.
func TestMailTemplatesDeclareAccess(t *testing.T) {
	for _, tpl := range Templates() {
		_, unknown := loginNotRecorded[tpl.ID]
		if MailFor(tpl) != nil && (AccessFor(tpl) == nil) != unknown {
			t.Errorf("template %s: has an access record = %v, listed as not recorded = %v", tpl.ID, AccessFor(tpl) != nil, unknown)
		}
	}
}

// The first login depends on the pinned image, so a new image needs a new look at the record.
func TestAccessMatchesThePinnedImage(t *testing.T) {
	for id, tc := range map[string]struct{ image, kind, passwordEnv string }{
		"zipline": {"ghcr.io/diced/zipline:3.", AccessDefault, ""},
		"pi-hole": {"pihole/pihole:2024.", AccessGenerated, "WEBPASSWORD"},
	} {
		tpl, ok := TemplateByID(id)
		if !ok {
			t.Fatalf("%s is not in the catalog", id)
		}
		a := AccessFor(tpl)
		if a == nil || a.Kind != tc.kind || a.PasswordEnv != tc.passwordEnv || !strings.Contains(tpl.Compose, "image: "+tc.image) {
			t.Errorf("%s: access = %+v for this image", id, a)
		}
	}
}

// A template that no release has shipped yet must say how to get in.
func TestNewTemplatesDeclareAccess(t *testing.T) {
	for _, tpl := range Templates() {
		if tpl.Manifest == nil {
			continue
		}
		if _, released := templateAdded[tpl.ID]; !released && AccessFor(tpl) == nil {
			t.Errorf("template %s is new and has no access block in template.yaml: say how the first person gets in", tpl.ID)
		}
	}
}

func TestRenderMailEnv(t *testing.T) {
	env := map[string]string{
		"HOST": "{host}:{port}", "USER": "{username}", "PASS": "{password}", "ON": "true",
		"SEC": "{tls:starttls|ssl|off}", "ONLY_TLS": "{tls:|yes|}", "AUTH": "{has_auth:plain|none}",
		"URL": "{scheme}://{auth}{host}:{port}", "LOCAL": "{from_local}", "DOMAIN": "{from_domain}", "FROM": "{from}",
	}
	for name, tc := range map[string]struct {
		conn MailConn
		want map[string]string
	}{
		"starttls, special characters and no second expansion": {
			MailConn{Host: "mx.test", Port: 587, Username: "a@b.test", Password: "p{host}/ +", From: "App <no@b.test>"}, //nolint:gosec // made up login for the escaping test, no real server
			map[string]string{"HOST": "mx.test:587", "USER": "a@b.test", "PASS": "p{host}/ +", "ON": "true", "SEC": "starttls", "AUTH": "plain", //nolint:gosec // made up login for the escaping test, no real server
				"URL": "smtp://a%40b.test:p%7Bhost%7D%2F%20%2B@mx.test:587", "LOCAL": "no", "DOMAIN": "b.test", "FROM": "no@b.test"},
		},
		"implicit TLS by port, relay without a login": {
			MailConn{Host: "mx.test", Port: 465, From: "no@b.test"},
			map[string]string{"HOST": "mx.test:465", "ON": "true", "SEC": "ssl", "ONLY_TLS": "yes", "AUTH": "none",
				"URL": "smtps://mx.test:465", "LOCAL": "no", "DOMAIN": "b.test", "FROM": "no@b.test"},
		},
		"no encryption": {
			MailConn{Host: "mx.test", Port: 25, From: "no@b.test", TLSMode: "none"},
			map[string]string{"HOST": "mx.test:25", "ON": "true", "SEC": "off", "AUTH": "none",
				"URL": "smtp://mx.test:25", "LOCAL": "no", "DOMAIN": "b.test", "FROM": "no@b.test"},
		},
	} {
		if got := RenderMailEnv(env, tc.conn); !maps.Equal(got, tc.want) {
			t.Errorf("%s:\n got %v\nwant %v", name, got, tc.want)
		}
	}
}

func TestManifestAccessAndMailValidation(t *testing.T) {
	const body = "services:\n  web:\n    image: example/web:1\n    environment:\n      ADMIN_PASSWORD: $SERVICE_PASSWORD_ADMIN\n"
	src := "https://example.test/docs"
	mailEnv := map[string]string{"SMTP_HOST": "{host}"}
	for name, tc := range map[string]struct {
		m    Manifest
		want string
	}{
		"valid":            {Manifest{Access: &Access{Kind: AccessGenerated, Service: "web", PasswordEnv: "ADMIN_PASSWORD", Source: src}, Mail: &Mail{Services: []string{"web"}, Env: mailEnv, Source: src}}, ""},
		"unknown kind":     {Manifest{Access: &Access{Kind: "magic", Service: "web", Source: src}}, "unknown kind"},
		"unknown env":      {Manifest{Access: &Access{Kind: AccessGenerated, Service: "web", PasswordEnv: "NOPE", Source: src}}, "does not set NOPE"},
		"offsite path":     {Manifest{Access: &Access{Kind: AccessNone, Service: "web", Path: "//evil.test", Source: src}}, "must start with one /"},
		"leaked password":  {Manifest{Access: &Access{Kind: AccessNone, Service: "web", Password: "x", Source: src}}, "published default"},
		"missing service":  {Manifest{Mail: &Mail{Services: []string{"db"}, Env: mailEnv, Source: src}}, "not in the compose file"},
		"name already set": {Manifest{Mail: &Mail{Services: []string{"web"}, Env: map[string]string{"ADMIN_PASSWORD": "{host}"}, Source: src}}, "already sets"},
		"unknown token":    {Manifest{Mail: &Mail{Services: []string{"web"}, Env: map[string]string{"SMTP_HOST": "{host}{nope}"}, Source: src}}, "unknown placeholder"},
	} {
		tc.m.Compose = body
		errs := tc.m.validateAccessAndMail()
		if tc.want == "" {
			if len(errs) != 0 {
				t.Errorf("%s: %v", name, errs)
			}
			continue
		}
		if len(errs) == 0 || !strings.Contains(errs[0].Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, errs, tc.want)
		}
	}
}
