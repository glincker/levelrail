package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/lastlog"
	"github.com/glincker/levelrail/internal/vmruntime/logargs"
)

const (
	envVMLastLogBytes = "APP_VM_LASTLOG_MAX_BYTES"
	defVMLastLogBytes = 256 << 10
	// vmHostAgentLog is Lima's record of starting the VM.
	vmHostAgentLog  = "ha.stderr.log"
	vmStartLogLines = 20
)

// saveServerLog keeps the server's last lines on the Mac before the VM goes away. Best effort.
func (e *vmEnv) saveServerLog(ctx context.Context, lookupEnv vmruntime.Lookup) {
	// ref: 42c5f339ce2a
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), durationEnv(lookupEnv, envVMQueryTimeout, defVMQueryTimeout))
	defer cancel()
	argv, err := logargs.Command(logargs.Options{ServerUnit: vmGuestUnit, Lines: envInt(lookupEnv, "APP_VM_LOG_LINES", defaultVMLogLines)}, time.Now())
	if err != nil {
		return
	}
	if out, err := e.guestPlain(ctx, argv...); err == nil {
		_ = lastlog.Save(e.dataDir, out, envInt(lookupEnv, envVMLastLogBytes, defVMLastLogBytes))
	}
}

// lastLogs prints what was kept for a VM that is not running.
func (e *vmEnv) lastLogs(stdout io.Writer) error {
	log, at, ok, err := lastlog.Read(e.dataDir)
	if err != nil {
		return err
	}
	if ok {
		_, _ = fmt.Fprintf(stdout, "The VM is not running. Server log saved %s:\n%s\n", at.Format(time.RFC1123), log)
	}
	if data, rerr := os.ReadFile(filepath.Join(e.instanceDir(), vmHostAgentLog)); rerr == nil {
		lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
		lines = lines[max(len(lines)-vmStartLogLines, 0):]
		_, _ = fmt.Fprintf(stdout, "Last lines of the VM's start log:\n%s\n", strings.Join(lines, "\n"))
	}
	if !ok {
		return fmt.Errorf("the VM is not running and no copy of the server log was saved; run `%s vm start`", cliProg)
	}
	return nil
}

// followLog streams until Control C, which is a normal way to end it.
func (e *vmEnv) followLog(ctx context.Context, argv []string) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	err := e.runner.Interactive(ctx, append([]string{"shell", vmInstance, "--"}, argv...)...)
	if ctx.Err() != nil {
		return nil
	}
	return err
}
