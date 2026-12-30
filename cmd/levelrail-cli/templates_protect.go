package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// templateProtectFlags are the backup flags of "templates install".
type templateProtectFlags struct {
	protect, dryRun    bool
	target, schedule   string
	retain, retainDays int
}

func (f *templateProtectFlags) register(fs *flag.FlagSet) {
	// ref: 7080f7d0d83a
	fs.BoolVar(&f.protect, "protect", false, "schedule backups for the template's volumes and databases")
	fs.BoolVar(&f.dryRun, "dry-run", false, "install nothing; list the backups --protect would create (without --name, permissions are predicted for a generated name)")
	fs.StringVar(&f.target, "backup-target", "", "backup target id for --protect (default: the auto protect target, or the only one)")
	fs.StringVar(&f.schedule, "backup-schedule", "", "cron schedule for --protect (default: the server's backup default)"+scheduleWordsHelp)
	fs.IntVar(&f.retain, "backup-retain", 0, "backups to keep for --protect (default: the server's backup default)")
	fs.IntVar(&f.retainDays, "backup-retain-days", 0, "days to keep backups for --protect (default: the server's backup default)")
}

// request is nil unless protection was asked for; any backup flag asks for it.
func (f *templateProtectFlags) request() *apiclient.TemplateProtectRequest {
	if !f.protect && !f.dryRun && f.target == "" && f.schedule == "" && f.retain == 0 && f.retainDays == 0 {
		return nil
	}
	return &apiclient.TemplateProtectRequest{TargetID: f.target, Schedule: f.schedule, Retain: f.retain, RetainDays: f.retainDays}
}

func runTemplatesInstallPlan(cmd composeCmd, stdout, stderr io.Writer, id string, req apiclient.TemplateInstallRequest) int {
	plan, err := cmd.client.PlanTemplateInstall(context.Background(), id, req)
	if err != nil {
		return reportError(stdout, stderr, cmd.json, fmt.Errorf("plan install of template %q: %w", id, err))
	}
	return renderCompose(stdout, stderr, cmd, plan, func() {
		_, _ = fmt.Fprintf(stdout, "dry run: nothing was installed or scheduled\n%s: %d service(s) from %s\n", plan.Name, len(plan.Services), id)
		if plan.ManagedDatabase != "" {
			_, _ = fmt.Fprintf(stdout, "  managed database that would be created: %s\n", plan.ManagedDatabase)
		}
		printTemplateProtection(stdout, plan.Protection)
		if req.Name == "" {
			_, _ = fmt.Fprintln(stdout, "  note: no --name given, so the permission prediction uses a generated name")
		}
	})
}

func printTemplateProtection(w io.Writer, p apiclient.TemplateInstallProtection) {
	if p.Target == nil {
		_, _ = fmt.Fprintf(w, "backups: no usable target: %s\n", p.TargetGap)
	} else {
		_, _ = fmt.Fprintf(w, "backups: target %s (%s, %s), schedule %q, keep %d or %d days\n", p.Target.Name, p.Target.ID, p.Target.Location, p.Schedule, p.Retain, p.RetainDays)
		if p.Target.Warning != "" {
			_, _ = fmt.Fprintf(w, "  warning: %s\n", p.Target.Warning)
		}
	}
	for _, it := range p.Items {
		detail := it.Reason
		if detail == "" {
			detail = it.Note
		}
		if it.ApprovalID != "" {
			detail = fmt.Sprintf("approval %s: %s", it.ApprovalID, detail)
		}
		_, _ = fmt.Fprintf(w, "  %s\t%s\t%s/%s\t%s\n", it.Status, it.Kind, it.App, it.Name, detail)
	}
	if p.AutoProtectActive {
		_, _ = fmt.Fprintln(w, "  note: an automatic backup protection policy is on and may schedule new volumes itself")
	}
	for _, n := range p.Notes {
		_, _ = fmt.Fprintf(w, "  note: %s\n", n)
	}
}
