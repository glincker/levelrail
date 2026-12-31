package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
)

type apiRawFlags struct {
	method string
	input  string
	fields stringListFlag
}

// runAPIRaw implements "api <path>": one authenticated call to any API route.
func runAPIRaw(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 821747f8fef1
	var af apiRawFlags
	c, code, ok := parseCLICall(prog, "api", apiRawUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&af.method, "X", "", "HTTP method (default GET, or POST with -f or --input)")
		fs.Var(&af.fields, "f", "key=value string field (repeatable)")
		fs.StringVar(&af.input, "input", "", "file holding the request body, - for stdin")
	})
	if !ok {
		return code
	}
	if c.fs.NArg() != 1 {
		return c.invalid("api requires exactly one path, such as /api/v1/apps")
	}
	method, target, body, err := buildRawRequest(af, withAPIPrefix(c.fs.Arg(0)), os.Stdin)
	if err != nil {
		return c.fail(err)
	}
	data, err := c.client.Raw(context.Background(), method, target, body)
	if err != nil {
		return c.fail(err)
	}
	return printRawResponse(c, data)
}

// buildRawRequest places -f fields in the query for reads and deletes, and in a
// JSON object body otherwise. With --input the fields always go in the query.
func buildRawRequest(af apiRawFlags, target string, stdin io.Reader) (method, path string, body []byte, err error) {
	method = strings.ToUpper(af.method)
	if method == "" {
		method = http.MethodGet
		if len(af.fields) > 0 || af.input != "" {
			method = http.MethodPost
		}
	}
	fields := map[string]string{}
	query := url.Values{}
	for _, f := range af.fields {
		k, v, found := strings.Cut(f, "=")
		if !found || k == "" {
			return "", "", nil, newValidationError("-f needs key=value, got a field without a name or \"=\"")
		}
		fields[k] = v
		query.Add(k, v)
	}
	switch {
	case af.input == "-":
		body, err = io.ReadAll(stdin)
	case af.input != "":
		body, err = os.ReadFile(af.input) //nolint:gosec // the operator names the body file
	}
	if err != nil {
		return "", "", nil, newValidationError("read --input: %v", err)
	}
	inQuery := af.input != "" || method == http.MethodGet || method == http.MethodHead || method == http.MethodDelete
	if len(fields) == 0 {
		return method, target, body, nil
	}
	if !inQuery {
		body, err = json.Marshal(fields)
		return method, target, body, err
	}
	sep := "?"
	if strings.Contains(target, "?") {
		sep = "&"
	}
	return method, target + sep + query.Encode(), body, nil
}

// printRawResponse indents JSON as sent (numbers untouched) unless a query or
// another output format asks for it to be re-rendered; other bodies pass through.
func printRawResponse(c cliCall, data []byte) int {
	if len(data) == 0 {
		return exitOK
	}
	if !json.Valid(data) {
		if c.of.Query != "" {
			return c.invalid("--query needs a JSON response")
		}
		_, _ = c.stdout.Write(data)
		return exitOK
	}
	if c.of.Query == "" && (c.of.Format == outputTable || c.of.Format == outputJSON || c.of.Format == "") {
		var out bytes.Buffer
		if err := json.Indent(&out, bytes.TrimSpace(data), "", "  "); err != nil {
			return c.fail(err)
		}
		_, _ = fmt.Fprintln(c.stdout, string(escapeC1(out.Bytes())))
		return exitOK
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return c.fail(err)
	}
	return c.render(v, func() {})
}

func apiRawUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s api <path> [flags]

Calls one route of the configured control plane with your profile's token and
prints the response. "%[1]s api-docs" lists the routes. A URL on any other host
is refused, and so is a redirect away from the control plane. Streaming routes
are not supported.

Flags:
  -X METHOD          HTTP method (default GET, or POST with -f or --input)
  -f key=value       string field, repeatable: query parameter for GET, HEAD and
                     DELETE or with --input, otherwise a JSON body field
  --input FILE       send FILE as the request body, - reads stdin
%[2]s`, prog, commonFlagsHelp)
}

// withAPIPrefix adds /api/v1 to a bare route such as /apps: without it the
// server answers the dashboard page with 200, which reads as a silent success.
func withAPIPrefix(target string) string {
	if !strings.HasPrefix(target, "/") || strings.HasPrefix(target, "//") {
		return target
	}
	for _, keep := range []string{"/api/", "/healthz", "/metrics", "/auth/", "/.well-known/"} {
		if strings.HasPrefix(target, keep) || target == strings.TrimSuffix(keep, "/") {
			return target
		}
	}
	return "/api/v1" + target
}
