// Package cronimport translates a crontab into scheduled job definitions.
package cronimport

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/glincker/levelrail/kit/cronexpr"
)

// Codes name why a line is skipped, so a client can word the reason itself.
const (
	CodeReboot    = "reboot"
	CodeDayStep   = "day_step"
	CodeSchedule  = "schedule"
	CodeUser      = "user_column"
	CodeNoCommand = "no_command"
	CodePercent   = "percent"
	CodeCronTZ    = "cron_tz"
	CodeNeverRuns = "never_runs"
	CodeDuplicate = "duplicate"
)

// Entry is one line that translates exactly into a job.
type Entry struct {
	Line              int
	Schedule, Command string
	// User is the dropped user column of an /etc/crontab line.
	User        string
	AfterCronTZ int
}

// Skip says why a line is not imported; it never quotes the line, which may hold a password.
type Skip struct {
	Line   int    `json:"line"`
	Reason string `json:"reason"`
	Code   string `json:"-"`
	// Ref is the other line the reason points at, if any.
	Ref int `json:"-"`
}

// File is a parsed crontab.
type File struct {
	Entries []Entry
	Envs    []string
	Skipped []Skip
}

// Job is one planned job.
type Job struct {
	Line      int    `json:"line"`
	Name      string `json:"name"`
	Schedule  string `json:"schedule"`
	NextRun   string `json:"next_run"`
	Command   string `json:"command"`
	CheckPath bool   `json:"check_path,omitempty"`
	// User ran the line on the old server; the job runs as the image's user instead.
	User   string `json:"user,omitempty"`
	Exists bool   `json:"exists,omitempty"`
}

// Options describe the old server and the app the jobs go to.
type Options struct {
	Timezone string
	Location *time.Location
	Now      time.Time
	Mounts   []string
	Existing []string
}

var (
	envLine    = regexp.MustCompile(`^["']?([A-Za-z_][A-Za-z0-9_]*)["']?\s*=`)
	nameWord   = regexp.MustCompile(`[A-Za-z]+`)
	program    = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)
	cdPrefix   = regexp.MustCompile(`^cd\s+[A-Za-z0-9_./-]+\s*&&\s*`)
	absPath    = regexp.MustCompile("(?:^|[\\s=<>'\"(;|&`])(/[A-Za-z0-9_.-][A-Za-z0-9_./-]*)")
	nameUnsafe = regexp.MustCompile(`[^a-z0-9_-]+`)

	ansiCSI = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	ansiOSC = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
	ansiEsc = regexp.MustCompile(`\x1b.?`)

	months = map[string]string{"jan": "1", "feb": "2", "mar": "3", "apr": "4", "may": "5", "jun": "6", "jul": "7", "aug": "8", "sep": "9", "oct": "10", "nov": "11", "dec": "12"}
	days   = map[string]string{"sun": "0", "mon": "1", "tue": "2", "wed": "3", "thu": "4", "fri": "5", "sat": "6"}
)

// clean drops terminal escapes and control characters from a line.
func clean(s string) string {
	// ref: a3a49c813ddd
	s = ansiOSC.ReplaceAllString(s, "")
	s = ansiCSI.ReplaceAllString(s, "")
	s = ansiEsc.ReplaceAllString(s, "")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
}

// Parse reads a user crontab, or with system the /etc/crontab format with its user column.
func Parse(data string, system bool) File {
	// ref: ec0eb77f7840
	var out File
	cronTZ := 0
	seenEnv := map[string]bool{}
	for i, raw := range strings.Split(data, "\n") {
		n := i + 1
		line := strings.TrimSpace(clean(raw))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if m := envLine.FindStringSubmatch(line); m != nil {
			if !seenEnv[m[1]] {
				seenEnv[m[1]] = true
				out.Envs = append(out.Envs, m[1])
			}
			if m[1] == "CRON_TZ" {
				cronTZ = n
			}
			continue
		}
		schedule, user, command, code, reason := parseLine(line, system)
		if code != "" {
			out.Skipped = append(out.Skipped, Skip{Line: n, Reason: reason, Code: code})
			continue
		}
		out.Entries = append(out.Entries, Entry{Line: n, Schedule: schedule, User: user, Command: command, AfterCronTZ: cronTZ})
	}
	return out
}

func cutField(s string) (field, rest string) {
	i := strings.IndexByte(s, ' ')
	if i < 0 {
		return s, ""
	}
	return s[:i], strings.TrimSpace(s[i:])
}

// parseLine returns the schedule, user column and shell command, or the code and reason the line cannot be translated.
func parseLine(line string, system bool) (schedule, user, command, code, reason string) {
	var rest string
	if strings.HasPrefix(line, "@") {
		schedule, rest = cutField(line)
		if strings.EqualFold(schedule, "@reboot") {
			return "", "", "", CodeReboot, "@reboot has no counterpart: jobs run on a schedule only"
		}
	} else {
		var fields [5]string
		rest = line
		for i := range fields {
			fields[i], rest = cutField(rest)
		}
		fields[3] = replaceNames(fields[3], months)
		fields[4] = replaceNames(fields[4], days)
		if stepDayMismatch(fields[2], fields[4]) {
			return "", "", "", CodeDayStep, "a */step day field combined with another day field means something else in jobs"
		}
		schedule = strings.TrimSpace(strings.Join(fields[:], " "))
	}
	if _, err := cronexpr.Parse(schedule); err != nil {
		return "", "", "", CodeSchedule, "the schedule is not supported"
	}
	if system {
		user, rest = cutField(rest)
	} else if first, _ := cutField(rest); first == "root" {
		return "", "", "", CodeUser, "the command starts with a user column: pass --system"
	}
	if rest == "" {
		return "", "", "", CodeNoCommand, "no command found"
	}
	command, ok := unescapePercent(rest)
	if !ok {
		return "", "", "", CodePercent, "an unescaped % feeds input to the command, which jobs cannot do"
	}
	return schedule, user, command, "", ""
}

func replaceNames(field string, names map[string]string) string {
	return nameWord.ReplaceAllStringFunc(field, func(w string) string {
		if v, ok := names[strings.ToLower(w)]; ok {
			return v
		}
		return w
	})
}

// cron ANDs the two day fields when either starts with "*"; the job scheduler only does for a bare "*".
func stepDayMismatch(dom, dow string) bool {
	if dom == "*" || dow == "*" {
		return false
	}
	return strings.HasPrefix(dom, "*") || strings.HasPrefix(dow, "*")
}

func unescapePercent(s string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s) && s[i+1] == '%':
			i++
		case s[i] == '%':
			return "", false
		}
		b.WriteByte(s[i])
	}
	return b.String(), true
}

// JobName is stable across runs and takes only the program name, so arguments never reach it.
func JobName(schedule, command string) string {
	first, _ := cutField(cdPrefix.ReplaceAllString(command, ""))
	name := "cron"
	if program.MatchString(first) {
		name = strings.Trim(nameUnsafe.ReplaceAllString(strings.ToLower(path.Base(first)), "-"), "-_")
	}
	if name == "" {
		name = "cron"
	}
	sum := sha256.Sum256([]byte(schedule + "\x00" + command))
	suffix := "-" + hex.EncodeToString(sum[:4])
	const maxName = 63
	return name[:min(len(name), maxName-len(suffix))] + suffix
}

// PathOutside reports an absolute path the container is unlikely to have.
func PathOutside(command string, mounts []string) bool {
	for _, m := range absPath.FindAllStringSubmatch(command, -1) {
		p := path.Clean(m[1])
		if strings.HasPrefix(p, "/dev/") {
			continue
		}
		inside := slices.ContainsFunc(mounts, func(mount string) bool {
			root := path.Clean(mount)
			return p == root || strings.HasPrefix(p, strings.TrimSuffix(root, "/")+"/")
		})
		if !inside {
			return true
		}
	}
	return false
}

// Plan turns parsed lines into named jobs, marking existing ones and reporting the rest.
func Plan(parsed File, o Options) ([]Job, []Skip) {
	jobs, skipped := []Job{}, append([]Skip{}, parsed.Skipped...)
	seen := map[string]int{}
	for _, e := range parsed.Entries {
		skip := func(code string, ref int, reason string) {
			skipped = append(skipped, Skip{Line: e.Line, Reason: reason, Code: code, Ref: ref})
		}
		if e.AfterCronTZ > 0 && o.Timezone == "" {
			skip(CodeCronTZ, e.AfterCronTZ, fmt.Sprintf("CRON_TZ is set on line %d: pass --timezone with that zone", e.AfterCronTZ))
			continue
		}
		sched, err := cronexpr.Parse(e.Schedule)
		if err != nil {
			skip(CodeSchedule, 0, "the schedule is not supported")
			continue
		}
		next := cronexpr.NextInLocation(sched, o.Now, o.Location)
		if next.IsZero() {
			skip(CodeNeverRuns, 0, "the schedule never runs")
			continue
		}
		name := JobName(e.Schedule, e.Command)
		if first, ok := seen[name]; ok {
			skip(CodeDuplicate, first, fmt.Sprintf("same schedule and command as line %d", first))
			continue
		}
		seen[name] = e.Line
		jobs = append(jobs, Job{
			Line: e.Line, Name: name, Schedule: e.Schedule, NextRun: next.Format(time.RFC3339), Command: e.Command, User: e.User,
			CheckPath: PathOutside(e.Command, o.Mounts),
			Exists:    slices.Contains(o.Existing, name),
		})
	}
	slices.SortFunc(skipped, func(a, b Skip) int { return a.Line - b.Line })
	return jobs, skipped
}
