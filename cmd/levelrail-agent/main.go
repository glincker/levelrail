// Thin main: every behavior (enrollment, Session loop, Docker dispatch) lives in internal/agent.
// This file only parses flags and env, persists identity, and runs the reconnect loop.
package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/glincker/levelrail/internal/cloudmeta"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	dockerclient "github.com/docker/docker/client"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/build/buildahdriver"
	"github.com/glincker/levelrail/internal/build/kodriver"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/gpu"
	"github.com/glincker/levelrail/internal/nodeinsight"
	"github.com/glincker/levelrail/internal/version"
)

const (
	// defaultIdentityFile is where an enrolled node's mTLS identity
	// persists across restarts, the local counterpart to the control
	// plane's own agent-ca.{crt,key}.pem (cmd/levelrail/main.go).
	defaultIdentityFile = "./levelrail-agent-identity.json"

	// Exponential backoff on RunSession failures, so a briefly unreachable control plane is not hammered.
	reconnectBaseDelay = 1 * time.Second
	reconnectMaxDelay  = 30 * time.Second

	// buildKitConnectTimeout bounds the one-time BuildKit connection at
	// startup, matching cmd/levelrail's own.
	buildKitConnectTimeout = 10 * time.Second
)

const usageText = `levelrail-agent: Levelrail node agent

Usage: levelrail-agent [--help | --version | reenroll | doctor | mesh status | service install|uninstall|start|stop | self-update [--check|--apply [--force-target <tag>] [--allow-package-managed]]]

Environment:
  APP_CONTROL_PLANE_ADDR       host:port of the control plane agent listener (required)
  APP_JOIN_TOKEN               one-time join token, only for the first enrolment
  APP_CA_FINGERPRINT           control plane CA fingerprint to pin
  APP_AGENT_IDENTITY_FILE      where the enrolled identity is stored (Windows default: %ProgramData%\Levelrail\agent)
  APP_LOG_LEVEL                debug, info (default), warn or error
  APP_AGENT_SERVICE_NAME       service to restart after an update (default levelrail-agent)
  APP_AGENT_OS_UPDATES         "off" refuses OS updates requested by the control plane
  APP_AGENT_OS_UPDATE_TIMEOUT  bound on package manager simulations (default 10m)

self-update refuses (exit code 3) when the binary is package managed: under
/usr/bin, /usr/local/Cellar or /opt/homebrew/Cellar, owned by dpkg or rpm, or
marked "package" in the install-source file of the data directory. Update it
with the package manager, or pass --allow-package-managed to --apply. A failed or held
target is retried with --apply --force-target <tag>. dev and main-<sha> builds are never update targets.
`

// handleInfoArgs answers version and help before any config is read.
func handleInfoArgs(args []string, out io.Writer) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "--version", "-version", "version":
		_, _ = fmt.Fprintln(out, version.Version)
		return true
	case "--help", "-h", "help":
		_, _ = fmt.Fprint(out, usageText)
		return true
	}
	return false
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "doctor" {
		os.Exit(runDoctor(os.Stdout))
	}
	if len(os.Args) > 1 && os.Args[1] == "mesh" {
		os.Exit(runMeshCommand(os.Args[2:], os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "self-update" {
		os.Exit(runSelfUpdate(os.Args[2:], os.Stdout, os.Stderr, os.LookupEnv))
	}
	if len(os.Args) > 1 && os.Args[1] == "service" {
		os.Exit(runServiceCommand(os.Args[2:], os.Stdout, os.Stderr))
	}
	if handleInfoArgs(os.Args[1:], os.Stdout) {
		return
	}
	if inService, code := runAsServiceIfNeeded(run); inService {
		os.Exit(code)
	}
	raw := os.Getenv(envLogLevel)
	level, levelOK := parseLogLevel(raw)
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	// Probe and other deep packages log through the default logger.
	slog.SetDefault(logger)
	if !levelOK {
		logger.Warn("unknown log level, using info", slog.String("variable", envLogLevel), slog.String("value", raw))
	}
	if err := run(context.Background(), logger); err != nil {
		logger.Error("exited with error", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func run(parent context.Context, logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()

	addr := os.Getenv("APP_CONTROL_PLANE_ADDR")
	if addr == "" {
		return fmt.Errorf("APP_CONTROL_PLANE_ADDR must be set (host:port of the control plane's agent gRPC listener)")
	}

	if err := prepareStateDir(); err != nil {
		return fmt.Errorf("state folder: %w", err)
	}

	if len(os.Args) > 1 && os.Args[1] == "reenroll" {
		return runReenroll(ctx, addr, identityFilePath(), logger)
	}

	logger.Info("starting", slog.String("version", version.Version))
	logPlatformLimits(logger, runtime.GOOS)

	id, err := loadOrEnroll(ctx, addr, identityFilePath(), logger)
	if err != nil {
		return err
	}

	// Before Docker and BuildKit, so app traffic over the mesh returns as early as possible.
	meshCfg, err := setupAgentMesh(ctx, id.NodeID, logger)
	if err != nil {
		// Non-fatal: a misconfigured mesh must not stop this node from serving Docker operations.
		logger.Warn("mesh not configured", slog.String("error", err.Error()))
	}
	if meshCfg != nil {
		defer meshCfg.close()
	}

	guard, err := bootAgentDockerGuard(ctx, logger)
	if err != nil {
		return err
	}
	clientOpts := []docker.ClientOption{docker.WithCreateDeclarer(guard.Grants)}
	if guard.Host != "" {
		clientOpts = append(clientOpts, docker.WithHost(guard.Host))
	}
	client, err := docker.NewClient(clientOpts...)
	if err != nil {
		return fmt.Errorf("connect to local docker: %w", err)
	}
	defer func() {
		if cerr := client.Close(); cerr != nil {
			logger.Error("closing docker client", slog.String("error", cerr.Error()))
		}
	}()
	dockerguard.LogPrivilege(ctx, logger, client)

	builder, closeBuilder := loadBuildRunner(ctx, logger, guard.Host)
	if closeBuilder != nil {
		defer func() {
			if cerr := closeBuilder(); cerr != nil {
				logger.Error("closing buildkit client", slog.String("error", cerr.Error()))
			}
		}()
	}

	file := agent.NewIdentityFile(identityFilePath())
	renewer := agent.NewRenewer(agent.NewIdentityHolder(id), file, agent.CheckIdentityAt(addr),
		agent.RenewConfig{Fraction: floatFromEnv("APP_AGENT_CERT_RENEW_FRACTION")}, logger)
	runReconnectLoop(ctx, addr, renewer, file, client, builder, meshCfg, logger)
	return nil
}

// Non-fatal: an unreachable BuildKit still leaves container operations working, and a node with Buildah alone can still build.
func loadBuildRunner(ctx context.Context, logger *slog.Logger, guardHost string) (agent.BuildRunner, func() error) {
	runners := map[string]agent.BuildRunner{}
	var closers []func() error
	if kit, closeKit := loadBuildKitRunner(ctx, logger, guardHost); kit != nil {
		runners[build.DriverBuildKit] = kit
		closers = append(closers, closeKit)
	}
	if bah := loadBuildahRunner(ctx, logger); bah != nil {
		runners[buildahdriver.Name] = bah
	}
	if ko := loadKoRunner(ctx, logger); ko != nil {
		runners[kodriver.Name] = ko
	}
	closeAll := func() error {
		var first error
		for _, c := range closers {
			if err := c(); err != nil && first == nil {
				first = err
			}
		}
		return first
	}
	switch {
	case len(runners) == 0:
		return nil, nil
	case len(runners) == 1 && runners[build.DriverBuildKit] != nil:
		return runners[build.DriverBuildKit], closeAll
	}
	return agent.NewDriverRunners(runners), closeAll
}

// loadBuildahRunner offers Buildah only when the binary on PATH passes the version gate, so the node never advertises a driver it cannot run.
func loadBuildahRunner(ctx context.Context, logger *slog.Logger) agent.BuildRunner {
	d, err := buildahdriver.New(ctx, buildahdriver.Config{})
	if err != nil {
		logger.Info("buildah not offered as a build driver", slog.String("reason", err.Error()))
		return nil
	}
	return d
}

// loadKoRunner offers ko only when the binary and a Go toolchain pass the version gate.
func loadKoRunner(ctx context.Context, logger *slog.Logger) agent.BuildRunner {
	d, err := kodriver.New(ctx, kodriver.Config{})
	if err != nil {
		logger.Info("ko not offered as a build driver", slog.String("reason", err.Error()))
		return nil
	}
	return d
}

func loadBuildKitRunner(ctx context.Context, logger *slog.Logger, guardHost string) (agent.BuildRunner, func() error) {
	rawOpts := []dockerclient.Opt{dockerclient.FromEnv, dockerclient.WithAPIVersionNegotiation()}
	if guardHost != "" {
		rawOpts = append(rawOpts, dockerclient.WithHost(guardHost))
	} else if h := docker.ConnectHost(docker.DetectRuntimeSocket(os.LookupEnv), runtime.GOOS); h != "" {
		rawOpts = append(rawOpts, dockerclient.WithHost(h))
	}
	rawDockerCli, err := dockerclient.NewClientWithOpts(rawOpts...)
	if err != nil {
		logger.Warn("no docker client for buildkit: this node cannot run dispatched builds", slog.String("error", err.Error()))
		return nil, nil
	}

	connectCtx, cancel := context.WithTimeout(ctx, buildKitConnectTimeout)
	buildClient, err := build.NewClient(connectCtx, rawDockerCli)
	cancel()
	if err != nil {
		_ = rawDockerCli.Close()
		logger.Warn("no buildkit connection: this node cannot run dispatched builds", slog.String("error", err.Error()))
		return nil, nil
	}

	return buildClient, func() error {
		buildErr := buildClient.Close()
		dockerErr := rawDockerCli.Close()
		if buildErr != nil {
			return buildErr
		}
		return dockerErr
	}
}

// Retries until ctx is cancelled: a reverse-dialed agent that gives up is unreachable.
func runReconnectLoop(ctx context.Context, addr string, renewer *agent.Renewer, file *agent.IdentityFile, rt docker.Runtime, builder agent.BuildRunner, meshCfg *meshAgentSetup, logger *slog.Logger) {
	holder := renewer.Holder()
	opts := []agent.SessionOption{agent.WithRenewer(renewer)}
	if builder != nil {
		opts = append(opts, agent.WithBuildRunner(builder))
	}
	if meshCfg != nil {
		opts = append(opts, agent.WithMesh(holder.Current().NodeID, meshCfg.sink))
	}
	opts = append(opts, agent.WithHostProbe(agent.NewHostProbe(rt, agentDataDir())))
	opts = append(opts, agent.WithFenceState(filepath.Join(agentDataDir(), "fence-tokens.json")))
	opts = append(opts, agent.WithOnboardingProbe(
		agent.NewOnboardingProbe(rt, agentDataDir(), meshCfg != nil, cloudmeta.SystemConfig()),
		agent.OnboardingIntervalFromEnv(os.LookupEnv)))
	if rl, ok := rt.(gpu.RuntimeLister); ok {
		opts = append(opts, agent.WithGPUProbe(func(ctx context.Context) gpu.Info {
			return gpu.Detect(ctx, gpu.ExecRunner{}, rl)
		}))
	}
	if dir := os.Getenv("APP_AGENT_STORAGE_DIR"); dir != "" {
		opts = append(opts, agent.WithFileStorage(dir))
	}
	if scfg, serr := agent.SilenceConfigFromEnv(os.LookupEnv); serr != nil {
		logger.Error("control plane silence watcher disabled", slog.String("error", serr.Error()))
	} else {
		w := agent.NewSilenceWatcher(scfg, holder.Current().NodeID, logger, randInt63n)
		go w.Run(ctx)
		opts = append(opts, agent.WithSilenceWatcher(w))
	}
	if d := heartbeatIntervalFromEnv(); d > 0 {
		opts = append(opts, agent.WithHeartbeatInterval(d))
	}
	if t, timeout := keepaliveFromEnv(); t > 0 || timeout > 0 {
		opts = append(opts, agent.WithKeepalive(t, timeout))
	}

	ctx = agent.WithOfflineBuffer(ctx, agent.OfflineBufferFromEnv(os.LookupEnv))
	health := newHealthTracker(agentDataDir(), version.Version, agent.StableSessionSeconds(os.LookupEnv), os.LookupEnv, logger)

	go autoUpdateLoop(ctx, os.LookupEnv, logger)

	delay := reconnectBaseDelay
	for {
		if ctx.Err() != nil {
			return
		}

		var err error
		var handshook atomic.Bool
		sessionStart := time.Now()
		if holder.Current().Expired(time.Now()) && !adoptIdentityFromDisk(holder, file, logger) {
			err = errors.New("certificate expired")
			delay = reconnectMaxDelay
		} else {
			err = agent.RunSession(ctx, addr, holder.Current(), rt, logger, append(opts, agent.WithSessionStarted(func() { handshook.Store(true) }))...)
		}
		if ctx.Err() != nil {
			return // shutting down: the session ending is expected, not a failure
		}
		if d := health.sessionEnded(time.Since(sessionStart), handshook.Load() && !agent.IsAuthRejection(err)); d.Action == nodeinsight.UpdateRollback {
			logger.Error("this agent version keeps failing; returning to the previous binary",
				slog.String("last_good", d.Target), slog.String("running", version.Version))
			rollbackToPrev(ctx, os.LookupEnv, logger, agentDataDir())
		}
		if agent.IsAuthRejection(err) || holder.Current().Expired(time.Now()) {
			if adoptIdentityFromDisk(holder, file, logger) {
				delay = reconnectBaseDelay
				continue
			}
			logger.Error("control plane no longer accepts this node's certificate: generate a re-enroll token for this node in the dashboard or CLI, then run: "+reenrollCommandHint(),
				slog.String("node_id", holder.Current().NodeID), slog.String("error", err.Error()))
		}

		wait, next := nextReconnect(delay, time.Since(sessionStart), randInt63n)
		delay = next
		if !agent.IsAuthRejection(err) && !holder.Current().Expired(time.Now()) {
			logger.Warn("session ended, reconnecting",
				slog.String("error", err.Error()), slog.Duration("delay", wait))
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// adoptIdentityFromDisk switches to the identity file's contents when it
// holds a different, unexpired certificate, which is how a re-enrollment
// run as a separate command reaches the running agent without a restart.
func adoptIdentityFromDisk(holder *agent.IdentityHolder, file *agent.IdentityFile, logger *slog.Logger) bool {
	onDisk, err := file.Load()
	if err != nil || onDisk.Expired(time.Now()) || string(onDisk.ClientCertPEM) == string(holder.Current().ClientCertPEM) {
		return false
	}
	holder.Set(onDisk)
	logger.Info("picked up a new identity from disk", slog.String("node_id", onDisk.NodeID))
	return true
}

func reenrollCommandHint() string {
	return "APP_REENROLL_TOKEN=<token> " + filepath.Base(os.Args[0]) + " reenroll"
}

// runReenroll implements "<agent> reenroll": exchanges APP_REENROLL_TOKEN
// for a new certificate for this node and saves it. A running agent picks
// it up at its next reconnect.
// envAllowUnpinnedEnroll opts an agent out of the CA fingerprint requirement.
const envAllowUnpinnedEnroll = "APP_ALLOW_UNPINNED_ENROLL"

// requirePinOrOptOut refuses first enrollment without a pinned CA, because the join token would go to whoever answers.
func requirePinOrOptOut(logger *slog.Logger) error {
	if os.Getenv(envAllowUnpinnedEnroll) != "1" {
		return fmt.Errorf("APP_CA_FINGERPRINT is not set: copy it from the join command or node page, or set %s=1 to trust the control plane on first use", envAllowUnpinnedEnroll)
	}
	logger.Warn("enrolling without a pinned CA fingerprint: trusting the control plane's certificate on first use")
	return nil
}

func runReenroll(ctx context.Context, addr, path string, logger *slog.Logger) error {
	token := os.Getenv("APP_REENROLL_TOKEN")
	if token == "" {
		return fmt.Errorf("APP_REENROLL_TOKEN must be set to a re-enroll token generated for this node")
	}
	file := agent.NewIdentityFile(path)
	if err := file.CheckWritable(); err != nil {
		return err
	}
	var nodeID string
	var opts []agent.EnrollOption
	if fp := os.Getenv("APP_CA_FINGERPRINT"); fp != "" {
		opts = append(opts, agent.WithPinnedCAFingerprint(fp))
	}
	if existing, err := file.Load(); err == nil {
		nodeID = existing.NodeID
		opts = append(opts, agent.WithTrustedCA(existing.CACertPEM))
	} else if len(opts) == 0 {
		if err := requirePinOrOptOut(logger); err != nil {
			return err
		}
	}
	id, err := agent.DialReenroll(ctx, addr, token, nodeID, opts...)
	if err != nil {
		return fmt.Errorf("re-enroll: %w", err)
	}
	if err := file.Save(id); err != nil {
		return fmt.Errorf("persist identity to %s: %w", path, err)
	}
	if err := file.Confirm(); err != nil {
		return err
	}
	logger.Info("re-enrolled: a running agent picks up the new certificate at its next reconnect, or start the agent now", slog.String("node_id", id.NodeID))
	return nil
}

// Enrolls only when no identity file exists yet; a node enrolls once per lifetime.
func loadOrEnroll(ctx context.Context, addr, path string, logger *slog.Logger) (*agent.Identity, error) {
	file := agent.NewIdentityFile(path)
	id, err := file.ResolveStaged(ctx, agent.CheckIdentityAt(addr))
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("load identity from %s: %w", path, err)
	}

	token := os.Getenv("APP_JOIN_TOKEN")
	if token == "" {
		return nil, fmt.Errorf("no identity found at %s and APP_JOIN_TOKEN is not set: this node has never enrolled", path)
	}
	nodeName := os.Getenv("APP_NODE_NAME")
	if nodeName == "" {
		h, hostErr := os.Hostname()
		if hostErr != nil {
			return nil, fmt.Errorf("APP_NODE_NAME is not set and the local hostname is unavailable: %w", hostErr)
		}
		nodeName = h
	}

	if err := file.CheckWritable(); err != nil {
		return nil, err
	}

	var enrollOpts []agent.EnrollOption
	if fp := os.Getenv("APP_CA_FINGERPRINT"); fp != "" {
		enrollOpts = append(enrollOpts, agent.WithPinnedCAFingerprint(fp))
	} else if err := requirePinOrOptOut(logger); err != nil {
		return nil, err
	}
	logger.Info("enrolling with control plane", slog.String("addr", addr), slog.String("node_name", nodeName))
	id, err = agent.DialEnroll(ctx, addr, token, nodeName, enrollOpts...)
	if err != nil {
		return nil, fmt.Errorf("enroll: %w", err)
	}
	if err := saveIdentityVerified(ctx, file, id); err != nil {
		return nil, fmt.Errorf("persist identity to %s (the join token is already spent: clean up this node in the dashboard and enroll again): %w", path, err)
	}
	logger.Info("enrolled", slog.String("node_id", id.NodeID))
	return id, nil
}

// The join token is spent by now, so a transient write failure is retried and the file read back before the agent trusts it.
func saveIdentityVerified(ctx context.Context, file *agent.IdentityFile, id *agent.Identity) error {
	var err error
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			select {
			case <-time.After(time.Duration(attempt) * 500 * time.Millisecond):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if err = file.Save(id); err != nil {
			continue
		}
		var got *agent.Identity
		if got, err = file.Load(); err == nil && got.NodeID == id.NodeID {
			return nil
		} else if err == nil {
			err = fmt.Errorf("identity read back with node id %q, want %q", got.NodeID, id.NodeID)
		}
	}
	return err
}

func agentDataDir() string {
	if d := os.Getenv("APP_DATA_DIR"); d != "" {
		return d
	}
	return filepath.Dir(identityFilePath())
}

// bootAgentDockerGuard puts the same Docker API guard the control plane runs
// in front of this node's daemon. Denials go to a node-local audit file.
func bootAgentDockerGuard(ctx context.Context, logger *slog.Logger) (dockerguard.Booted, error) {
	dataDir := agentDataDir()
	b, err := dockerguard.Boot(ctx, dockerguard.BootConfig{
		DataDir:         dataDir,
		ResolveSymlinks: !dockerguard.RunningInContainer(),
		Sink:            dockerguard.NewFileSink(filepath.Join(dataDir, dockerguard.FileSinkName)),
		Logger:          logger,
	})
	if err != nil {
		return dockerguard.Booted{}, fmt.Errorf("docker guard: %w", err)
	}
	return b, nil
}

func identityFilePath() string {
	p := os.Getenv("APP_AGENT_IDENTITY_FILE")
	if p == "" {
		p = defaultIdentityPath()
	}
	return p
}

// Zero means unset or unparseable, so RunSession's default interval applies.
func heartbeatIntervalFromEnv() time.Duration {
	raw := os.Getenv("APP_NODE_HEARTBEAT_INTERVAL")
	if raw == "" {
		return 0
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0
	}
	return d
}

// Zero from either variable means RunSession keeps its own keepalive defaults.
func keepaliveFromEnv() (t, timeout time.Duration) {
	if raw := os.Getenv("APP_NODE_KEEPALIVE_TIME"); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil {
			t = d
		}
	}
	if raw := os.Getenv("APP_NODE_KEEPALIVE_TIMEOUT"); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil {
			timeout = d
		}
	}
	return t, timeout
}

// floatFromEnv returns name parsed as a float, or 0 when unset or invalid
// so the caller's default applies.
func floatFromEnv(name string) float64 {
	v, err := strconv.ParseFloat(os.Getenv(name), 64)
	if err != nil {
		return 0
	}
	return v
}
