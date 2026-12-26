package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/spec"
)

func checkUsage(prog string) string {
	// ref: bed8bf8c2332
	return fmt.Sprintf(`Usage:
  %[1]s check [DIR] [--app NAME] [--format text|json|github] [flags]

Checks an app repository before it is deployed: app.yaml against the deploy
rules, the compose file for shapes and keys that will not be read and, with
--app, that the app on the server has every env key the repo declares. Only key
names go to the server. Without --app no login and no network are needed.
Exit 0 when clean, 1 when a problem is found.
`, prog)
}

var checkComposeNames = []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}

type checkFinding struct {
	File    string `json:"file"`
	Level   string `json:"level"`
	Message string `json:"message"`
}

type checkReport struct {
	OK       bool           `json:"ok"`
	Checked  []string       `json:"checked"`
	Findings []checkFinding `json:"findings"`
}

func (r *checkReport) add(file, level, format string, args ...any) {
	r.Findings = append(r.Findings, checkFinding{File: file, Level: level, Message: fmt.Sprintf(format, args...)})
}

func checkReadFile(dir, name string) ([]byte, bool, error) {
	path := filepath.Join(dir, name)
	if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() { //nolint:gosec // G703: dir is the positional argument the user passed on their own machine
		return nil, false, nil
	}
	data, err := readSpecInput(path, nil)
	return data, true, err
}

// checkRepoFiles runs the local checks and returns the env sources the server check needs.
func checkRepoFiles(dir string) (checkReport, []string, []string, error) {
	rep := checkReport{Checked: []string{}, Findings: []checkFinding{}}
	var envFiles, composeFiles []string

	data, found, err := checkReadFile(dir, "app.yaml")
	if err != nil {
		return rep, nil, nil, err
	}
	if found {
		rep.Checked = append(rep.Checked, "app.yaml")
		if _, err := spec.Parse(data); err != nil {
			rep.add("app.yaml", "error", "%v", err)
		}
	}
	for _, name := range checkComposeNames {
		data, found, err := checkReadFile(dir, name)
		if err != nil {
			return rep, nil, nil, err
		}
		if !found {
			continue
		}
		rep.Checked = append(rep.Checked, name)
		parsed, err := compose.Parse(data)
		if err != nil {
			rep.add(name, "error", "%v", err)
			break
		}
		for _, u := range parsed.Unsupported {
			rep.add(name, "warning", "%s", u.Message())
		}
		composeFiles = append(composeFiles, filepath.Join(dir, name))
		break
	}
	if _, found, _ := checkReadFile(dir, ".env.example"); found {
		envFiles = append(envFiles, filepath.Join(dir, ".env.example"))
		rep.Checked = append(rep.Checked, ".env.example")
	}
	return rep, envFiles, composeFiles, nil
}

func runCheck(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "check", "print the result as JSON to stdout and nothing else", stderr)
	app := fs.String("app", "", "also check the env keys of this app on the server")
	format := fs.String("format", "text", "output format: "+envCheckFormats)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, checkUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, _, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() > 1 {
		_, _ = fmt.Fprint(stderr, checkUsage(prog))
		return exitUsage
	}
	if jsonOut {
		*format = "json"
	}
	if !slices.Contains([]string{"text", "json", "github"}, *format) {
		_, _ = fmt.Fprintf(stderr, "%s: --format must be %s\n", prog, envCheckFormats)
		return exitValidation
	}
	dir := "."
	if fs.NArg() == 1 {
		dir = fs.Arg(0)
	}
	rep, envFiles, composeFiles, err := checkRepoFiles(dir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %v\n", prog, err)
		return exitValidation
	}
	if len(rep.Checked) == 0 {
		_, _ = fmt.Fprintf(stderr, "%s: nothing to check in %s: no app.yaml, compose file or .env.example\n", prog, dir)
		return exitValidation
	}
	if *app != "" {
		sources, err := loadEnvCheckSources(envFiles, nil, composeFiles)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", prog, err)
			return exitValidation
		}
		wanted, owners := mergeEnvCheckSources(sources)
		client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
		res, err := client.CheckEnvContractKeys(context.Background(), *app, wanted)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		for _, v := range res.Violations {
			rep.add(owners[v.Key], "error", "%s %s: %s", v.Key, v.Kind, v.Reason)
		}
	}
	rep.OK = !slices.ContainsFunc(rep.Findings, func(f checkFinding) bool { return f.Level == "error" })
	if err := printCheckReport(stdout, *format, rep); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if !rep.OK {
		return exitCheckFailed
	}
	return exitOK
}

func printCheckReport(w io.Writer, format string, rep checkReport) error {
	if format == "json" {
		return writeJSONValue(w, rep)
	}
	for _, f := range rep.Findings {
		if format == "github" {
			_, _ = fmt.Fprintf(w, "::%s file=%s::%s\n", f.Level, escapeGitHubProperty(f.File), escapeGitHubAnnotation(f.Message))
			continue
		}
		_, _ = fmt.Fprintf(w, "%s %s: %s\n", f.Level, f.File, f.Message)
	}
	if rep.OK {
		_, _ = fmt.Fprintf(w, "ok: checked %d file(s), %d warning(s)\n", len(rep.Checked), len(rep.Findings))
	}
	return nil
}
