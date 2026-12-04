// Package hostlogs looks, read only, for host setups that wedge Docker log handling.
package hostlogs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Status of one probe. Unknown means the probe could not look, never that all is well.
type Status int

// Probe outcomes.
const (
	Unknown Status = iota
	OK
	Warn
)

// Finding is one probe's answer; Items names what is wrong.
type Finding struct {
	Status       Status
	Message, Fix string
	Items        []string
}

// clockTicks is USER_HZ, which Linux fixes at 100 for /proc readers.
const clockTicks = 100

const dockerLogDir = "/var/lib/docker/containers"

// Probe reads the host below Root. Zero values mean this process and this host.
type Probe struct {
	Root, GOOS string
	SelfPID    int
}

func (p Probe) path(elem ...string) string {
	// ref: 8f3ce019b789
	root := p.Root
	if root == "" {
		root = "/"
	}
	return filepath.Join(append([]string{root}, elem...)...)
}

// cannotSee explains why this process cannot judge the host, or returns "".
func (p Probe) cannotSee() string {
	goos := p.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	if goos != "linux" {
		return "only a Linux host can be checked"
	}
	if _, err := os.Stat(p.path(".dockerenv")); err == nil {
		return "the control plane runs in a container and cannot see the host"
	}
	return ""
}

// LogrotateConflict finds logrotate rules that copytruncate Docker's own log files, which Docker also rotates.
func (p Probe) LogrotateConflict() Finding {
	if why := p.cannotSee(); why != "" {
		return Finding{Message: why}
	}
	entries, err := os.ReadDir(p.path("etc", "logrotate.d"))
	if err != nil {
		return Finding{Message: "/etc/logrotate.d could not be read"}
	}
	files := []string{p.path("etc", "logrotate.conf")}
	for _, e := range entries {
		if !e.IsDir() {
			files = append(files, p.path("etc", "logrotate.d", e.Name()))
		}
	}
	var hits, unread []string
	for _, f := range files {
		data, err := os.ReadFile(f) //nolint:gosec // fixed logrotate locations, root only overridden by tests
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			unread = append(unread, filepath.Base(f))
		case copytruncatesDocker(string(data)):
			hits = append(hits, "/etc/"+strings.TrimPrefix(f, p.path("etc")+string(filepath.Separator)))
		}
	}
	switch {
	case len(hits) > 0:
		return Finding{Status: Warn, Items: hits,
			Message: "logrotate rules truncate Docker's container logs in place: " + strings.Join(hits, ", "),
			Fix:     "Remove the rule for " + dockerLogDir + " and let Docker rotate: set containers.log_max_size_mb and containers.log_max_files, or log-opts in daemon.json."}
	case len(unread) > 0:
		return Finding{Message: "some logrotate files could not be read: " + strings.Join(unread, ", ")}
	}
	return Finding{Status: OK, Message: "no logrotate rule truncates Docker's container logs"}
}

func copytruncatesDocker(conf string) bool {
	inBlock, docker, truncates := false, false, false
	for _, line := range strings.Split(conf, "\n") {
		line, _, _ = strings.Cut(line, "#")
		line = strings.TrimSpace(line)
		if !inBlock {
			docker = docker || strings.Contains(line, dockerLogDir)
			if strings.HasSuffix(line, "{") {
				inBlock = true
			}
			continue
		}
		switch line {
		case "copytruncate":
			truncates = true
		case "}":
			if docker && truncates {
				return true
			}
			inBlock, docker, truncates = false, false, false
		}
	}
	return false
}

// StaleFollowers finds docker log clients older than minAge that this process did not start.
func (p Probe) StaleFollowers(minAge time.Duration) Finding {
	if why := p.cannotSee(); why != "" {
		return Finding{Message: why}
	}
	uptime, err := p.uptime()
	// An unreadable init means other users' processes are hidden from us.
	if _, initErr := os.ReadFile(p.path("proc", "1", "cmdline")); err != nil || initErr != nil {
		return Finding{Message: "the process list could not be read in full"}
	}
	entries, err := os.ReadDir(p.path("proc"))
	if err != nil {
		return Finding{Message: "the process list could not be read"}
	}
	self := p.SelfPID
	if self == 0 {
		self = os.Getpid()
	}
	parents := map[int]int{}
	ages := map[int]time.Duration{}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		raw, err := os.ReadFile(p.path("proc", e.Name(), "cmdline"))
		if err != nil {
			continue // exited between the listing and the read
		}
		ppid, started, ok := p.stat(e.Name())
		if !ok {
			continue
		}
		parents[pid] = ppid
		if isLogClient(strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")) {
			if age := uptime - started; age >= minAge {
				ages[pid] = age
			}
		}
	}
	var pids []int
	for pid := range ages {
		if !descends(parents, pid, self) {
			pids = append(pids, pid)
		}
	}
	if len(pids) == 0 {
		return Finding{Status: OK, Message: fmt.Sprintf("no outside docker log reader is older than %s", minAge)}
	}
	slices.Sort(pids)
	items := make([]string, 0, len(pids))
	for _, pid := range pids {
		items = append(items, fmt.Sprintf("pid %d (running %s)", pid, ages[pid].Truncate(time.Minute)))
	}
	return Finding{Status: Warn, Items: items,
		Message: fmt.Sprintf("%d long running docker log readers: %s", len(items), strings.Join(items[:min(len(items), 5)], ", ")),
		Fix:     "Check each with ps -fp <pid>, stop the ones nobody is watching, and wrap scripted reads in timeout."}
}

func descends(parents map[int]int, pid, ancestor int) bool {
	for range len(parents) {
		pid = parents[pid]
		if pid == ancestor {
			return true
		}
		if pid <= 1 {
			break
		}
	}
	return false
}

// isLogClient matches docker logs, docker compose logs and docker-compose logs.
func isLogClient(args []string) bool {
	if len(args) < 2 {
		return false
	}
	switch filepath.Base(args[0]) {
	case "docker", "docker-compose", "docker-buildx":
	default:
		return false
	}
	return slices.Contains(args[1:], "logs")
}

func (p Probe) uptime() (time.Duration, error) {
	data, err := os.ReadFile(p.path("proc", "uptime"))
	if err != nil {
		return 0, err
	}
	first, _, _ := strings.Cut(string(data), " ")
	secs, err := strconv.ParseFloat(strings.TrimSpace(first), 64)
	return time.Duration(secs * float64(time.Second)), err
}

// stat returns the parent pid and the start time since boot; the command name may hold spaces.
func (p Probe) stat(pid string) (ppid int, started time.Duration, ok bool) {
	data, err := os.ReadFile(p.path("proc", pid, "stat"))
	if err != nil {
		return 0, 0, false
	}
	f := strings.Fields(string(data)[strings.LastIndexByte(string(data), ')')+1:])
	if len(f) < 20 {
		return 0, 0, false
	}
	ppid, err1 := strconv.Atoi(f[1])
	ticks, err2 := strconv.ParseInt(f[19], 10, 64)
	return ppid, time.Duration(ticks) * time.Second / clockTicks, err1 == nil && err2 == nil
}
