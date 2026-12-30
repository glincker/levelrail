package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/kit/stackdetect"
)

// upResult is the --json shape and the data behind the final summary.
type upResult struct {
	App       string   `json:"app"`
	Created   bool     `json:"created"`
	Framework string   `json:"framework,omitempty"`
	Build     string   `json:"build,omitempty"`
	Port      int      `json:"port,omitempty"`
	Databases []string `json:"databases,omitempty"`
	Domain    string   `json:"domain,omitempty"`
	URL       string   `json:"url,omitempty"`
	Plan      []string `json:"plan,omitempty"`
	DryRun    bool     `json:"dry_run,omitempty"`
	RepoNote  string   `json:"repo_note,omitempty"`
	DeployID  string   `json:"deploy_id,omitempty"`
	Status    string   `json:"status,omitempty"`
	// Certificate is issued, pending or failed for the primary domain; empty when unknown.
	Certificate     string                   `json:"certificate,omitempty"`
	CertificateKind string                   `json:"certificate_kind,omitempty"`
	Failure         *apiclient.DeployFailure `json:"failure,omitempty"`
	Error           string                   `json:"error,omitempty"`
	// FixCommand applies the known fix for a failed deploy.
	FixCommand string `json:"fix_command,omitempty"`
	// DockerfileFindings are advice about the local Dockerfile; they never block.
	DockerfileFindings []apiclient.DockerLintFinding `json:"dockerfile_findings,omitempty"`
	elapsed            time.Duration
}

// runUp implements "up [dir]": infer an app from the directory, then create or update it, connect databases, build and add the domain.
func runUp(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, "up", "print the result as JSON to stdout and nothing else", stderr)
	var f upFlags
	var dryRun, yes, allowUnpushed, noWait, noUpload bool
	var timeoutStr string
	var watch upWatchFlags
	f.env = newDeployEnv()
	fs.BoolVar(&watch.on, "watch", false, "redeploy the folder after every change, to a preview by default")
	fs.BoolVar(&watch.live, "live", false, "with --watch: deploy to the app itself instead of a preview")
	fs.StringVar(&watch.poll, "poll", "", "with --watch: how often to look for changes (default: "+envUpWatchPoll+", then "+defaultUpWatchPoll+")")
	fs.StringVar(&watch.debounce, "debounce", "", "with --watch: quiet time before deploying (default: "+envUpWatchDebounce+", then "+defaultUpWatchWait+")")
	fs.StringVar(&f.name, "name", "", "app name (default: the directory name)")
	fs.IntVar(&f.port, "port", 0, "container port (default: from the app spec, the Dockerfile or the detected framework)")
	fs.StringVar(&f.domain, "domain", "", "domain to add once the app is live (default: none, the app keeps its automatic URL)")
	fs.Func("with", "database to create and connect, repeatable or comma separated: postgres, redis, mysql, or ENGINE:VERSION", func(s string) error {
		f.with = append(f.with, splitCSV(s)...)
		return nil
	})
	fs.IntVar(&f.replicas, "replicas", 0, "number of container replicas (default: the app spec's, then 1)")
	fs.StringVar(&f.strategy, "strategy", "", "deploy strategy: rolling, recreate or blue-green (default: the app spec's, then blue-green)")
	fs.StringVar(&f.memory, "memory", "", "memory limit, e.g. 512Mi or 2Gi (default: the app spec's, then unlimited)")
	fs.Float64Var(&f.cpu, "cpu", 0, "CPU limit in cores, e.g. 0.5 (default: the app spec's, then unlimited)")
	fs.StringVar(&f.repo, "repo", "", "git repository URL to build from (default: the directory's remote \"origin\")")
	fs.StringVar(&f.dockerfile, "dockerfile", "", "Dockerfile path relative to the project directory (overrides levelrail-definition.json)")
	fs.StringVar(&f.image, "image", "", "skip levelrail-definition.json and detect the stack (value unused; use deploy --image for a prebuilt image)")
	fs.StringVar(&f.ref, "ref", "", "git branch to build (default: the current branch, then main)")
	f.env.bind(fs)
	fs.BoolVar(&dryRun, "dry-run", false, "print the inferred settings and the exact commands, change nothing")
	fs.BoolVar(&f.skipPreflight, "skip-preflight", false, "build even when the app preflight reports a failure")
	fs.BoolVar(&allowUnpushed, "allow-unpushed", false, "build even when the remote branch lacks your local commit")
	fs.BoolVar(&noUpload, "no-upload", false, "never upload the folder; require a git remote or --repo instead")
	fs.BoolVar(&noWait, "no-wait", false, "return once the build is started instead of waiting for the deploy to become healthy")
	fs.StringVar(&timeoutStr, "timeout", defaultDeployUploadWait, "stop waiting for the deploy after this long (the deploy itself keeps running)")
	fs.BoolVar(&yes, "yes", false, "do not ask for confirmation on a terminal")
	fs.BoolVar(&yes, "y", false, "shorthand for --yes")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, upUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	dir := "."
	switch rest := fs.Args(); len(rest) {
	case 0:
	case 1:
		dir = rest[0]
	default:
		_, _ = fmt.Fprintf(stderr, "%s: up takes at most one directory\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return reportError(stdout, stderr, jsonOut, newValidationError("%q is not a directory", dir))
	}
	if f.strategy != "" && f.strategy != "rolling" && f.strategy != "recreate" && f.strategy != "blue-green" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--strategy must be rolling, recreate or blue-green, got %q", f.strategy))
	}

	if err := f.env.validate(); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	timeout, err := parseDurationOrZero(timeoutStr)
	if err != nil || timeout <= 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--timeout must be a valid positive duration, got %q", timeoutStr))
	}

	if isComposeFolder(dir, f) {
		if set := composeRefusedFlags(fs); len(set) > 0 {
			return reportError(stdout, stderr, jsonOut, newValidationError("%s is a Docker Compose project, and a compose deploy cannot use %s; nothing was sent. Put values for the compose file in --env-file", dir, strings.Join(set, ", ")))
		}
		name := f.name
		if name == "" {
			name = folderAppName(dir)
		}
		if name == "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("no app name can be made from %s, pass --name", dir))
		}
		args := []string{name, "--dir", dir}
		add := func(flag, v string) {
			if v != "" {
				args = append(args, flag, v)
			}
		}
		add("--env-file", f.env.file)
		add("--token", tokenFlag)
		add("--api-url", apiURLFlag)
		add("--profile", profileFlag)
		add("--query", of.Query)
		if jsonOut {
			args = append(args, "--json")
		} else {
			add("--output", string(of.Format))
		}
		if yes {
			args = append(args, "--yes")
		}
		switch {
		case dryRun:
			args = append(args, "--dry-run")
		case !noWait:
			args = append(args, "--wait", "--timeout", timeout.String())
		}
		return runComposeDeploy(prog, args, stdout, stderr, lookupEnv)
	}

	if watch.on {
		if dryRun || noUpload || f.repo != "" || !upUploadCompatible(f, noWait) {
			return reportError(stdout, stderr, jsonOut, newValidationError("--watch uploads the folder and follows each deploy: it cannot be combined with --dry-run, --no-upload, --repo, --no-wait, --with, --domain, --replicas, --strategy, --memory, --cpu or --ref"))
		}
		return runUpWatch(prog, upWatchRun{flags: f, watch: watch, dir: dir, yes: yes, timeout: timeoutStr, token: tokenFlag, apiURL: apiURLFlag, profile: profileFlag, jsonOut: jsonOut, of: of, lookupEnv: lookupEnv}, stdout, stderr, stdin)
	}
	if watch.live || watch.poll != "" || watch.debounce != "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--live, --poll and --debounce need --watch"))
	}

	gitSrc := detectGitAt(dir)
	if decideUpSource(f, gitSrc.RepoURL != "", noUpload, noWait) == upSourceUpload {
		if !jsonOut {
			maxBytes, merr := uploadMaxBytes(lookupEnv)
			if merr != nil {
				return reportError(stdout, stderr, jsonOut, merr)
			}
			printUpUploadNotice(context.Background(), stderr, dir, maxBytes)
		}
		return runDeployUpload(prog, upAsDeployArgs(f, dir, dryRun, yes, timeoutStr, tokenFlag, apiURLFlag, profileFlag, jsonOut, of), stdout, stderr, lookupEnv, stdin)
	}

	inf, err := inferUp(dir, f, gitSrc)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	existing, exists, err := lookupApp(ctx, client, inf.Flags.name)
	if err != nil && !dryRun {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("look up app %q: %w", inf.Flags.name, err))
	}
	if exists {
		inf.keepCurrentPort(existing.Port)
		if note := inf.droppedResourceNote(existing.Resources); note != "" {
			inf.Notes = append(inf.Notes, note)
		}
	}
	say := func(format string, a ...any) {
		if !jsonOut {
			_, _ = fmt.Fprintf(stderr, format+"\n", a...)
		}
	}
	target := inf.envTarget(existing, exists)
	if inf.Static && (len(f.env.plain) > 0 || f.env.file != "") {
		return reportError(stdout, stderr, jsonOut, newValidationError("--env and --env-file do not apply to a static site, it has no running container"))
	}
	if err := f.env.addFile(ctx, client, target, say); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	result := upResult{App: inf.Flags.name, Created: !exists, Framework: inf.Stack.Label, Build: buildLabel(inf), Port: inf.Flags.port, Domain: inf.Domain, DryRun: dryRun, Plan: inf.upCommands(prog, exists)}
	if !jsonOut {
		printUpInference(stderr, prog, inf, exists)
	}
	if path := upDockerfilePath(dir, inf); path != "" {
		result.DockerfileFindings = lintLocalDockerfile(ctx, client, path, filepath.Dir(path), stderr)
		if !jsonOut {
			printDockerfileFindings(stderr, result.DockerfileFindings)
		}
	}
	if dryRun {
		result.RepoNote = repoReachabilityNote(ctx, dir, prog, inf)
		if result.RepoNote != "" && !jsonOut {
			_, _ = fmt.Fprintf(stderr, "note: %s\n", result.RepoNote)
		}
		if need := inf.missingEnv(ctx, client, f.env, target); len(need) > 0 {
			say("has no value for: %s", neededNames(need))
		}
		return writeResult(stdout, stderr, of, result, func() {})
	}
	if !jsonOut && !yes && isTerminal(stdin) && !confirmUp(stdin, stderr) {
		_, _ = fmt.Fprintln(stderr, "cancelled, nothing changed")
		return exitUsage
	}

	chk := checkPushed(ctx, dir, inf, f.ref != "")
	if chk.Warning != "" && !jsonOut {
		_, _ = fmt.Fprintf(stderr, "warning: %s\n", chk.Warning)
	}
	if chk.Problem != "" && !allowUnpushed {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s", chk.Problem))
	}

	if err := f.env.fillMissing(inf.Flags.name, exists, inf.missingEnv(ctx, client, f.env, target), canAskEnv(stdin, yes, jsonOut), stdin, stderr, say); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if err := f.env.check(); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if exists {
		inf.relaxRequiredSecrets()
	}

	if err := executeUp(ctx, client, prog, inf, existing, exists, &result, stderr, jsonOut); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	waited := !noWait
	if waited {
		if err := waitUpDeploy(ctx, client, &result, timeout, stderr, jsonOut); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}
	var offer *deployFixOffer
	if waited && !inf.Static {
		flags, named := retryFlags(args)
		retry := prog + " up --name " + shellQuote(result.App) + flags
		if offer = findDeployFix(ctx, client, prog, result.App, result.DeployID, result.Status, retry, dir, named, result.Failure); offer != nil {
			result.FixCommand = offer.command
		}
	}
	// Linked before the verdict so the URL stays the last thing on screen.
	if !jsonOut && (!waited || result.Status == apiclient.DeployOutcomeHealthy) {
		linkDeployedFolder(dir, result.App, stderr)
	}
	code := writeResult(stdout, stderr, of, result, func() {
		if waited {
			printUpWaitVerdict(stderr, prog, &result)
			if result.Status == apiclient.DeployOutcomeHealthy {
				printGitSourceHint(ctx, client, prog, result.App, gitSrc.detectedGit, lookupEnv, stderr)
				printUpURL(stdout, stderr, prog, &result)
			}
			return
		}
		if result.URL != "" {
			_, _ = fmt.Fprintf(stdout, "%s\n", result.URL)
		}
		_, _ = fmt.Fprintf(stderr, "follow it with \"%s apps deploys wait %s\", logs with \"%s apps logs %s\"\n", prog, result.App, prog, result.App)
	})
	if code != exitOK || !waited {
		return code
	}
	if offer != nil && !jsonOut {
		var ask io.Reader
		if deployFixAsks(stdin, yes, jsonOut) {
			ask = stdin
		}
		if fixed, ran := offer.run(ctx, client, timeout, ask, stdout, stderr, deployFixNotes(inf, offer)); ran {
			return fixed
		}
	}
	return upWaitExit(result.Status)
}

// isComposeFolder follows inferUp's precedence: an app spec, a definition file, --dockerfile or --image win.
func isComposeFolder(dir string, f upFlags) bool {
	if f.dockerfile != "" || f.image != "" {
		return false
	}
	if _, err := spec.DiscoverPath(dir, ""); err == nil {
		return false
	}
	if data, err := readDefinition(dir); err != nil || data != nil {
		return false
	}
	st, err := stackdetect.Detect(dir)
	return err == nil && st.Build == stackdetect.BuildCompose
}

// composeRefusedFlags names the given "up" flags that a compose folder deploy has no equivalent for.
func composeRefusedFlags(fs *flag.FlagSet) []string {
	refused := map[string]bool{
		"watch": true, "live": true, "poll": true, "debounce": true, "port": true, "domain": true, "with": true,
		"replicas": true, "strategy": true, "memory": true, "cpu": true, "repo": true, "ref": true, "env": true,
		"secret": true, "allow-missing-env": true, "allow-unpushed": true, "no-upload": true,
	}
	var set []string
	fs.Visit(func(fl *flag.Flag) {
		if refused[fl.Name] {
			set = append(set, "--"+fl.Name)
		}
	})
	return set
}

func folderAppName(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	return strings.Trim(dbNamePattern.ReplaceAllString(strings.ToLower(filepath.Base(abs)), "-"), "-")
}

// envTarget describes the app for the variable check, with the spec service when there is one.
func (inf upInference) envTarget(app appResource, exists bool) deployEnvTarget {
	t := deployEnvTarget{dir: inf.Dir, app: app, exists: exists}
	if inf.FileSpec != nil {
		if svc, ok := inf.FileSpec.Services[inf.Flags.service]; ok {
			t.svc = &svc
		}
	}
	for _, db := range inf.DBs {
		if db.EnvVar != "" {
			t.provided = append(t.provided, db.EnvVar)
		}
	}
	return t
}

// missingEnv is empty for a static site, which has no container to read variables.
func (inf upInference) missingEnv(ctx context.Context, client *Client, env *deployEnv, t deployEnvTarget) []neededEnv {
	if inf.Static {
		return nil
	}
	return env.missing(ctx, client, t)
}

// relaxRequiredSecrets drops the create-time rule for an app that exists: its secrets
// are already stored, and the variable check has just named any that are not.
func (inf upInference) relaxRequiredSecrets() {
	if inf.FileSpec == nil {
		return
	}
	for k, v := range inf.FileSpec.Services[inf.Flags.service].Env {
		v.Required = false
		inf.FileSpec.Services[inf.Flags.service].Env[k] = v
	}
}

func lookupApp(ctx context.Context, client *Client, name string) (appResource, bool, error) {
	app, err := client.GetApp(ctx, name)
	if err == nil {
		return app, true, nil
	}
	var apiErr *apiError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
		return appResource{}, false, nil
	}
	return appResource{}, false, err
}

func isTerminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	return ok && term.IsTerminal(int(f.Fd())) //nolint:gosec // a file descriptor always fits an int
}

func confirmUp(stdin io.Reader, stderr io.Writer) bool {
	// --no-input on a terminal proceeds like a piped run, which never asks.
	if ciMode {
		return true
	}
	_, _ = fmt.Fprint(stderr, "Proceed? [Y/n] ")
	line, _ := readTyped(stdin)
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "", "y", "yes":
		return true
	}
	return false
}

func printUpInference(w io.Writer, prog string, inf upInference, exists bool) {
	_, _ = fmt.Fprintf(w, "up: %s\n", inf.Dir)
	for _, n := range inf.Notes {
		_, _ = fmt.Fprintf(w, "  note: %s\n", n)
	}
	f := inf.Flags
	var rows [][2]string
	if inf.Stack.Label != "" {
		rows = append(rows, [2]string{"framework", inf.Stack.Label})
	}
	rows = append(rows, [][2]string{
		{"name", f.name}, {"port", portLabel(f.port)}, {"build", buildDescription(inf)},
		{"repo", f.repo}, {"ref", f.ref}, {"image repo", f.imageRepo},
		{"replicas", numLabel(f.replicas, "1")}, {"strategy", orDefault(f.strategy, "blue-green")},
		{"domain", orDefault(inf.Domain, "automatic URL")}, {"resources", resourcesLabel(inf.Resources)},
	}...)
	if f.baseDirectory != "" {
		rows = append(rows, [2]string{"base directory", f.baseDirectory})
	}
	for _, db := range inf.DBs {
		rows = append(rows, [2]string{"database", db.Name + " (" + db.Engine + ")"})
	}
	for _, r := range rows {
		src := inf.Sources[r[0]]
		if src == "" {
			src = srcDefault
		}
		if why := inf.Evidence[r[0]]; src == srcDetected && why != "" {
			src += ": " + why
		}
		_, _ = fmt.Fprintf(w, "  %-15s %-40s (%s)\n", r[0], r[1], src)
	}
	state := "new app"
	if exists {
		state = "app exists, it is updated and rebuilt, nothing is duplicated"
	}
	_, _ = fmt.Fprintf(w, "plan (%s):\n", state)
	for _, c := range inf.upCommands(prog, exists) {
		_, _ = fmt.Fprintf(w, "  %s\n", c)
	}
	if len(inf.DBs) > 0 && !exists {
		_, _ = fmt.Fprintln(w, "  (up connects databases before the first build starts, so the first container already has its connection env)")
	}
	_, _ = fmt.Fprintf(w, "change any value with its flag, or commit an app.yaml; see \"%s up -h\"\n", prog)
}

func portLabel(p int) string {
	if p == 0 {
		return "none (static site)"
	}
	return fmt.Sprint(p)
}

func buildLabel(inf upInference) string {
	if inf.Flags.buildType != "" {
		return inf.Flags.buildType
	}
	if inf.FileSpec != nil {
		for _, s := range inf.FileSpec.Services {
			return s.Build.Type
		}
	}
	return ""
}

// upDockerfilePath is the local Dockerfile this deploy builds, or "" for other build types.
func upDockerfilePath(dir string, inf upInference) string {
	if buildLabel(inf) != spec.BuildDockerfile {
		return ""
	}
	name := inf.Flags.dockerfile
	if name == "" && inf.FileSpec != nil {
		for _, s := range inf.FileSpec.Services {
			name = filepath.Join(s.Build.BaseDirectory, s.Build.Path)
			break
		}
	}
	if name == "" || name == "." {
		name = "Dockerfile"
	}
	return filepath.Join(dir, filepath.FromSlash(name))
}

// buildDescription adds what the build type means for someone deploying for the first time.
func buildDescription(inf upInference) string {
	switch b := buildLabel(inf); {
	case b == spec.BuildRailpack:
		return b + " (no Dockerfile needed)"
	case b == spec.BuildDockerfile && inf.SpecPath == "":
		return b + " (" + orDefault(inf.Flags.dockerfile, "Dockerfile") + ")"
	case b == spec.BuildStatic && inf.SpecPath == "" && inf.Stack.BuildCommand == "":
		return b + " (files served as they are)"
	default:
		return b
	}
}

func numLabel(n int, def string) string {
	if n > 0 {
		return fmt.Sprint(n)
	}
	return def
}

func orDefault(v, def string) string {
	if v != "" {
		return v
	}
	return def
}

func resourcesLabel(r *serviceResources) string {
	if r == nil {
		return "unlimited"
	}
	var parts []string
	if r.MemoryBytes > 0 {
		parts = append(parts, formatMemoryMi(r.MemoryBytes))
	}
	if r.NanoCPUs > 0 {
		parts = append(parts, fmt.Sprintf("%.2g cpu", float64(r.NanoCPUs)/1e9))
	}
	if len(parts) == 0 {
		return "unlimited"
	}
	return strings.Join(parts, ", ")
}

func (inf upInference) createPlan() (createPlan, error) {
	f := inf.Flags
	var plan createPlan
	var err error
	if f.file != "" {
		plan, err = planFromFile(f, inf.FileSpec, detectedGit{})
	} else {
		plan, err = planGitBuildFlags(f, detectedGit{})
	}
	if err != nil {
		return plan, err
	}
	if plan.DeploySpec != nil {
		return plan, nil
	}
	if f.replicas > 0 {
		plan.CreateBody.Replicas = f.replicas
	}
	if f.strategy != "" {
		plan.CreateBody.Strategy = f.strategy
	}
	if len(f.secrets) > 0 {
		plan.CreateBody.Secrets = f.secrets
	}
	if len(inf.Env) > 0 {
		plan.CreateBody.Env = mergedEnv(plan.CreateBody.Env, inf.Env)
	}
	if inf.Resources != nil {
		plan.CreateBody.Resources = inf.Resources
	}
	return plan, nil
}

func executeUp(ctx context.Context, client *Client, prog string, inf upInference, existing appResource, exists bool, result *upResult, stderr io.Writer, quiet bool) error {
	say := func(format string, a ...any) {
		if !quiet {
			_, _ = fmt.Fprintf(stderr, format+"\n", a...)
		}
	}
	plan, err := inf.createPlan()
	if err != nil {
		return err
	}
	name := inf.Flags.name

	switch {
	case plan.DeploySpec != nil:
	case exists:
		if err := updateExistingApp(ctx, client, existing, plan, inf, say); err != nil {
			return err
		}
	default:
		if _, err := client.CreateApp(ctx, plan.CreateBody); err != nil {
			return fmt.Errorf("create app %q: %w", name, err)
		}
		say("created app %q", name)
		if len(plan.Volumes) > 0 {
			if err := attachPlanVolumes(ctx, client, name, plan.Volumes, stderr, quiet); err != nil {
				return fmt.Errorf("app %q was created but attaching its volumes failed, re-run \"%s up\" to retry: %w", name, prog, err)
			}
		}
	}

	if err := connectDatabases(ctx, client, prog, name, inf.DBs, result, say); err != nil {
		return err
	}

	switch {
	case plan.DeploySpec != nil:
		say("deploying static site %q from %s (ref %s)", name, plan.DeploySpec.Request.RepoURL, plan.DeploySpec.Request.Ref)
		res, err := client.DeploySpec(ctx, name, plan.DeploySpec.Request)
		if err == nil {
			err = deploySpecFailure(res)
		}
		if err != nil {
			return fmt.Errorf("deploy static site %q: %w", name, err)
		}
	case plan.Build != nil:
		image := plan.CreateBody.Image
		if exists {
			image = desiredImage(existing)
		}
		if !inf.skipPreflight {
			if err := preflightBeforeBuild(ctx, client, prog, name, image, say); err != nil {
				return err
			}
		}
		say("building %q from %s (ref %s)", name, plan.Build.RepoURL, plan.Build.Ref)
		trig, err := client.TriggerBuild(ctx, name, *plan.Build)
		if err != nil {
			return fmt.Errorf("app %q is set up but the build did not start, re-run \"%s up\" to retry: %w", name, prog, err)
		}
		result.DeployID = trig.ID
		if trig.WaitingForNode != nil {
			say("%s", nodeWaitText(prog, name, trig.ID, *trig.WaitingForNode))
		}
	}

	if inf.Domain != "" && !hasDomain(existing.Domains, inf.Domain) {
		edited, err := client.EditAppDomains(ctx, name, apiclient.EditDomainsRequest{Add: []string{inf.Domain}})
		if err != nil {
			return fmt.Errorf("app %q is deployed but adding domain %q failed, retry with \"%s apps domains add %s %s\": %w", name, inf.Domain, prog, name, inf.Domain, err)
		}
		say("added domain %s", inf.Domain)
		for _, d := range edited.DNSResults {
			say("  dns %s: %s %s", d.Domain, d.DNS, d.Message)
		}
		for _, line := range domainHintLines(edited.Hints) {
			say("%s", line)
		}
	}

	if final, err := client.GetApp(ctx, name); err == nil {
		result.URL = publicURL(ctx, client, final)
	}
	return nil
}

// keepCurrentPort shows and keeps the app's own port unless --port was given, so a detected one never reverts a dashboard edit.
func (inf *upInference) keepCurrentPort(port int) {
	if inf.Static || port <= 0 || inf.Sources["port"] == srcFlag {
		return
	}
	inf.Flags.port, inf.Sources["port"] = port, srcCurrent
}

func updateExistingApp(ctx context.Context, client *Client, app appResource, plan createPlan, inf upInference, say func(string, ...any)) error {
	var changed []string
	if p := inf.Flags.port; inf.Sources["port"] == srcFlag && p != app.Port {
		changed = append(changed, fmt.Sprintf("port %d to %d", app.Port, p))
		app.Port = p
	}
	if r := plan.CreateBody.Replicas; r > 0 && r != app.Replicas {
		app.Replicas, changed = r, append(changed, "replicas")
	}
	if s := plan.CreateBody.Strategy; s != "" && s != app.Strategy {
		app.Strategy, changed = s, append(changed, "strategy")
	}
	if res := inf.resourcesFor(app.Resources); res != nil && !reflect.DeepEqual(res, app.Resources) {
		if err := checkSwapFitsMemory(*res); err != nil {
			return err
		}
		app.Resources, changed = res, append(changed, "resources")
	}
	if len(inf.Env) > 0 {
		app.Env, changed = mergedEnv(app.Env, inf.Env), append(changed, fmt.Sprintf("%d env var(s)", len(inf.Env)))
	}
	if len(changed) > 0 {
		app.Image = desiredImage(app) // never write the older serving image back
		if _, err := client.UpdateApp(ctx, app.Name, app); err != nil {
			return fmt.Errorf("update app %q: %w", app.Name, err)
		}
		say("updated app %q: %s", app.Name, strings.Join(changed, ", "))
	}
	if err := setAppSecrets(ctx, client, app.Name, inf.Flags.secrets, say); err != nil {
		return err
	}
	if len(changed) == 0 && len(inf.Flags.secrets) == 0 {
		say("app %q already exists, settings unchanged", app.Name)
	}
	return nil
}

func connectDatabases(ctx context.Context, client *Client, prog, app string, dbs []upDatabase, result *upResult, say func(string, ...any)) error {
	if len(dbs) == 0 {
		return nil
	}
	existing, err := client.ListDatabases(ctx)
	if err != nil {
		return fmt.Errorf("app %q is set up but listing databases failed, re-run \"%s up\" to retry: %w", app, prog, err)
	}
	have := map[string]bool{}
	for _, d := range existing {
		have[d.Name] = true
	}
	connected := map[string]bool{}
	if conns, err := client.ListAppConnections(ctx, app); err == nil {
		for _, c := range conns {
			connected[c.DatabaseName] = true
		}
	}
	var engines []apiclient.DatabaseEngineResource
	for _, db := range dbs {
		if !have[db.Name] {
			if db.Version == "" {
				if engines == nil {
					engines, _ = client.ListDatabaseEngines(ctx)
				}
				db.Version = defaultEngineVersion(engines, db.Engine)
			}
			if _, err := client.CreateDatabase(ctx, databaseResource{Name: db.Name, Engine: db.Engine, Version: db.Version}); err != nil {
				return fmt.Errorf("app %q is set up but creating database %q failed, re-run \"%s up\" to retry: %w", app, db.Name, prog, err)
			}
			say("created database %q (%s %s)", db.Name, db.Engine, db.Version)
		}
		result.Databases = append(result.Databases, db.Name)
		if connected[db.Name] {
			continue
		}
		req := apiclient.CreateAppConnectionRequest{Database: db.Name, EnvVar: db.EnvVar}
		if _, err := client.CreateAppConnection(ctx, app, req); err != nil {
			return fmt.Errorf("app %q and database %q exist but connecting them failed, no build was started; fix it with \"%s apps connect %s %s\" or re-run \"%s up\": %w", app, db.Name, prog, app, db.Name, prog, err)
		}
		say("connected %q to %q", app, db.Name)
	}
	sort.Strings(result.Databases)
	return nil
}

func defaultEngineVersion(engines []apiclient.DatabaseEngineResource, engine string) string {
	for _, e := range engines {
		if e.ID == engine && e.DefaultVersion != "" {
			return e.DefaultVersion
		}
	}
	return "latest"
}

func hasDomain(domains []string, d string) bool {
	for _, x := range domains {
		if strings.EqualFold(x, d) {
			return true
		}
	}
	return false
}

func upUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s up [dir] [flags]

Deploys the project in dir (default: the current directory) with one
command. It reads app.yaml when there is one, otherwise detects the stack
(Dockerfile, Node, Go, Python, Java or a static site), infers the name,
port and build, then creates or updates the app, connects any databases,
builds from the directory's git remote "origin" and adds the domain.
It then follows the first deploy until the app is healthy and exits like
"deploy": 0 healthy, %[6]d not healthy, %[7]d timed out. --no-wait returns
as soon as the build is started. The branch must be pushed first.
Build output and progress go to stderr; the app URL is the last line and the
only thing on stdout.
A directory without a git remote is uploaded instead, like "%[1]s deploy dir",
honoring .gitignore, after one line saying how many files and MB (only when none
of --with, --domain, --replicas, --strategy, --memory, --cpu, --ref or --no-wait
is given). --dry-run prints that line and uploads nothing; --no-upload
refuses the upload and asks for a git remote or --repo.
A Docker Compose folder (no root Dockerfile, app spec or definition file) is
deployed like "compose deploy APP --dir dir", named by --name or the folder.
It takes --name, --env-file, --dry-run, --yes, --no-wait and --timeout;
other deploy flags are refused.
On a terminal, a missing compose variable found in the folder's .env is offered
by name and sent only after a yes.
Running it again updates the same app and rebuilds; nothing is duplicated.

--watch uploads the folder (even when it has a git remote), then does it again
after each change, ignoring what .gitignore excludes. Changes made during a
deploy are collapsed into one next deploy. An existing app gets a preview, so
the app itself stays as it is; --live deploys to the app. A new app is created
first and previewed after that. Ctrl-C stops watching, not the running build.
A given --port, --env, --env-file or --secret is applied to the existing app before the build;
without --port the app keeps its current port.
Required secrets of the app spec and names left blank in .env.example that the
app does not have yet are asked for on a terminal, hidden when they look secret.
On a terminal, up first offers the needed names that ./.env holds, and sends
only those after a yes. Without a terminal, or with --yes, up reads no .env,
stops and lists them. For an app that
already exists, missing .env.example names only give a warning.
Every inferred value is printed with where it came from. Precedence: flag, app
spec, detection, default.

Flags:
  --name string       app name (default: the directory name)
  --port int          container port (default: app spec, Dockerfile EXPOSE or framework)
  --dockerfile string Dockerfile path relative to the project directory (overrides levelrail-definition.json)
  --image string      skip levelrail-definition.json and detect the stack (value unused; use deploy --image for a prebuilt image)
  --domain string     domain to add once the app is live (default: none)
  --with list         databases to create and connect, e.g. --with postgres,redis or postgres:16
  --replicas int      number of container replicas (default 1)
  --strategy string   rolling, recreate or blue-green (default blue-green)
  --memory string     memory limit, e.g. 512Mi or 2Gi
  --cpu float         CPU limit in cores, e.g. 0.5
  --repo string       git repository URL (default: the remote "origin")
  --ref string        git branch (default: the current branch, then main)
  --env KEY=VALUE     runtime env var, repeatable
  --secret KEY=VALUE  secret env var, repeatable, stored encrypted
  --env-file PATH     set the variables of a .env file; sensitive names become secrets
  --allow-missing-env deploy even when a variable the project needs has no value
  --no-upload         never upload the folder; require a git remote or --repo
  --allow-unpushed    build even when the remote branch lacks your local commit
  --skip-preflight    build even when the app preflight reports a failure
  --no-wait           return once the build is started instead of waiting for a healthy deploy
  --watch             redeploy after every change, to a preview of an existing app
  --live              with --watch: deploy to the app itself
  --poll string       with --watch: how often to look for changes (default 500ms)
  --debounce string   with --watch: quiet time before deploying (default 1s)
  --timeout string    stop waiting after this long, the deploy keeps running (default %[5]s)
  --dry-run           print the inferred settings and the exact commands, change nothing
  --yes, -y           do not ask for confirmation on a terminal
  --token string      API token (default: %[2]s env var, then the credentials file)
  --api-url string    control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string    named credentials profile to read (overrides APP_PROFILE, default "default")
  --json              print the result as JSON to stdout, nothing else
  --output string     output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string      JMESPath expression to filter the result before printing
  -h, --help          show this help

Example:
  %[1]s up --with postgres --domain app.example.com
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL, defaultDeployUploadWait, exitDeployNotHealthy, exitDeployTimeout)
}

// upUploadCompatible reports whether every flag given has an equivalent in the upload deploy.
func upUploadCompatible(f upFlags, noWait bool) bool {
	return len(f.with) == 0 && f.domain == "" && f.replicas == 0 && f.strategy == "" && f.memory == "" && f.cpu == 0 &&
		f.ref == "" && !noWait
}

// upAsDeployArgs rebuilds the command line for "deploy [dir]" from the flags "up" already parsed.
func upAsDeployArgs(f upFlags, dir string, dryRun, yes bool, timeout, token, apiURL, profile string, jsonOut bool, of outputFlags) []string {
	args := []string{"--timeout", timeout}
	add := func(flag, v string) {
		if v != "" {
			args = append(args, flag, v)
		}
	}
	add("--app", f.name)
	add("--token", token)
	add("--api-url", apiURL)
	add("--profile", profile)
	if f.port > 0 {
		args = append(args, "--port", strconv.Itoa(f.port))
	}
	if jsonOut {
		args = append(args, "--json")
	} else {
		add("--output", string(of.Format))
	}
	add("--query", of.Query)
	if dryRun {
		args = append(args, "--dry-run")
	}
	if yes {
		args = append(args, "--yes")
	}
	if f.env != nil {
		args = append(args, f.env.asArgs()...)
	}
	return append(args, dir)
}
