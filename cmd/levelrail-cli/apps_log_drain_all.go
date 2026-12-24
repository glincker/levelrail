package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/fielddesc"
)

const (
	drainAllDefaultWait = 45 * time.Second
	drainAllPollEvery   = time.Second
)

// drainAllSettle is the server's 30s drain resync plus one 2s batch; earlier news may be the old forwarder's.
var drainAllSettle = 32 * time.Second

const (
	drainAllToAdd        = "to_add"
	drainAllToReplace    = "to_replace"
	drainAllToRenew      = "to_renew"
	drainAllAdded        = "added"
	drainAllReplaced     = "replaced"
	drainAllRenewed      = "renewed"
	drainAllAlreadyThere = "already_there"
	drainAllSwitchedOff  = "switched_off"
	drainAllOtherDrain   = "other_drain"
	drainAllRefused      = "refused"
	drainAllUnclear      = "unclear"
	drainAllNotChecked   = "not_checked"
	drainAllNotTried     = "not_tried"
)

const (
	drainAllDeliveryOK      = "ok"
	drainAllDeliveryFailing = "failing"
	drainAllDeliveryNoData  = "no_data"
	drainAllDeliveryNotRead = "not_read"
)

var (
	// The server only lets the preview system create names of this shape.
	drainAllPreviewName = regexp.MustCompile(`^.+-pr-[0-9]+(-.+)?$`)
	// A drain address can carry a credential, so no address in server text is printed.
	drainAllURL = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://[^\s"']+`)
)

var drainAllDone = map[string]string{drainAllToAdd: drainAllAdded, drainAllToReplace: drainAllReplaced, drainAllToRenew: drainAllRenewed}

// drainAllSettings is what a drain may show: the host only, never the address or a credential.
type drainAllSettings struct {
	Type       string `json:"type"`
	Host       string `json:"host"`
	Index      string `json:"index,omitempty"`
	Username   string `json:"username,omitempty"`
	HeaderName string `json:"header_name,omitempty"`
}

type drainAllApp struct {
	App           string            `json:"app"`
	Status        string            `json:"status"`
	Detail        string            `json:"detail,omitempty"`
	Old           *drainAllSettings `json:"old,omitempty"`
	Delivery      string            `json:"delivery,omitempty"`
	DeliveryError string            `json:"delivery_error,omitempty"`

	// wrote is when this run sent the drain.
	wrote time.Time
	// prev and before are the drain as last read, for the changed-since and fresh-delivery checks.
	prev   apiclient.LogDrainResource
	before *apiclient.LogDrainDelivery
}

type drainAllResult struct {
	DryRun          bool             `json:"dry_run"`
	Destination     drainAllSettings `json:"destination"`
	Apps            []drainAllApp    `json:"apps"`
	PreviewsLeftOut int              `json:"previews_left_out"`
	Rerun           string           `json:"rerun"`
}

type drainAll struct {
	client  *Client
	prog    string
	stderr  io.Writer
	all     bool
	project string
	apps    stringList
	want    apiclient.SetLogDrainRequest
	secret  string
	replace bool
	renew   bool
	wait    time.Duration
}

// drainAllSelected reports whether "set" was asked to work on many apps.
func drainAllSelected(args []string) bool {
	// ref: 0c8e90470c33
	return slices.ContainsFunc(args, func(a string) bool {
		name, _, _ := strings.Cut(strings.TrimLeft(a, "-"), "=")
		return strings.HasPrefix(a, "-") && (name == "all" || name == "project" || name == "app")
	})
}

func runAppsLogDrainSetAll(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps log-drain set", "print one JSON document to stdout and nothing else", stderr)
	var d drainAll
	var dryRun, yes bool
	var tokenEnv, headerEnv string
	descFlags := registerDescriptorFlags(fs, fielddesc.LogDrain)
	fs.BoolVar(&d.all, "all", false, "every app you can see, preview apps left out")
	fs.StringVar(&d.project, "project", "", "every app you can see in this project (id), preview apps left out")
	fs.Var(&d.apps, "app", "one app by name, repeatable")
	fs.StringVar(&tokenEnv, "token-env", "", "name of the environment variable that holds the drain token")
	fs.StringVar(&headerEnv, "header-value-env", "", "name of the environment variable that holds the header value")
	fs.BoolVar(&d.replace, "replace", false, "also change apps that send to a different drain")
	fs.BoolVar(&d.renew, "replace-credential", false, "also send the credential again to apps that already have this drain")
	fs.BoolVar(&dryRun, "dry-run", false, "print the plan and change nothing")
	fs.BoolVar(&yes, "yes", false, "do not ask for confirmation")
	fs.DurationVar(&d.wait, "wait", drainAllDefaultWait, "how long to wait for the first app's delivery state; under 32s no state can be read")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps log-drain set --all | --project ID | --app NAME --type T --target URL [flags]\n\nSends the logs of many apps to one drain. Logs leave the server and can hold personal data.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, err) }
	if fs.NArg() > 0 {
		return fail(newValidationError("do not pass an app name with --all, --project or --app"))
	}
	chosen := 0
	for _, set := range []bool{d.all, d.project != "", len(d.apps) > 0} {
		if set {
			chosen++
		}
	}
	if chosen != 1 {
		return fail(newValidationError("pass exactly one of --all, --project ID or --app NAME"))
	}
	d.want = apiclient.SetLogDrainRequest{
		Type: *descFlags["type"], Target: *descFlags["target"], Enabled: true, HeaderName: *descFlags["header-name"],
		Index: strings.TrimSpace(*descFlags["index"]), Username: *descFlags["username"],
	}
	if err := drainAllCheck(d.want); err != nil {
		return fail(err)
	}

	usesToken := d.want.Type == "splunk" || d.want.Type == "elasticsearch"
	file, env, flagName := *descFlags["token-file"], tokenEnv, "--token"
	otherFile, otherEnv := *descFlags["header-value-file"], headerEnv
	if !usesToken {
		file, otherFile, env, otherEnv, flagName = otherFile, file, otherEnv, env, "--header-value"
	}
	needsSecret := usesToken || d.want.HeaderName != ""
	switch {
	case otherFile != "" || otherEnv != "":
		return fail(newValidationError("that credential flag does not belong to a %s drain", d.want.Type))
	case !needsSecret && (file != "" || env != ""):
		return fail(newValidationError("a header value needs --header-name"))
	case !needsSecret && d.renew:
		return fail(newValidationError("--replace-credential needs a drain with a credential"))
	case file != "" && env != "":
		return fail(newValidationError("pass only one of %s-file or %s-env", flagName, flagName))
	}
	var err error
	if d.secret, err = drainAllReadSecret(file, env, flagName, lookupEnv); err != nil {
		return fail(err)
	}

	ctx := context.Background()
	d.client = apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	d.stderr, d.prog = stderr, prog
	res := drainAllResult{DryRun: dryRun, Destination: drainAllShow(d.want.Type, d.want.Target, d.want.Index, d.want.Username, d.want.HeaderName), Rerun: d.rerun(prog)}
	if res.Apps, res.PreviewsLeftOut, err = d.plan(ctx); err != nil {
		return fail(err)
	}

	writes := 0
	for _, r := range res.Apps {
		if drainAllDone[r.Status] != "" {
			writes++
		}
	}
	if writes > 0 && !dryRun {
		if needsSecret && d.secret == "" {
			if d.secret, err = promptHidden(stderr, "Drain credential: "); err != nil || d.secret == "" {
				return fail(newValidationError("a credential is needed: pass %s-file or %s-env", flagName, flagName))
			}
		}
		printDrainAll(stderr, res)
		q := fmt.Sprintf("Send the logs of %d app(s) to %s at %s", writes, res.Destination.Type, res.Destination.Host)
		if err := confirmAction(os.Stdin, stderr, q, yes, "--yes"); err != nil {
			return fail(err)
		}
		d.apply(ctx, res.Apps)
	}

	if rc := writeScheduledTaskResult(stdout, stderr, of, res, func() { printDrainAll(stdout, res) }); rc != exitOK {
		return rc
	}
	if slices.ContainsFunc(res.Apps, func(r drainAllApp) bool {
		return r.Status == drainAllRefused || r.Status == drainAllUnclear || r.Status == drainAllNotChecked ||
			r.Status == drainAllNotTried || r.Delivery == drainAllDeliveryFailing
	}) {
		return exitAPIError
	}
	return exitOK
}

func drainAllCheck(w apiclient.SetLogDrainRequest) error {
	if res, ok := fielddesc.Get(fielddesc.LogDrain); ok {
		if msg := fielddesc.FirstProblem(res.Validate(map[string]string{"type": w.Type, "target": w.Target})); msg != "" {
			return newValidationError("--%s", msg)
		}
	}
	if w.Target != "" || w.Type != "syslog" {
		u, err := url.Parse(w.Target)
		if err != nil || u.Host == "" {
			return newValidationError("--target must be a full address such as https://host:port")
		}
		if key := drainAllCredentialKey(u.RawQuery); key != "" {
			return newValidationError("--target holds a credential in the query key %q, pass it by file or environment variable", key)
		}
		if u.User != nil {
			return newValidationError("--target must not hold a user or password, pass the credential by file or environment variable")
		}
	}
	switch {
	case w.Index != "" && w.Type != "splunk" && w.Type != "elasticsearch":
		return newValidationError("--index is only used by a splunk or elasticsearch drain")
	case w.Username != "" && w.Type != "elasticsearch":
		return newValidationError("--username is only used by an elasticsearch drain")
	case w.HeaderName != "" && w.Type != "http":
		return newValidationError("--header-name is only used by an http drain")
	}
	return nil
}

// drainAllCredentialKey returns the first query key that looks like it carries a credential, never its value.
func drainAllCredentialKey(query string) string {
	for _, pair := range strings.FieldsFunc(query, func(r rune) bool { return r == '&' || r == ';' }) {
		raw, _, hasValue := strings.Cut(pair, "=")
		key, err := url.QueryUnescape(raw)
		if err != nil {
			key = raw
		}
		lower := strings.ToLower(key)
		if hasValue && slices.ContainsFunc([]string{"token", "key", "secret", "password", "auth", "sig"}, func(w string) bool { return strings.Contains(lower, w) }) {
			return sanitizeServerText(key)
		}
	}
	return ""
}

// drainAllReadSecret reads a credential from a file, stdin ("-") or an environment variable.
func drainAllReadSecret(file, env, flagName string, lookupEnv func(string) (string, bool)) (string, error) {
	var raw string
	switch {
	case file != "":
		var err error
		if raw, err = readSecretFileOrStdin(file); err != nil {
			return "", newValidationError("could not read %s-file", flagName)
		}
	case env != "":
		// The name is not echoed: a credential passed here by mistake must not be printed.
		raw, _ = lookupEnv(env)
	default:
		return "", nil
	}
	raw = strings.TrimRight(raw, "\r\n")
	if raw == "" || strings.ContainsAny(raw, "\r\n") {
		return "", newValidationError("the credential from %s-file or %s-env must be one non-empty line", flagName, flagName)
	}
	return raw, nil
}

func drainAllHost(typ, target string) string {
	if target == "" && typ == "syslog" {
		return "local syslog on each server"
	}
	if u, err := url.Parse(target); err == nil && u.Host != "" {
		return sanitizeServerText(u.Host)
	}
	return "(hidden)"
}

func drainAllShow(typ, target, index, username, header string) drainAllSettings {
	return drainAllSettings{
		Type: sanitizeServerText(typ), Host: drainAllHost(typ, target), Index: sanitizeServerText(index),
		Username: sanitizeServerText(username), HeaderName: sanitizeServerText(header),
	}
}

func (d drainAll) scrub(s string) string {
	for _, hide := range []string{d.secret, d.want.Target} {
		if hide != "" {
			s = strings.ReplaceAll(s, hide, "[hidden]")
		}
	}
	return drainAllURL.ReplaceAllString(sanitizeServerText(s), "[address hidden]")
}

// safeError keeps the error class for the exit code and drops any address or credential.
func (d drainAll) safeError(err error) error {
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		return &apiError{StatusCode: apiErr.StatusCode, Message: d.scrub(apiErr.Message), Code: apiErr.Code}
	}
	return errors.New(d.scrub(err.Error()))
}

// A 403 without a code is about this app (policy or team role), one with a code is about the account.
func drainAllWouldRepeat(err error) bool {
	var apiErr *apiError
	if !errors.As(err, &apiErr) {
		return false
	}
	switch apiErr.StatusCode {
	case http.StatusUnauthorized, http.StatusTooManyRequests, http.StatusNotImplemented:
		return true
	case http.StatusForbidden:
		return apiErr.Code != ""
	}
	return false
}

func (d drainAll) plan(ctx context.Context) ([]drainAllApp, int, error) {
	apps, err := d.client.ListApps(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("list apps: %w", err)
	}
	seen := make(map[string]bool, len(apps))
	var names []string
	previews := 0
	for _, app := range apps {
		seen[app.Name] = true
		if !d.all && (d.project == "" || app.ProjectID != d.project) {
			continue
		}
		if drainAllPreviewName.MatchString(app.Name) {
			previews++
			continue
		}
		names = append(names, app.Name)
	}
	if len(d.apps) > 0 {
		names = slices.Clone(d.apps)
	}
	slices.Sort(names)
	names = slices.Compact(names)
	if d.project != "" && len(names) == 0 {
		return nil, 0, newValidationError("no app you can see is in that project")
	}

	out := make([]drainAllApp, 0, len(names))
	for _, name := range names {
		if !seen[name] {
			out = append(out, drainAllApp{App: name, Status: drainAllRefused, Detail: "not an app you can see"})
			continue
		}
		r, err := d.check(ctx, name)
		if drainAllWouldRepeat(err) {
			return nil, 0, fmt.Errorf("read log drains, nothing was changed: %w", d.safeError(err))
		}
		out = append(out, r)
	}
	return out, previews, nil
}

// check reads one app's drain. A failed read is never taken as "no drain".
func (d drainAll) check(ctx context.Context, name string) (drainAllApp, error) {
	cur, err := d.client.GetLogDrain(ctx, name)
	if err != nil {
		var apiErr *apiError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			return drainAllApp{App: name, Status: drainAllToAdd}, nil
		}
		return drainAllApp{App: name, Status: drainAllNotChecked, Detail: d.scrub("could not read its drain: " + err.Error())}, err
	}
	old := drainAllShow(cur.Type, cur.Target, cur.Index, cur.Username, cur.HeaderName)
	r := drainAllApp{App: name, Old: &old, prev: cur, before: cur.Delivery}
	r.prev.Delivery = nil
	// Without read:sensitive the server masks the address, so equality cannot be judged.
	masked := strings.HasSuffix(cur.Target, "(hidden)")
	switch {
	case !cur.Enabled:
		r.Status, r.Detail = drainAllSwitchedOff, "its drain is switched off, left that way"
	case masked && (old.Host == "(hidden)" || old.Host == drainAllHost(d.want.Type, d.want.Target)):
		r.Status, r.Detail = drainAllNotChecked, "its address is hidden from your token, comparing needs read:sensitive"
	case d.matches(cur):
		r.Status = drainAllAlreadyThere
		if d.renew {
			r.Status = drainAllToRenew
		}
	case d.replace:
		r.Status = drainAllToReplace
	default:
		r.Status, r.Detail = drainAllOtherDrain, "has a different drain, kept (pass --replace to change it)"
		if len(d.apps) > 0 {
			r.Status = drainAllRefused
		}
	}
	return r, nil
}

func (d drainAll) matches(cur apiclient.LogDrainResource) bool {
	return cur.Type == d.want.Type && cur.Target == d.want.Target && strings.TrimSpace(cur.Index) == d.want.Index &&
		cur.Username == d.want.Username && strings.EqualFold(cur.HeaderName, d.want.HeaderName) &&
		(d.want.HeaderName == "" || cur.HeaderSet)
}

// apply writes one app at a time. The first written app is the trial: failing delivery stops the run.
func (d drainAll) apply(ctx context.Context, apps []drainAllApp) {
	stopped, tried := "", false
	for i := range apps {
		if drainAllDone[apps[i].Status] == "" {
			continue
		}
		if stopped != "" {
			apps[i].Status, apps[i].Detail = drainAllNotTried, stopped
			continue
		}
		r, err := d.setOne(ctx, apps[i])
		if drainAllWouldRepeat(err) {
			stopped = "stopped after " + sanitizeServerText(r.App)
		}
		if drainAllWritten(r.Status) && !tried {
			tried = true
			d.observe(ctx, &r, d.wait)
			if r.Delivery == drainAllDeliveryFailing {
				stopped = "stopped: delivery of " + sanitizeServerText(r.App) + " is failing"
			}
		}
		apps[i] = r
		_, _ = fmt.Fprintln(d.stderr, drainAllLine(r))
	}
	for i := range apps {
		if apps[i].Delivery == "" && drainAllWritten(apps[i].Status) {
			d.observe(ctx, &apps[i], 0)
		}
	}
}

func drainAllWritten(status string) bool {
	return status == drainAllAdded || status == drainAllReplaced || status == drainAllRenewed
}

// setOne reads again right before the write and refuses a drain that changed since the plan.
func (d drainAll) setOne(ctx context.Context, planned drainAllApp) (drainAllApp, error) {
	r, err := d.check(ctx, planned.App)
	if err != nil {
		return r, err
	}
	if r.Status == drainAllAlreadyThere || r.Status == drainAllSwitchedOff {
		return r, nil
	}
	if r.Status != planned.Status || r.prev != planned.prev {
		r.Status, r.Detail = drainAllRefused, "its drain changed since the plan, run again"
		return r, nil
	}
	// Every field is sent, so no old header or credential can follow a new address.
	fields := map[string]any{
		"type": d.want.Type, "target": d.want.Target, "enabled": true, "index": d.want.Index,
		"username": d.want.Username, "header_name": d.want.HeaderName, "header_value": "", "token": "",
	}
	if d.want.HeaderName != "" {
		fields["header_value"] = d.secret
	} else {
		fields["token"] = d.secret
	}
	r.wrote = time.Now()
	_, err = d.client.UpdateLogDrain(ctx, planned.App, fields)
	if err == nil {
		r.Status = drainAllDone[planned.Status]
		return r, nil
	}
	var apiErr *apiError
	if errors.As(err, &apiErr) && (apiErr.StatusCode < http.StatusInternalServerError || apiErr.StatusCode == http.StatusNotImplemented) {
		r.Status, r.Detail = drainAllRefused, d.scrub(apiErr.Message)
		return r, err
	}
	// The write may have landed. A credential cannot be read back, so a renewal stays unclear.
	after, readErr := d.check(ctx, planned.App)
	if planned.Status != drainAllToRenew && (after.Status == drainAllAlreadyThere || after.Status == drainAllToRenew) {
		r.Status, r.Detail = drainAllDone[planned.Status], "confirmed by reading again"
		return r, readErr
	}
	r.Status, r.Detail = drainAllUnclear, d.scrub("outcome unknown, check this app: "+err.Error())
	return r, readErr
}

// observe reports only news newer than before the write, read after the server has resynced its drains.
func (d drainAll) observe(ctx context.Context, r *drainAllApp, wait time.Duration) {
	deadline := time.Now().Add(wait)
	for {
		cur, err := d.client.GetLogDrain(ctx, r.App)
		if err != nil {
			r.Delivery = drainAllDeliveryNotRead
			return
		}
		r.Delivery = drainAllDeliveryNoData
		if now := cur.Delivery; now != nil && time.Since(r.wrote) >= drainAllSettle {
			var was apiclient.LogDrainDelivery
			if r.before != nil {
				was = *r.before
			}
			sent, failed := drainAllNewer(now.LastSuccessAt, was.LastSuccessAt), drainAllNewer(now.LastErrorAt, was.LastErrorAt)
			switch {
			case now.State == drainAllDeliveryFailing && failed:
				r.Delivery, r.DeliveryError = drainAllDeliveryFailing, d.scrub(now.LastError)
				r.Detail = strings.TrimPrefix(r.Detail+"; "+d.undo(*r), "; ")
				return
			case now.State == drainAllDeliveryOK && sent:
				r.Delivery = drainAllDeliveryOK
				return
			}
		}
		if !time.Now().Before(deadline) {
			return
		}
		time.Sleep(drainAllPollEvery)
	}
}

// undo says how to get away from a drain that does not deliver.
func (d drainAll) undo(r drainAllApp) string {
	switch r.Status {
	case drainAllAdded:
		return fmt.Sprintf("the drain stays, remove it with: %s apps log-drain clear %s", d.prog, sanitizeServerText(r.App))
	case drainAllReplaced:
		return "the new drain stays, to go back set the old address and credential again"
	}
	return "the new credential stays, to go back set the old credential again"
}

func drainAllNewer(now, was *time.Time) bool {
	return now != nil && (was == nil || now.After(*was))
}

func (d drainAll) rerun(prog string) string {
	parts := []string{prog, "apps log-drain set"}
	switch {
	case d.all:
		parts = append(parts, "--all")
	case d.project != "":
		parts = append(parts, "--project", d.project)
	default:
		for _, n := range d.apps {
			parts = append(parts, "--app", n)
		}
	}
	parts = append(parts, "--type", d.want.Type, "--target", "<url>")
	if d.want.Index != "" {
		parts = append(parts, "--index", d.want.Index)
	}
	if d.want.Username != "" {
		parts = append(parts, "--username", d.want.Username)
	}
	if d.want.HeaderName != "" {
		parts = append(parts, "--header-name", d.want.HeaderName, "--header-value-file", "<file>")
	}
	if d.want.Type == "splunk" || d.want.Type == "elasticsearch" {
		parts = append(parts, "--token-file", "<file>")
	}
	if d.replace {
		parts = append(parts, "--replace")
	}
	return sanitizeServerText(strings.Join(parts, " "))
}

func (s drainAllSettings) String() string {
	out := s.Type + " at " + s.Host
	if s.Index != "" {
		out += ", index " + s.Index
	}
	if s.Username != "" {
		out += ", user " + s.Username
	}
	if s.HeaderName != "" {
		out += ", header " + s.HeaderName
	}
	return out
}

func drainAllLine(r drainAllApp) string {
	line := sanitizeServerText(r.App) + ": " + r.Status
	if r.Old != nil && r.Status != drainAllAlreadyThere {
		line += " (was " + r.Old.String() + ")"
	}
	if r.Detail != "" {
		line += ": " + r.Detail
	}
	switch r.Delivery {
	case drainAllDeliveryOK:
		line += ", delivery ok"
	case drainAllDeliveryFailing:
		line += ", delivery failing: " + r.DeliveryError
	case drainAllDeliveryNoData:
		line += ", delivery: no data yet (not a failure, not proof)"
	case drainAllDeliveryNotRead:
		line += ", delivery state could not be read"
	}
	return line
}

func printDrainAll(w io.Writer, res drainAllResult) {
	_, _ = fmt.Fprintf(w, "logs of %d app(s) you can see go to %s\n", len(res.Apps), res.Destination.String())
	_, _ = fmt.Fprintln(w, "logs leave this server and can hold personal data")
	for _, r := range res.Apps {
		_, _ = fmt.Fprintln(w, drainAllLine(r))
	}
	if res.PreviewsLeftOut > 0 {
		_, _ = fmt.Fprintf(w, "%d preview app(s) left out\n", res.PreviewsLeftOut)
	}
	_, _ = fmt.Fprintf(w, "apps created later are not covered, run again: %s\n", res.Rerun)
}
