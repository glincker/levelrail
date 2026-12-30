package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/kit/dockerlint"
	"github.com/glincker/levelrail/kit/stackdetect"
)

var goDirective = regexp.MustCompile(`(?m)^go (\d+\.\d+)`)

func hasFile(dir, name string) bool {
	// ref: 5ec57e546083
	_, err := os.Lstat(filepath.Join(dir, name))
	return err == nil
}

func readStarterInput(dir, name string) string {
	b, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // reads the project the operator pointed at
	if err != nil {
		return ""
	}
	return string(b)
}

// runtimeTail is the end of every generated file: non root, a port and a TCP health check.
func runtimeTail(user string, port int, check, cmd string) string {
	return fmt.Sprintf("USER %s\nEXPOSE %d\nHEALTHCHECK CMD %s\nCMD %s\n", user, port, check, cmd)
}

func starterDockerfile(dir string, st stackdetect.Stack) (string, error) {
	switch {
	case st.Provider == "dockerfile" || st.Provider == "compose":
		return "", fmt.Errorf("this directory already builds from %s, nothing to write", st.Path)
	case st.Provider == "node":
		return nodeDockerfile(dir, st.Port)
	case st.Provider == "golang":
		return goDockerfile(dir, st.Port)
	case st.Provider == "python":
		return pythonDockerfile(dir, st.Port)
	case st.Provider == "static" && st.BuildCommand == "":
		return "FROM nginxinc/nginx-unprivileged:1.27-alpine\nCOPY . /usr/share/nginx/html\n" +
			runtimeTail("101", 8080, "nc -z 127.0.0.1 8080", `["nginx", "-g", "daemon off;"]`), nil
	}
	return "", fmt.Errorf("no starter Dockerfile for %s yet, the built in build (build.type %s) handles it", orStr(st.Label, "this directory"), orStr(st.Build, "unknown"))
}

func nodeDockerfile(dir string, port int) (string, error) {
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal([]byte(readStarterInput(dir, "package.json")), &pkg); err != nil {
		return "", fmt.Errorf("parse package.json: %w", err)
	}
	if pkg.Scripts["start"] == "" {
		return "", errors.New(`package.json has no "start" script, add one so the image knows what to run`)
	}
	var copyLine, install, prune, start string
	switch {
	case hasFile(dir, "package-lock.json"):
		copyLine, install, prune, start = "package.json package-lock.json", "npm ci", "npm prune --omit=dev", `["npm", "start"]`
	case hasFile(dir, "pnpm-lock.yaml"):
		copyLine, install, start = "package.json pnpm-lock.yaml", "corepack enable && pnpm install --frozen-lockfile", `["npm", "start"]`
	case hasFile(dir, "yarn.lock"):
		copyLine, install, start = "package.json yarn.lock", "corepack enable && yarn install --frozen-lockfile", `["npm", "start"]`
	default:
		return "", errors.New("no lockfile found, commit package-lock.json, pnpm-lock.yaml or yarn.lock first")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "FROM node:22-alpine AS build\nWORKDIR /app\nCOPY %s ./\nRUN %s\nCOPY . .\n", copyLine, install)
	if pkg.Scripts["build"] != "" {
		b.WriteString("RUN npm run build\n")
	}
	if prune != "" {
		fmt.Fprintf(&b, "RUN %s\n", prune)
	}
	fmt.Fprintf(&b, "\nFROM node:22-alpine\nWORKDIR /app\nENV NODE_ENV=production PORT=%d\nCOPY --from=build --chown=node:node /app ./\n", port)
	b.WriteString(runtimeTail("node", port, fmt.Sprintf("nc -z 127.0.0.1 %d", port), start))
	return b.String(), nil
}

func goDockerfile(dir string, port int) (string, error) {
	version := "1"
	if m := goDirective.FindStringSubmatch(readStarterInput(dir, "go.mod")); m != nil {
		version = m[1]
	}
	pkg := "."
	if !hasFile(dir, "main.go") {
		mains, err := filepath.Glob(filepath.Join(dir, "cmd", "*", "main.go"))
		if err != nil || len(mains) != 1 {
			return "", errors.New("expected main.go here or exactly one cmd/<name>/main.go")
		}
		pkg = "./cmd/" + filepath.Base(filepath.Dir(mains[0]))
	}
	mods := "go.mod"
	if hasFile(dir, "go.sum") {
		mods += " go.sum"
	}
	return fmt.Sprintf("FROM golang:%s-alpine AS build\nWORKDIR /src\nCOPY %s ./\nRUN go mod download\nCOPY . .\nRUN CGO_ENABLED=0 go build -o /out/app %s\n\nFROM alpine:3.21\nRUN apk add --no-cache ca-certificates\nENV PORT=%d\nCOPY --from=build /out/app /usr/local/bin/app\n", version, mods, pkg, port) +
		runtimeTail(dockerlint.NonRootUser, port, fmt.Sprintf("nc -z 127.0.0.1 %d", port), `["app"]`), nil
}

func pythonDockerfile(dir string, port int) (string, error) {
	reqs := strings.ToLower(readStarterInput(dir, "requirements.txt"))
	if reqs == "" {
		return "", errors.New("a starter Dockerfile needs requirements.txt")
	}
	var cmd string
	wsgi, _ := filepath.Glob(filepath.Join(dir, "*", "wsgi.py"))
	entry := ""
	for _, name := range []string{"main", "app"} {
		if hasFile(dir, name+".py") {
			entry = name
			break
		}
	}
	switch {
	case strings.Contains(reqs, "django") && strings.Contains(reqs, "gunicorn") && len(wsgi) == 1:
		cmd = fmt.Sprintf(`["gunicorn", "--bind", "0.0.0.0:%d", "%s.wsgi"]`, port, filepath.Base(filepath.Dir(wsgi[0])))
	case entry != "" && strings.Contains(reqs, "fastapi") && strings.Contains(reqs, "uvicorn"):
		cmd = fmt.Sprintf(`["uvicorn", "%s:app", "--host", "0.0.0.0", "--port", "%d"]`, entry, port)
	case entry != "" && strings.Contains(reqs, "flask") && strings.Contains(reqs, "gunicorn"):
		cmd = fmt.Sprintf(`["gunicorn", "--bind", "0.0.0.0:%d", "%s:app"]`, port, entry)
	case entry != "":
		cmd = fmt.Sprintf(`["python", "%s.py"]`, entry)
	default:
		return "", errors.New("could not tell how to start it, expected main.py or app.py")
	}
	check := fmt.Sprintf(`python -c "import socket; socket.create_connection(('127.0.0.1', %d), 2)"`, port)
	return fmt.Sprintf("FROM python:3.13-slim AS build\nWORKDIR /app\nCOPY requirements.txt ./\nRUN pip install --no-cache-dir --prefix=/install -r requirements.txt\n\nFROM python:3.13-slim\nWORKDIR /app\nENV PYTHONUNBUFFERED=1 PORT=%d\nCOPY --from=build /install /usr/local\nCOPY . .\n", port) +
		runtimeTail(dockerlint.NonRootUser, port, check, cmd), nil
}

func runAppsDockerfile(prog string, args []string, stdout, stderr io.Writer, _ func(string) (string, bool)) int {
	usage := appsDockerfileUsage(prog)
	flags := flag.NewFlagSet(prog+" apps dockerfile", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { _, _ = fmt.Fprint(stderr, usage) }
	printOnly := flags.Bool("print", false, "print the Dockerfile and write nothing")
	jsonOut := flags.Bool("json", false, "print the result as JSON to stdout and nothing else")
	outputFlag, queryFlag := bindOutputQueryFlags(flags)
	if err := flags.Parse(reorderArgsFlagsFirst(flags, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if flags.NArg() > 1 {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	dir := "."
	if flags.NArg() == 1 {
		dir = flags.Arg(0)
	}
	format, ferr := resolveOutputFormat(*jsonOut, *outputFlag)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	of := outputFlags{Format: format, Query: *queryFlag}
	fail := func(err error) int { return reportError(stdout, stderr, *jsonOut, err) }
	target := filepath.Join(dir, "Dockerfile")
	if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) && !*printOnly {
		return fail(newValidationError("%s already exists, it is left as is", target))
	}
	st, err := stackdetect.Detect(dir)
	if err != nil {
		return fail(fmt.Errorf("detect stack in %s: %w", dir, err))
	}
	text, err := starterDockerfile(dir, st)
	if err != nil {
		return fail(newValidationError("%v", err))
	}
	lint := dockerlint.Lint(text, hasFile(dir, ".dockerignore"))
	for _, f := range lint.Findings {
		if f.Rule != dockerlint.RuleDockerignor {
			return fail(fmt.Errorf("the generated file fails the %s check: %s", f.Rule, f.Message))
		}
	}
	res := dockerfileResult{Dockerfile: text, Written: []string{}}
	if *printOnly {
		return writeResult(stdout, stderr, of, res, func() { _, _ = fmt.Fprint(stdout, text) })
	}
	if err := writeNewFile(target, []byte(text), 0o644); err != nil {
		return fail(err)
	}
	res.Written = append(res.Written, target)
	if lint.DockerignoreHint != "" {
		ignore := filepath.Join(dir, ".dockerignore")
		if err := writeNewFile(ignore, []byte(lint.DockerignoreHint), 0o644); err != nil {
			return fail(err)
		}
		res.Written = append(res.Written, ignore)
	}
	return writeResult(stdout, stderr, of, res, func() {
		for _, path := range res.Written {
			_, _ = fmt.Fprintf(stdout, "wrote %s\n", path)
		}
	})
}

type dockerfileResult struct {
	Dockerfile string   `json:"dockerfile"`
	Written    []string `json:"written"`
}

func appsDockerfileUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps dockerfile [path] [--print] [--json]

Writes a starter Dockerfile (Node.js, Go, Python or plain static files) from
what is detected in the directory, offline. An existing Dockerfile or
.dockerignore is never changed. --print shows it without writing.
`, prog)
}
