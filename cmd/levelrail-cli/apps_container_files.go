package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
)

func isContainerFilesWriteVerb(s string) bool { return s == "put" || s == "mkdir" || s == "rm" }

func isHelpArg(s string) bool { return s == "-h" || s == "-help" || s == "--help" }

func containerFilesUsage(prog string) string {
	// ref: 88062e95a4e9
	return fmt.Sprintf(`Usage:
  %[1]s apps container-files <name> [--param path=/]                 list a folder
  %[1]s apps container-files put <name> <path> --from <local-file>   upload or replace a file
  %[1]s apps container-files mkdir <name> <path>                     create a folder
  %[1]s apps container-files rm <name> <path> [--recursive]          delete a file or folder

Every form also takes --api-url, --token, --profile, --json, --output and --query.
`, prog)
}

// runAppsContainerFiles handles the write verbs; listing stays a plain path verb.
func runAppsContainerFiles(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && isHelpArg(args[0]) {
		_, _ = fmt.Fprint(stderr, containerFilesUsage(prog))
		return exitOK
	}
	if len(args) == 0 || !isContainerFilesWriteVerb(args[0]) {
		_, _ = fmt.Fprint(stderr, containerFilesUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "put":
		return runContainerFilesWrite(prog, "put", args[1:], stdout, stderr, lookupEnv)
	case "mkdir":
		return runContainerFilesWrite(prog, "mkdir", args[1:], stdout, stderr, lookupEnv)
	case "rm":
		return runContainerFilesWrite(prog, "rm", args[1:], stdout, stderr, lookupEnv)
	}
	return exitUsage
}

func runContainerFilesWrite(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "apps container-files " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the API result as JSON to stdout and nothing else", stderr)
	var from string
	var recursive bool
	switch verb {
	case "put":
		fs.StringVar(&from, "from", "", "local file to upload")
	case "rm":
		fs.BoolVar(&recursive, "recursive", false, "delete a folder and everything in it")
	}
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "%s\nFlags:\n", containerFilesUsage(prog))
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos, ok := requireArgs(fs, stderr, prog, label, "<name> <path>", 2)
	if !ok {
		return exitUsage
	}
	target := "/api/v1/apps/" + url.PathEscape(pos[0]) + "/container-files"
	query := url.Values{"path": {pos[1]}}
	method, done := http.MethodDelete, "deleted"
	var body []byte
	switch verb {
	case "put":
		if from == "" {
			_, _ = fmt.Fprintf(stderr, "%s: %s needs --from\n", prog, label)
			return exitUsage
		}
		raw, err := os.ReadFile(from) //nolint:gosec // the operator names their own local file
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("read %s: %w", from, err))
		}
		method, done, body = http.MethodPut, "written", raw
	case "mkdir":
		method, done, target = http.MethodPost, "created", target+"/mkdir"
	case "rm":
		if recursive {
			query.Set("recursive", "true")
		}
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if _, err := client.Raw(context.Background(), method, target+"?"+query.Encode(), body); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s %v: %w", label, pos, err))
	}
	res := map[string]any{"app": pos[0], "path": pos[1], "ok": true}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "%s %s on %s\n", pos[1], done, pos[0])
	})
}
