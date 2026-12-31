package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/pipeline"
)

func runPipelinesTemplates(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newPipelineCmd(prog, "pipelines templates", "print the templates as JSON", stdout, stderr)
	out := c.fs.String("out", "", "write the template's pipeline file to this path")
	create := c.fs.String("create", "", "save the template as a pipeline on this app")
	pname := c.fs.String("name", "", "pipeline name when using --create (default: the template's own)")
	client, pos, of, jsonOut, code, ok := c.parse(args, 0, 1, lookupEnv)
	if !ok {
		return code
	}
	if len(pos) == 0 {
		list := pipeline.Catalog()
		return c.write(of, list, func() {
			tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "ID\tLANGUAGE\tNAME\tDESCRIPTION")
			for _, t := range list {
				_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", t.ID, t.Language, t.Name, t.Description)
			}
			_ = tw.Flush()
		})
	}
	tpl, err := pipeline.CatalogByID(pos[0])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s", err.Error()))
	}
	if *out != "" {
		if err := os.WriteFile(*out, []byte(tpl.YAML), 0o600); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("write %s: %w", *out, err))
		}
	}
	if *create != "" {
		name := firstNonEmptyString(*pname, mustDefName(tpl.YAML), tpl.ID)
		saved, err := client.CreatePipeline(context.Background(), *create, apiclient.PipelineSaveRequest{Name: name, YAML: tpl.YAML})
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("create pipeline %q on app %q: %w", name, *create, err))
		}
		return c.write(of, saved, func() { _, _ = fmt.Fprintf(stdout, "created pipeline %s on %s\n", saved.Name, *create) })
	}
	return c.write(of, tpl, func() {
		if *out != "" {
			_, _ = fmt.Fprintf(stdout, "wrote %s\n", *out)
			return
		}
		_, _ = fmt.Fprint(stdout, tpl.YAML)
	})
}

func mustDefName(y string) string {
	def, err := pipeline.Parse([]byte(y))
	if err != nil {
		return ""
	}
	return def.Name
}

func runPipelinesFixes(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newPipelineCmd(prog, "pipelines fixes", "print the fixes as JSON", stdout, stderr)
	apply := c.fs.String("apply", "", "apply an automatic fix kind (add_retries, raise_timeout, raise_memory) to --job")
	job := c.fs.String("job", "", "job to apply the fix to")
	rerun := c.fs.Bool("rerun", false, "start a new run after applying the fix")
	client, pos, of, jsonOut, code, ok := c.parse(args, 2, 2, lookupEnv)
	if !ok {
		return code
	}
	ctx := context.Background()
	if *apply != "" {
		if *job == "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--job is required with --apply"))
		}
		res, err := client.ApplyPipelineRunFix(ctx, pos[0], pos[1], *apply, *job, *rerun)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("apply fix to run %q: %w", pos[1], err))
		}
		return c.write(of, res, func() {
			_, _ = fmt.Fprintf(stdout, "updated pipeline %s\n", res.Pipeline)
			if res.Run != "" {
				_, _ = fmt.Fprintf(stdout, "started run %s\n", res.Run)
			}
		})
	}
	fixes, err := client.ListPipelineRunFixes(ctx, pos[0], pos[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list fixes for run %q: %w", pos[1], err))
	}
	return c.write(of, fixes, func() {
		if len(fixes) == 0 {
			_, _ = fmt.Fprintln(stdout, "no known fix matches this run")
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "JOB\tFIX\tKIND\tHINT")
		for _, f := range fixes {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", f.Job, f.Code, f.Kind, f.Hint)
		}
		_ = tw.Flush()
	})
}

func runPipelinesFixRequest(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newPipelineCmd(prog, "pipelines fix-request", "print the fix request as JSON", stdout, stderr)
	show := c.fs.Bool("show", false, "print the stored request without proposing a new one")
	client, pos, of, jsonOut, code, ok := c.parse(args, 2, 2, lookupEnv)
	if !ok {
		return code
	}
	var (
		req apiclient.PipelineFixRequest
		err error
	)
	if *show {
		req, err = client.GetPipelineRunFixRequest(context.Background(), pos[0], pos[1])
	} else {
		req, err = client.ProposePipelineRunFix(context.Background(), pos[0], pos[1])
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("fix request for run %q: %w", pos[1], err))
	}
	return c.write(of, req, func() {
		_, _ = fmt.Fprintf(stdout, "run %s (#%d) of %s failed at job %s step %s, commit %s\n", req.RunID, req.Number, req.Pipeline, req.Job, req.Step, req.CommitSHA)
		_, _ = fmt.Fprintf(stdout, "%d log lines, %d known fixes; use --json to hand the request to an agent\n", len(req.LogTail), len(req.Known))
	})
}

func runPipelinesInsights(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newPipelineCmd(prog, "pipelines insights", "print the insights as JSON", stdout, stderr)
	client, pos, of, jsonOut, code, ok := c.parse(args, 2, 2, lookupEnv)
	if !ok {
		return code
	}
	in, err := client.GetPipelineInsights(context.Background(), pos[0], pos[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("pipeline insights for %q: %w", pos[1], err))
	}
	return c.write(of, in, func() {
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "JOB\tRUNS\tFAIL%\tP50\tLAST\tFLAKY")
		for _, j := range in.Jobs {
			flaky := ""
			if j.Flaky {
				flaky = j.FlakyReason
			}
			_, _ = fmt.Fprintf(tw, "%s\t%d\t%.0f\t%ds\t%ds\t%s\n", j.Job, j.Runs, j.FailureRate*100, j.P50Seconds, j.LastSeconds, flaky)
		}
		_ = tw.Flush()
		if len(in.Steps) > 0 {
			_, _ = fmt.Fprintln(stdout, "\nsteps that failed or are flaky")
			tw = tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "STEP\tRUNS\tFAIL%\tP50\tFLAKY")
			for _, st := range in.Steps {
				flaky := ""
				if st.Flaky {
					flaky = st.FlakyReason
				}
				_, _ = fmt.Fprintf(tw, "%s/%s\t%d\t%.0f\t%ds\t%s\n", st.Job, st.Step, st.Runs, st.FailureRate*100, st.P50Seconds, flaky)
			}
			_ = tw.Flush()
		}
		if len(in.Trend) > 0 {
			durs := make([]string, 0, len(in.Trend))
			for _, p := range in.Trend {
				durs = append(durs, fmt.Sprintf("%ds", p.DurationSeconds))
			}
			_, _ = fmt.Fprintf(stdout, "\nrun duration, oldest first: %s (newest %+.0f%% vs median)\n", strings.Join(durs, " "), in.TrendPercent)
		}
		if in.RateMicros > 0 {
			_, _ = fmt.Fprintf(stdout, "est. cost of these %d runs: %s at %s per compute minute\n", len(in.Trend), formatCostMicros(in.CostMicros), formatCostMicros(in.RateMicros))
		}
		if len(in.Diff) == 0 {
			return
		}
		_, _ = fmt.Fprintf(stdout, "\nlatest run vs run %s\n", in.DiffBaseID)
		tw = tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "JOB\tBEFORE\tNOW\tCHANGE")
		for _, d := range in.Diff {
			_, _ = fmt.Fprintf(tw, "%s\t%ds\t%ds\t%+ds (%+.0f%%)\n", d.Job, d.BaselineSeconds, d.CurrentSeconds, d.DeltaSeconds, d.DeltaPercent)
		}
		_ = tw.Flush()
	})
}

// formatCostMicros prints millionths of a currency unit with the digits a cost estimate can claim.
func formatCostMicros(m int64) string {
	return fmt.Sprintf("%.4f", float64(m)/1e6)
}
