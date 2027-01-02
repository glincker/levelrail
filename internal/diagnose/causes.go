package diagnose

import (
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Cause codes a typed diagnosis can carry.
const (
	CauseWrongPort        = "WRONG_PORT"
	CauseOOMKilled        = "OOM_KILLED"
	CauseMissingEnv       = "MISSING_ENV"
	CausePortInUse        = "PORT_IN_USE"
	CausePermissionDenied = "PERMISSION_DENIED"
	CauseExecFormatError  = "EXEC_FORMAT_ERROR"
	CauseCommandNotFound  = "COMMAND_NOT_FOUND"
	CauseHealthcheckFail  = "HEALTHCHECK_FAILING"
	CauseCrashloopGeneric = "CRASHLOOP_GENERIC"
	CauseImagePullFailed  = "IMAGE_PULL_FAILED"
	CauseBuildOutOfDisk   = "BUILD_OUT_OF_DISK"

	CauseDependencyUnreachable = "DEPENDENCY_UNREACHABLE"
	CauseDatabaseAuthFailed    = "DATABASE_AUTH_FAILED"
	CauseDatabaseMissing       = "DATABASE_MISSING"
	CauseDatabaseTLSRequired   = "DATABASE_TLS_REQUIRED"

	CauseWrongDockerfilePath = "WRONG_DOCKERFILE_PATH"
	CauseLockfileOutdated    = "LOCKFILE_OUTDATED"
	CauseDependencyConflict  = "DEPENDENCY_CONFLICT"
	CauseScriptLineEndings   = "SCRIPT_LINE_ENDINGS"

	CauseAppAddress = "APP_ADDRESS_WRONG"

	CauseLoopbackOnly   = "LISTENS_ON_LOCALHOST"
	CauseFileWatchLimit = "FILE_WATCH_LIMIT"
	CauseNodeHeapLimit  = "NODE_HEAP_LIMIT"

	CauseNetworkRefused = "NETWORK_REFUSED"
)

// Fix kinds.
const (
	FixPatch  = "patch"  // every change has a concrete value, safe to apply as previewed
	FixInput  = "input"  // at least one change needs a value the operator supplies
	FixManual = "manual" // no API setter exists, Hint says what to do
)

// Change is one field edit a fix proposes. Field uses the app resource's
// own JSON paths, with env vars as "env.NAME".
type Change struct {
	Field      string
	From       string
	To         string
	NeedsInput bool
}

// Fix is one remedy for a Cause. N is 1-based and unique across a Result.
type Fix struct {
	N        int
	Label    string
	Kind     string
	Changes  []Change
	Hint     string
	Redeploy bool
}

// Cause is one typed, evidence-backed reason for a failure.
type Cause struct {
	Code        string
	Title       string
	Explanation string
	Confidence  string
	Evidence    []Signal
	Fixes       []Fix
	// Missing lists what could not be checked for this cause.
	Missing []string
}

// Facts are structured observations about the app and its container that
// the log text alone cannot supply. Zero values mean "unknown".
type Facts struct {
	Port        int
	HealthPath  string
	MemoryBytes int64
	OOMFactor   float64
	HasExit     bool
	ExitCode    int
	OOMKilled   bool
	ExitedAt    time.Time
	// ForcedStop says the exit was a stop that was asked for and ended with a kill.
	ForcedStop     bool
	NodeArch       string
	ListeningPorts []int
	ExposedPorts   []int
	EnvKeys        []string
	BuildFailed    bool
	// VerifiedOrigin is https:// plus an app domain that serves a certificate from a known public signer.
	VerifiedOrigin string
	// SharedEnvKeys are names set by an organization, project or environment.
	SharedEnvKeys []string
	// BuildType, BuildPath and DockerfileCandidates describe the git source;
	// candidates are repository-root-relative Dockerfile paths.
	BuildType            string
	BuildPath            string
	DockerfileCandidates []string
	// Addresses are variables that call a wrong app address.
	Addresses []AddressFact
	// Databases are the managed databases the app already references.
	Databases []DatabaseFact
	// KernelFault and ProviderOutage describe trouble outside the app.
	KernelFault    string
	ProviderOutage string
}

type line struct {
	source string
	text   string
}

type rule func(in Input, lines []line) *Cause

var rules = []rule{
	ruleBuildOOM,
	ruleForcedStop,
	ruleNodeHeapLimit,
	ruleOOMKilled,
	rulePublicBuildEnv,
	ruleNodeVersion,
	ruleMissingStartCommand,
	ruleMissingEnv,
	ruleImageEnvHint,
	rulePackageLogin,
	ruleImagePull,
	ruleFileWatchLimit,
	ruleBuildOutOfDisk,
	ruleLockfile,
	ruleDependencyConflict,
	ruleLineEndings,
	ruleWrongDockerfilePath,
	ruleBuildStepFailed,
	ruleUserNetworkRefused,
	ruleSchemaMissing,
	ruleHostRejected,
	ruleDatabaseAccess,
	ruleDependency,
	ruleLibcMismatch,
	ruleIllegalInstruction,
	ruleSegfault,
	ruleConnectionLimit,
	ruleHostNotResolved,
	ruleAppKeyMissing,
	ruleCSRFOrigin,
	ruleReadOnlyFilesystem,
	ruleUntrustedCert,
	ruleProcessCrashed,
	ruleExecFormat,
	ruleCommandNotFound,
	rulePermissionDenied,
	rulePortInUse,
	ruleLoopbackOnly,
	ruleWrongPort,
	ruleHealthcheck,
}

// Analyze runs every typed rule over in and returns causes ordered by
// confidence, then rule order, with fixes numbered across the whole slice.
func Analyze(in Input) []Cause {
	lines := in.lines()
	var causes []Cause
	for _, r := range rules {
		if c := r(in, lines); c != nil {
			causes = append(causes, *c)
		}
	}
	if len(causes) == 0 {
		if c := crashloopCause(in, lines); c != nil {
			causes = append(causes, *c)
		}
	}
	causes = append(causes, hostCauses(in)...)
	return orderCauses(causes)
}

// orderCauses sorts by confidence, then rule order, and numbers the fixes across the slice.
func orderCauses(causes []Cause) []Cause {
	sort.SliceStable(causes, func(i, j int) bool {
		return confidenceRank(causes[i].Confidence) > confidenceRank(causes[j].Confidence)
	})
	n := 0
	for i := range causes {
		for j := range causes[i].Fixes {
			n++
			causes[i].Fixes[j].N = n
		}
	}
	return causes
}

func confidenceRank(c string) int {
	switch c {
	case ConfidenceHigh:
		return 2
	case ConfidenceMedium:
		return 1
	}
	return 0
}

func (in Input) lines() []line {
	var out []line
	for _, ts := range in.textSources() {
		for _, l := range strings.Split(ts.text, "\n") {
			out = append(out, line{ts.source, l})
		}
	}
	return out
}

// logLines keeps the app's own log output, leaving out platform errors such as a failed image pull.
func logLines(lines []line) []line {
	return slices.DeleteFunc(slices.Clone(lines), func(l line) bool { return l.source != "logs" })
}

const maxNamedPathLen = 256

// namedPath reports whether a path read from a log is safe to repeat in a headline.
func namedPath(p string) bool {
	return len(p) <= maxNamedPathLen && path.IsAbs(p) && utf8.ValidString(p) &&
		!strings.ContainsFunc(p, func(r rune) bool { return !unicode.IsPrint(r) })
}

// firstMatch returns the first line matching re and its submatches.
func firstMatch(lines []line, re *regexp.Regexp) (line, []string, bool) {
	for _, l := range lines {
		if m := re.FindStringSubmatch(l.text); m != nil {
			return l, m, true
		}
	}
	return line{}, nil, false
}

// firstContains returns the first line containing any lowercase needle.
func firstContains(lines []line, needles ...string) (line, bool) {
	for _, l := range lines {
		low := strings.ToLower(l.text)
		for _, n := range needles {
			if strings.Contains(low, n) {
				return l, true
			}
		}
	}
	return line{}, false
}

func evidence(l line) Signal {
	return Signal{Source: l.source, Excerpt: truncate(strings.TrimSpace(l.text))}
}

func containsInt(xs []int, v int) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }
