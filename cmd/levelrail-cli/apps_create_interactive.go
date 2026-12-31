package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/spec"
	"gopkg.in/yaml.v3"
)

// wizardSourceKind is which of the two ways to get a running container
// the wizard's "source" step selected.
type wizardSourceKind int

const (
	wizardSourceGit wizardSourceKind = iota
	wizardSourceImage
)

// wizardOutputMode is the wizard's last step: what to do with the
// answers gathered so far.
type wizardOutputMode int

const (
	wizardOutputFile wizardOutputMode = iota
	wizardOutputAPI
)

// Plain data, so spec and plan building stay table-testable without stdin.
type wizardAnswers struct {
	serviceName string
	sourceKind  wizardSourceKind
	image       string
	repoURL     string
	ref         string
	port        int
	domain      string
	healthPath  string
	memory      string
	cpu         float64
	outputMode  wizardOutputMode
	// Only used for git source with API output: app.yaml has no field for it.
	imageRepo string
	// Services beyond the first; empty keeps the single-service code paths unchanged.
	extra []wizardService
	// Only used by multi-service API deploys, which need an app name distinct from any service.
	appName       string
	imageRepoBase string
	// wait comes from the command line, not from a question.
	wait *stackWaitFlags
}

// Same fields as the primary service, minus the single-service-only repo fields.
type wizardService struct {
	serviceName   string
	sourceKind    wizardSourceKind
	image         string
	baseDirectory string
	port          int
	domain        string
	healthPath    string
	memory        string
	cpu           float64
}

// toSpecService builds the spec.Service s describes, the same
// construction wizardAnswers.toSpec used to do inline for its own
// single primary service.
func (s wizardService) toSpecService() spec.Service {
	svc := spec.Service{Port: s.port}
	switch s.sourceKind {
	case wizardSourceImage:
		svc.Build = spec.Build{Type: spec.BuildImage, Image: s.image}
	default:
		svc.Build = spec.Build{Type: spec.BuildDockerfile, BaseDirectory: s.baseDirectory}
	}
	if s.domain != "" {
		svc.Domains = []string{s.domain}
	}
	if s.healthPath != "" {
		probe := spec.Probe{Path: s.healthPath}
		svc.Health = &spec.Health{Readiness: &probe, Liveness: &probe}
	}
	if s.memory != "" || s.cpu > 0 {
		svc.Resources = &spec.Resources{Memory: s.memory, CPU: s.cpu}
	}
	return svc
}

// toSpec builds the single-service spec, validated like a hand-written app.yaml.
func (a wizardAnswers) toSpec() (*spec.Spec, error) {
	primary := wizardService{
		serviceName: a.serviceName, sourceKind: a.sourceKind, image: a.image,
		port: a.port, domain: a.domain, healthPath: a.healthPath, memory: a.memory, cpu: a.cpu,
	}
	services := map[string]spec.Service{a.serviceName: primary.toSpecService()}
	for _, e := range a.extra {
		services[e.serviceName] = e.toSpecService()
	}

	s := &spec.Spec{Version: 1, Services: services}
	if err := s.Validate(); err != nil {
		return nil, fmt.Errorf("wizard produced an invalid app spec: %w", err)
	}
	return s, nil
}

// Builds the deploy-spec body for multi-service runs, converted like apps deploy-spec --file.
func (a wizardAnswers) toDeploySpecRequest() (deploySpecRequest, error) {
	s, err := a.toSpec()
	if err != nil {
		return deploySpecRequest{}, err
	}
	req := deploySpecRequest{
		RepoURL: a.repoURL, Ref: a.ref, ImageRepoBase: a.imageRepoBase,
		Services: make(map[string]deploySpecService, len(s.Services)),
	}
	for key, svc := range s.Services {
		req.Services[key] = toDeploySpecService(svc)
	}
	return req, nil
}

// appYAML renders toSpec output as app.yaml, round-tripped through spec.Parse.
func (a wizardAnswers) appYAML() ([]byte, error) {
	s, err := a.toSpec()
	if err != nil {
		return nil, err
	}
	data, err := yaml.Marshal(s)
	if err != nil {
		return nil, fmt.Errorf("render app.yaml: %w", err)
	}
	if _, err := spec.Parse(data); err != nil {
		return nil, fmt.Errorf("generated app.yaml failed validation: %w", err)
	}
	return data, nil
}

// Reuses the --file plan path via a synthetic single-service spec, so rules stay in one place.
func (a wizardAnswers) toCreatePlan() (createPlan, error) {
	s, err := a.toSpec()
	if err != nil {
		return createPlan{}, err
	}
	f := createFlags{name: a.serviceName}
	if a.sourceKind == wizardSourceGit {
		f.repo = a.repoURL
		f.ref = a.ref
		f.imageRepo = a.imageRepo
	}
	return planFromFile(f, s, detectedGit{})
}

// Prompts go to stderr so --json stdout stays clean.
type wizardPrompter struct {
	scanner *bufio.Scanner
	stderr  io.Writer
	// Optional name lookups; nil skips the check.
	appTaken      func(name string) bool
	databaseTaken func(name string) bool
}

func newWizardPrompter(stdin io.Reader, stderr io.Writer) *wizardPrompter {
	return &wizardPrompter{scanner: bufio.NewScanner(stdin), stderr: stderr}
}

// EOF means no answers are coming: refuse instead of hanging or guessing.
func (p *wizardPrompter) readLine(prompt string) (string, error) {
	_, _ = fmt.Fprint(p.stderr, prompt)
	if !p.scanner.Scan() {
		if err := p.scanner.Err(); err != nil {
			return "", newValidationError("read input: %v", err)
		}
		return "", newValidationError("read input: unexpected end of input")
	}
	return strings.TrimSpace(p.scanner.Text()), nil
}

func (p *wizardPrompter) readRequired(prompt string) (string, error) {
	for {
		v, err := p.readLine(prompt)
		if err != nil {
			return "", err
		}
		if v != "" {
			return v, nil
		}
		_, _ = fmt.Fprintln(p.stderr, "this is required, please enter a value")
	}
}

func (p *wizardPrompter) readOptional(prompt, def string) (string, error) {
	v, err := p.readLine(prompt)
	if err != nil {
		return "", err
	}
	if v == "" {
		return def, nil
	}
	return v, nil
}

func (p *wizardPrompter) readInt(prompt string) (int, error) {
	for {
		v, err := p.readLine(prompt)
		if err != nil {
			return 0, err
		}
		n, convErr := strconv.Atoi(v)
		if convErr != nil || n <= 0 {
			_, _ = fmt.Fprintln(p.stderr, "enter a positive whole number")
			continue
		}
		return n, nil
	}
}

// Blank means def; 0 means no limit, matching backups schedule set flags.
func (p *wizardPrompter) readOptionalInt(prompt string, def int) (int, error) {
	for {
		v, err := p.readLine(prompt)
		if err != nil {
			return 0, err
		}
		if v == "" {
			return def, nil
		}
		n, convErr := strconv.Atoi(v)
		if convErr != nil || n < 0 {
			_, _ = fmt.Fprintln(p.stderr, "enter a non-negative whole number, or press enter to skip")
			continue
		}
		return n, nil
	}
}

// readChoice loops until v (or def, when v is blank) case-insensitively
// matches one of options, returning the matched option in its
// canonical casing.
func (p *wizardPrompter) readChoice(prompt, def string, options ...string) (string, error) {
	for {
		v, err := p.readLine(prompt)
		if err != nil {
			return "", err
		}
		if v == "" {
			v = def
		}
		for _, opt := range options {
			if strings.EqualFold(v, opt) {
				return opt, nil
			}
		}
		_, _ = fmt.Fprintf(p.stderr, "please enter one of: %s\n", strings.Join(options, ", "))
	}
}

// readDomain is optional; a bad domain re-asks with the reason.
func (p *wizardPrompter) readDomain(prompt string) (string, error) {
	for {
		v, err := p.readLine(prompt)
		if err != nil || v == "" {
			return "", err
		}
		host := cleanDomain(v, p.stderr)
		if _, verr := spec.ValidateAppDomain(host); verr != nil {
			_, _ = fmt.Fprintln(p.stderr, verr)
			continue
		}
		return host, nil
	}
}

// readServiceName asks until the sanitized name is one taken does not report.
func (p *wizardPrompter) readServiceName(prompt string, taken func(string) bool) (string, error) {
	for {
		raw, err := p.readRequired(prompt)
		if err != nil {
			return "", err
		}
		name := sanitizeServiceName(raw)
		if name != strings.ToLower(strings.TrimSpace(raw)) {
			_, _ = fmt.Fprintf(p.stderr, "using %q (sanitized to lowercase alphanumeric and hyphens, starting with a letter)\n", name)
		}
		if taken != nil && taken(name) {
			_, _ = fmt.Fprintf(p.stderr, "the name %q is already taken, choose another\n", name)
			continue
		}
		return name, nil
	}
}

// detected seeds the repo URL default from the current checkout.
func runInteractiveWizard(p *wizardPrompter, detected detectedGit) (wizardAnswers, error) {
	var a wizardAnswers

	var err error
	a.serviceName, err = p.readServiceName("App name: ", nil)
	if err != nil {
		return wizardAnswers{}, err
	}

	source, err := p.readChoice("Deploy from a git repository or an existing Docker image? [git/image] (default: git): ", "git", "git", "image")
	if err != nil {
		return wizardAnswers{}, err
	}
	if source == "image" {
		a.sourceKind = wizardSourceImage
		image, err := p.readRequired("Docker image reference (e.g. registry.example.com/org/app:tag): ")
		if err != nil {
			return wizardAnswers{}, err
		}
		a.image = image
	} else {
		a.sourceKind = wizardSourceGit
		repoPrompt := "Git repository URL: "
		if detected.RepoURL != "" {
			repoPrompt = fmt.Sprintf("Git repository URL (default: %s): ", detected.RepoURL)
		}
		repo, err := p.readOptional(repoPrompt, detected.RepoURL)
		if err != nil {
			return wizardAnswers{}, err
		}
		if repo == "" {
			return wizardAnswers{}, newValidationError("a git repository URL is required")
		}
		a.repoURL = repo
		a.ref = resolveRef("", detected.Ref)
	}

	common, err := readCommonServiceAnswers(p, "Container port (the port your app listens on inside the container): ", "Domain to route to this app (optional, press enter to skip): ")
	if err != nil {
		return wizardAnswers{}, err
	}
	a.port, a.domain, a.healthPath, a.memory, a.cpu = common.port, common.domain, common.healthPath, common.memory, common.cpu

	for {
		more, err := p.readChoice("Add another service to this app? [y/N] (default: N): ", "n", "y", "n")
		if err != nil {
			return wizardAnswers{}, err
		}
		if more == "n" {
			break
		}
		extraSvc, err := readExtraService(p, len(a.extra)+2)
		if err != nil {
			return wizardAnswers{}, err
		}
		a.extra = append(a.extra, extraSvc)
	}

	mode, err := p.readChoice("Write app.yaml to the current directory, or create the app directly via the API? [file/api] (default: file): ", "file", "file", "api")
	if err != nil {
		return wizardAnswers{}, err
	}
	if mode != "api" {
		a.outputMode = wizardOutputFile
		return a, nil
	}
	a.outputMode = wizardOutputAPI

	if len(a.extra) == 0 {
		// The name only has to be free when the API creates the app.
		if p.appTaken != nil && p.appTaken(a.serviceName) {
			_, _ = fmt.Fprintf(p.stderr, "the name %q is already taken, choose another\n", a.serviceName)
			if a.serviceName, err = p.readServiceName("App name: ", p.appTaken); err != nil {
				return wizardAnswers{}, err
			}
		}
		if a.sourceKind == wizardSourceGit {
			imageRepo, err := p.readRequired("Image repository to push the build to, e.g. registry.example.com/org/app: ")
			if err != nil {
				return wizardAnswers{}, err
			}
			a.imageRepo = imageRepo
		}
		return a, nil
	}

	// Multi-service creates go through deploy-spec, which needs a repo_url and ref even for image services.
	for {
		appName, err := p.readRequired("App name (the app's identifier on the control plane, distinct from any one service's name): ")
		if err != nil {
			return wizardAnswers{}, err
		}
		if p.appTaken != nil && p.appTaken(appName) {
			_, _ = fmt.Fprintf(p.stderr, "the name %q is already taken, choose another\n", appName)
			continue
		}
		a.appName = appName
		break
	}
	if a.sourceKind != wizardSourceGit {
		repo, err := p.readRequired("Git repository URL to build every service from (required for a multi-service deploy): ")
		if err != nil {
			return wizardAnswers{}, err
		}
		a.repoURL = repo
		ref, err := p.readOptional("Branch, tag, or commit to build (default: main): ", "main")
		if err != nil {
			return wizardAnswers{}, err
		}
		a.ref = ref
	}
	imageRepoBase, err := p.readOptional("Image repository prefix for built services (optional, defaults to the app name): ", "")
	if err != nil {
		return wizardAnswers{}, err
	}
	a.imageRepoBase = imageRepoBase

	return a, nil
}

// wizardCommonServiceAnswers is the prompt block every service, primary
// or extra, shares: port, domain, health check, and resource limits.
type wizardCommonServiceAnswers struct {
	port       int
	domain     string
	healthPath string
	memory     string
	cpu        float64
}

func readCommonServiceAnswers(p *wizardPrompter, portPrompt, domainPrompt string) (wizardCommonServiceAnswers, error) {
	var c wizardCommonServiceAnswers

	port, err := p.readInt(portPrompt)
	if err != nil {
		return wizardCommonServiceAnswers{}, err
	}
	c.port = port

	domain, err := p.readDomain(domainPrompt)
	if err != nil {
		return wizardCommonServiceAnswers{}, err
	}
	c.domain = domain

	health, err := p.readLine("Health check path, e.g. /healthz (optional, press enter to skip): ")
	if err != nil {
		return wizardCommonServiceAnswers{}, err
	}
	switch strings.ToLower(health) {
	case "", "skip", "none", "no":
		c.healthPath = ""
	default:
		c.healthPath = health
	}

	for {
		mem, err := p.readLine("Memory limit, e.g. 512Mi or 1Gi (optional, press enter for no limit): ")
		if err != nil {
			return wizardCommonServiceAnswers{}, err
		}
		if mem == "" {
			break
		}
		if _, parseErr := parseMemoryBytes(mem); parseErr != nil {
			_, _ = fmt.Fprintln(p.stderr, parseErr)
			continue
		}
		c.memory = mem
		break
	}

	for {
		cpuStr, err := p.readLine("CPU limit in cores, e.g. 0.5 or 1 (optional, press enter for no limit): ")
		if err != nil {
			return wizardCommonServiceAnswers{}, err
		}
		if cpuStr == "" {
			break
		}
		cpu, convErr := strconv.ParseFloat(cpuStr, 64)
		if convErr != nil || cpu <= 0 {
			_, _ = fmt.Fprintln(p.stderr, "enter a positive number, e.g. 0.5")
			continue
		}
		c.cpu = cpu
		break
	}

	return c, nil
}

// Git services share the repo and ref collected once for the app, so only a subdirectory is asked.
func readExtraService(p *wizardPrompter, ordinal int) (wizardService, error) {
	var s wizardService

	rawName, err := p.readRequired(fmt.Sprintf("Service #%d name: ", ordinal))
	if err != nil {
		return wizardService{}, err
	}
	s.serviceName = sanitizeServiceName(rawName)
	if s.serviceName != strings.ToLower(strings.TrimSpace(rawName)) {
		_, _ = fmt.Fprintf(p.stderr, "using %q (sanitized to lowercase alphanumeric and hyphens, starting with a letter)\n", s.serviceName)
	}

	source, err := p.readChoice("Deploy from the shared git repository or a Docker image? [git/image] (default: git): ", "git", "git", "image")
	if err != nil {
		return wizardService{}, err
	}
	if source == "image" {
		s.sourceKind = wizardSourceImage
		image, err := p.readRequired("Docker image reference (e.g. registry.example.com/org/app:tag): ")
		if err != nil {
			return wizardService{}, err
		}
		s.image = image
	} else {
		s.sourceKind = wizardSourceGit
		baseDir, err := p.readOptional("Subdirectory this service builds from within the repo, e.g. apps/api (optional, blank for the repo root): ", "")
		if err != nil {
			return wizardService{}, err
		}
		s.baseDirectory = baseDir
	}

	common, err := readCommonServiceAnswers(p, "Container port (the port this service listens on inside the container): ", "Domain to route to this service (optional, press enter to skip): ")
	if err != nil {
		return wizardService{}, err
	}
	s.port, s.domain, s.healthPath, s.memory, s.cpu = common.port, common.domain, common.healthPath, common.memory, common.cpu

	return s, nil
}

// wizardAppYAMLPath is where the wizard's file output mode writes,
// matching the primary candidate spec.DiscoverPath checks first and
// every example in docs/getting-started.md.
const wizardAppYAMLPath = "app.yaml"

// runAppsCreateWizard is "apps create --interactive"'s I/O shell: run
// the question loop, then either write app.yaml or create the app via
// the API, per the wizard's own last answer.
func runAppsCreateWizard(stdin io.Reader, stdout, stderr io.Writer, cf credentialFlags, wf *stackWaitFlags, of outputFlags, lookupEnv func(string) (string, bool), prog string) int {
	jsonOut := of.Format == outputJSON
	if err := requireInput("apps create --interactive", "pass --name and the other create flags, or an app.yaml"); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	p := newWizardPrompter(stdin, stderr)
	p.appTaken = func(name string) bool {
		// A failed lookup does not block: the create call reports the real error.
		_, err := apiClientFromCredentialFlags(prog, cf, lookupEnv).GetApp(context.Background(), name)
		return err == nil
	}
	answers, err := runInteractiveWizard(p, detectLocalGit())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	answers.wait = wf
	if *wf.on && (answers.outputMode == wizardOutputFile || len(answers.extra) == 0) {
		_, _ = fmt.Fprintln(stderr, "note: --wait applies to multi-service deploys only")
	}
	if answers.outputMode == wizardOutputFile {
		return runWizardWriteFile(answers, stdout, stderr, of)
	}
	return runWizardCreateViaAPI(answers, stdout, stderr, cf, of, lookupEnv, prog)
}

func runWizardWriteFile(a wizardAnswers, stdout, stderr io.Writer, of outputFlags) int {
	jsonOut := of.Format == outputJSON
	if _, statErr := os.Stat(wizardAppYAMLPath); statErr == nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s already exists in the current directory; remove or rename it first", wizardAppYAMLPath))
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("check %s: %w", wizardAppYAMLPath, statErr))
	}

	data, err := a.appYAML()
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if err := os.WriteFile(wizardAppYAMLPath, data, 0o644); err != nil { //nolint:gosec // app.yaml is meant to be readable by whoever deploys with it, the same permissions git itself would give a checked-in file
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("write %s: %w", wizardAppYAMLPath, err))
	}

	return writeResult(stdout, stderr, of, map[string]string{"file": wizardAppYAMLPath}, func() {
		_, _ = fmt.Fprintf(stderr, "wrote %s\n", wizardAppYAMLPath)
		_, _ = stdout.Write(data)
	})
}

func runWizardCreateViaAPI(a wizardAnswers, stdout, stderr io.Writer, cf credentialFlags, of outputFlags, lookupEnv func(string) (string, bool), prog string) int {
	if len(a.extra) > 0 {
		return runWizardCreateMultiServiceViaAPI(a, stdout, stderr, cf, of, lookupEnv, prog)
	}

	jsonOut := of.Format == outputJSON
	plan, err := a.toCreatePlan()
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	client := apiClientFromCredentialFlags(prog, cf, lookupEnv)
	ctx := context.Background()

	created, err := client.CreateApp(ctx, plan.CreateBody)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create app %q: %w", plan.CreateBody.Name, err))
	}

	if _, buildErr := triggerCreatePlanBuild(ctx, client, created, plan, stderr, jsonOut); buildErr != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("app %q was created but the build failed: %w", created.Name, buildErr))
	}

	return fetchAndPrintCreatedApp(ctx, client, created, prog, createPlanStopped(plan), stdout, stderr, of)
}

// Same call and output as apps deploy-spec, so both surfaces read identically.
func runWizardCreateMultiServiceViaAPI(a wizardAnswers, stdout, stderr io.Writer, cf credentialFlags, of outputFlags, lookupEnv func(string) (string, bool), prog string) int {
	jsonOut := of.Format == outputJSON
	req, err := a.toDeploySpecRequest()
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	client := apiClientFromCredentialFlags(prog, cf, lookupEnv)
	wf := a.wait
	if wf == nil {
		wf = &stackWaitFlags{on: new(bool), timeout: new(time.Duration)}
	}
	if err := wf.snapshot(client, a.appName); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	result, err := client.DeploySpec(context.Background(), a.appName, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("deploy spec to app %q: %w", a.appName, err))
	}

	return finishDeploySpec(client, wf, result, of, jsonOut, stdout, stderr, lookupEnv)
}
