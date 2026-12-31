package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runCompose dispatches "compose <verb>": compose stacks as one unit.
func runCompose(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, composeUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, composeUsage(prog))
		return exitOK
	case "deploy", "up":
		return runComposeDeploy(prog, args[1:], stdout, stderr, lookupEnv)
	case "list", "ls":
		return runComposeList(prog, args[1:], stdout, stderr, lookupEnv)
	case "preview":
		return runComposePreview(prog, args[1:], stdout, stderr, lookupEnv)
	case "status":
		return runComposeStatus(prog, args[1:], stdout, stderr, lookupEnv)
	case "revisions":
		return runComposeRevisions(prog, args[1:], stdout, stderr, lookupEnv)
	case "logs":
		return runComposeLogs(prog, args[1:], stdout, stderr, lookupEnv)
	case "edit":
		return runComposeEdit(prog, args[1:], stdout, stderr, lookupEnv)
	case "redeploy":
		return runComposeRedeploy(prog, args[1:], stdout, stderr, lookupEnv)
	case "rollback":
		return runComposeRollback(prog, args[1:], stdout, stderr, lookupEnv)
	case "down":
		return runComposeDown(prog, args[1:], stdout, stderr, lookupEnv)
	case "clone":
		return runComposeClone(prog, args[1:], stdout, stderr, lookupEnv)
	case "exec":
		return runComposeExec(prog, args[1:], stdout, stderr, lookupEnv)
	case "move":
		return runComposeMove(prog, args[1:], stdout, stderr, lookupEnv)
	case "set":
		return runComposeSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "updates":
		return runComposeUpdates(prog, args[1:], stdout, stderr, lookupEnv)
	case "schedules":
		return runComposeSchedules(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown compose command %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, composeUsage(prog))
		return exitUsage
	}
}

func composeUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s compose deploy <app> -f compose.yaml [--env-file F] [--profile-name P] [--node N] [--wait]   deploy or update a stack (alias: up)
  %[1]s compose deploy <app> --dir . [-f FILE] [--env-file F] [--dry-run]   upload a project folder, build its build: services and deploy it
  %[1]s compose list                                               every stack with its phase (alias: ls)
  %[1]s compose preview -f compose.yaml                            validate and show what would deploy
  %[1]s compose status <app>                                       per-service status and the stack phase
  %[1]s compose revisions <app>                                    deploy history, newest first
  %[1]s compose logs <app> [--service S] [--since 1h] [-f]         logs for one or every service
  %[1]s compose edit <app> [-f FILE] [--yes]                      edit the compose file and deploy it
  %[1]s compose redeploy <app> [--service S]                       recreate every service, or one
  %[1]s compose rollback <app> [--revision N]                      re-apply an earlier compose file
  %[1]s compose down <app> [--volumes] [--yes]                     remove the stack (volumes kept by default)
  %[1]s compose clone <app> <new-name> [--dry-run]           copy a stack under a new name
  %[1]s compose exec <app> <service> -- <command>              shell access to one service
  %[1]s compose move <app> [--node N [--dry-run]]             move the whole stack to another node
  %[1]s compose set <app> [--service S --memory-mb N --cpus N --replicas N]   sizes that survive redeploys
  %[1]s compose updates <app> [--apply S|all] [--auto on|off]    newer images per service, apply or schedule them
  %[1]s compose schedules <list|add|run|runs|pause|resume|rm> ...  cron commands inside one service

Run "%[1]s compose <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runComposeList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	cmd, code, ok := parseComposeCmd(prog, "compose list", "compose list [flags]", args, 0, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	stacks, err := cmd.client.ListComposeStacks(context.Background())
	if err != nil {
		return reportError(stdout, stderr, cmd.json, fmt.Errorf("list compose stacks: %w", err))
	}
	return renderOrFail(stdout, stderr, cmd.of, stacks, func() {
		if len(stacks) == 0 {
			_, _ = fmt.Fprintln(stdout, emptyNextStep("compose stacks", "compose deploy <app> -f compose.yaml"))
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "APP\tPHASE\tSERVICES\tREVISION\tDEPLOYED")
		for _, s := range stacks {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%s\n", s.AppID, s.Phase, s.Services, s.Revision, orDash(s.DeployedAt))
		}
		_ = tw.Flush()
	})
}

// composeCmd is a parsed compose subcommand: its client, output flags and positional args.
type composeCmd struct {
	client *Client
	of     outputFlags
	json   bool
	args   []string
}

func parseComposeCmd(prog, label, usage string, args []string, want int, stderr io.Writer, lookupEnv func(string) (string, bool), extra func(*flag.FlagSet)) (composeCmd, int, bool) {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	if extra != nil {
		extra(fs)
	}
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s %s\n\nFlags:\n", prog, usage))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return composeCmd{}, exitCode, false
	}
	if len(fs.Args()) != want {
		_, _ = fmt.Fprintf(stderr, "%s: %s takes %d argument(s)\n\n", prog, label, want)
		fs.Usage()
		return composeCmd{}, exitUsage, false
	}
	return composeCmd{client: apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv), of: of, json: jsonOut, args: fs.Args()}, 0, true
}

func readComposeFile(file string) ([]byte, error) {
	if file == "" {
		return nil, newValidationError("-f/--file is required (use - for stdin)")
	}
	if file == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(file) //nolint:gosec // operator-supplied CLI flag, same as apps deploy-compose
}

const composeEnvFileHelp = "KEY=VALUE file with values for the ${VAR} forms in the compose file; values are never printed"

// readComposeVariables reads --env-file; the last line wins for a repeated key. No path means no variables.
func readComposeVariables(path string) (map[string]string, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path) //nolint:gosec // operator-supplied CLI flag, same as the compose file
	if err != nil {
		return nil, fmt.Errorf("read --env-file: %w", err)
	}
	vars := map[string]string{}
	for _, e := range parseEnvFileBytes(data) {
		vars[e.Key] = e.Value
	}
	return vars, nil
}

func runComposeDeploy(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var file, node, envFile string
	var profiles stringList
	var folder composeFolder
	var wf *stackWaitFlags
	cmd, code, ok := parseComposeCmd(prog, "compose deploy", "compose deploy <app> -f compose.yaml | --dir DIR [-f FILE] [--dry-run] [--yes] [--env-file FILE] [--profile-name P]... [--node NAME|KEY=VALUE] "+stackWaitUsage, args, 1, stderr, lookupEnv, func(fs *flag.FlagSet) {
		wf = bindStackWaitFlags(fs)
		fs.StringVar(&file, "file", "", "compose file to deploy (- reads stdin); with --dir, its path inside the folder")
		fs.StringVar(&folder.dir, "dir", "", "upload this project folder, build its build: services on the server and deploy it; env and key files are never sent")
		fs.BoolVar(&folder.dryRun, "dry-run", false, "with --dir: list the files that would be uploaded and change nothing")
		fs.BoolVar(&folder.yes, "yes", false, "with --dir: do not ask for confirmation on a terminal")
		fs.StringVar(&file, "f", "", "shorthand for --file")
		fs.StringVar(&envFile, "env-file", "", composeEnvFileHelp)
		fs.Var(&profiles, "profile-name", "compose profile to enable (repeatable)")
		fs.StringVar(&node, "node", "", "run services without x-levelrail-node on this node (name or id), or the least loaded node matching KEY=VALUE labels")
	})
	if !ok {
		return code
	}
	folder.file, folder.envFile = file, envFile
	if err := folder.validate(profiles, node); err != nil {
		return reportError(stdout, stderr, cmd.json, err)
	}
	var data []byte
	var err error
	if folder.dir == "" {
		if data, err = readComposeFile(file); err != nil {
			return reportError(stdout, stderr, cmd.json, err)
		}
	}
	variables, err := readComposeVariables(envFile)
	if err != nil {
		return reportError(stdout, stderr, cmd.json, err)
	}
	var res apiclient.ComposeStackDeploy
	if folder.dir != "" {
		var done bool
		if res, code, done = folder.run(prog, cmd, wf, variables, stdout, stderr, lookupEnv); done {
			return code
		}
	} else {
		if err := wf.snapshot(cmd.client, cmd.args[0]); err != nil {
			return reportError(stdout, stderr, cmd.json, err)
		}
		res, err = cmd.client.DeployComposeStackWithVariables(context.Background(), cmd.args[0], data, profiles, node, variables)
		if err != nil {
			printMissingVariables(stderr, prog+" compose deploy "+cmd.args[0]+" -f "+file, err)
			return reportError(stdout, stderr, cmd.json, fmt.Errorf("deploy compose stack %q: %w", cmd.args[0], err))
		}
	}
	human := func() {
		_, _ = fmt.Fprintf(stdout, "%s: revision %d, %d service(s)\n", res.AppID, res.Revision, len(res.Services))
		for _, s := range res.Services {
			_, _ = fmt.Fprintf(stdout, "  %s\t%s\n", s.Name, s.Image)
		}
		if len(res.Skipped) > 0 {
			_, _ = fmt.Fprintf(stdout, "skipped (profile not enabled): %s\n", strings.Join(res.Skipped, ", "))
		}
		for _, n := range res.Notices {
			_, _ = fmt.Fprintf(stdout, "%s: %s\n", n.Level, n.Message)
		}
		printServiceAddresses(stdout, prog, res.Services)
		_, _ = fmt.Fprintf(stdout, "watch it converge: %s compose status %s\n", prog, res.AppID)
	}
	if *wf.on {
		return renderStackWait(cmd.client, wf, res.Services, res, cmd.of, cmd.json, stdout, stderr, lookupEnv, human)
	}
	return renderCompose(stdout, stderr, cmd, res, human)
}

func runComposePreview(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var file string
	var profiles stringList
	cmd, code, ok := parseComposeCmd(prog, "compose preview", "compose preview -f compose.yaml", args, 0, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&file, "file", "", "compose file to check (- reads stdin)")
		fs.StringVar(&file, "f", "", "shorthand for --file")
		fs.Var(&profiles, "profile-name", "compose profile to enable (repeatable)")
	})
	if !ok {
		return code
	}
	data, err := readComposeFile(file)
	if err != nil {
		return reportError(stdout, stderr, cmd.json, err)
	}
	res, err := cmd.client.PreviewCompose(context.Background(), data, profiles)
	if err != nil {
		return reportError(stdout, stderr, cmd.json, fmt.Errorf("preview compose: %w", err))
	}
	code = renderCompose(stdout, stderr, cmd, res, func() { printComposePreview(stdout, res) })
	if code == exitOK && !res.Valid {
		return exitValidation
	}
	return code
}

func printComposePreview(out io.Writer, res apiclient.ComposePreview) {
	tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "SERVICE\tIMAGE\tPORT\tVOLUMES\tDEPENDS ON\tGENERATED\tREQUIRED")
	for _, s := range res.Services {
		var gen, req []string
		for _, e := range s.Env {
			if e.Generated {
				gen = append(gen, e.Key)
			}
			if e.Required {
				req = append(req, e.Key)
			}
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", s.Key, s.Image, portOrDash(s.Port), dashJoin(s.Volumes), dashJoin(s.DependsOn), dashJoin(gen), dashJoin(req))
	}
	_ = tw.Flush()
	if len(res.Skipped) > 0 {
		_, _ = fmt.Fprintf(out, "skipped (profile not enabled): %s\n", strings.Join(res.Skipped, ", "))
	}
	if len(res.Profiles) > 0 {
		_, _ = fmt.Fprintf(out, "profiles in this file: %s (enable with --profile-name)\n", strings.Join(res.Profiles, ", "))
	}
	if res.NeedsRoot {
		_, _ = fmt.Fprintln(out, "note: bind-mounts a host directory, which needs the root ability")
	}
	for _, n := range res.Notices {
		_, _ = fmt.Fprintf(out, "%s: %s\n", n.Level, n.Message)
	}
	for _, w := range res.Warnings {
		_, _ = fmt.Fprintf(out, "warning: %s\n", w)
	}
	for _, e := range res.Errors {
		_, _ = fmt.Fprintf(out, "error: %s\n", e)
	}
	if res.Valid {
		_, _ = fmt.Fprintln(out, "valid")
	}
}

func runComposeStatus(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	cmd, code, ok := parseComposeCmd(prog, "compose status", "compose status <app>", args, 1, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	st, err := cmd.client.GetComposeStack(context.Background(), cmd.args[0])
	if err != nil {
		return reportError(stdout, stderr, cmd.json, fmt.Errorf("compose status %q: %w", cmd.args[0], err))
	}
	return renderCompose(stdout, stderr, cmd, st, func() {
		_, _ = fmt.Fprintf(stdout, "%s: %s (revision %d)\n", st.AppID, st.Phase, st.Revision)
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "SERVICE\tREADY\tREASON\tIMAGE\tDEPENDS ON\tMESSAGE")
		for _, s := range st.Services {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", s.Key, s.Ready, dashIfEmpty(s.Reason), s.Image, dashJoin(s.DependsOn), flattenCell(s.Message))
		}
		_ = tw.Flush()
		for _, s := range st.Services {
			if s.Protected {
				_, _ = fmt.Fprintf(stdout, "protected: %s (%s), a deploy or rollback that changes it is refused; unlock with: %s apps unprotect %s\n", s.Name, s.ProtectedReason, prog, s.Name)
			}
		}
	})
}

func runComposeRevisions(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	cmd, code, ok := parseComposeCmd(prog, "compose revisions", "compose revisions <app>", args, 1, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	revs, err := cmd.client.ListComposeRevisions(context.Background(), cmd.args[0])
	if err != nil {
		return reportError(stdout, stderr, cmd.json, fmt.Errorf("compose revisions %q: %w", cmd.args[0], err))
	}
	return renderCompose(stdout, stderr, cmd, revs, func() {
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "REVISION\tSOURCE\tCREATED\tBY\tPROFILES")
		for _, r := range revs {
			_, _ = fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", r.Revision, r.Source, r.CreatedAt, dashIfEmpty(r.CreatedBy), dashJoin(r.Profiles))
		}
		_ = tw.Flush()
	})
}

func renderCompose(stdout, stderr io.Writer, cmd composeCmd, data any, table func()) int {
	if err := renderResult(stdout, cmd.of.Format, cmd.of.Query, data, table); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func dashJoin(v []string) string {
	if len(v) == 0 {
		return "-"
	}
	return strings.Join(v, ",")
}

func portOrDash(p int) string {
	if p == 0 {
		return "-"
	}
	return fmt.Sprint(p)
}
