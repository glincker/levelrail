package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/compose"
)

const templateLoginNote = "Likely login values, chosen by name. They may have been changed since install."

// generatedLoginKey matches the dashboard's template app test, minus SERVICE_FQDN_, which is an address.
var generatedLoginKey = regexp.MustCompile(`^SERVICE_(PASSWORD|USER)_`)

type templateLoginValue struct {
	Service string `json:"service"`
	Key     string `json:"key"`
	Value   string `json:"value,omitempty"`
}

type templateLoginResult struct {
	App         string               `json:"app"`
	TemplateID  string               `json:"template_id,omitempty"`
	Address     string               `json:"address,omitempty"`
	DomainSet   bool                 `json:"domain_set"`
	Health      string               `json:"health,omitempty"`
	Login       []templateLoginValue `json:"login"`
	Note        string               `json:"note,omitempty"`
	SetupNotes  string               `json:"setup_notes,omitempty"`
	RevealError string               `json:"reveal_error,omitempty"`
	// Setup is what the template records about its first sign-in; empty when it records nothing.
	Setup *templateSetupState `json:"setup,omitempty"`

	entry  apiclient.AppResource
	detail apiclient.ServiceTemplateDetail
}

func runTemplatesLogin(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 4a02eb3bc259
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "templates login", "print the result as JSON to stdout and nothing else", stderr)
	var reveal, release bool
	var only string
	fs.BoolVar(&reveal, "reveal", false, "show the generated login values; asks for your password (and authenticator code) interactively")
	fs.StringVar(&only, "key", "", "only this login name (KEY or SERVICE/KEY); two-factor accounts reveal one per run")
	fs.BoolVar(&release, "release", false, "the setup is done: open the app to visitors")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s templates login <app> [--reveal] [--key NAME] [--release] [flags]\n\nPrints the address, health, setup notes and the names of the generated\nlogin values of an app installed from a template. --reveal shows those\nvalues under the same rules as \"apps env get --reveal\"; every reveal is\naudited.\n\nIt also says whether the app is still closed for setup or sends mail.\n--release opens an app that its install kept behind this installation's\nsign-in. Do it after you created the first administrator account or changed\nthe default login.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "templates login", "app name")
	if !ok {
		return exitUsage
	}
	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	res, err := loadTemplateLogin(ctx, client, prog, name, stderr)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if release {
		if _, err := client.ReleaseSetupHold(ctx, res.entry.Name); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("open %q to visitors: %w", res.entry.Name, err))
		}
	}
	res.Setup = describeTemplateSetup(ctx, client, res)
	if only != "" {
		res.Login = slices.DeleteFunc(res.Login, func(v templateLoginValue) bool {
			return v.Key != only && v.Service+"/"+v.Key != only
		})
		if len(res.Login) == 0 {
			return reportError(stdout, stderr, jsonOut, newValidationError("app %q has no generated login named %q", name, only))
		}
	}

	var revealErr error
	if reveal && len(res.Login) > 0 {
		var skipped []string
		skipped, revealErr = revealTemplateLogin(ctx, client, stderr, res.Login)
		if revealErr != nil {
			res.RevealError = sanitizeServerText(revealErr.Error())
		}
		if len(skipped) > 0 {
			_, _ = fmt.Fprintf(stderr, "each authenticator code works once, so one value was shown. For the others, wait for a new code and run: %s templates login %s --reveal --key NAME (%s)\n", prog, sanitizeServerText(res.App), strings.Join(skipped, ", "))
		}
	}

	code := writeScheduledTaskResult(stdout, stderr, of, res, func() {
		if release {
			_, _ = fmt.Fprintf(stdout, "%s is open to visitors now.\n", sanitizeServerText(res.entry.Name))
		}
		printTemplateLogin(stdout, prog, res, reveal)
	})
	if revealErr != nil {
		// The result is already on stdout, so the refusal must not add a second JSON document.
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, res.RevealError)
		return exitCodeForError(revealErr)
	}
	return code
}

// loadTemplateLogin reads the address and login names; it never reads a secret value.
func loadTemplateLogin(ctx context.Context, client *apiclient.Client, prog, name string, stderr io.Writer) (templateLoginResult, error) {
	res := templateLoginResult{App: name, Login: []templateLoginValue{}}
	stack, err := client.GetComposeStack(ctx, name)
	var apiErr *apiclient.APIError
	if err != nil && (!errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound) {
		return res, fmt.Errorf("get app %q: %w", name, err)
	}
	var apps []apiclient.AppResource
	keyOf := map[string]string{}
	if err != nil {
		app, aerr := client.GetApp(ctx, name)
		if aerr != nil {
			return res, fmt.Errorf("get app %q: %w", name, aerr)
		}
		if app.ManagedByStack != "" {
			if stack, err = client.GetComposeStack(ctx, app.ManagedByStack); err != nil {
				return res, fmt.Errorf("get app %q: %w", app.ManagedByStack, err)
			}
			res.App = app.ManagedByStack
		} else {
			apps = []apiclient.AppResource{app}
			res.TemplateID = app.TemplateID
		}
	}
	if len(apps) == 0 {
		res.TemplateID, res.Health = stack.TemplateID, stack.Phase
		for _, s := range stack.Services {
			app, aerr := client.GetApp(ctx, s.Name)
			if aerr != nil {
				return res, fmt.Errorf("get service %q: %w", s.Name, aerr)
			}
			apps = append(apps, app)
			keyOf[app.Name] = s.Key
			if res.TemplateID == "" {
				res.TemplateID = app.TemplateID
			}
		}
	}

	hasGenerated := slices.ContainsFunc(apps, func(a apiclient.AppResource) bool {
		return slices.ContainsFunc(a.SecretEnv, generatedLoginKey.MatchString)
	})
	if res.TemplateID == "" && !hasGenerated {
		return res, newValidationError("no template is recorded for app %q; see its variables with \"%s apps env list %s\"", name, prog, name)
	}

	var fromTemplate map[string]map[string]bool
	if res.TemplateID != "" {
		detail, derr := client.GetServiceTemplate(ctx, res.TemplateID)
		if derr == nil {
			res.SetupNotes, res.detail = detail.Description, detail
			fromTemplate, derr = templateLoginKeys(detail.Compose)
		}
		if derr != nil {
			_, _ = fmt.Fprintf(stderr, "warning: could not read template %q, so some login names may be missing: %s\n", sanitizeServerText(res.TemplateID), sanitizeServerText(derr.Error()))
		}
	}

	stacked := len(keyOf) > 0
	front := addressServices(apps, stacked)
	if len(front) > 0 {
		primary := front[0]
		if len(primary.Domains) > 0 {
			res.Address, res.DomainSet = domainURLBuilder(ctx, client)(primary.Domains[0]), true
		} else {
			res.Address = primary.FallbackURL
		}
	} else if stacked {
		// Without an address, a service with no port is a database or a worker, never a sign-in.
		front = slices.DeleteFunc(slices.Clone(apps), func(a apiclient.AppResource) bool { return a.Port == 0 })
	} else {
		front = apps
	}
	if res.Health == "" && len(front) > 0 && front[0].Status != nil {
		res.Health = front[0].Status.Label
	}

	res.entry = templateEntryApp(res.detail.Access, apps, front, keyOf)
	for _, a := range front {
		want := fromTemplate[keyOf[a.Name]]
		if !stacked {
			want = map[string]bool{}
			for _, keys := range fromTemplate {
				for k := range keys {
					want[k] = true
				}
			}
		}
		keys := slices.Clone(a.SecretEnv)
		sort.Strings(keys)
		for _, k := range keys {
			if want[k] || literalLoginKey(k) || (a.Name == res.entry.Name && recordedLoginKey(res.detail.Access, k)) {
				res.Login = append(res.Login, templateLoginValue{Service: a.Name, Key: k})
			}
		}
	}
	if len(res.Login) > 0 {
		res.Note = templateLoginNote
	}
	return res, nil
}

// addressServices are the services a user opens: those with a domain, else those with an automatic URL.
// The server gives portless services a URL too, so in a stack only a service with a port counts.
func addressServices(apps []apiclient.AppResource, stacked bool) []apiclient.AppResource {
	var withDomain, withURL []apiclient.AppResource
	for _, a := range apps {
		switch {
		case len(a.Domains) > 0:
			withDomain = append(withDomain, a)
		case a.FallbackURL != "" && (!stacked || a.Port != 0):
			withURL = append(withURL, a)
		}
	}
	if len(withDomain) > 0 {
		return withDomain
	}
	return withURL
}

// templateLoginKeys maps each compose service to the variables that hold a generated login.
// A value shared between services is internal wiring (a database password), unless it is an admin one.
func templateLoginKeys(body string) (map[string]map[string]bool, error) {
	var file struct {
		Services map[string]struct {
			Environment compose.Environment `yaml:"environment"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(body), &file); err != nil {
		return nil, fmt.Errorf("parse template compose: %w", err)
	}
	type use struct{ service, key, token, kind string }
	var uses []use
	users := map[string]map[string]bool{}
	for svc, s := range file.Services {
		for key, value := range s.Environment {
			if value == "" && strings.HasPrefix(key, "SERVICE_") {
				value = "$" + key
			}
			for _, v := range compose.FindMagicVars(value) {
				if v.Kind != "PASSWORD" && v.Kind != "USER" {
					continue
				}
				token := v.Kind + "_" + v.Key
				if users[token] == nil {
					users[token] = map[string]bool{}
				}
				users[token][svc] = true
				// A URL or other composite value is wiring, not something to type in.
				if value == v.Token {
					uses = append(uses, use{svc, key, token, v.Kind})
				}
			}
		}
	}
	out := map[string]map[string]bool{}
	for _, u := range uses {
		if !looksLikeLogin(u.key, u.kind) || (len(users[u.token]) > 1 && !strings.Contains(u.token, "ADMIN")) {
			continue
		}
		if out[u.service] == nil {
			out[u.service] = map[string]bool{}
		}
		out[u.service][u.key] = true
	}
	return out, nil
}

// looksLikeLogin drops root accounts and the signing, mail and encryption values templates also generate as passwords.
func looksLikeLogin(key, kind string) bool {
	k := strings.ToUpper(key)
	for _, internal := range []string{"SESSION", "ENCRYPT", "PASSPHRASE", "JWT", "SMTP", "SALT"} {
		if strings.Contains(k, internal) {
			return false
		}
	}
	// MinIO names its own web login "root"; every other root here is a database's.
	if strings.Contains(k, "ROOT") && !strings.Contains(k, "MINIO") {
		return false
	}
	admin := strings.Contains(k, "ADMIN")
	if kind == "USER" {
		return true
	}
	if strings.HasSuffix(k, "_SECRET") && !admin {
		return false
	}
	return admin || strings.Contains(k, "PASS") || strings.Contains(k, "PWD")
}

// literalLoginKey covers apps whose variables are named SERVICE_USER_ or SERVICE_PASSWORD_ themselves.
func literalLoginKey(key string) bool {
	m := generatedLoginKey.FindStringSubmatch(key)
	return m != nil && looksLikeLogin(key, m[1])
}

// revealTemplateLogin fills values in place with one password prompt. It returns the names it
// could not show because the server accepts an authenticator code only once.
func revealTemplateLogin(ctx context.Context, client *apiclient.Client, stderr io.Writer, login []templateLoginValue) ([]string, error) {
	var proof *apiclient.StepUpProof
	first, err := withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.RevealResult, error) {
		proof = p
		return client.RevealSecret(ctx, login[0].Service, login[0].Key, p)
	})
	if err != nil {
		return nil, fmt.Errorf("reveal %s: %w", login[0].Key, err)
	}
	login[0].Value = first.Value
	var skipped []string
	for i := 1; i < len(login); i++ {
		if proof.Code != "" {
			skipped = append(skipped, sanitizeServerText(login[i].Service+"/"+login[i].Key))
			continue
		}
		r, rerr := client.RevealSecret(ctx, login[i].Service, login[i].Key, proof)
		if rerr != nil {
			return nil, fmt.Errorf("reveal %s: %w", login[i].Key, rerr)
		}
		login[i].Value = r.Value
	}
	return skipped, nil
}

func printTemplateLogin(out io.Writer, prog string, res templateLoginResult, reveal bool) {
	app := sanitizeServerText(res.App)
	switch {
	case res.DomainSet:
		_, _ = fmt.Fprintf(out, "address: %s\n", sanitizeServerText(res.Address))
	case res.Address != "":
		_, _ = fmt.Fprintf(out, "address: %s (no domain set)\n", sanitizeServerText(res.Address))
	default:
		_, _ = fmt.Fprintln(out, "address: none, no domain set")
	}
	if res.Health != "" {
		_, _ = fmt.Fprintf(out, "health:  %s\n", sanitizeServerText(res.Health))
	}
	if len(res.Login) == 0 && res.Setup != nil && res.Setup.Access != nil {
		_, _ = fmt.Fprintln(out, "login:   no generated login")
	} else if len(res.Login) == 0 {
		_, _ = fmt.Fprintln(out, "login:   no generated login found. The app may create the first account in the browser, see the setup notes.")
	} else {
		_, _ = fmt.Fprintln(out, "login:")
		hidden := false
		for _, v := range res.Login {
			value := "(hidden)"
			if v.Value != "" {
				value = sanitizeServerText(v.Value)
			} else {
				hidden = true
			}
			_, _ = fmt.Fprintf(out, "  %s/%s  %s\n", sanitizeServerText(v.Service), sanitizeServerText(v.Key), value)
		}
		if hidden && !reveal {
			_, _ = fmt.Fprintf(out, "show the values: %s templates login %s --reveal\n", prog, app)
		}
		_, _ = fmt.Fprintln(out, res.Note)
	}
	printTemplateSetupState(out, prog, res)
	if res.SetupNotes != "" {
		_, _ = fmt.Fprintln(out, "setup notes:")
		for _, line := range strings.Split(res.SetupNotes, "\n") {
			_, _ = fmt.Fprintf(out, "  %s\n", sanitizeServerText(line))
		}
	}
}
