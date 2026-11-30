//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/glincker/levelrail/internal/fsacl"
)

// The service runs as LocalSystem: creating the wintun adapter and opening
// Docker Desktop's pipe need it, which ADR 093 accepts only with the docker guard on.
const (
	// serviceName matches agentupdate.DefaultServiceName, which self-update restarts.
	serviceName        = "levelrail-agent"
	serviceDisplayName = "Levelrail node agent"
	serviceDescription = "Connects this machine to a Levelrail control plane and runs its apps in Docker."
	serviceLogName     = "levelrail-agent.log"
	serviceLogMaxBytes = 20 << 20
	serviceStopWait    = 30 * time.Second
	serviceDrainWait   = 20 * time.Second
)

// windowsDefaultIdentityFile puts the identity under %ProgramData%: a
// service starts in System32, so the relative default would land there.
func windowsDefaultIdentityFile(getenv func(string) string) string {
	base := getenv("ProgramData")
	if base == "" {
		base = `C:\ProgramData`
	}
	return filepath.Join(base, "Levelrail", "agent", "levelrail-agent-identity.json")
}

func defaultIdentityPath() string { return windowsDefaultIdentityFile(os.Getenv) }

// prepareStateDir makes the identity's folder private on every start: a
// real folder, owned by SYSTEM, Administrators or the agent user, with the
// private DACL. For the default path the Levelrail folder above it too.
func prepareStateDir() error {
	agentDir := filepath.Dir(identityFilePath())
	dirs := []string{agentDir}
	if os.Getenv("APP_AGENT_IDENTITY_FILE") == "" {
		dirs = []string{filepath.Dir(agentDir), agentDir}
	} else if err := os.MkdirAll(filepath.Dir(agentDir), 0o700); err != nil {
		return fmt.Errorf("create state folder parent: %w", err)
	}
	for _, dir := range dirs {
		if err := fsacl.MkdirPrivate(dir); err != nil {
			return err
		}
	}
	return nil
}

// checkInstallLocation refuses to register a LocalSystem service whose exe a
// non-admin could replace; Program Files is admin-only by default.
func checkInstallLocation(exe string) error {
	pf, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return fmt.Errorf("locate Program Files: %w", err)
	}
	rel, err := filepath.Rel(pf, exe)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return fmt.Errorf("%s is outside %s: copy it to %s and run install from there, so only administrators can replace the binary the service runs as SYSTEM", exe, pf, filepath.Join(pf, "Levelrail", "levelrail-agent.exe"))
	}
	return nil
}

func runServiceCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		_, _ = fmt.Fprintln(stderr, "usage: levelrail-agent service install|uninstall|start|stop")
		return 2
	}
	var err error
	switch args[0] {
	case "install":
		err = installService(stdout)
	case "uninstall":
		err = uninstallService()
	case "start":
		err = withService(func(s *mgr.Service) error { return s.Start() })
	case "stop":
		err = withService(stopService)
	default:
		_, _ = fmt.Fprintf(stderr, "unknown service command %q: want install, uninstall, start or stop\n", args[0])
		return 2
	}
	if err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			_, _ = fmt.Fprintln(stderr, "service: access denied, run this from an elevated (Administrator) terminal")
		} else {
			_, _ = fmt.Fprintf(stderr, "service %s: %v\n", args[0], err)
		}
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "service %s: done\n", args[0])
	return 0
}

// installService enrolls first when a join token is set, so the one-time
// token is spent here and never stored in the service's registry environment.
func installService(stdout io.Writer) error {
	env := serviceEnvironment(os.Environ(), filepath.Abs)
	if !hasEnv(env, "APP_CONTROL_PLANE_ADDR") {
		return errors.New("APP_CONTROL_PLANE_ADDR must be set in this terminal; install copies the agent's APP_* settings into the service")
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate this executable: %w", err)
	}
	if err := checkInstallLocation(exe); err != nil {
		return err
	}
	// Access and an existing service are checked before enrolling, so a
	// refused install never spends the one-time join token.
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	if existing, err := m.OpenService(serviceName); err == nil {
		_ = existing.Close()
		return fmt.Errorf("service %s is already installed; run uninstall first", serviceName)
	}
	if err := prepareStateDir(); err != nil {
		return fmt.Errorf("state folder: %w", err)
	}
	if os.Getenv("APP_JOIN_TOKEN") != "" {
		logger := slog.New(slog.NewTextHandler(stdout, nil))
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if _, err := loadOrEnroll(ctx, os.Getenv("APP_CONTROL_PLANE_ADDR"), identityFilePath(), logger); err != nil {
			return fmt.Errorf("enroll before install: %w", err)
		}
		_, _ = fmt.Fprintf(stdout, "enrolled; the identity is saved in %s, so a retried install needs no join token\n", filepath.Dir(identityFilePath()))
	} else if _, err := os.Stat(identityFilePath()); err != nil {
		_, _ = fmt.Fprintf(stdout, "warning: no identity at %s and APP_JOIN_TOKEN is not set; the service will fail until this node enrolls\n", identityFilePath())
	}
	s, err := m.CreateService(serviceName, exe, mgr.Config{
		DisplayName:      serviceDisplayName,
		Description:      serviceDescription,
		StartType:        mgr.StartAutomatic,
		DelayedAutoStart: true,
	})
	if err != nil {
		return fmt.Errorf("create service: %w", err)
	}
	defer func() { _ = s.Close() }()
	if err := configureService(s, env); err != nil {
		// A half-configured service would start without its settings; remove it.
		_ = s.Delete()
		return err
	}
	_, _ = fmt.Fprintf(stdout, "installed %s; identity and logs live in %s\n", serviceName, filepath.Dir(identityFilePath()))
	return nil
}

// configureService sets restart on failure, including a non-zero exit (SCM
// only counts crashes otherwise), and the service's environment.
func configureService(s *mgr.Service, env []string) error {
	if err := s.SetRecoveryActions(serviceRecoveryActions(), uint32((24 * time.Hour).Seconds())); err != nil {
		return fmt.Errorf("set recovery actions: %w", err)
	}
	if err := s.SetRecoveryActionsOnNonCrashFailures(true); err != nil {
		return fmt.Errorf("enable recovery on error exits: %w", err)
	}
	return setServiceEnvironment(env)
}

// serviceRecoveryActions restarts a crashed agent, backing off so a node that
// cannot reach Docker yet (Docker Desktop still starting) is not hammered.
func serviceRecoveryActions() []mgr.RecoveryAction {
	return []mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 2 * time.Minute},
	}
}

// setServiceEnvironment writes the service's own environment block, which
// SCM reads from the service key's Environment value at start.
func setServiceEnvironment(env []string) error {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+serviceName, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open service registry key: %w", err)
	}
	defer func() { _ = k.Close() }()
	if err := k.SetStringsValue("Environment", env); err != nil {
		return fmt.Errorf("write service environment: %w", err)
	}
	return nil
}

func uninstallService() error {
	return withService(func(s *mgr.Service) error {
		if err := stopService(s); err != nil {
			return err
		}
		return s.Delete()
	})
}

func withService(fn func(*mgr.Service) error) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("open service %s (is it installed?): %w", serviceName, err)
	}
	defer func() { _ = s.Close() }()
	return fn(s)
}

// stopService asks the service to stop and waits for it; an already
// stopped service counts as success.
func stopService(s *mgr.Service) error {
	st, err := s.Control(svc.Stop)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			return nil
		}
		return fmt.Errorf("stop: %w", err)
	}
	deadline := time.Now().Add(serviceStopWait)
	for st.State != svc.Stopped {
		if time.Now().After(deadline) {
			return fmt.Errorf("stop: service did not stop within %s", serviceStopWait)
		}
		time.Sleep(300 * time.Millisecond)
		if st, err = s.Query(); err != nil {
			return fmt.Errorf("stop: query: %w", err)
		}
	}
	return nil
}

// runAsServiceIfNeeded runs the agent under the service control manager when
// SCM started this process, and reports whether it did.
func runAsServiceIfNeeded(run func(context.Context, *slog.Logger) error) (bool, int) {
	inService, err := svc.IsWindowsService()
	if err != nil || !inService {
		return false, 0
	}
	logger, closeLog := serviceLogger()
	defer closeLog()
	slog.SetDefault(logger)
	if err := svc.Run(serviceName, &agentService{run: run, logger: logger}); err != nil {
		logger.Error("service run", slog.String("error", err.Error()))
		return true, 1
	}
	return true, 0
}

// serviceLogger writes to a file next to the identity, since a service has
// no console; the previous file is kept once it passes serviceLogMaxBytes.
func serviceLogger() (*slog.Logger, func()) {
	if err := prepareStateDir(); err != nil {
		return slog.New(slog.NewTextHandler(io.Discard, nil)), func() {}
	}
	path := filepath.Join(filepath.Dir(identityFilePath()), serviceLogName)
	if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() && info.Size() > serviceLogMaxBytes {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // fixed name under the agent's own state dir
	if err != nil {
		return slog.New(slog.NewTextHandler(io.Discard, nil)), func() {}
	}
	if err := fsacl.SingleLink(f); err != nil {
		_ = f.Close()
		return slog.New(slog.NewTextHandler(io.Discard, nil)), func() {}
	}
	if err := fsacl.Protect(path); err != nil {
		_ = f.Close()
		return slog.New(slog.NewTextHandler(io.Discard, nil)), func() {}
	}
	level, _ := parseLogLevel(os.Getenv(envLogLevel))
	return slog.New(slog.NewTextHandler(f, &slog.HandlerOptions{Level: level})), func() { _ = f.Close() }
}

type agentService struct {
	run    func(context.Context, *slog.Logger) error
	logger *slog.Logger
}

// Execute runs the agent until SCM asks it to stop or shut down; a failed
// run exits non-zero so the recovery actions restart it.
func (a *agentService) Execute(_ []string, req <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- a.run(ctx, a.logger) }()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case err := <-done:
			if err != nil {
				a.logger.Error("exited with error", slog.String("error", err.Error()))
				return true, 1
			}
			return false, 0
		case c := <-req:
			switch c.Cmd {
			case svc.Interrogate:
				status <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				cancel()
				select {
				case err := <-done:
					if err != nil {
						a.logger.Warn("agent stopped with error", slog.String("error", err.Error()))
					}
				case <-time.After(serviceDrainWait):
					a.logger.Warn("agent did not stop in time, exiting anyway", slog.Duration("waited", serviceDrainWait))
				}
				return false, 0
			}
		}
	}
}
