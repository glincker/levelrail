package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/glincker/levelrail/internal/apiclient"
)

// parityWave6Verbs adds sign-in step up, project templates, container files, health, usage and AWS reads.
func parityWave6Verbs() map[string]map[string]extraVerb {
	// ref: 02a59185f7a5
	return map[string]map[string]extraVerb{
		"auth": {
			"step-up-status": {pv: pathVerb{mGet, "/api/v1/auth/step-up", "", 0, "which proofs your account can give for a step up and the reveal policy", false}},
		},
		"projects": {
			"save-as-template": {custom: projectSaveAsTemplateVerb},
		},
		"apps": {
			"deploy-impact":            {pv: pathVerb{mGet, "/api/v1/apps/%s/deploys/%s/impact", "<name> <deploy-id>", 2, "whether errors, latency, CPU or memory got worse after a deploy", false}},
			"fleet-health":             {pv: pathVerb{mGet, "/api/v1/fleet/health", "", 0, "per app status with deploy and alert markers, window through --param", false}, params: true},
			"container-files-download": {custom: containerFileDownloadVerb},
			"badge-svg":                {pv: pathVerb{mGet, "/api/v1/apps/%s/badge.svg", "<name>", 1, "the app status badge as SVG text", false}},
		},
		"nodes": {
			"app-usage":               {pv: pathVerb{mGet, "/api/v1/nodes/%s/app-usage", "<id>", 1, "what each app uses on one node", false}},
			"aws-audit":               {pv: pathVerb{mGet, "/api/v1/cloud-accounts/%s/aws/audit", "<account-id>", 1, "AWS account audit findings", false}, params: true},
			"aws-guard":               {pv: pathVerb{mGet, "/api/v1/cloud-accounts/%s/aws/guard", "<account-id>", 1, "AWS spend guard state", false}, params: true},
			"aws-idle":                {pv: pathVerb{mGet, "/api/v1/cloud-accounts/%s/aws/idle", "<account-id>", 1, "idle AWS resources, suggestions only", false}, params: true},
			"aws-ebs-volumes":         {pv: pathVerb{mGet, "/api/v1/cloud-accounts/%s/aws/ebs/volumes", "<account-id>", 1, "EBS volumes", false}, params: true},
			"aws-ebs-snapshots":       {pv: pathVerb{mGet, "/api/v1/cloud-accounts/%s/aws/ebs/snapshots", "<account-id>", 1, "EBS snapshots", false}, params: true},
			"aws-ecr-repositories":    {pv: pathVerb{mGet, "/api/v1/cloud-accounts/%s/aws/ecr/repositories", "<account-id>", 1, "ECR repositories", false}, params: true},
			"aws-rds-instances":       {pv: pathVerb{mGet, "/api/v1/cloud-accounts/%s/aws/rds/instances", "<account-id>", 1, "RDS instances", false}, params: true},
			"aws-rds-snapshots":       {pv: pathVerb{mGet, "/api/v1/cloud-accounts/%s/aws/rds/snapshots", "<account-id>", 1, "RDS snapshots", false}, params: true},
			"aws-lightsail-instances": {pv: pathVerb{mGet, "/api/v1/cloud-accounts/%s/aws/lightsail/instances", "<account-id>", 1, "Lightsail instances", false}, params: true},
			"aws-ssm-instances":       {pv: pathVerb{mGet, "/api/v1/cloud-accounts/%s/aws/ssm/instances", "<account-id>", 1, "instances reachable through SSM", false}, params: true},
			"account-regions":         {pv: pathVerb{mGet, "/api/v1/cloud-accounts/%s/regions", "<account-id>", 1, "regions of a cloud account", false}, params: true},
		},
		"system": {
			"disk-map": {pv: pathVerb{mGet, "/api/v1/system/disk/map", "", 0, "disk use per app and build cache", false}},
		},
		"registry": {
			"proxy-repo-rotate-secret": {pv: pathVerb{mPost, "/api/v1/proxy-repos/%s/webhook-secret/rotate", "<name>", 1, "new webhook signing secret for a proxy repository, shown once", false}, ask: "rotate the webhook secret of"},
		},
	}
}

// projectSaveAsTemplateVerb saves every app of a project as one custom template; the server never captures env values.
func projectSaveAsTemplateVerb() parityVerb {
	var templateName, description string
	return parityVerb{
		label: "projects save-as-template", args: "<project-id>", nArgs: 1,
		jsonHelp: "print the saved template as JSON to stdout and nothing else",
		flags: func(fs *flag.FlagSet) {
			fs.StringVar(&templateName, "template-name", "", "name for the saved template (default: the project id)")
			fs.StringVar(&description, "description", "", "description for the saved template")
		},
		call: func(ctx context.Context, c *Client, pos []string) (any, error) {
			name := templateName
			if name == "" {
				name = pos[0]
			}
			return c.SaveProjectAsTemplate(ctx, pos[0], apiclient.SaveAppAsTemplateRequest{Name: name, Description: description})
		},
		human: func(w io.Writer, res any, _ []string) {
			if t, ok := res.(apiclient.CustomTemplateDetail); ok {
				printCustomTemplateDetailHuman(w, t)
				return
			}
			printJSONHuman(w, res)
		},
	}
}

// containerFileDownloadVerb streams one file of a running container to disk. It writes only the
// named path, through a temp file beside it, and never replaces an existing file without --force.
func containerFileDownloadVerb() parityVerb {
	var out string
	var force bool
	return parityVerb{
		label: "apps container-files-download", args: "<name> <container-path>", nArgs: 2,
		jsonHelp: "print the saved file name and size as JSON",
		flags: func(fs *flag.FlagSet) {
			fs.StringVar(&out, "out", "", "local file to write (required)")
			fs.BoolVar(&force, "force", false, "replace the local file when it exists")
		},
		call: func(ctx context.Context, c *Client, pos []string) (any, error) {
			if out == "" {
				return nil, newValidationError("pass --out <file> to say where to save the download")
			}
			n, err := saveDownload(out, force, func(w io.Writer) (int64, error) {
				return c.DownloadContainerFileTo(ctx, pos[0], pos[1], w)
			})
			if err != nil {
				return nil, err
			}
			return map[string]any{"saved": out, "bytes": n}, nil
		},
		human: func(w io.Writer, res any, _ []string) {
			if m, ok := res.(map[string]any); ok {
				_, _ = fmt.Fprintf(w, "saved %v bytes to %v\n", m["bytes"], m["saved"])
				return
			}
			printJSONHuman(w, res)
		},
	}
}

// saveDownload fills dest from fetch. The bytes go to a temp file in dest's folder and are renamed
// into place only after a full, error free copy, so a failed download leaves nothing behind.
func saveDownload(dest string, force bool, fetch func(io.Writer) (int64, error)) (int64, error) {
	if st, err := os.Lstat(dest); err == nil {
		if st.IsDir() {
			return 0, newValidationError("%s is a folder: name the file to write", dest)
		}
		if !force {
			return 0, newValidationError("%s exists: pass --force to replace it", dest)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".download-*")
	if err != nil {
		return 0, fmt.Errorf("create %s: %w", dest, err)
	}
	done := false
	defer func() {
		if !done {
			_ = os.Remove(tmp.Name())
		}
	}()
	n, err := fetch(tmp)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return 0, err
	}
	if !force {
		// Link fails when dest appeared since the check above, unlike Rename which would replace it.
		if err := os.Link(tmp.Name(), dest); err != nil {
			if errors.Is(err, os.ErrExist) {
				return 0, newValidationError("%s exists: pass --force to replace it", dest)
			}
			return 0, fmt.Errorf("save %s: %w", dest, err)
		}
		return n, nil
	}
	if err := os.Rename(tmp.Name(), dest); err != nil {
		return 0, fmt.Errorf("save %s: %w", dest, err)
	}
	done = true
	return n, nil
}
