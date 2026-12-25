package cleanstop

import (
	"path"
	"slices"
	"strconv"
	"strings"
)

// Reasons an app does not stop when asked.
const (
	ReasonNoHandler    = "no_handler"
	ReasonSlowHandler  = "slow_handler"
	ReasonShellWrapper = "shell_wrapper"
	ReasonInitFirst    = "init_first"
	ReasonUnmeasured   = "unmeasured"
	ReasonUnknown      = "unknown"
)

// Fix fields a plan may change.
const (
	FieldInit        = "init"
	FieldStopTimeout = "stop_timeout"
)

const signalTerm = 15

var signalNumbers = map[string]int{"HUP": 1, "INT": 2, "QUIT": 3, "KILL": 9, "USR1": 10, "USR2": 12, "TERM": signalTerm, "WINCH": 28}

// SignalNumber reads a container's stop signal, TERM for an empty or unknown one.
func SignalNumber(name string) int {
	// ref: 8d28fc3196e5
	name = strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(name)), "SIG")
	if n, err := strconv.Atoi(name); err == nil && n > 0 && n <= 64 {
		return n
	}
	if n, ok := signalNumbers[name]; ok {
		return n
	}
	return signalTerm
}

// Process is what the running container's main process says about itself.
type Process struct {
	Known bool
	Args  []string
	// Caught has bit n-1 set when the process handles signal n.
	Caught uint64
}

// ParseProcess reads /proc/1/cmdline and /proc/1/status.
func ParseProcess(cmdline, status string) Process {
	p := Process{}
	for _, a := range strings.Split(strings.TrimRight(cmdline, "\x00"), "\x00") {
		if a != "" {
			p.Args = append(p.Args, a)
		}
	}
	for line := range strings.Lines(status) {
		hex, ok := strings.CutPrefix(line, "SigCgt:")
		if !ok {
			continue
		}
		v, err := strconv.ParseUint(strings.TrimSpace(hex), 16, 64)
		if err == nil && len(p.Args) > 0 {
			p.Known, p.Caught = true, v
		}
	}
	return p
}

// Facts are what an explanation rests on.
type Facts struct {
	Entrypoint []string
	Command    []string
	InitOn     bool
	Process    Process
	// StopSignal is the signal the container is stopped with, 0 means TERM.
	StopSignal int
	// InitTried says an init process was already tried and put back.
	InitTried bool
	// LastWait is what the newest forced stop was allowed, 0 when unknown.
	LastWait int
	// Wait and MaxWait are in seconds. WaitFactor multiplies the wait for a slow handler.
	Wait       int
	MaxWait    int
	WaitFactor int
}

// Fix is one runtime option to change, with the value it replaces.
type Fix struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// Explanation is why a stop is forced and what, if anything, one click can change.
type Explanation struct {
	Reason string
	Text   string
	Fix    *Fix
	// ExecLine is the line to copy for a shell wrapper.
	ExecLine string
}

// shellScript returns the script of a "sh -c script" command line.
func shellScript(args []string) (string, bool) {
	if len(args) < 3 || !slices.Contains([]string{"sh", "bash", "ash", "dash", "zsh"}, path.Base(args[0])) {
		return "", false
	}
	if i := slices.Index(args, "-c"); i > 0 && i+1 < len(args) {
		return args[i+1], true
	}
	return "", false
}

// execLine puts exec before the last command of a simple script, "" when that cannot be done safely.
func execLine(script string) string {
	script = strings.TrimSpace(script)
	if strings.ContainsAny(script, ";|\n()<>'\"`") || strings.Contains(script, "||") || strings.HasSuffix(script, "&") {
		return ""
	}
	head, last := "", script
	if i := strings.LastIndex(script, "&&"); i >= 0 {
		head, last = script[:i+2]+" ", strings.TrimSpace(script[i+2:])
	}
	first, _, _ := strings.Cut(last, " ")
	// "exec A=1 cmd" is not valid shell.
	if last == "" || first == "exec" || strings.Contains(last, "&") || strings.Contains(first, "=") {
		return ""
	}
	return head + "exec " + last
}

// Explain picks the reason from the running process, or the configured command when that cannot be read.
func Explain(f Facts) Explanation {
	args := append(slices.Clone(f.Entrypoint), f.Command...)
	if f.Process.Known {
		args = f.Process.Args
	}
	wrapped := false
	if len(args) > 0 && slices.Contains([]string{"docker-init", "tini", "dumb-init"}, path.Base(args[0])) {
		wrapped = true
		if i := slices.Index(args, "--"); i >= 0 {
			args = args[i+1:]
		} else {
			args = args[1:]
		}
	}
	if script, ok := shellScript(args); ok {
		e := Explanation{Reason: ReasonShellWrapper, ExecLine: execLine(script),
			Text: "The start command runs inside a shell that does not pass the stop signal on. Put exec before the final command."}
		return e
	}
	if !f.Process.Known {
		return Explanation{Reason: ReasonUnknown, Text: "The reason is not known: the main process could not be read, so nothing is changed automatically."}
	}
	sig := f.StopSignal
	if sig <= 0 {
		sig = signalTerm
	}
	caught := f.Process.Caught&(1<<(sig-1)) != 0
	// A handler may re-raise the signal, which PID 1 ignores, so a caught signal is no proof: init goes first.
	if !wrapped && !f.InitOn && !f.InitTried {
		e := Explanation{Reason: ReasonNoHandler, Text: "The main process has no handler for the stop signal. It needs a small init process.",
			Fix: &Fix{Field: FieldInit, From: "false", To: "true"}}
		if caught {
			e.Reason = ReasonInitFirst
			e.Text = "The main process did not stop when asked. As the first process in the container it may ignore the signal, so a small init process is tried first."
		}
		return e
	}
	if f.LastWait > 0 && f.Wait > f.LastWait {
		return Explanation{Reason: ReasonUnmeasured, Text: "The longer wait has not been measured yet. Restart or deploy the app before raising it again."}
	}
	e := Explanation{Reason: ReasonSlowHandler, Text: "The app needs more time to stop than it is given."}
	next := min(f.Wait*max(f.WaitFactor, 2), f.MaxWait)
	if next <= f.Wait {
		e.Text += " The wait is already at the largest allowed value, so nothing is changed automatically."
		return e
	}
	e.Text += " A longer wait makes deploys longer."
	e.Fix = &Fix{Field: FieldStopTimeout, From: strconv.Itoa(f.Wait), To: strconv.Itoa(next)}
	return e
}
