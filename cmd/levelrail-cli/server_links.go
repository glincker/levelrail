package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func serverLinksUsage(prog string) string {
	// ref: fdc176f76b3d
	return fmt.Sprintf(`Usage:
  %[1]s server-links list [flags]                                  links, their state, and whether linking can run
  %[1]s server-links show <id> [flags]                             one link, its connection and what the other server may do here
  %[1]s server-links status <id> [flags]                           what the other server shares with this one, asked live
  %[1]s server-links invite --name NAME --address HOST:PORT [flags]   create a one-time invitation for the other server
  %[1]s server-links accept --name NAME [--invitation-file PATH] [flags]   use an invitation; asks for it, or reads PATH ("-" is stdin)
  %[1]s server-links phrase <id> [flags]                           show the phrase to compare with the other server
  %[1]s server-links confirm <id> [--phrase "WORDS"] [grants] [flags]   confirm with the phrase the OTHER server shows
  %[1]s server-links grants <id> [grants] [flags]                  replace what the other server may do; --none removes everything
  %[1]s server-links suspend <id> [--reason TEXT] [flags]          stop a link until it is resumed
  %[1]s server-links resume <id> [flags]                           allow a suspended link again
  %[1]s server-links revoke <id> [flags]                           cancel a pairing or end a link for good

Grants:
  --status PROJECT_ID     may read the status of this project (repeatable)
  --deploy APP[:auto]     may deploy this existing app; asks you every time unless :auto is added (repeatable)

A new link gives the other server no access until you grant some. Changes need a root token, and everything
that adds access asks for your password. Turn linking on with the runtime setting linking.enabled.
"%[1]s security lock" stops every link at once.
`, prog)
}

type serverLinkCmd struct {
	prog, verb     string
	args           []string
	stdout, stderr io.Writer
	lookupEnv      func(string) (string, bool)

	client  *apiclient.Client
	pos     []string
	jsonOut bool
	of      outputFlags
}

// parse reads the flags and exactly n positional arguments.
func (c *serverLinkCmd) parse(n int, bind func(*flag.FlagSet)) (int, bool) {
	label := "server-links " + c.verb
	fs, token, apiURL, profile, jsonP, output, query := apiFlagSet(c.prog, label, "print the result as JSON", c.stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(c.stderr, serverLinksUsage(c.prog)) }
	if bind != nil {
		bind(fs)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, code, ok := parseAPIFlags(fs, c.args, apiFlagPtrs{token, apiURL, profile, jsonP, output, query}, c.prog, c.stderr)
	if !ok {
		return code, false
	}
	want := "no arguments"
	if n == 1 {
		want = "exactly one link id"
	}
	if c.pos, ok = requireArgs(fs, c.stderr, c.prog, label, want, n); !ok {
		return exitUsage, false
	}
	c.jsonOut, c.of = jsonOut, of
	c.client = apiClientFromFlags(c.prog, apiURLFlag, tokenFlag, profileFlag, c.lookupEnv)
	return exitOK, true
}

func (c *serverLinkCmd) finish(value any, err error, human func()) int {
	if err != nil {
		return reportError(c.stdout, c.stderr, c.jsonOut, fmt.Errorf("server-links %s: %w", c.verb, err))
	}
	return writeScheduledTaskResult(c.stdout, c.stderr, c.of, value, human)
}

func (c *serverLinkCmd) say(format string, a ...any) { _, _ = fmt.Fprintf(c.stdout, format, a...) }

func runServerLinks(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, serverLinksUsage(prog))
		return exitUsage
	}
	c := &serverLinkCmd{prog: prog, verb: args[0], args: args[1:], stdout: stdout, stderr: stderr, lookupEnv: lookupEnv}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, serverLinksUsage(prog))
		return exitOK
	case "list":
		return c.list()
	case "show":
		return c.show()
	case "status":
		return c.status()
	case "invite":
		return c.invite()
	case "accept":
		return c.accept()
	case "phrase":
		return c.phrase()
	case "confirm":
		return c.confirm()
	case "grants":
		return c.grants()
	case "suspend":
		return c.suspend()
	case "resume":
		return c.resume()
	case "revoke":
		return c.revoke()
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown server-links subcommand %q\n\n%s", prog, args[0], serverLinksUsage(prog))
	return exitUsage
}

func (c *serverLinkCmd) list() int {
	if code, ok := c.parse(0, nil); !ok {
		return code
	}
	res, err := c.client.ListServerLinks(context.Background())
	return c.finish(res, err, func() {
		if !res.Available {
			c.say("Linking is unavailable: %s\n", sanitizeServerText(res.Reason))
		}
		if len(res.Links) == 0 {
			c.say("no links\n")
			return
		}
		tw := tabwriter.NewWriter(c.stdout, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tNAME\tOTHER SERVER\tSTATE\tCONNECTION\tGRANTS\tCREATED")
		for _, l := range res.Links {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%d\t%s\n", l.ID, sanitizeServerText(l.Name), sanitizeServerText(l.PeerName), l.State, connectionWord(l), len(l.Grants), l.CreatedAt.Local().Format(time.DateTime))
		}
		_ = tw.Flush()
	})
}

func connectionWord(l apiclient.ServerLink) string {
	switch {
	case l.PeerNoticePending:
		return "not told yet"
	case l.Connection == nil:
		return "-"
	case l.Connection.Connected:
		return "connected"
	}
	return "not connected"
}

func (c *serverLinkCmd) printConnection(l apiclient.ServerLink) {
	if l.PeerNoticePending {
		c.say("notice        the other server was away; it is told when it returns\n")
	}
	if l.Connection == nil {
		return
	}
	line := connectionWord(l)
	if at := l.Connection.Since; at != nil {
		line += " since " + at.Local().Format(time.DateTime)
	}
	if l.Connection.Detail != "" {
		line += " (" + sanitizeServerText(l.Connection.Detail) + ")"
	}
	c.say("connection    %s\n", line)
	if at := l.LastSeenAt; at != nil {
		c.say("last contact  %s\n", at.Local().Format(time.DateTime))
	}
}

func (c *serverLinkCmd) printLink(l apiclient.ServerLink) {
	c.say("id            %s\nname          %s\nstate         %s\n", l.ID, sanitizeServerText(l.Name), l.State)
	if l.StateReason != "" {
		c.say("reason        %s\n", sanitizeServerText(l.StateReason))
	}
	if l.PeerName != "" {
		c.say("other server  %s (the name it gave)\n", sanitizeServerText(l.PeerName))
	}
	if l.Address != "" {
		c.say("address       %s\n", sanitizeServerText(l.Address))
	}
	c.printConnection(l)
	if len(l.Grants) == 0 {
		c.say("access        none\n")
	}
	for _, g := range l.Grants {
		if g.Kind == "status" {
			c.say("access        read the status of project %s\n", sanitizeServerText(g.Target))
			continue
		}
		c.say("access        %s %s (%s)\n", g.Kind, sanitizeServerText(g.Target), g.Mode)
	}
}

func (c *serverLinkCmd) show() int {
	if code, ok := c.parse(1, nil); !ok {
		return code
	}
	l, err := c.client.GetServerLink(context.Background(), c.pos[0])
	return c.finish(l, err, func() { c.printLink(l) })
}

func (c *serverLinkCmd) status() int {
	if code, ok := c.parse(1, nil); !ok {
		return code
	}
	st, err := c.client.GetServerLinkStatus(context.Background(), c.pos[0])
	return c.finish(st, err, func() {
		if st.ServerVersion != "" {
			c.say("Version: %s\n", sanitizeServerText(st.ServerVersion))
		}
		if len(st.Apps) == 0 {
			c.say("the other server shares no apps with this one\n")
			return
		}
		tw := tabwriter.NewWriter(c.stdout, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "PROJECT\tAPP\tHEALTH\tVERSION\tLAST DEPLOY\tAT")
		for _, a := range st.Apps {
			at := "-"
			if a.LastDeployAt != nil {
				at = a.LastDeployAt.Local().Format(time.DateTime)
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", sanitizeServerText(a.Project), sanitizeServerText(a.Name),
				sanitizeServerText(a.Health), cmp.Or(sanitizeServerText(a.Version), "-"), cmp.Or(sanitizeServerText(a.LastDeployResult), "-"), at)
		}
		_ = tw.Flush()
		if st.Truncated {
			c.say("The list was shortened.\n")
		}
	})
}

func (c *serverLinkCmd) invite() int {
	var name, address string
	if code, ok := c.parse(0, func(fs *flag.FlagSet) {
		fs.StringVar(&name, "name", "", "your name for this link (required)")
		fs.StringVar(&address, "address", "", "host:port where the other server reaches this one (required)")
	}); !ok {
		return code
	}
	if name == "" || address == "" {
		return usageError(c.stderr, c.prog, "server-links invite needs --name and --address")
	}
	res, err := withStepUp(c.stderr, func(p *apiclient.StepUpProof) (apiclient.ServerLinkInvitation, error) {
		return c.client.InviteServerLink(context.Background(), name, address, p)
	})
	return c.finish(res, err, func() {
		c.say("Invitation (shown once, works once):\n\n%s\n\n", sanitizeServerText(res.Invitation))
		if at := res.Link.PairingExpiresAt; at != nil {
			c.say("Expires: %s\n", at.Local().Format(time.RFC1123))
		}
		c.say("On the other server run: %[1]s server-links accept --name NAME\nThen here: %[1]s server-links phrase %[2]s\n", c.prog, res.Link.ID)
	})
}

// readInvitation keeps the one-time secret out of the argument list and the shell history.
func (c *serverLinkCmd) readInvitation(path string) (string, error) {
	var raw string
	var err error
	switch path {
	case "":
		raw, err = promptHidden(c.stderr, "Invitation: ")
	case "-":
		var b []byte
		b, err = io.ReadAll(io.LimitReader(stdinSource, 1<<16))
		raw = string(b)
	default:
		raw, err = readSecretFileOrStdin(path)
	}
	raw = strings.TrimSpace(raw)
	if err == nil && raw == "" {
		err = errors.New("the invitation is empty")
	}
	return raw, err
}

func (c *serverLinkCmd) accept() int {
	var name, file string
	if code, ok := c.parse(0, func(fs *flag.FlagSet) {
		fs.StringVar(&name, "name", "", "your name for this link (required)")
		fs.StringVar(&file, "invitation-file", "", `read the invitation from this file, "-" for stdin`)
	}); !ok {
		return code
	}
	if name == "" {
		return usageError(c.stderr, c.prog, "server-links accept needs --name")
	}
	invitation, err := c.readInvitation(file)
	if err != nil {
		return c.finish(nil, err, nil)
	}
	res, err := withStepUp(c.stderr, func(p *apiclient.StepUpProof) (apiclient.ServerLinkAccepted, error) {
		return c.client.AcceptServerLink(context.Background(), name, invitation, p)
	})
	return c.finish(res, err, func() {
		c.printPhrase(res.Pairing, res.Link.ID)
	})
}

func (c *serverLinkCmd) printPhrase(p apiclient.ServerLinkPairing, id string) {
	c.say("Phrase:        %s\nOther server:  %s (the name it gave)\n\n", sanitizeServerText(p.Phrase), sanitizeServerText(p.PeerName))
	c.say("Compare it with the phrase on the other server, over a call or in person. If they differ, run:\n  %[1]s server-links revoke %[2]s\nIf they match, run this on each server:\n  %[1]s server-links confirm <its link id>   (here: %[2]s)\n", c.prog, id)
}

func (c *serverLinkCmd) phrase() int {
	if code, ok := c.parse(1, nil); !ok {
		return code
	}
	p, err := c.client.GetServerLinkPairing(context.Background(), c.pos[0])
	return c.finish(p, err, func() { c.printPhrase(p, c.pos[0]) })
}

type serverLinkGrantFlags struct {
	status, deploy stringList
	none           bool
}

func (g *serverLinkGrantFlags) bind(fs *flag.FlagSet) {
	fs.Var(&g.status, "status", "project id whose status the other server may read (repeatable)")
	fs.Var(&g.deploy, "deploy", "existing app the other server may deploy, APP or APP:auto (repeatable)")
}

func (g *serverLinkGrantFlags) grants() ([]apiclient.ServerLinkGrant, error) {
	out := []apiclient.ServerLinkGrant{}
	for _, p := range g.status {
		out = append(out, apiclient.ServerLinkGrant{Kind: "status", Target: p})
	}
	for _, d := range g.deploy {
		app, mode, found := strings.Cut(d, ":")
		if !found {
			mode = "ask"
		}
		if app == "" || (mode != "ask" && mode != "auto") {
			return nil, fmt.Errorf("--deploy %q: use APP, APP:ask or APP:auto", d)
		}
		out = append(out, apiclient.ServerLinkGrant{Kind: "deploy-existing", Target: app, Mode: mode})
	}
	return out, nil
}

func (c *serverLinkCmd) confirm() int {
	var phrase string
	var gf serverLinkGrantFlags
	if code, ok := c.parse(1, func(fs *flag.FlagSet) {
		fs.StringVar(&phrase, "phrase", "", "the phrase the other server shows; asked for when missing")
		gf.bind(fs)
	}); !ok {
		return code
	}
	grants, err := gf.grants()
	if err != nil {
		return usageError(c.stderr, c.prog, err.Error())
	}
	if strings.TrimSpace(phrase) == "" {
		if ciMode || !lockStdinIsTTY(stdinSource) {
			return usageError(c.stderr, c.prog, "server-links confirm needs --phrase when there is no terminal")
		}
		_, _ = fmt.Fprint(c.stderr, "Type the phrase the OTHER server shows: ")
		phrase, _ = bufio.NewReader(stdinSource).ReadString('\n')
		if phrase = strings.TrimSpace(phrase); phrase == "" {
			return usageError(c.stderr, c.prog, "no phrase was typed; nothing was sent")
		}
	}
	l, err := withStepUp(c.stderr, func(p *apiclient.StepUpProof) (apiclient.ServerLink, error) {
		return c.client.ConfirmServerLink(context.Background(), c.pos[0], phrase, grants, p)
	})
	return c.finish(l, err, func() {
		if l.State == "active" {
			c.say("The link is active.\n")
		} else {
			c.say("Confirmed here. The link starts when the other server confirms too.\n")
		}
		c.printLink(l)
	})
}

func (c *serverLinkCmd) grants() int {
	var gf serverLinkGrantFlags
	if code, ok := c.parse(1, func(fs *flag.FlagSet) {
		gf.bind(fs)
		fs.BoolVar(&gf.none, "none", false, "remove all access")
	}); !ok {
		return code
	}
	grants, err := gf.grants()
	if err != nil {
		return usageError(c.stderr, c.prog, err.Error())
	}
	if gf.none == (len(grants) > 0) {
		return usageError(c.stderr, c.prog, "server-links grants replaces all access: pass every --status and --deploy to keep, or only --none")
	}
	l, err := withStepUp(c.stderr, func(p *apiclient.StepUpProof) (apiclient.ServerLink, error) {
		return c.client.SetServerLinkGrants(context.Background(), c.pos[0], grants, p)
	})
	return c.finish(l, err, func() { c.printLink(l) })
}

func (c *serverLinkCmd) suspend() int {
	var reason string
	if code, ok := c.parse(1, func(fs *flag.FlagSet) {
		fs.StringVar(&reason, "reason", "", "why, kept with the link and in the audit log")
	}); !ok {
		return code
	}
	l, err := c.client.SuspendServerLink(context.Background(), c.pos[0], reason)
	return c.finish(l, err, func() { c.say("link %s suspended\n", l.ID) })
}

func (c *serverLinkCmd) resume() int {
	if code, ok := c.parse(1, nil); !ok {
		return code
	}
	l, err := withStepUp(c.stderr, func(p *apiclient.StepUpProof) (apiclient.ServerLink, error) {
		return c.client.ResumeServerLink(context.Background(), c.pos[0], p)
	})
	return c.finish(l, err, func() { c.say("link %s is active again\n", l.ID) })
}

func (c *serverLinkCmd) revoke() int {
	if code, ok := c.parse(1, nil); !ok {
		return code
	}
	err := c.client.RevokeServerLink(context.Background(), c.pos[0])
	return c.finish(map[string]string{"id": c.pos[0], "status": "revoked"}, err, func() { c.say("link %s revoked\n", c.pos[0]) })
}
