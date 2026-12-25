package main

import (
	"context"
	"fmt"
	"io"
	"slices"

	"github.com/glincker/levelrail/internal/apiclient"
)

// templateSetupState is how the first sign-in of a template works and whether the app is still closed for it.
type templateSetupState struct {
	App    string                    `json:"app"`
	URL    string                    `json:"url,omitempty"`
	Access *apiclient.TemplateAccess `json:"access,omitempty"`
	// Username is the resolved login name; empty when it is stored as a secret.
	Username string `json:"username,omitempty"`
	// Closed is true while visitors have to sign in to this installation first.
	Closed    bool `json:"closed"`
	SetupHold bool `json:"setup_hold"`
	// GateKnown is false when the sign-in state could not be read.
	GateKnown bool `json:"gate_known"`
	// Mail is connected, not_connected, unsupported or unknown.
	Mail         string   `json:"mail"`
	MailProvider string   `json:"mail_provider,omitempty"`
	Warnings     []string `json:"warnings,omitempty"`
}

// templateEntryApp is the service the template names for its sign-in page, else the one with the address.
func templateEntryApp(access *apiclient.TemplateAccess, apps, front []apiclient.AppResource, keyOf map[string]string) apiclient.AppResource {
	// ref: 50affd5e8e2d
	if access != nil {
		for _, a := range apps {
			if key := keyOf[a.Name]; key != "" && key == access.Service {
				return a
			}
		}
	}
	for _, list := range [][]apiclient.AppResource{front, apps} {
		if len(list) > 0 {
			return list[0]
		}
	}
	return apiclient.AppResource{}
}

func recordedLoginKey(access *apiclient.TemplateAccess, key string) bool {
	return access != nil && access.Kind == "generated" && (key == access.PasswordEnv || key == access.UsernameEnv)
}

// describeTemplateSetup returns nil when neither the template nor the gate has anything to say.
func describeTemplateSetup(ctx context.Context, cl *apiclient.Client, res templateLoginResult) *templateSetupState {
	app, detail := res.entry, res.detail
	out := templateSetupState{App: app.Name, Access: detail.Access, Mail: "unsupported"}
	if a := detail.Access; a != nil {
		out.Username = a.Username
		if a.UsernameEnv != "" && !slices.Contains(app.SecretEnv, a.UsernameEnv) && app.Env[a.UsernameEnv] != apiclient.MaskedEnvValue {
			out.Username = app.Env[a.UsernameEnv]
		}
		if len(app.Domains) > 0 && a.Path != "" {
			out.URL = domainURLBuilder(ctx, cl)(app.Domains[0]) + a.Path
		}
	}
	if gate, err := cl.GetAppLoginGate(ctx, app.Name); err == nil {
		out.GateKnown, out.Closed, out.SetupHold, out.Warnings = true, gate.Enabled, gate.SetupHold, gate.Warnings
	}
	if detail.Access == nil && detail.Mail == nil && !out.Closed && !out.SetupHold {
		return nil
	}
	if detail.Mail == nil {
		return &out
	}
	mail, err := cl.GetAppEmail(ctx, app.Name)
	switch {
	case err != nil:
		out.Mail = "unknown"
	case mail.Attached:
		out.Mail, out.MailProvider = "connected", mail.ProviderName
	default:
		out.Mail = "not_connected"
	}
	return &out
}

func printTemplateSetupState(w io.Writer, prog string, res templateLoginResult) {
	l := res.Setup
	if l == nil {
		return
	}
	line := func(format string, a ...any) {
		_, _ = fmt.Fprintln(w, sanitizeServerText(fmt.Sprintf(format, a...)))
	}
	if l.URL != "" {
		line("open:  %s", l.URL)
	}
	if l.Access != nil {
		printTemplateAccess(line, prog, res.entry, *l)
	}
	kind := ""
	if l.Access != nil {
		kind = l.Access.Kind
	}
	switch {
	case l.SetupHold:
		todo := "Create the first account"
		if kind == "default" {
			todo = "Change the default login"
		}
		line("state: closed for setup. %s, then run: %s templates login %s --release", todo, prog, l.App)
		for _, warning := range l.Warnings {
			line("warning: %s", warning)
		}
	case l.Closed:
		line("state: visitors sign in to this installation first")
	case !l.GateKnown:
		line("state: the sign-in state could not be read")
	case kind == "default":
		line("state: open. Anyone who knows the default login can sign in, so change it now")
	case kind == "first_visitor":
		line("state: open. Whoever opens it first becomes the administrator, so create your account now")
	default:
		line("state: open to visitors")
	}
	switch l.Mail {
	case "connected":
		line("mail:  sent through %s", l.MailProvider)
	case "not_connected":
		line("mail:  not connected, run: %s apps email attach %s <provider-id>", prog, l.App)
	case "unknown":
		line("mail:  the mail state could not be read")
	}
}

func printTemplateAccess(line func(string, ...any), prog string, app apiclient.AppResource, l templateSetupState) {
	a := l.Access
	user := l.Username
	if user == "" && a.UsernameEnv != "" {
		user = "(in " + a.UsernameEnv + ")"
	}
	switch a.Kind {
	case "first_visitor":
		line("first sign-in: create the first account, it becomes the administrator")
	case "signup":
		line("first sign-in: create an account")
	case "none":
		line("first sign-in: the app has no login of its own")
	case "default":
		line("first sign-in: %s / %s, the default the project publishes. Change it now", a.Username, a.Password)
	case "logs":
		where := "its log"
		if a.File != "" {
			where = a.File + " in the container"
		}
		line("first sign-in: %s, the first password is in %s", user, where)
	case "generated":
		if user != "" {
			line("user:  %s", user)
		}
		line("pass:  secret %s, read it with: %s apps env get %s %s --reveal", a.PasswordEnv, prog, app.Name, a.PasswordEnv)
	default:
		line("first sign-in: see %s", a.Source)
	}
}

// printTemplateSetup says after an install whether the app is closed and what mail does. The server's
// own notices already say why an app that nobody chose to open is open.
func printTemplateSetup(w io.Writer, prog, stack string, s *apiclient.TemplateSetupResult) {
	if s == nil {
		return
	}
	switch {
	case s.Held:
		_, _ = fmt.Fprintf(w, "closed for setup: create the first account or change the default login on %s, then run %s templates login %s --release\n", s.Service, prog, stack)
	case s.HoldReason == "opted_out":
		_, _ = fmt.Fprintf(w, "warning: %s is open before its setup is done, so create the first account or change the default login now\n", s.Service)
	}
	for _, app := range s.MailServices {
		_, _ = fmt.Fprintf(w, "mail connected: %s\n", app)
	}
	if s.Service != "" {
		_, _ = fmt.Fprintf(w, "how to sign in: %s templates login %s\n", prog, stack)
	}
}
