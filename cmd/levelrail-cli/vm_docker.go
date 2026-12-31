package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/guest"
	"github.com/glincker/levelrail/internal/vmruntime/lima"
)

const (
	vmDockerContext = "levelrail"
	vmWatchLog      = "watch.log"
	// vmAutostartLogName is written by launchd, see vm autostart.
	vmAutostartLogName = "autostart.log"
	vmWatchOwner       = "watch.owner"
	// Each watcher holds a lock on its own file for as long as it lives.
	vmWatchLockPrefix = "watch.lock-"
	// A host check older than this many intervals means nobody is rechecking.
	vmStaleIntervals = 2

	dockerReducedNote = "host Docker access on, isolation reduced: containers started from the Mac's docker CLI skip the deploy rules, and a privileged one can read VM data, remove the firewall and fake the isolation checks"
)

var errDockerCLIMissing = errors.New("docker CLI not found on PATH; install it or run the printed command where it is")

func (e *vmEnv) dockerSocketPath() string { return lima.DockerSocketPath(e.instanceDir()) }

// socketActive reports whether a running VM exposes the socket, whatever the stored setting says now.
func (e *vmEnv) socketActive(s vmruntime.Settings, running bool) bool {
	// ref: f3a03cbabbf2
	if !running {
		return false
	}
	if s.Applied != nil && s.Applied.DockerSocket {
		return true
	}
	// Covers a start that was interrupted before it recorded what it applied.
	_, err := os.Lstat(e.dockerSocketPath())
	return err == nil
}

// prepareSocketDir keeps the socket folder private, and drops a leftover socket before a start.
func (e *vmEnv) prepareSocketDir(on bool) error {
	sock := e.dockerSocketPath()
	if err := os.Remove(sock); err != nil && !os.IsNotExist(err) {
		return err
	}
	if !on {
		return nil
	}
	dir := filepath.Dir(sock)
	if err := os.MkdirAll(dir, limaHomeMode); err != nil {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s must be a real directory", dir)
	}
	return os.Chmod(dir, limaHomeMode)
}

func (e *vmEnv) markStarting(until time.Time) error {
	return e.updateSettings(func(cur *vmruntime.Settings) { cur.StartingUntil = until.UTC().Format(time.RFC3339) })
}

func (e *vmEnv) clearStarting() {
	_ = e.updateSettings(func(cur *vmruntime.Settings) { cur.StartingUntil = "" })
}

// starting trusts the marker only while a live process holds the lifecycle lock, which the OS
// drops when it dies, and only up to the boot deadline.
func (e *vmEnv) starting(s vmruntime.Settings) bool {
	t, err := time.Parse(time.RFC3339, s.StartingUntil)
	if err != nil || !time.Now().Before(t) {
		return false
	}
	_, held := vmruntime.CurrentOperation(vmruntime.LifecyclePath(e.dataDir))
	return held
}

// guardSocket records a pass for the boot check of this boot and makes sure the watcher runs.
func (e *vmEnv) guardSocket(stdout io.Writer) error {
	if err := e.recordRecheck("pass", "boot check"); err != nil {
		return err
	}
	if err := e.ensureWatch(); err != nil {
		return fmt.Errorf("could not start the isolation watcher: %w", err)
	}
	_, _ = fmt.Fprintf(stdout, "Warning: %s.\n", dockerReducedNote)
	return nil
}

func (e *vmEnv) watchLockPath(id string) string {
	return filepath.Join(e.dataDir, vmWatchLockPrefix+filepath.Base(id))
}

func (e *vmEnv) watchOwnerID() string {
	raw, err := os.ReadFile(filepath.Join(e.dataDir, vmWatchOwner))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// lockHeld reports whether a live process holds the lock file at path.
func lockHeld(path string) bool {
	f, err := os.OpenFile(path, os.O_RDWR, 0) //nolint:gosec // our data dir
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	return !vmruntime.TryLockFile(f)
}

// ensureWatch starts a watcher unless a live one owns the VM.
func (e *vmEnv) ensureWatch() error {
	if id := e.watchOwnerID(); id != "" && lockHeld(e.watchLockPath(id)) {
		return nil
	}
	return e.startWatch()
}

// claimWatch makes this process the owning watcher. The returned func releases it.
func (e *vmEnv) claimWatch(id string) (func(), error) {
	path := e.watchLockPath(id)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, vmFileMode) //nolint:gosec // our data dir
	if err != nil {
		return nil, err
	}
	release := func() { _ = f.Close(); _ = os.Remove(path) }
	if err := vmruntime.LockFile(f); err != nil {
		release()
		return nil, err
	}
	// A watcher that was killed leaves its lock file behind.
	if old := e.watchOwnerID(); old != "" && !lockHeld(e.watchLockPath(old)) {
		_ = os.Remove(e.watchLockPath(old))
	}
	if err := os.WriteFile(filepath.Join(e.dataDir, vmWatchOwner), []byte(id), vmFileMode); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

func (e *vmEnv) recordRecheck(result, detail string) error {
	return e.updateSettings(func(cur *vmruntime.Settings) {
		cur.LastRecheck = &vmruntime.Recheck{At: time.Now().UTC().Format(time.RFC3339), Result: result, Detail: detail}
	})
}

// hostCheck runs a fresh copy of the self-check, so editing the guest's own copy or its status
// file changes nothing. Root in the guest can still fake what the tools report.
func (e *vmEnv) hostCheck(ctx context.Context, s vmruntime.Settings) (guest.Status, error) {
	// An interrupted start may not have recorded the socket yet; the stored settings describe it then.
	if s.Applied != nil && s.Applied.DockerSocket {
		s.Shares, s.RecheckSec = s.Applied.Shares, s.Applied.RecheckSec
	}
	opts := s.ToLima().Guest
	opts.DockerSocket = true
	if s.Applied != nil {
		opts.Network.Allowed = s.Applied.Network.Pairs()
	}
	script, err := guest.CheckScript(opts)
	if err != nil {
		return guest.Status{}, err
	}
	// The script exits non-zero on a failed check but still prints the result.
	out, runErr := e.runGuestScript(ctx, "lr-host-recheck-", script)
	boot, err := e.bootID(ctx)
	if err != nil {
		return guest.Status{}, err
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	st, err := guest.ParseStatus([]byte(lines[len(lines)-1]), boot)
	if err != nil {
		return guest.Status{}, errors.Join(err, runErr)
	}
	return st, nil
}

func failedChecks(st guest.Status) string {
	var names []string
	for _, c := range st.Checks {
		if c.Result != "pass" {
			names = append(names, c.Name)
		}
	}
	if len(names) == 0 {
		return "result " + st.Result
	}
	return strings.Join(names, ", ")
}

// confirmedStopped is false when limactl cannot say, unlike isRunning.
func (e *vmEnv) confirmedStopped(ctx context.Context) bool {
	inst, err := e.instance(ctx)
	return err == nil && (inst == nil || inst.Status != "Running")
}

// stopUnsafe records why and stops the VM from the host, which needs nothing from the guest.
func (e *vmEnv) stopUnsafe(ctx context.Context, why string) error {
	_ = e.recordRecheck("fail", why)
	e.failClosed(ctx)
	if !e.confirmedStopped(context.WithoutCancel(ctx)) {
		return fmt.Errorf("isolation recheck failed (%s) AND THE VM COULD NOT BE CONFIRMED STOPPED; run `"+cliProg+" vm stop` now", why)
	}
	_ = os.Remove(e.dockerSocketPath())
	e.endWatch()
	return fmt.Errorf("isolation recheck failed (%s); the VM was stopped", why)
}

func sameNetwork(a, b vmruntime.Settings) bool {
	return a.Applied != nil && b.Applied != nil && slices.Equal(a.Applied.Network.Pairs(), b.Applied.Network.Pairs())
}

// recheck runs the host side isolation check while the socket is open. Anything other than a pass,
// including a check that cannot run, stops the VM.
func (e *vmEnv) recheck(ctx context.Context, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	s, err := e.load()
	if err != nil {
		return err
	}
	inst, err := e.instance(ctx)
	if err != nil {
		return err
	}
	if !e.socketActive(s, inst != nil && inst.Status == "Running") {
		_, _ = fmt.Fprintln(stdout, "Host Docker access is not active; nothing to recheck.")
		return nil
	}
	// A killed start or a lost watcher must not leave the socket unwatched.
	if err := e.ensureWatch(); err != nil {
		_, _ = fmt.Fprintf(stdout, "Warning: could not start the isolation watcher: %v\n", err)
	}
	if e.starting(s) {
		_, _ = fmt.Fprintln(stdout, "A start is in progress; it runs its own check.")
		return nil
	}
	timeout, err := vmruntime.BootTimeout(lookupEnv)
	if err != nil {
		return err
	}
	var st guest.Status
	// One retry for a check that did not run at all; a reported failure is final.
	for attempt := 0; attempt < 2; attempt++ {
		cctx, cancel := context.WithTimeout(ctx, timeout)
		st, err = e.hostCheck(cctx, s)
		cancel()
		if err == nil && !st.Passed() && attempt == 0 {
			// The list of private hosts may have changed while this check ran.
			if cur, lerr := e.load(); lerr == nil && !sameNetwork(cur, s) {
				s = cur
				continue
			}
		}
		if err == nil || ctx.Err() != nil {
			break
		}
		e.sleep(vmPollInterval)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil && st.Passed() && slices.ContainsFunc(st.Checks, func(c guest.Check) bool { return c.Name == "docker_socket" }) {
		if err := e.recordRecheck("pass", ""); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(stdout, "Isolation recheck passed.")
		return nil
	}
	// A stop or restart that happened meanwhile is not a failure.
	if cur, lerr := e.load(); lerr == nil && (e.starting(cur) || e.confirmedStopped(ctx)) {
		return nil
	}
	why := "the check could not run"
	if err == nil {
		why = failedChecks(st)
	}
	return e.stopUnsafe(ctx, why)
}

// watch rechecks on the interval until the VM stops, a newer watcher starts, or neither the socket nor
// a private host is open.
// It may start before the VM does: while a start is in progress it only waits for it to end.
func (e *vmEnv) watch(ctx context.Context, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	me := strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	release, err := e.claimWatch(me)
	if err != nil {
		return err
	}
	defer release()
	timeout, err := vmruntime.BootTimeout(lookupEnv)
	if err != nil {
		return err
	}
	wasStarting, guardFailed, listFails := false, false, 0
	for {
		s, err := e.load()
		if err != nil {
			return err
		}
		interval := s.RecheckInterval()
		if s.Applied != nil && s.Applied.RecheckSec > 0 {
			interval = s.Applied.RecheckSec
		}
		wait := time.Duration(interval) * time.Second
		switch {
		case e.starting(s):
			wait = vmPollInterval
		case wasStarting:
			wait = 0 // check as soon as the start is over
		case listFails > 0 || guardFailed:
			wait /= time.Duration(s.ListErrorLimit(lookupEnv))
		}
		if wait > 0 {
			e.sleep(wait)
		}
		if e.watchOwnerID() != me || ctx.Err() != nil {
			return nil
		}
		if s, err = e.load(); err != nil {
			return err
		}
		if wasStarting = e.starting(s); wasStarting {
			continue
		}
		// Needs no VM listing, so it also works while limactl does not.
		gerr := e.guardOwn(ctx, stdout)
		if guardFailed = gerr != nil; guardFailed {
			if e.confirmedStopped(ctx) {
				return gerr
			}
			_, _ = fmt.Fprintf(stdout, "%s %v\n", time.Now().UTC().Format(time.RFC3339), gerr)
		}
		lctx, cancel := context.WithTimeout(ctx, timeout)
		inst, err := e.instance(lctx)
		cancel()
		if err != nil {
			listFails++
			_, _ = fmt.Fprintf(stdout, "%s cannot list the VM (%d in a row): %v\n", time.Now().UTC().Format(time.RFC3339), listFails, err)
			if listFails < s.ListErrorLimit(lookupEnv) || !e.socketActive(s, true) {
				continue
			}
			// Unknown state with the socket open is not safe to leave running.
			serr := e.stopUnsafe(ctx, fmt.Sprintf("the VM could not be listed %d times in a row", listFails))
			if e.confirmedStopped(ctx) {
				return serr
			}
			_, _ = fmt.Fprintf(stdout, "%s %v\n", time.Now().UTC().Format(time.RFC3339), serr)
			continue
		}
		listFails = 0
		running := inst != nil && inst.Status == "Running"
		if !e.socketActive(s, running) {
			// A command may have opened a host, or a start begun, since the settings were read.
			if s, err = e.load(); err != nil {
				return err
			}
			if wasStarting = e.starting(s); wasStarting {
				continue
			}
			if running && len(openPairs(s)) > 0 {
				continue
			}
			return nil
		}
		// A failed stop keeps the watcher alive to try again.
		if err := e.recheck(ctx, stdout, lookupEnv); err != nil {
			if e.confirmedStopped(ctx) {
				return err
			}
			_, _ = fmt.Fprintf(stdout, "%s %v\n", time.Now().UTC().Format(time.RFC3339), err)
		}
	}
}

// endWatch tells a running watcher to exit at its next wake.
func (e *vmEnv) endWatch() { _ = os.Remove(filepath.Join(e.dataDir, vmWatchOwner)) }

type vmDockerStatus struct {
	Enabled     bool               `json:"enabled"` // stored setting
	Active      bool               `json:"active"`  // exposed by the running VM
	HostPath    string             `json:"host_path"`
	RecheckSec  int                `json:"recheck_seconds"`
	LastRecheck *vmruntime.Recheck `json:"last_recheck,omitempty"`
	Stale       bool               `json:"recheck_stale,omitempty"`
}

// dockerStatus fills the report and stops a VM whose guest already reports a failed check.
func (e *vmEnv) dockerStatus(ctx context.Context, r *vmStatusReport, s vmruntime.Settings, running bool) error {
	d := vmDockerStatus{Enabled: s.DockerSocket, Active: e.socketActive(s, running), HostPath: e.dockerSocketPath(), RecheckSec: s.RecheckInterval(), LastRecheck: s.LastRecheck}
	if d.Active && s.Applied != nil && s.Applied.RecheckSec > 0 {
		d.RecheckSec = s.Applied.RecheckSec
	}
	// The guest's own result is trusted only to fail: its timer marks problems between host checks.
	if d.Active && r.Isolation == "fail" && !e.starting(s) {
		err := e.stopUnsafe(ctx, "the guest reported a failed check")
		if !e.confirmedStopped(ctx) {
			return err
		}
		r.State, d.Active = "stopped", false
		if cur, lerr := e.load(); lerr == nil {
			d.LastRecheck = cur.LastRecheck
		}
	}
	if d.Active {
		last := time.Time{}
		if d.LastRecheck != nil {
			last, _ = time.Parse(time.RFC3339, d.LastRecheck.At)
		}
		d.Stale = time.Since(last) > time.Duration(vmStaleIntervals*d.RecheckSec)*time.Second
		r.Forwards = append(r.Forwards, "unix socket "+d.HostPath+" -> guest Docker engine")
		if err := e.ensureWatch(); err != nil {
			r.Notes = append(slices.Clone(r.Notes), "the isolation watcher could not be started: "+err.Error())
		}
	}
	if d.Enabled || d.Active {
		r.Notes = append(slices.Clone(r.Notes), dockerReducedNote)
	}
	r.DockerSocket = d
	return nil
}

func (d vmDockerStatus) lines() []string {
	state := "off"
	switch {
	case d.Active:
		state = "ON, isolation reduced (" + d.HostPath + ")"
	case d.Enabled:
		state = "on at the next start, isolation will be reduced"
	}
	out := []string{"Host Docker access: " + state}
	if x := d.LastRecheck; x != nil && (d.Enabled || d.Active || x.Result == "fail") {
		out = append(out, fmt.Sprintf("Recheck:    %s at %s %s", x.Result, x.At, x.Detail))
	}
	if d.Stale {
		out = append(out, "Warning:    no recent host isolation check; run `"+cliProg+" vm recheck`, or restart the VM to bring the watcher back")
	}
	return out
}

func (e *vmEnv) setDockerSocket(ctx context.Context, value string, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	on, err := vmruntime.ParseOnOff(value)
	if err != nil {
		return fmt.Errorf("docker-socket: %w", err)
	}
	l, err := e.limits(lookupEnv)
	if err != nil {
		return err
	}
	var s vmruntime.Settings
	if err := e.mutate(func(cur *vmruntime.Settings) error {
		cur.DockerSocket = on
		s = *cur
		return cur.Validate(l)
	}); err != nil {
		return err
	}
	if on {
		_, _ = fmt.Fprintf(stdout, "docker-socket on. ISOLATION IS REDUCED: %s.\nThe host rechecks every %d seconds and stops the VM if a check fails. See `"+cliProg+" vm docker-context`.\n", dockerReducedNote, s.RecheckInterval())
	} else {
		_, _ = fmt.Fprintf(stdout, "docker-socket off. A running VM keeps the socket until it is restarted. A docker context you created stays; remove it with `docker context rm %s`.\n", vmDockerContext)
	}
	e.printRestartHint(ctx, stdout)
	return nil
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// dockerContext prints, or with apply creates or repoints, the context. It never switches the current one.
func (e *vmEnv) dockerContext(ctx context.Context, apply bool, stdout io.Writer) error {
	s, err := e.load()
	if err != nil {
		return err
	}
	if !s.DockerSocket {
		return errors.New("host Docker access is off; turn it on with `" + cliProg + " vm set docker-socket on` (it reduces isolation)")
	}
	sock := e.dockerSocketPath()
	host := "host=unix://" + sock
	_, _ = fmt.Fprintf(stdout, "Warning: %s.\nHost Docker socket: %s\n", dockerReducedNote, sock)
	if !e.socketActive(s, e.isRunning(ctx)) {
		_, _ = fmt.Fprintln(stdout, "The socket appears after the next `"+cliProg+" vm start`.")
	}
	if !apply {
		_, _ = fmt.Fprintf(stdout, "Create a context (your current context stays as it is):\n  docker context create %s --docker %s\n", vmDockerContext, shellQuote(host))
	} else if err := e.applyDockerContext(ctx, "unix://"+sock, stdout); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Use it per command: docker --context %s ps\nPorts published by those containers are not forwarded to this Mac.\n", vmDockerContext)
	return nil
}

// removeDockerContext drops our context once its socket is deleted. Failures warn and never fail the delete.
func (e *vmEnv) removeDockerContext(ctx context.Context, stdout io.Writer) {
	if e.docker == nil {
		return
	}
	last := func(args ...string) (string, error) {
		out, err := e.docker(ctx, args...)
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		return strings.TrimSpace(lines[len(lines)-1]), err
	}
	// No docker CLI or no such context: nothing to clean, so stay silent.
	host, err := last("context", "inspect", vmDockerContext, "--format", "{{.Endpoints.docker.Host}}")
	if err != nil || host != "unix://"+e.dockerSocketPath() {
		return
	}
	warn := func(err error) {
		_, _ = fmt.Fprintf(stdout, "Could not remove the docker context %q (%v). Remove it with `docker context use default && docker context rm %s`.\n", vmDockerContext, err, vmDockerContext)
	}
	current, err := last("context", "show")
	if err != nil {
		warn(err)
		return
	}
	if current == vmDockerContext {
		// From the env var, `context use` would overwrite a selection that is not ours.
		if os.Getenv("DOCKER_CONTEXT") == vmDockerContext {
			warn(errors.New("DOCKER_CONTEXT selects it"))
			return
		}
		// Docker keeps no history of the earlier selection, so default is the fallback.
		if _, err := last("context", "use", "default"); err != nil {
			warn(err)
			return
		}
		_, _ = fmt.Fprintln(stdout, "Switched the current docker context to \"default\".")
	}
	if _, err := last("context", "rm", vmDockerContext); err != nil {
		warn(err)
		return
	}
	_, _ = fmt.Fprintf(stdout, "Removed the docker context %q.\n", vmDockerContext)
}

// applyDockerContext only repoints a context that already leads to a Levelrail VM socket.
func (e *vmEnv) applyDockerContext(ctx context.Context, endpoint string, stdout io.Writer) error {
	verb, done := "create", "Created the docker context %q. Your current context was not changed.\n"
	// A failed inspect falls through to create, which never overwrites an existing context.
	out, err := e.docker(ctx, "context", "inspect", vmDockerContext, "--format", "{{.Endpoints.docker.Host}}")
	if err == nil {
		// Output is combined with stderr, so warnings can come before the host.
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		current := strings.TrimSpace(lines[len(lines)-1])
		if current == endpoint {
			_, _ = fmt.Fprintf(stdout, "The docker context %q is already set up.\n", vmDockerContext)
			return nil
		}
		ours := "/" + lima.DockerSocketPath(vmInstance)
		if !strings.HasPrefix(current, "unix://") || !strings.HasSuffix(current, ours) {
			return fmt.Errorf("the docker context %q already points at %q, which is not a Levelrail VM; it was left as it is (remove or rename it, then retry)", vmDockerContext, current)
		}
		verb, done = "update", "Updated the docker context %q to the new socket path. Your current context was not changed.\n"
	}
	if out, err := e.docker(ctx, "context", verb, vmDockerContext, "--docker", "host="+endpoint); err != nil {
		return fmt.Errorf("docker context %s: %w: %s", verb, err, strings.TrimSpace(string(out)))
	}
	_, _ = fmt.Fprintf(stdout, done, vmDockerContext)
	return nil
}
