package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	psetToChange   = "to_change"
	psetKept       = "kept"
	psetChanged    = "changed"
	psetRefused    = "refused"
	psetUnclear    = "unclear"
	psetNotTried   = "not_tried"
	psetNotChecked = "not_checked"
	psetStale      = "changed_since_plan"

	psetUnlimited  = "unlimited"
	psetOn         = "on"
	psetOff        = "off"
	psetWarn       = "warn"
	psetEnforce    = "enforce"
	psetUnsetWord  = "instance default"
	psetSettingDef = "default_environment"
)

type psetItem struct {
	Setting     string `json:"setting"`
	Environment string `json:"environment,omitempty"`
	Now         string `json:"now"`
	After       string `json:"after"`
	// Source is what the other project has, which differs from After only for a kept value.
	Source string   `json:"source"`
	Raises bool     `json:"raises,omitempty"`
	Raised []string `json:"raised_limits,omitempty"`
	// Unsure marks a kept value where an unset side hides which one is stricter.
	Unsure bool     `json:"cannot_tell_stricter,omitempty"`
	Notes  []string `json:"notes,omitempty"`
	Status string   `json:"status"`
	Detail string   `json:"detail,omitempty"`

	read  func(context.Context) (string, error)
	write func(context.Context) error
}

type psetCopy struct {
	DryRun   bool        `json:"dry_run"`
	From     psetProject `json:"from"`
	To       psetProject `json:"to"`
	Items    []psetItem  `json:"items"`
	Skipped  []string    `json:"skipped,omitempty"`
	Warnings []string    `json:"notes,omitempty"`
}

// psetRaises reports a limit that gets looser; 0 is unlimited.
func psetRaises(now, after float64) bool { return now != 0 && (after == 0 || after > now) }

func psetNumber(v float64) string {
	// ref: bc5c3d4325fb
	if v == 0 {
		return psetUnlimited
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// psetQuotaText: a stored limit of 0 inherits the instance default, which may be unlimited.
func psetQuotaText(v float64) string {
	if v == 0 {
		return psetUnsetWord
	}
	return psetNumber(v)
}

// psetRefusal is a write this command will not send.
type psetRefusal struct{ msg string }

func (e *psetRefusal) Error() string { return e.msg }

type psetLimit struct {
	name string
	get  func(apiclient.QuotaLimits) float64
	set  func(*apiclient.QuotaLimits, float64)
	used func(apiclient.QuotaUsage) float64
}

var psetLimits = []psetLimit{
	{"max_apps", func(l apiclient.QuotaLimits) float64 { return float64(l.MaxApps) }, func(l *apiclient.QuotaLimits, v float64) { l.MaxApps = int64(v) }, func(u apiclient.QuotaUsage) float64 { return float64(u.Apps) }},
	{"max_databases", func(l apiclient.QuotaLimits) float64 { return float64(l.MaxDatabases) }, func(l *apiclient.QuotaLimits, v float64) { l.MaxDatabases = int64(v) }, func(u apiclient.QuotaUsage) float64 { return float64(u.Databases) }},
	{"max_memory_mb", func(l apiclient.QuotaLimits) float64 { return float64(l.MaxMemoryMB) }, func(l *apiclient.QuotaLimits, v float64) { l.MaxMemoryMB = int64(v) }, func(u apiclient.QuotaUsage) float64 { return float64(u.MemoryMB) }},
	{"max_cpu", func(l apiclient.QuotaLimits) float64 { return l.MaxCPU }, func(l *apiclient.QuotaLimits, v float64) { l.MaxCPU = v }, func(u apiclient.QuotaUsage) float64 { return u.CPU }},
	{"max_previews", func(l apiclient.QuotaLimits) float64 { return float64(l.MaxPreviews) }, func(l *apiclient.QuotaLimits, v float64) { l.MaxPreviews = int64(v) }, func(u apiclient.QuotaUsage) float64 { return float64(u.Previews) }},
}

func psetQuotaItems(c *Client, scope, id, env, setting string, from, to *apiclient.QuotaResource) []psetItem {
	if from == nil || to == nil {
		return nil
	}
	it := psetItem{Setting: setting, Environment: env, Status: psetToChange}
	var changed []psetLimit
	for _, f := range psetLimits {
		if f.get(to.Limits) == f.get(from.Limits) {
			continue
		}
		changed = append(changed, f)
		// A project's 0 takes the instance default, an environment's means no limit of its own.
		now, after := f.get(to.Effective), f.get(from.Effective)
		if scope == "environment" {
			now, after = f.get(to.Limits), f.get(from.Limits)
		}
		if psetRaises(now, after) {
			it.Raised = append(it.Raised, fmt.Sprintf("%s %s -> %s", f.name, psetNumber(now), psetNumber(after)))
		}
		if used := f.used(to.Usage); after != 0 && used > after {
			it.Notes = append(it.Notes, fmt.Sprintf("%s: below current use (%s in use), new ones are refused until use drops", f.name, strconv.FormatFloat(used, 'f', -1, 64)))
		}
	}
	if len(changed) == 0 {
		return nil
	}
	want := from.Limits
	text := func(l apiclient.QuotaLimits) string {
		parts := make([]string, 0, len(changed))
		for _, f := range changed {
			parts = append(parts, f.name+" "+psetQuotaText(f.get(l)))
		}
		return strings.Join(parts, ", ")
	}
	it.Now, it.After = text(to.Limits), text(want)
	it.Source, it.Raises = it.After, len(it.Raised) > 0
	it.read = func(ctx context.Context) (string, error) {
		cur, err := c.GetQuota(ctx, scope, id)
		return text(cur.Limits), err
	}
	it.write = func(ctx context.Context) error {
		cur, err := c.GetQuota(ctx, scope, id)
		if err != nil {
			return fmt.Errorf("read quota before writing: %w", &psetBeforeWrite{err})
		}
		limits := cur.Limits
		for _, f := range changed {
			f.set(&limits, f.get(want))
		}
		_, err = c.SetQuota(ctx, scope, id, limits)
		return err
	}
	return []psetItem{it}
}

// psetBeforeWrite marks a failure that happened before anything was sent.
type psetBeforeWrite struct{ err error }

func (e *psetBeforeWrite) Error() string { return e.err.Error() }
func (e *psetBeforeWrite) Unwrap() error { return e.err }

type psetDefault struct {
	name string
	get  func(apiclient.EnvironmentDefaultsResource) float64
	set  func(*apiclient.SetEnvironmentDefaultsRequest, float64)
}

var psetDefaults = []psetDefault{
	{"memory_mb", func(d apiclient.EnvironmentDefaultsResource) float64 { return float64(d.MemoryMB) }, func(r *apiclient.SetEnvironmentDefaultsRequest, v float64) {
		n := int64(v)
		r.MemoryMB = &n
	}},
	{"cpu", func(d apiclient.EnvironmentDefaultsResource) float64 { return d.CPU }, func(r *apiclient.SetEnvironmentDefaultsRequest, v float64) { r.CPU = &v }},
	{"request_memory_mb", func(d apiclient.EnvironmentDefaultsResource) float64 { return float64(d.RequestMemoryMB) }, func(r *apiclient.SetEnvironmentDefaultsRequest, v float64) {
		n := int64(v)
		r.RequestMemoryMB = &n
	}},
	{"request_cpu", func(d apiclient.EnvironmentDefaultsResource) float64 { return d.RequestCPU }, func(r *apiclient.SetEnvironmentDefaultsRequest, v float64) { r.RequestCPU = &v }},
}

// psetDefaultItems is one write per environment: a limit sent without its request can be refused.
func psetDefaultItems(c *Client, id, env string, from, to *apiclient.EnvironmentDefaultsResource) []psetItem {
	if from == nil || to == nil {
		return nil
	}
	it := psetItem{Setting: "environment.defaults", Environment: env, Status: psetToChange}
	var changed []psetDefault
	for _, f := range psetDefaults {
		now, after := f.get(*to), f.get(*from)
		if now == after {
			continue
		}
		changed = append(changed, f)
		if psetRaises(now, after) {
			it.Raised = append(it.Raised, fmt.Sprintf("%s %s -> %s", f.name, psetNumber(now), psetNumber(after)))
		}
	}
	if len(changed) == 0 {
		return nil
	}
	want := *from
	text := func(d apiclient.EnvironmentDefaultsResource) string {
		parts := make([]string, 0, len(changed))
		for _, f := range changed {
			parts = append(parts, f.name+" "+psetNumber(f.get(d)))
		}
		return strings.Join(parts, ", ")
	}
	it.Now, it.After = text(*to), text(want)
	it.Source, it.Raises = it.After, len(it.Raised) > 0
	it.read = func(ctx context.Context) (string, error) {
		cur, err := c.GetEnvironmentDefaults(ctx, id)
		return text(cur), err
	}
	it.write = func(ctx context.Context) error {
		var req apiclient.SetEnvironmentDefaultsRequest
		for _, f := range changed {
			f.set(&req, f.get(want))
		}
		_, err := c.SetEnvironmentDefaults(ctx, id, req)
		return err
	}
	return []psetItem{it}
}

func psetOnOff(v bool) string {
	if v {
		return psetOn
	}
	return psetOff
}

func psetProtectionItem(c *Client, projectID, name string, from, to psetEnv) []psetItem {
	if from.Protected == to.Protected {
		return nil
	}
	it := psetItem{Setting: "environment.protected", Environment: name, Now: psetOnOff(to.Protected), After: psetOn, Source: psetOnOff(from.Protected), Status: psetToChange}
	if to.Protected {
		it.Status, it.After = psetKept, psetOn
		return []psetItem{it}
	}
	it.read = func(ctx context.Context) (string, error) {
		envs, err := c.ListEnvironments(ctx, projectID)
		if err != nil {
			return "", err
		}
		i := slices.IndexFunc(envs, func(e apiclient.EnvironmentResource) bool { return e.ID == to.ID })
		if i < 0 {
			return "", newValidationError("the environment no longer exists")
		}
		return psetOnOff(envs[i].Protected), nil
	}
	it.write = func(ctx context.Context) error {
		_, err := c.UpdateEnvironment(ctx, to.ID, apiclient.UpdateEnvironmentRequest{Protected: true})
		return err
	}
	return []psetItem{it}
}

func psetRetentionText(r apiclient.ArtifactRetentionResource) string {
	return fmt.Sprintf("runs %s, days %s", psetNumber(float64(r.KeepRuns)), psetNumber(float64(r.KeepDays)))
}

func psetRetentionItem(c *Client, id string, from, to *apiclient.ArtifactRetentionResource) []psetItem {
	if from == nil || to == nil || !from.Own || (from.KeepRuns == to.KeepRuns && from.KeepDays == to.KeepDays) {
		return nil
	}
	want := *from
	it := psetItem{
		Setting: "retention", Now: psetRetentionText(*to), After: psetRetentionText(want), Source: psetRetentionText(want), Status: psetToChange,
		Raises: psetRaises(float64(to.KeepRuns), float64(want.KeepRuns)) || psetRaises(float64(to.KeepDays), float64(want.KeepDays)),
	}
	if psetRaises(float64(want.KeepRuns), float64(to.KeepRuns)) || psetRaises(float64(want.KeepDays), float64(to.KeepDays)) {
		it.Notes = append(it.Notes, "older artifacts beyond the new limits are deleted")
	}
	it.read = func(ctx context.Context) (string, error) {
		cur, err := c.GetArtifactRetention(ctx, id)
		return psetRetentionText(cur), err
	}
	it.write = func(ctx context.Context) error {
		_, err := c.SetArtifactRetention(ctx, id, want.KeepRuns, want.KeepDays)
		return err
	}
	return []psetItem{it}
}

func psetRank(mode string) int {
	switch mode {
	case psetWarn:
		return 1
	case psetEnforce:
		return 2
	}
	return 0
}

func psetScanText(s psetScan) string {
	if !s.Set {
		return psetUnsetWord
	}
	return s.Policy
}

func psetScanItem(c *Client, id string, from, to *psetScan) []psetItem {
	if from == nil || to == nil || *from == *to {
		return nil
	}
	want := from.Policy
	it := psetItem{Setting: "scan_policy", Now: psetScanText(*to), After: psetScanText(*from), Source: psetScanText(*from), Status: psetToChange}
	// An unset policy follows an instance default that may enforce, so only enforce is safe over it.
	stricter := from.Set && ((to.Set && psetRank(want) > psetRank(to.Policy)) || (!to.Set && want == psetEnforce))
	if !stricter {
		it.Status, it.After = psetKept, it.Now
		it.Unsure = !from.Set || !to.Set
		return []psetItem{it}
	}
	it.read = func(ctx context.Context) (string, error) {
		var cur psetScan
		err := psetRawJSON(ctx, c, http.MethodGet, psetScanPath(id), nil, &cur)
		return psetScanText(cur), err
	}
	it.write = func(ctx context.Context) error {
		return psetRawJSON(ctx, c, http.MethodPut, psetScanPath(id), map[string]string{"policy": want}, nil)
	}
	return []psetItem{it}
}

func psetSigningText(s apiclient.ImageSigning) string {
	if s.Mode == "" {
		return psetUnsetWord
	}
	return s.Mode
}

// psetSigningItem copies the mode only: the trusted keys of the target stay as they are.
func psetSigningItem(c *Client, id string, from, to *apiclient.ImageSigning) []psetItem {
	if from == nil || to == nil || from.Mode == to.Mode {
		return nil
	}
	want := from.Mode
	it := psetItem{Setting: "image_signing", Now: psetSigningText(*to), After: psetSigningText(*from), Source: psetSigningText(*from), Status: psetToChange}
	if psetRank(want) <= psetRank(to.EffectiveMode) {
		it.Status, it.After = psetKept, it.Now
		it.Unsure = from.Mode == "" || to.Mode == ""
		return []psetItem{it}
	}
	if want == psetEnforce && len(to.Keys) == 0 {
		it.Notes = append(it.Notes, "the target trusts no key, so only images built here will deploy")
	}
	it.read = func(ctx context.Context) (string, error) {
		cur, err := c.GetImageSigning(ctx, id)
		return psetSigningText(cur), err
	}
	it.write = func(ctx context.Context) error {
		cur, err := c.GetImageSigning(ctx, id)
		if err != nil {
			return fmt.Errorf("read image signing before writing: %w", &psetBeforeWrite{err})
		}
		keys := []string{}
		for _, k := range cur.Keys {
			keys = append(keys, k.PEM)
		}
		_, err = c.PutImageSigning(ctx, id, apiclient.PutImageSigningRequest{Mode: want, Keys: keys})
		return err
	}
	return []psetItem{it}
}

func psetDefaultEnvItem(c *Client, from, to psetSnap) []psetItem {
	src, ok := from.defaultEnv()
	if !ok {
		return nil
	}
	dst, ok := to.env(src.Name)
	if !ok || dst.ID == to.DefaultEnvID {
		return nil
	}
	cur, hasCur := to.defaultEnv()
	// A default that is set but not listed cannot be judged, so it is left alone.
	if !hasCur && to.DefaultEnvID != "" {
		return nil
	}
	now := "none"
	if hasCur {
		now = sanitizeServerText(cur.Name)
	}
	name := sanitizeServerText(src.Name)
	it := psetItem{Setting: psetSettingDef, Now: now, After: name, Source: name, Status: psetToChange}
	if hasCur && cur.Protected && !dst.Protected && !src.Protected {
		it.Status, it.After = psetKept, now
		return []psetItem{it}
	}
	it.read = func(ctx context.Context) (string, error) {
		p, err := c.GetProject(ctx, to.ID)
		if err != nil {
			return "", err
		}
		if p.DefaultEnvironmentID == dst.ID {
			return name, nil
		}
		if p.DefaultEnvironmentID == to.DefaultEnvID {
			return now, nil
		}
		return "another environment", nil
	}
	it.write = func(ctx context.Context) error {
		if err := psetCheckDefaultMove(ctx, c, to.ID, dst.ID); err != nil {
			return err
		}
		_, err := c.SetProjectDefaultEnvironment(ctx, to.ID, dst.ID)
		return err
	}
	return []psetItem{it}
}

// psetCheckDefaultMove reads both ends again: an earlier protect write may have failed.
func psetCheckDefaultMove(ctx context.Context, c *Client, projectID, destID string) error {
	p, err := c.GetProject(ctx, projectID)
	if err != nil {
		return fmt.Errorf("read the project before writing: %w", &psetBeforeWrite{err})
	}
	envs, err := c.ListEnvironments(ctx, projectID)
	if err != nil {
		return fmt.Errorf("read environments before writing: %w", &psetBeforeWrite{err})
	}
	find := func(id string) (apiclient.EnvironmentResource, bool) {
		i := slices.IndexFunc(envs, func(e apiclient.EnvironmentResource) bool { return e.ID == id })
		if i < 0 {
			return apiclient.EnvironmentResource{}, false
		}
		return envs[i], true
	}
	dst, ok := find(destID)
	if !ok {
		return &psetRefusal{"the new default environment is not readable"}
	}
	if p.DefaultEnvironmentID == "" {
		return nil
	}
	cur, ok := find(p.DefaultEnvironmentID)
	if !ok {
		return &psetRefusal{"the current default environment is not readable"}
	}
	if cur.Protected && !dst.Protected {
		return &psetRefusal{"the current default is protected and the new one is not"}
	}
	return nil
}

// psetPlan lists every differing setting, protections first so they are in place before anything loosens.
// A nil client is enough to compare, the read and write of an item are only called when copying.
func psetPlan(c *Client, from, to psetSnap) []psetItem {
	var protect, rest []psetItem
	for _, src := range from.Envs {
		dst, ok := to.env(src.Name)
		if !ok {
			continue
		}
		name := sanitizeServerText(src.Name)
		protect = append(protect, psetProtectionItem(c, to.ID, name, src, dst)...)
		rest = append(rest, psetQuotaItems(c, "environment", dst.ID, name, "environment.quota", src.Quota, dst.Quota)...)
		rest = append(rest, psetDefaultItems(c, dst.ID, name, src.Defaults, dst.Defaults)...)
	}
	protect = append(protect, psetScanItem(c, to.ID, from.Scan, to.Scan)...)
	protect = append(protect, psetSigningItem(c, to.ID, from.Signing, to.Signing)...)
	out := append(protect, psetQuotaItems(c, "project", to.ID, "", "quota", from.Quota, to.Quota)...)
	out = append(out, rest...)
	out = append(out, psetRetentionItem(c, to.ID, from.Retention, to.Retention)...)
	return append(out, psetDefaultEnvItem(c, from, to)...)
}

// psetApply writes one setting at a time, reads it again first and never sends a write twice.
func psetApply(ctx context.Context, items []psetItem) {
	stopped := false
	for i := range items {
		it := &items[i]
		if it.Status != psetToChange {
			continue
		}
		if stopped {
			it.Status = psetNotTried
			continue
		}
		cur, err := it.read(ctx)
		if err != nil {
			it.Status, it.Detail = psetNotChecked, psetDetail(err)
			stopped = psetStops(err)
			continue
		}
		if cur != it.Now {
			it.Status, it.Detail = psetStale, "it is now "+sanitizeServerText(cur)
			continue
		}
		err = it.write(ctx)
		if err == nil {
			it.Status = psetChanged
			continue
		}
		it.Detail = psetDetail(err)
		stopped = psetStops(err)
		var before *psetBeforeWrite
		var refusal *psetRefusal
		status, _ := pnmStatus(err)
		switch {
		case errors.As(err, &before):
			it.Status = psetNotChecked
		case errors.As(err, &refusal):
			it.Status = psetRefused
		case status >= http.StatusBadRequest && status < http.StatusInternalServerError, status == http.StatusNotImplemented:
			it.Status = psetRefused
		default:
			it.Status = psetUnclear
			if got, readErr := it.read(ctx); readErr == nil && got == it.After {
				it.Status, it.Detail = psetChanged, "the answer was lost, reading it back shows the new value"
			}
		}
	}
}

func psetDetail(err error) string { return pnmSafeError(err).Error() }

func psetCopyFailed(items []psetItem) bool {
	return slices.ContainsFunc(items, func(it psetItem) bool {
		switch it.Status {
		case psetRefused, psetUnclear, psetNotTried, psetNotChecked, psetStale:
			return true
		}
		return false
	})
}

func psetPrintCopy(out io.Writer, res psetCopy) {
	if len(res.Items) == 0 {
		_, _ = fmt.Fprintf(out, "%s already matches %s\n", res.To.Name, res.From.Name)
	}
	for _, it := range res.Items {
		name := it.Setting
		if it.Environment != "" {
			name = it.Environment + " " + name
		}
		_, _ = fmt.Fprintf(out, "%s: %s -> %s [%s]", name, it.Now, it.After, it.Status)
		if it.Raises {
			_, _ = fmt.Fprint(out, " RAISES A LIMIT")
		}
		if it.Unsure {
			_, _ = fmt.Fprint(out, " (cannot tell which is stricter)")
		}
		_, _ = fmt.Fprintln(out)
		for _, r := range it.Raised {
			_, _ = fmt.Fprintf(out, "  raises %s\n", r)
		}
		for _, n := range it.Notes {
			_, _ = fmt.Fprintf(out, "  %s\n", n)
		}
		if it.Detail != "" {
			_, _ = fmt.Fprintf(out, "  %s\n", it.Detail)
		}
	}
	for _, s := range res.Skipped {
		_, _ = fmt.Fprintf(out, "skipped: %s\n", s)
	}
	for _, n := range res.Warnings {
		_, _ = fmt.Fprintf(out, "note: %s\n", n)
	}
}

func runProjectsCopySetup(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "projects copy-setup"
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, label, "print one JSON document to stdout and nothing else", stderr)
	var dryRun, yes bool
	fs.BoolVar(&dryRun, "dry-run", false, "print the plan and change nothing")
	fs.BoolVar(&yes, "yes", false, "do not ask for confirmation")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s projects copy-setup <from> <to> [--dry-run] [--yes] [flags]\n\nCopies quotas, limits and defaults. Never copies secrets, members or tokens,\nand never switches a protection off.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	token, apiURL, profile, jsonOut, of, code, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return code
	}
	rest, ok := requireArgs(fs, stderr, prog, label, "a source and a target project", 2)
	if !ok {
		return exitUsage
	}
	ctx := context.Background()
	c := apiClientFromFlags(prog, apiURL, token, profile, lookupEnv)
	// The client would resend a write on 429 or 503, over a value that may have changed by then.
	apiclient.WithRetry(apiclient.RetryPolicy{})(c)
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, pnmSafeError(err)))
	}
	from, err := psetRead(ctx, c, rest[0])
	if err != nil {
		return fail(err)
	}
	to, err := psetRead(ctx, c, rest[1])
	if err != nil {
		return fail(err)
	}
	if from.ID == to.ID {
		return fail(newValidationError("the two projects must be different"))
	}
	res := psetCopy{DryRun: dryRun, From: psetProject{ID: from.ID, Name: from.Name}, To: psetProject{ID: to.ID, Name: to.Name}, Items: psetPlan(c, from, to), Warnings: append(from.Notes, to.Notes...)}
	if res.Items == nil {
		res.Items = []psetItem{}
	}
	for _, e := range from.Envs {
		if _, ok := to.env(e.Name); !ok {
			res.Skipped = append(res.Skipped, fmt.Sprintf("environment %s is missing from %s or not visible to you, it is not created", sanitizeServerText(e.Name), to.Name))
		}
	}
	todo := 0
	for _, it := range res.Items {
		if it.Status == psetToChange {
			todo++
		}
	}
	if todo > 0 && !dryRun {
		psetPrintCopy(stderr, res)
		q := fmt.Sprintf("Change %d setting(s) of project %q", todo, res.To.Name)
		if err := confirmAction(os.Stdin, stderr, q, yes, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		psetApply(ctx, res.Items)
	}
	if rc := writeScheduledTaskResult(stdout, stderr, of, res, func() { psetPrintCopy(stdout, res) }); rc != exitOK {
		return rc
	}
	if psetCopyFailed(res.Items) {
		return exitAPIError
	}
	return exitOK
}
