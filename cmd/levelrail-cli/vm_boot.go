package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/guest"
	"github.com/glincker/levelrail/internal/vmruntime/lima"
)

const (
	vmProgressEvery   = 15 * time.Second
	vmProgressTimeout = 10 * time.Second
	vmReadGrace       = 5 * time.Second
	vmRecreateWord    = "recreate"
)

var errNotConfirmed = errors.New("nothing deleted; add --yes to confirm")

// bootClock is the boot window of one start. It moves past its base only while progress is
// seen, and never past start plus the maximum, so an unchecked guest is always stopped.
type bootClock struct {
	mu                   sync.Mutex
	now                  func() time.Time
	began, deadline      time.Time
	hard, progressed     time.Time
	stall                time.Duration
	signature, stageSeen string
	extended             func(time.Time)
}

func (e *vmEnv) clockNow() time.Time {
	// ref: 71daeeedca68
	if e.now != nil {
		return e.now()
	}
	return time.Now()
}

func (e *vmEnv) newClock(w vmruntime.BootWindow) *bootClock {
	t := e.clockNow()
	return &bootClock{now: e.clockNow, began: t, deadline: t.Add(w.Base), hard: t.Add(w.Max), stall: w.Stall}
}

func (e *vmEnv) fixedClock(deadline time.Time) *bootClock {
	return &bootClock{now: e.clockNow, began: e.clockNow(), deadline: deadline, hard: deadline}
}

func (c *bootClock) current() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.deadline
}

func (c *bootClock) limit() time.Duration { return c.current().Sub(c.began).Round(time.Second) }

// readBy bounds one guest read in wall time, so a hung shell cannot outlive the window.
func (c *bootClock) readBy(now time.Time) time.Time {
	return time.Now().Add(max(c.current().Sub(now), 0) + vmReadGrace)
}

func (c *bootClock) observe(signature string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if signature != "" && signature != c.signature {
		c.signature, c.progressed = signature, c.now()
	}
}

// expired reports the end of the window, first extending it when progress is recent.
func (c *bootClock) expired() bool {
	c.mu.Lock()
	now := c.now()
	if !now.After(c.deadline) {
		c.mu.Unlock()
		return false
	}
	if c.stall <= 0 || !now.Before(c.hard) || c.progressed.IsZero() || now.Sub(c.progressed) > c.stall {
		c.mu.Unlock()
		return true
	}
	next := now.Add(c.stall)
	if next.After(c.hard) {
		next = c.hard
	}
	c.deadline = next
	extended := c.extended
	c.mu.Unlock()
	if extended != nil {
		extended(next)
	}
	return false
}

// follow reads how far provisioning got. It does nothing for a fixed window.
func (c *bootClock) follow(ctx context.Context, e *vmEnv) error {
	if c.stall <= 0 {
		return nil
	}
	pctx, cancel := context.WithTimeout(ctx, vmProgressTimeout)
	defer cancel()
	out, err := e.runner.Run(pctx, append([]string{"shell", vmInstance, "--"}, guest.ProgressCommand()...)...)
	if err != nil {
		return nil //nolint:nilerr // the guest shell is not up yet
	}
	c.observe(string(out))
	boot, err := e.bootID(pctx)
	if err != nil {
		return nil //nolint:nilerr // as above
	}
	stage, failed := guest.ParseStage(out, boot)
	if stage == "" {
		return nil
	}
	c.mu.Lock()
	c.stageSeen = stage
	c.mu.Unlock()
	if failed {
		return fmt.Errorf("guest provisioning stopped at step %q", strings.TrimPrefix(stage, "failed:"))
	}
	return nil
}

func (e *vmEnv) prepareWithin(ctx context.Context, clock *bootClock, s *vmruntime.Settings, l lima.Limits, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	pctx, cancel := context.WithDeadline(ctx, clock.current())
	defer cancel()
	return e.prepareStart(pctx, s, l, stdout, lookupEnv)
}

// bootInstance runs limactl start. During setup the guest is probed meanwhile, and the start
// is cut off when the window ends.
func (e *vmEnv) bootInstance(ctx context.Context, clock *bootClock) error {
	// limactl gives up after 10 minutes by itself, which would cut a slow first boot short.
	args := []string{"start", "--tty=false", "--timeout=" + (clock.hard.Sub(clock.began) + time.Minute).Round(time.Second).String(), vmInstance}
	if clock.stall <= 0 {
		bctx, cancel := context.WithDeadline(ctx, clock.current())
		defer cancel()
		_, err := e.runner.Run(bctx, args...)
		return err
	}
	bctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	var wg sync.WaitGroup
	overrun := false
	wg.Add(1)
	go func() {
		defer wg.Done()
		tick := time.NewTicker(max(min(vmProgressEvery, clock.current().Sub(clock.began)/4), time.Millisecond))
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-bctx.Done():
				return
			case <-tick.C:
				// A failed stage is reported by the check after limactl returns.
				_ = clock.follow(bctx, e)
				if clock.expired() {
					overrun = true
					cancel()
					return
				}
			}
		}
	}()
	_, err := e.runner.Run(bctx, args...)
	close(done)
	wg.Wait()
	if overrun {
		return fmt.Errorf("setup did not finish in time (limit %s)", clock.limit())
	}
	return err
}

// lastStage asks a guest that is about to be stopped how far it got, and flushes its disk.
func (e *vmEnv) lastStage(ctx context.Context, clock *bootClock) string {
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), vmProgressTimeout)
	defer cancel()
	_ = clock.follow(sctx, e)
	// A force stop right after package installs can truncate files the next boot needs.
	_ = e.guestSh(sctx, "sudo", "sync")
	clock.mu.Lock()
	defer clock.mu.Unlock()
	return clock.stageSeen
}

// noteSetupFailure counts a failed setup boot and says what to do next.
func (e *vmEnv) noteSetupFailure(msg, cause error, stage string, lookupEnv vmruntime.Lookup) error {
	var after vmruntime.Settings
	if err := e.updateSettings(func(cur *vmruntime.Settings) {
		if cur.Setup == nil {
			cur.Setup = &vmruntime.Setup{}
		}
		cur.Setup.Failures++
		cur.Setup.Stage, cur.Setup.LastError = stage, cause.Error()
		after = *cur
	}); err != nil {
		return errors.Join(msg, err)
	}
	if stage == "" {
		stage = "unknown"
	}
	if after.RecreateAdvised(lookupEnv) {
		return fmt.Errorf("%w. The VM is only half set up and resuming has not completed it (last step: %s): recreate it with `%s vm recreate` (it holds no apps or data yet)", msg, stage, cliProg)
	}
	return fmt.Errorf("%w. Setup is unfinished (last step: %s): `%[3]s vm start` resumes it, or `%[3]s vm recreate` starts over", msg, stage, cliProg)
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // operator-supplied control plane path
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// newSetup records the control plane given to init, so a later start can finish the job. tag is
// the release just fetched; without one, the prior record of the same content keeps its tag.
func newSetup(bin string, prior *vmruntime.Setup, tag string) (*vmruntime.Setup, error) {
	if bin == "" {
		return &vmruntime.Setup{}, nil
	}
	abs, err := filepath.Abs(bin)
	if err != nil {
		return nil, err
	}
	sum, err := fileSHA256(abs)
	if err != nil {
		// The copy into the guest reports an unreadable file; nothing is saved to resume from.
		return &vmruntime.Setup{}, nil //nolint:nilerr // see above
	}
	if tag == "" && prior != nil && prior.ControlPlaneSHA == sum {
		tag = prior.ControlPlaneTag
	}
	return &vmruntime.Setup{ControlPlaneBin: abs, ControlPlaneSHA: sum, ControlPlaneTag: tag}, nil
}

// savedBinary returns the control plane saved at init, only while the file is unchanged.
func savedBinary(s vmruntime.Settings) string {
	if s.Setup == nil || s.Setup.ControlPlaneBin == "" {
		return ""
	}
	if sum, err := fileSHA256(s.Setup.ControlPlaneBin); err != nil || sum != s.Setup.ControlPlaneSHA {
		return ""
	}
	return s.Setup.ControlPlaneBin
}

func setupBinary(s vmruntime.Settings, flagged string, stdout io.Writer) string {
	if flagged != "" {
		return flagged
	}
	saved := savedBinary(s)
	switch {
	case saved != "":
		_, _ = fmt.Fprintf(stdout, "Finishing setup with the control plane saved at init: %s\n", saved)
	case s.Setup != nil && s.Setup.ControlPlaneBin != "":
		_, _ = fmt.Fprintf(stdout, "The control plane saved at init (%s) is gone or changed; pass --control-plane-bin if the guest has none.\n", s.Setup.ControlPlaneBin)
	}
	return saved
}

// recreate deletes a VM that never finished setup and creates it again. A finished VM is refused.
func (e *vmEnv) recreate(ctx context.Context, f vmFlags, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	s, err := e.load()
	if err != nil {
		return err
	}
	if s.Rebuilt {
		return fmt.Errorf("the settings were rebuilt, so this VM may hold apps and data; run `%s vm start` first. Nothing was deleted", cliProg)
	}
	if err := e.refuseUnfinishedImport(); err != nil {
		return err
	}
	if !s.SetupIncomplete() {
		return fmt.Errorf("this VM finished setup and may hold apps and data; use `%[1]s vm export`, then `%[1]s vm reset --yes`", cliProg)
	}
	if f.bin == "" {
		if f.bin = savedBinary(s); f.bin == "" {
			return errors.New("the control plane saved at init is gone or changed; pass --control-plane-bin PATH. Nothing was deleted")
		}
	} else if _, err := fileSHA256(f.bin); err != nil {
		return fmt.Errorf("control plane binary %s is not readable; nothing was deleted: %w", f.bin, err)
	}
	if err := e.checkLimaHome(); err != nil {
		return err
	}
	// Checked before the delete, so a blocked Mac keeps what it has.
	if err := e.checkPreflight(); err != nil {
		return fmt.Errorf("nothing was deleted: %w", err)
	}
	inst, err := e.instance(ctx)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "This deletes the half set up VM %q and its disk, then creates it again. Settings and credentials on this Mac are kept.\n", vmInstance)
	if !f.yes && !e.confirmed(stdout) {
		return errNotConfirmed
	}
	// After the question, so Ctrl-C still ends a command that is waiting for an answer.
	if inst != nil {
		if err := interruptible(ctx, vmProg()+" vm recreate", func(ctx context.Context) error {
			if inst.Status == "Running" {
				if _, err := e.runner.Run(ctx, "stop", "--force", vmInstance); err != nil {
					return err
				}
			}
			_, err := e.runner.Run(ctx, "delete", "--force", vmInstance)
			return err
		}); err != nil {
			return err
		}
	}
	return e.init(ctx, vmFlags{bin: f.bin}, stdout, lookupEnv)
}

func (e *vmEnv) confirmed(stdout io.Writer) bool {
	if e.input == nil {
		return false
	}
	in := e.input(stdout)
	if in == nil {
		return false
	}
	_, _ = fmt.Fprintf(stdout, "Type %s to continue: ", vmRecreateWord)
	line, _ := readTyped(in)
	return strings.TrimSpace(line) == vmRecreateWord
}

// productFamily picks the family out of ioreg's `"product-name" = <"MacBook Pro (...)">` line.
func productFamily(ioreg string) string {
	for _, line := range strings.Split(ioreg, "\n") {
		if _, v, ok := strings.Cut(line, `"product-name" = <"`); ok {
			name, _, _ := strings.Cut(v, `"`)
			return guest.ParseHostLabel(name)
		}
	}
	return ""
}

const (
	envVMProgressEvery = "APP_VM_PROGRESS_EVERY"
	defVMProgressEvery = 20 * time.Second
)

func (c *bootClock) stage() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stageSeen
}

// startHeartbeat says every so often that a quiet step still runs, until the returned func is called.
func startHeartbeat(w io.Writer, every time.Duration, stage func() string) (stop func()) {
	done := make(chan struct{})
	var wg sync.WaitGroup
	began := time.Now()
	wg.Add(1)
	go func() {
		defer wg.Done()
		tick := time.NewTicker(every)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				line := "Still working (" + time.Since(began).Round(time.Second).String() + ")"
				if s := stage(); s != "" {
					line += ", at step " + s
				}
				_, _ = fmt.Fprintln(w, line)
			}
		}
	}()
	return func() {
		close(done)
		wg.Wait()
	}
}
