package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const fromRunReadLimit = 1 << 20

// fromRunHardFlags are docker run flags whose warning text means the line asked for
// host level power; creating is refused for them and no flag overrides that.
var fromRunHardFlags = []string{"--privileged", "--cap-add", "--device", "--pid", "--ipc", "--uts", "--userns", "--cgroupns", "--security-opt", "--network host"}

// fromRunHardYAML are compose keys that must never reach a create from this command.
var fromRunHardYAML = []string{"privileged:", "cap_add:", "devices:", "network_mode: host", "pid: host", "ipc: host", "docker.sock"}

// fromRunOutput is the --json shape: the plan, why creating was refused, and what was created.
type fromRunOutput struct {
	Plan    apiclient.ImportPlan `json:"plan"`
	Blocked []string             `json:"blocked,omitempty"`
	Hard    []string             `json:"refused,omitempty"`
	Created string               `json:"created,omitempty"`
}

// fromRunBlocks splits what stops a create into overridable blockers and hard refusals.
func fromRunBlocks(p apiclient.ImportPlan) (soft, hard []string) {
	// ref: 0f3016659f01
	for _, w := range p.Warnings {
		switch {
		case w.Code == "docker_socket":
			hard = append(hard, "docker socket mount")
		case w.Code == "unsupported_flag" && fromRunHardFlagged(w.Message):
			hard = append(hard, w.Message)
		case w.Code == "unsupported_flag":
			soft = append(soft, w.Message)
		}
	}
	for _, s := range p.Services {
		for _, v := range s.Volumes {
			if v.HostPath != "" || v.NeedsApproval {
				hard = append(hard, "host mount "+v.HostPath)
			}
		}
	}
	for _, key := range fromRunHardYAML {
		if strings.Contains(p.ComposeYAML, key) {
			hard = append(hard, "compose key "+strings.TrimSuffix(key, ":"))
		}
	}
	for _, f := range p.Report {
		if f.Severity == "blocker" {
			soft = append(soft, f.Path+": "+f.Reason)
		}
	}
	for _, c := range p.Conflicts {
		soft = append(soft, "name conflict: "+c.Kind+" "+c.Name)
	}
	for _, u := range p.Unsupported {
		soft = append(soft, "not carried over: "+u.Feature)
	}
	return soft, hard
}

func fromRunHardFlagged(msg string) bool {
	for _, f := range fromRunHardFlags {
		if strings.Contains(msg, f) {
			return true
		}
	}
	return false
}

// readFromRunInput takes the line from the arguments, a file, or stdin for "-".
func readFromRunInput(file string, args []string, stdin io.Reader) (string, error) {
	if file == "" && len(args) == 0 {
		return "", newValidationError("pass a docker run line or compose snippet as an argument, --file PATH, or --file -")
	}
	if file == "" {
		return strings.Join(args, " "), nil
	}
	r := stdin
	if file != "-" {
		f, err := os.Open(file) //nolint:gosec // the operator names the file to read
		if err != nil {
			return "", fmt.Errorf("read %s: %w", file, err)
		}
		defer func() { _ = f.Close() }()
		r = f
	}
	b, err := io.ReadAll(io.LimitReader(r, fromRunReadLimit+1))
	if err != nil {
		return "", fmt.Errorf("read input: %w", err)
	}
	if len(b) > fromRunReadLimit {
		return "", newValidationError("input is larger than %d bytes", fromRunReadLimit)
	}
	return string(b), nil
}

func parseFromRunEnv(pairs []string) (map[string]string, error) {
	if len(pairs) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(pairs))
	for _, p := range pairs {
		k, v, ok := strings.Cut(p, "=")
		if !ok || k == "" {
			return nil, newValidationError("--env wants KEY=VALUE, got %q", p)
		}
		out[k] = v
	}
	return out, nil
}

// fromRunApp turns an image plan into the create request the dashboard sends.
func fromRunApp(name string, p apiclient.ImportPlan, port int, env map[string]string) (apiclient.AppResource, error) {
	if len(p.Services) == 0 {
		return apiclient.AppResource{}, newValidationError("the plan has no service to create")
	}
	svc := p.Services[0]
	app := apiclient.AppResource{Name: name, Image: svc.Image, Port: svc.Port, PublishedPorts: svc.PublishedPorts}
	if svc.HostPort > 0 {
		app.HostPort = &svc.HostPort
	}
	if port > 0 {
		app.Port = port
	}
	if svc.HealthPath != "" {
		app.Health = &apiclient.ServiceHealth{Readiness: &apiclient.ServiceProbe{Path: svc.HealthPath}}
	}
	known := map[string]bool{}
	plain := map[string]string{}
	secrets := map[string]string{}
	for _, e := range svc.Env {
		known[e.Key] = true
		v := e.Value
		if o, ok := env[e.Key]; ok {
			v = o
		}
		switch {
		case v == "":
		case e.Secret:
			secrets[e.Key] = v
		default:
			plain[e.Key] = v
		}
	}
	for k, v := range env {
		if !known[k] && v != "" {
			plain[k] = v
		}
	}
	if len(plain) > 0 {
		app.Env = plain
	}
	if len(secrets) > 0 {
		for k := range secrets {
			app.SecretEnv = append(app.SecretEnv, k)
		}
		sort.Strings(app.SecretEnv)
		app.Secrets = secrets
	}
	return app, nil
}

func printFromRunPlan(out io.Writer, p apiclient.ImportPlan, soft, hard []string) {
	_, _ = fmt.Fprintf(out, "source: %s  name: %s  deploy: %s\n", p.Source, safeTerminalText(p.SuggestedName), p.Deploy)
	if len(p.Services) > 0 {
		_, _ = fmt.Fprintln(out, "SERVICE\tIMAGE\tPORT\tVOLUMES\tENV")
		for _, s := range p.Services {
			vols := make([]string, 0, len(s.Volumes))
			for _, v := range s.Volumes {
				src := v.Name
				if v.HostPath != "" {
					src = v.HostPath
				}
				vols = append(vols, src+":"+v.ContainerPath)
			}
			keys := make([]string, 0, len(s.Env))
			for _, e := range s.Env {
				keys = append(keys, e.Key)
			}
			_, _ = fmt.Fprintf(out, "%s\t%s\t%s\t%s\t%s\n", safeTerminalText(s.Name), safeTerminalText(s.Image), portText(s.Port), strings.Join(vols, ","), strings.Join(keys, ","))
		}
	}
	for _, w := range p.Warnings {
		_, _ = fmt.Fprintf(out, "warning [%s]: %s\n", w.Code, safeTerminalText(w.Message))
	}
	if len(p.MissingRequiredEnv) > 0 {
		_, _ = fmt.Fprintf(out, "missing required env: %s (pass --env KEY=VALUE)\n", strings.Join(p.MissingRequiredEnv, ", "))
	}
	printImportReport(out, p.Report)
	printImportStack(out, p)
	for _, h := range hard {
		_, _ = fmt.Fprintf(out, "refused: %s\n", safeTerminalText(h))
	}
	for _, s := range soft {
		_, _ = fmt.Fprintf(out, "blocking: %s\n", safeTerminalText(s))
	}
}

func portText(p int) string {
	if p == 0 {
		return "-"
	}
	return strconv.Itoa(p)
}

// runAppsFromRun previews a docker run line or compose snippet and, with --create, creates the app.
func runAppsFromRun(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	const label = "apps from-run"
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, label, "print the plan as JSON to stdout and nothing else", stderr)
	var file, name string
	var port int
	var create, yes, allow bool
	var envPairs stringListFlag
	fs.StringVar(&file, "file", "", "read the docker run line or compose snippet from this file, - for stdin")
	fs.StringVar(&name, "name", "", "app name (default: the suggested name)")
	fs.IntVar(&port, "port", 0, "override the detected container port")
	fs.Var(&envPairs, "env", "KEY=VALUE for a variable the plan needs, repeatable")
	fs.BoolVar(&create, "create", false, "create the app from the plan (default is preview only)")
	fs.BoolVar(&yes, "yes", false, "create without asking")
	fs.BoolVar(&allow, "allow-warnings", false, "create even when the plan has blocking warnings; host mounts, docker socket, privileged, capabilities, devices and host namespaces are always refused")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s [TEXT] [--file F|-] [--name N] [--port P] [--env K=V] [--create [--yes] [--allow-warnings]] [flags]\n\nFlags:\n", prog, label)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	text, err := readFromRunInput(file, fs.Args(), stdin)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	env, err := parseFromRunEnv(envPairs)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	plan, err := client.PlanImport(ctx, apiclient.ImportPlanRequest{Text: text, Name: name, Port: port, Env: env})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("plan import: %w", err))
	}
	soft, hard := fromRunBlocks(plan)
	res := fromRunOutput{Plan: plan, Blocked: soft, Hard: hard}

	if create {
		created, cerr := createFromRunPlan(ctx, client, text, plan, name, port, env, soft, hard, allow, yes, stderr)
		if cerr != nil {
			if of.Format != outputJSON && !jsonOut {
				printFromRunPlan(stdout, plan, soft, hard)
			}
			return reportError(stdout, stderr, jsonOut, cerr)
		}
		res.Created = created
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		printFromRunPlan(stdout, plan, soft, hard)
		if res.Created != "" {
			_, _ = fmt.Fprintf(stdout, "created app %s\n", res.Created)
		} else if !create {
			_, _ = fmt.Fprintf(stdout, "preview only, nothing created. Add --create to create the app.\n")
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// createFromRunPlan gates, confirms, then re-plans with the env values like the dashboard before the same create or compose call.
func createFromRunPlan(ctx context.Context, client *Client, text string, plan apiclient.ImportPlan, name string, port int, env map[string]string, soft, hard []string, allow, yes bool, stderr io.Writer) (string, error) {
	if len(hard) > 0 {
		return "", newValidationError("refusing to create: the plan asks for host level access (%s)", strings.Join(hard, "; "))
	}
	if len(plan.MissingRequiredEnv) > 0 {
		return "", newValidationError("refusing to create: missing required env %s, pass --env KEY=VALUE", strings.Join(plan.MissingRequiredEnv, ", "))
	}
	if len(soft) > 0 && !allow {
		return "", newValidationError("refusing to create: the plan has blocking warnings, review them or pass --allow-warnings")
	}
	if plan.Deploy != "app" && plan.Deploy != "compose" {
		return "", newValidationError("this input cannot be created from here (deploy kind %q); use apps create", plan.Deploy)
	}
	target := name
	if target == "" {
		target = plan.SuggestedName
	}
	if err := confirmAction(stdinSource, stderr, "create app "+target, yes, "--yes"); err != nil {
		return "", err
	}
	if plan.Deploy == "compose" {
		final, err := client.PlanImport(ctx, apiclient.ImportPlanRequest{Text: text, Name: target, Env: env})
		if err != nil {
			return "", fmt.Errorf("plan import: %w", err)
		}
		if _, h := fromRunBlocks(final); len(h) > 0 {
			return "", newValidationError("refusing to create: the plan asks for host level access (%s)", strings.Join(h, "; "))
		}
		if _, err := client.DeployCompose(ctx, target, []byte(final.ComposeYAML)); err != nil {
			return "", fmt.Errorf("deploy compose to app %q: %w", target, err)
		}
		return target, nil
	}
	app, err := fromRunApp(target, plan, port, env)
	if err != nil {
		return "", err
	}
	if _, err := client.CreateApp(ctx, app); err != nil {
		return "", fmt.Errorf("create app %q: %w", target, err)
	}
	return target, nil
}
