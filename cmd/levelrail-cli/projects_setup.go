package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

const psetKindProduction = "production"

type psetScan struct {
	Policy string `json:"policy"`
	Set    bool   `json:"set"`
}

type psetEnv struct {
	ID        string
	Name      string
	Kind      string
	Protected bool
	Quota     *apiclient.QuotaResource
	Defaults  *apiclient.EnvironmentDefaultsResource
}

// psetSnap is what one project has configured. A nil part could not be read and is named in Notes.
type psetSnap struct {
	ID           string
	Name         string
	DefaultEnvID string
	Quota        *apiclient.QuotaResource
	Retention    *apiclient.ArtifactRetentionResource
	Scan         *psetScan
	Signing      *apiclient.ImageSigning
	Envs         []psetEnv
	Notes        []string
}

func (s psetSnap) env(name string) (psetEnv, bool) {
	// ref: 3e587be895d7
	i := slices.IndexFunc(s.Envs, func(e psetEnv) bool { return e.Name == name })
	if i < 0 {
		return psetEnv{}, false
	}
	return s.Envs[i], true
}

func (s psetSnap) defaultEnv() (psetEnv, bool) {
	i := slices.IndexFunc(s.Envs, func(e psetEnv) bool { return e.ID == s.DefaultEnvID })
	if i < 0 {
		return psetEnv{}, false
	}
	return s.Envs[i], true
}

// psetStops reports answers after which nothing else about a project can be trusted to work.
func psetStops(err error) bool {
	status, _ := pnmStatus(err)
	return status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusTooManyRequests
}

// psetOptional is a feature this control plane does not serve, which is a note and not a failure.
func psetOptional(err error) bool {
	status, _ := pnmStatus(err)
	return status == http.StatusNotFound || status == http.StatusNotImplemented
}

func psetRawJSON(ctx context.Context, c *Client, method, path string, body any, out any) error {
	var payload []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		payload = b
	}
	data, err := c.Raw(ctx, method, path, payload)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	return nil
}

func psetScanPath(id string) string {
	return "/api/v1/projects/" + apiclient.PathEscape(id) + "/supply-chain-policy"
}

// psetPart keeps a readable value, notes an unserved one and returns every other error.
func psetPart[T any](s *psetSnap, what string, v T, err error) (*T, error) {
	if err == nil {
		return &v, nil
	}
	if psetOptional(err) {
		s.Notes = append(s.Notes, fmt.Sprintf("%s of %s is not available on this control plane", what, s.Name))
		return nil, nil
	}
	return nil, fmt.Errorf("read %s of project %s: %w", what, s.Name, err)
}

func psetRead(ctx context.Context, c *Client, ref string) (psetSnap, error) {
	id := resolveProjectID(c, ref)
	p, err := c.GetProject(ctx, id)
	if err != nil {
		return psetSnap{}, fmt.Errorf("read project %q: %w", ref, err)
	}
	s := psetSnap{ID: p.ID, Name: sanitizeServerText(p.Name), DefaultEnvID: p.DefaultEnvironmentID}
	q, err := c.GetQuota(ctx, "project", id)
	if s.Quota, err = psetPart(&s, "quota", q, err); err != nil {
		return s, err
	}
	ret, err := c.GetArtifactRetention(ctx, id)
	if s.Retention, err = psetPart(&s, "artifact retention", ret, err); err != nil {
		return s, err
	}
	var scan psetScan
	err = psetRawJSON(ctx, c, http.MethodGet, psetScanPath(id), nil, &scan)
	if s.Scan, err = psetPart(&s, "scan policy", scan, err); err != nil {
		return s, err
	}
	sig, err := c.GetImageSigning(ctx, id)
	if s.Signing, err = psetPart(&s, "image signing", sig, err); err != nil {
		return s, err
	}
	envs, err := c.ListEnvironments(ctx, id)
	if err != nil {
		return s, fmt.Errorf("read environments of project %s: %w", s.Name, err)
	}
	for _, e := range envs {
		env := psetEnv{ID: e.ID, Name: e.Name, Kind: e.Kind, Protected: e.Protected}
		eq, err := c.GetQuota(ctx, "environment", e.ID)
		if env.Quota, err = psetPart(&s, "quota of environment "+sanitizeServerText(e.Name), eq, err); err != nil {
			return s, err
		}
		d, err := c.GetEnvironmentDefaults(ctx, e.ID)
		if env.Defaults, err = psetPart(&s, "defaults of environment "+sanitizeServerText(e.Name), d, err); err != nil {
			return s, err
		}
		s.Envs = append(s.Envs, env)
	}
	if _, ok := s.defaultEnv(); !ok && s.DefaultEnvID != "" {
		s.Notes = append(s.Notes, fmt.Sprintf("the default environment of %s is not readable", s.Name))
	}
	return s, nil
}

type psetFinding struct {
	Code        string `json:"code"`
	App         string `json:"app,omitempty"`
	Environment string `json:"environment,omitempty"`
	Setting     string `json:"setting,omitempty"`
	Detail      string `json:"detail"`
	Why         string `json:"why"`
	Fix         string `json:"fix,omitempty"`
}

type psetProject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type psetCheck struct {
	Project  psetProject   `json:"project"`
	Like     *psetProject  `json:"like,omitempty"`
	Findings []psetFinding `json:"findings"`
	Notes    []string      `json:"notes,omitempty"`
	// Complete is false when a part could not be read, so no finding does not mean no gap.
	Complete bool `json:"complete"`
}

// psetOwnFindings are the gaps a project has on its own, without a project to compare with.
func psetOwnFindings(prog string, s psetSnap) []psetFinding {
	var out []psetFinding
	if s.Quota != nil && s.Quota.Effective == (apiclient.QuotaLimits{}) {
		out = append(out, psetFinding{
			Code: "quota_unlimited", Detail: "no limit applies to the project",
			Why: "one project can use all the capacity of the server",
			Fix: fmt.Sprintf("%s quota set project %s --max-apps N --max-memory-mb N", prog, s.ID),
		})
	}
	for _, e := range s.Envs {
		if e.Kind == psetKindProduction && !e.Protected {
			out = append(out, psetFinding{
				Code: "environment_unprotected", Environment: sanitizeServerText(e.Name), Detail: "a production environment is not protected",
				Why: "a deploy or move into it needs no confirmation",
				Fix: fmt.Sprintf("%s apps environments update %s --protected=true", prog, e.ID),
			})
		}
	}
	if s.DefaultEnvID == "" && len(s.Envs) > 0 {
		out = append(out, psetFinding{
			Code: "default_environment_unset", Detail: "no environment is the default",
			Why: "a new app created without an environment joins none, so it gets no environment defaults or protection",
			Fix: fmt.Sprintf("%s apps environments set-default %s <environment>", prog, s.ID),
		})
	}
	return out
}

func psetWhy(setting string) string {
	switch {
	case strings.Contains(setting, "quota"):
		return "a different limit changes how much this project can use"
	case strings.Contains(setting, "defaults"):
		return "new apps without their own resources get different ones"
	case strings.Contains(setting, "protected"):
		return "protection decides whether a deploy needs confirmation"
	case setting == "retention":
		return "pipeline artifacts are kept for a different time"
	case setting == "scan_policy":
		return "images with known vulnerabilities are treated differently"
	case setting == "image_signing":
		return "unsigned images are treated differently"
	}
	return "new apps join a different environment"
}

func psetCompareFindings(prog string, like, to psetSnap) []psetFinding {
	var out []psetFinding
	for _, e := range like.Envs {
		if _, ok := to.env(e.Name); ok {
			continue
		}
		flag := ""
		if e.Protected {
			flag = " --protected"
		}
		out = append(out, psetFinding{
			Code: "environment_missing", Environment: sanitizeServerText(e.Name), Detail: fmt.Sprintf("%s has this environment, it is missing here or not visible to you", like.Name),
			Why: "apps here cannot be promoted through the same steps",
			Fix: fmt.Sprintf("%s apps environments create %s --name %s%s", prog, to.ID, sanitizeServerText(e.Name), flag),
		})
	}
	copyCmd := fmt.Sprintf("%s projects copy-setup %s %s", prog, like.ID, to.ID)
	for _, it := range psetPlan(nil, like, to) {
		f := psetFinding{
			Code: "differs", Environment: it.Environment, Setting: it.Setting, Why: psetWhy(it.Setting),
			Detail: fmt.Sprintf("%s here, %s in %s", it.Now, it.Source, like.Name),
		}
		switch {
		case it.Status == psetToChange:
			f.Fix = copyCmd
		case it.Unsure:
			f.Detail += " (kept, cannot tell which is stricter)"
		default:
			f.Detail += " (copy-setup keeps the stricter value)"
		}
		out = append(out, f)
	}
	return out
}

func runProjectsSetupCheck(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "projects setup-check"
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, label, "print one JSON document to stdout and nothing else", stderr)
	var like string
	fs.StringVar(&like, "like", "", "compare with another project (id or name)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s projects setup-check <project> [--like <project>] [flags]\n\nShows what a project is missing or has differently. It changes nothing.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	token, apiURL, profile, jsonOut, of, code, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return code
	}
	rest, ok := requireArgs(fs, stderr, prog, label, "a project", 1)
	if !ok {
		return exitUsage
	}
	ctx := context.Background()
	c := apiClientFromFlags(prog, apiURL, token, profile, lookupEnv)
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, pnmSafeError(err)))
	}
	to, err := psetRead(ctx, c, rest[0])
	if err != nil {
		return fail(err)
	}
	res := psetCheck{Project: psetProject{ID: to.ID, Name: to.Name}, Findings: psetOwnFindings(prog, to), Notes: to.Notes}
	if like != "" {
		src, err := psetRead(ctx, c, like)
		if err != nil {
			return fail(err)
		}
		if src.ID == to.ID {
			return fail(newValidationError("--like must name a different project"))
		}
		res.Like = &psetProject{ID: src.ID, Name: src.Name}
		res.Findings = append(res.Findings, psetCompareFindings(prog, src, to)...)
		res.Notes = append(res.Notes, src.Notes...)
	}
	hooks, notes, err := psetWebhooks(ctx, c, to.ID)
	if err != nil {
		var apiErr *apiError
		if !errors.As(err, &apiErr) || psetStops(err) {
			return fail(err)
		}
		notes = append(notes, "webhooks could not be read: "+sanitizeServerText(apiErr.Message))
	}
	res.Notes = append(res.Notes, notes...)
	for _, h := range hooks {
		res.Findings = append(res.Findings, h.finding(prog, to.ID))
	}
	if res.Findings == nil {
		res.Findings = []psetFinding{}
	}
	res.Complete = len(res.Notes) == 0
	if rc := writeScheduledTaskResult(stdout, stderr, of, res, func() { psetPrintCheck(stdout, res) }); rc != exitOK {
		return rc
	}
	if !res.Complete {
		return exitAPIError
	}
	return exitOK
}

func psetPrintCheck(out io.Writer, res psetCheck) {
	switch {
	case len(res.Findings) == 0 && res.Complete:
		_, _ = fmt.Fprintf(out, "%s: nothing missing or different\n", res.Project.Name)
	case len(res.Findings) == 0:
		_, _ = fmt.Fprintf(out, "%s: no gap found in what could be read\n", res.Project.Name)
	default:
		tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
		for _, f := range res.Findings {
			subject := strings.TrimSpace(strings.Join([]string{f.App, f.Environment, f.Setting}, " "))
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", f.Code, subject, f.Detail)
			_, _ = fmt.Fprintf(tw, "\t\twhy: %s\n", f.Why)
			if f.Fix != "" {
				_, _ = fmt.Fprintf(tw, "\t\tfix: %s\n", f.Fix)
			}
		}
		_ = tw.Flush()
	}
	for _, n := range res.Notes {
		_, _ = fmt.Fprintf(out, "note: %s\n", n)
	}
	if !res.Complete {
		_, _ = fmt.Fprintln(out, "not everything could be checked")
	}
}
