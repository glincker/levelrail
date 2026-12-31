package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/fixit"
	"github.com/jmespath/go-jmespath"
)

// Distinct exit codes so scripts and agents can branch on why a call failed without parsing stderr.
const (
	exitOK            = 0
	exitUsage         = 1  // unknown command, missing positional argument, bad flag syntax
	exitCheckFailed   = 1  // "control-plane-backups verify": the call worked but a check failed
	exitValidation    = 2  // well-formed flags/file, but the request they describe is invalid
	exitNetwork       = 3  // could not reach the API at all (connection refused, DNS, timeout)
	exitAPIError      = 4  // the API was reached and returned a non-2xx response
	exitDeployFailed  = 5  // "apps wait": every API call succeeded, but the deploy itself converged as a failure
	exitDeployTimeout = 6  // "apps wait": gave up before the deploy converged either way
	exitNotLive       = 7  // "go-live --wait": every call worked, but the domain is not live yet
	exitEnvConflict   = 8  // env apply: the env changed since it was read (HTTP 409 env_version_conflict), reload and retry
	exitSchemaDiffers = 9  // "databases diff --exit-code": the check worked and the schemas differ or could not be read in full
	exitUpdateAvail   = 10 // "update --check --exit-code": the check worked and a newer release exists
)

// errors.As unwraps wrapped errors, so classification survives any added context.
func exitCodeForError(err error) int {
	// tag: ec7062a6f072
	var dry *apiclient.DryRunError
	if errors.As(err, &dry) {
		return exitOK
	}
	var envConflict *apiclient.EnvVersionConflictError
	if errors.As(err, &envConflict) {
		return exitEnvConflict
	}
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		return exitAPIError
	}
	var valErr *validationError
	if errors.As(err, &valErr) {
		return exitValidation
	}
	var partial *cascadePartialError
	if errors.As(err, &partial) {
		return exitAPIError
	}
	return exitNetwork
}

// A usage mistake, not a network or API failure.
type validationError struct{ msg string }

func (e *validationError) Error() string { return e.msg }

func newValidationError(format string, args ...any) error {
	return &validationError{msg: fmt.Sprintf(format, args...)}
}

// writeJSONValue marshals v as indented JSON to out, the CLI's --json
// mode contract: this is the only thing written to stdout in that mode.
func writeJSONValue(out io.Writer, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("encode json output: %w", err)
	}
	_, err = fmt.Fprintln(out, string(escapeC1(data)))
	return err
}

// One unindented line per value, for live streams with no complete result set.
func writeJSONLine(out io.Writer, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode json line: %w", err)
	}
	_, err = fmt.Fprintln(out, string(escapeC1(data)))
	return err
}

// escapeC1 writes U+0080..U+009F as \u00XX: encoding/json passes them raw and terminals act on them.
// They only occur inside JSON strings, so the document stays equivalent.
func escapeC1(data []byte) []byte {
	// In UTF-8 these are 0xC2 followed by 0x80..0x9F.
	var out []byte
	last := 0
	for i := 0; i+1 < len(data); i++ {
		if data[i] != 0xC2 || data[i+1] < 0x80 || data[i+1] > 0x9F {
			continue
		}
		out = append(out, data[last:i]...)
		out = fmt.Appendf(out, `\u%04x`, data[i+1])
		i++
		last = i + 1
	}
	if last == 0 {
		return data
	}
	return append(out, data[last:]...)
}

// outputFormat is the resolved --output value.
type outputFormat string

const (
	outputTable outputFormat = "table"
	outputJSON  outputFormat = "json"
	outputText  outputFormat = "text"
	// outputNDJSON prints one compact JSON object per line so lists stream into jq and xargs.
	outputNDJSON outputFormat = "ndjson"
	// outputTemplatePrefix carries a Go text/template after the equals sign, set by --template.
	outputTemplatePrefix = "template="
)

// defaultOutput is the saved "output" setting, applied only when neither --output nor --json is given.
var defaultOutput string

// --json is shorthand for --output json; a contradicting pair is a usage error, not a silent pick.
func resolveOutputFormat(jsonOut bool, outputFlag string) (outputFormat, error) {
	switch outputFlag {
	case "":
		if jsonOut {
			return outputJSON, nil
		}
		if defaultOutput != "" {
			return outputFormat(defaultOutput), nil
		}
		return outputTable, nil
	case string(outputNDJSON):
		if jsonOut {
			return "", newValidationError("--json conflicts with --output %s, use one or the other", outputFlag)
		}
		return outputNDJSON, nil
	case string(outputJSON), string(outputTable), string(outputText), string(outputYAML), string(outputWide), string(outputName):
		if jsonOut && outputFlag != string(outputJSON) {
			return "", newValidationError("--json conflicts with --output %s, use one or the other", outputFlag)
		}
		return outputFormat(outputFlag), nil
	default:
		if isSpecFormat(outputFormat(outputFlag)) || strings.HasPrefix(outputFlag, outputTemplatePrefix) {
			if jsonOut {
				return "", newValidationError("--json conflicts with --output %s, use one or the other", outputFlag)
			}
			return outputFormat(outputFlag), nil
		}
		return "", newValidationError("invalid --output %q, want json, ndjson, yaml, table, wide, text, name, custom-columns=..., jsonpath=... or template=...", outputFlag)
	}
}

// Normalizes to generic JSON values so jmespath and the generic renderers see one shape.
func toGenericJSON(v any) (any, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encode value: %w", err)
	}
	var generic any
	if err := json.Unmarshal(data, &generic); err != nil {
		return nil, fmt.Errorf("decode value: %w", err)
	}
	return generic, nil
}

// applyQuery runs a JMESPath expression against v, AWS CLI's --query
// feature: lets a caller project or filter a response (e.g.
// "[?status=='running'].name") without piping through jq.
func applyQuery(query string, v any) (any, error) {
	if fields, ok := strings.CutPrefix(query, fieldsQueryPrefix); ok {
		generic, err := toGenericJSON(v)
		if err != nil {
			return nil, err
		}
		return pickFields(generic, strings.Split(fields, ",")), nil
	}
	generic, err := toGenericJSON(v)
	if err != nil {
		return nil, err
	}
	result, err := jmespath.Search(query, generic)
	if err != nil {
		return nil, newValidationError("--query %q: %s", query, err)
	}
	return result, nil
}

// The default table path stays on each command's own printer; --query and --output use the generic renderers.
func renderResult(stdout io.Writer, format outputFormat, query string, data any, renderTable func()) error {
	value := data
	switch {
	case query != "":
		projected, err := applyQuery(query, data)
		if err != nil {
			return err
		}
		value = projected
	case format == outputText, format == outputNDJSON, strings.HasPrefix(string(format), outputTemplatePrefix):
		generic, err := toGenericJSON(data)
		if err != nil {
			return err
		}
		value = generic
	}

	switch {
	case format == outputTable && query == "", format == outputWide && query == "":
		renderTable()
		return nil
	}
	switch format {
	case outputJSON, outputNDJSON, outputYAML:
		// Encoders escape control characters themselves.
	default:
		stdout = termWriter(stdout)
	}

	switch {
	case format == outputWide:
		return writeQueriedTable(stdout, value)
	case format == outputNDJSON:
		return writeNDJSON(stdout, value)
	case strings.HasPrefix(string(format), outputTemplatePrefix):
		return writeTemplate(stdout, strings.TrimPrefix(string(format), outputTemplatePrefix), value)
	case format == outputYAML:
		return writeYAMLValue(stdout, value)
	case format == outputName:
		return writeNameValue(stdout, value)
	case strings.HasPrefix(string(format), outputColumnsPrefix):
		return writeCustomColumns(stdout, strings.TrimPrefix(string(format), outputColumnsPrefix), value)
	case strings.HasPrefix(string(format), outputPathPrefix):
		return writeJSONPath(stdout, strings.TrimPrefix(string(format), outputPathPrefix), value)
	case format == outputTable:
		return writeQueriedTable(stdout, value)
	case format == outputText:
		return writeTextValue(stdout, value)
	default:
		return writeJSONValue(stdout, value)
	}
}

// Raw tab-separated rows for piping through awk or cut; no headers.
func writeTextValue(out io.Writer, v any) error {
	rows, ok := v.([]any)
	if !ok {
		rows = []any{v}
	}
	for _, row := range rows {
		var fields []string
		flattenText(row, &fields)
		if _, err := fmt.Fprintln(out, strings.Join(fields, "\t")); err != nil {
			return err
		}
	}
	return nil
}

// flattenText appends v's scalar leaves to out in depth-first order:
// object values by sorted key (for deterministic output), array elements
// in order, so a nested JSON value becomes one flat tab-separated row.
func flattenText(v any, out *[]string) {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			flattenText(t[k], out)
		}
	case []any:
		for _, item := range t {
			flattenText(item, out)
		}
	case nil:
		*out = append(*out, "None")
	default:
		*out = append(*out, scalarText(t))
	}
}

// Strings unquoted, and whole floats printed without a trailing .0.
func scalarText(v any) string {
	switch t := v.(type) {
	case nil:
		return "None"
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'g', -1, 64)
	case map[string]any, []any:
		var fields []string
		flattenText(t, &fields)
		return strings.Join(fields, ",")
	default:
		return fmt.Sprintf("%v", t)
	}
}

// Falls back to JSON for non-table shapes rather than guessing a layout.
func writeQueriedTable(out io.Writer, v any) error {
	rows, ok := v.([]any)
	if !ok || len(rows) == 0 {
		return writeJSONValue(out, v)
	}
	cols, ok := tableColumns(rows)
	if !ok {
		return writeJSONValue(out, v)
	}

	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	header := make([]string, len(cols))
	for i, c := range cols {
		header[i] = strings.ToUpper(c)
	}
	_, _ = fmt.Fprintln(tw, strings.Join(header, "\t"))
	for _, r := range rows {
		// tableColumns already verified every row is a map[string]any.
		obj, _ := r.(map[string]any)
		cells := make([]string, len(cols))
		for i, c := range cols {
			cells[i] = scalarText(obj[c])
		}
		_, _ = fmt.Fprintln(tw, strings.Join(cells, "\t"))
	}
	return tw.Flush()
}

// tableColumns returns rows' shared, sorted column names, or false if
// rows isn't a uniform list of objects (any element not a
// map[string]any, or with a different key count than the first).
func tableColumns(rows []any) ([]string, bool) {
	first, ok := rows[0].(map[string]any)
	if !ok {
		return nil, false
	}
	cols := make([]string, 0, len(first))
	for k := range first {
		cols = append(cols, k)
	}
	sort.Strings(cols)
	for _, r := range rows[1:] {
		obj, ok := r.(map[string]any)
		if !ok || len(obj) != len(cols) {
			return nil, false
		}
	}
	return cols, true
}

// printAppHuman prints one app resource in a human-readable, non-JSON
// form.
func printAppHuman(out io.Writer, a appResource) {
	_, _ = fmt.Fprintf(out, "name:     %s\n", a.Name)
	_, _ = fmt.Fprintf(out, "image:    %s\n", a.Image)
	_, _ = fmt.Fprintf(out, "port:     %d\n", a.Port)
	for _, w := range a.RequireRefWarnings {
		_, _ = fmt.Fprintf(out, "warning:  %s\n", w)
	}
	if a.HostPort != nil {
		_, _ = fmt.Fprintf(out, "host port: %d (pinned)\n", *a.HostPort)
	}
	if len(a.PublishedPorts) > 0 {
		_, _ = fmt.Fprintf(out, "published: %s\n", formatPublishedPorts(a.PublishedPorts))
	}
	if len(a.Domains) > 0 {
		_, _ = fmt.Fprintf(out, "domains:  %v\n", a.Domains)
	}
	if a.FallbackURL != "" {
		_, _ = fmt.Fprintf(out, "auto url: %s\n", a.FallbackURL)
	}
	if a.NodeID != "" {
		_, _ = fmt.Fprintf(out, "node:     %s\n", a.NodeID)
	}
	if a.Replicas > 1 {
		if distinctNodes(a.ReplicaNodes) > 1 {
			_, _ = fmt.Fprintf(out, "replicas: %d, spread over %d servers (%s)\n", a.Replicas, distinctNodes(a.ReplicaNodes), replicaNodeList(a.ReplicaNodes))
		} else {
			_, _ = fmt.Fprintf(out, "replicas: %d, all on the same server (extra replicas add capacity there, not protection if it goes down)\n", a.Replicas)
			if n := a.ReplicaSpread; n != nil {
				_, _ = fmt.Fprintf(out, "  why:    %s\n", n.Reason)
				if n.Fix != "" {
					_, _ = fmt.Fprintf(out, "  fix:    %s\n", n.Fix)
				}
			}
		}
	}
	if a.EnvDirty {
		_, _ = fmt.Fprintln(out, "env:      pending restart (env vars saved since the running container was last recreated)")
	}
	if a.Health != nil {
		printHealthHuman(out, a.Health)
	}
	if a.Hooks != nil {
		if a.Hooks.PreDeploy != "" {
			_, _ = fmt.Fprintf(out, "pre-deploy hook:  %s\n", a.Hooks.PreDeploy)
		}
		if a.Hooks.PostDeploy != "" {
			_, _ = fmt.Fprintf(out, "post-deploy hook: %s\n", a.Hooks.PostDeploy)
		}
	}
	if len(a.Command) > 0 {
		_, _ = fmt.Fprintf(out, "command:  %v\n", a.Command)
	}
	if a.PullPolicy != "" {
		_, _ = fmt.Fprintf(out, "pull policy: %s\n", a.PullPolicy)
	}
	if a.StrategyReason != "" {
		_, _ = fmt.Fprintf(out, "strategy: %s (set by the template: %s)\n", a.Strategy, a.StrategyReason)
	}
	if a.MemoryFromTemplate && a.Resources != nil {
		_, _ = fmt.Fprintf(out, "memory:   %s container limit (template default, set above its working-set recommendation for peaks)\n", formatRecommendedMemory(a.Resources.MemoryBytes))
	}
	for _, v := range a.Volumes {
		_, _ = fmt.Fprintf(out, "volume:   %s -> %s\n", v.Name, v.ContainerPath)
	}
	for _, m := range a.BindMounts {
		ro := ""
		if m.ReadOnly {
			ro = " (read-only)"
		}
		_, _ = fmt.Fprintf(out, "bind mount: %s -> %s%s\n", m.HostPath, m.ContainerPath, ro)
	}
}

// printAppsTable prints a compact, aligned table of apps: list output's
// human-readable form.
func printAppsTable(out io.Writer, apps []appResource) {
	if len(apps) == 0 {
		_, _ = fmt.Fprintln(out, emptyHint("apps", "apps create --help"))
		return
	}
	table := statusTable{header: []string{"NAME", "STATUS", "IMAGE", "PORT", "NODE", "ENV"}, col: 1}
	for _, a := range apps {
		port := fmt.Sprintf("%d", a.Port)
		if len(a.PublishedPorts) > 0 {
			port += " +" + formatPublishedPorts(a.PublishedPorts)
		}
		node := a.NodeID
		if node == "" {
			node = "(local)"
		}
		env := "-"
		if a.EnvDirty {
			env = "pending restart"
		}
		status, state := "-", markIdle
		if a.Status != nil && a.Status.Label != "" {
			status, state = a.Status.Label, variantMark(a.Status.Variant)
		}
		table.add(state, a.Name, status, a.Image, port, node, env)
	}
	table.write(out)
}

// printConditionsHuman prints an app's or database's current reconcile
// conditions ("apps status"/"databases status" output): current status,
// not a history log, matching what GetConditions itself returns.
func printConditionsHuman(out io.Writer, conditions []conditionResource) {
	if len(conditions) == 0 {
		_, _ = fmt.Fprintln(out, "no conditions reported yet")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "TYPE\tSTATUS\tREASON\tMESSAGE\tLAST TRANSITION")
	for _, c := range conditions {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", c.Type, c.Status, c.Reason, flattenCell(c.Message), c.LastTransitionTime.Format(time.RFC3339))
	}
	_ = tw.Flush()
}

// deployStatusWord reports rolling_out while an accepted deploy is not serving yet.
func deployStatusWord(a deployAttemptResource) string {
	if a.Status == "succeeded" && a.Outcome == apiclient.DeployOutcomeInProgress {
		return "rolling_out"
	}
	return a.Status
}

func deployStatusMark(status string) markState {
	switch status {
	case "succeeded":
		return markOK
	case "failed":
		return markFail
	case "rolling_out", "running", "building", "queued", "blocked":
		return markWarn
	}
	return markIdle
}

// envErrorWidth sets how many characters of an error the short deploy table keeps.
const (
	envErrorWidth     = "APP_CLI_ERROR_WIDTH"
	defaultErrorWidth = 60
)

// shortError keeps one line so a long build log cannot wrap the table.
func shortError(s string) string {
	width := defaultErrorWidth
	if v, ok := rawLookupEnv(envErrorWidth); ok {
		if n, err := strconv.Atoi(v); err == nil && n > 3 {
			width = n
		}
	}
	line, _, more := strings.Cut(strings.TrimSpace(s), "\n")
	r := []rune(strings.ReplaceAll(line, "\t", " "))
	if len(r) > width {
		return string(r[:width-3]) + "..."
	}
	if more {
		return string(r) + " ..."
	}
	return string(r)
}

// printDeployAttemptsShort is the default "apps deploys list" table; -o wide prints every column.
func printDeployAttemptsShort(out io.Writer, attempts []deployAttemptResource) {
	if len(attempts) == 0 {
		printDeployAttemptsHuman(out, attempts)
		return
	}
	table := statusTable{header: []string{"ID", "STATUS", "TRIGGER", "BRANCH", "AGE", "ERROR"}, col: 1}
	for _, a := range attempts {
		trigger := a.Trigger
		if trigger == "" {
			trigger = a.Source
		}
		status := deployStatusWord(a)
		table.add(deployStatusMark(status), a.ID, status, dashIfEmpty(trigger), dashIfEmpty(a.Branch), humanAge(time.Since(a.StartedAt)), shortError(attemptErrorText(a)))
	}
	table.write(out)
}

// printDeployAttemptsHuman prints every column, for "apps deploys list -o wide".
func printDeployAttemptsHuman(out io.Writer, attempts []deployAttemptResource) {
	if len(attempts) == 0 {
		_, _ = fmt.Fprintln(out, "no deploy attempts recorded yet")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tIMAGE\tDIGEST\tSOURCE\tSTATUS\tROLLOUT\tREASON\tFRAMEWORK\tSTARTED\tFINISHED\tTRIGGER\tBRANCH\tAUTHOR\tERROR")
	for _, a := range attempts {
		finished := "-"
		if a.FinishedAt != nil {
			finished = a.FinishedAt.Format(time.RFC3339)
		}
		framework := a.DetectedFramework
		if framework == "" {
			framework = "-"
		}
		reason := a.Reason
		if a.WaitReason != "" {
			reason = a.WaitReason
		}
		status := deployStatusWord(a)
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			a.ID, unpinnedImage(a.Image), shortDigest(a.ImageDigest, a.DigestReason), a.Source, status, dashIfEmpty(a.RolloutState), dashIfEmpty(reason), framework, a.StartedAt.Format(time.RFC3339), finished, dashIfEmpty(a.Trigger), dashIfEmpty(a.Branch), dashIfEmpty(a.Author), attemptErrorText(a))
	}
	_ = tw.Flush()
}

// printDiagnosisHuman prints "apps diagnose" output.
func printDiagnosisHuman(out io.Writer, d diagnosisResource) {
	_, _ = fmt.Fprintf(out, "confidence:  %s\n", d.Confidence)
	if d.DeployAttemptID != "" {
		_, _ = fmt.Fprintf(out, "deploy id:   %s\n", d.DeployAttemptID)
	}
	_, _ = fmt.Fprintf(out, "\n%s\n", d.Explanation)
	_, _ = fmt.Fprintf(out, "\nsuggested next step:\n  %s\n", d.Suggestion)
	if len(d.MatchedSignals) > 0 {
		_, _ = fmt.Fprintln(out, "\nmatched signals:")
		for _, s := range d.MatchedSignals {
			_, _ = fmt.Fprintf(out, "  [%s] %s\n", s.Source, s.Excerpt)
		}
	}
	printDiagnosisCauses(out, d)
	// An "unknown" failure beside a typed cause only contradicts it.
	if d.Failure != nil && (d.Failure.Code != "unknown" || len(d.Causes) == 0) {
		_, _ = fmt.Fprintln(out)
		printDeployFailure(out, d.Failure)
	}
	if d.RecentChanges != nil {
		_, _ = fmt.Fprintln(out)
		printRecentChanges(out, d.RecentChanges, "")
	}
}

// printResourceRecommendationHuman prints "apps resource-recommendation"
// and "databases resource-recommendation" output; label distinguishes the
// two ("app" or "database") since the wire type itself is shared.
func printResourceRecommendationHuman(out io.Writer, label string, r resourceRecommendationResource) {
	_, _ = fmt.Fprintf(out, "%s:      %s\n", label, r.ServiceName)
	lookback := r.LookbackLabel
	if lookback == "" {
		lookback = r.LookbackWindow
	}
	_, _ = fmt.Fprintf(out, "lookback: %s\n", lookback)
	if r.EstimatedMonthlySavingUSD > 0 {
		_, _ = fmt.Fprintf(out, "estimated saving: about $%.2f/month (%s reference rates)\n", r.EstimatedMonthlySavingUSD, r.SavingProvider)
	}
	if r.OOMDetectedAt != "" {
		_, _ = fmt.Fprintf(out, "\nOOM signal: killed on %s\n  %s\n", r.OOMDetectedAt, r.OOMExcerpt)
	}
	_, _ = fmt.Fprintln(out, "\nmemory:")
	printDimensionRecommendationHuman(out, r.Memory, formatRecommendationBytes)
	_, _ = fmt.Fprintln(out, "\ncpu:")
	printDimensionRecommendationHuman(out, r.CPU, formatRecommendationNanoCPUs)
}

func printDimensionRecommendationHuman(out io.Writer, d dimensionRecommendationResource, format func(int64) string) {
	_, _ = fmt.Fprintf(out, "  current limit:    %s\n", format(d.CurrentLimit))
	_, _ = fmt.Fprintf(out, "  samples:          %d (confidence: %s)\n", d.SampleCount, d.Confidence)
	if d.SampleCount > 0 {
		_, _ = fmt.Fprintf(out, "  p95 / p99 usage:  %s / %s\n", format(int64(d.P95Usage)), format(int64(d.P99Usage)))
	}
	if d.Action != "" {
		_, _ = fmt.Fprintf(out, "  suggested action: %s to roughly %s\n", d.Action, format(d.SuggestedLimit))
	}
	_, _ = fmt.Fprintf(out, "  reason:           %s\n", d.Reason)
}

func formatRecommendationBytes(bytes int64) string {
	if bytes <= 0 {
		return "not set"
	}
	return fmt.Sprintf("%d MiB", bytes/1_048_576)
}

func formatRecommendationNanoCPUs(nanoCPUs int64) string {
	if nanoCPUs <= 0 {
		return "not set"
	}
	return fmt.Sprintf("%.2f cores", float64(nanoCPUs)/1e9)
}

// Empty or unparseable timestamps render as '-'.
func formatSecretAge(iso string) string {
	if iso == "" {
		return "-"
	}
	then, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return "-"
	}

	d := time.Since(then)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return pluralize(int(d/time.Minute), "minute") + " ago"
	case d < 24*time.Hour:
		return pluralize(int(d/time.Hour), "hour") + " ago"
	case d < 30*24*time.Hour:
		return pluralize(int(d/(24*time.Hour)), "day") + " ago"
	case d < 365*24*time.Hour:
		return pluralize(int(d/(30*24*time.Hour)), "month") + " ago"
	default:
		return pluralize(int(d/(365*24*time.Hour)), "year") + " ago"
	}
}

// pluralize formats n and unit as "1 day" or "3 days".
func pluralize(n int, unit string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, unit)
	}
	return fmt.Sprintf("%d %ss", n, unit)
}

// printAppNetworkHuman prints "apps network" output: the live traffic
// path, container's declared port plus whatever host port Docker
// currently has bound.
func printAppNetworkHuman(out io.Writer, n networkResource) {
	_, _ = fmt.Fprintf(out, "container port:  %d\n", n.ContainerPort)
	if n.Running && n.HostPort > 0 {
		_, _ = fmt.Fprintf(out, "host port:       %d\n", n.HostPort)
	} else {
		_, _ = fmt.Fprintln(out, "host port:       (not running)")
	}
	_, _ = fmt.Fprintf(out, "running:         %t\n", n.Running)
	switch {
	case n.FallbackURL != "":
		_, _ = fmt.Fprintf(out, "fallback url:    %s\n", n.FallbackURL)
	case !n.FallbackEnabled:
		_, _ = fmt.Fprintln(out, "fallback url:    (automatic hostnames are off: settings ingress set --fallback-domains)")
	case n.PublicHost == "":
		_, _ = fmt.Fprintln(out, "fallback url:    (no public IP known: set APP_PUBLIC_HOST on the server)")
	}
}

// Oldest first, as the store returns them.
func printLogEntriesHuman(out io.Writer, entries []logEntryResource) {
	if len(entries) == 0 {
		_, _ = fmt.Fprintln(out, "no log entries in range")
		return
	}
	for _, e := range entries {
		source := e.Stream
		if e.Process != "" {
			source += " [" + e.Process + "]"
		}
		if e.Count > 1 {
			_, _ = fmt.Fprintf(out, "%s %s %s (x%d until %s)\n", e.Timestamp.Format(time.RFC3339), source, e.Message, e.Count, e.Last.Format(time.RFC3339))
			continue
		}
		_, _ = fmt.Fprintf(out, "%s %s %s\n", e.Timestamp.Format(time.RFC3339), source, e.Message)
	}
}

// Rows are oldest first, the order telemetry.Aggregate returns them.
func printMetricPointsHuman(out io.Writer, metric string, points []metricPointResource) {
	_, _ = fmt.Fprintf(out, "metric: %s\n", metric)
	if len(points) == 0 {
		_, _ = fmt.Fprintln(out, "no data points in range")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "TIMESTAMP\tVALUE\tCOUNT")
	for _, p := range points {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\n", p.Timestamp.Format(time.RFC3339), strconv.FormatFloat(p.Value, 'g', -1, 64), p.Count)
	}
	_ = tw.Flush()
}

// Long queries are truncated here; --output json or --query returns the full text.
func printSlowQueryEntriesHuman(out io.Writer, entries []slowQueryEntryResource, total int) {
	if len(entries) == 0 {
		_, _ = fmt.Fprintln(out, "no slow query entries in range")
		return
	}
	_, _ = fmt.Fprintf(out, "showing %d of %d\n", len(entries), total)
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "TIMESTAMP\tDURATION_MS\tROWS_EXAMINED\tQUERY")
	for _, e := range entries {
		// A multi-line statement would break the table row.
		query := strings.Join(strings.Fields(e.Query), " ")
		const maxQueryLen = 80
		if len(query) > maxQueryLen {
			query = query[:maxQueryLen] + "..."
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%s\n", e.Timestamp.Format(time.RFC3339), strconv.FormatFloat(e.DurationMs, 'f', -1, 64), e.RowsExamined, query)
	}
	_ = tw.Flush()
}

// printAppHookRunsHuman prints "apps hook-runs" output: each configured
// hook's most recent outcome, including its output, or a plain "never
// run" line when a hook type has no recorded run yet.
func printAppHookRunsHuman(out io.Writer, r appHookRunsResource) {
	printOneHookRun := func(label string, run *hookRunResource) {
		if run == nil {
			_, _ = fmt.Fprintf(out, "%s: never run\n", label)
			return
		}
		status := "success"
		if !run.Success {
			status = "failed"
		}
		_, _ = fmt.Fprintf(out, "%s: %s (exit %d, %s)\n", label, status, run.ExitCode, run.RanAt.Format(time.RFC3339))
		_, _ = fmt.Fprintf(out, "  command: %s\n", run.Command)
		if run.Output != "" {
			_, _ = fmt.Fprintf(out, "  output:\n%s\n", indentLines(safeLogText(run.Output), "    "))
		}
	}
	printOneHookRun("pre-deploy", r.PreDeploy)
	printOneHookRun("post-deploy", r.PostDeploy)
}

// indentLines prefixes every line of s with prefix, for
// printAppHookRunsHuman's own multi-line hook output block.
func indentLines(s, prefix string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i, line := range lines {
		lines[i] = prefix + line
	}
	return strings.Join(lines, "\n")
}

// printAppGroupHuman prints "apps group" output: name's sibling services
// under the same app, plus the group's own rollup status.
func printAppGroupHuman(out io.Writer, g appGroupResource) {
	if g.AppID != "" {
		_, _ = fmt.Fprintf(out, "app_id:  %s\n", g.AppID)
	}
	_, _ = fmt.Fprintf(out, "status:  %s\n", g.Status.Label)
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tIMAGE\tPORT")
	for _, s := range g.Services {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\n", s.Name, s.Image, s.Port)
	}
	_ = tw.Flush()
}

// printDeploySpecResultHuman prints "apps deploy-spec" output: one line
// per service key's own outcome, error inline when that key's build or
// deploy failed.
func printDeploySpecResultHuman(out io.Writer, r deploySpecResult) {
	_, _ = fmt.Fprintf(out, "app_id: %s\n", r.AppID)
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "SERVICE\tIMAGE\tERROR")
	for _, s := range r.Services {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", s.ServiceKey, s.Image, s.Error)
	}
	_ = tw.Flush()
	if !r.AllSucceeded {
		_, _ = fmt.Fprintln(out, "one or more services failed, see the ERROR column above")
	}
}

// printDatabaseHuman prints one database resource in a human-readable,
// non-JSON form ("databases get" output).
func printDatabaseHuman(out io.Writer, d databaseResource) {
	_, _ = fmt.Fprintf(out, "name:     %s\n", d.Name)
	_, _ = fmt.Fprintf(out, "engine:   %s\n", d.Engine)
	_, _ = fmt.Fprintf(out, "version:  %s\n", d.Version)
	if d.NodeID != "" {
		_, _ = fmt.Fprintf(out, "node:     %s\n", d.NodeID)
	}
	printDatabaseState(out, d)
	tls := "no"
	if d.TLSEnabled {
		tls = "yes"
	}
	_, _ = fmt.Fprintf(out, "tls:      %s\n", tls)
	if d.Resources != nil {
		if d.Resources.MemoryBytes > 0 {
			_, _ = fmt.Fprintf(out, "memory:   %d bytes\n", d.Resources.MemoryBytes)
		}
		if d.Resources.NanoCPUs > 0 {
			_, _ = fmt.Fprintf(out, "cpu:      %.2f cores\n", float64(d.Resources.NanoCPUs)/1e9)
		}
	}
	if d.PubliclyAccessible {
		_, _ = fmt.Fprintf(out, "public:   yes (port %d)\n", d.PublicPort)
	}
	if d.BackupSchedule != "" {
		_, _ = fmt.Fprintf(out, "backup:   %s (target %s)\n", d.BackupSchedule, d.BackupTargetID)
	}
	if d.BackupSkipReason != "" {
		_, _ = fmt.Fprintf(out, "skipped:  %s: %s\n", d.BackupSkippedAt, d.BackupSkipReason)
	}
	printDatabaseProvision(out, d)
}

// printDatabaseState leaves failed and pending to printDatabaseProvision.
func printDatabaseState(out io.Writer, d databaseResource) {
	state := databaseListState(d)
	if state == "-" || d.ProvisionState == "failed" || d.ProvisionState == "pending" {
		return
	}
	_, _ = fmt.Fprintf(out, "state:    %s\n", state)
	if state == "stopped" {
		_, _ = fmt.Fprintf(out, "start:    %s\n", nextCommand(normalizeProg(os.Args[0]), "databases", "start", d.Name))
	}
}

// printDatabaseProvision says why a database never finished provisioning and what to do about it.
func printDatabaseProvision(out io.Writer, d databaseResource) {
	if d.ProvisionState != "failed" && d.ProvisionState != "pending" {
		return
	}
	_, _ = fmt.Fprintf(out, "state:    %s\n", d.ProvisionState)
	if d.ProvisionReason != "" {
		_, _ = fmt.Fprintf(out, "reason:   %s\n", d.ProvisionReason)
	}
	if d.ProvisionState != "failed" {
		return
	}
	prog := normalizeProg(os.Args[0])
	_, _ = fmt.Fprintf(out, "retry:    %s\n", nextCommand(prog, "databases", "provision-retry", d.Name))
	_, _ = fmt.Fprintf(out, "discard:  %s\n", nextCommand(prog, "databases", "provision-discard", d.Name))
}

// printDatabasesTable prints a compact, aligned table of databases
// ("databases list" output), the same shape printAppsTable uses for apps.
func printDatabasesTable(out io.Writer, dbs []databaseResource) {
	if len(dbs) == 0 {
		_, _ = fmt.Fprintln(out, emptyHint("databases", "databases create --help"))
		return
	}
	table := statusTable{header: []string{"NAME", "ENGINE", "VERSION", "STATE", "NODE", "TLS", "BACKUPS"}, col: 3}
	for _, d := range dbs {
		node := d.NodeID
		if node == "" {
			node = "(local)"
		}
		tls := "no"
		if d.TLSEnabled {
			tls = "yes"
		}
		backups := d.BackupSchedule
		if backups == "" {
			backups = "off"
		}
		table.add(databaseStateMark(d), d.Name, d.Engine, d.Version, databaseListState(d), node, tls, backups)
	}
	table.write(out)
	for _, d := range dbs {
		if d.ProvisionState == "failed" {
			_, _ = fmt.Fprintf(out, "%s: %s\n", d.Name, nextCommand(normalizeProg(os.Args[0]), "databases", "provision-retry", d.Name))
		}
	}
}

// databaseState puts why a database is not running ahead of the health rollup.
func databaseListState(d databaseResource) string {
	switch {
	case d.ProvisionState == "failed" || d.ProvisionState == "pending":
		return d.ProvisionState
	case d.Sleeping:
		return "sleeping"
	case d.Suspended:
		return "stopped"
	case d.Status != nil && d.Status.Label != "":
		return d.Status.Label
	}
	return "-"
}

// attemptErrorText prefers the classified failure cause over the raw error, which can be gRPC text.
func attemptErrorText(a deployAttemptResource) string {
	if a.Failure != nil && a.Failure.Cause != "" {
		return a.Failure.Cause
	}
	return a.Error
}

// engineLabel names the engine for the status line; unknown keeps the old wording.
func engineLabel(kind string) string {
	switch kind {
	case "", "docker", "unknown":
		return "docker"
	}
	return kind
}

// Docker is printed first: it is the one prerequisite everything else depends on.
func printSystemStatusHuman(out io.Writer, s systemStatusResource) {
	label := engineLabel(s.EngineKind) + ":"
	if s.DockerConnected {
		_, _ = fmt.Fprintf(out, "%-20s connected\n", label)
	} else if s.DockerError != "" {
		_, _ = fmt.Fprintf(out, "%-20s UNREACHABLE (%s)\n", label, s.DockerError)
	} else {
		_, _ = fmt.Fprintln(out, "docker:              unknown (no Docker reachability check configured)")
	}
	_, _ = fmt.Fprintf(out, "secrets configured:  %t\n", s.SecretsConfigured)
	_, _ = fmt.Fprintf(out, "telemetry configured: %t\n", s.TelemetryConfigured)
	_, _ = fmt.Fprintf(out, "alerts configured:   %t\n", s.AlertsConfigured)
	if s.DataDirTotalBytes > 0 {
		_, _ = fmt.Fprintf(out, "data dir:            %d free of %d bytes\n", s.DataDirFreeBytes, s.DataDirTotalBytes)
	}
}

// printSystemDoctorHuman prints "doctor" output: one row per check, marked and painted on a terminal.
func printSystemDoctorHuman(out io.Writer, prog string, d systemDoctorResource) {
	table := statusTable{header: []string{"STATUS", "CHECK", "MESSAGE"}, col: 0}
	for _, c := range d.Checks {
		table.add(doctorStatusMark(c.Status), doctorStatusLabel(c.Status), c.Name, c.Message)
	}
	table.write(out)

	printSystemDoctorFixes(out, d.Checks)
	printSystemDoctorNext(out, prog, d.Checks)

	if d.Silenced > 0 {
		_, _ = fmt.Fprintf(out, "\nSilenced: %d (see status silences)\n", d.Silenced)
	}
	warnings := 0
	for _, c := range d.Checks {
		if c.Status == "warn" {
			warnings++
		}
	}
	switch {
	case d.OK && warnings == 1:
		_, _ = fmt.Fprintln(out, "\nNo checks failed, 1 warning. See above.")
	case d.OK && warnings > 1:
		_, _ = fmt.Fprintf(out, "\nNo checks failed, %d warnings. See above.\n", warnings)
	case d.OK:
		_, _ = fmt.Fprintln(out, "\nAll checks passed.")
	default:
		_, _ = fmt.Fprintln(out, "\nOne or more checks failed. See above.")
		if next := firstDoctorFixCommand(prog, d.Checks); next != "" {
			style, _ := outputStyler(out)
			_, _ = fmt.Fprintln(out, style.Hint("next: "+next))
		}
	}
}

func doctorStatusMark(status string) markState {
	switch status {
	case "ok":
		return markOK
	case "warn":
		return markWarn
	case "fail":
		return markFail
	}
	return markIdle
}

// firstDoctorFixCommand is the one command to run for the first failing check that has one.
func firstDoctorFixCommand(prog string, checks []doctorCheckResource) string {
	for _, c := range checks {
		if c.Status != "fail" {
			continue
		}
		if c.FixKind == "auto" {
			return prog + " doctor --fix --apply"
		}
		if c.Code == "disk_space" {
			return prog + " cleanup list"
		}
		if _, ok := fixit.Explain(c.Code); ok {
			return prog + " doctor explain " + c.Code
		}
	}
	return ""
}

// Headless operators have no dashboard, so fixes print here too.
func printSystemDoctorFixes(out io.Writer, checks []doctorCheckResource) {
	var printedHeader bool
	for _, c := range checks {
		if c.Fix == "" && c.FixKind != "auto" {
			continue
		}
		if !printedHeader {
			_, _ = fmt.Fprintln(out, "\nFixes:")
			printedHeader = true
		}
		_, _ = fmt.Fprintf(out, "  %s:\n", c.Name)
		if c.Evidence != "" {
			_, _ = fmt.Fprintf(out, "    evidence: %s\n", c.Evidence)
		}
		if c.FixKind == "auto" {
			how := "doctor --fix --apply"
			if c.FixID == "disk.reclaim" || c.FixID == "docker.orphans.prune" {
				how = "fixes apply " + c.FixID + " (it deletes data)"
			}
			_, _ = fmt.Fprintf(out, "    automatic fix available (%s), apply with: %s\n", c.FixID, how)
		}
		if c.Fix != "" {
			for _, line := range strings.Split(c.Fix, "\n") {
				_, _ = fmt.Fprintf(out, "    %s\n", line)
			}
		}
	}
}

// printSystemDoctorNext names a command for every failing check that has no fix of its own.
func printSystemDoctorNext(out io.Writer, prog string, checks []doctorCheckResource) {
	var printedHeader bool
	for _, c := range checks {
		if (c.Status != "fail" && c.Status != "warn") || c.Code == "" || c.Fix != "" || c.FixKind == "auto" {
			continue
		}
		next := prog + " cleanup list"
		if c.Code != "disk_space" {
			if _, ok := fixit.Explain(c.Code); !ok {
				continue
			}
			next = prog + " doctor explain " + c.Code
		}
		if !printedHeader {
			_, _ = fmt.Fprintln(out, "\nNext:")
			printedHeader = true
		}
		_, _ = fmt.Fprintf(out, "  %s: %s\n", c.Name, next)
	}
}

// doctorStatusLabel upper-cases a check's status for the human table,
// the same emphasis-through-caps convention printSystemStatusHuman's
// own "UNREACHABLE" already uses in place of color.
func doctorStatusLabel(status string) string {
	switch status {
	case "ok":
		return "OK"
	case "warn":
		return "WARN"
	case "fail":
		return "FAIL"
	default:
		return "UNKNOWN"
	}
}

// printUpdatesHuman prints "version" output.
func printUpdatesHuman(out io.Writer, u updatesResource) {
	_, _ = fmt.Fprintf(out, "running version:    %s\n", u.CurrentVersion)
	if u.LatestVersion == nil {
		_, _ = fmt.Fprintln(out, "latest release:      none published yet")
		return
	}
	_, _ = fmt.Fprintf(out, "latest release:      %s\n", *u.LatestVersion)
	if u.UpdateAvailable {
		_, _ = fmt.Fprintln(out, "update available:   yes")
		if u.ReleaseURL != nil {
			label := "release url:          %s\n"
			if u.ReleaseKind == "edge_image" {
				label = "commit url:           %s\n"
			}
			_, _ = fmt.Fprintf(out, label, *u.ReleaseURL)
		}
		if u.Image != nil {
			_, _ = fmt.Fprintf(out, "container image:      %s\n", *u.Image)
		}
	} else {
		_, _ = fmt.Fprintln(out, "update available:   no, up to date")
	}
}

// printChangelogHuman prints "changelog" output.
func printChangelogHuman(out io.Writer, c changelogResource) {
	_, _ = fmt.Fprintf(out, "running version: %s\n\n", c.CurrentVersion)
	if len(c.Entries) == 0 {
		_, _ = fmt.Fprintln(out, "no changelog entries available")
		return
	}
	for _, e := range c.Entries {
		_, _ = fmt.Fprintf(out, "%s (%s)\n", e.Version, e.Date)
		for _, b := range e.Bullets {
			_, _ = fmt.Fprintf(out, "  - %s\n", b)
		}
		_, _ = fmt.Fprintln(out)
	}
}

// printNodeHuman prints one node resource in a human-readable, non-JSON
// form ("nodes get" output).
func printNodeHuman(out io.Writer, prog string, n nodeResource) {
	_, _ = fmt.Fprintf(out, "id:                      %s\n", n.ID)
	_, _ = fmt.Fprintf(out, "name:                    %s\n", n.Name)
	if n.Address != "" {
		_, _ = fmt.Fprintf(out, "address:                 %s\n", n.Address)
	}
	_, _ = fmt.Fprintf(out, "status:                  %s\n", n.Status)
	printLifecycleHuman(out, "state:                   ", n.Lifecycle)
	if n.IsLocal {
		_, _ = fmt.Fprintf(out, "local:                   true (disk/memory host metrics are real for this node)\n")
	}
	if n.CertFingerprint != "" {
		_, _ = fmt.Fprintf(out, "cert fingerprint:        %s\n", n.CertFingerprint)
	}
	if n.JoinedAt != nil {
		_, _ = fmt.Fprintf(out, "joined at:               %s\n", n.JoinedAt.Format(time.RFC3339))
	}
	if n.LastSeenAt != nil {
		_, _ = fmt.Fprintf(out, "last seen at:            %s\n", n.LastSeenAt.Format(time.RFC3339))
	}
	_, _ = fmt.Fprintf(out, "schedulable:             %t\n", n.Schedulable)
	_, _ = fmt.Fprintf(out, "accepts app workloads:   %t\n", n.AcceptsAppWorkloads)
	_, _ = fmt.Fprintf(out, "accepts build workloads: %t\n", n.AcceptsBuildWorkloads)
	_, _ = fmt.Fprintf(out, "created at:              %s\n", n.CreatedAt.Format(time.RFC3339))
	printNodeCertHuman(out, n)
	printNodeRuntimeHuman(out, n.Agent)
	if len(n.Labels) > 0 {
		keys := make([]string, 0, len(n.Labels))
		for k := range n.Labels {
			keys = append(keys, k+"="+n.Labels[k])
		}
		sort.Strings(keys)
		_, _ = fmt.Fprintf(out, "labels:                  %s\n", strings.Join(keys, ", "))
	}
	if len(n.Taints) > 0 {
		parts := make([]string, len(n.Taints))
		for i, t := range n.Taints {
			parts[i] = formatTaint(t)
		}
		_, _ = fmt.Fprintf(out, "taints:                  %s\n", strings.Join(parts, ", "))
	}
	_, _ = fmt.Fprintf(out, "apps:                    %s\n", listOrNone(n.PlacedApps))
	_, _ = fmt.Fprintf(out, "databases:               %s\n", listOrNone(n.PlacedDatabases))
	if n.AlertStatus != nil {
		_, _ = fmt.Fprintf(out, "alert status:\n")
		_, _ = fmt.Fprintf(out, "  patch status:          %s\n", n.AlertStatus.PatchStatus)
		_, _ = fmt.Fprintf(out, "  node disk space:       %s\n", n.AlertStatus.NodeDiskSpace)
		_, _ = fmt.Fprintf(out, "  node resource usage:   %s\n", n.AlertStatus.NodeResourceUsage)
	}
	printNodeGPUHuman(out, n.GPU)
	if hint := nodeStatusHint(prog, n); hint != "" {
		_, _ = fmt.Fprintf(out, "next:                    %s\n", hint)
	}
}

// printNodesTable prints a compact, aligned table of nodes ("nodes list"
// output), the same shape printAppsTable/printDatabasesTable use.
func printNodesTable(out io.Writer, prog string, nodes []nodeResource) {
	if len(nodes) == 0 {
		_, _ = fmt.Fprintln(out, emptyHint("nodes", "nodes join-token --help"))
		return
	}
	table := statusTable{header: []string{"ID", "NAME", "ADDRESS", "STATUS", "STATE", "SCHEDULABLE", "GPU", "CERT", "AGENT", "CREATED"}, col: 3}
	for _, n := range nodes {
		table.add(nodeStatusMark(n.Status), n.ID, n.Name, n.Address, nodeStatusColumn(n), lifecycleLabel(n.Lifecycle), strconv.FormatBool(n.Schedulable), nodeGPUColumn(n.GPU), nodeCertColumn(n.Cert), nodeAgentColumn(n.Agent), n.CreatedAt.Format(time.RFC3339))
	}
	table.write(out)
	for _, n := range nodes {
		if hint := nodeStatusHint(prog, n); hint != "" {
			_, _ = fmt.Fprintf(out, "%s: %s\n", n.Name, hint)
		}
	}
}

// nodeReasonEnrolledNeverConnected mirrors internal/api's status reason code.
const nodeReasonEnrolledNeverConnected = "enrolled_never_connected"

// nodeStatusColumn appends the reason to the status when one is set.
func nodeStatusColumn(n nodeResource) string {
	if n.StatusReason == nodeReasonEnrolledNeverConnected {
		return n.Status + " (never connected)"
	}
	return n.Status
}

// nodeStatusHint is the next action for a node with a status reason or an unfinished delete.
func nodeStatusHint(prog string, n nodeResource) string {
	if n.StatusReason == nodeReasonEnrolledNeverConnected {
		return "enrolled but its agent never connected (the join token is already used). Run `" + prog + " nodes reenroll-token " + n.ID + "` for a new join command, or `" + prog + " nodes delete " + n.ID + "` to free the name; check the agent logs on the host."
	}
	return lifecycleHint(prog, n.Lifecycle)
}

// formatPublishedPorts renders host ports the way operators write them,
// "53/udp, 8080/tcp", an empty protocol reading as tcp.
func formatPublishedPorts(ports []publishedPort) string {
	parts := make([]string, 0, len(ports))
	for _, p := range ports {
		proto := p.Protocol
		if proto == "" {
			proto = "tcp"
		}
		parts = append(parts, fmt.Sprintf("%d/%s", p.HostPort, proto))
	}
	return strings.Join(parts, ", ")
}

// fieldsQueryPrefix marks a query that came from --json name,status rather than JMESPath.
const fieldsQueryPrefix = "fields:"

// pickFields keeps only the named top-level keys of an object, or of each object in a list.
func pickFields(v any, fields []string) any {
	switch t := v.(type) {
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = pickFields(e, fields)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(fields))
		for _, f := range fields {
			out[f] = t[f]
		}
		return out
	default:
		return v
	}
}

// expandTemplateFlag rewrites --template X into --output template=X so every verb gets it for free.
func expandTemplateFlag(args []string) []string {
	// Verbs such as init and deploy link own a --template flag, so only read-style verbs get the rewrite.
	if !hasReadVerb(args) {
		return args
	}
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return append(out, args[i:]...)
		}
		if a == "--template" && i+1 < len(args) {
			out = append(out, "--output", outputTemplatePrefix+args[i+1])
			i++
			continue
		}
		if v, ok := strings.CutPrefix(a, "--template="); ok {
			out = append(out, "--output="+outputTemplatePrefix+v)
			continue
		}
		out = append(out, a)
	}
	return out
}

func hasReadVerb(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		switch a {
		case "list", "ls", "ps", "get", "get-contexts":
			return true
		}
	}
	return false
}

func distinctNodes(nodes []string) int {
	seen := map[string]bool{}
	for _, n := range nodes {
		seen[n] = true
	}
	return len(seen)
}

// replicaNodeList names each node once with its replica count, the control plane node as "local".
func replicaNodeList(nodes []string) string {
	count := map[string]int{}
	var order []string
	for _, n := range nodes {
		if count[n] == 0 {
			order = append(order, n)
		}
		count[n]++
	}
	parts := make([]string, 0, len(order))
	for _, n := range order {
		name := n
		if name == "" {
			name = "local"
		}
		parts = append(parts, fmt.Sprintf("%s x%d", name, count[n]))
	}
	return strings.Join(parts, ", ")
}
