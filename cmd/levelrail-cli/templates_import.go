package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/catalog"
)

// runTemplatesImport implements "templates import <file>": POST /api/v1/templates/custom.
func runTemplatesImport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var id, name, description, format, srcURL, repoURL string
	var vars stringListFlag
	cmd, code, ok := parseComposeCmd(prog, "templates import", "templates import <file | -> | templates import --url HTTPS_URL <id> | templates import --repo GITHUB_URL <id> [--id ID] [--name NAME] [--description TEXT] [--var NAME]... [--format compose|oneclick]", args, 1, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&id, "id", "", "template id (default: the file name without its extension)")
		fs.StringVar(&name, "name", "", "display name (default: the id)")
		fs.StringVar(&description, "description", "", "description")
		fs.Var(&vars, "var", "placeholder name filled in at deploy time (repeatable)")
		fs.StringVar(&srcURL, "url", "", "https address to download the compose file from; the argument is then the template id")
		fs.StringVar(&repoURL, "repo", "", "github.com repo address (optionally /tree/REF/SUBPATH) whose compose file is imported; the argument is then the template id")
		fs.StringVar(&format, "format", "compose", "input format: compose, or oneclick for a one-click app JSON document")
	})
	if !ok {
		return code
	}
	var body []byte
	if repoURL != "" {
		if srcURL != "" {
			return reportError(stdout, stderr, cmd.json, newValidationError("use --repo or --url, not both"))
		}
		found, err := findRepoCompose(repoURL)
		if err != nil {
			return reportError(stdout, stderr, cmd.json, err)
		}
		srcURL = found
		_, _ = fmt.Fprintf(stderr, "found compose file: %s\n", found)
	}
	if srcURL == "" {
		var err error
		if body, err = readComposeFile(cmd.args[0]); err != nil {
			return reportError(stdout, stderr, cmd.json, err)
		}
	} else if format != "compose" {
		return reportError(stdout, stderr, cmd.json, newValidationError("--url works with --format compose only"))
	}
	composeYAML := string(body)
	switch format {
	case "compose":
	case "oneclick":
		conv, convErr := catalog.ConvertOneClick(body)
		if convErr != nil {
			return reportError(stdout, stderr, cmd.json, fmt.Errorf("convert one-click document: %w", convErr))
		}
		composeYAML = conv.ComposeYAML
		if name == "" {
			name = conv.Name
		}
		if description == "" {
			description = conv.Description
		}
		if len(vars) == 0 {
			vars = conv.Variables
		}
		for _, w := range conv.Warnings {
			_, _ = fmt.Fprintf(stderr, "warning: %s\n", w)
		}
	default:
		return reportError(stdout, stderr, cmd.json, fmt.Errorf("unknown --format %q: use compose or oneclick", format))
	}
	if id == "" {
		base := filepath.Base(cmd.args[0])
		id = strings.ToLower(strings.TrimSuffix(base, filepath.Ext(base)))
	}
	if name == "" {
		name = id
	}
	res, err := cmd.client.ImportCustomTemplate(context.Background(), apiclient.ImportCustomTemplateRequest{
		ID: id, Name: name, Description: description, ComposeYAML: composeYAML, URL: srcURL, Variables: vars,
	})
	if err != nil {
		return reportError(stdout, stderr, cmd.json, fmt.Errorf("import template %q: %w", id, err))
	}
	return renderCompose(stdout, stderr, cmd, res, func() {
		_, _ = fmt.Fprintf(stdout, "id:                     %s\nname:                   %s\nrequires_configuration: %t\n", res.ID, res.Name, res.RequiresConfiguration)
		for _, k := range res.RequiredEnvKeys {
			_, _ = fmt.Fprintf(stdout, "  needs %s\n", k)
		}
	})
}

// findRepoCompose returns the first compose file URL that exists for a repo address.
func findRepoCompose(repoURL string) (string, error) {
	candidates, err := catalog.RepoComposeCandidates(repoURL)
	if err != nil {
		return "", newValidationError("%s", err.Error())
	}
	hc := &http.Client{Timeout: 10 * time.Second}
	for _, c := range candidates {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodHead, c, nil) //nolint:gosec // G704: local CLI probing the repository address its user typed
		if err != nil {
			continue
		}
		resp, err := hc.Do(req) //nolint:gosec // G704: local CLI probing the repository address its user typed
		if err != nil {
			continue
		}
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return c, nil
		}
	}
	return "", newValidationError("no compose.yaml, compose.yml, docker-compose.yaml or docker-compose.yml found in that repo path")
}
