package hostfacts

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// EnvConntrackWarnPct sets the percent of the connection tracking table at which it is flagged.
const EnvConntrackWarnPct = "APP_CONNTRACK_WARN_PCT"

const defaultConntrackWarnPct = 80

// Conntrack is the kernel connection tracking table use.
type Conntrack struct {
	Supported   bool   `json:"supported"`
	Used        int64  `json:"used"`
	Limit       int64  `json:"limit"`
	Percent     int64  `json:"percent"`
	WarnPercent int64  `json:"warn_percent"`
	Warn        bool   `json:"warn"`
	Fix         string `json:"fix,omitempty"`
}

// ReadConntrack reads the table under a /proc shaped root.
func ReadConntrack(root string) Conntrack {
	// ref: 873083a5b22d
	c := Conntrack{WarnPercent: defaultConntrackWarnPct}
	if v, err := strconv.ParseInt(os.Getenv(EnvConntrackWarnPct), 10, 64); err == nil && v > 0 && v <= 100 {
		c.WarnPercent = v
	}
	read := func(name string) (int64, error) {
		b, err := os.ReadFile(filepath.Join(root, "sys", "net", "netfilter", name)) //nolint:gosec // fixed /proc layout
		if err != nil {
			return 0, err
		}
		return strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	}
	used, uerr := read("nf_conntrack_count")
	limit, lerr := read("nf_conntrack_max")
	if uerr != nil || lerr != nil || limit <= 0 {
		return c
	}
	c.Supported, c.Used, c.Limit, c.Percent = true, used, limit, used*100/limit
	if c.Percent >= c.WarnPercent {
		c.Warn = true
		c.Fix = "New connections are dropped when the table is full. Raise it with sudo sysctl -w net.netfilter.nf_conntrack_max=N and keep the value in /etc/sysctl.d/."
	}
	return c
}

var containerID = regexp.MustCompile(`[0-9a-f]{64}`)

// ZombieParent is one process that has not collected its dead children. Command lines are never read.
type ZombieParent struct {
	PID         int    `json:"pid"`
	Name        string `json:"name"`
	Count       int    `json:"count"`
	ContainerID string `json:"-"`
	Container   string `json:"container,omitempty"`
	App         string `json:"app,omitempty"`
	Advice      string `json:"advice"`
}

// Zombies is the dead process report, worst parent first.
type Zombies struct {
	Supported bool           `json:"supported"`
	Total     int            `json:"total"`
	Parents   []ZombieParent `json:"parents"`
}

// parseStat reads pid stat text: "pid (name) state ppid ...". The name may hold spaces and parentheses.
func parseStat(text string) (name, state string, ppid int, ok bool) {
	open, end := strings.IndexByte(text, '('), strings.LastIndexByte(text, ')')
	if open < 0 || end < open {
		return "", "", 0, false
	}
	f := strings.Fields(text[end+1:])
	if len(f) < 2 {
		return "", "", 0, false
	}
	ppid, err := strconv.Atoi(f[1])
	return text[open+1 : end], f[0], ppid, err == nil
}

// ReadZombies scans a /proc shaped root and groups zombies by parent.
func ReadZombies(root string) Zombies {
	out := Zombies{Parents: []ZombieParent{}}
	dirs, _ := filepath.Glob(filepath.Join(root, "[0-9]*"))
	if len(dirs) == 0 {
		return out
	}
	out.Supported = true
	counts := map[int]int{}
	for _, d := range dirs {
		b, err := os.ReadFile(filepath.Join(d, "stat")) //nolint:gosec // numeric proc entry
		if err != nil {
			continue
		}
		if _, state, ppid, ok := parseStat(string(b)); ok && state == "Z" {
			counts[ppid]++
			out.Total++
		}
	}
	for pid, n := range counts {
		p := ZombieParent{PID: pid, Count: n}
		dir := filepath.Join(root, strconv.Itoa(pid))
		if b, err := os.ReadFile(filepath.Join(dir, "stat")); err == nil { //nolint:gosec // numeric proc entry
			p.Name, _, _, _ = parseStat(string(b))
		}
		if b, err := os.ReadFile(filepath.Join(dir, "cgroup")); err == nil { //nolint:gosec // numeric proc entry
			p.ContainerID = containerID.FindString(string(b))
		}
		out.Parents = append(out.Parents, p)
	}
	sort.Slice(out.Parents, func(i, j int) bool {
		if out.Parents[i].Count != out.Parents[j].Count {
			return out.Parents[i].Count > out.Parents[j].Count
		}
		return out.Parents[i].PID < out.Parents[j].PID
	})
	return out
}
