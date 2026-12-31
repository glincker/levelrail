package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/sourceupload"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/kit/untrusted"
)

const (
	envUploadMaxBytes       = "APP_UPLOAD_MAX_BYTES"
	defaultUploadMaxBytes   = int64(512 << 20)
	uploadTopFiles          = 10
	defaultDeployUploadWait = "15m"
)

// deployUploadResult is the --json shape and the data behind the final summary.
type deployUploadResult struct {
	App      string `json:"app"`
	Created  bool   `json:"created"`
	Hash     string `json:"hash,omitempty"`
	Files    int    `json:"files"`
	Bytes    int64  `json:"bytes"`
	Archive  int64  `json:"archive_bytes,omitempty"`
	Deduped  bool   `json:"deduped,omitempty"`
	DeployID string `json:"deploy_id,omitempty"`
	Status   string `json:"status,omitempty"`
	watch    *deployWatchOpts
	URL      string `json:"url,omitempty"`
	// Certificate is issued, pending or failed for the primary domain; empty for a fallback URL or when unknown.
	Certificate string `json:"certificate,omitempty"`
	// CertificateKind is the issuer class (internal, letsencrypt, ...); empty when unknown.
	CertificateKind string `json:"certificate_kind,omitempty"`
	// Failure is the server's classified reason when the build or rollout failed.
	Failure  *apiclient.DeployFailure `json:"failure,omitempty"`
	Error    string                   `json:"error,omitempty"`
	DryRun   bool                     `json:"dry_run,omitempty"`
	FileList []string                 `json:"file_list,omitempty"`
	// FixCommand applies the known fix for a failed deploy.
	FixCommand string `json:"fix_command,omitempty"`
	// DockerfileFindings are advice about the local Dockerfile; they never block.
	DockerfileFindings []apiclient.DockerLintFinding `json:"dockerfile_findings,omitempty"`
	// askFix is the terminal the fix may be offered on, nil means never ask.
	askFix     io.Reader
	retryFlags string
	retryNamed []string
}

// wantsUploadDeploy reports whether "deploy" args mean a local directory rather than a git or image deploy.
func wantsUploadDeploy(args []string) bool {
	if len(args) > 0 && args[0] == "status" {
		return false
	}
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		return false
	}
	for _, a := range args {
		name := strings.TrimLeft(strings.SplitN(a, "=", 2)[0], "-")
		switch name {
		case "image", "commit", "latest", "branch", "from-cache", "diff", "confirm", "dockerfile", "dockerfile-file", "context-file":
			if strings.HasPrefix(a, "-") {
				return false
			}
		}
	}
	return true
}

func uploadMaxBytes(lookupEnv func(string) (string, bool)) (int64, error) {
	v, ok := lookupEnv(envUploadMaxBytes)
	if !ok || strings.TrimSpace(v) == "" {
		return defaultUploadMaxBytes, nil
	}
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil || n <= 0 {
		return 0, newValidationError("%s must be a positive number of bytes, got %q", envUploadMaxBytes, v)
	}
	return n, nil
}

// runDeployUpload implements "deploy [path]": pack the directory, upload it, build it and follow the deploy.
func runDeployUpload(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	return runDeployUploadLimited(prog, args, stdout, stderr, lookupEnv, stdin, 0)
}

// runDeployUploadLimited is runDeployUpload with a cap on the dry run file list
// printed as text; 0 prints everything. JSON output is never capped.
func runDeployUploadLimited(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader, listLimit int) int {
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, "deploy", "print the result as JSON to stdout and nothing else", stderr)
	var appName, name, fromHash, timeoutStr string
	var port int
	var dryRun, yes, static, waitURL, watch bool
	var watchTimeout string
	var notify bool
	vars, buildEnv := newDeployEnv(), stringMapFlag{}
	var include []string
	fs.StringVar(&appName, "app", "", "app to deploy to (default: the linked app, then the directory name, created on the first deploy)")
	fs.StringVar(&name, "name", "", "same as --app")
	fs.IntVar(&port, "port", 0, "container port (default: the app spec, the Dockerfile or the detected framework)")
	vars.bind(fs)
	fs.Var(buildEnv, "build-env", "Dockerfile build argument as KEY=VALUE, repeatable (other builds read --env at build time)")
	fs.Func("include", "upload a path the ignore rules would skip, for example .env; repeatable", func(s string) error {
		include = append(include, s)
		return nil
	})
	fs.StringVar(&fromHash, "upload-hash", "", "rebuild an earlier upload that is still stored: its digest or a unique prefix of 8 or more characters")
	fs.StringVar(&timeoutStr, "timeout", defaultDeployUploadWait, "stop following the deploy after this long (the deploy itself keeps running)")
	fs.BoolVar(&static, "static", false, "publish a folder or .zip as a static site: no build, no source control (implied by a .zip argument)")
	fs.BoolVar(&waitURL, "wait-url", false, "after a healthy deploy, wait for the domain certificate to be issued (limit: "+envDeployCertWait+")")
	fs.BoolVar(&watch, "watch", false, "follow the deploy live with folded phase logs and a final verdict; with a deploy id, re-attach to it")
	fs.StringVar(&watchTimeout, "watch-timeout", "", "stop watching after this long, exit code 6 (default: "+envWatchTimeout+", then "+defaultWatchTimeout+")")
	fs.BoolVar(&notify, "notify", false, "with --watch: ring the terminal bell and show a desktop notice when the deploy ends")
	var preview previewFlag
	fs.Var(&preview, "preview", "deploy this folder as a preview with its own URL and leave the app as it is; --preview=NAME picks the name")
	fs.BoolVar(&dryRun, "dry-run", false, "list the files that would be uploaded and change nothing")
	fs.BoolVar(&yes, "yes", false, "do not ask for confirmation on a terminal")
	fs.BoolVar(&yes, "y", false, "shorthand for --yes")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, deployUploadUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if notify && !watch {
		return reportError(stdout, stderr, jsonOut, newValidationError("--notify needs --watch"))
	}
	if preview.on {
		if err := checkPreviewFlags(fs); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}
	watchOpts := deployWatchOpts{timeoutFlag: watchTimeout, notify: notify}
	if watch && len(fs.Args()) == 1 && !strings.ContainsAny(fs.Args()[0], `/\.`) {
		if _, serr := os.Stat(fs.Args()[0]); serr != nil {
			client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
			return runWatchedDeploy(context.Background(), client, prog, fs.Args()[0], watchOpts, stdout, stderr, jsonOut, lookupEnv)
		}
	}
	dir := "."
	switch rest := fs.Args(); len(rest) {
	case 0:
	case 1:
		dir = rest[0]
	default:
		_, _ = fmt.Fprintf(stderr, "%s: deploy takes at most one directory\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	staticDrop := static || isZipPath(dir)
	if preview.on && preview.name == "" {
		source := dir
		if isZipPath(dir) {
			source = strings.TrimSuffix(dir, filepath.Ext(dir))
		}
		preview.name = defaultPreviewName(source, lookupEnv)
	}
	if st, err := os.Stat(dir); !staticDrop && (err != nil || !st.IsDir()) {
		return reportError(stdout, stderr, jsonOut, newValidationError("%q is not a directory; to deploy an image use \"%s deploy APP --image IMAGE\"", dir, prog))
	}
	if appName == "" {
		appName = name
	}
	if appName == "" && !isZipPath(dir) {
		if abs, err := filepath.Abs(dir); err == nil {
			if linked, source := linkedAppNameIn(abs); source != "app.yaml" {
				appName = linked
			}
		}
	}
	if err := vars.validate(); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	timeout, err := parseDurationOrZero(timeoutStr)
	if err != nil || timeout <= 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--timeout must be a valid positive duration, got %q", timeoutStr))
	}
	maxBytes, err := uploadMaxBytes(lookupEnv)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	var urlWait time.Duration
	if waitURL {
		if urlWait, err = deployURLWait(lookupEnv); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}

	if staticDrop {
		if len(buildEnv) > 0 {
			return reportError(stdout, stderr, jsonOut, newValidationError("--build-env does not apply to a static site, there is no build"))
		}
		if len(vars.secrets) > 0 || vars.file != "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--secret and --env-file do not apply to a static site, it has no running container"))
		}
		opts := staticOpts{appName: appName, fromHash: fromHash, include: include, timeout: timeout, maxBytes: maxBytes, dryRun: dryRun, yes: yes, urlWait: urlWait, preview: preview.name}
		newClient := func() *Client { return apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv) }
		return runDeployStatic(prog, dir, opts, newClient, stdout, stderr, of, jsonOut, func() bool {
			return !isTerminal(stdin) || confirmUp(stdin, stderr)
		})
	}
	if looksLikeStaticSite(dir) && !preview.on {
		_, _ = fmt.Fprintf(stderr, "hint: %s looks like a static site; publish it without a build using \"%s pages deploy %s\"\n", dir, prog, dir)
	}
	if appName == "" {
		appName = dirAppName(dir)
	}
	var inf upInference
	if preview.on {
		if appName == "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("could not derive an app name from %q, pass --app", dir))
		}
		inf = inferPreview(dir, appName)
	} else {
		if inf, err = inferUp(dir, upFlags{name: appName, port: port, upload: true}, gitSource{}); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		if err := checkUploadBuildType(inf); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		if err := validateUploadFlags(prog, inf, buildEnv, fromHash); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}
	say := func(format string, a ...any) {
		if !jsonOut {
			_, _ = fmt.Fprintf(stderr, format+"\n", a...)
		}
	}
	ctx := context.Background()
	res := deployUploadResult{App: inf.Flags.name, DryRun: dryRun}
	if deployFixAsks(stdin, yes, jsonOut) {
		res.askFix = stdin
	}
	res.retryFlags, res.retryNamed = retryFlags(args)
	if watch {
		res.watch = &watchOpts
	}

	if fromHash == "" {
		plan, err := sourceupload.Scan(ctx, dir, sourceupload.Options{Include: include, MaxBytes: maxBytes})
		if err != nil {
			return reportError(stdout, stderr, jsonOut, uploadScanError(err, maxBytes))
		}
		vars.dropEnvFile(&plan, include)
		if len(plan.Files) == 0 {
			return reportError(stdout, stderr, jsonOut, newValidationError("nothing to upload in %s: every file is ignored", dir))
		}
		res.Files, res.Bytes = len(plan.Files), plan.Total
		printUploadPlan(stderr, jsonOut, inf, plan, dryRun)
		ask := !jsonOut && !yes && isTerminal(stdin)
		if err := fetchICloudFiles(ctx, stderr, stdin, ask, dryRun, plan); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		if !jsonOut {
			printCaseWarnings(ctx, stderr, plan, lookupEnv)
			printLockWarnings(stderr, plan, lookupEnv)
		}
		if preview.on {
			say("  preview %q: the app itself is not changed", preview.name)
		}
		if dryRun {
			// No server is asked on a dry run, so the app counts as new here.
			if err := vars.addFile(ctx, nil, deployEnvTarget{dir: dir}, say); err != nil {
				return reportError(stdout, stderr, jsonOut, err)
			}
			if need := vars.missing(ctx, nil, deployEnvTarget{dir: dir}); len(need) > 0 {
				say("  has no value here (a new app needs one, an existing app only warns): %s", neededNames(need))
			}
			for _, f := range plan.Files {
				res.FileList = append(res.FileList, f.Path)
			}
			return writeScheduledTaskResult(stdout, stderr, of, res, func() {
				shown := res.FileList
				if listLimit > 0 && len(shown) > listLimit {
					shown = shown[:listLimit]
				}
				for _, p := range shown {
					_, _ = fmt.Fprintln(stdout, p)
				}
				if len(shown) < len(res.FileList) {
					_, _ = fmt.Fprintf(stdout, "... and %d more (run %s deploy <dir> --dry-run for the full list)\n", len(res.FileList)-len(shown), prog)
				}
			})
		}
		if !jsonOut && !yes && isTerminal(stdin) && !confirmUp(stdin, stderr) {
			_, _ = fmt.Fprintln(stderr, "cancelled, nothing uploaded")
			return exitUsage
		}
		client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
		// A preview only uploads and deploys, its result has no place for findings.
		if path := upDockerfilePath(dir, inf); path != "" && !preview.on {
			res.DockerfileFindings = lintLocalDockerfile(ctx, client, path, dir, stderr)
			if !jsonOut {
				printDockerfileFindings(stderr, res.DockerfileFindings)
			}
		}
		if preview.on {
			upload := func(c *Client) (string, error) {
				return packAndUpload(ctx, c, inf.Flags.name, plan, maxBytes, &res, stderr, jsonOut)
			}
			return runPreviewDeploy(ctx, client, prog, previewDeploy{app: inf.Flags.name, name: preview.name, build: previewBuild(inf), timeout: timeout, upload: upload}, stdout, stderr, of, jsonOut)
		}
		if err := prepareUploadEnv(ctx, client, inf, vars, true, canAskEnv(stdin, yes, jsonOut), stdin, stderr, say); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		if err := ensureUploadApp(ctx, client, inf, vars, &res, say); err != nil {
			return reportError(stdout, stderr, jsonOut, rollbackCreatedApp(ctx, client, prog, &res, err))
		}
		hash, err := packAndUpload(ctx, client, inf.Flags.name, plan, maxBytes, &res, stderr, jsonOut)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, rollbackCreatedApp(ctx, client, prog, &res, err))
		}
		fromHash = hash
		return finishUploadDeploy(ctx, client, prog, inf, fromHash, buildEnv, timeout, urlWait, &res, stdout, stderr, of, jsonOut, lookupEnv)
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if dryRun {
		say("would rebuild upload %s for app %q", shortHash(fromHash), res.App)
		return writeScheduledTaskResult(stdout, stderr, of, res, func() {})
	}
	// Resolved before the app is touched, so an unknown prefix leaves nothing behind.
	fromHash, err = resolveUploadHash(ctx, client, inf.Flags.name, fromHash)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	// The rebuilt upload may differ from this directory, so its example file is not consulted.
	if err := prepareUploadEnv(ctx, client, inf, vars, false, false, stdin, stderr, say); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if err := ensureUploadApp(ctx, client, inf, vars, &res, say); err != nil {
		return reportError(stdout, stderr, jsonOut, rollbackCreatedApp(ctx, client, prog, &res, err))
	}
	res.Hash = fromHash
	return finishUploadDeploy(ctx, client, prog, inf, fromHash, buildEnv, timeout, urlWait, &res, stdout, stderr, of, jsonOut, lookupEnv)
}

// dirAppName turns the directory's own name into a valid app name, or "" to fall back to detection.
func dirAppName(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	return strings.Trim(dbNamePattern.ReplaceAllString(strings.ToLower(filepath.Base(abs)), "-"), "-")
}

// validUploadHash reports whether s is a sha256 hex digest.
func validUploadHash(s string) bool { return sourceupload.ValidHash(s) }

func checkUploadBuildType(inf upInference) error {
	switch inf.Flags.buildType {
	case spec.BuildDockerfile, spec.BuildRailpack:
		return nil
	case "":
		if inf.FileSpec != nil {
			return newValidationError("app.yaml services are not supported by a directory deploy yet, use a single Dockerfile or detected app")
		}
	}
	return newValidationError("a directory deploy builds with a Dockerfile or Railpack, this directory is detected as %q; add a Dockerfile to deploy it", inf.Flags.buildType)
}

func uploadScanError(err error, maxBytes int64) error {
	if errors.Is(err, sourceupload.ErrTooLarge) {
		return newValidationError("the directory is larger than the %s upload limit; exclude build output or dependencies in .gitignore, or raise %s", humanBytes(maxBytes), envUploadMaxBytes)
	}
	return fmt.Errorf("scan directory: %w", err)
}

func printUploadPlan(w io.Writer, quiet bool, inf upInference, plan sourceupload.Plan, dryRun bool) {
	if quiet {
		return
	}
	if inf.Flags.buildType == "" {
		// Only a preview gets here without a build type: the app on the server decides it.
		_, _ = fmt.Fprintf(w, "deploy: %s as app %q, built the way the app is\n", plan.Root, inf.Flags.name)
	} else {
		_, _ = fmt.Fprintf(w, "deploy: %s as app %q (%s)\n", plan.Root, inf.Flags.name, inf.Stack.Label)
		_, _ = fmt.Fprintf(w, "  port %s, build %s\n", portLabel(inf.Flags.port), buildDescription(inf))
	}
	_, _ = fmt.Fprintf(w, "  %d files, %s to upload (.gitignore, node_modules, .git and .env files are skipped)\n", len(plan.Files), humanBytes(plan.Total))
	_, _ = fmt.Fprintln(w, "  largest files:")
	for _, f := range plan.Largest(uploadTopFiles) {
		_, _ = fmt.Fprintf(w, "    %10s  %s\n", humanBytes(f.Size), f.Path)
	}
	if n, names := plan.EditorSkippedSummary(3); n > 0 {
		more := ""
		if n > len(names) {
			more = fmt.Sprintf(", and %d more", n-len(names))
		}
		_, _ = fmt.Fprintf(w, "  skipped %d editor and agent config files (%s%s); --include PATH to send one\n", n, strings.Join(names, ", "), more)
	}
	if dryRun {
		_, _ = fmt.Fprintln(w, "  dry run: nothing is sent, the full list follows on stdout")
	}
}

// prepareUploadEnv resolves every variable of this deploy before the app is touched.
func prepareUploadEnv(ctx context.Context, client *Client, inf upInference, vars *deployEnv, checkNeeded, interactive bool, stdin io.Reader, stderr io.Writer, say func(string, ...any)) error {
	if vars.empty() && (!checkNeeded || len(projectNeededEnv(inf.Dir, nil)) == 0) {
		return nil
	}
	app, exists, err := lookupApp(ctx, client, inf.Flags.name)
	if err != nil {
		return fmt.Errorf("look up app %q: %w", inf.Flags.name, err)
	}
	target := deployEnvTarget{dir: inf.Dir, app: app, exists: exists}
	if err := vars.addFile(ctx, client, target, say); err != nil {
		return err
	}
	if checkNeeded {
		if err := vars.fillMissing(inf.Flags.name, exists, vars.missing(ctx, client, target), interactive, stdin, stderr, say); err != nil {
			return err
		}
	}
	return vars.check()
}

func ensureUploadApp(ctx context.Context, client *Client, inf upInference, vars *deployEnv, res *deployUploadResult, say func(string, ...any)) error {
	name := inf.Flags.name
	existing, exists, err := lookupApp(ctx, client, name)
	if err != nil {
		return fmt.Errorf("look up app %q: %w", name, err)
	}
	if !exists {
		body := appResource{Name: name, Image: pendingImageTag(name), Port: inf.Flags.port}
		if len(vars.plain) > 0 {
			body.Env = vars.plain
		}
		if len(vars.secrets) > 0 {
			body.Secrets = vars.secrets
		}
		if _, err := client.CreateApp(ctx, body); err != nil {
			return fmt.Errorf("create app %q: %w", name, err)
		}
		res.Created = true
		say("created app %q on port %d", name, inf.Flags.port)
		return nil
	}
	if len(vars.plain) > 0 {
		existing.Env = mergedEnv(existing.Env, vars.plain)
		existing.Image = desiredImage(existing) // never write the older serving image back
		if _, err := client.UpdateApp(ctx, name, existing); err != nil {
			return fmt.Errorf("update env of app %q: %w", name, err)
		}
		say("updated %d env var(s) on app %q", len(vars.plain), name)
	}
	return setAppSecrets(ctx, client, name, vars.secrets, say)
}

func packAndUpload(ctx context.Context, client *Client, app string, plan sourceupload.Plan, maxBytes int64, res *deployUploadResult, stderr io.Writer, quiet bool) (string, error) {
	tmp, err := os.CreateTemp("", "upload-*.tar.gz")
	if err != nil {
		return "", fmt.Errorf("create temp archive: %w", err)
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	if err := plan.WriteArchive(ctx, tmp); err != nil {
		return "", fmt.Errorf("pack directory: %w", err)
	}
	size, err := tmp.Seek(0, io.SeekCurrent)
	if err != nil {
		return "", fmt.Errorf("measure archive: %w", err)
	}
	if size > maxBytes {
		return "", newValidationError("the compressed archive is %s, over the %s upload limit; raise %s or trim the directory", humanBytes(size), humanBytes(maxBytes), envUploadMaxBytes)
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return "", fmt.Errorf("rewind archive: %w", err)
	}
	res.Archive = size
	var lastStep int64
	progress := func(sent int64) {
		if quiet || size == 0 {
			return
		}
		if step := sent * 4 / size; step > lastStep {
			lastStep = step
			_, _ = fmt.Fprintf(stderr, "  uploading %d%% (%s of %s)\n", step*25, humanBytes(sent), humanBytes(size))
		}
	}
	touch, stopTick := func() {}, func() {}
	if !quiet {
		touch, stopTick = startDeployProgress(stderr, "uploading", deployProgressInterval(rawLookupEnv))
	}
	defer stopTick()
	up, err := client.UploadSource(ctx, app, tmp, size, func(sent int64) {
		touch()
		progress(sent)
	})
	if err != nil {
		return "", fmt.Errorf("upload to app %q: %w", app, err)
	}
	res.Hash, res.Deduped = up.Hash, up.Deduped
	if !quiet {
		note := ""
		if up.Deduped {
			note = ", identical to an earlier upload"
		}
		_, _ = fmt.Fprintf(stderr, "  uploaded %s as %s%s\n  rebuild later with --upload-hash %s\n", humanBytes(size), up.Hash, note, up.Hash[:minUploadHashPrefix])
	}
	return up.Hash, nil
}

// logDrainGrace lets the last log lines print after the verdict before the follow is cut.
const logDrainGrace = 2 * time.Second

func finishUploadDeploy(ctx context.Context, client *Client, prog string, inf upInference, hash string, buildEnv map[string]string, timeout, urlWait time.Duration, res *deployUploadResult, stdout, stderr io.Writer, of outputFlags, jsonOut bool, lookupEnv func(string) (string, bool)) int {
	name := inf.Flags.name
	req := buildTriggerRequest{
		UploadHash: hash,
		ImageRepo:  name,
		Build:      buildTriggerRequestBuild{Type: inf.Flags.buildType, Path: inf.Flags.dockerfile},
	}
	// Non-Dockerfile build args were already refused by validateUploadFlags, before any side effect.
	if inf.Flags.buildType == spec.BuildDockerfile && len(buildEnv) > 0 {
		req.Build.Args = map[string]string(buildEnv)
	}
	if inf.Flags.buildType == spec.BuildRailpack {
		req.Build.Path = ""
	}
	trig, err := client.TriggerBuild(ctx, name, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, createdAppNote(prog, res, fmt.Errorf("app %q is ready but the build may not have started, re-run \"%s deploy --upload-hash %s --app %s\" to retry: %w", name, prog, hash, name, err)))
	}
	res.DeployID = trig.ID
	if res.watch != nil {
		code := runWatchedDeploy(ctx, client, prog, trig.ID, *res.watch, stdout, stderr, jsonOut, lookupEnv)
		if code == exitOK && !jsonOut {
			linkDeployedFolder(inf.Dir, name, stderr)
		}
		return code
	}
	buildStart := time.Now()
	var logDone chan struct{}
	stopLog := func() {}
	if !jsonOut {
		if trig.Status == "queued" {
			_, _ = fmt.Fprintf(stderr, "queued behind another deploy (%s)\n", trig.WaitReason)
		}
		_, _ = fmt.Fprintf(stderr, "building %q (deploy %s)\n", name, trig.ID)
		followCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		logDone = make(chan struct{})
		touch, stopTick := startDeployProgress(stderr, buildProgressLabel(previousBuildDuration(ctx, client, name, trig.ID)), deployProgressInterval(rawLookupEnv))
		defer stopTick()
		stopLog = cancel
		go func() {
			defer close(logDone)
			_ = client.StreamDeployLog(followCtx, name, trig.ID, func(e apiclient.LogStreamEntry) error {
				touch()
				_, _ = fmt.Fprintln(stderr, stampTrace(safeLogText(e.Line), time.Since(buildStart)))
				return nil
			})
		}()
	}
	wait, werr := client.WaitForDeploy(ctx, name, trig.ID, apiclient.WaitOptions{Interval: 2 * time.Second, Window: timeout})
	// The log stream stays open after the deploy ends, so stop following once the verdict is in.
	if logDone != nil {
		select {
		case <-logDone:
		case <-time.After(logDrainGrace):
		}
		stopLog()
		<-logDone
	}
	if werr != nil && !errors.Is(werr, context.Canceled) {
		// The build is already queued server side, so say how to re-attach.
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("deploy %s is queued and keeps running, follow it with \"%s\": %w", trig.ID, followHint(prog, name, trig.ID), werr))
	}
	res.Status = wait.Deploy.Outcome
	if !wait.Done {
		res.Status = "timeout"
	}
	res.Failure, res.Error = wait.Deploy.Failure, wait.Deploy.Error
	if final, err := client.GetApp(ctx, name); err == nil {
		res.URL = publicURL(ctx, client, final)
		if domain := primaryDomain(final); domain != "" && res.Status == apiclient.DeployOutcomeHealthy {
			res.Certificate, res.CertificateKind = domainCertInfo(ctx, client, domain)
			if res.Certificate == certPending && urlWait > 0 {
				if !jsonOut {
					_, _ = fmt.Fprintln(stderr, "waiting for the certificate on "+res.URL)
				}
				res.Certificate = waitForDomainCert(ctx, client, domain, urlWait)
			}
		}
	}
	if res.Status == apiclient.DeployOutcomeHealthy && res.CertificateKind == "" && res.Certificate == "" && res.URL != "" {
		res.CertificateKind = fallbackCertKind(ctx, client, res.URL)
	}
	var offer *deployFixOffer
	if !inf.Static {
		retry := prog + " deploy --app " + shellQuote(name) + res.retryFlags
		if offer = findDeployFix(ctx, client, prog, name, res.DeployID, res.Status, retry, inf.Dir, res.retryNamed, res.Failure); offer != nil {
			res.FixCommand = offer.command
		}
	}
	code := writeScheduledTaskResult(stdout, stderr, of, res, func() {
		if res.Status == apiclient.DeployOutcomeHealthy && res.URL != "" {
			_, _ = fmt.Fprintln(stdout, res.URL)
			if res.Certificate == certIssued && urlWait > 0 {
				_, _ = fmt.Fprintln(stderr, "certificate issued, "+res.URL+" is ready")
			} else if note := certNote(prog, res.URL, res.Certificate); note != "" {
				_, _ = fmt.Fprintln(stderr, note)
			}
			if note := internalCANote(res.URL, res.CertificateKind); note != "" {
				_, _ = fmt.Fprintln(stderr, note)
			}
		}
		_, _ = fmt.Fprintf(stderr, "deploy %s: %s\n", res.DeployID, res.Status)
		if !wait.Done {
			_, _ = fmt.Fprintf(stderr, "still running on the server, follow it with: %s\n", followHint(prog, name, res.DeployID))
		}
		if res.Status == apiclient.DeployOutcomeStopped {
			_, _ = fmt.Fprintf(stderr, "%q is stopped, so this deploy was built but is not live. Start it with: %s apps start %s\n", name, prog, name)
		}
		// Static drops pass no lookupEnv: they have no build, so no git source to suggest.
		if res.Status == apiclient.DeployOutcomeHealthy && lookupEnv != nil {
			printGitSourceHint(ctx, client, prog, name, detectGitAt(inf.Dir).detectedGit, lookupEnv, stderr)
		}
		printUploadFailure(stderr, res)
	})
	if code != exitOK {
		return code
	}
	if !jsonOut && res.Status == apiclient.DeployOutcomeHealthy {
		linkDeployedFolder(inf.Dir, name, stderr)
	}
	if offer != nil && !jsonOut {
		if fixed, ran := offer.run(ctx, client, timeout, res.askFix, stdout, stderr, deployFixNotes(inf, offer)); ran {
			return fixed
		}
	}
	switch {
	case !wait.Done:
		return exitDeployTimeout
	case res.Status == apiclient.DeployOutcomeHealthy:
		return exitOK
	default:
		return exitDeployNotHealthy
	}
}

func deployUploadUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s deploy [path] --build-local [--app A] [--file F] [--dry-run] [--json]   build on this computer
  %[1]s deploy [dir] [flags]

Uploads a directory from this computer, builds it on the control plane and
follows the deploy. No git remote and no registry needed. The first deploy
creates the app (name and port are inferred, override with --app and --port);
later deploys update it. Files matching .gitignore, plus node_modules, .git,
build caches and .env or key files, are never uploaded unless --include names
them. The file count and the largest files are shown before anything is sent.

Names left blank in .env.example (or .env.sample, .env.template, .env.dist) that
the app does not have yet are asked for on a terminal, hidden when they look
secret. Without a terminal, or with --yes, the deploy stops and lists them.
That is for a new app: one that already exists only gets a warning.

Static sites need no build: "%[1]s deploy ./site --static" or "%[1]s deploy site.zip"
publishes the folder or zip as is (_redirects, _headers and a 404.html are honored).
A folder or zip wrapped in one top-level directory is unwrapped for you.

"%[1]s up [dir]" falls back to this upload when the directory has no git remote.
To deploy a git repository by URL, use "%[1]s deploy <git-url>".
To deploy an image or a git commit instead, use "%[1]s deploy APP --image IMAGE"
or "--latest".

Examples:
  %[1]s deploy ./my-app --env LOG_LEVEL=info
  %[1]s deploy ./my-app --preview
  %[1]s deploy ./dist --static --preview --app my-site

Flags:
  --app string          app name (default: the linked app, then the directory name)
  --name string         same as --app
  --port int            container port (default: Dockerfile EXPOSE or detected framework)
  --env KEY=VALUE       runtime env var, repeatable
  --secret KEY=VALUE    secret env var, repeatable, stored encrypted
  --env-file PATH       set the variables of a .env file; sensitive names become secrets, flags win over the file, and it is not uploaded
  --allow-missing-env   deploy even when a variable the project needs has no value
  --build-env KEY=VALUE Dockerfile build argument, repeatable (other builds: use --env, it is read at build time)
  --include PATH        upload a normally ignored path, repeatable
  --preview[=NAME]      run this folder as a preview with its own URL; the app itself is not changed
                        (default name: your user name and the git branch; send it again to update it)
                        works for compose, app.yaml and static apps too; add --static, or pass a .zip, for a built site
  --upload-hash HASH    rebuild an earlier upload that is still stored: the full digest or a unique prefix of 8+ characters (default retention 7 days)
  --timeout duration    stop following the deploy after this long (default %[2]s)
  --static              publish as a static site, no build (implied for a .zip)
  --wait-url            after a healthy deploy, wait for the domain certificate (limit %[4]s, default %[5]s)
  --watch               follow the deploy live: phases, folded logs, final verdict (Ctrl-C detaches, the deploy keeps running)
                        "%[1]s deploy --watch DEPLOY-ID" re-attaches. Exit 0 healthy, 7 failed, 6 watch timeout, 130 detached
  --watch-timeout dur   stop watching after this long (env APP_DEPLOY_WATCH_TIMEOUT, default 30m)
  --notify              with --watch: terminal bell and desktop notice when the deploy ends (macOS, Linux with notify-send)
  --dry-run             list the files that would be uploaded, send nothing
  --yes, -y             do not ask for confirmation on a terminal
  --token, --api-url, --profile, --json, --output, --query as for every command

Size limit: %[3]s (default 512 MiB, compressed), also enforced by the server.
`, prog, defaultDeployUploadWait, envUploadMaxBytes, envDeployCertWait, defaultDeployCertWait)
}

// printUploadFailure shows why a deploy did not succeed; the server already
// redacts and caps both the failure excerpt and the error text.
func printUploadFailure(w io.Writer, res *deployUploadResult) {
	switch {
	case res.Failure != nil:
		printDeployFailure(w, res.Failure)
	case res.Error != "":
		// The server strips control codes too; an older one may not.
		_, _ = fmt.Fprintf(w, "reason: %s\n", untrusted.Clean(res.Error))
	}
}
