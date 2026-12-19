package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
)

// parityWave5Verbs adds the canvas draft routes, the config import plan and the template favorites read.
func parityWave5Verbs() map[string]map[string]extraVerb {
	// ref: 000d8d24e918
	return map[string]map[string]extraVerb{
		"projects": {
			"canvas-draft-show":    {pv: pathVerb{mGet, "/api/v1/projects/%s/canvas-draft", "<project-id>", 1, "your unapplied canvas changes for a project", false}},
			"canvas-draft-discard": {pv: pathVerb{mDelete, "/api/v1/projects/%s/canvas-draft", "<project-id>", 1, "throw away your unapplied canvas changes for a project", false}, ask: "discard the canvas draft of"},
			"canvas-views-list":    {pv: pathVerb{mGet, "/api/v1/projects/%s/canvas-views", "<project-id>", 1, "your saved map views for a project", false}},
			"canvas-views-delete":  {pv: pathVerb{mDelete, "/api/v1/projects/%s/canvas-views/%s", "<project-id> <view-id>", 2, "delete one of your saved map views", false}, ask: "delete the saved canvas view of"},
		},
		"import": {
			"config-plan": {custom: importConfigPlanVerb},
		},
		"me": {
			"template-favorites": {pv: pathVerb{mGet, "/api/v1/me/preferences/template-favorites", "", 0, "your starred and recently used templates", false}},
		},
	}
}

// importConfigPlanVerb sends Procfile, app.json and CHECKS contents to the server planner; nothing is created.
func importConfigPlanVerb() parityVerb {
	var procfile, appJSON, checks, stack, project, imageRepo string
	return parityVerb{
		label: "import config-plan", args: "", nArgs: 0,
		jsonHelp: "print the plan as JSON to stdout and nothing else",
		flags: func(fs *flag.FlagSet) {
			fs.StringVar(&procfile, "procfile", "", "path to a Procfile")
			fs.StringVar(&appJSON, "app-json", "", "path to an app.json")
			fs.StringVar(&checks, "checks", "", "path to a CHECKS file")
			fs.StringVar(&stack, "stack", "", "stack name for the proposed documents (default imported)")
			fs.StringVar(&project, "project", "", "project name for the proposed documents (default: the stack name)")
			fs.StringVar(&imageRepo, "image-repo", "", "image repository the proposed apps would pull from")
		},
		call: func(ctx context.Context, c *Client, _ []string) (any, error) {
			files := map[string]string{}
			for name, path := range map[string]string{"Procfile": procfile, "app.json": appJSON, "CHECKS": checks} {
				if path == "" {
					continue
				}
				b, err := os.ReadFile(path) //nolint:gosec // the operator names their own config files
				if err != nil {
					return nil, err
				}
				if len(b) > maxConfigFileBytes {
					return nil, newValidationError("%s is larger than %d bytes", path, maxConfigFileBytes)
				}
				files[name] = string(b)
			}
			if len(files) == 0 {
				return nil, newValidationError("pass at least one of --procfile, --app-json or --checks")
			}
			body, err := json.Marshal(map[string]any{"files": files, "stack": stack, "project": project, "image_repo": imageRepo})
			if err != nil {
				return nil, err
			}
			raw, err := c.Raw(ctx, mPost, "/api/v1/imports/config/plan", body)
			if err != nil {
				return nil, err
			}
			var out any
			if err := json.Unmarshal(raw, &out); err != nil {
				return string(raw), nil //nolint:nilerr // a non-JSON body is printed as text
			}
			return out, nil
		},
		human: func(w io.Writer, res any, _ []string) {
			m, ok := res.(map[string]any)
			if !ok {
				printJSONHuman(w, res)
				return
			}
			_, _ = fmt.Fprintf(w, "stack %v, services: %s\n", m["stack"], joinAny(m["services"]))
			if fs, ok := m["findings"].([]any); ok && len(fs) > 0 {
				_, _ = fmt.Fprintf(w, "%d findings, see --json for the details\n", len(fs))
			}
			if fl, ok := m["files"].([]any); ok {
				for _, f := range fl {
					if fm, ok := f.(map[string]any); ok {
						_, _ = fmt.Fprintf(w, "\n# %v\n%v\n", fm["name"], fm["content"])
					}
				}
			}
		},
	}
}
