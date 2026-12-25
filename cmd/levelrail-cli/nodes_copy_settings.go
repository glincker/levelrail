package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/nodescale"
	"github.com/glincker/levelrail/internal/placement"
)

const (
	copySecLabels     = "labels"
	copySecTaints     = "taints"
	copySecThresholds = "thresholds"
	copySecReserve    = "reserve"
)

const (
	copyToCopy     = "to_copy"
	copyCopied     = "copied"
	copySame       = "same"
	copyKept       = "kept"
	copyLeftOut    = "left_out"
	copyHeldBack   = "held_back"
	copyChanged    = "changed_since_plan"
	copyRefused    = "refused"
	copyUnclear    = "unclear"
	copyNotChecked = "not_checked"
	copyNotTried   = "not_tried"
)

// Labels that describe or identify one machine, or that the system sets itself.
var copyMachineLabels = []string{
	placement.LabelRegion, placement.LabelZone, placement.LabelProvider, "cloud",
	"arch", "os", "hostname", "host", "gpu", "name", "ip", "address", "instance-id",
	"builder.owner", "builder.team", "build_runner",
}

type copyNode struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type copyItem struct {
	Setting string `json:"setting"`
	Name    string `json:"name,omitempty"`
	Before  string `json:"before,omitempty"`
	After   string `json:"after,omitempty"`
	Status  string `json:"status"`
	Detail  string `json:"detail,omitempty"`

	// Unsanitized key and values: what is sent and compared.
	key, old, want string
}

type copyNotCopied struct {
	Setting string `json:"setting"`
	Why     string `json:"why"`
}

type copyResult struct {
	DryRun       bool            `json:"dry_run"`
	From         copyNode        `json:"from"`
	To           copyNode        `json:"to"`
	AppsOnTarget []string        `json:"apps_on_target"`
	AppsChecked  bool            `json:"apps_on_target_checked"`
	Changes      []copyItem      `json:"changes"`
	NotCopied    []copyNotCopied `json:"not_copied"`
	Stopped      string          `json:"stopped,omitempty"`
	targetID     string
}

// copySection reads one kind of setting as name to value and writes some of them on top of what is there.
type copySection struct {
	name  string
	batch bool
	read  func(ctx context.Context, id string) (map[string]string, error)
	write func(ctx context.Context, id string, current, updates map[string]string) error
	show  func(name, value string) string
}

func copyShowPlain(_, value string) string {
	// ref: 826fb940eb60
	if value == "" {
		return "none"
	}
	return sanitizeServerText(value)
}

func copySections(client *Client) []copySection {
	var defaults apiclient.NodeThresholdValues
	return []copySection{
		{
			name: copySecLabels, batch: true, show: copyShowPlain,
			read: func(ctx context.Context, id string) (map[string]string, error) {
				res, err := client.GetNodeLabels(ctx, id)
				return res.Labels, err
			},
			write: func(ctx context.Context, id string, current, updates map[string]string) error {
				next := map[string]string{}
				maps.Copy(next, current)
				maps.Copy(next, updates)
				_, err := client.SetNodeLabels(ctx, id, next)
				return err
			},
		},
		{
			name: copySecTaints, batch: true, show: copyShowPlain,
			read: func(ctx context.Context, id string) (map[string]string, error) {
				res, err := client.GetNodeTaints(ctx, id)
				out := map[string]string{}
				for _, t := range res.Taints {
					out[t.Key+":"+t.Effect] = formatTaint(t)
				}
				return out, err
			},
			write: func(ctx context.Context, id string, current, updates map[string]string) error {
				taints, err := copyTaintSet(current, updates)
				if err != nil {
					return err
				}
				_, err = client.SetNodeTaints(ctx, id, taints)
				return err
			},
		},
		{
			name: copySecThresholds, batch: true,
			read: func(ctx context.Context, id string) (map[string]string, error) {
				res, err := client.GetNodeThresholds(ctx, id)
				if err != nil {
					return nil, err
				}
				defaults = res.Defaults
				out := map[string]string{}
				for name, v := range copyThresholdFields(&res.Override) {
					if *v != nil {
						out[name] = strconv.Itoa(**v)
					}
				}
				return out, nil
			},
			write: func(ctx context.Context, id string, current, updates map[string]string) error {
				var next apiclient.NodeThresholdValues
				for name, dst := range copyThresholdFields(&next) {
					raw, ok := updates[name]
					if !ok {
						raw = current[name]
					}
					if err := applyThresholdFlag(raw, dst); err != nil {
						return err
					}
				}
				_, err := client.SetNodeThresholds(ctx, id, next)
				return err
			},
			show: func(name, value string) string {
				if value != "" {
					return sanitizeServerText(value) + "%"
				}
				if d := *copyThresholdFields(&defaults)[name]; d != nil {
					return fmt.Sprintf("default (%d%%)", *d)
				}
				return "default"
			},
		},
		{
			name: copySecReserve,
			read: func(ctx context.Context, id string) (map[string]string, error) {
				res, err := client.ListNodeReservations(ctx, id)
				out := map[string]string{}
				for _, r := range res.Reservations {
					out[r.Purpose] = fmt.Sprintf("%d/%d", r.CPUMilli, r.MemoryBytes)
				}
				return out, err
			},
			write: func(ctx context.Context, id string, _, updates map[string]string) error {
				for purpose, value := range updates {
					cpu, mem := copyReservation(value)
					if _, err := client.SetNodeReservation(ctx, id, purpose, cpu, mem); err != nil {
						return err
					}
				}
				return nil
			},
			show: func(_, value string) string {
				if value == "" {
					return "none"
				}
				cpu, mem := copyReservation(value)
				return fmt.Sprintf("%dm CPU, %d MiB", cpu, mem/bytesPerMiB)
			},
		},
	}
}

func copyThresholdFields(v *apiclient.NodeThresholdValues) map[string]**int {
	return map[string]**int{"cpu": &v.CPUPercent, "memory": &v.MemoryPercent, "disk": &v.DiskPercent}
}

func copyReservation(value string) (cpu, mem int64) {
	c, m, _ := strings.Cut(value, "/")
	cpu, _ = strconv.ParseInt(c, 10, 64)
	mem, _ = strconv.ParseInt(m, 10, 64)
	return cpu, mem
}

func copyTaintSet(current, updates map[string]string) ([]apiclient.NodeTaint, error) {
	next := map[string]string{}
	maps.Copy(next, current)
	maps.Copy(next, updates)
	specs := make([]string, 0, len(next))
	for _, k := range slices.Sorted(maps.Keys(next)) {
		specs = append(specs, next[k])
	}
	return parseTaints(specs)
}

// copyStops reports an answer that every later call would get too.
func copyStops(err error) bool {
	var apiErr *apiError
	if !errors.As(err, &apiErr) {
		return false
	}
	switch apiErr.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests:
		return true
	}
	return false
}

// copySafeError keeps the error class for the exit code and cleans the server's text.
func copySafeError(err error) error {
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		return &apiError{StatusCode: apiErr.StatusCode, Message: sanitizeServerText(apiErr.Message), Code: apiErr.Code}
	}
	var valErr *validationError
	if errors.As(err, &valErr) {
		return newValidationError("%s", sanitizeServerText(valErr.Error()))
	}
	return errors.New(sanitizeServerText(err.Error()))
}

type copyRun struct {
	prog         string
	client       *Client
	sections     []copySection
	includeTaint bool
}

func runNodesCopySettings(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes copy-settings", "print one JSON document to stdout and nothing else", stderr)
	only := fs.String("only", "", "comma separated: labels, taints, thresholds, reserve")
	includeTaints := fs.Bool("include-taints", false, "copy taints too")
	dryRun := fs.Bool("dry-run", false, "print the plan and change nothing")
	yes := fs.Bool("yes", false, "do not ask for confirmation")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, nodesSimpleUsage(prog, "copy-settings <from> <to> [--only labels,thresholds,reserve,taints] [--include-taints] [--dry-run] [--yes]",
			"Copies labels, alert threshold overrides and reserved capacity from one server to another.\nTaints only with --include-taints. Nothing that exists only on the target is removed."))
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	refs, ok := requireArgs(fs, stderr, prog, "nodes copy-settings", "a source and a target server", 2)
	if !ok {
		return exitUsage
	}
	wanted, err := copyWanted(*only, *includeTaints)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	ctx := context.Background()
	run := copyRun{prog: prog, client: apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv), includeTaint: *includeTaints}
	for _, sec := range copySections(run.client) {
		if wanted[sec.name] {
			run.sections = append(run.sections, sec)
		}
	}
	res, err := run.plan(ctx, refs[0], refs[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, copySafeError(err))
	}
	res.DryRun = *dryRun

	planned := 0
	for _, it := range res.Changes {
		if it.Status == copyToCopy {
			planned++
		}
	}
	var stopErr error
	if planned > 0 && !*dryRun {
		printCopySettings(stderr, res)
		question := fmt.Sprintf("Apply %d change(s) to %s", planned, res.To.Name)
		if err := confirmAction(stdinSource, stderr, question, *yes, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		stopErr = run.apply(ctx, &res)
	}

	if rc := writeScheduledTaskResult(stdout, stderr, of, res, func() { printCopySettings(stdout, res) }); rc != exitOK {
		return rc
	}
	if stopErr != nil {
		return exitCodeForError(stopErr)
	}
	return copyExitCode(res)
}

func copyExitCode(res copyResult) int {
	has := func(states ...string) bool {
		return slices.ContainsFunc(res.Changes, func(it copyItem) bool { return slices.Contains(states, it.Status) })
	}
	switch {
	case has(copyRefused, copyUnclear, copyNotChecked, copyNotTried):
		return exitAPIError
	case !res.DryRun && has(copyHeldBack, copyChanged):
		return exitCheckFailed
	}
	return exitOK
}

func copyWanted(only string, includeTaints bool) (map[string]bool, error) {
	all := []string{copySecLabels, copySecTaints, copySecThresholds, copySecReserve}
	out := map[string]bool{}
	if only == "" {
		for _, s := range all {
			out[s] = true
		}
		return out, nil
	}
	for _, s := range strings.Split(only, ",") {
		s = strings.TrimSpace(s)
		if !slices.Contains(all, s) {
			return nil, newValidationError("--only takes labels, taints, thresholds or reserve, got %q", s)
		}
		out[s] = true
	}
	if out[copySecTaints] != includeTaints {
		return nil, newValidationError("taints are copied only with --include-taints, and --only must then list taints")
	}
	return out, nil
}

func findCopyNode(nodes []apiclient.NodeResource, ref string) (apiclient.NodeResource, error) {
	var found []apiclient.NodeResource
	for _, n := range nodes {
		if n.ID == ref {
			return n, nil
		}
		if n.Name == ref {
			found = append(found, n)
		}
	}
	switch len(found) {
	case 0:
		return apiclient.NodeResource{}, newValidationError("unknown server %q: see \"nodes list\"", sanitizeServerText(ref))
	case 1:
		return found[0], nil
	}
	return apiclient.NodeResource{}, newValidationError("%d servers are named %q: pass the id", len(found), sanitizeServerText(ref))
}

// appsOn names what runs on a server; checked is false when that could not be read.
func (c copyRun) appsOn(ctx context.Context, id string) (names []string, checked bool, err error) {
	res, err := c.client.ListNodeResources(ctx, id)
	if err != nil {
		if copyStops(err) {
			return nil, false, err
		}
		return []string{}, false, nil
	}
	names = []string{}
	for _, r := range res.Resources {
		names = append(names, sanitizeServerText(r.Kind+" "+r.Name))
	}
	slices.Sort(names)
	return names, true, nil
}

func (c copyRun) plan(ctx context.Context, fromRef, toRef string) (copyResult, error) {
	res := copyResult{Changes: []copyItem{}}
	nodes, err := c.client.ListNodes(ctx)
	if err != nil {
		return res, fmt.Errorf("list nodes: %w", err)
	}
	from, err := findCopyNode(nodes, fromRef)
	if err != nil {
		return res, err
	}
	to, err := findCopyNode(nodes, toRef)
	if err != nil {
		return res, err
	}
	if from.ID == to.ID {
		return res, newValidationError("source and target are the same server")
	}
	res.targetID = to.ID
	res.From = copyNode{ID: sanitizeServerText(from.ID), Name: sanitizeServerText(from.Name)}
	res.To = copyNode{ID: sanitizeServerText(to.ID), Name: sanitizeServerText(to.Name)}
	res.NotCopied = copyNeverCopied(c.prog, res.From.ID, res.To.ID)
	if res.AppsOnTarget, res.AppsChecked, err = c.appsOn(ctx, to.ID); err != nil {
		return res, fmt.Errorf("read what runs on the target: %w", err)
	}

	for _, sec := range c.sections {
		src, err := sec.read(ctx, from.ID)
		var dst map[string]string
		if err == nil {
			dst, err = sec.read(ctx, to.ID)
		}
		if err != nil {
			if copyStops(err) {
				return res, fmt.Errorf("read %s: %w", sec.name, err)
			}
			res.Changes = append(res.Changes, copyItem{Setting: sec.name, Status: copyNotChecked, Detail: sanitizeServerText(err.Error())})
			continue
		}
		res.Changes = append(res.Changes, c.diff(sec, src, dst)...)
	}
	c.holdBackNoExecute(&res)
	c.checkPoolChange(&res)
	if err := c.addShares(ctx, &res); err != nil {
		return res, fmt.Errorf("read capacity: %w", err)
	}
	return res, nil
}

func (c copyRun) diff(sec copySection, src, dst map[string]string) []copyItem {
	names := slices.Collect(maps.Keys(src))
	for k := range dst {
		if _, ok := src[k]; !ok {
			names = append(names, k)
		}
	}
	slices.Sort(names)
	out := make([]copyItem, 0, len(names))
	for _, k := range names {
		want, old := src[k], dst[k]
		it := copyItem{Setting: sec.name, Name: sanitizeServerText(k), Before: sec.show(k, old), key: k, old: old, want: want}
		it.After, it.Status = sec.show(k, want), copyToCopy
		switch {
		case want == "":
			it.After, it.Status, it.Detail = it.Before, copyKept, "only on the target"
		case sec.name == copySecLabels && slices.Contains(copyMachineLabels, k):
			it.After, it.Status, it.Detail = it.Before, copyLeftOut, "describes one server"
		case sec.name == copySecLabels && k == nodescale.LabelAutoscale:
			// It opts a server into being destroyed when idle, so it is never copied.
			it.After, it.Status, it.Detail = it.Before, copyLeftOut, "lets the autoscaler destroy an idle server"
		case want == old:
			it.Status = copySame
		case sec.name == copySecTaints && !c.includeTaint:
			it.After, it.Status, it.Detail = it.Before, copyLeftOut, "pass --include-taints"
		}
		out = append(out, it)
	}
	return out
}

// holdBackNoExecute keeps a NoExecute taint off a server that runs something, or may.
func (c copyRun) holdBackNoExecute(res *copyResult) {
	if res.AppsChecked && len(res.AppsOnTarget) == 0 {
		return
	}
	for i := range res.Changes {
		it := &res.Changes[i]
		if it.Setting != copySecTaints || it.Status != copyToCopy || !strings.HasSuffix(it.key, ":NoExecute") {
			continue
		}
		it.Status = copyHeldBack
		it.Detail = "NoExecute can move running apps away. " + c.taintCommand(res)
	}
}

// checkPoolChange never moves a server that ran untrusted pipelines into trusted builds.
func (c copyRun) checkPoolChange(res *copyResult) {
	for i := range res.Changes {
		it := &res.Changes[i]
		if it.Setting != copySecLabels || it.key != placement.PoolLabel || it.Status != copyToCopy {
			continue
		}
		if it.old != placement.PoolUntrusted {
			it.Detail = "changes which pipelines run here"
			continue
		}
		it.Status = copyHeldBack
		it.Detail = "this server ran untrusted pipelines. To change it yourself: " +
			sanitizeServerText(strings.Join([]string{c.prog, "nodes build-pool", res.To.ID, it.want}, " "))
	}
}

// taintCommand is the one command that sets the target's taints plus the source's, since it replaces the set.
func (c copyRun) taintCommand(res *copyResult) string {
	specs := map[string]string{}
	for _, it := range res.Changes {
		if it.Setting != copySecTaints {
			continue
		}
		if it.want != "" {
			specs[it.key] = it.want
		} else {
			specs[it.key] = it.old
		}
	}
	parts := []string{c.prog, "nodes taint", res.To.ID}
	for _, k := range slices.Sorted(maps.Keys(specs)) {
		parts = append(parts, specs[k])
	}
	return "To set it yourself: " + sanitizeServerText(strings.Join(parts, " "))
}

// addShares shows how much of the target each reservation holds back.
func (c copyRun) addShares(ctx context.Context, res *copyResult) error {
	wants := func(it copyItem) bool { return it.Setting == copySecReserve && it.Status == copyToCopy }
	if !slices.ContainsFunc(res.Changes, wants) {
		return nil
	}
	all, err := c.client.GetNodeAllocations(ctx)
	if err != nil {
		if copyStops(err) {
			return err
		}
		all = apiclient.NodeAllocations{}
	}
	total := map[string]int64{}
	for _, n := range all.Nodes {
		if n.NodeID != res.targetID {
			continue
		}
		for _, d := range n.Dimensions {
			if d.Allocatable != nil {
				total[d.Name] = *d.Allocatable
			}
		}
	}
	share := func(v, of int64) string {
		if of <= 0 {
			return "unknown"
		}
		return strconv.FormatInt(v*100/of, 10) + "%"
	}
	for i := range res.Changes {
		if it := &res.Changes[i]; wants(*it) {
			cpu, mem := copyReservation(it.want)
			it.Detail = fmt.Sprintf("share of the target: CPU %s, memory %s", share(cpu, total[placement.DimCPU]), share(mem, total[placement.DimMemory]))
		}
	}
	return nil
}

// apply writes one request at a time. A returned error means the run stopped.
func (c copyRun) apply(ctx context.Context, res *copyResult) error {
	for _, sec := range c.sections {
		var groups [][]int
		for i, it := range res.Changes {
			if it.Setting != sec.name || it.Status != copyToCopy {
				continue
			}
			if sec.batch && len(groups) > 0 {
				groups[0] = append(groups[0], i)
				continue
			}
			groups = append(groups, []int{i})
		}
		for _, group := range groups {
			if err := c.writeGroup(ctx, res, sec, group); err != nil {
				res.Stopped = fmt.Sprintf("at %s: %s", sec.name, sanitizeServerText(err.Error()))
				for i := range res.Changes {
					if res.Changes[i].Status == copyToCopy {
						res.Changes[i].Status, res.Changes[i].Detail = copyNotTried, "stopped after "+sec.name
					}
				}
				return err
			}
		}
	}
	return nil
}

func (c copyRun) mark(res *copyResult, group []int, status, detail string) {
	for _, i := range group {
		res.Changes[i].Status, res.Changes[i].Detail = status, detail
	}
}

// writeGroup reads again, sends what is unchanged since the plan, and never sends a write twice.
func (c copyRun) writeGroup(ctx context.Context, res *copyResult, sec copySection, group []int) error {
	current, err := sec.read(ctx, res.targetID)
	if err != nil {
		c.mark(res, group, copyNotChecked, "could not read it again, nothing sent: "+sanitizeServerText(err.Error()))
		if copyStops(err) {
			return err
		}
		return nil
	}
	var apps []string
	checked := true
	if sec.name == copySecTaints {
		if apps, checked, err = c.appsOn(ctx, res.targetID); err != nil {
			c.mark(res, group, copyNotChecked, "could not read what runs there, nothing sent")
			return err
		}
	}
	updates := map[string]string{}
	var send []int
	for _, i := range group {
		it := &res.Changes[i]
		switch {
		case current[it.key] == it.want:
			it.Status, it.Detail = copySame, "already set"
		case current[it.key] != it.old:
			it.Status, it.Detail = copyChanged, "now "+sec.show(it.key, current[it.key])+", left as it is"
		case sec.name == copySecTaints && strings.HasSuffix(it.key, ":NoExecute") && (!checked || len(apps) > 0):
			it.Status, it.Detail = copyHeldBack, "something runs on the target now. "+c.taintCommand(res)
		default:
			updates[it.key] = it.want
			send = append(send, i)
		}
	}
	if len(send) == 0 {
		return nil
	}
	err = sec.write(ctx, res.targetID, current, updates)
	if err == nil {
		for _, i := range send {
			res.Changes[i].Status = copyCopied
		}
		return nil
	}
	msg := sanitizeServerText(err.Error())
	var apiErr *apiError
	if errors.As(err, &apiErr) && (apiErr.StatusCode < http.StatusInternalServerError || apiErr.StatusCode == http.StatusNotImplemented) {
		c.mark(res, send, copyRefused, msg)
		if copyStops(err) {
			return err
		}
		return nil
	}
	// The write may have landed: read, never send it a second time.
	after, readErr := sec.read(ctx, res.targetID)
	for _, i := range send {
		it := &res.Changes[i]
		if readErr == nil && after[it.key] == it.want {
			it.Status, it.Detail = copyCopied, "confirmed by reading again"
		} else {
			it.Status, it.Detail = copyUnclear, "not sent again: "+msg
		}
	}
	if copyStops(readErr) {
		return readErr
	}
	return nil
}

func copyNeverCopied(prog, from, to string) []copyNotCopied {
	cmd := func(s string) string { return prog + " " + s }
	return []copyNotCopied{
		{"name, address, provider id", "they identify one server"},
		{"keys, certificates, join tokens", "they identify one server"},
		{"autoscale label", "it lets the autoscaler destroy an idle server"},
		{"cordon and drain state", "set it with " + cmd("nodes cordon "+to)},
		{"ssh guard and allow lists", "a copied list could lock you out: " + cmd("nodes ssh-guard "+to+" status")},
		{"firewall rules", "set them on the target"},
		{"maintenance windows", cmd("nodes maintenance list " + from)},
		{"failure policy", cmd("nodes failure-policy get " + from)},
		{"build tier and accepted workloads", cmd("nodes build-trust " + to + " <tier>")},
	}
}

func printCopySettings(out io.Writer, res copyResult) {
	_, _ = fmt.Fprintf(out, "settings of %s (%s) to %s (%s)\n", res.From.Name, res.From.ID, res.To.Name, res.To.ID)
	switch {
	case !res.AppsChecked:
		_, _ = fmt.Fprintln(out, "what runs on the target: not checked")
	case len(res.AppsOnTarget) == 0:
		_, _ = fmt.Fprintln(out, "nothing runs on the target")
	default:
		_, _ = fmt.Fprintf(out, "running on the target (label and taint changes can affect where these run): %s\n", strings.Join(res.AppsOnTarget, ", "))
	}
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "SETTING\tNAME\tNOW\tAFTER\tSTATUS\tNOTE")
	for _, it := range res.Changes {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", it.Setting, it.Name, it.Before, it.After, it.Status, it.Detail)
	}
	_ = w.Flush()
	_, _ = fmt.Fprintln(out, "not copied:")
	for _, n := range res.NotCopied {
		_, _ = fmt.Fprintf(out, "  %s: %s\n", n.Setting, n.Why)
	}
	if res.DryRun {
		_, _ = fmt.Fprintln(out, "dry run: nothing was changed")
	}
	if res.Stopped != "" {
		_, _ = fmt.Fprintf(out, "stopped %s\n", res.Stopped)
	}
}
