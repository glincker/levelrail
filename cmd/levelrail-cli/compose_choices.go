package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	portModeDomain = "domain"
	portModeKeep   = "keep"
	portModeSkip   = "skip"
	portModeFile   = "file"

	maxPortNumber = 65535

	composePortFlagHelp = "port answer, repeatable: service:port[/udp]=domain[:NAME] | keep:HOSTPORT[:private|public] | skip | file"
)

// composePrompts is swapped by tests; questions are only asked on a real terminal.
var composePrompts = func(stdin io.Reader) bool { return !ciMode && isTerminal(stdin) }

// composeChoiceFlags are --port and --choices.
type composeChoiceFlags struct {
	ports stringList
	file  string
}

func (f *composeChoiceFlags) register(fs *flag.FlagSet) {
	// ref: 44291cca1cd6
	fs.Var(&f.ports, "port", composePortFlagHelp)
	fs.StringVar(&f.file, "choices", "", `JSON file with port answers: {"choices":[{"service":"web","container_port":80,"protocol":"tcp","mode":"skip"}]}`)
}

func (f composeChoiceFlags) set() bool { return len(f.ports) > 0 || f.file != "" }

// read returns the file's answers then the flags'; one port may be answered once.
func (f composeChoiceFlags) read() ([]apiclient.ComposePortChoice, error) {
	var out []apiclient.ComposePortChoice
	if f.file != "" {
		data, err := os.ReadFile(f.file) //nolint:gosec // operator-supplied CLI flag
		if err != nil {
			return nil, fmt.Errorf("read --choices: %w", err)
		}
		var body struct {
			Choices []apiclient.ComposePortChoice `json:"choices"`
		}
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil || len(body.Choices) == 0 {
			return nil, newValidationError(`--choices needs JSON like {"choices":[{"service":"web","container_port":80,"mode":"skip"}]}`)
		}
		for _, c := range body.Choices {
			if c.Protocol == "" {
				c.Protocol = "tcp"
			}
			out = append(out, c)
		}
	}
	for _, raw := range f.ports {
		c, err := parseComposePort(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	seen := map[string]bool{}
	for _, c := range out {
		if seen[composePortName(c)] {
			return nil, newValidationError("port %s is answered twice", composePortName(c))
		}
		seen[composePortName(c)] = true
	}
	return out, nil
}

func parseComposePort(raw string) (apiclient.ComposePortChoice, error) {
	bad := func() (apiclient.ComposePortChoice, error) {
		return apiclient.ComposePortChoice{}, newValidationError("--port %q: want %s", raw, composePortFlagHelp)
	}
	target, answer, ok := strings.Cut(raw, "=")
	service, port, ok2 := strings.Cut(target, ":")
	if !ok || !ok2 || service == "" {
		return bad()
	}
	port, proto, hasProto := strings.Cut(port, "/")
	if !hasProto {
		proto = "tcp"
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > maxPortNumber || (proto != "tcp" && proto != "udp") {
		return bad()
	}
	parts := strings.Split(answer, ":")
	c := apiclient.ComposePortChoice{Service: service, ContainerPort: number, Protocol: proto, Mode: parts[0]}
	args := parts[1:]
	switch c.Mode {
	case portModeSkip, portModeFile:
		if len(args) != 0 {
			return bad()
		}
	case portModeDomain:
		if len(args) > 1 {
			return bad()
		}
		if len(args) == 1 {
			c.Domain = args[0]
		}
	case portModeKeep:
		if len(args) < 1 || len(args) > 2 {
			return bad()
		}
		host, err := strconv.Atoi(args[0])
		if err != nil || host < 1 || host > maxPortNumber {
			return bad()
		}
		c.HostPort, c.Bind = host, "private"
		if len(args) == 2 {
			if !slices.Contains([]string{"private", "public", "lan"}, args[1]) {
				return bad()
			}
			c.Bind = args[1]
		}
	default:
		return bad()
	}
	return c, nil
}

func composePortName(c apiclient.ComposePortChoice) string {
	name := c.Service + ":" + strconv.Itoa(c.ContainerPort)
	if c.Protocol == "udp" {
		name += "/udp"
	}
	return name
}

// composePortFlag writes an answer in the form --port reads back.
func composePortFlag(c apiclient.ComposePortChoice) string {
	v := composePortName(c) + "=" + c.Mode
	switch {
	case c.Mode == portModeKeep:
		v += ":" + strconv.Itoa(c.HostPort)
		if c.Bind != "" && c.Bind != "private" {
			v += ":" + c.Bind
		}
	case c.Mode == portModeDomain && c.Domain != "":
		v += ":" + c.Domain
	}
	return "--port " + v
}

// errNoPortChoices stops a server that would silently drop the answers from looking like it took them.
func errNoPortChoices() error {
	return newValidationError("this server does not support port choices, upgrade it or remove --port and --choices")
}

func printComposeVerdict(out io.Writer, res apiclient.ComposePreview) {
	if res.Verdict == "" {
		return
	}
	_, _ = fmt.Fprintf(out, "verdict: %s\n", res.Verdict)
	tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	header := false
	for _, s := range res.Services {
		for _, p := range s.Ports {
			if !header {
				_, _ = fmt.Fprintln(tw, "PORT\tMODE\tHOST\tBIND\tDOMAIN\tFROM")
				header = true
			}
			c, from := p.Suggestion, "suggested"
			if p.Choice != nil {
				c, from = *p.Choice, "chosen"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", composePortName(c), c.Mode, portOrDash(c.HostPort), orDash(c.Bind), orDash(c.Domain), from)
		}
	}
	_ = tw.Flush()
	printComposeItems(out, res.Items)
	for _, s := range res.NextSteps {
		_, _ = fmt.Fprintf(out, "next: %s\n", s.Message)
		if s.Command != "" {
			_, _ = fmt.Fprintf(out, "  %s\n", s.Command)
		}
	}
}

// printComposeItems shows each open item with one way to clear it.
func printComposeItems(out io.Writer, items []apiclient.ComposeVerdictItem) {
	for _, it := range items {
		_, _ = fmt.Fprintf(out, "%s: %s %s\n", it.Status, orDash(it.Service), it.Message)
		if it.Fix == nil {
			continue
		}
		if len(it.Fix.Options) > 0 {
			_, _ = fmt.Fprintf(out, "  fix: %s (%s)\n", it.Fix.Summary, composePortFlag(it.Fix.Options[0].Choice))
		} else {
			_, _ = fmt.Fprintf(out, "  fix: %s\n", it.Fix.Summary)
		}
	}
}

// askComposeChoices asks one question per open item that has ready answers; Enter leaves it.
func askComposeChoices(items []apiclient.ComposeVerdictItem, choices []apiclient.ComposePortChoice, stdin io.Reader, stderr io.Writer) ([]apiclient.ComposePortChoice, error) {
	in := bufio.NewReader(stdin)
	for _, it := range items {
		if it.Fix == nil || len(it.Fix.Options) == 0 {
			printComposeItems(stderr, []apiclient.ComposeVerdictItem{it})
			continue
		}
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", orDash(it.Service), it.Message)
		for i, o := range it.Fix.Options {
			_, _ = fmt.Fprintf(stderr, "  %d) %s (%s)\n", i+1, o.Label, composePortFlag(o.Choice))
		}
		_, _ = fmt.Fprint(stderr, "choose a number, or press Enter to leave it: ")
		line, err := typedLine(in)
		line = strings.TrimSpace(line)
		if line == "" {
			if err != nil {
				return nil, newValidationError("no answer, nothing deployed")
			}
			continue
		}
		n, err := strconv.Atoi(line)
		if err != nil || n < 1 || n > len(it.Fix.Options) {
			return nil, newValidationError("%q is not one of the answers, nothing deployed", line)
		}
		picked := it.Fix.Options[n-1].Choice
		choices = slices.DeleteFunc(choices, func(c apiclient.ComposePortChoice) bool { return composePortName(c) == composePortName(picked) })
		choices = append(choices, picked)
	}
	return choices, nil
}

// composeDeployCheck is the preview run before a file deploy.
type composeDeployCheck struct {
	app      string
	data     []byte
	profiles []string
	choices  []apiclient.ComposePortChoice
	ask      bool
}

// run returns the answers to deploy with. Without answers a failed preview never blocks a deploy.
func (d composeDeployCheck) run(cmd composeCmd, stderr io.Writer) ([]apiclient.ComposePortChoice, error) {
	res, err := cmd.client.PreviewCompose(context.Background(), d.data, d.profiles, d.app, d.choices)
	if err != nil {
		// A scoped token may not preview by name a stack that does not exist yet.
		res, err = cmd.client.PreviewCompose(context.Background(), d.data, d.profiles, "", d.choices)
	}
	if len(d.choices) > 0 {
		if err != nil {
			return nil, fmt.Errorf("check port choices: %w", err)
		}
		if res.Verdict == "" {
			return nil, errNoPortChoices()
		}
	}
	if err != nil || len(res.Items) == 0 {
		return d.choices, nil
	}
	if d.ask {
		return askComposeChoices(res.Items, d.choices, stdinSource, stderr)
	}
	if !cmd.json {
		printComposeItems(stderr, res.Items)
		_, _ = fmt.Fprintln(stderr, "answer with --port or --choices, see compose deploy -h")
	}
	return d.choices, nil
}

func runComposeChoices(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var answers composeChoiceFlags
	cmd, code, ok := parseComposeCmd(prog, "compose choices", "compose choices <app> [--port ANSWER]... [--choices FILE]", args, 1, stderr, lookupEnv, answers.register)
	if !ok {
		return code
	}
	app := cmd.args[0]
	if answers.set() {
		choices, err := answers.read()
		if err != nil {
			return reportError(stdout, stderr, cmd.json, err)
		}
		res, err := cmd.client.SetComposeChoices(context.Background(), app, choices)
		if err != nil {
			return reportError(stdout, stderr, cmd.json, fmt.Errorf("save port choices of %q: %w", app, err))
		}
		return renderCompose(stdout, stderr, cmd, res, func() {
			_, _ = fmt.Fprintf(stdout, "%s: saved, redeployed as revision %d\n", res.AppID, res.Revision)
			for _, n := range res.Notices {
				_, _ = fmt.Fprintf(stdout, "%s: %s\n", n.Level, n.Message)
			}
		})
	}
	saved, err := cmd.client.GetComposeChoices(context.Background(), app)
	if err != nil {
		return reportError(stdout, stderr, cmd.json, fmt.Errorf("port choices of %q: %w", app, err))
	}
	return renderCompose(stdout, stderr, cmd, saved, func() {
		if len(saved) == 0 {
			_, _ = fmt.Fprintln(stdout, "no ports are published or routed, the compose file decides")
			return
		}
		for _, c := range saved {
			_, _ = fmt.Fprintln(stdout, composePortFlag(c))
		}
	})
}
