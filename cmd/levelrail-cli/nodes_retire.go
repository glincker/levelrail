package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// nodeRetirePlan is what the user confirms, and the result once it ran.
type nodeRetirePlan struct {
	NodeID   string                    `json:"node_id"`
	NodeName string                    `json:"node_name"`
	Target   string                    `json:"target,omitempty"`
	Drain    apiclient.NodeDrainPlan   `json:"drain"`
	Check    apiclient.NodeRetireCheck `json:"check"`
	// Blockers stop the run before anything changes.
	Blockers []string `json:"blockers"`
	PlanID   string   `json:"plan_id"`

	CloudServerDestroyed bool `json:"cloud_server_destroyed"`
	NodeRemoved          bool `json:"node_removed"`

	schedulable bool
}

type nodeRetireOpts struct {
	target, confirm, planID string
	apply, dryRun           bool
	timeout, interval       time.Duration
	// flags repeat the server choice in printed commands.
	flags []string
}

func runNodesRetire(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 56eb2cccdae5
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes retire", "print the plan or the result as JSON to stdout and nothing else", stderr)
	var o nodeRetireOpts
	fs.StringVar(&o.target, "target", "", "node id to move everything to (default: the scheduler spreads)")
	fs.BoolVar(&o.apply, "apply", false, "carry the plan out after you type the node name")
	fs.BoolVar(&o.dryRun, "dry-run", false, "only show the plan (the default)")
	fs.StringVar(&o.confirm, "confirm", "", "must equal the node name, instead of typing it; needs --plan")
	fs.StringVar(&o.planID, "plan", "", "plan id printed with the plan; refused when anything in it changed since")
	fs.DurationVar(&o.timeout, "timeout", 30*time.Minute, "how long to wait for the drain")
	fs.DurationVar(&o.interval, "poll-interval", 3*time.Second, "how often to look at the drain")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesRetireUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "nodes retire", "node id")
	if !ok {
		return exitUsage
	}
	if o.apply && o.dryRun {
		_, _ = fmt.Fprintln(stderr, "pass --apply or --dry-run, not both")
		return exitUsage
	}
	if !o.apply && (o.confirm != "" || o.planID != "") {
		_, _ = fmt.Fprintln(stderr, "--confirm and --plan need --apply")
		return exitUsage
	}
	o.flags = goBackFlags(apiURLFlag, profileFlag)
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, err) }
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	plan, err := planNodeRetire(ctx, client, id, o.target)
	if isNotFound(err) {
		if p, found := retiredProvision(ctx, client, id); found {
			plan = nodeRetirePlan{NodeID: id, NodeName: p.Name, Blockers: []string{}, CloudServerDestroyed: true, NodeRemoved: true}
			return writeScheduledTaskResult(stdout, stderr, of, plan, func() {
				_, _ = fmt.Fprintf(stdout, "node %s is already retired: its %s server was destroyed and the node is gone\n", id, p.Provider)
			})
		}
	}
	if err != nil {
		return fail(err)
	}
	if !o.apply {
		return writeScheduledTaskResult(stdout, stderr, of, plan, func() {
			printNodeRetirePlan(stdout, plan)
			printRetireLeftovers(stdout, prog, plan, o.flags)
			_, _ = fmt.Fprintf(stdout, "plan id: %s\nnothing was changed\n", plan.PlanID)
			if len(plan.Blockers) == 0 {
				_, _ = fmt.Fprintf(stdout, "to go on: %s\n", o.command(prog, id))
			}
		})
	}
	printNodeRetirePlan(stderr, plan)
	printRetireLeftovers(stderr, prog, plan, o.flags)
	if len(plan.Blockers) > 0 {
		return fail(newValidationError("node %q was not retired and nothing was changed: %s", id, strings.Join(plan.Blockers, "; ")))
	}
	if err := confirmNodeRetire(plan, o, os.Stdin, stderr); err != nil {
		return fail(err)
	}
	// The prompt can stay open for long, so what was confirmed is read again.
	now, err := planNodeRetire(ctx, client, id, o.target)
	if err != nil {
		return fail(err)
	}
	if now.PlanID != plan.PlanID {
		return fail(newValidationError("the server changed since the plan was shown, so nothing was done: run the command again"))
	}
	if err := applyNodeRetire(ctx, client, prog, &plan, o, stderr); err != nil {
		code := fail(err)
		if errors.As(err, new(*nodeRetireStop)) {
			return exitAPIError
		}
		return code
	}
	return writeScheduledTaskResult(stdout, stderr, of, plan, func() {
		if plan.Check.CloudServer != nil {
			_, _ = fmt.Fprintf(stdout, "%s is retired: the %s server %s is destroyed and the node is removed\n", plan.NodeName, plan.Check.CloudServer.Provider, plan.Check.CloudServer.ServerID)
			return
		}
		_, _ = fmt.Fprintf(stdout, "%s is removed from this control plane. The machine itself still runs and may still be billed: switch it off where you got it.\n", plan.NodeName)
	})
}

func (o nodeRetireOpts) command(prog, id string) string {
	argv := []string{prog, "nodes", "retire", id, "--apply"}
	if o.target != "" {
		argv = append(argv, "--target", o.target)
	}
	return quoteArgv(append(argv, o.flags...))
}

func planNodeRetire(ctx context.Context, client *Client, id, target string) (nodeRetirePlan, error) {
	plan := nodeRetirePlan{NodeID: id, Target: target, Blockers: []string{}}
	node, err := client.GetNode(ctx, id)
	if err != nil {
		return plan, fmt.Errorf("get node %q: %w", id, err)
	}
	if node.IsLocal {
		return plan, newValidationError("node %q runs this control plane, so it cannot be retired", id)
	}
	if plan.Drain, err = client.GetNodeRetirePlan(ctx, id, target); err != nil {
		return plan, fmt.Errorf("check what is on node %q: %w", id, err)
	}
	if plan.Drain.Retire == nil {
		return plan, newValidationError("this control plane cannot check whether a server is empty: upgrade it first")
	}
	plan.Check, plan.Drain.Retire = *plan.Drain.Retire, nil
	plan.schedulable = node.Schedulable
	if plan.NodeName = node.Name; plan.NodeName == "" {
		plan.NodeName = id
	}
	plan.Blockers = nodeRetireBlockers(plan)
	// Sizes of volumes in use change all the time, so they are shown but not part of what is confirmed.
	hashed := plan
	hashed.Check.Volumes = slices.Clone(plan.Check.Volumes)
	for i := range hashed.Check.Volumes {
		hashed.Check.Volumes[i].SizeBytes = nil
	}
	raw, err := json.Marshal(hashed)
	if err != nil {
		return plan, fmt.Errorf("build plan id: %w", err)
	}
	sum := sha256.Sum256(raw)
	plan.PlanID = hex.EncodeToString(sum[:8])
	return plan, nil
}

func nodeRetireBlockers(plan nodeRetirePlan) []string {
	out := []string{}
	c := plan.Check
	for _, it := range plan.Drain.Items {
		if it.TargetNode == nil {
			out = append(out, fmt.Sprintf("%s %s stays on the server: %s", it.Kind, it.Name, it.Reason))
		}
	}
	for _, r := range c.Replicas {
		out = append(out, fmt.Sprintf("app %s keeps a replica on the server, which a drain does not move", r))
	}
	for _, s := range []string{c.Moving, c.CloudProblem} {
		if s != "" {
			out = append(out, s)
		}
	}
	if c.CloudServer != nil && c.CloudServer.Gone {
		return out
	}
	if c.Unverified != "" {
		return append(out, "the server could not be checked: "+c.Unverified)
	}
	// While something still has to move, its own containers and volumes are expected.
	settled := len(plan.Drain.Items) == 0
	if settled && len(c.Containers) > 0 {
		out = append(out, "containers are still on the server: "+strings.Join(c.Containers, ", "))
	}
	for _, v := range c.Volumes {
		switch {
		case v.MovedFrom != "":
			out = append(out, fmt.Sprintf("volume %s is the old copy left when %s moved away", v.Name, v.MovedFrom))
		case settled:
			out = append(out, fmt.Sprintf("volume %s is still on the server", v.Name))
		}
	}
	return out
}

// retiredProvision reports a cloud server that was destroyed for a node that is gone.
func retiredProvision(ctx context.Context, client *Client, id string) (nodeProvisionResource, bool) {
	rows, err := client.ListNodeProvisions(ctx)
	if err != nil {
		return nodeProvisionResource{}, false
	}
	var done nodeProvisionResource
	for _, p := range rows {
		if p.NodeID != id {
			continue
		}
		if p.Status != nodeProvisionDestroyed {
			return nodeProvisionResource{}, false
		}
		done = p
	}
	return done, done.ID != ""
}

const (
	nodeProvisionDestroyed  = "destroyed"
	nodeProvisionDestroying = "destroying"
)

func confirmNodeRetire(plan nodeRetirePlan, o nodeRetireOpts, stdin *os.File, stderr io.Writer) error {
	if o.planID != "" && o.planID != plan.PlanID {
		return newValidationError("--plan %q is not the current plan, the server changed: look at it again without --apply", o.planID)
	}
	if o.confirm != "" {
		if o.planID == "" {
			return newValidationError("--confirm needs --plan with the id printed with the plan")
		}
		if o.confirm != plan.NodeName {
			return newValidationError("--confirm %q does not match node name %q", o.confirm, plan.NodeName)
		}
		return nil
	}
	if ciMode || !isTerminal(stdin) {
		return newValidationError("retiring a server needs confirmation but input is disabled: look at the plan, then pass --confirm %s --plan ID", quoteArgv([]string{plan.NodeName}))
	}
	return askNodeName(plan.NodeName, stdin, stderr)
}

func askNodeName(name string, stdin io.Reader, stderr io.Writer) error {
	_, _ = fmt.Fprintf(stderr, "This cannot be undone.\nType %q to confirm: ", name)
	var line string
	if _, err := fmt.Fscanln(stdin, &line); err != nil || line != name {
		return newValidationError("confirmation does not match node name %q, nothing was changed", name)
	}
	return nil
}

// nodeRetireStop is a run that stopped on what the server said, so it must not exit like a network failure.
type nodeRetireStop struct{ msg string }

func (e *nodeRetireStop) Error() string { return e.msg }

func stopRetire(format string, args ...any) error {
	return &nodeRetireStop{msg: fmt.Sprintf(format, args...)}
}

// applyNodeRetire drains, checks again, then destroys. It stops at the first doubt, and every error says what was already done.
func applyNodeRetire(ctx context.Context, client *Client, prog string, plan *nodeRetirePlan, o nodeRetireOpts, stderr io.Writer) error {
	id, shown := plan.NodeID, plan.Check.CloudServer
	again := o.command(prog, id)
	kept := func(why error) error {
		server := "The server was not destroyed"
		if shown != nil && shown.Gone {
			server = "The node was not removed"
		}
		return fmt.Errorf("%w. %s and node %s takes no new apps; fix this, then run: %s", why, server, id, again)
	}
	if plan.schedulable || plan.Drain.Moves > 0 {
		if err := drainForRetire(ctx, client, id, o, stderr); err != nil {
			return kept(err)
		}
	}
	now, err := planNodeRetire(ctx, client, id, o.target)
	if err != nil {
		return kept(fmt.Errorf("the server could not be checked after the drain: %w", err))
	}
	if now.schedulable {
		return kept(stopRetire("the node was opened for new apps again"))
	}
	if len(now.Drain.Items) > 0 {
		return kept(stopRetire("%d item(s) are still placed on the server", len(now.Drain.Items)))
	}
	if len(now.Blockers) > 0 {
		printRetireLeftovers(stderr, prog, now, o.flags)
		return kept(stopRetire("%s", strings.Join(now.Blockers, "; ")))
	}
	if !sameCloudServer(shown, now.Check.CloudServer) {
		return kept(stopRetire("the cloud server is not the one that was shown"))
	}

	if shown != nil && !shown.Gone {
		p, err := client.RetireNodeProvision(ctx, shown.ProvisionID, id, shown.ServerID)
		if err == nil && p.Status == nodeProvisionDestroying {
			finish := append([]string{prog, "nodes", "provisions", "destroy", shown.ProvisionID}, o.flags...)
			return stopRetire("node %s is empty and takes no new apps, but its %s server %s is still being removed, so it may still be billed. To finish, which also removes the node, run: %s", id, shown.Provider, shown.ServerID, quoteArgv(finish))
		}
		if err == nil && p.Status != nodeProvisionDestroyed {
			err = stopRetire("its status is %q", p.Status)
		}
		if err != nil {
			return fmt.Errorf("node %s is empty and takes no new apps, but destroying its %s server %s is not confirmed, so it may still run and be billed: %w. To continue, run: %s", id, shown.Provider, shown.ServerID, err, again)
		}
	}
	plan.CloudServerDestroyed = shown != nil
	if err := removeRetiredNode(ctx, client, id, plan.CloudServerDestroyed); err != nil {
		done := "its machine was not touched"
		if plan.CloudServerDestroyed {
			done = "its cloud server is destroyed"
		}
		return fmt.Errorf("node %s is drained and %s, but its record could not be removed: %w. To continue, run: %s", id, done, err, again)
	}
	plan.NodeRemoved = true
	return nil
}

func drainForRetire(ctx context.Context, client *Client, id string, o nodeRetireOpts, stderr io.Writer) error {
	d, err := client.StartNodeDrain(ctx, id, o.target)
	if err != nil {
		return fmt.Errorf("the drain did not start: %w", err)
	}
	// Without the multi node runner the drain is done in the request and has no id to follow.
	if d.ID == "" {
		return nil
	}
	_, _ = fmt.Fprintf(stderr, "drain %s is running\n", d.ID)
	drainID := d.ID
	d, err = pollUntil(ctx, o.timeout, o.interval, d, func(ctx context.Context) (apiclient.NodeDrainResource, error) {
		return client.GetNodeDrain(ctx, drainID)
	}, apiclient.NodeDrainResource.Done)
	if err != nil {
		return fmt.Errorf("drain %s: %w", drainID, err)
	}
	printDrainHuman(stderr, d, true)
	if d.Status != "succeeded" || len(d.Blocked) > 0 {
		return stopRetire("drain %s ended as %s", d.ID, d.Status)
	}
	return nil
}

// removeRetiredNode deletes the record. A destroy removes it too, so a missing record is success there.
func removeRetiredNode(ctx context.Context, client *Client, id string, destroyed bool) error {
	if destroyed {
		if _, err := client.GetNode(ctx, id); isNotFound(err) {
			return nil
		}
	}
	if err := client.DeleteNode(ctx, id); err != nil {
		return err
	}
	_, err := client.GetNode(ctx, id)
	switch {
	case isNotFound(err):
		return nil
	case err != nil:
		return fmt.Errorf("could not confirm that it is gone: %w", err)
	}
	return stopRetire("the control plane still lists it")
}

func sameCloudServer(a, b *apiclient.RetireCloudServer) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func printNodeRetirePlan(w io.Writer, plan nodeRetirePlan) {
	c := plan.Check
	_, _ = fmt.Fprintf(w, "retire %s (%s)\n", plan.NodeName, plan.NodeID)
	if len(plan.Drain.Items) == 0 {
		_, _ = fmt.Fprintln(w, "  1. stop new apps from landing on it; no app or database is placed there")
	} else {
		_, _ = fmt.Fprintln(w, "  1. stop new apps from landing on it, then move these away one at a time:")
		for _, it := range plan.Drain.Items {
			to := "stays: " + it.Reason
			if it.TargetNode != nil {
				to = "to " + it.TargetNode.Name
				if it.Method != "" {
					to += " (" + it.Method + ")"
				}
			}
			_, _ = fmt.Fprintf(w, "       %s %s %s\n", it.Kind, it.Name, to)
		}
	}
	_, _ = fmt.Fprintln(w, "  2. check that no app, database, container, or app- or db- volume is left, and stop if one is")
	switch s := c.CloudServer; {
	case s == nil:
		_, _ = fmt.Fprintln(w, "  3. remove the node record. Levelrail has no cloud server on record for it, so the machine is not touched: it still runs and may still be billed")
	case s.Gone:
		_, _ = fmt.Fprintf(w, "  3. remove the node record. Its %s server %s is already destroyed\n", s.Provider, s.ServerID)
	default:
		_, _ = fmt.Fprintf(w, "  3. destroy the %s server %s (id %s, %s, %s) and everything on its disk, then remove the node\n", s.Provider, s.Name, s.ServerID, s.Region, s.IPAddress)
	}
	if c.Unverified == "" && (len(c.Containers) > 0 || len(c.Volumes) > 0) {
		_, _ = fmt.Fprintln(w, "  on the server now:")
		for _, n := range c.Containers {
			_, _ = fmt.Fprintf(w, "       container %s\n", n)
		}
		for _, v := range c.Volumes {
			_, _ = fmt.Fprintf(w, "       volume %s%s\n", v.Name, volumeSizeNote(v.SizeBytes))
		}
		if plan.Drain.Moves > 0 && len(c.Volumes) > 0 {
			_, _ = fmt.Fprintln(w, "  a move leaves the old copy of its data here, so this stops after the drain until you have removed those copies")
		}
	}
	fate := "left on the machine"
	if c.CloudServer != nil {
		fate = "destroyed with the server"
	}
	_, _ = fmt.Fprintf(w, "  not listed, and %s: volumes whose name does not start with app- or db- (such as dbcopy- read copies and AI model caches), and files outside Docker\n", fate)
	for _, b := range plan.Blockers {
		_, _ = fmt.Fprintf(w, "  blocked: %s\n", b)
	}
}

func volumeSizeNote(size *int64) string {
	if size == nil {
		return " (size unknown)"
	}
	return fmt.Sprintf(" (%d bytes)", *size)
}

// printRetireLeftovers says how to clear what is left. It never removes data itself.
func printRetireLeftovers(w io.Writer, prog string, plan nodeRetirePlan, flags []string) {
	var apps []string
	other := false
	for _, v := range plan.Check.Volumes {
		switch {
		case strings.HasPrefix(v.MovedFrom, "app/"):
			apps = append(apps, v.Name)
		case v.MovedFrom != "" || len(plan.Drain.Items) == 0:
			other = true
		}
	}
	if len(apps) > 0 {
		argv := append([]string{prog, "volumes-orphaned-cleanup", "--node", plan.NodeID, "--names", strings.Join(apps, ",")}, flags...)
		_, _ = fmt.Fprintf(w, "after you have checked the moved apps, remove their old copies with:\n  %s\n", quoteArgv(argv))
	}
	if other {
		_, _ = fmt.Fprintln(w, "the other volumes hold database data or are not known to be copies: check them, then remove them on the server itself with docker volume rm")
	}
}

func nodesRetireUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes retire <id> [--target NODE-ID] [flags]
  %[1]s nodes retire <id> --apply [--target NODE-ID] [flags]

Takes a server out of use: moves its apps and databases away, checks that
nothing is left, then destroys the cloud server, or only removes the node when
Levelrail did not create the server.

Without --apply it shows the plan and changes nothing. With --apply you type the
node name to go on. In a script pass --apply --confirm NAME --plan ID.

A cloud server is destroyed only when all of this is true:
  - Levelrail created it, its record names this node, and the node's agent
    connects from the address the provider gave that server
  - no app, database, model, read copy or replica is on it
  - its agent answers, and lists no container but itself and no app- or db- volume
  - the provider confirms the server under its recorded id and address

Other volumes are not listed and do not stop it: dbcopy- volumes of old read
copies, AI model caches, and volumes you made by hand. A volume in use shows
through its container. Copy what you need first, it goes with the server.

Old copies of moved data count as volumes. Check the moved apps and databases,
remove the copies, then run the command again. If a step fails, the message says
what was already done, and running the same command again goes on from there.

Flags:
  --target string          node id to move everything to (default: the scheduler spreads)
  --dry-run                only show the plan (the default)
  --apply                  carry the plan out after you type the node name
  --confirm string         must equal the node name, instead of typing it; needs --plan
  --plan string            plan id printed with the plan; refused when anything in it changed since
  --timeout duration       how long to wait for the drain (default 30m)
  --poll-interval duration how often to look at the drain (default 3s)
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string         control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string         named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                   print the plan or the result as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
