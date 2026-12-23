package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/glincker/levelrail/internal/apiclient"
)

// extraVerb is a pathVerb that joins a group which already exists, with optional confirmation and query flags.
type extraVerb struct {
	pv pathVerb
	// ask is the confirmation question; a verb with one needs --yes in scripts and accepts --otp.
	ask string
	// params lets the caller add query parameters with repeated --param key=value.
	params bool
	// custom replaces the generic request for routes that return a file.
	custom func() parityVerb
}

func (e extraVerb) build(group, name string) parityVerb {
	// ref: 1f94b06d9a45
	if e.custom != nil {
		return e.custom()
	}
	var yes bool
	var otp string
	var params stringList
	var rewrite func(string) string
	if e.params {
		rewrite = func(target string) string {
			q := url.Values{}
			for _, p := range params {
				if k, v, ok := strings.Cut(p, "="); ok && k != "" {
					q.Add(k, v)
				}
			}
			if len(q) == 0 {
				return target
			}
			return target + "?" + q.Encode()
		}
	}
	v := e.pv.build(group, name, rewrite)
	inner, innerFlags := v.call, v.flags
	v.flags = func(fs *flag.FlagSet) {
		if innerFlags != nil {
			innerFlags(fs)
		}
		if e.params {
			fs.Var(&params, "param", "query parameter as key=value, repeatable")
		}
		if e.ask != "" {
			fs.BoolVar(&yes, "yes", false, "confirm without prompting")
			fs.StringVar(&otp, "otp", "", "authenticator code, when the server asks for step-up")
		}
	}
	if e.ask == "" {
		return v
	}
	v.call = func(ctx context.Context, c *Client, pos []string) (any, error) {
		if err := confirmAction(os.Stdin, os.Stderr, e.ask+" "+strings.Join(pos, " "), yes, "--yes"); err != nil {
			return nil, err
		}
		if otp != "" {
			ctx = apiclient.WithStepUpOTP(ctx, otp)
		}
		return inner(ctx, c, pos)
	}
	return v
}

// faviconVerb saves a zone favicon; it never prints image bytes to a terminal unasked.
func faviconVerb() parityVerb {
	var out string
	return parityVerb{
		label: "cloudflare zone-favicon", args: "<zone-id>", nArgs: 1,
		jsonHelp: "print the saved file name and size as JSON",
		flags: func(fs *flag.FlagSet) {
			fs.StringVar(&out, "out", "", "write the PNG to this file, or to stdout when stdout is a pipe or file")
		},
		call: func(ctx context.Context, c *Client, pos []string) (any, error) {
			raw, err := c.Raw(ctx, mGet, fmt.Sprintf("/api/v1/cloudflare/zones/%s/favicon", url.PathEscape(pos[0])), nil)
			if err != nil {
				return nil, err
			}
			if out != "" {
				if err := os.WriteFile(out, raw, 0o600); err != nil { //nolint:gosec // the caller names the output file
					return nil, fmt.Errorf("write %s: %w", out, err)
				}
				return map[string]any{"saved": out, "bytes": len(raw)}, nil
			}
			if term.IsTerminal(int(os.Stdout.Fd())) { //nolint:gosec // a terminal file descriptor always fits an int
				return nil, newValidationError("the favicon is an image: pass --out <file> or redirect stdout")
			}
			return rawImage(raw), nil
		},
		human: func(w io.Writer, res any, _ []string) {
			if img, ok := res.(rawImage); ok {
				_, _ = w.Write(img)
				return
			}
			printJSONHuman(w, res)
		},
	}
}

type rawImage []byte

func parityExtraVerbs() map[string]map[string]extraVerb {
	all := parityWave2Verbs()
	for _, wave := range []map[string]map[string]extraVerb{parityWave3Verbs(), parityWave4Verbs(), parityWave5Verbs(), parityWave6Verbs()} {
		for g, verbs := range wave {
			if all[g] == nil {
				all[g] = map[string]extraVerb{}
			}
			for n, v := range verbs {
				all[g][n] = v
			}
		}
	}
	return all
}

func parityWave2Verbs() map[string]map[string]extraVerb {
	return map[string]map[string]extraVerb{
		"databases": {
			"key":               {pv: pathVerb{mGet, "/api/v1/databases/%s/key", "<name>", 1, "show the key the database uses for encrypted values", false}},
			"provision-discard": {pv: pathVerb{mPost, "/api/v1/databases/%s/provision/discard", "<name>", 1, "drop a database that never finished provisioning", false}, ask: "discard the unfinished database"},
			"provision-retry":   {pv: pathVerb{mPost, "/api/v1/databases/%s/provision/retry", "<name>", 1, "try provisioning again", false}},
			"table-rows":        {pv: pathVerb{mGet, "/api/v1/databases/%s/tables/%s/%s/rows", "<name> <schema> <table>", 3, "read rows of one table, paging through --param limit=N", false}, params: true},
			"table-structure":   {pv: pathVerb{mGet, "/api/v1/databases/%s/tables/%s/%s/structure", "<name> <schema> <table>", 3, "columns, keys and indexes of one table", false}},
			"grant-delete":      {pv: pathVerb{mDelete, "/api/v1/databases/%s/access/grants/%s/%s/%s", "<name> <policy-id> <principal-type> <principal-id>", 4, "remove one access grant", false}, ask: "remove the access grant"},
		},
		"apps": {
			"bundle":              {pv: pathVerb{mGet, "/api/v1/apps/%s/bundle", "<name>", 1, "everything the app page shows, in one call", false}},
			"loadbalancer-import": {pv: pathVerb{mPost, "/api/v1/apps/%s/loadbalancer/import", "<name>", 1, "import an existing load balancer config, fields through --set", true}},
			"status-link-create":  {pv: pathVerb{mPost, "/api/v1/apps/%s/pipeline-runs/%s/status-link", "<name> <run-id>", 2, "create a public status link for a pipeline run", false}},
			"status-link-revoke":  {pv: pathVerb{mDelete, "/api/v1/apps/%s/pipeline-runs/%s/status-link", "<name> <run-id>", 2, "revoke the status links of a pipeline run", false}, ask: "revoke the status links of run"},
		},
		"domains": {
			"standalone-candidates": {pv: pathVerb{mGet, "/api/v1/domains/standalone/candidates", "", 0, "domains you could register as standalone", false}},
			"standalone-validate":   {pv: pathVerb{mPost, "/api/v1/domains/standalone/validate", "", 0, "check a standalone domain, fields through --set", true}},
		},
		"agents": {
			"me":              {pv: pathVerb{mGet, "/api/v1/agents/me", "", 0, "the agent identity this token belongs to", false}},
			"sign-in-list":    {pv: pathVerb{mGet, "/api/v1/agents/sign-in/requests", "", 0, "agent sign-in requests waiting for a person", false}},
			"sign-in-show":    {pv: pathVerb{mGet, "/api/v1/agents/sign-in/requests/%s", "<user-code>", 1, "one agent sign-in request", false}},
			"sign-in-approve": {pv: pathVerb{mPost, "/api/v1/agents/sign-in/requests/%s/approve", "<user-code>", 1, "let the agent sign in", false}, ask: "approve the agent sign-in"},
			"sign-in-deny":    {pv: pathVerb{mPost, "/api/v1/agents/sign-in/requests/%s/deny", "<user-code>", 1, "refuse the agent sign-in", false}, ask: "deny the agent sign-in"},
		},
		"cloudflare": {
			"protect-confirm": {pv: pathVerb{mPost, "/api/v1/cloudflare/protect/confirm", "", 0, "keep a protect rollout, id through --set rollout_id=<id>", true}, ask: "confirm the protect rollout"},
			"zone-favicon":    {custom: faviconVerb},
		},
		"registry-credentials": {
			"test-new":       {pv: pathVerb{mPost, "/api/v1/registry-credentials/test", "", 0, "test a registry login before saving it, fields through --set", true}},
			"test-dockerhub": {pv: pathVerb{mPost, "/api/v1/registry-credentials/dockerhub/test", "", 0, "test a Docker Hub login, fields through --set", true}},
			"test-preset":    {pv: pathVerb{mPost, "/api/v1/registry-credentials/presets/test", "", 0, "test a registry preset, fields through --set", true}},
		},
		"pages": {
			"deploy-logs": {pv: pathVerb{mGet, "/api/v1/pages/%s/deploys/%s/logs", "<site> <deploy-id>", 2, "build log of one static site deploy", false}},
		},
		"doctor": {
			"system-checks":    {pv: pathVerb{mGet, "/api/v1/system/doctor/checks", "", 0, "server health checks and their last result", false}},
			"system-check-run": {pv: pathVerb{mPost, "/api/v1/system/doctor/checks/%s/run", "<check-id>", 1, "run one server health check now", false}},
		},
	}
}

// parityExtraTarget maps the typed words to the extra verb they name, folding the db alias and
// the cloudflare pages path onto the groups parityExtraVerbs is keyed by.
func parityExtraTarget(args []string) (group, sub string, rest []string, ok bool) {
	if len(args) < 2 {
		return "", "", nil, false
	}
	group, sub, rest = args[0], args[1], args[2:]
	switch {
	case group == "db":
		group = "databases"
	case group == "cloudflare" && sub == "pages" && len(args) >= 3:
		group, sub, rest = "pages", args[2], args[3:]
	}
	// The write verbs under container-files are dispatched by runApps, not as a path verb.
	if sub == "container-files" && len(rest) > 0 && (isContainerFilesWriteVerb(rest[0]) || isHelpArg(rest[0])) {
		return group, sub, rest, false
	}
	switch sub {
	case "key", "provision-discard", "provision-retry", "table-rows", "table-structure", "grant-delete",
		"bundle", "loadbalancer-import", "status-link-create", "status-link-revoke",
		"standalone-candidates", "standalone-validate",
		"me", "sign-in-list", "sign-in-show", "sign-in-approve", "sign-in-deny",
		"protect-confirm", "zone-favicon", "test-new", "test-dockerhub", "test-preset",
		"deploy-logs", "system-checks", "system-check-run",
		"deploy-attempts", "container-files", "device-requests", "device-approve", "device-deny", "revoke-other-sessions",
		"local-status", "encryption-key-ack", "suggest", "cli-console-commands", "zone-discover", "edge-series",
		"dockerhub-search", "dockerhub-tags", "provider-spend", "ingress-check", "runtime-onboarding", "activity-feed",
		"connection-access", "connection-rotate", "app-session-volumes", "app-session-events", "app-session-cutover",
		"smoke-status", "attempt-fix",
		"import-url", "complete", "progress-set", "runtime-onboarding-ack", "route53-test",
		"github-app-installed", "github-app-preview", "github-app-manual",
		"local-mode", "local-mode-reset", "cli-console-session", "private-access-apply", "dr-key-create",
		"banner-image", "banner-image-remove", "banner-image-import",
		"app-session-cutover-verify", "exit-report", "oidc-test-result", "saml-test-result", "usage",
		"account-probe", "aws-control-identity", "external-parse", "graph-preview", "filters-preview",
		"canvas-draft-show", "canvas-draft-discard", "canvas-views-list", "canvas-views-delete", "config-plan", "template-favorites",
		"step-up-status", "save-as-template", "container-files-download", "badge-svg":
		_, ok = parityExtraVerbs()[group][sub]
	}
	return group, sub, rest, ok
}

// hasParityExtra reports whether args name one of the verbs added to an existing group.
// The top level passes its verb, which also routes every help request to answerHelp.
func hasParityExtra(top string, args []string) bool {
	if top != "" && !answeringHelp && wantsHelp(args) {
		return true
	}
	_, _, _, ok := parityExtraTarget(args)
	return ok
}

func runParityExtra(prog, top string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if top != "" && !answeringHelp && wantsHelp(args) {
		return answerHelp(prog, args, stdout, stderr, lookupEnv)
	}
	group, sub, rest, _ := parityExtraTarget(args)
	ev := parityExtraVerbs()[group][sub]
	return runParityVerb(prog, ev.build(group, sub), rest, stdout, stderr, lookupEnv)
}
