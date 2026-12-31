// Package failure classifies a failed, held or unhealthy deploy into one
// structured object shared by the API, CLI and MCP surfaces.
package failure

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/kit/untrusted"
)

// Env vars that bound the log excerpt.
const (
	EnvExcerptLines = "APP_FAILURE_EXCERPT_LINES"
	EnvExcerptBytes = "APP_FAILURE_EXCERPT_BYTES"

	defaultExcerptLines = 20
	defaultExcerptBytes = 4000
	excerptTrailing     = 4
)

// Failure is the structured description of why a deploy did not succeed.
type Failure struct {
	Code         string    `json:"code"`
	Cause        string    `json:"cause"`
	FailingStep  string    `json:"failing_step,omitempty"`
	LogExcerpt   string    `json:"log_excerpt,omitempty"`
	SuggestedFix string    `json:"suggested_fix"`
	DocsURL      string    `json:"docs_url"`
	Retryable    bool      `json:"retryable"`
	AlsoMatched  []string  `json:"also_matched,omitempty"`
	Fixes        []Fix     `json:"fixes,omitempty"`
	DeployID     string    `json:"deploy_id"`
	App          string    `json:"app"`
	At           time.Time `json:"at"`
}

// Fix is a typed build-log suggestion: Kind says whether the control plane or the operator acts, Target names where a guided fix lives.
type Fix struct {
	Code   string `json:"code"`
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`
	Hint   string `json:"hint"`
	Match  string `json:"match"`
}

// Condition is one failing reconcile condition.
type Condition struct {
	Reason  string
	Message string
}

// Input is everything Classify reads. Only Status is required.
type Input struct {
	App         string
	DeployID    string
	Status      string
	Reason      string
	Error       string
	FailingStep string
	Condition   *Condition
	LogLines    []string
	Crashloop   bool
	At          time.Time
}

// Options bound the log excerpt.
type Options struct {
	MaxLines int
	MaxBytes int
	// DocsBase prefixes guide links; empty keeps them as site-relative paths.
	DocsBase string
	// SuggestFixes matches a failed build log; injected so this package stays off the pipeline tree.
	SuggestFixes func(step, output string) []Fix
}

// OptionsFromEnv reads Options from lookup, falling back to defaults.
func OptionsFromEnv(lookup func(string) (string, bool)) Options {
	return Options{
		MaxLines: envInt(lookup, EnvExcerptLines, defaultExcerptLines),
		MaxBytes: envInt(lookup, EnvExcerptBytes, defaultExcerptBytes),
		DocsBase: docsBase(),
	}
}

// docsBase is the brand docs URL (env override included) without a trailing slash.
func docsBase() string {
	b, err := brand.LoadEmbedded()
	if err != nil {
		return ""
	}
	return strings.TrimRight(b.DocsURL, "/")
}

func envInt(lookup func(string) (string, bool), key string, def int) int {
	if lookup != nil {
		if v, ok := lookup(key); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
				return n
			}
		}
	}
	return def
}

// RolloutFailureReasons are the reconcile condition reasons that mean a
// finished build did not converge into a healthy container.
var RolloutFailureReasons = map[string]bool{
	"CreateFailed":                              true,
	"StartFailed":                               true,
	deploysafety.ReasonReadinessFailed:          true,
	"InspectFailed":                             true,
	"EnsureNetworkFailed":                       true,
	"VanishedAfterStart":                        true,
	"BuiltImageMissing":                         true,
	"PreDeployHookFailed":                       true,
	deploysafety.ReasonOOMKilledDuringReadiness: true,
	deploysafety.ReasonExitedDuringReadiness:    true,
	deploysafety.ReasonOOMKilledDuringWindow:    true,
	deploysafety.ReasonExitedDuringWindow:       true,
	deploysafety.ReasonRestartedDuringWindow:    true,
	deploysafety.ReasonGateTimeout:              true,
	deploysafety.ReasonProgressDeadline:         true,
}

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")

// maxScanLines bounds how many trailing log lines are matched, so a
// multi-million line build log cannot stall classification.
const maxScanLines = 5000

const (
	statusFailed   = "failed"
	statusRefused  = "refused"
	statusHeld     = "held"
	buildPhaseMark = ": build: "
)

// NeverCreated reports whether no container was created, from the deploy error or the rollout reason.
func NeverCreated(errText, conditionReason string) bool {
	// The reconciler names every failure before start `create "<container>": ...`.
	return conditionReason == "CreateFailed" || strings.HasPrefix(errText, `create "`)
}

// Classify returns the Failure for in, or false when the deploy is not in a
// failing or blocked state.
func Classify(in Input, opts Options) (Failure, bool) {
	if !isFailing(in) {
		return Failure{}, false
	}
	if opts.MaxLines <= 0 {
		opts.MaxLines = defaultExcerptLines
	}
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = defaultExcerptBytes
	}

	// A container that was never created cannot have crashed, and any logs belong to another one.
	var reason string
	if in.Condition != nil {
		reason = in.Condition.Reason
	}
	neverCreated := NeverCreated(in.Error, reason)
	if neverCreated {
		in.LogLines, in.Crashloop = nil, false
	}
	lines := signalLines(in)
	cl, pattern, also := match(in, lines)
	if cl == nil {
		cl = fromDiagnose(in)
	}
	// The control plane's own error outranks generic patterns; app logs are left out on purpose.
	own := signalLines(Input{Error: in.Error, Condition: in.Condition, Reason: in.Reason})
	if slices.ContainsFunc(own, func(l string) bool { return diagnose.DockerUnreachable(strings.ToLower(l)) }) {
		cl, pattern, also = classByCode(CodeDockerUnreachable), "", nil
	}
	if slices.ContainsFunc(own, diagnose.NeedsLinuxHost) {
		cl, pattern, also = &class{code: CodeUnknown, cause: diagnose.SecretFilesHostCause, fix: diagnose.SecretFilesHostFix}, "", nil
	}
	if neverCreated {
		also = slices.DeleteFunc(also, func(c string) bool { return c == CodeContainerCrashed })
		if cl != nil && cl.code == CodeContainerCrashed {
			cl, pattern = nil, ""
		}
	}

	f := Failure{
		FailingStep: in.FailingStep,
		DeployID:    in.DeployID,
		App:         in.App,
		At:          in.At,
	}
	if inBuildPhase(in) {
		f.Fixes = buildFixes(opts.SuggestFixes, in.FailingStep, lines)
	}
	if cl == nil {
		f.Code = CodeUnknown
		f.Cause = unknownCause(in)
		f.SuggestedFix = "Read the log excerpt and the full deploy log for the failing step, then retry the deploy."
		f.DocsURL = docsURL(opts.DocsBase, CodeUnknown)
		f.LogExcerpt = excerpt(lines, "", opts)
		return f, true
	}
	f.Code = cl.code
	f.Cause = withDocs(cl.cause, opts.DocsBase)
	f.SuggestedFix = withDocs(cl.fix, opts.DocsBase)
	f.DocsURL = docsURL(opts.DocsBase, cl.code)
	f.Retryable = cl.retryable
	f.AlsoMatched = also
	f.LogExcerpt = excerpt(lines, pattern, opts)
	return f, true
}

func buildFixes(suggest func(step, output string) []Fix, step string, lines []string) []Fix {
	if suggest == nil {
		return nil
	}
	clean := make([]string, len(lines))
	for i, l := range lines {
		clean[i] = ansiRe.ReplaceAllString(l, "")
	}
	return suggest(step, strings.Join(clean, "\n"))
}

func isFailing(in Input) bool {
	switch in.Status {
	case statusFailed, statusHeld, statusRefused:
		return true
	}
	return in.Condition != nil && RolloutFailureReasons[in.Condition.Reason]
}

// signalLines returns the error and rollout message first, then log lines.
func signalLines(in Input) []string {
	var lines []string
	if in.Error != "" {
		lines = append(lines, splitLines(in.Error)...)
	}
	if in.Condition != nil {
		if in.Condition.Reason != "" {
			lines = append(lines, in.Condition.Reason)
		}
		lines = append(lines, splitLines(in.Condition.Message)...)
	}
	if in.Reason != "" {
		lines = append(lines, in.Reason)
	}
	logs := in.LogLines
	if len(logs) > maxScanLines {
		logs = logs[len(logs)-maxScanLines:]
	}
	return append(lines, logs...)
}

func splitLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func inBuildPhase(in Input) bool {
	step := strings.ToLower(in.FailingStep)
	return strings.Contains(in.Error, buildPhaseMark) || strings.Contains(step, "build") || strings.Contains(step, "detect")
}

// match returns the most specific matching class (classes are ordered most
// specific first) plus the codes of every other class that also matched.
func match(in Input, lines []string) (*class, string, []string) {
	lower := make([]string, len(lines))
	for i, l := range lines {
		lower[i] = strings.ToLower(ansiRe.ReplaceAllString(l, ""))
	}
	if c := exitedClass(in); c != nil {
		return c, "", nil
	}
	build := inBuildPhase(in)
	held := in.Status == statusHeld
	var best *class
	var bestPattern string
	var also []string
	for i := range classes {
		c := &classes[i]
		if c.held != held || (c.buildOnly && !build) || (c.runtimeOnly && build) {
			continue
		}
		p := firstMatch(c.patterns, c.scoped(lower))
		if p == "" {
			continue
		}
		if best == nil {
			best, bestPattern = c, p
		} else {
			also = append(also, c.code)
		}
	}
	if best != nil {
		return best, bestPattern, also
	}
	if in.Crashloop && !held {
		return classByCode(CodeContainerCrashed), "", nil
	}
	return nil, "", nil
}

func firstMatch(patterns, lower []string) string {
	for _, p := range patterns {
		for _, l := range lower {
			if strings.Contains(l, p) {
				return p
			}
		}
	}
	return ""
}

// fromDiagnose reuses the runtime cause analysis as a second stage.
func fromDiagnose(in Input) *class {
	din := diagnose.Input{RecentLogLines: in.LogLines}
	din.Attempt = &diagnose.AttemptInput{Status: in.Status, Error: in.Error}
	if in.Condition != nil {
		din.Conditions = []diagnose.ConditionInput{{Type: reconcile.ConditionTypeReady, Status: "False", Reason: in.Condition.Reason, Message: in.Condition.Message}}
	}
	if in.Crashloop {
		din.Crashloop = &diagnose.CrashloopInput{Firing: true}
	}
	for _, c := range diagnose.Analyze(din) {
		code, ok := diagnoseCodes[c.Code]
		if !ok {
			continue
		}
		cl := classByCode(code)
		if cl == nil {
			continue
		}
		if len(c.Fixes) > 0 && c.Fixes[0].Label != "" {
			copied := *cl
			copied.fix = c.Fixes[0].Label
			return &copied
		}
		return cl
	}
	return nil
}

var diagnoseCodes = map[string]string{
	diagnose.CauseWrongPort:        CodePortNotListening,
	diagnose.CauseHealthcheckFail:  CodeHealthCheckFailed,
	diagnose.CausePortInUse:        CodePortNotListening,
	diagnose.CauseOOMKilled:        CodeOOMKilled,
	diagnose.CauseMissingEnv:       CodeMissingEnv,
	diagnose.CauseImagePullFailed:  CodeImagePullFailed,
	diagnose.CauseBuildOutOfDisk:   CodeDiskFull,
	diagnose.CausePermissionDenied: CodeContainerCrashed,
	diagnose.CauseExecFormatError:  CodeContainerCrashed,
	diagnose.CauseCommandNotFound:  CodeContainerCrashed,
	diagnose.CauseCrashloopGeneric: CodeContainerCrashed,
	diagnose.CauseLoopbackOnly:     CodePortNotListening,
	diagnose.CauseFileWatchLimit:   CodeContainerCrashed,
	diagnose.CauseNodeHeapLimit:    CodeOOMKilled,
}

func unknownCause(in Input) string {
	if in.Condition != nil && in.Condition.Reason == "CreateFailed" {
		return "The container could not be created: " + untrusted.Sanitize(firstLine(in.Condition.Message), 300)
	}
	if in.Error != "" {
		return "The deploy failed with an error that matches no known failure class: " + untrusted.Sanitize(firstLine(in.Error), 300)
	}
	return "The deploy is not healthy and no known failure class matched the available signals."
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// excerpt returns the window of lines ending just after the last line that
// matches pattern (or the tail when pattern is empty), cleaned and redacted.
func excerpt(lines []string, pattern string, opts Options) string {
	// Keys span lines, so they are masked on the whole log before it is windowed.
	if len(lines) > 0 {
		lines = strings.Split(untrusted.RedactKeyBlocks(untrusted.Clean(strings.Join(lines, "\n"))), "\n")
	}
	if len(lines) == 0 {
		return ""
	}
	end := len(lines)
	if pattern != "" {
		for i := len(lines) - 1; i >= 0; i-- {
			if strings.Contains(strings.ToLower(lines[i]), pattern) {
				end = min(len(lines), i+1+excerptTrailing)
				break
			}
		}
	}
	start := max(0, end-opts.MaxLines)
	out := make([]string, 0, end-start)
	for _, l := range lines[start:end] {
		out = append(out, strings.ReplaceAll(untrusted.Redact(l), "build: build: ", "build: "))
	}
	return untrusted.Truncate(strings.Join(out, "\n"), opts.MaxBytes)
}

var exitCodeRe = regexp.MustCompile(`exited with code (\d+)`)

// exitedMessage returns the exit text from the rollout condition, or from a
// failed attempt's error, which has no condition attached.
func exitedMessage(in Input) (string, bool) {
	if c := in.Condition; c != nil {
		return c.Message, c.Reason == deploysafety.ReasonExitedDuringReadiness || c.Reason == deploysafety.ReasonExitedDuringWindow
	}
	lower := strings.ToLower(in.Error)
	return lower, exitCodeRe.MatchString(lower) && strings.Contains(lower, "before it became ready")
}

// exitedClass names a container that stopped by itself. Its error text also
// mentions the readiness probe, which would otherwise read as a slow start.
func exitedClass(in Input) *class {
	message, ok := exitedMessage(in)
	if !ok {
		return nil
	}
	base := classByCode(CodeContainerCrashed)
	if base == nil {
		return nil
	}
	c := *base
	code := ""
	if m := exitCodeRe.FindStringSubmatch(message); m != nil {
		code = m[1]
	}
	if code == "" {
		return &c
	}
	c.cause = "The container exited right away with code " + code + ": its command finishes instead of staying up like a server."
	c.fix = "Check the image command or entrypoint, or use a long-running command that keeps serving."
	if code != "0" {
		c.cause = "The container exited right away with code " + code + ", so nothing was left to answer the readiness check."
		c.fix = "Read the log excerpt for the start-up error, check the image command or entrypoint, fix it and redeploy."
	}
	return &c
}
