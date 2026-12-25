package dbsessions

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Node is one session in the blocking tree. Unknown marks a blocker that is not in the session list,
// such as a prepared transaction.
type Node struct {
	ID       int64  `json:"pid"`
	Unknown  bool   `json:"unknown,omitempty"`
	Children []Node `json:"blocks"`
}

// Tree arranges sessions by who blocks whom. Each session appears once, so a deadlock cycle ends.
func Tree(sessions []Session) []Node {
	// ref: 33fe4c58f35e
	known := map[int64]bool{}
	children := map[int64][]int64{}
	blocked := map[int64]bool{}
	for _, s := range sessions {
		known[s.ID] = true
	}
	for _, s := range sessions {
		for _, b := range s.BlockedBy {
			children[b] = append(children[b], s.ID)
			blocked[s.ID] = true
		}
	}
	ids := make([]int64, 0, len(children))
	for id := range children {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	seen := map[int64]bool{}
	var walk func(id int64) Node
	walk = func(id int64) Node {
		seen[id] = true
		n := Node{ID: id, Unknown: !known[id], Children: []Node{}}
		for _, c := range children[id] {
			if !seen[c] {
				n.Children = append(n.Children, walk(c))
			}
		}
		return n
	}
	roots := []Node{}
	for _, id := range ids {
		if !blocked[id] && !seen[id] {
			roots = append(roots, walk(id))
		}
	}
	// Whatever is left only blocks inside a cycle.
	for _, id := range ids {
		if !seen[id] {
			roots = append(roots, walk(id))
		}
	}
	sort.SliceStable(roots, func(i, j int) bool { return waiting(roots[i]) > waiting(roots[j]) })
	return roots
}

func waiting(n Node) int {
	total := 0
	for _, c := range n.Children {
		total += 1 + waiting(c)
	}
	return total
}

// Diagnosis statuses.
const (
	StatusBlocked         = "blocked"
	StatusIdleTransaction = "idle_transaction"
	StatusConnections     = "connections"
	StatusClear           = "clear"
	// StatusUnknown means lock waits, or who holds a lock, could not be read.
	StatusUnknown = "unknown"
)

// Thresholds decide what counts as a problem.
type Thresholds struct {
	IdleTransaction time.Duration
	// ConnectionPercent is the share of max connections that counts as nearly full.
	ConnectionPercent int
}

// Diagnosis names the root blocker and the next step.
type Diagnosis struct {
	Status  string   `json:"status"`
	Root    *Session `json:"root,omitempty"`
	Waiting int      `json:"waiting"`
	// TopApp holds the most connections: a Levelrail app, else the client application.
	TopApp            string `json:"top_app,omitempty"`
	TopAppConnections int    `json:"top_app_connections"`
	UsedPercent       int    `json:"used_percent"`
	ConnectionsHigh   bool   `json:"connections_high"`
	Summary           string `json:"summary"`
	NextStep          string `json:"next_step"`
}

// AppName is how a session's owner is shown.
func (s Session) AppName() string {
	switch {
	case s.LinkedApp != "":
		return s.LinkedApp
	case s.App != "":
		return s.App
	}
	return s.User
}

// Diagnose reads a snapshot for the thing to act on first.
func Diagnose(snap Snapshot, th Thresholds) Diagnosis {
	d := Diagnosis{Status: StatusClear, Summary: "Nothing is blocked.", NextStep: "No action needed."}
	gaps := gapText(snap.Access.BlindSpots)
	if gaps != "" {
		d.Summary = "No row lock wait was found."
	}
	counts := map[string]int{}
	for _, s := range snap.Sessions {
		if s.Protected == "" && s.AppName() != "" {
			counts[s.AppName()]++
		}
	}
	for name, n := range counts {
		if n > d.TopAppConnections || (n == d.TopAppConnections && name < d.TopApp) {
			d.TopApp, d.TopAppConnections = name, n
		}
	}
	if snap.MaxConnections > 0 {
		d.UsedPercent = snap.UsedConnections * 100 / snap.MaxConnections
		d.ConnectionsHigh = d.UsedPercent >= th.ConnectionPercent
	}
	byID := map[int64]*Session{}
	for i := range snap.Sessions {
		byID[snap.Sessions[i].ID] = &snap.Sessions[i]
	}
	if roots := Tree(snap.Sessions); len(roots) > 0 {
		d.Status, d.Waiting, d.Root = StatusBlocked, waiting(roots[0]), byID[roots[0].ID]
		if d.Root == nil {
			d.Summary = fmt.Sprintf("%d session(s) wait behind a lock held by a transaction that has no session, such as a prepared transaction.", d.Waiting)
			d.NextStep = "Commit or roll back the prepared transaction from the SQL console."
			d.Summary += gaps
			return d
		}
		d.Summary = fmt.Sprintf("Session %d (%s, %s for %s) blocks %d other session(s).",
			d.Root.ID, d.Root.AppName(), d.Root.State, age(*d.Root), d.Waiting) + gaps
		d.NextStep = nextStep(*d.Root)
		return d
	}
	limit := int64(th.IdleTransaction / time.Second)
	for i := range snap.Sessions {
		s := &snap.Sessions[i]
		if s.State == "idle in transaction" && s.TransactionSeconds >= limit && (d.Root == nil || s.TransactionSeconds > d.Root.TransactionSeconds) {
			d.Root = s
		}
	}
	idle := ""
	if d.Root != nil {
		idle = fmt.Sprintf("Session %d (%s) has held a transaction open for %s without doing work.", d.Root.ID, d.Root.AppName(), age(*d.Root))
	}
	if why, next := unreadable(snap); why != "" {
		d.Status, d.Summary, d.NextStep = StatusUnknown, strings.TrimSpace("Blocking cannot be ruled out. "+why+gaps+" "+idle), next
		return d
	}
	switch {
	case d.Root != nil:
		d.Status, d.Summary = StatusIdleTransaction, idle
		d.NextStep = nextStep(*d.Root)
	case d.ConnectionsHigh:
		d.Status = StatusConnections
		d.Summary = fmt.Sprintf("%d of %d connections are used; %s holds %d.", snap.UsedConnections, snap.MaxConnections, d.TopApp, d.TopAppConnections)
		d.NextStep = "Lower the app's connection pool size or put a pooler in front of the database."
	}
	d.Summary += gaps
	return d
}

var lockNames = map[string]string{LocksRow: "Row", LocksMetadata: "Table metadata"}

var causeTexts = map[string]string{
	CauseNoGrant:     "the login lacks the right to see them",
	CauseTimeout:     "the query for them timed out",
	CauseUnsupported: "this server does not publish them",
	CauseDisabled:    "performance_schema or its lock instrument is off",
	CauseFailed:      "the query for them failed",
}

var causeSteps = map[string]string{
	CauseNoGrant:     "Grant the missing rights to the login, then read again.",
	CauseTimeout:     "Read again. If it keeps timing out, raise databases.sessions_timeout_seconds.",
	CauseUnsupported: "Run SHOW ENGINE INNODB STATUS in the SQL console to see lock waits, or upgrade the server.",
	CauseDisabled:    "Turn on performance_schema and its metadata lock instrument on the server.",
	CauseFailed:      "Read again. If it keeps failing, check the reason shown.",
}

// gapText describes the lock waits that were not read, with a leading space, or is empty.
func gapText(spots []BlindSpot) string {
	var b strings.Builder
	for _, s := range spots {
		fmt.Fprintf(&b, " %s lock waits were not read: %s", lockNames[s.Locks], causeTexts[s.Cause])
		if s.Detail != "" {
			fmt.Fprintf(&b, " (%s)", s.Detail)
		}
		b.WriteString(".")
	}
	return b.String()
}

// unreadable says why "nothing is blocked" cannot be claimed and what to do, or returns nothing.
func unreadable(snap Snapshot) (why, next string) {
	for _, s := range snap.Sessions {
		if s.lockWithoutHolder() {
			return fmt.Sprintf("Session %d waits for a lock and its holder cannot be read.", s.ID),
				"Look for a transaction that has been open for long in the session list: it usually holds the lock."
		}
	}
	if snap.Access.BlockingVisible {
		return "", ""
	}
	next = causeSteps[CauseFailed]
	if spots := snap.Access.BlindSpots; len(spots) > 0 {
		next = causeSteps[spots[0].Cause]
	}
	return "Lock waits were not fully read.", next
}

// lockWithoutHolder reads MySQL's own state text, such as "Waiting for table metadata lock".
func (s Session) lockWithoutHolder() bool {
	return s.WaitType == "Lock" && len(s.BlockedBy) == 0 && strings.HasPrefix(s.Wait, "Waiting for")
}

func age(s Session) time.Duration {
	sec := s.TransactionSeconds
	if sec == 0 {
		sec = s.StateSeconds
	}
	return time.Duration(sec) * time.Second
}

func nextStep(s Session) string {
	switch {
	case s.Protected != "":
		return "Wait for it to finish: it is a " + s.Protected + " session and is never ended from here."
	case s.RollingBack:
		return "Wait: it was already ended and is rolling back."
	case !s.CanAct:
		return "This login may not end it. Grant the missing right or ask the database administrator."
	case s.State == "active":
		return "Cancel its statement. If the locks stay, end the session, which rolls its transaction back."
	}
	return "End the session. Its transaction is rolled back, which can take long after a large change."
}
