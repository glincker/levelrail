package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/cliupdate"
	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/neterr"
	"github.com/glincker/levelrail/kit/diskspace"
	dockerclient "github.com/moby/moby/client"
)

const (
	envDataDir             = "APP_DATA_DIR"
	envDoctorDiskWarnBytes = "APP_DOCTOR_DISK_WARNING_BYTES"

	localDockerTimeout   = 3 * time.Second
	localDiskWarnBytes   = int64(1) << 30
	localDoctorGroupHost = "host"
)

// localDoctorReport is the offline subset: Docker reachability, disk space and the web ports.
func localDoctorReport(ctx context.Context, lookupEnv func(string) (string, bool)) systemDoctorResource {
	checks := []doctorCheckResource{
		localDockerCheck(ctx, lookupEnv),
		localDiskCheck(lookupEnv),
		localSwapCheck(lookupEnv),
		localPortCheck(ctx, 80),
		localPortCheck(ctx, 443),
	}
	checks = append(checks, localEngineChecks(ctx, lookupEnv)...)
	if runtime.GOOS == "darwin" {
		if c, ok := hostLocalNamesCheck(ctx, lookupEnv); ok {
			checks = append(checks, c)
		}
	}
	if c, ok := localCopiesCheck(lookupEnv); ok {
		checks = append(checks, c)
	}
	ok := true
	for _, c := range checks {
		if c.Status == "fail" {
			ok = false
		}
	}
	return systemDoctorResource{OK: ok, Checks: checks}
}

func localDockerCheck(ctx context.Context, lookupEnv func(string) (string, bool)) doctorCheckResource {
	c := doctorCheckResource{Code: "docker", Name: "Docker daemon", Group: localDoctorGroupHost}
	if runtime.GOOS == "windows" {
		return windowsEngineCheck(ctx, c, lookupEnv)
	}
	return unixEngineCheck(ctx, c, doctorDockerEnv(runtime.GOOS, lookupEnv))
}

func doctorDockerEnv(goos string, lookupEnv func(string) (string, bool)) localmode.DockerEnv {
	env := localmode.RealDockerEnv(goos)
	env.Getenv = func(k string) string { v, _ := lookupEnv(k); return v }
	return env
}

// unixEngineCheck probes the same sockets local mode does, so per-user engines are found.
func unixEngineCheck(ctx context.Context, c doctorCheckResource, env localmode.DockerEnv) doctorCheckResource {
	fail := func(err error) doctorCheckResource {
		c.Status, c.Message, c.Evidence = "fail", "cannot reach the Docker daemon", err.Error()
		lookup := func(k string) (string, bool) { v := env.Getenv(k); return v, v != "" }
		c.Fix = macNoDocker(errors.New(localmode.DockerFix(env.GOOS, nil)), env.GOOS, lookup).Error()
		return c
	}
	sock, err := localmode.DetectDocker(env)
	if err != nil {
		return fail(err)
	}
	client := &http.Client{
		Timeout: localDockerTimeout,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		}},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/version", nil)
	if err != nil {
		c.Status, c.Message = "unknown", err.Error()
		return c
	}
	resp, err := client.Do(req)
	if err != nil {
		return fail(err)
	}
	_ = resp.Body.Close()
	c.Status, c.Message = "ok", "reachable at "+sock
	return c
}

// windowsEngineCheck asks the engine for its OS type, since a Windows containers engine cannot run our images.
func windowsEngineCheck(ctx context.Context, c doctorCheckResource, lookupEnv func(string) (string, bool)) doctorCheckResource {
	env := doctorDockerEnv("windows", lookupEnv)
	host, err := localmode.DetectDocker(env)
	if err != nil {
		c.Status, c.Message, c.Fix = "fail", "no container engine found", err.Error()
		return c
	}
	ctx, cancel := context.WithTimeout(ctx, localDockerTimeout)
	defer cancel()
	cli, err := dockerclient.New(dockerclient.WithHost(host))
	if err != nil {
		c.Status, c.Message = "fail", err.Error()
		return c
	}
	defer func() { _ = cli.Close() }()
	res, err := cli.Info(ctx, dockerclient.InfoOptions{})
	info := res.Info
	switch {
	case err != nil:
		c.Status, c.Message, c.Evidence = "fail", "cannot reach the container engine at "+host, err.Error()
		c.Fix = localmode.DockerFix("windows", nil)
	case info.OSType != "linux":
		c.Status, c.Message = "fail", "the engine at "+host+" runs "+info.OSType+" containers"
		c.Fix = "switch the engine to Linux containers"
	default:
		c.Status, c.Message = "ok", "reachable at "+host
	}
	return c
}

func localDiskCheck(lookupEnv func(string) (string, bool)) doctorCheckResource {
	c := doctorCheckResource{Code: "disk_space", Name: "Disk space", Group: localDoctorGroupHost}
	dir := "/"
	if v, ok := lookupEnv(envDataDir); ok && v != "" {
		dir = v
	}
	free, err := diskspace.Free(dir)
	if err != nil {
		c.Status, c.Message = "unknown", fmt.Sprintf("could not read disk usage of %s: %s", dir, err)
		return c
	}
	warn := localDiskWarnBytes
	if v, ok := lookupEnv(envDoctorDiskWarnBytes); ok {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			warn = n
		}
	}
	c.Evidence = fmt.Sprintf("%s free on the volume holding %s", diskspace.HumanBytes(free), dir)
	if free < warn {
		c.Status = "warn"
		c.Message = fmt.Sprintf("%s free, below the %s warning threshold", diskspace.HumanBytes(free), diskspace.HumanBytes(warn))
		c.Fix = "free disk space; on a running control plane use \"janitor run --dry-run\", then \"janitor run\", which keeps live and rollback images"
		return c
	}
	c.Status, c.Message = "ok", diskspace.HumanBytes(free)+" free"
	return c
}

func localPortCheck(ctx context.Context, port int) doctorCheckResource {
	c := doctorCheckResource{Code: fmt.Sprintf("port_%d", port), Name: fmt.Sprintf("Port %d available", port), Group: "network"}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", fmt.Sprintf(":%d", port))
	switch {
	case err == nil:
		_ = ln.Close()
		c.Status, c.Message = "ok", "available"
	case neterr.AddrInUse(err):
		c.Status, c.Message = "warn", "in use, expected if the control plane or another web server runs on this host"
		c.Fix = portHolderFix(runtime.GOOS, port)
	case errors.Is(err, os.ErrPermission):
		c.Status, c.Message = "unknown", "cannot check without elevated privileges"
	default:
		c.Status, c.Message = "unknown", err.Error()
	}
	return c
}

func portHolderFix(goos string, port int) string {
	p := strconv.Itoa(port)
	cmd := "ss -ltnp 'sport = :" + p + "'"
	switch goos {
	case "darwin":
		cmd = "lsof -nP -iTCP:" + p + " -sTCP:LISTEN"
	case "windows":
		cmd = "netstat -ano | findstr :" + p
	}
	return "if the control plane is not running here, find the holder with: " + cmd
}

// doctorExtras are context lines printed after the checks; each is omitted when it cannot be known.
type doctorExtras struct {
	// Prog names this binary in printed next-step commands.
	Prog           string           `json:"-"`
	CLIUpdate      *doctorCLIUpdate `json:"cli_update,omitempty"`
	WarmBaseImages *doctorWarmBase  `json:"warm_base_images,omitempty"`
}

type doctorCLIUpdate struct {
	Current         string `json:"current"`
	Latest          string `json:"latest"`
	CheckedHoursAgo int    `json:"checked_hours_ago"`
	UpdateAvailable bool   `json:"update_available"`
}

type doctorWarmBase struct {
	Enabled bool `json:"enabled"`
	Count   int  `json:"count"`
}

// doctorCLIUpdateState reads only the cached update check, never the network.
func doctorCLIUpdateState(prog string, now time.Time) *doctorCLIUpdate {
	dir, err := configDir(prog)
	if err != nil {
		return nil
	}
	cur := localVersionInfo().Version
	latest, at, ok := cliupdate.Hinter{Current: cur, Dir: dir}.Cached()
	if !ok {
		return nil
	}
	return &doctorCLIUpdate{Current: cur, Latest: latest, CheckedHoursAgo: max(0, int(now.Sub(at)/time.Hour)), UpdateAvailable: cliupdate.Newer(cur, latest)}
}

// doctorWarmBaseState reads build.warm_base_images live; nil when it cannot be read.
func doctorWarmBaseState(ctx context.Context, client *Client) *doctorWarmBase {
	st, err := client.GetRuntimeSetting(ctx, "build.warm_base_images")
	if err != nil {
		return nil
	}
	n := 0
	switch v := st.Value.(type) {
	case string:
		for _, p := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == '\n' }) {
			if strings.TrimSpace(p) != "" {
				n++
			}
		}
	case []any:
		for _, e := range v {
			if s, ok := e.(string); ok && strings.TrimSpace(s) != "" {
				n++
			}
		}
	case nil:
	default:
		return nil
	}
	return &doctorWarmBase{Enabled: n > 0, Count: n}
}

func printDoctorExtras(out io.Writer, ex doctorExtras) {
	if u := ex.CLIUpdate; u != nil {
		_, _ = fmt.Fprintf(out, "\nCLI %s, latest %s, checked %dh ago\n", u.Current, u.Latest, u.CheckedHoursAgo)
	}
	if w := ex.WarmBaseImages; w != nil {
		if !w.Enabled {
			_, _ = fmt.Fprintln(out, "Base image warming: off (build.warm_base_images is empty)")
		} else {
			_, _ = fmt.Fprintf(out, "Base image warming: %d images configured. The control plane node itself is skipped; warming only pulls on remote build nodes (BuildKit handles the local one).\n", w.Count)
		}
	}
}
