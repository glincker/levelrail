// build: 93ca80cd28c0

package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-git/go-git/v5"
	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/iac"
)

const rollbackWarning = "Rollback restores configuration only. Secret values and database contents are NOT rolled back."

func stackUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s stack <command> [flags]

Stacks keep a named set of resources in git, plan each change, apply it as a
numbered revision and roll back to any earlier one. Needs APP_EXPERIMENTAL=iac.

Commands:
  templates                             list the bundled starter stacks
  init <template> [--dir D] [--set k=v] copy a starter stack into a directory
  list                                  list stacks
  show <name>                           one stack with its owned resources
  unmanaged                             apps and databases no stack owns
  create <name> --project P|--scope install  create an empty stack
  plan <name> -f PATH [flags]           show what an apply would change
  apply <name> -f PATH [flags]          apply the files as a new revision
  history <name> [--limit N]            revisions, newest first
  show-revision <name> <n>              documents, plan and result of one revision
  diff <name> <n> [--against M|live]    compare a revision with another or with live state
  rollback <name> <n> [--dry-run] [--yes]  apply the documents of revision n as a new revision
  approve <name> <n> [--secret ...]     approve a pending revision (root, never the requester)
  reject <name> <n> [--reason TEXT]     reject a pending revision (root)
  pin <name> <n>                        refuse applies except a rollback to revision n
  unpin <name>                          remove the pin
  unlock <name>                         release a stuck apply lease (root only)
  delete <name> [--mode forget|destroy] stop managing a stack, or also delete its resources
  adopt-from-export <stack> -f DIR      write the live compose revision next to its referencing App, verify an empty plan
  drift <name>                          declared versus live drift; exit 2 when drifted, 0 when clean
  settings <name> [flags]               show or change --allow-prune, --drift, --require-approval (root only)
  trust add|list|remove <name> ...      OIDC trusts so CI needs no stored token (root only)
  sync status|set|refresh|apply|webhook-secret rotate <stack> ...   git sync of a stack
  cloud-state list|recover <name> ...   list or clear quarantined cloud state (root only)

Run '%[1]s stack <command> --help' for the flags of a command.
`, prog)
}

func runStack(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		_, _ = fmt.Fprint(stderr, stackUsage(prog))
		if len(args) == 0 {
			return exitUsage
		}
		return exitOK
	}
	rest := args[1:]
	switch args[0] {
	case "templates":
		return stackTemplates(prog, rest, stdout, stderr)
	case "init":
		return stackInit(prog, rest, stdout, stderr)
	case "list":
		return stackList(prog, rest, stdout, stderr, lookupEnv)
	case "unmanaged":
		return stackUnmanaged(prog, rest, stdout, stderr, lookupEnv)
	case "show":
		return stackShow(prog, rest, stdout, stderr, lookupEnv)
	case "create":
		return stackCreate(prog, rest, stdout, stderr, lookupEnv)
	case "plan":
		return stackPlan(prog, rest, stdout, stderr, lookupEnv)
	case "apply":
		return stackApply(prog, rest, stdout, stderr, lookupEnv)
	case "history":
		return stackHistory(prog, rest, stdout, stderr, lookupEnv)
	case "show-revision":
		return stackShowRevision(prog, rest, stdout, stderr, lookupEnv)
	case "diff":
		return stackDiff(prog, rest, stdout, stderr, lookupEnv)
	case "rollback":
		return stackRollback(prog, rest, stdout, stderr, lookupEnv)
	case "approve":
		return stackApprove(prog, rest, stdout, stderr, lookupEnv)
	case "reject":
		return stackReject(prog, rest, stdout, stderr, lookupEnv)
	case "pin":
		return stackPin(prog, rest, stdout, stderr, lookupEnv)
	case "unpin":
		return stackSimple(prog, "unpin", rest, stdout, stderr, lookupEnv)
	case "unlock":
		return stackSimple(prog, "unlock", rest, stdout, stderr, lookupEnv)
	case "delete":
		return stackDelete(prog, rest, stdout, stderr, lookupEnv)
	case "adopt-from-export":
		return stackAdoptFromExport(prog, rest, stdout, stderr, lookupEnv)
	case "drift":
		return stackDrift(prog, rest, stdout, stderr, lookupEnv)
	case "settings":
		return stackSettings(prog, rest, stdout, stderr, lookupEnv)
	case "cloud-state":
		return runStackCloudState(prog, rest, stdout, stderr, lookupEnv)
	case "trust":
		return runStackTrust(prog, rest, stdout, stderr, lookupEnv)
	case "sync":
		return runStackSync(prog, rest, stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprintf(stderr, "%s stack: unknown command %q\n\n%s", prog, args[0], stackUsage(prog))
	return exitUsage
}

func stackCmdUsage(prog, sub, synopsis, flags string) string {
	return fmt.Sprintf("Usage:\n  %s stack %s %s\n%s%s", prog, sub, synopsis, flags, commonFlagsHelp)
}

// stackPositionals checks the positional count after flags were parsed.
func stackPositionals(c cliCall, prog, sub, synopsis string, want int) ([]string, int, bool) {
	pos := c.fs.Args()
	if len(pos) != want {
		code := c.invalid("usage: %s stack %s %s", prog, sub, synopsis)
		return nil, code, false
	}
	return pos, exitOK, true
}

func parseRevision(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 0, newValidationError("revision must be a positive number, got %q", s)
	}
	return n, nil
}

func stackList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseCLICall(prog, "stack list", stackCmdUsage(prog, "list", "", ""), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	list, raw, err := c.client.ListStacks(context.Background())
	if err != nil {
		return iacFail(c, err)
	}
	return c.render(raw, func() { printStackList(c.stdout, list) })
}

func stackShow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseCLICall(prog, "stack show", stackCmdUsage(prog, "show", "<name>", ""), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	pos, code, ok := stackPositionals(c, prog, "show", "<name>", 1)
	if !ok {
		return code
	}
	s, raw, err := c.client.GetStack(context.Background(), pos[0])
	if err != nil {
		return iacFail(c, err)
	}
	return c.render(raw, func() {
		printStack(c.stdout, s)
		printStackShowFailure(context.Background(), c.client, c.stdout, c.stderr, prog, s)
	})
}

func stackSettingsFlags(fs *flag.FlagSet) (allowPrune *bool, drift *string, approval *bool) {
	allowPrune = fs.Bool("allow-prune", false, "let this stack delete resources it created (root only)")
	drift = fs.String("drift", "", "drift policy: warn or lock (root only)")
	approval = fs.Bool("require-approval", false, "hold applies for approval (root only)")
	return
}

func stackCreate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var project, scope, drift *string
	var allowPrune, approval *bool
	c, code, ok := parseCLICall(prog, "stack create", stackCmdUsage(prog, "create", "<name> --project P | --scope install [flags]", `
Flags:
  --scope S            project (default) or install; an install stack has no project
  --project P          project the stack belongs to (required unless --scope install)
  --allow-prune        let this stack delete resources it created (root only)
  --drift warn|lock    drift policy (root only)
  --require-approval   hold applies for approval (root only)
`), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		scope = fs.String("scope", "project", "stack scope: project or install")
		project = fs.String("project", "", "project the stack belongs to")
		allowPrune, drift, approval = stackSettingsFlags(fs)
	})
	if !ok {
		return code
	}
	pos, code, ok := stackPositionals(c, prog, "create", "<name> --project P | --scope install", 1)
	if !ok {
		return code
	}
	switch *scope {
	case "install":
		if *project != "" {
			return c.invalid("--project cannot be used with --scope install")
		}
	case "project":
		if *project == "" {
			return c.invalid("--project is required")
		}
	default:
		return c.invalid("--scope must be project or install")
	}
	req := apiclient.StackCreateRequest{Name: pos[0], Scope: *scope, Project: *project, DriftPolicy: *drift}
	if flagWasSet(c.fs, "allow-prune") {
		req.AllowPrune = allowPrune
	}
	if flagWasSet(c.fs, "require-approval") {
		req.RequireApproval = approval
	}
	s, raw, err := c.client.CreateStack(context.Background(), req)
	if err != nil {
		return iacFail(c, err)
	}
	return c.render(raw, func() {
		if *scope == "install" {
			_, _ = fmt.Fprintf(c.stdout, "created install stack %s\n", s.Name)
			return
		}
		_, _ = fmt.Fprintf(c.stdout, "created stack %s in project %s\n", s.Name, s.Project)
	})
}

func stackSettings(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var drift *string
	var allowPrune, approval *bool
	c, code, ok := parseCLICall(prog, "stack settings", stackCmdUsage(prog, "settings", "<name> [--allow-prune[=false]] [--drift warn|lock] [--require-approval[=false]]", `
Without flags, prints the current settings. Changing them needs a root token.
`), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) { allowPrune, drift, approval = stackSettingsFlags(fs) })
	if !ok {
		return code
	}
	pos, code, ok := stackPositionals(c, prog, "settings", "<name> [flags]", 1)
	if !ok {
		return code
	}
	var set apiclient.StackSettings
	changed := false
	if flagWasSet(c.fs, "allow-prune") {
		set.AllowPrune, changed = allowPrune, true
	}
	if flagWasSet(c.fs, "drift") {
		if *drift != "warn" && *drift != "lock" {
			return c.invalid("--drift must be warn or lock")
		}
		set.DriftPolicy, changed = drift, true
	}
	if flagWasSet(c.fs, "require-approval") {
		set.RequireApproval, changed = approval, true
	}
	var s apiclient.StackInfo
	var raw json.RawMessage
	var err error
	if changed {
		s, raw, err = c.client.UpdateStackSettings(context.Background(), pos[0], set)
	} else {
		s, raw, err = c.client.GetStack(context.Background(), pos[0])
	}
	if err != nil {
		return iacFail(c, err)
	}
	return c.render(raw, func() { printStackSettings(c.stdout, s) })
}

func stackSimple(prog, sub string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseCLICall(prog, "stack "+sub, stackCmdUsage(prog, sub, "<name>", ""), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	pos, code, ok := stackPositionals(c, prog, sub, "<name>", 1)
	if !ok {
		return code
	}
	var raw json.RawMessage
	var err error
	msg := ""
	if sub == "unpin" {
		_, raw, err = c.client.UnpinStack(context.Background(), pos[0])
		msg = "removed the pin from stack " + pos[0]
	} else {
		_, raw, err = c.client.UnlockStack(context.Background(), pos[0])
		msg = "released the apply lease of stack " + pos[0]
	}
	if err != nil {
		return iacFail(c, err)
	}
	return c.render(raw, func() { _, _ = fmt.Fprintln(c.stdout, msg) })
}

func stackPin(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseCLICall(prog, "stack pin", stackCmdUsage(prog, "pin", "<name> <n>", "\nWhile pinned, applies are refused except a rollback to revision n.\nRemove the pin with: "+prog+" stack unpin <name>\n"), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	pos, code, ok := stackPositionals(c, prog, "pin", "<name> <n>", 2)
	if !ok {
		return code
	}
	n, err := parseRevision(pos[1])
	if err != nil {
		return c.fail(err)
	}
	_, raw, err := c.client.PinStack(context.Background(), pos[0], n)
	if err != nil {
		return iacFail(c, err)
	}
	return c.render(raw, func() {
		_, _ = fmt.Fprintf(c.stdout, "pinned stack %s to revision %d\n", pos[0], n)
	})
}

func stackDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var mode *string
	var yes, deleteData *bool
	c, code, ok := parseCLICall(prog, "stack delete", stackCmdUsage(prog, "delete", "<name> [--mode forget|destroy] [--delete-data] [--yes]", `
  --mode forget    stop managing the stack, keep every resource (default)
  --mode destroy   also delete the apps the stack owns (root only); databases and their data are kept
  --delete-data    with --mode destroy, also delete the databases the stack owns and their volumes (root or write:sensitive, never recoverable)
  --yes            do not ask for confirmation
`), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		mode = fs.String("mode", "forget", "forget or destroy")
		deleteData = fs.Bool("delete-data", false, "with --mode destroy, also delete the databases the stack owns and their data")
		yes = fs.Bool("yes", false, "do not ask for confirmation")
	})
	if !ok {
		return code
	}
	pos, code, ok := stackPositionals(c, prog, "delete", "<name> [--mode forget|destroy]", 1)
	if !ok {
		return code
	}
	if *mode != "forget" && *mode != "destroy" {
		return c.invalid("--mode must be forget or destroy")
	}
	if *deleteData && *mode != "destroy" {
		return c.invalid("--delete-data needs --mode destroy")
	}
	if !*yes {
		q := fmt.Sprintf("Forget stack %s (resources are kept)", pos[0])
		if *mode == "destroy" {
			q = fmt.Sprintf("DESTROY stack %s and delete the apps it owns (databases and data are kept)", pos[0])
		}
		if *deleteData {
			q = fmt.Sprintf("DESTROY stack %s, delete the apps it owns AND the databases with their data (cannot be undone)", pos[0])
		}
		if err := stackConfirm(stderr, q); err != nil {
			return iacFail(c, err)
		}
	}
	res, raw, err := c.client.DeleteStackData(context.Background(), pos[0], *mode, *deleteData)
	if err != nil {
		return iacFail(c, err)
	}
	rc := c.render(raw, func() { printStackDelete(c.stdout, res) })
	if len(res.Failed) > 0 {
		return iacExitError
	}
	return rc
}

func stackHistory(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var limit *int
	c, code, ok := parseCLICall(prog, "stack history", stackCmdUsage(prog, "history", "<name> [--limit N]", ""), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		limit = fs.Int("limit", 0, "show at most this many revisions (default: the server's default)")
	})
	if !ok {
		return code
	}
	pos, code, ok := stackPositionals(c, prog, "history", "<name> [--limit N]", 1)
	if !ok {
		return code
	}
	h, raw, err := c.client.StackHistory(context.Background(), pos[0], *limit)
	if err != nil {
		return iacFail(c, err)
	}
	return c.render(raw, func() { printStackHistory(c.stdout, h) })
}

func stackShowRevision(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseCLICall(prog, "stack show-revision", stackCmdUsage(prog, "show-revision", "<name> <n>", ""), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	pos, code, ok := stackPositionals(c, prog, "show-revision", "<name> <n>", 2)
	if !ok {
		return code
	}
	n, err := parseRevision(pos[1])
	if err != nil {
		return c.fail(err)
	}
	d, raw, err := c.client.StackRevision(context.Background(), pos[0], n)
	if err != nil {
		return iacFail(c, err)
	}
	return c.render(raw, func() { printStackRevision(c.stdout, pos[0], d) })
}

func stackDiff(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var against *string
	c, code, ok := parseCLICall(prog, "stack diff", stackCmdUsage(prog, "diff", "<name> <n> [--against M|live]", "\nWithout --against, revision n is compared with the one before it.\n"), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		against = fs.String("against", "", "revision number or live")
	})
	if !ok {
		return code
	}
	pos, code, ok := stackPositionals(c, prog, "diff", "<name> <n> [--against M|live]", 2)
	if !ok {
		return code
	}
	n, err := parseRevision(pos[1])
	if err != nil {
		return c.fail(err)
	}
	if *against != "" && *against != "live" {
		if _, err := parseRevision(*against); err != nil {
			return c.invalid("--against must be a revision number or live")
		}
	}
	d, raw, err := c.client.StackRevisionDiff(context.Background(), pos[0], n, *against)
	if err != nil {
		return iacFail(c, err)
	}
	return c.render(raw, func() { printStackDiff(c.stdout, d) })
}

// stackManifestFlags are the flags shared by plan, apply and rollback.
type stackManifestFlags struct {
	files     stringListFlag
	project   *string
	prune     *bool
	pruneSet  bool
	weaken    *bool
	massPrune *bool
	vars      stringMapFlag
	varFiles  stringListFlag
	values    stringListFlag
	allowEnv  stringListFlag
	secrets   stringMapFlag
	// confirmDestroy is set only on plan and apply; nil elsewhere.
	confirmDestroy *string
}

const confirmDestroyHelp = "stack name typed to allow deleting compose apps and cloud resources in this run (--yes never implies it)"

func bindConfirmDestroy(fs *flag.FlagSet, f *stackManifestFlags) {
	f.confirmDestroy = fs.String("confirm-destroy", "", confirmDestroyHelp)
}

func bindStackManifestFlags(fs *flag.FlagSet, withFiles bool) *stackManifestFlags {
	f := &stackManifestFlags{vars: stringMapFlag{}, secrets: stringMapFlag{}, weaken: new(bool), massPrune: new(bool)}
	if withFiles {
		fs.BoolVar(f.weaken, "allow-weaken", false, "accept Setting documents that weaken a security protection (human root session only)")
		fs.BoolVar(f.massPrune, "allow-mass-prune", false, "let a prune delete more than the stack prune guard allows (see settings stacks.prune_max_percent and stacks.prune_max_count)")
		fs.Var(&f.files, "f", "resource file, directory or - for stdin (repeatable)")
		f.project = fs.String("project", "", "project of the stack (default: the Stack document)")
		f.prune = new(bool)
		fs.Var(&trackedBool{val: f.prune, set: &f.pruneSet}, "prune", "delete resources the files no longer declare (default: the Stack document)")
		fs.Var(f.vars, "var", "NAME=VALUE for a ${{ env.NAME }} placeholder")
		fs.Var(&f.varFiles, "var-file", "file of KEY=VALUE lines for placeholders (repeatable)")
		fs.Var(&f.values, "values", "flat YAML file of placeholder values (repeatable, later wins)")
		fs.Var(&f.allowEnv, "allow-env", "NAME[,NAME] or PREFIX* that placeholders may read from the environment")
	}
	fs.Var(f.secrets, "secret", "NAME=ENVVAR, read the secret value from a local environment variable (also env:VAR or file:PATH)")
	return f
}

// trackedBool is a bool flag that records whether it was given at all.
type trackedBool struct {
	val *bool
	set *bool
}

func (b *trackedBool) IsBoolFlag() bool { return true }
func (b *trackedBool) String() string {
	if b == nil || b.val == nil {
		return "false"
	}
	return strconv.FormatBool(*b.val)
}
func (b *trackedBool) Set(v string) error {
	p, err := strconv.ParseBool(v)
	if err != nil {
		return err
	}
	*b.val, *b.set = p, true
	return nil
}

var stackDocSplit = regexp.MustCompile(`(?m)^---[ \t]*$`)

type stackDocHead struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec iac.StackSpec `yaml:"spec"`
}

// stripStackDocs removes kind: Stack documents because the resource parser does
// not know them. The first one found supplies the defaults.
func stripStackDocs(files []apiclient.IaCFile) (out []apiclient.IaCFile, stack *stackDocHead, err error) {
	for _, f := range files {
		var kept []string
		found := false
		for _, chunk := range stackDocSplit.Split(f.Content, -1) {
			var head stackDocHead
			if yaml.Unmarshal([]byte(chunk), &head) == nil && head.Kind == string(iac.KindStack) {
				found = true
				if stack != nil {
					return nil, nil, newValidationError("more than one Stack document (%s)", f.Name)
				}
				h := head
				stack = &h
				continue
			}
			if strings.TrimSpace(chunk) != "" {
				kept = append(kept, chunk)
			}
		}
		if !found {
			out = append(out, f)
			continue
		}
		if len(kept) > 0 {
			out = append(out, apiclient.IaCFile{Name: f.Name, Content: strings.Join(kept, "\n---\n")})
		}
	}
	return out, stack, nil
}

// buildStackRequest reads the files, drops the Stack document and resolves
// vars and secrets. Flags win over the Stack document.
func buildStackRequest(name string, f *stackManifestFlags, lookupEnv func(string) (string, bool)) (apiclient.StackRequest, error) {
	if len(f.files) == 0 {
		return apiclient.StackRequest{}, newValidationError("pass at least one -f file, directory or -")
	}
	if f.confirmDestroy != nil && *f.confirmDestroy != "" && *f.confirmDestroy != name {
		return apiclient.StackRequest{}, newValidationError("--confirm-destroy must equal the stack name %q", name)
	}
	all, attachments, err := readIaCInputNamed(f.files, true)
	if err != nil {
		return apiclient.StackRequest{}, err
	}
	files, doc, err := stripStackDocs(all)
	if err != nil {
		return apiclient.StackRequest{}, err
	}
	if len(files) == 0 {
		return apiclient.StackRequest{}, newValidationError("the files hold only a Stack document, add the resources to apply")
	}
	req := apiclient.StackRequest{Files: files, Attachments: attachments, Project: *f.project, Prune: *f.prune, AllowWeaken: *f.weaken, AllowMassPrune: *f.massPrune}
	if f.confirmDestroy != nil {
		req.ConfirmDestroy = *f.confirmDestroy
	}
	if doc != nil {
		if doc.Metadata.Name != "" && doc.Metadata.Name != name {
			return apiclient.StackRequest{}, newValidationError("the Stack document is named %q but the command names %q", doc.Metadata.Name, name)
		}
		if req.Project == "" {
			req.Project = doc.Spec.Project
		}
		// An explicit --prune or --prune=false beats a document that may come from a PR.
		if !f.pruneSet {
			req.Prune = doc.Spec.Prune
		}
	}
	if req.Vars, err = resolveVars(files, varSources{vars: f.vars, varFiles: f.varFiles, values: f.values, allowEnv: f.allowEnv}, lookupEnv); err != nil {
		return apiclient.StackRequest{}, err
	}
	return req, nil
}

// resolveStackSecrets accepts NAME=ENVVAR as well as the env: and file: forms.
func resolveStackSecrets(specs map[string]string, lookupEnv func(string) (string, bool)) (map[string]string, error) {
	norm := make(map[string]string, len(specs))
	for k, v := range specs {
		if !strings.HasPrefix(v, "env:") && !strings.HasPrefix(v, "file:") {
			v = "env:" + v
		}
		norm[k] = v
	}
	return resolveSecretFlags(norm, lookupEnv)
}

// redactWriter hides secret values from anything the command prints, such as
// a server message that echoes a request.
type redactWriter struct {
	w      io.Writer
	values []string
}

func (r redactWriter) Write(p []byte) (int, error) {
	out := string(p)
	for _, v := range r.values {
		out = strings.ReplaceAll(out, v, "***")
	}
	if _, err := io.WriteString(r.w, out); err != nil {
		return 0, err
	}
	return len(p), nil
}

func redactCall(c cliCall, secrets map[string]string) cliCall {
	var vals []string
	for _, v := range secrets {
		if len(v) >= 4 {
			vals = append(vals, v)
		}
	}
	if len(vals) == 0 {
		return c
	}
	c.stdout = redactWriter{c.stdout, vals}
	c.stderr = redactWriter{c.stderr, vals}
	return c
}

func stackPlan(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var mf *stackManifestFlags
	var exitCode *bool
	var jf *stackJobFlags
	c, code, ok := parseCLICall(prog, "stack plan", stackCmdUsage(prog, "plan", "<name> -f file|dir [flags]", `
Prints what an apply would change and changes nothing. Any kind: Stack
document in the files is removed before sending; it supplies the default
project and prune. Exit codes: 0 ok, 1 error, 2 changes pending (--exit-code).

Flags:
  -f PATH              resource file, directory or "-" for stdin (repeatable)
  --project P          project of the stack (needed when the stack does not exist yet)
  --prune              plan deletions of resources the files no longer declare
  --confirm-destroy S  stack name typed to allow deleting compose apps and cloud resources in this run
  --allow-weaken       accept Setting documents that weaken a security protection (human root session only)
  --allow-mass-prune   let a prune delete more than the prune guard allows (runtime settings stacks.prune_max_percent, stacks.prune_max_count)
  --var NAME=VALUE     value for a ${{ env.NAME }} placeholder (repeatable)
  --values FILE.yaml   flat YAML map of placeholder values (repeatable, later wins; beats --var-file)
  --var-file PATH      KEY=VALUE lines for placeholders (repeatable)
  --allow-env NAMES    names (or PREFIX*) placeholders may read from your environment
  --secret NAME=ENVVAR secret value read from a local environment variable; never printed
  --exit-code          exit 2 when changes are pending
  --wait-timeout D     how long to wait for an async cloud plan job (default 30m)
  --supersede          retire a revision awaiting approval that this plan replaces

A cloud plan runs as a job: the command polls it and prints the plan like a
sync one. Ctrl-C leaves the job running. A failed job exits 1 with its code.
`), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		mf = bindStackManifestFlags(fs, true)
		bindConfirmDestroy(fs, mf)
		exitCode = fs.Bool("exit-code", false, "exit 2 when changes are pending")
		jf = bindStackJobFlags(fs)
	})
	if !ok {
		return code
	}
	pos, code, ok := stackPositionals(c, prog, "plan", "<name> -f file|dir", 1)
	if !ok {
		return code
	}
	req, err := buildStackRequest(pos[0], mf, lookupEnv)
	if err != nil {
		return iacFail(c, err)
	}
	// Secrets join the plan hash, so plan must send them the way apply does.
	secrets, err := resolveStackSecrets(mf.secrets, lookupEnv)
	if err != nil {
		return iacFail(c, err)
	}
	c = redactCall(c, secrets)
	req.Secrets = secrets
	res, raw, err := planStackWait(context.Background(), c, pos[0], req, jf)
	if err != nil {
		return iacFail(c, err)
	}
	if rc := c.render(raw, func() { printStackPlan(c.stdout, res); printDestroyHint(c.stdout, prog, pos[0], res.Plan, mf.files) }); rc != exitOK {
		return rc
	}
	switch {
	case res.Plan.Summary.Error > 0:
		return iacExitError
	case res.Plan.Pending() && *exitCode:
		return iacExitPending
	}
	return exitOK
}

// stackRunFlags are the flags of the calls that write a revision.
type stackRunFlags struct {
	*stackManifestFlags
	expectedHash    *string
	noDeploy        *bool
	continueOnError *bool
	idemKey         *string
	yes             *bool
	job             *stackJobFlags
	wait            *applyWaitFlags
}

func bindStackRunFlags(fs *flag.FlagSet, withFiles bool) *stackRunFlags {
	f := &stackRunFlags{stackManifestFlags: bindStackManifestFlags(fs, withFiles)}
	f.expectedHash = fs.String("expected-plan-hash", "", "refuse to apply when the plan no longer has this hash")
	f.noDeploy = fs.Bool("no-deploy", false, "do not restart running apps to apply env changes")
	f.continueOnError = fs.Bool("continue-on-error", false, "keep applying after an item fails")
	f.idemKey = fs.String("idempotency-key", "", "make a retry return the stored revision (default: the CI run when set, else random per run)")
	f.yes = fs.Bool("yes", false, "do not ask for confirmation")
	f.job = bindStackJobFlags(fs)
	return f
}

func (f *stackRunFlags) fill(req *apiclient.StackRequest, secrets map[string]string, lookupEnv func(string) (string, bool)) {
	req.Secrets = secrets
	req.NoDeploy = *f.noDeploy
	req.ContinueOnError = *f.continueOnError
	req.ExpectedPlanHash = *f.expectedHash
	meta := detectStackGit(lookupEnv)
	req.GitRepo, req.GitRef, req.GitSHA, req.CIRunURL = meta.repo, meta.ref, meta.sha, meta.runURL
}

const stackRunFlagsHelp = `
  --expected-plan-hash H   refuse (409) when the plan no longer has this hash
  --no-deploy              do not restart running apps to apply env changes
  --continue-on-error      keep applying after an item fails
  --secret NAME=ENVVAR     secret value read from a local environment variable; never printed or stored
  --idempotency-key K      a retry with the same key returns the stored revision
  --yes                    do not ask for confirmation` + stackJobFlagsHelp + applyWaitHelp + `
`

func stackApply(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var rf *stackRunFlags
	c, code, ok := parseCLICall(prog, "stack apply", stackCmdUsage(prog, "apply", "<name> -f file|dir [flags]", `
Applies the files as the next revision. Git repository, ref, commit and CI run
are filled from GITHUB_* variables or the local checkout. Exit codes: 0 applied,
1 error, 409/422 or a revision that ended partial or failed.

Flags:
  --confirm-destroy S      stack name typed to allow deleting compose apps and cloud resources in this run; --yes does not imply it
  -f PATH, --project P, --prune, --allow-weaken, --allow-mass-prune, --var, --values, --var-file, --allow-env   as for plan`+stackRunFlagsHelp), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		rf = bindStackRunFlags(fs, true)
		rf.wait = bindApplyWaitFlags(fs)
		bindConfirmDestroy(fs, rf.stackManifestFlags)
	})
	if !ok {
		return code
	}
	pos, code, ok := stackPositionals(c, prog, "apply", "<name> -f file|dir", 1)
	if !ok {
		return code
	}
	name := pos[0]
	req, err := buildStackRequest(name, rf.stackManifestFlags, lookupEnv)
	if err != nil {
		return iacFail(c, err)
	}
	secrets, err := resolveStackSecrets(rf.secrets, lookupEnv)
	if err != nil {
		return iacFail(c, err)
	}
	c = redactCall(c, secrets)
	rf.fill(&req, secrets, lookupEnv)
	ctx := context.Background()
	if !*rf.yes {
		if rc, done := stackConfirmPlan(ctx, prog, c, rf, name, &req); done {
			return rc
		}
	}
	req.IdempotencyKey = stackIdemKey(*rf.idemKey, lookupEnv, "stack-apply", name, filesDigest(req.Files), stackRequestDigest(req))
	res, raw, err := c.client.ApplyStack(apiclient.WithIdempotencyKey(ctx, req.IdempotencyKey), name, req)
	if err != nil {
		return iacFail(c, err)
	}
	if !*rf.wait.on {
		return finishStackRun(c, raw, res, "applied")
	}
	return finishStackWait(ctx, c, rf.wait, lookupEnv, res, "applied")
}

// stackConfirmPlan prints the plan and asks. It pins the apply to the plan the
// operator saw unless --expected-plan-hash was given. done is true when the
// command should stop with rc.
func stackConfirmPlan(ctx context.Context, prog string, c cliCall, rf *stackRunFlags, name string, req *apiclient.StackRequest) (rc int, done bool) {
	for _, f := range rf.files {
		if f == "-" {
			return iacFail(c, errors.New("stdin holds the files, so confirmation is not possible: pass --yes")), true
		}
	}
	plan, _, err := planStackWait(ctx, c, name, *req, rf.job)
	if err != nil {
		return iacFail(c, err), true
	}
	if !c.jsonOut {
		printStackPlan(c.stdout, plan)
		printDestroyHint(c.stderr, prog, name, plan.Plan, rf.files)
	}
	if plan.Plan.Summary.Error > 0 && !*rf.continueOnError {
		_, _ = fmt.Fprintln(c.stderr, "the plan has errors; nothing was applied (use --continue-on-error to apply the rest)")
		return iacExitError, true
	}
	if !plan.Plan.Pending() {
		return exitOK, true
	}
	q := fmt.Sprintf("Apply %d change(s) to stack %s", plan.Plan.Summary.Create+plan.Plan.Summary.Update+plan.Plan.Summary.Delete, name)
	if plan.Plan.Summary.Delete > 0 {
		q += fmt.Sprintf(", including %d DELETION(S)", plan.Plan.Summary.Delete)
	}
	if err := stackConfirm(c.stderr, q); err != nil {
		return iacFail(c, err), true
	}
	if req.ExpectedPlanHash == "" {
		req.ExpectedPlanHash = plan.Plan.Hash
	}
	return exitOK, false
}

func finishStackRun(c cliCall, raw json.RawMessage, res apiclient.StackApplyResponse, verb string) int {
	rc := c.render(raw, func() { printStackRun(c.stdout, res, verb) })
	if rc != exitOK {
		return rc
	}
	return stackRunExit(c, res)
}

func stackRunExit(c cliCall, res apiclient.StackApplyResponse) int {
	if res.Revision == nil {
		return iacExitError
	}
	switch iac.RevisionStatus(res.Revision.Status) {
	case iac.RevisionPendingApproval:
		_, _ = fmt.Fprintf(c.stderr, "revision %d awaits approval; nothing was applied\n", res.Revision.Number)
		return iacExitPending
	case iac.RevisionPartial, iac.RevisionFailed:
		_, _ = fmt.Fprintf(c.stderr, "revision %d ended %s\n", res.Revision.Number, res.Revision.Status)
		return iacExitError
	}
	return exitOK
}

func stackRollback(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var rf *stackRunFlags
	var dryRun *bool
	c, code, ok := parseCLICall(prog, "stack rollback", stackCmdUsage(prog, "rollback", "<name> <n> [flags]", `
Applies the documents of revision n as a new revision. History is not rewritten.
`+rollbackWarning+`

Flags:
  --dry-run                show what revision n would change against live state, apply nothing
  --wait                   poll the rolled back apps until each is running or failed
  --ready-timeout D        how long --wait polls (default 5m)
  --ready-interval D       pause between --wait polls (default 3s)`+stackRunFlagsHelp), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		rf = bindStackRunFlags(fs, false)
		rf.wait = bindApplyWaitFlags(fs)
		dryRun = fs.Bool("dry-run", false, "show the diff against live state and apply nothing")
	})
	if !ok {
		return code
	}
	pos, code, ok := stackPositionals(c, prog, "rollback", "<name> <n>", 2)
	if !ok {
		return code
	}
	n, err := parseRevision(pos[1])
	if err != nil {
		return c.fail(err)
	}
	if *dryRun {
		d, raw, err := c.client.StackRevisionDiff(context.Background(), pos[0], n, "live")
		if err != nil {
			return iacFail(c, err)
		}
		return c.render(raw, func() { printStackDiff(c.stdout, d) })
	}
	secrets, err := resolveStackSecrets(rf.secrets, lookupEnv)
	if err != nil {
		return iacFail(c, err)
	}
	c = redactCall(c, secrets)
	_, _ = fmt.Fprintln(c.stderr, "warning: "+rollbackWarning)
	if !*rf.yes {
		if err := stackConfirm(c.stderr, fmt.Sprintf("Roll back stack %s to revision %d", pos[0], n)); err != nil {
			return iacFail(c, err)
		}
	}
	var req apiclient.StackRequest
	rf.fill(&req, secrets, lookupEnv)
	req.IdempotencyKey = stackIdemKey(*rf.idemKey, lookupEnv, "stack-rollback", pos[0], strconv.Itoa(n), stackRequestDigest(req))
	res, raw, err := c.client.RollbackStack(apiclient.WithIdempotencyKey(context.Background(), req.IdempotencyKey), pos[0], n, req)
	if err != nil {
		return iacFail(c, err)
	}
	if !*rf.wait.on {
		return finishStackRun(c, raw, res, "rolled back")
	}
	return finishStackWait(context.Background(), c, rf.wait, lookupEnv, res, "rolled back")
}

func stackApprove(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var mf *stackManifestFlags
	var expected, idemKey, confirmDestroy *string
	c, code, ok := parseCLICall(prog, "stack approve", stackCmdUsage(prog, "approve", "<name> <n> [flags]", `
Approves a revision that is awaiting approval and applies it. Needs root, and
the requester cannot approve their own revision. Secrets are never stored with
a pending revision, so pass them again here.

Flags:
  --secret NAME=ENVVAR     secret value read from a local environment variable; never printed or stored
  --expected-plan-hash H   refuse (409) when the pending revision has another plan hash
  --idempotency-key K      a retry with the same key returns the stored result (default: random per run)
  --confirm-destroy NAME   the stack name, typed, to let the approved plan delete cloud resources
`), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		mf = bindStackManifestFlags(fs, false)
		expected = fs.String("expected-plan-hash", "", "refuse when the pending revision has another plan hash")
		idemKey = fs.String("idempotency-key", "", "a retry with the same key returns the stored result")
		confirmDestroy = fs.String("confirm-destroy", "", "stack name typed to allow cloud deletions")
	})
	if !ok {
		return code
	}
	pos, code, ok := stackPositionals(c, prog, "approve", "<name> <n>", 2)
	if !ok {
		return code
	}
	n, err := parseRevision(pos[1])
	if err != nil {
		return c.fail(err)
	}
	if *confirmDestroy != "" && *confirmDestroy != pos[0] {
		return c.invalid("--confirm-destroy must equal the stack name %q", pos[0])
	}
	secrets, err := resolveStackSecrets(mf.secrets, lookupEnv)
	if err != nil {
		return iacFail(c, err)
	}
	c = redactCall(c, secrets)
	body := apiclient.StackApproveRequest{Secrets: secrets, ExpectedPlanHash: *expected, ConfirmDestroy: *confirmDestroy}
	key := stackIdemKey(*idemKey, lookupEnv, "stack-approve", pos[0], strconv.Itoa(n), *expected, *confirmDestroy, strings.Join(secretNames(secrets), ","))
	res, raw, err := c.client.ApproveStack(apiclient.WithIdempotencyKey(context.Background(), key), pos[0], n, body)
	if err != nil {
		return iacFail(c, err)
	}
	return finishStackRun(c, raw, res, "approved")
}

func stackReject(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var reason *string
	c, code, ok := parseCLICall(prog, "stack reject", stackCmdUsage(prog, "reject", "<name> <n> [--reason TEXT]", `
Rejects a revision that is awaiting approval. It moves to failed and nothing is applied.

Flags:
  --reason TEXT   why, recorded with the revision and the audit log
`), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		reason = fs.String("reason", "", "why the revision is rejected")
	})
	if !ok {
		return code
	}
	pos, code, ok := stackPositionals(c, prog, "reject", "<name> <n>", 2)
	if !ok {
		return code
	}
	n, err := parseRevision(pos[1])
	if err != nil {
		return c.fail(err)
	}
	_, raw, err := c.client.RejectStack(context.Background(), pos[0], n, *reason)
	if err != nil {
		return iacFail(c, err)
	}
	return c.render(raw, func() { _, _ = fmt.Fprintf(c.stdout, "rejected revision %d of stack %s\n", n, pos[0]) })
}

// stackIdemKey picks the Idempotency-Key: the flag, else the CI run derived key so a
// re-run job dedupes, else a random one per invocation.
func stackIdemKey(flagVal string, lookup func(string) (string, bool), op string, parts ...string) string {
	if flagVal != "" {
		return flagVal
	}
	if key := idempotencyKey(lookup, op, parts...); key != "" {
		return key
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(b[:])
}

// printReplayNotice says that nothing new was started.
func printReplayNotice() {
	_, _ = fmt.Fprintln(os.Stderr, "note: an earlier identical request in this run already did this; the result shown is from that request and nothing new was started")
}

// replayRouteKey keys a restore or retry call that set no key of its own.
func replayRouteKey(path string, payload []byte) string {
	return stackIdemKey("", os.LookupEnv, path, string(payload))
}

// stackRequestDigest covers every flag in the request. Files have their own digest.
func stackRequestDigest(req apiclient.StackRequest) string {
	names := strings.Join(secretNames(req.Secrets), ",")
	req.Files, req.Secrets = nil, nil
	return requestDigest(req) + names
}

func filesDigest(files []apiclient.IaCFile) string {
	h := sha256.New()
	for _, f := range files {
		_, _ = io.WriteString(h, f.Name+"\x00"+f.Content+"\x00")
	}
	return hex.EncodeToString(h.Sum(nil))
}

// stackConfirm asks on the terminal; scripts must pass --yes.
func stackConfirm(stderr io.Writer, question string) error {
	return confirmAction(stdinSource, stderr, question, false, "--yes")
}

type stackGitMeta struct{ repo, ref, sha, runURL string }

// detectStackGit prefers the CI variables and falls back to the local checkout.
func detectStackGit(lookup func(string) (string, bool)) stackGitMeta {
	get := func(k string) string { v, _ := lookup(k); return strings.TrimSpace(v) }
	m := stackGitMeta{repo: get("GITHUB_REPOSITORY"), ref: get("GITHUB_REF"), sha: get("GITHUB_SHA")}
	if run := get("GITHUB_RUN_ID"); run != "" && m.repo != "" {
		server := get("GITHUB_SERVER_URL")
		if server == "" {
			server = "https://github.com"
		}
		m.runURL = strings.TrimRight(server, "/") + "/" + m.repo + "/actions/runs/" + run
	}
	if m.runURL == "" {
		m.runURL = get("CI_PIPELINE_URL")
	}
	if m.repo != "" && m.ref != "" && m.sha != "" {
		return m
	}
	local := detectGitAt(".")
	if m.repo == "" {
		m.repo = stripURLCredentials(local.RepoURL)
	}
	if m.ref == "" {
		m.ref = local.Ref
	}
	if m.sha == "" {
		m.sha = localGitSHA()
	}
	return m
}

// stripURLCredentials drops user:token@ from a remote URL before it is stored.
func stripURLCredentials(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return raw
	}
	u.User = nil
	return u.String()
}

func localGitSHA() string {
	repo, err := git.PlainOpenWithOptions(".", &git.PlainOpenOptions{DetectDotGit: true})
	if err != nil {
		return ""
	}
	head, err := repo.Head()
	if err != nil {
		return ""
	}
	return head.Hash().String()
}

// stackDrift exits 2 on drift so CI can gate on it; an unchecked stack counts as clean.
func stackDrift(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseCLICall(prog, "stack drift", stackCmdUsage(prog, "drift", "<name>", "\nExit 0 when live matches declared, 2 when it drifted.\n"), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	pos, code, ok := stackPositionals(c, prog, "drift", "<name>", 1)
	if !ok {
		return code
	}
	s, raw, err := c.client.GetStack(context.Background(), pos[0])
	if err != nil {
		return iacFail(c, err)
	}
	if code := c.render(raw, func() {
		_, _ = fmt.Fprintf(c.stdout, "%s: %s\n", s.Name, stackDriftText(s.Drift))
		printStackDriftDetail(c.stdout, s.Drift)
		printStackRestoreHint(c.stdout, prog, s)
	}); code != exitOK {
		return code
	}
	if s.Drift.Status == "drifted" {
		return exitValidation
	}
	return exitOK
}

// printDestroyHint prints the apply command that confirms deletions when the plan
// refused them for lack of --confirm-destroy.
func printDestroyHint(w io.Writer, prog, name string, plan iac.Plan, files []string) {
	for _, ch := range plan.Changes {
		if ch.Code != iac.CodeDestroyNotConfirmed {
			continue
		}
		cmd := prog + " stack apply " + name
		for _, f := range files {
			cmd += " -f " + f
		}
		_, _ = fmt.Fprintf(w, "hint: the plan deletes resources that need a typed confirmation; review it, then re-run with: %s --confirm-destroy %s\n", cmd, name)
		return
	}
}
