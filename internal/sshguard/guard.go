package sshguard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/hostfw"
)

// Operations a node can be asked for.
const (
	OpTick    = "tick"
	OpStatus  = "status"
	OpUnblock = "unblock"
	OpFlush   = "flush"
	OpOff     = "off"
)

// ReasonNothingBlocked answers an unblock on a node that never blocked anything.
const ReasonNothingBlocked = "nothing blocked"

// Request is one operation and the policy to run it with.
type Request struct {
	Op            string   `json:"op"`
	MaxFailures   int      `json:"max_failures,omitempty"`
	WindowSeconds int64    `json:"window_seconds,omitempty"`
	BlockSeconds  int64    `json:"block_seconds,omitempty"`
	MaxBlocks     int      `json:"max_blocks,omitempty"`
	Allow         []string `json:"allow,omitempty"`
	IP            string   `json:"ip,omitempty"`
}

// Block is one active block.
type Block struct {
	IP               string `json:"ip"`
	RemainingSeconds int64  `json:"remaining_seconds"`
}

// Response is the node's state after the operation.
type Response struct {
	Supported bool    `json:"supported"`
	Reason    string  `json:"reason,omitempty"`
	Blocks    []Block `json:"blocks"`
	// Blocked lists the addresses added by this call.
	Blocked []string `json:"blocked,omitempty"`
}

// Deps are the host seams; tests replace them.
type Deps struct {
	GOOS     string
	LookPath func(string) (string, error)
	Run      hostfw.Runner
	ReadFile func(string) ([]byte, error)
	Glob     func(string) ([]string, error)
	Now      func() time.Time
	// Judge is the decider (core.JudgeSSHGuard). Injected so this package stays a
	// leaf; nil means nothing is ever blocked.
	Judge func(Facts) Verdict
}

// Facts mirrors core.SSHGuardFacts field for field so callers convert directly.
type Facts struct {
	Now         time.Time
	Window      time.Duration
	MaxFailures int
	MaxBlocks   int
	Failures    map[netip.Addr][]time.Time
	Unblocked   []netip.Addr
	Allow       []netip.Prefix
	Blocked     []netip.Addr
}

// Verdict mirrors core.SSHGuardVerdict.
type Verdict struct {
	Block   []netip.Addr
	Release []netip.Addr
}

// maxAuthLog bounds how much of auth.log one tick reads.
const maxAuthLog = 8 << 20

// maxLogLines bounds the journal query.
const maxLogLines = 100_000

// tailBuffer keeps the last limit bytes of a command's output.
type tailBuffer struct {
	b     []byte
	limit int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	// ref: d65f72ec01e2
	t.b = append(t.b, p...)
	if len(t.b) > 2*t.limit {
		t.b = append(t.b[:0], t.b[len(t.b)-t.limit:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) bytes() []byte {
	if len(t.b) > t.limit {
		return t.b[len(t.b)-t.limit:]
	}
	return t.b
}

func runCapped(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // fixed tools and arguments built from parsed addresses
	out := &tailBuffer{limit: maxAuthLog}
	cmd.Stdout, cmd.Stderr = out, out
	err := cmd.Run()
	return out.bytes(), err
}

// acceptedLookback is how long a successful login keeps its source protected.
const acceptedLookback = 24 * time.Hour

// SystemDeps runs the real tools.
func SystemDeps() Deps {
	return Deps{GOOS: runtime.GOOS, LookPath: exec.LookPath, Run: runCapped, ReadFile: readTail, Glob: filepath.Glob, Now: time.Now}
}

func readTail(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // fixed system log and sshd config paths
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	if st, err := f.Stat(); err == nil && st.Size() > maxAuthLog {
		if _, err := f.Seek(-maxAuthLog, io.SeekEnd); err != nil {
			return nil, err
		}
	}
	return io.ReadAll(f)
}

// mu keeps a tick from re-adding rules while an off call removes them.
var mu sync.Mutex

// Handle runs one operation on this host.
func Handle(ctx context.Context, d Deps, req Request) (Response, error) {
	mu.Lock()
	defer mu.Unlock()
	res := Response{Blocks: []Block{}}
	if d.GOOS != "linux" {
		res.Reason = "SSH guard needs Linux"
		return res, nil
	}
	if _, err := d.LookPath("nft"); err != nil {
		res.Reason = "nft (nftables) is not available to Levelrail on this host"
		return res, nil
	}
	res.Supported = true
	blocks, unblocked, exists, err := listSets(ctx, d)
	if err != nil {
		res.Supported, res.Reason = false, err.Error()
		return res, nil
	}
	res.Blocks = blocks
	switch req.Op {
	case OpStatus:
		return res, nil
	case OpOff:
		if exists {
			if err := nft(ctx, d, "delete", "table", "inet", tableName); err != nil {
				return res, err
			}
		}
		res.Blocks = []Block{}
		return res, nil
	case OpUnblock, OpFlush:
		if !exists {
			res.Reason = ReasonNothingBlocked
			return res, nil
		}
		if err := ensureTable(ctx, d); err != nil {
			return res, err
		}
		if req.Op == OpFlush {
			return res, flush(ctx, d, &res, req.WindowSeconds)
		}
		a, err := netip.ParseAddr(req.IP)
		if err != nil {
			return res, fmt.Errorf("sshguard: bad address %q", req.IP)
		}
		return res, unblock(ctx, d, &res, a.Unmap().WithZone(""), req.WindowSeconds)
	case OpTick:
		return res, tick(ctx, d, req, &res, unblocked)
	}
	return res, fmt.Errorf("sshguard: unknown operation %q", req.Op)
}

func tick(ctx context.Context, d Deps, req Request, res *Response, unblocked []netip.Addr) error {
	now := d.Now()
	window := time.Duration(req.WindowSeconds) * time.Second
	log, err := readLog(ctx, d, now.Add(-max(window, acceptedLookback)))
	if err != nil {
		res.Supported, res.Reason = false, err.Error()
		return nil
	}
	ev := Parse(log, now)
	facts := Facts{Now: now, Window: window, MaxFailures: req.MaxFailures, MaxBlocks: req.MaxBlocks,
		Failures: ev.Failures, Unblocked: unblocked, Allow: ParsePrefixes(req.Allow)}
	for a, at := range ev.Accepted {
		if now.Sub(at) <= acceptedLookback {
			facts.Allow = append(facts.Allow, netip.PrefixFrom(a, a.BitLen()))
		}
	}
	for _, b := range res.Blocks {
		if a, err := netip.ParseAddr(b.IP); err == nil {
			facts.Blocked = append(facts.Blocked, a)
		}
	}
	if err := ensureTable(ctx, d); err != nil {
		return err
	}
	if d.Judge == nil {
		res.Supported, res.Reason = false, "no SSH guard decider"
		return nil
	}
	v := d.Judge(facts)
	for _, a := range v.Release {
		if err := remove(ctx, d, res, a); err != nil {
			return err
		}
	}
	for _, a := range v.Block {
		el := "{ " + a.String() + " timeout " + strconv.FormatInt(req.BlockSeconds, 10) + "s }"
		if err := nft(ctx, d, "add", "element", "inet", tableName, setName(a), el); err != nil {
			return err
		}
		res.Blocked = append(res.Blocked, a.String())
		res.Blocks = append(res.Blocks, Block{IP: a.String(), RemainingSeconds: req.BlockSeconds})
	}
	return nil
}

// ParsePrefixes reads addresses and CIDRs, skipping anything invalid.
func ParsePrefixes(in []string) []netip.Prefix {
	var out []netip.Prefix
	for _, s := range in {
		if p, err := ParsePrefix(s); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// ParsePrefix accepts an address or a CIDR.
func ParsePrefix(s string) (netip.Prefix, error) {
	s = strings.TrimSpace(s)
	if a, err := netip.ParseAddr(s); err == nil {
		a = a.Unmap().WithZone("")
		return netip.PrefixFrom(a, a.BitLen()), nil
	}
	p, err := netip.ParsePrefix(s)
	if err != nil {
		return netip.Prefix{}, errors.New("not an IP address or CIDR")
	}
	return p.Masked(), nil
}

// readLog prefers journald: once the ssh unit has logged there, auth.log, which
// local users can write to, is never read.
func readLog(ctx context.Context, d Deps, since time.Time) (string, error) {
	if _, err := d.LookPath("journalctl"); err == nil {
		query := []string{"-u", "ssh", "-u", "sshd", "-o", "short-unix", "--no-pager", "-q"}
		out, err := d.Run(ctx, "journalctl", append(query, "-n", strconv.Itoa(maxLogLines),
			"--since", "@"+strconv.FormatInt(since.Unix(), 10))...)
		if err == nil && strings.Contains(string(out), "sshd") {
			return string(out), nil
		}
		last, lerr := d.Run(ctx, "journalctl", append(query, "-n", "1")...)
		if err == nil && lerr == nil && strings.Contains(string(last), "sshd") {
			return "", nil
		}
	}
	b, err := d.ReadFile("/var/log/auth.log")
	if errors.Is(err, os.ErrNotExist) {
		// journald only, with nothing logged yet.
		if _, lerr := d.LookPath("journalctl"); lerr == nil {
			return "", nil
		}
	}
	if err != nil {
		return "", fmt.Errorf("sshd log is not readable: %w", err)
	}
	return string(b), nil
}

// sshPorts reads the Port lines of the sshd config, defaulting to 22.
func sshPorts(d Deps) []string {
	files := []string{"/etc/ssh/sshd_config"}
	if more, err := d.Glob("/etc/ssh/sshd_config.d/*.conf"); err == nil {
		files = append(files, more...)
	}
	var ports []int
	for _, f := range files {
		b, err := d.ReadFile(f)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			fl := strings.Fields(line)
			if len(fl) == 2 && strings.EqualFold(fl[0], "port") {
				if p, err := strconv.Atoi(fl[1]); err == nil && hostfw.ValidPort(p) {
					ports = append(ports, p)
				}
			}
		}
	}
	if len(ports) == 0 {
		ports = []int{22}
	}
	sort.Ints(ports)
	var out []string
	for _, p := range slices.Compact(ports) {
		out = append(out, strconv.Itoa(p))
	}
	return out
}

type nftList struct {
	Nftables []struct {
		Set *struct {
			Name string            `json:"name"`
			Elem []json.RawMessage `json:"elem"`
		} `json:"set"`
	} `json:"nftables"`
}

// listSets reads our table; exists is false when it was never created.
func listSets(ctx context.Context, d Deps) (blocks []Block, unblocked []netip.Addr, exists bool, err error) {
	blocks = []Block{}
	out, err := d.Run(ctx, "nft", "-j", "list", "table", "inet", tableName)
	if err != nil {
		if strings.Contains(string(out), "No such file or directory") {
			return blocks, nil, false, nil
		}
		return nil, nil, false, fmt.Errorf("nftables is not readable: %s", strings.TrimSpace(string(out)))
	}
	var l nftList
	if err := json.Unmarshal(out, &l); err != nil {
		return nil, nil, false, fmt.Errorf("nftables output: %w", err)
	}
	for _, n := range l.Nftables {
		if n.Set == nil {
			continue
		}
		for _, raw := range n.Set.Elem {
			var e struct {
				Elem struct {
					Val     string `json:"val"`
					Expires int64  `json:"expires"`
				} `json:"elem"`
			}
			if json.Unmarshal(raw, &e) != nil || e.Elem.Val == "" {
				continue
			}
			if !strings.HasPrefix(n.Set.Name, "unblocked") {
				blocks = append(blocks, Block{IP: e.Elem.Val, RemainingSeconds: e.Elem.Expires})
			} else if a, err := netip.ParseAddr(e.Elem.Val); err == nil {
				unblocked = append(unblocked, a)
			}
		}
	}
	return blocks, unblocked, true, nil
}
