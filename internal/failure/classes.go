package failure

import "strings"

// Failure codes.
const (
	CodeDockerfileError     = "dockerfile_error"
	CodeDependencyInstall   = "dependency_install_failed"
	CodeCompileError        = "compile_error"
	CodeBuildStepFailed     = "build_step_failed"
	CodeBuildConfigError    = "build_config_error"
	CodeBuildOOM            = "build_out_of_memory"
	CodeBuildTimeout        = "build_timeout"
	CodeImagePullFailed     = "image_pull_failed"
	CodeRegistryAuthFailed  = "registry_auth_failed"
	CodeRegistryRateLimited = "registry_rate_limited"
	CodePlatformMismatch    = "platform_mismatch"
	CodeLockfileOutOfSync   = "lockfile_out_of_sync"
	CodePortNotListening    = "port_not_listening"
	CodeHealthCheckFailed   = "health_check_failed"
	CodeContainerCrashed    = "container_crashed"
	CodeOOMKilled           = "oom_killed"
	CodeMissingEnv          = "missing_env"
	CodeEnvContractBlocked  = "env_contract_blocked"
	CodeRegistryPushFailed  = "registry_push_failed"
	CodeDiskFull            = "disk_full"
	CodeNodeOutOfRoom       = "node_out_of_room"
	CodeImageCorrupt        = "image_corrupt"
	CodeFreezeWindow        = "freeze_window_hold"
	CodeApprovalPending     = "approval_pending"
	CodeScanGateBlocked     = "scan_gate_blocked"
	CodeRollbackTargetGone  = "rollback_target_gone"
	CodeDockerUnreachable   = "docker_unreachable"
	CodeBuildEngineNoBuild  = "build_engine_unsupported"
	CodeGitHostUnreachable  = "git_host_unreachable"
	CodeSourceNotCached     = "source_not_cached"
	CodeSourceFetchFailed   = "source_fetch_failed"
	CodeBuiltImageMissing   = "built_image_missing"
	CodeImageSignatureBad   = "image_signature_invalid"
	CodeSnapshotFailed      = "predeploy_snapshot_failed"
	CodeUnknown             = "unknown"

	docsPagePath = "/deploy-failures"
)

func docsURL(base, code string) string { return base + docsPagePath + "#" + code }

// withDocs fills the {docs} placeholder so inline guide links are full URLs.
func withDocs(text, base string) string { return strings.ReplaceAll(text, "{docs}", base) }

type class struct {
	code      string
	cause     string
	fix       string
	retryable bool
	patterns  []string
	// scope, when set, limits patterns to lines that carry one of these.
	scope       []string
	buildOnly   bool
	runtimeOnly bool
	held        bool
}

// classes is checked in order, most specific first. Patterns are lowercase
// substrings.
var classes = []class{
	// Key names in the message must not trip a later class, so this one is first.
	{
		code:     CodeEnvContractBlocked,
		cause:    "The app's env contract is not met, so the deploy stopped before any container changed and the previous release keeps serving.",
		fix:      "Open the env editor and set or correct the listed keys, then redeploy. The CLI can list them with apps env contract check.",
		patterns: []string{"env contract not met"},
	},
	// The message carries the backup error, which would otherwise match a disk, registry or network class.
	{
		code: CodeSnapshotFailed, retryable: true,
		cause:    "The app requires a database snapshot before each deploy and it could not be taken, so the deploy stopped and the previous release keeps serving.",
		fix:      "Fix the backup target or the database named in the message, check it with backup-targets test, then redeploy. To deploy without a snapshot, set apps settings predeploy-snapshot to on or off.",
		patterns: []string{"pre-deploy snapshot failed and this app requires one"},
	},
	// Ahead of the registry and image classes: the message names a digest and a key, not a pull problem.
	{
		code:     CodeImageSignatureBad,
		cause:    "The project enforces image signatures and this image has no valid signature from a trusted key, so the deploy stopped before any container changed.",
		fix:      "Run levelrail-cli apps projects image-signing verify to see the reason, then sign the image with a trusted key or add the signing public key to the project policy. See docs/image-signing.md.",
		patterns: []string{"image_signature_invalid"},
	},
	// Before the registry classes: a removed local build is not a pull or credential problem.
	{
		code: CodeBuiltImageMissing, retryable: true,
		cause:    "The image this control plane built for the app is no longer on the server: something outside the control plane (for example an image prune) removed it before the container was created. No registry or credential is involved.",
		fix:      "Redeploy the app to build the same commit again. With the setting deploys.rebuild_lost_images on, the control plane rebuilds it once by itself.",
		patterns: []string{"is no longer on this server, something removed it"},
	},
	{
		code: CodeFreezeWindow, held: true, retryable: true,
		cause:    "The deploy is held by a freeze window and will not start until it ends.",
		fix:      "Wait for the freeze window to end (the held deploy is released automatically), or redeploy with an explicit freeze override and a reason.",
		patterns: []string{"frozen", "freeze"},
	},
	{
		code: CodeApprovalPending, held: true, retryable: true,
		cause:    "The deploy is waiting for an approval before it can proceed.",
		fix:      "Ask an approver to approve or reject the pending deploy approval, then the deploy continues.",
		patterns: []string{"approval", "awaiting", "held"},
	},
	{
		code: CodeGitHostUnreachable, retryable: true,
		cause:    "The git host could not be reached and this commit is not in the local source cache.",
		fix:      "Redeploy a commit that was deployed before (it needs no git host), roll back, or use \"Deploy from cache\". A push waiting on the host is retried automatically when it answers again.",
		patterns: []string{"git host unreachable"},
	},
	{
		code:     CodeSourceNotCached,
		cause:    "Deploy from cache was requested but the source cache does not hold this commit.",
		fix:      "Deploy once while the git host is reachable so the commit is cached, or raise APP_SOURCE_CACHE_MAX_BYTES and APP_SOURCE_CACHE_MAX_AGE if it was pruned.",
		patterns: []string{"not in the source cache"},
	},
	// Before the registry classes: git says "authentication required" too.
	{
		code:     CodeSourceFetchFailed,
		cause:    "The source could not be fetched from the git repository: the branch or commit is gone, the access token is wrong or expired, or the repository was not found.",
		fix:      "Check that the branch still exists and the repository URL is right, then reconnect the app's git source or replace its token, and redeploy.",
		patterns: []string{"commit not found", "authentication required", "authorization failed", "repository not found", "couldn't find remote ref", "reference not found"},
		scope:    []string{"sourcecache:", "webhook: fetch", "fetch source", "build: detect: clone", "commit not found: "},
	},
	{
		code:     CodeRollbackTargetGone,
		cause:    "The image this rollback targets was garbage collected, so it cannot be redeployed.",
		fix:      "Redeploy from source instead, and raise the number of retained rollback images so older releases stay available.",
		patterns: []string{"garbage collected", "can no longer be rolled back"},
	},
	{
		code:     CodeScanGateBlocked,
		cause:    "The supply chain scan gate blocked this release because the image has findings above the configured threshold.",
		fix:      "Fix or upgrade the vulnerable packages and redeploy, or have an operator with override rights record a reasoned override.",
		patterns: []string{"supply chain gate blocked"},
	},
	{
		code:     CodeMissingEnv,
		cause:    "A required environment variable or secret has no value.",
		fix:      "Set the missing variable or secret on the app (the error names it), then redeploy.",
		patterns: []string{"is required but no secret value", "missing required env", "required environment variable", "references database", "vault secret, but vault integration"},
	},
	{
		code: CodeNodeOutOfRoom, retryable: true,
		cause:    "The node refused this deploy because it is out of room, so nothing was started and the running version keeps serving.",
		fix:      "Free space on the node with the janitor or cleanup center, which keeps rollback images, or open Nodes, then Capacity, to review the limits, then retry.",
		patterns: []string{"this node is out of room"},
	},
	{
		code:     CodeDiskFull,
		cause:    "The host ran out of disk space.",
		fix:      "Free disk on the node with the janitor or cleanup center, which keeps rollback images (or remove old logs), then retry.",
		patterns: []string{"no space left on device", "disk quota exceeded", "insufficient disk space", "use free space now"},
	},
	{
		code: CodeImageCorrupt, retryable: true,
		cause:    "The image or one of its layers is corrupt or incomplete on the node, so Docker could not unpack or start it.",
		fix:      "Redeploy so the image is pulled or rebuilt again; if it keeps failing, prune the node's image cache from the resilience card first.",
		patterns: []string{"digest mismatch", "invalid tar header", "unexpected eof", "failed to register layer", "layer does not exist", "corrupt image", "image is corrupt", "archive/tar: invalid"},
	},
	{
		code: CodeDockerUnreachable, retryable: true,
		cause:    "The control plane could not reach the Docker daemon on the target node.",
		fix:      "Start Docker on the node (sudo systemctl start docker), check it with docker info, then retry the deploy.",
		patterns: []string{"cannot connect to the docker daemon", "failed to connect to the docker api", "the docker daemon is not running", "dial unix /var/run/docker.sock"},
	},
	{
		code: CodeBuildEngineNoBuild, buildOnly: true,
		cause:    "This container engine (Podman) has no BuildKit. Deploy a prebuilt image, or run Docker for source builds. See {docs}/container-runtimes.",
		fix:      "Deploy a prebuilt image from a registry, or run the build node on Docker. Source builds (Dockerfile and Railpack) need BuildKit, which Podman does not provide. See {docs}/container-runtimes.",
		patterns: []string{"unable to upgrade to h2c", "buildkit is not available", "no buildkit"},
	},
	{
		code: CodeBuildOOM, buildOnly: true,
		cause:    "The build ran out of memory and was killed.",
		fix:      "Give the build node more memory, reduce parallelism in the build (for example lower the bundler worker count), or build a smaller target.",
		patterns: []string{"oomkilled", "out of memory", "signal: killed", "exit code: 137", "exit code 137", "exit status 137", "heap out of memory"},
	},
	{
		code: CodeOOMKilled, runtimeOnly: true,
		cause:    "The container was killed for exceeding its memory limit.",
		fix:      "Raise the app's memory limit or reduce its memory use, then redeploy.",
		patterns: []string{"oomkilledduringreadiness", "oomkilled", "out of memory", "exit code 137", "exit status 137"},
	},
	{
		code: CodeRegistryRateLimited, retryable: true,
		cause:    "The registry refused the pull because the pull rate limit was reached (anonymous pulls share one limit per IP address).",
		fix:      "Add a Docker Hub access token under Integrations so pulls are authenticated, or wait for the window to reset and retry.",
		patterns: []string{"toomanyrequests", "pull rate limit", "429 too many requests"},
	},
	// Auth sits before push so a bad credential is never read as a retryable push failure.
	{
		code:     CodeRegistryAuthFailed,
		cause:    "The registry rejected the credentials, or no credential was supplied for a private registry.",
		fix:      "Add or refresh the registry credential for this registry host (check the username, token scope and expiry), then retry.",
		patterns: []string{"unauthorized: authentication required", "requested access to the resource is denied", "no basic auth credentials", "incorrect username or password", "denied: permission_denied", "401 unauthorized", "authentication required", "unauthorized: incorrect", "push access denied", "insufficient_scope", "403 forbidden"},
	},
	{
		code: CodeRegistryPushFailed, retryable: true,
		cause:    "Pushing the built image to the registry failed.",
		fix:      "Check the registry credential and repository permissions, and that the registry is reachable from the build node, then retry.",
		patterns: []string{"failed to push", "error pushing", "blob upload unknown", "pushing to registry"},
	},
	{
		code:     CodePlatformMismatch,
		cause:    "The image was built for a different CPU architecture than the node runs (for example arm64 on an amd64 host).",
		fix:      "Build for the node's platform (set the build platform, for example linux/amd64) or pick an image tag that publishes a manifest for it, then redeploy.",
		patterns: []string{"exec format error", "no matching manifest for linux", "does not match the detected host platform", "image's platform", "wrong architecture", "qemu: uncaught target signal"},
	},
	{
		code: CodeLockfileOutOfSync, buildOnly: true,
		cause:    "The lockfile is missing or does not match the dependency manifest, so a locked install refused to run.",
		fix:      "Run the package manager's install locally (npm install, pnpm install, poetry lock), commit the updated lockfile, and make sure .dockerignore does not exclude it.",
		patterns: []string{"npm ci can only install", "package-lock.json or npm-shrinkwrap.json", "err_pnpm_outdated_lockfile", "err_pnpm_no_lockfile", "lockfile needs to be updated", "lockfile had changes", "yarn.lock is out of date", "missing go.sum entry", "poetry.lock is not up to date", "cargo.lock needs to be updated", "no lockfile found"},
	},
	{
		code:     CodeImagePullFailed,
		cause:    "The image could not be pulled: it does not exist, the tag is wrong, or the registry denied access.",
		fix:      "Check the image name and tag, and add or refresh the registry credential if the registry is private.",
		patterns: []string{"pull access denied", "manifest unknown", "no such image", "repository does not exist", "not found: manifest", "failed to resolve source metadata"},
	},
	{
		code:     CodeDockerfileError,
		cause:    "The Dockerfile is invalid or a file it references is missing from the build context.",
		fix:      "Check build.path and build.baseDirectory in the app spec, fix the Dockerfile syntax, and make sure every COPY source is committed and not excluded by .dockerignore. A repo with no Dockerfile builds with build.type railpack (--build-type railpack), which a manual rebuild does not remember.",
		patterns: []string{"failed to read dockerfile", "dockerfile parse error", "unknown instruction", "cannot locate dockerfile", "unable to prepare context", "failed to compute cache key", "failed to calculate checksum", "dockerfile: no such file", "no such file or directory: dockerfile", "copy failed: file not found"},
	},
	{
		code: CodeBuildTimeout, buildOnly: true, retryable: true,
		cause:    "The build ran past its time limit.",
		fix:      "Enable the remote build cache, split slow stages, or raise the build timeout, then retry.",
		patterns: []string{"context deadline exceeded", "build timed out", "deadline exceeded"},
	},
	{
		code: CodeBuildConfigError, buildOnly: true,
		cause:    "The build could not work out what to build or run: a script the build calls is missing, or no start command was detected.",
		fix:      "Add the missing script to package.json, or set an explicit start command (or a Dockerfile) in the app spec, then redeploy.",
		patterns: []string{"missing script:", "no start command", "failed to generate build plan", "could not determine how to build"},
	},
	{
		code: CodeCompileError, buildOnly: true,
		cause:    "The application code failed to compile during the build.",
		fix:      "Fix the compiler error shown in the log excerpt (the file and line are in the decisive line), confirm it builds locally, then redeploy.",
		patterns: []string{"error ts", "failed to compile", ": undefined: ", "could not compile", "error[e", "cannot find symbol", "compilation failure", "compilation error", "type error:", "build error occurred"},
	},
	{
		code: CodeDependencyInstall, buildOnly: true,
		cause:    "A dependency install step in the build failed.",
		fix:      "Check the failing install command in the log excerpt: fix the lockfile or version pin, and confirm the package registry is reachable from the build node.",
		patterns: []string{"npm err!", "npm error", "eresolve", "could not resolve host", "unable to locate package", "no matching distribution found", "could not find a version that satisfies", "err_pnpm", "yarn error", "error an unexpected error occurred", "there appears to be trouble with your network", "eai_again", "e: failed to fetch", "temporary failure resolving", "pip install", "pip3 install", "npm install", "npm ci", "yarn install", "pnpm install", "go mod download", "apk add", "apt-get install", "apt-get update", "apt install", "unable to select packages", "cargo fetch", "bundle install", "composer install"},
	},
	{
		code: CodeBuildStepFailed, buildOnly: true,
		cause:    "A command in the build exited with an error.",
		fix:      "See the failing build step above in the log excerpt, fix that command or what it depends on, then redeploy.",
		patterns: []string{"process \"/bin/sh", "did not complete successfully", "executor failed running"},
	},
	{
		code:     CodePortNotListening,
		cause:    "The container started but nothing is listening on the configured port.",
		fix:      "Make the app listen on 0.0.0.0 at the port set in the app spec (the PORT env var is injected), or change the spec port to match what the app binds.",
		patterns: []string{"connection refused", "port is already allocated", "address already in use", "not listening", "but the configured port is"},
	},
	{
		code: CodeHealthCheckFailed, runtimeOnly: true,
		cause:    "The container started but never passed its readiness health check.",
		fix:      "Confirm health.readiness.path returns a success status quickly, or raise health.readyTimeout if the app just starts slowly.",
		patterns: []string{"readinessfailed", "readiness probe", "timed out waiting for", "health check"},
	},
	{
		code: CodeContainerCrashed, runtimeOnly: true,
		cause:    "The container exited or is restarting repeatedly.",
		fix:      "Read the log excerpt for what happens right after start: a bad command, a missing file or a config error is the usual cause. Fix it and redeploy, or roll back.",
		patterns: []string{"exitedduringreadiness", "exited with code", "exit code", "startfailed", "createfailed", "crashloop"},
	},
}

// scoped narrows lowercased lines to the ones c's patterns may match.
func (c *class) scoped(lines []string) []string {
	if len(c.scope) == 0 {
		return lines
	}
	var out []string
	for _, l := range lines {
		for _, s := range c.scope {
			if strings.Contains(l, s) {
				out = append(out, l)
				break
			}
		}
	}
	return out
}

func classByCode(code string) *class {
	for i := range classes {
		if classes[i].code == code {
			return &classes[i]
		}
	}
	return nil
}
