package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	previewMailImage    = "axllent/mailpit:v1.35.1"
	previewMailKey      = "lr-mail"
	previewMailLabel    = spec.ReservedLabelPrefix + "preview-mail"
	previewMailSMTPPort = "1025"
	previewMailUIPort   = 8025
	previewMailNanoCPUs = nanoCPUsPerPreviewCore / 2
	// Mailpit accepts any login, so this is a placeholder and not a credential.
	previewMailLogin = "preview"
	previewMailURL   = "smtp://" + previewMailKey + ":" + previewMailSMTPPort
	maxDNSLabel      = 63
)

// previewMailVars are set whether or not the app declares them, so shared env and dotenv files in the image lose too.
var previewMailVars = map[string]string{
	"SMTP_HOST": previewMailKey, "SMTP_SERVER": previewMailKey, "MAIL_HOST": previewMailKey,
	"EMAIL_HOST": previewMailKey, "MAILER_HOST": previewMailKey,
	"SMTP_PORT": previewMailSMTPPort, "MAIL_PORT": previewMailSMTPPort, "EMAIL_PORT": previewMailSMTPPort,
	"SMTP_USER": previewMailLogin, "SMTP_USERNAME": previewMailLogin, "MAIL_USER": previewMailLogin,
	"MAIL_USERNAME": previewMailLogin, "EMAIL_USER": previewMailLogin, "EMAIL_USERNAME": previewMailLogin,
	"EMAIL_HOST_USER": previewMailLogin,
	"SMTP_PASSWORD":   previewMailLogin, "SMTP_PASS": previewMailLogin, "MAIL_PASSWORD": previewMailLogin,
	"EMAIL_PASSWORD": previewMailLogin, "EMAIL_HOST_PASSWORD": previewMailLogin,
	"SMTP_SECURE": "false", "EMAIL_USE_TLS": "False", "EMAIL_USE_SSL": "False",
	"MAIL_MAILER": "smtp", "MAIL_ENCRYPTION": "null",
	"SMTP_ADDRESS": previewMailKey, "MAIL_SERVER": previewMailKey, "SMTP_LOGIN": previewMailLogin,
	"MAIL_PASS": previewMailLogin, "EMAIL_PASS": previewMailLogin,
	"EMAIL_SERVER": previewMailURL, "EMAIL_SERVER_HOST": previewMailKey, "EMAIL_SERVER_PORT": previewMailSMTPPort,
	"EMAIL_SERVER_USER": previewMailLogin, "EMAIL_SERVER_PASSWORD": previewMailLogin, "EMAIL_SERVER_SECURE": "false",
	"SPRING_MAIL_HOST": previewMailKey, "SPRING_MAIL_PORT": previewMailSMTPPort, "SPRING_MAIL_PROTOCOL": "smtp",
	"SPRING_MAIL_USERNAME": previewMailLogin, "SPRING_MAIL_PASSWORD": previewMailLogin,
	"SPRING_MAIL_PROPERTIES_MAIL_SMTP_SSL_ENABLE": "false", "SPRING_MAIL_PROPERTIES_MAIL_SMTP_STARTTLS_ENABLE": "false",
	"SPRING_MAIL_PROPERTIES_MAIL_SMTP_STARTTLS_REQUIRED": "false",
	"SMTP_URL": previewMailURL, "MAIL_URL": previewMailURL, "MAILER_URL": previewMailURL,
	"EMAIL_URL": previewMailURL, "MAILER_DSN": previewMailURL,
}

// Names an app prefixes with its own, such as NEXT_PRIVATE_SMTP_HOST.
var previewMailSuffixes = []string{"_SMTP_HOST", "_SMTP_PORT", "_SMTP_USER", "_SMTP_USERNAME", "_SMTP_PASSWORD", "_SMTP_PASS", "_SMTP_URL", "_MAIL_HOST", "_EMAIL_HOST", "_MAILER_DSN"}

func previewMailName(name string) string {
	return strings.ToUpper(strings.ReplaceAll(name, ".", "_"))
}

func isSMTPURL(value string) bool {
	v := strings.ToLower(strings.TrimLeft(value, " \t\"'"))
	return strings.HasPrefix(v, "smtp://") || strings.HasPrefix(v, "smtps://")
}

// previewMailValues is what a preview's environment gets, given what it already has (value "" when unreadable).
func previewMailValues(existing map[string]string) map[string]string {
	// ref: d76b27e40111
	out := maps.Clone(previewMailVars)
	for name, value := range existing {
		upper := previewMailName(name)
		if v, ok := previewMailVars[upper]; ok {
			out[name] = v
			continue
		}
		for _, suffix := range previewMailSuffixes {
			if strings.HasSuffix(upper, suffix) {
				out[name] = previewMailVars[suffix[1:]]
			}
		}
		if isSMTPURL(value) {
			out[name] = previewMailURL
		}
	}
	return out
}

// previewMailUncaught lists names that look like a mail server setting the catcher does not replace.
func previewMailUncaught(existing map[string]string) []string {
	caught := previewMailValues(existing)
	var out []string
	for name, value := range existing {
		if _, ok := caught[name]; ok {
			continue
		}
		// An SMTP URL inside a longer value is not replaced, whatever the name.
		if v := strings.ToLower(value); strings.Contains(v, "smtp://") || strings.Contains(v, "smtps://") {
			out = append(out, name)
			continue
		}
		n := previewMailName(name)
		if !strings.Contains(n, "SMTP") && !strings.Contains(n, "MAIL") {
			continue
		}
		hostLike := slices.ContainsFunc([]string{"HOST", "SERVER", "URL", "DSN", "ENDPOINT"}, func(p string) bool { return strings.Contains(n, p) })
		if hostLike || (strings.Contains(n, "SMTP") && strings.Contains(n, "ADDR")) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// catchPreviewMailEnv replaces every mail variable, including secret and database references.
// shared are the inherited variables, which the service's own value overrides.
func catchPreviewMailEnv(env map[string]spec.EnvVar, shared map[string]string) map[string]spec.EnvVar {
	existing := make(map[string]string, len(shared)+len(env))
	maps.Copy(existing, shared)
	for name, v := range env {
		existing[name] = v.Value
	}
	out := make(map[string]spec.EnvVar, len(env)+len(previewMailVars))
	maps.Copy(out, env)
	for name, value := range previewMailValues(existing) {
		out[name] = spec.EnvVar{Value: value}
	}
	return out
}

// catchPreviewMailService is catchPreviewMailEnv for an already translated compose service.
func catchPreviewMailService(d *store.DesiredService, shared map[string]string) {
	existing := make(map[string]string, len(shared)+len(d.Env))
	maps.Copy(existing, shared)
	maps.Copy(existing, d.Env)
	for _, ref := range d.SecretEnv {
		existing[ref.Name] = ""
	}
	values := previewMailValues(existing)
	env := make(map[string]string, len(d.Env)+len(values))
	maps.Copy(env, d.Env)
	maps.Copy(env, values)
	d.Env = env
	d.SecretEnv = slices.DeleteFunc(slices.Clone(d.SecretEnv), func(r store.SecretEnvRef) bool { _, ok := values[r.Name]; return ok })
	d.DatabaseEnv, d.VaultEnv = maps.Clone(d.DatabaseEnv), maps.Clone(d.VaultEnv)
	for name := range values {
		delete(d.DatabaseEnv, name)
		delete(d.VaultEnv, name)
	}
}

// previewSharedEnv is what the preview's containers inherit: organization, project and preview environment
// variables. Secret values are not read, their names are listed with an empty value.
func (rt *Router) previewSharedEnv(ctx context.Context, appName, projectID string) (map[string]string, error) {
	out := map[string]string{}
	add := func(vars map[string]string, secretKeys []string) {
		for _, k := range secretKeys {
			out[k] = ""
		}
		maps.Copy(out, vars)
	}
	if projectID != "" {
		project, err := rt.projects.GetProject(ctx, projectID)
		if err != nil && !errors.Is(err, store.ErrProjectNotFound) {
			return nil, fmt.Errorf("load project: %w", err)
		}
		if err == nil && project.OrgID != "" {
			vars, verr := rt.organizations.ListOrganizationEnvVars(ctx, project.OrgID)
			keys, kerr := rt.organizations.ListOrganizationSecretEnvKeys(ctx, project.OrgID)
			if err := errors.Join(verr, kerr); err != nil {
				return nil, fmt.Errorf("read organization variables: %w", err)
			}
			add(vars, keys)
		}
		vars, verr := rt.projects.ListProjectEnvVars(ctx, projectID)
		keys, kerr := rt.projects.ListProjectSecretEnvKeys(ctx, projectID)
		if err := errors.Join(verr, kerr); err != nil {
			return nil, fmt.Errorf("read project variables: %w", err)
		}
		add(vars, keys)
	}
	_, environmentID, err := rt.ensurePreviewEnvironmentTier(ctx, appName)
	if err != nil {
		return nil, err
	}
	vars, verr := rt.environments.ListEnvironmentEnvVars(ctx, environmentID)
	keys, kerr := rt.environments.ListEnvironmentSecretEnvKeys(ctx, environmentID)
	if err := errors.Join(verr, kerr); err != nil {
		return nil, fmt.Errorf("read environment variables: %w", err)
	}
	add(vars, keys)
	return out, nil
}

// previewMailCatch is set when the app catches preview mail; shared are the inherited variables.
type previewMailCatch struct{ shared map[string]string }

// previewMailFor fails closed: a deploy that cannot tell what to replace must not start.
func (rt *Router) previewMailFor(ctx context.Context, appName, projectID string) (*previewMailCatch, error) {
	on, err := rt.previewMailOn(ctx, appName)
	if err != nil || !on {
		return nil, err
	}
	shared, err := rt.previewSharedEnv(ctx, appName, projectID)
	if err != nil {
		return nil, fmt.Errorf("catch preview mail: %w", err)
	}
	return &previewMailCatch{shared: shared}, nil
}

// previewMailOn fails closed: a deploy that cannot tell whether mail is caught must not start.
func (rt *Router) previewMailOn(ctx context.Context, appName string) (bool, error) {
	s, err := rt.previewEnvironments.GetPreviewAppSettings(ctx, appName)
	if err != nil {
		return false, fmt.Errorf("read the mail catch setting of %q: %w", appName, err)
	}
	return s.CatchMail, nil
}

func isPreviewMail(s store.DesiredService) bool { return s.Labels[previewMailLabel] != "" }

func withoutPreviewMail(services []store.DesiredService) []store.DesiredService {
	return slices.DeleteFunc(services, isPreviewMail)
}

func previewMailHost(domain string) string {
	label, rest, ok := strings.Cut(domain, ".")
	if !ok {
		return ""
	}
	label = "mail-" + label
	if len(label) > maxDNSLabel {
		label = strings.TrimRight(label[:maxDNSLabel], "-")
	}
	return label + "." + rest
}

// ensurePreviewMail brings the preview's mail catcher in line with the app's switch and returns status notes.
func (rt *Router) ensurePreviewMail(ctx context.Context, appName, previewName, domain string, s store.PreviewAppSettings) []string {
	name := previewName + "-" + previewMailKey
	existing, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
		if !s.CatchMail {
			rt.logger.Warn("api: preview mail catcher: check failed", slog.String("error", err.Error()), slog.String("service", name))
			return nil
		}
		return rt.previewMailProblem(name, "check the mail catcher", err)
	}
	found := err == nil
	if !s.CatchMail {
		// s can be the fallback default after a read error, which must not delete caught mail.
		if on, rerr := rt.previewMailOn(ctx, appName); rerr != nil || on {
			return nil
		}
		if found && isPreviewMail(*existing) {
			if rmErr := rt.removePreviewMail(ctx, *existing); rmErr != nil {
				return rt.previewMailProblem(name, "remove the mail catcher", rmErr)
			}
		}
		return nil
	}
	if found && !isPreviewMail(*existing) {
		return []string{"the mail catcher was not added: " + name + " is already a service, so mail from this preview is not shown"}
	}

	all, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return rt.previewMailProblem(name, "list preview services", err)
	}
	members := slices.DeleteFunc(all, func(m store.DesiredService) bool {
		return isPreviewMail(m) || (m.AppID != previewName && m.Name != previewName)
	})
	if len(members) == 0 {
		return nil
	}

	var notes []string
	mailDomain := previewMailHost(domain)
	if found {
		for _, old := range existing.Domains {
			if old != mailDomain {
				rt.dropPreviewMailDomain(ctx, name, old)
			}
		}
	}

	// The claim comes first because a gate row needs an owner; until then the ingress route guard holds the host.
	mail := rt.previewMailService(ctx, previewName, name, mailDomain)
	claimCtx := store.WithPlatformHosts(store.WithDomainClaimCaller(ctx, func() bool { return false }, ""), rt.platformHostSet)
	err = rt.savePreviewMail(claimCtx, mail)
	var taken *store.ErrDomainTaken
	if errors.As(err, &taken) {
		notes = append(notes, "the mail inbox has no public address: "+mailDomain+" is already in use")
		mail.Domains, mailDomain = nil, ""
		err = rt.savePreviewMail(claimCtx, mail)
	}
	if err != nil {
		return append(notes, rt.previewMailProblem(name, "save the mail catcher", err)...)
	}
	if mailDomain != "" {
		gate := store.PreviewAppSettings{GateBasicAuth: true, GateUsername: s.GateUsername}
		if gate.GateUsername == "" {
			gate.GateUsername = store.DefaultPreviewGateUsername
		}
		// The inbox is gated even when the preview is not: it can hold copied customer data.
		if _, gateErr := rt.secureReachablePreview(ctx, appName, mailDomain, gate); gateErr != nil {
			notes = append(notes, "the mail inbox has no public address: its password gate could not be applied")
			mail.Domains, mailDomain = nil, ""
			if err := rt.savePreviewMail(claimCtx, mail); err != nil {
				return append(notes, rt.previewMailProblem(name, "withdraw the ungated inbox address", err)...)
			}
		}
	}
	if err := rt.placePreviewMail(ctx, previewName, name, members[0]); err != nil {
		return append(notes, rt.previewMailProblem(name, "place the mail catcher", err)...)
	}
	if mailDomain != "" {
		if res := rt.previewDNS(ctx, name, mailDomain); res.DNS == dnsResultError {
			notes = append(notes, "the DNS record of the mail inbox could not be created: "+res.Message)
		}
	}
	if !found {
		// A container started before the catcher existed may sit outside its network.
		for _, m := range members {
			if err := rt.apps.RestartService(ctx, m.Name); err != nil {
				notes = append(notes, rt.previewMailProblem(m.Name, "restart for the mail catcher", err)...)
			}
		}
	}

	switch {
	case mailDomain != "":
		notes = append(notes, "mail is caught, inbox at "+rt.previewURLFor(ctx, mailDomain)+" with the preview password")
	case domain == "":
		notes = append(notes, "mail is caught, set a preview domain to open the inbox")
	default:
		notes = append(notes, "mail is caught")
	}
	return append(notes, rt.previewMailWarnings(ctx, appName, members)...)
}

func (rt *Router) previewMailService(ctx context.Context, previewName, name, domain string) store.DesiredService {
	return store.DesiredService{
		Name: name, AppID: previewName, Image: previewMailImage, Port: previewMailUIPort,
		BindAddress: store.DefaultBindAddress, Domains: domainSlice(domain),
		Env: map[string]string{
			"MP_MAX_MESSAGES":             strconv.Itoa(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyPreviewMailMaxMessages)),
			"MP_SMTP_AUTH_ACCEPT_ANY":     "1",
			"MP_SMTP_AUTH_ALLOW_INSECURE": "1",
			"MP_DISABLE_VERSION_CHECK":    "1",
		},
		Resources: &store.ServiceResources{
			MemoryBytes: int64(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyPreviewMailMemoryMiB)) * bytesPerMiB,
			NanoCPUs:    int64(previewMailNanoCPUs),
		},
		Labels: map[string]string{previewMailLabel: "true", spec.NoSharedEnvLabel: "true"},
	}
}

// savePreviewMail writes the catcher as built: every field it sets is the platform's, so only the revision is taken over.
func (rt *Router) savePreviewMail(ctx context.Context, mail store.DesiredService) error {
	_, err := store.SaveRebased(ctx, mail, rt.apps.GetDesiredService, rt.apps.SaveDesiredService, func(fresh store.DesiredService) store.DesiredService {
		next := mail
		next.Rev = fresh.Rev
		return next
	})
	return err
}

// placePreviewMail puts the catcher in the preview's app, so it shares the network and is torn down with it.
func (rt *Router) placePreviewMail(ctx context.Context, previewName, name string, like store.DesiredService) error {
	if _, err := rt.ensureAppLinked(ctx, previewName, name); err != nil {
		return err
	}
	if like.NodeID != "" {
		if err := rt.apps.UpdateServiceNode(ctx, name, like.NodeID); err != nil {
			return fmt.Errorf("set node: %w", err)
		}
	}
	if like.ProjectID != "" {
		if err := rt.apps.UpdateServiceProject(ctx, name, like.ProjectID); err != nil {
			return fmt.Errorf("set project: %w", err)
		}
	}
	return nil
}

func (rt *Router) previewMailProblem(name, what string, err error) []string {
	rt.logger.Error("api: preview mail catcher failed", slog.String("step", what), slog.String("error", err.Error()), slog.String("service", name))
	return []string{"the mail catcher failed: could not " + what}
}

func (rt *Router) dropPreviewMailDomain(ctx context.Context, name, domain string) []string {
	left := rt.removePreviewDNS(ctx, store.PreviewEnvironment{PreviewAppID: name, Domain: domain})
	return append(left, rt.removePreviewGates(ctx, []string{domain})...)
}

// removePreviewMail deletes the catcher and, with its container, every caught message.
func (rt *Router) removePreviewMail(ctx context.Context, mail store.DesiredService) error {
	for _, d := range mail.Domains {
		if left := rt.dropPreviewMailDomain(ctx, mail.Name, d); len(left) > 0 {
			return fmt.Errorf("release the host %q", d)
		}
	}
	if err := rt.apps.DeleteDesiredService(ctx, mail.Name); err != nil && !errors.Is(err, store.ErrServiceNotFound) {
		return fmt.Errorf("delete service: %w", err)
	}
	rt.teardownServiceContainers(mail.Name, mail.NodeID)
	return nil
}

// previewMailDomains are the inbox hosts, which stay gated when the app's preview gate is turned off.
func (rt *Router) previewMailDomains(ctx context.Context) (map[string]bool, error) {
	all, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}
	out := map[string]bool{}
	for _, s := range all {
		if isPreviewMail(s) {
			for _, d := range s.Domains {
				out[d] = true
			}
		}
	}
	return out, nil
}

var previewMailProviders = []string{"SENDGRID", "RESEND", "POSTMARK", "MAILGUN", "BREVO", "SENDINBLUE", "SPARKPOST", "MAILJET", "MANDRILL", "MAILERSEND", "SMTP2GO", "ZEPTOMAIL", "LOOPS", "PLUNK"}

func isMailProviderKey(name string) bool {
	n := strings.ToUpper(name)
	if strings.HasPrefix(n, "SES_") || strings.Contains(n, "AWS_SES_") {
		return true
	}
	if !strings.Contains(n, "KEY") && !strings.Contains(n, "TOKEN") && !strings.Contains(n, "SECRET") {
		return false
	}
	return slices.ContainsFunc(previewMailProviders, func(p string) bool { return strings.Contains(n, p) })
}

// previewMailWarnings names, never with values, the settings through which mail can still leave.
func (rt *Router) previewMailWarnings(ctx context.Context, appName string, members []store.DesiredService) []string {
	existing := map[string]string{}
	shared, err := rt.previewSharedEnv(ctx, appName, members[0].ProjectID)
	if err != nil {
		rt.logger.Warn("api: preview mail catcher: read shared env failed", slog.String("error", err.Error()))
	}
	maps.Copy(existing, shared)
	for _, m := range members {
		maps.Copy(existing, m.Env)
		for _, ref := range m.SecretEnv {
			existing[ref.Name] = ""
		}
	}
	var notes []string
	var keys []string
	for name := range existing {
		if isMailProviderKey(name) {
			keys = append(keys, name)
		}
	}
	if len(keys) > 0 {
		slices.Sort(keys)
		notes = append(notes, "warning: mail sent through a provider's HTTP API is not caught, this preview has "+strings.Join(keys, ", "))
	}
	if names := previewMailUncaught(existing); len(names) > 0 {
		notes = append(notes, "warning: not caught, check where these point: "+strings.Join(names, ", "))
	}
	return notes
}
