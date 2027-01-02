package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const defaultDoctorClient = "claude-code"

type agentsDoctorLine struct {
	Name   string `json:"name"`
	Client string `json:"client,omitempty"`
	Status string `json:"status"`
	Detail string `json:"detail"`
	Next   string `json:"next,omitempty"`
}

type agentsDoctorResult struct {
	OK    bool               `json:"ok"`
	Lines []agentsDoctorLine `json:"lines"`
}

// runAgentsDoctor reports whether an AI tool can use this server. It never writes.
func runAgentsDoctor(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 54810dd2f045
	fs := flag.NewFlagSet(prog+" agents doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, agentsUsage(prog)) }
	apiURL := fs.String("api-url", "", "control plane base URL")
	token := fs.String("token", "", "API token, overrides the environment and saved login")
	profile := fs.String("profile", "", "named credentials profile")
	jsonOut := fs.Bool("json", false, "print the result as JSON")
	var name string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if _, ok := mcpClients[name]; fs.NArg() > 0 || (name != "" && !ok) {
		_, _ = fmt.Fprintf(stderr, "unknown client %q, choose one of: %s\n", name, mcpClientNames())
		return exitUsage
	}
	ctx, cancel := context.WithTimeout(context.Background(), mcpVerifyTimeout)
	defer cancel()
	in := mcpVerifyInput{prog: prog, apiURL: *apiURL, token: *token, profile: resolveProfile(*profile, lookupEnv), lookupEnv: lookupEnv}

	home, cwd := userDirs(lookupEnv)
	serverKey := initNames(prog, "", lookupEnv).ServerKey
	clients := []string{name}
	if name == "" {
		if clients = configuredMCPClients(home, cwd, serverKey); len(clients) == 0 {
			clients = []string{defaultDoctorClient}
		}
	}

	res := agentsDoctorResult{Lines: []agentsDoctorLine{doctorSignedIn(ctx, in)}}
	for _, c := range clients {
		client := mcpClients[c]
		report := verifyMCPClient(ctx, client, client.path(home, cwd), serverKey, in)
		res.Lines = append(res.Lines, doctorMCP(prog, c, report))
		if rel, ok := skillDirFor[c]; ok {
			res.Lines = append(res.Lines, doctorSkills(prog, c, cwd, home, rel))
		}
		res.Lines = append(res.Lines, doctorToolProfile(prog, c, report))
	}
	res.OK = !slices.ContainsFunc(res.Lines, func(l agentsDoctorLine) bool { return l.Status == checkFail })
	code := exitOK
	if !res.OK {
		code = exitValidation
	}
	if *jsonOut {
		if c := printJSONOrFail(stdout, stderr, res); c != exitOK {
			return c
		}
		return code
	}
	printAgentsDoctor(stdout, res)
	return code
}

func doctorSignedIn(ctx context.Context, in mcpVerifyInput) agentsDoctorLine {
	l := agentsDoctorLine{Name: "signed in", Status: checkFail, Next: in.prog + " auth login"}
	url := resolveVerifyTarget("", in).apiURL
	token, _ := verifyToken(url, in)
	switch {
	case token == "":
		l.Detail = "no API token or saved login for " + displayHost(url)
		return l
	case plainHTTPRemote(url):
		l.Detail = "refusing to send a token to " + displayHost(url) + " over plain http"
		return l
	}
	who, err := apiclient.NewClient(url, token).Whoami(ctx)
	if err != nil {
		l.Detail = "cannot sign in to " + displayHost(url) + ": " + err.Error()
		return l
	}
	return agentsDoctorLine{Name: l.Name, Status: checkOK, Detail: fmt.Sprintf("%s %q on %s", who.Kind, who.Name, displayHost(url))}
}

func doctorMCP(prog, client string, r mcpClientReport) agentsDoctorLine {
	l := agentsDoctorLine{Name: "mcp entry", Client: client, Status: checkOK, Detail: fmt.Sprintf("answers, config %s", r.ConfigPath)}
	i := slices.IndexFunc(r.Checks, func(c mcpCheck) bool { return c.Status == checkFail })
	if i < 0 {
		return l
	}
	failed := r.Checks[i]
	l.Status, l.Detail = checkFail, failed.Detail
	l.Next = fmt.Sprintf("%s mcp verify %s", prog, client)
	if failed.Name == "config" {
		l.Next = fmt.Sprintf("%s mcp add %s", prog, client)
	}
	return l
}

// doctorSkills compares each installed skill, project and home, with the copy in this binary.
func doctorSkills(prog, client, cwd, home, rel string) agentsDoctorLine {
	l := agentsDoctorLine{Name: "skills", Client: client, Status: checkFail}
	install := fmt.Sprintf("%s agents skills install %s", prog, client)
	names, err := skillNames()
	if err != nil {
		l.Detail, l.Next = err.Error(), install
		return l
	}
	installed := 0
	for _, root := range []string{cwd, home} {
		next := install + " --force"
		if root == home {
			next = install + " --global --force"
		}
		for _, name := range names {
			files, err := planSkillFiles(root, filepath.Join(root, rel), []string{name}, false)
			if err != nil {
				l.Detail, l.Next = err.Error(), install+" --dry-run"
				return l
			}
			if !slices.ContainsFunc(files, func(f skillFile) bool { return f.Action != "create" }) {
				continue
			}
			installed++
			if i := slices.IndexFunc(files, func(f skillFile) bool { return f.Action != "unchanged" }); i >= 0 {
				l.Detail, l.Next = fmt.Sprintf("skill %s is stale, %s differs from this binary", name, files[i].Path), next
				return l
			}
		}
	}
	if installed == 0 {
		l.Detail, l.Next = "no skills installed", install
		return l
	}
	l.Status, l.Detail = checkOK, "installed skills match this binary"
	return l
}

func doctorToolProfile(prog, client string, r mcpClientReport) agentsDoctorLine {
	l := agentsDoctorLine{Name: "tool profile", Client: client, Status: checkOK}
	if r.Mode == "" {
		l.Status, l.Detail = checkWarn, "unknown until the MCP entry is readable"
		l.Next = fmt.Sprintf("%s mcp add %s", prog, client)
		return l
	}
	l.Detail = r.Mode
	if r.Tools > 0 {
		l.Detail = fmt.Sprintf("%s, %d tools listed, %d available", r.Mode, r.Tools, r.Available)
	}
	return l
}

func printAgentsDoctor(w io.Writer, res agentsDoctorResult) {
	for _, l := range res.Lines {
		name := l.Name
		if l.Client != "" {
			name = l.Client + " " + name
		}
		_, _ = fmt.Fprintf(w, "[%s] %s: %s\n", l.Status, name, l.Detail)
		if l.Next != "" && l.Status != checkOK {
			_, _ = fmt.Fprintf(w, "       next: %s\n", l.Next)
		}
	}
}
