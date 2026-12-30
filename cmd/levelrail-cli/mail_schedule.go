package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runMailBackupSchedule handles "mail backup schedule show|set".
func runMailBackupSchedule(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: f2b3a4a6a680
	if len(args) == 0 || (args[0] != "show" && args[0] != "set") {
		_, _ = fmt.Fprintf(stderr, mailBackupUsageLines, prog)
		return exitUsage
	}
	sub := args[0]
	label := "mail backup schedule " + sub
	var app, cron string
	var keep int
	var enable, disable bool
	var flags *flag.FlagSet
	c, code, ok := parseDBAccess(prog, label, label+" [flags]", args[1:], 0, "", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		flags = fs
		fs.StringVar(&app, "app", "", "mail app when several are installed")
		if sub == "set" {
			fs.BoolVar(&enable, "enable", false, "take scheduled backups")
			fs.BoolVar(&disable, "disable", false, "stop scheduled backups")
			fs.StringVar(&cron, "cron", "", "cron expression in UTC, such as \"0 3 * * *\""+scheduleWordsHelp)
			fs.IntVar(&keep, "keep", 0, "how many good backups to keep")
		}
	})
	if !ok {
		return code
	}
	given := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if sub == "set" {
		if enable && disable {
			return c.fail(newValidationError("use --enable or --disable, not both"))
		}
		if !enable && !disable && !given["cron"] && !given["keep"] {
			return c.fail(newValidationError("nothing to change: pass --enable, --disable, --cron or --keep"))
		}
	}

	words, werr := scheduleFromWords("cron", &cron)
	if werr != nil {
		return c.fail(werr)
	}
	ctx := context.Background()
	res, err := c.client.MailBackupSchedule(ctx, app)
	if err == nil && sub == "set" {
		// The server replaces the whole schedule, so unchanged fields are sent back as read.
		in := apiclient.MailBackupScheduleInput{App: res.App, Enabled: res.Enabled, Cron: res.Cron, Keep: res.Keep}
		if enable || disable {
			in.Enabled = enable
		}
		if given["cron"] {
			in.Cron = cron
		}
		if given["keep"] {
			in.Keep = keep
		}
		res, err = c.client.SetMailBackupSchedule(ctx, in)
	}
	if err != nil {
		return c.fail(fmt.Errorf("%s: %w", label, err))
	}
	words.print(stderr, "")
	return c.result(res, func() { printMailSchedule(stdout, res) })
}

func printMailSchedule(w io.Writer, s apiclient.MailBackupSchedule) {
	_, _ = fmt.Fprintf(w, "app: %s\nenabled: %t\ncron: %s (UTC)\nkeep: %d (max %d)\n",
		sanitizeServerText(s.App), s.Enabled, sanitizeServerText(s.Cron), s.Keep, s.MaxKeep)
	if s.NextRunAt != "" {
		_, _ = fmt.Fprintf(w, "next run: %s\n", sanitizeServerText(s.NextRunAt))
	}
	if s.LastRunAt != "" {
		_, _ = fmt.Fprintf(w, "last run: %s %s\n", sanitizeServerText(s.LastRunAt), sanitizeServerText(s.LastStatus))
	}
	if s.LastError != "" {
		_, _ = fmt.Fprintf(w, "last error: %s\n", sanitizeServerText(s.LastError))
	}
}
