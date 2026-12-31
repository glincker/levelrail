package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	undrainMove = "move"
	undrainSkip = "skip"
)

// undrainItem is one app or database the drain moved away, and what bringing it back would do.
type undrainItem struct {
	Kind     string   `json:"kind"`
	Name     string   `json:"name"`
	From     string   `json:"from_node_id"`
	To       string   `json:"to_node_id"`
	Stateful bool     `json:"stateful"`
	Volumes  []string `json:"volumes"`
	Action   string   `json:"action"`
	Reason   string   `json:"reason,omitempty"`
	Status   string   `json:"status,omitempty"`
	MoveID   string   `json:"move_id,omitempty"`

	drainMoveID string
}

type undrainPlan struct {
	NodeID    string        `json:"node_id"`
	DrainID   string        `json:"drain_id"`
	Cordoned  bool          `json:"cordoned"`
	BringBack bool          `json:"bring_back"`
	Items     []undrainItem `json:"items"`
	Hash      string        `json:"plan_hash"`
}

func (p undrainPlan) moves() int {
	// ref: ad8845f7f9ab
	n := 0
	for _, it := range p.Items {
		if it.Action == undrainMove {
			n++
		}
	}
	return n
}

// runNodesUndrain implements "nodes undrain <id>": reopen a drained node and, with
// --bring-back, move what its newest drain moved away back, one verified move at a time.
func runNodesUndrain(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes undrain", "print the result as JSON to stdout", stderr)
	var bringBack, dryRun, yes bool
	var planHash string
	var timeout, interval time.Duration
	fs.BoolVar(&bringBack, "bring-back", false, "also move back what the newest drain moved away")
	fs.BoolVar(&dryRun, "dry-run", false, "show the plan, change nothing")
	fs.BoolVar(&yes, "yes", false, "do not ask for confirmation")
	fs.StringVar(&planHash, "plan", "", "refuse unless the plan still has this hash")
	fs.DurationVar(&timeout, "timeout", 30*time.Minute, "how long to wait for each move")
	fs.DurationVar(&interval, "poll-interval", 3*time.Second, "how often to poll a move")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesUndrainUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "nodes undrain", "node id")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, err) }

	plan, err := buildUndrainPlan(ctx, client, id, bringBack)
	if err != nil {
		return fail(fmt.Errorf("plan undrain of node %q: %w", id, err))
	}
	render := func(human func()) int {
		if err := renderResult(stdout, of.Format, of.Query, plan, human); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		return exitOK
	}
	if dryRun {
		return render(func() {
			printUndrainPlan(stdout, plan)
			if plan.Cordoned || plan.moves() > 0 {
				flag := ""
				if bringBack {
					flag = " --bring-back"
				}
				_, _ = fmt.Fprintf(stdout, "dry run: nothing changed. to run exactly this: %s nodes undrain %s%s --yes --plan %s\n", prog, id, flag, plan.Hash)
			}
		})
	}
	if planHash != "" && planHash != plan.Hash {
		printUndrainPlan(stderr, plan)
		return fail(newValidationError("the plan changed since %s was shown (now %s): nothing changed, review it and run again", planHash, plan.Hash))
	}
	if !plan.Cordoned && plan.moves() == 0 {
		return render(func() {
			printUndrainPlan(stdout, plan)
			_, _ = fmt.Fprintln(stdout, "nothing to do")
		})
	}
	if !yes {
		printUndrainPlan(stderr, plan)
		if err := confirmAction(stdinSource, stderr, "Apply this plan", false, "--yes"); err != nil {
			return fail(err)
		}
		// The prompt may have waited a long time, so what was shown is checked again.
		fresh, err := buildUndrainPlan(ctx, client, id, bringBack)
		if err != nil {
			return fail(fmt.Errorf("plan undrain of node %q: %w", id, err))
		}
		if fresh.Hash != plan.Hash {
			return fail(newValidationError("the plan changed while waiting for confirmation: nothing changed, run again"))
		}
	}

	if plan.Cordoned {
		if _, err := client.UncordonNode(ctx, plan.NodeID); err != nil {
			return fail(fmt.Errorf("reopen node %q: %w", id, err))
		}
	}
	runErr := bringBackItems(ctx, client, &plan, timeout, interval, stderr)
	code := render(func() { printUndrainResult(stdout, prog, plan) })
	if runErr != nil {
		return fail(runErr)
	}
	return code
}

// buildUndrainPlan reads the newest drain and where each thing it moved is now.
func buildUndrainPlan(ctx context.Context, client *apiclient.Client, id string, bringBack bool) (undrainPlan, error) {
	drains, err := client.ListNodeDrains(ctx, id)
	if err != nil {
		return undrainPlan{}, fmt.Errorf("list drains: %w", err)
	}
	if len(drains) == 0 {
		return undrainPlan{}, newValidationError("this node has never been drained; to only reopen it run nodes uncordon")
	}
	d := drains[0]
	if !d.Done() {
		return undrainPlan{}, newValidationError("drain %s is still running; wait for it to finish", d.ID)
	}
	node, err := client.GetNode(ctx, d.NodeID)
	if err != nil {
		return undrainPlan{}, fmt.Errorf("read node: %w", err)
	}
	plan := undrainPlan{NodeID: d.NodeID, DrainID: d.ID, Cordoned: !node.Schedulable, BringBack: bringBack, Items: []undrainItem{}}

	moved := slices.Clone(d.Moves)
	// Databases first, as the drain does, so apps can reach theirs when they arrive.
	slices.SortStableFunc(moved, func(a, b apiclient.NodeMoveResource) int {
		return undrainKindRank(a.Kind) - undrainKindRank(b.Kind)
	})
	for _, m := range moved {
		if m.Status != "succeeded" {
			continue
		}
		it := undrainItem{Kind: m.Kind, Name: m.Resource, From: m.ToNodeID, To: d.NodeID, Stateful: m.Stateful, Volumes: m.Volumes, Action: undrainMove, drainMoveID: m.ID}
		if bringBack {
			if err := checkUndrainItem(ctx, client, &it, plan.Cordoned); err != nil {
				return undrainPlan{}, fmt.Errorf("check %s %q: %w", it.Kind, it.Name, err)
			}
		} else {
			it.Action, it.Reason = undrainSkip, "stays where it is (no --bring-back)"
		}
		plan.Items = append(plan.Items, it)
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		return undrainPlan{}, fmt.Errorf("hash plan: %w", err)
	}
	sum := sha256.Sum256(raw)
	plan.Hash = hex.EncodeToString(sum[:])[:12]
	return plan, nil
}

func undrainKindRank(kind string) int {
	if kind == "database" {
		return 0
	}
	return 1
}

// checkUndrainItem marks an item skipped unless it is still where this drain put it and
// the server would move it back. cordoned ignores the refusal that reopening removes.
func checkUndrainItem(ctx context.Context, client *apiclient.Client, it *undrainItem, cordoned bool) error {
	skip := func(reason string) { it.Action, it.Reason = undrainSkip, reason }
	p, err := client.PreviewMove(ctx, it.Kind, it.Name, it.To)
	if isNotFound(err) {
		skip("no longer exists")
		return nil
	}
	if err != nil {
		return err
	}
	if p.FromNodeID == p.ToNodeID {
		skip("already back")
		return nil
	}
	if p.FromNodeID != it.From {
		skip("moved again since the drain, now on " + nodeLabel(p.FromNodeID))
		return nil
	}
	later, err := client.ListNodeMoves(ctx, it.Kind, it.Name, "succeeded")
	if err != nil {
		return fmt.Errorf("list moves: %w", err)
	}
	if len(later) > 0 && later[0].ID != it.drainMoveID {
		skip("moved again since the drain")
		return nil
	}
	reopenFixes := cordoned && strings.HasSuffix(p.Refusal, " is cordoned")
	if !p.Allowed && !reopenFixes {
		skip(p.Refusal)
	}
	return nil
}

// bringBackItems runs the planned moves one at a time, rechecking each, and stops at the first failure.
func bringBackItems(ctx context.Context, client *apiclient.Client, plan *undrainPlan, timeout, interval time.Duration, progress io.Writer) error {
	for i := range plan.Items {
		it := &plan.Items[i]
		if it.Action != undrainMove {
			continue
		}
		label := it.Kind + " " + it.Name
		if err := checkUndrainItem(ctx, client, it, false); err != nil {
			return fmt.Errorf("stopped before %s: %w", label, err)
		}
		if it.Action != undrainMove {
			it.Status = "not started"
			return fmt.Errorf("stopped before %s: %s", label, it.Reason)
		}
		_, _ = fmt.Fprintf(progress, "moving %s back\n", label)
		m, err := client.StartMove(ctx, it.Kind, it.Name, it.To)
		if err != nil {
			it.Status = "not started"
			return fmt.Errorf("stopped: start move of %s: %w", label, err)
		}
		it.MoveID, it.Status = m.ID, m.Status
		m, err = pollUntil(ctx, timeout, interval, m, func(ctx context.Context) (apiclient.NodeMoveResource, error) {
			return client.GetNodeMove(ctx, it.MoveID)
		}, apiclient.NodeMoveResource.Done)
		it.Status = m.Status
		if err != nil {
			return fmt.Errorf("stopped: wait for move %s of %s: %w", it.MoveID, label, err)
		}
		if m.Status != "succeeded" {
			return fmt.Errorf("stopped: move %s of %s ended %s: %s", it.MoveID, label, m.Status, m.Error)
		}
	}
	return nil
}

func printUndrainPlan(out io.Writer, p undrainPlan) {
	state := "already open"
	if p.Cordoned {
		state = "cordoned -> open for new work"
	}
	_, _ = fmt.Fprintf(out, "undo drain %s of node %s (plan %s)\nserver: %s\n", p.DrainID, p.NodeID, p.Hash, state)
	if len(p.Items) == 0 {
		_, _ = fmt.Fprintln(out, "that drain moved nothing")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KIND\tNAME\tNOW ON\tBACK TO\tPLAN")
	for _, it := range p.Items {
		what := it.Action
		if it.Reason != "" {
			what += ": " + it.Reason
		} else if it.Stateful {
			what += ": stops it and copies its data"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", it.Kind, it.Name, nodeLabel(it.From), nodeLabel(it.To), what)
	}
	_ = tw.Flush()
}

func printUndrainResult(out io.Writer, prog string, p undrainPlan) {
	if p.Cordoned {
		_, _ = fmt.Fprintf(out, "node %s is open for new work\n", p.NodeID)
	}
	for _, it := range p.Items {
		switch {
		case it.Status != "":
			_, _ = fmt.Fprintf(out, "%s %s: %s\n", it.Kind, it.Name, it.Status)
		case p.BringBack && it.Action == undrainSkip:
			_, _ = fmt.Fprintf(out, "%s %s: skipped: %s\n", it.Kind, it.Name, it.Reason)
		}
	}
	if !p.BringBack && len(p.Items) > 0 {
		_, _ = fmt.Fprintf(out, "%d item(s) stay away; to move them back: %s nodes undrain %s --bring-back\n", len(p.Items), prog, p.NodeID)
	}
}

func nodesUndrainUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes undrain <id> [--bring-back] [--dry-run] [--yes] [--plan HASH] [flags]

Reverses the newest finished drain of <id>. It shows the plan, asks, then
reopens the server for new work. With --bring-back it also moves what that
drain moved away, databases first, one verified move at a time, and stops at
the first failure. Anything moved again since the drain, or deleted, is
skipped. Moving stateful resources back stops them and copies their data.

Flags:
  --bring-back             also move back what the drain moved away
  --dry-run                show the plan, change nothing
  --yes                    do not ask for confirmation (required without a terminal)
  --plan string            refuse unless the plan still has this hash
  --timeout duration       how long to wait for each move (default 30m)
  --poll-interval duration how often to poll a move (default 3s)
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string         control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string         named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                   print the result as JSON to stdout
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
