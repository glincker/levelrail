package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
)

const (
	selftestPass    = "pass"
	selftestFail    = "fail"
	selftestSkipped = "skipped"
)

// selftestStep is one end to end check. run returns a short detail line.
type selftestStep struct {
	id  string
	fix string
	run func(ctx context.Context, r *selftestRun) (string, error)
}

// selftestSkip marks a step that cannot run here, with the command that enables it.
type selftestSkip struct{ reason, fix string }

func (s selftestSkip) Error() string { return s.reason }

type selftestResult struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
	Fix    string `json:"fix,omitempty"`
}

type selftestReport struct {
	OK    bool             `json:"ok"`
	Steps []selftestResult `json:"steps"`
}

// selftestRun collects the undo actions of everything the steps created.
type selftestRun struct{ undo []selftestUndo }

type selftestUndo struct {
	id  string
	fix string
	fn  func(context.Context) error
}

// cleanup registers an undo before or right after creating something; fix is the manual command.
func (r *selftestRun) cleanup(id, fix string, fn func(context.Context) error) {
	// ref: b1b48aefbcf1
	r.undo = append(r.undo, selftestUndo{id: id, fix: fix, fn: fn})
}

// runSelftest runs every step, then every undo newest first, even after a failure or a cancel.
func runSelftest(ctx context.Context, steps []selftestStep) (rep selftestReport) {
	run := &selftestRun{}
	rep = selftestReport{OK: true, Steps: []selftestResult{}}
	defer func() {
		undoCtx := context.WithoutCancel(ctx)
		for i := len(run.undo) - 1; i >= 0; i-- {
			u := run.undo[i]
			if err := u.fn(undoCtx); err != nil {
				rep.OK = false
				rep.Steps = append(rep.Steps, selftestResult{ID: u.id, Status: selftestFail, Detail: err.Error(), Fix: u.fix})
			}
		}
	}()
	for _, s := range steps {
		res := selftestResult{ID: s.id, Status: selftestPass}
		detail, err := "", ctx.Err()
		if err == nil {
			detail, err = s.run(ctx, run)
		}
		res.Detail = detail
		var skip selftestSkip
		switch {
		case errors.As(err, &skip):
			res.Status, res.Detail, res.Fix = selftestSkipped, skip.reason, skip.fix
		case err != nil:
			res.Status, res.Detail, res.Fix = selftestFail, err.Error(), s.fix
			rep.OK = false
		}
		rep.Steps = append(rep.Steps, res)
	}
	return rep
}

func printSelftest(out io.Writer, rep selftestReport) {
	if len(rep.Steps) == 0 {
		_, _ = fmt.Fprintln(out, "no selftest steps to run")
		return
	}
	for _, s := range rep.Steps {
		_, _ = fmt.Fprintf(out, "%-7s %s  %s\n", s.Status, s.ID, s.Detail)
		if s.Fix != "" {
			_, _ = fmt.Fprintf(out, "        fix: %s\n", s.Fix)
		}
	}
}

// selftestOptions is what the server steps need besides the API client.
type selftestOptions struct {
	prog      string
	yes       bool
	lookupEnv func(string) (string, bool)
}

// selftestSteps builds the server steps in the order they run.
func selftestSteps(c cliCall, opts selftestOptions) []selftestStep {
	return []selftestStep{selftestDeployStep(c, opts), selftestBackupStep(c, opts), selftestDomainStep(c, opts)}
}

func runDoctorSelftest(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	usage := fmt.Sprintf("Usage:\n  %s doctor selftest [--yes] [flags]\n\nRuns end to end checks against this control plane and removes what it creates.\n--yes allows the steps that create temporary resources.\n%s", prog, commonFlagsHelp)
	var yes *bool
	c, code, ok := parseCLICall(prog, "doctor selftest", usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		yes = fs.Bool("yes", false, "allow steps that create temporary resources")
	})
	if !ok {
		return code
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	rep := runSelftest(ctx, selftestSteps(c, selftestOptions{prog: prog, yes: *yes, lookupEnv: lookupEnv}))
	if code := c.render(rep, func() { printSelftest(stdout, rep) }); code != exitOK {
		return code
	}
	if !rep.OK {
		return exitCheckFailed
	}
	return exitOK
}
