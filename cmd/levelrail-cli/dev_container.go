package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/version"
)

const (
	envDevImage = "APP_DEV_IMAGE"

	devServerImage     = "ghcr.io/glincker/levelrail"
	devInstanceLabel   = "levelrail.local-instance"
	devServerPath      = "/app/levelrail"
	devContainerData   = "/var/lib/levelrail-data"
	devContainerRelay  = "/run/levelrail-relay"
	devContainerSocket = "/var/run/docker.sock"

	// devContainerStop is shorter than devChildGrace, so the engine stops the server before the client is killed.
	devContainerStop = 25 * time.Second
	devEngineTimeout = 60 * time.Second

	// Inner ports sit below the engine's ephemeral range and never equal the published ones.
	devInnerPortBase   = 20000
	devInnerPortGroups = 2500
)

// devContainer runs the published server image for machines that have no control plane binary.
type devContainer struct {
	cli, host, image string
	// id ties every container, network and volume to one data directory.
	id, name string
	out      io.Writer
	// freshEngine accepts an engine that does not hold this instance's data.
	freshEngine bool
}

var devImageRef = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/@-]*$`)

// devServer picks what runs the control plane: a binary, or the server image where no binary is published.
func devServer(prog string, o devOptions, sock, goos string, stdout io.Writer, lookupEnv func(string) (string, bool)) (string, *devContainer, error) {
	// ref: 6ecc9b55b34a
	hasContainer := goos == "darwin" || goos == "windows"
	if o.image != "" {
		if o.bin != "" {
			return "", nil, errors.New("pass --bin or --image, not both")
		}
		if !hasContainer {
			return "", nil, errors.New("--image is for macOS and Windows; on Linux use the released control plane binary")
		}
	} else {
		self, _ := os.Executable()
		bin, err := controlPlaneBinary(prog, o.bin, lookupEnv, self, func(p string) bool { _, e := os.Stat(p); return e == nil }, exec.LookPath)
		if !hasContainer || !errors.Is(err, errNoControlPlane) {
			return bin, nil, err
		}
	}
	envImage, _ := lookupEnv(envDevImage)
	image := cmp.Or(o.image, strings.TrimSpace(envImage), devServerImage+":"+version.ImageTag(version.Version))
	c, err := newDevContainer(prog, o.dataDir, sock, image, stdout)
	return "", c, err
}

func newDevContainer(prog, dataDir, sock, image string, out io.Writer) (*devContainer, error) {
	if !devImageRef.MatchString(image) {
		return nil, fmt.Errorf("%q is not an image reference", image)
	}
	host := engineHost(sock)
	if !strings.HasPrefix(host, "unix://") && !strings.HasPrefix(host, "npipe://") {
		return nil, fmt.Errorf("the engine at %s is on another machine, and its ports would open there; unset DOCKER_HOST or pass --bin", host)
	}
	cli, err := engineCLI(host)
	if err != nil {
		return nil, macNoDocker(err, runtime.GOOS, os.LookupEnv)
	}
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve data directory: %w", err)
	}
	sum := sha256.Sum256([]byte(abs))
	id := hex.EncodeToString(sum[:6])
	stem := strings.TrimSuffix(strings.TrimSuffix(filepath.Base(prog), ".exe"), "-cli")
	return &devContainer{cli: cli, host: host, image: image, id: id, name: stem + "-dev-" + id, out: out}, nil
}

// dockerCLI finds the docker command.
func dockerCLI() (string, error) {
	bin, err := exec.LookPath("docker")
	if err != nil {
		return "", fmt.Errorf("the docker command is not on PATH: %w", err)
	}
	return bin, nil
}

// engineCLI finds the command a containerized local instance is driven with. podman only
// speaks to a Podman engine, so it stands in for docker on those alone.
func engineCLI(host string) (string, error) {
	bin, err := dockerCLI()
	if err != nil && strings.Contains(strings.ToLower(host), "podman") {
		if podman, perr := exec.LookPath("podman"); perr == nil {
			return podman, nil
		}
	}
	return bin, err
}

// engineFlag is the global option that points the command at an engine.
func engineFlag(cli string) string {
	if strings.HasPrefix(filepath.Base(cli), "podman") {
		return "--url"
	}
	return "--host"
}

func (c *devContainer) dataVolume() string  { return c.name + "-data" }
func (c *devContainer) relayVolume() string { return c.name + "-relay" }
func (c *devContainer) publisher() string   { return c.name + "-ports" }
func (c *devContainer) label() string       { return devInstanceLabel + "=" + c.id }

func (c *devContainer) docker(ctx context.Context, args ...string) (string, error) {
	out, errOut, err := devLoginLinkRun(ctx, c.cli, os.Environ(), append([]string{engineFlag(c.cli), c.host}, args...))
	if err != nil {
		return "", fmt.Errorf("docker %s: %w", args[0], engineReason(errOut, err))
	}
	return strings.TrimSpace(string(out)), nil
}

// engineReason picks the line that says what failed; docker ends some errors with a help hint.
func engineReason(errOut []byte, err error) error {
	for _, line := range strings.Split(string(errOut), "\n") {
		if strings.Contains(strings.ToLower(line), "error") {
			return errors.New(strings.TrimSpace(line))
		}
	}
	return controlPlaneError(nil, errOut, err)
}

// prepare checks the engine, clears what a killed run left behind and makes sure the image is here.
func (c *devContainer) prepare(ctx context.Context, dataDir string, reset bool) error {
	if _, err := os.Stat(filepath.Join(dataDir, devDBFileName)); err == nil && !reset {
		return fmt.Errorf("%s holds an instance made with a control plane binary; pass --bin to keep using it, --data-dir for a separate one, or --reset to delete it", dataDir)
	}
	engineOS, err := c.docker(ctx, "version", "--format", "{{.Server.Os}}")
	if err != nil {
		return err
	}
	if engineOS != "linux" {
		return fmt.Errorf("the engine runs %s containers; switch Docker Desktop to Linux containers", engineOS)
	}
	if !reset {
		if err := c.checkLastEngine(ctx, dataDir); err != nil {
			return err
		}
	}
	if err := c.cleanup(ctx); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(c.out, "Engine: %s\n", c.host)
	_, _ = fmt.Fprintf(c.out, "Running %s in Docker.\nIt gets the Docker socket, which controls every container on this machine. Its ports open on 127.0.0.1 only.\n", c.image)
	imageID, err := c.imageID(ctx)
	if err != nil {
		_, _ = fmt.Fprintln(c.out, "Downloading the image, the first time takes a minute...")
		for _, h := range missingHelpers(os.LookupEnv) {
			_, _ = fmt.Fprintln(c.out, "warning: "+h)
		}
		if _, err := c.docker(ctx, "pull", c.image); err != nil {
			// The cause goes above the engine's own message.
			hint := strings.TrimSuffix(localmode.ExplainPull(err.Error()), err.Error())
			return fmt.Errorf("%sdownload the server image: %w", hint, err)
		}
		if imageID, err = c.imageID(ctx); err != nil {
			return err
		}
	}
	// Both containers and every restart run exactly this image, even when the tag moves meanwhile.
	c.image = imageID
	return nil
}

func (c *devContainer) imageID(ctx context.Context) (string, error) {
	return c.docker(ctx, "image", "inspect", "--format", "{{.Id}}", c.image)
}

// cleanup removes only containers and networks that carry this instance's label.
func (c *devContainer) cleanup(ctx context.Context) error {
	filter := "label=" + c.label()
	for _, step := range []struct{ list, remove []string }{
		{[]string{"ps", "--all", "--quiet", "--filter", filter}, []string{"rm", "--force"}},
		{[]string{"network", "ls", "--quiet", "--filter", filter}, []string{"network", "rm"}},
	} {
		if err := c.removeListed(ctx, step.list, step.remove); err != nil {
			return err
		}
	}
	return nil
}

func (c *devContainer) removeListed(ctx context.Context, list, remove []string) error {
	found, err := c.docker(ctx, list...)
	if err != nil {
		return err
	}
	if ids := strings.Fields(found); len(ids) > 0 {
		if _, err := c.docker(ctx, append(remove, ids...)...); err != nil {
			return err
		}
	}
	return nil
}

// removeData deletes this instance's volumes; its containers must be gone already.
func (c *devContainer) removeData(ctx context.Context) error {
	return c.removeListed(ctx, []string{"volume", "ls", "--quiet", "--filter", "label=" + c.label()}, []string{"volume", "rm"})
}

// ensureVolume refuses a volume of the same name that this instance did not create.
func (c *devContainer) ensureVolume(ctx context.Context, name string) error {
	if _, err := c.docker(ctx, "volume", "create", "--label", c.label(), name); err != nil {
		return err
	}
	owned, err := c.docker(ctx, "volume", "ls", "--quiet", "--filter", "label="+c.label())
	if err != nil {
		return err
	}
	if !slices.Contains(strings.Fields(owned), name) {
		return fmt.Errorf("the Docker volume %s belongs to something else; rename or remove it, or pass another --data-dir", name)
	}
	return nil
}

// innerPorts are what the server binds inside the engine's machine, stable per data directory.
func (c *devContainer) innerPorts() localmode.Ports {
	sum := sha256.Sum256([]byte(c.id))
	base := devInnerPortBase + int(binary.BigEndian.Uint16(sum[:2]))%devInnerPortGroups*4
	return localmode.Ports{Dashboard: base, HTTP: base + 1, HTTPS: base + 2, Agent: base + 3}
}

// publisherArgs run the small container that owns the loopback ports. It has no engine socket, no data and no privileges.
func (c *devContainer) publisherArgs(p localmode.Ports) []string {
	publish := func(host, inner int) string { return fmt.Sprintf("127.0.0.1:%d:%d", host, inner) }
	return []string{
		"run", "--detach", "--name", c.publisher(), "--label", c.label(),
		"--network", c.name, "--user", "65532:65532", "--read-only", "--cap-drop", "ALL",
		"--security-opt", "no-new-privileges", "--pids-limit", "128", "--memory", "128m", "--no-healthcheck",
		"--volume", c.relayVolume() + ":" + devContainerRelay + ":ro",
		"--env", localmode.EnvRelayDir + "=" + devContainerRelay,
		"--publish", publish(p.Dashboard, localmode.RelayDashboardPort),
		"--publish", publish(p.HTTP, localmode.RelayHTTPPort),
		"--publish", publish(p.HTTPS, localmode.RelayHTTPSPort),
		c.image, "local-relay",
	}
}

// serverArgs share the engine machine's network because the ingress dials apps on its loopback address.
// Root without most capabilities is what opens the engine socket; --rm also turns off in-place self upgrades.
func (c *devContainer) serverArgs(p localmode.Ports) []string {
	args := []string{
		"run", "--rm", "--name", c.name, "--label", c.label(),
		"--network", "host", "--user", "0:0", "--cap-drop", "ALL",
		"--cap-add", "CHOWN", "--cap-add", "DAC_OVERRIDE", "--cap-add", "FOWNER",
		"--security-opt", "no-new-privileges", "--log-driver", "none",
		"--volume", devContainerSocket + ":" + devContainerSocket,
		"--volume", c.dataVolume() + ":" + devContainerData,
		"--volume", c.relayVolume() + ":" + devContainerRelay,
	}
	env := append(devChildEnv(nil, devEnvConfig{DataDir: devContainerData, Ports: c.innerPorts(), DockerSock: devContainerSocket}),
		localmode.EnvPublicHTTPPort+"="+strconv.Itoa(p.HTTP),
		localmode.EnvRelayDir+"="+devContainerRelay,
		// The setup link is printed here instead, so it does not stay in the log.
		"APP_SETUP_LINK_LOG=false",
	)
	for _, kv := range env {
		args = append(args, "--env", kv)
	}
	return append(args, c.image)
}

// command starts the publisher and returns the attached server run, whose exit code is the server's own.
func (c *devContainer) command(ctx context.Context, p localmode.Ports) (*exec.Cmd, string, error) {
	if err := c.cleanup(ctx); err != nil {
		return nil, "", err
	}
	for _, v := range []string{c.dataVolume(), c.relayVolume()} {
		if err := c.ensureVolume(ctx, v); err != nil {
			return nil, "", err
		}
	}
	// Its own network, so app containers cannot reach the dashboard through the publisher.
	if _, err := c.docker(ctx, "network", "create", "--label", c.label(), c.name); err != nil {
		return nil, "", err
	}
	publisherID, err := c.docker(ctx, c.publisherArgs(p)...)
	if err != nil {
		return nil, "", fmt.Errorf("open the local ports: %w", err)
	}
	cmd := exec.CommandContext(ctx, c.cli, append([]string{engineFlag(c.cli), c.host}, c.serverArgs(p)...)...) //nolint:gosec // docker or podman from PATH, argv built from checked values
	cmd.Env = os.Environ()
	cmd.Cancel = func() error {
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), devStopTimeout)
		defer cancel()
		if _, err := c.docker(sctx, "stop", "-t", strconv.Itoa(int(devContainerStop.Seconds())), c.name); err != nil {
			return interruptProcess(cmd.Process)
		}
		return nil
	}
	return cmd, publisherID, nil
}

// finish runs after the server exited: it copies a reset request to dataDir and removes the containers.
func (c *devContainer) finish(ctx context.Context, dataDir string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), devEngineTimeout)
	defer cancel()
	if c.resetRequested(ctx) {
		if err := localmode.RequestReset(dataDir); err != nil {
			return err
		}
	}
	return c.cleanup(ctx)
}

// resetRequested looks into the volume through a container that is never started; any doubt keeps the data.
func (c *devContainer) resetRequested(ctx context.Context) bool {
	probe := c.name + "-check"
	if _, err := c.docker(ctx, "create", "--name", probe, "--label", c.label(), "--network", "none",
		"--volume", c.dataVolume()+":"+devContainerData+":ro", c.image, "version"); err != nil {
		return false
	}
	marker := path.Join(devContainerData, filepath.Base(localmode.ResetMarkerPath(devContainerData)))
	_, err := c.docker(ctx, "cp", probe+":"+marker, "-")
	return err == nil
}

// runInstanceCommand runs a control plane host command against the instance st describes, in its container when it has one.
func runInstanceCommand(ctx context.Context, prog string, o devOptions, st localmode.State, lookupEnv func(string) (string, bool), args []string) ([]byte, []byte, error) {
	if st.Container != "" {
		cli, err := engineCLI(st.Engine)
		if err != nil {
			return nil, nil, macNoDocker(err, runtime.GOOS, lookupEnv)
		}
		return devLoginLinkRun(ctx, cli, os.Environ(), append([]string{engineFlag(cli), st.Engine, "exec", st.Container, devServerPath}, args...))
	}
	self, _ := os.Executable()
	bin, err := controlPlaneBinary(prog, o.bin, lookupEnv, self, func(p string) bool { _, e := os.Stat(p); return e == nil }, exec.LookPath)
	if err != nil {
		return nil, nil, err
	}
	return devLoginLinkRun(ctx, bin, controlPlaneEnv(st.DataDir), args)
}

// devSetupLink is localmode.SetupLink for either kind of instance.
func devSetupLink(ctx context.Context, st localmode.State) string {
	if st.Container == "" {
		return localmode.SetupLink(st.DataDir, st.Dashboard)
	}
	ctx, cancel := context.WithTimeout(ctx, devEngineTimeout)
	defer cancel()
	// An error is the normal answer once an admin account exists.
	out, _, err := runInstanceCommand(ctx, "", devOptions{}, st, os.LookupEnv, []string{"setup-token", "--plain"})
	token := strings.TrimSpace(string(out))
	if err != nil || token == "" || strings.ContainsAny(token, " \n") {
		return ""
	}
	return st.Dashboard + "/login#setup=" + token
}

// devServerCommand builds one control plane run and records in st how to reach it.
func (s *devSupervisor) devServerCommand(ctx context.Context, admin localmode.Admin, st *localmode.State) (*exec.Cmd, error) {
	if s.box != nil {
		cmd, publisherID, err := s.box.command(ctx, s.ports)
		st.Container, st.Engine, st.PublisherID = s.box.name, s.box.host, publisherID
		if err == nil {
			rememberEngine(s.opts.dataDir, s.box.host, s.box.dataVolume())
		}
		return cmd, err
	}
	cmd := exec.CommandContext(ctx, s.bin) //nolint:gosec // the binary is the operator's own control plane
	cmd.Env = devChildEnv(os.Environ(), devEnvConfig{DataDir: s.opts.dataDir, Ports: s.ports, Admin: admin, DockerSock: s.sock})
	cmd.Cancel = func() error { return interruptProcess(cmd.Process) }
	return cmd, nil
}

// wipe deletes the instance's data wherever it lives; the caller has stopped it.
func (c *devContainer) wipe(ctx context.Context, dataDir string) error {
	if c != nil {
		if err := c.removeData(ctx); err != nil {
			return err
		}
	}
	return localmode.Wipe(dataDir)
}

func devServerFor(prog string, o devOptions, sock string, stdout io.Writer, lookupEnv func(string) (string, bool)) (string, *devContainer, error) {
	bin, box, err := devServer(prog, o, sock, runtime.GOOS, stdout, lookupEnv)
	if err != nil || box == nil {
		return bin, nil, err
	}
	box.freshEngine = o.freshEngine
	return "", box, box.prepare(context.Background(), o.dataDir, o.reset)
}
