package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/schedulespread"
	"github.com/glincker/levelrail/kit/cronexpr"
)

const (
	spreadKeyPurpose = "schedule-spread"
	spreadBasis      = "starts"
)

// scheduleSpread applies plans by replaying each change on the full handler chain as the
// caller, so every schedule's own rights, locks, agent limits and audit row apply.
type scheduleSpread struct {
	rt    *Router
	inner http.Handler
	key   []byte
}

func newScheduleSpread(rt *Router) *scheduleSpread {
	// ref: be306952d4f4
	// Without a master key a plan only survives until restart.
	key := make([]byte, sha256.Size)
	_, _ = rand.Read(key)
	return &scheduleSpread{rt: rt, key: key}
}

func (sp *scheduleSpread) hash(rows []apiclient.SpreadRow) string {
	key := sp.key
	if d, ok := sp.rt.secrets.(interface{ DeriveKey(string) []byte }); ok {
		if derived := d.DeriveKey(spreadKeyPurpose); derived != nil {
			key = derived
		}
	}
	bound := make([][4]string, 0, len(rows))
	for _, r := range rows {
		bound = append(bound, [4]string{r.ID, r.Timezone, r.OldCron, r.NewCron})
	}
	raw, _ := json.Marshal(bound)
	mac := hmac.New(sha256.New, key)
	mac.Write(raw)
	return hex.EncodeToString(mac.Sum(nil))
}

func clockText(minute int) string { return fmt.Sprintf("%02d:%02d", minute/60, minute%60) }

// spreadPlan builds the pressure picture and the proposed times for the caller.
func (sp *scheduleSpread) plan(r *http.Request, req apiclient.SpreadPlanRequest) (apiclient.SpreadPlan, error) {
	rt, ctx, now := sp.rt, r.Context(), time.Now()
	window := req.Window
	if window == "" {
		window = rt.runtimeSettings.String(ctx, runtimesettings.KeyScheduleSpreadWindow)
	}
	threshold := rt.scheduleSetting(ctx, runtimesettings.KeyScheduleSpreadCrowded, 3)
	step := rt.scheduleSetting(ctx, runtimesettings.KeyScheduleSpreadStep, 5)
	maxRows := rt.scheduleSetting(ctx, runtimesettings.KeyScheduleSpreadMaxRows, 200)
	// Kinds narrow what moves, not what counts as load.
	set, err := rt.spreadCollect(r, nil)
	if err != nil {
		return apiclient.SpreadPlan{}, err
	}
	out := apiclient.SpreadPlan{Rows: []apiclient.SpreadRow{}, Pressure: apiclient.SchedulePressure{
		Timezone: time.Local.String(), Window: window, Threshold: threshold, Basis: spreadBasis,
		Total: len(set.entries), Hidden: set.hidden, Hours: make([]int, 24), Spots: []apiclient.SpreadSpot{},
	}}
	items := make([]schedulespread.Item, 0, len(set.entries))
	byID := map[string]*spreadEntry{}
	for _, e := range set.entries {
		s, perr := cronexpr.Parse(e.row.OldCron)
		if perr != nil {
			continue
		}
		next := cronexpr.NextInLocation(s, now, e.loc)
		if next.IsZero() {
			continue
		}
		e.row.OldNext = next.UTC().Format(time.RFC3339)
		minute := schedulespread.MinuteOf(next, time.Local)
		out.Pressure.Hours[minute/60]++
		it := schedulespread.Item{ID: e.row.ID, Server: e.row.Server, Group: e.group, Minute: minute,
			Mask: schedulespread.Mask(e.row.OldCron, e.loc, time.Local, now)}
		if len(req.Kinds) == 0 || slices.Contains(req.Kinds, e.row.Kind) {
			it.Candidates = rt.spreadCandidates(ctx, e, window, step, now)
		}
		items = append(items, it)
		byID[e.row.ID] = e
	}
	names := map[string]string{}
	server := func(id string) string {
		if id == "" || rt.nodes == nil {
			return id
		}
		if _, ok := names[id]; !ok {
			names[id] = id
			if n, nerr := rt.nodes.GetNode(ctx, id); nerr == nil {
				names[id] = n.Name
			}
		}
		return names[id]
	}
	crowded := map[string]bool{}
	for _, spot := range schedulespread.Crowded(items, threshold) {
		out.Pressure.Spots = append(out.Pressure.Spots, apiclient.SpreadSpot{Server: server(spot.Server), Time: clockText(spot.Minute), Count: spot.Count, IDs: spot.IDs})
		for _, id := range spot.IDs {
			crowded[id] = true
		}
	}
	moves, noRoom := schedulespread.Plan(items, threshold)
	moved := 0
	for _, it := range items {
		e := byID[it.ID]
		row := e.row
		to, ok := moves[it.ID]
		if ok && moved < maxRows {
			cron, shifted := schedulespread.Shift(row.OldCron, e.loc, time.Local, now, to)
			if !shifted {
				continue
			}
			s, perr := cronexpr.Parse(cron)
			if perr != nil {
				continue
			}
			next := cronexpr.NextInLocation(s, now, e.loc)
			was, perr := time.Parse(time.RFC3339, row.OldNext)
			if perr != nil {
				continue
			}
			row.NewCron, row.NewNext = cron, next.UTC().Format(time.RFC3339)
			if row.Warnings, err = rt.spreadWarnings(ctx, e, []time.Time{was, next}); err != nil {
				return apiclient.SpreadPlan{}, err
			}
			row.Selected = !slices.Contains(row.Warnings, spreadWarnMaintenance) && !slices.Contains(row.Warnings, spreadWarnFreeze)
			moved++
		} else {
			if !crowded[it.ID] {
				continue
			}
			if row.Reason == "" && slices.Contains(noRoom, it.ID) {
				row.Reason = spreadReasonNoRoom
			}
			if row.Reason == "" {
				continue
			}
		}
		row.Server = server(row.Server)
		out.Rows = append(out.Rows, row)
	}
	out.PlanHash = sp.hash(out.Rows)
	return out, nil
}

// handlePressure shows how many scheduled jobs start in the same minute.
func (sp *scheduleSpread) handlePressure(w http.ResponseWriter, r *http.Request) {
	rt := sp.rt
	plan, err := sp.plan(r, apiclient.SpreadPlanRequest{})
	if err != nil {
		rt.internalError(w, "api: schedule pressure", err)
		return
	}
	writeJSON(w, http.StatusOK, plan.Pressure)
}

// handlePlan previews new start times that spread crowded jobs. It changes nothing.
func (sp *scheduleSpread) handlePlan(w http.ResponseWriter, r *http.Request) {
	rt := sp.rt
	var req apiclient.SpreadPlanRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if _, _, _, err := runtimesettings.ParseBackupWindow(req.Window); err != nil {
		writeError(w, http.StatusBadRequest, "window: "+err.Error())
		return
	}
	plan, err := sp.plan(r, req)
	if err != nil {
		rt.internalError(w, "api: plan schedule spread", err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (sp *scheduleSpread) handleApply(w http.ResponseWriter, r *http.Request) {
	rt := sp.rt
	var req apiclient.SpreadApplyRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if len(req.Rows) > rt.scheduleSetting(r.Context(), runtimesettings.KeyScheduleSpreadMaxRows, 200)*2 {
		writeError(w, http.StatusBadRequest, "too many rows")
		return
	}
	if !hmac.Equal([]byte(req.PlanHash), []byte(sp.hash(req.Rows))) {
		writeCodedError(w, http.StatusConflict, "plan_mismatch", "this plan was not made by this server; preview again")
		return
	}
	res := apiclient.SpreadApplyResult{Items: []apiclient.SpreadOutcome{}}
	var undo []apiclient.SpreadRow
	for _, row := range req.Rows {
		picked := row.Selected
		if len(req.Only) > 0 {
			picked = slices.Contains(req.Only, row.ID)
		}
		if row.NewCron == "" || !picked {
			continue
		}
		status, msg := sp.applyRow(r, row, req.DryRun)
		res.Items = append(res.Items, apiclient.SpreadOutcome{ID: row.ID, Status: status, Message: msg})
		if status == apiclient.SpreadApplied {
			back := row
			back.OldCron, back.NewCron = row.NewCron, row.OldCron
			back.OldNext, back.NewNext = row.NewNext, row.OldNext
			back.Selected, back.Warnings = true, []string{}
			undo = append(undo, back)
		}
	}
	if len(undo) > 0 {
		res.Undo = &apiclient.SpreadApplyRequest{Rows: undo, PlanHash: sp.hash(undo)}
	}
	writeJSON(w, http.StatusOK, res)
}

// applyRow reloads one schedule right before its write and leaves it alone unless it still holds the planned old time.
func (sp *scheduleSpread) applyRow(r *http.Request, row apiclient.SpreadRow, dryRun bool) (status, message string) {
	set, err := sp.rt.spreadCollect(r, []string{row.Kind})
	if err != nil {
		sp.rt.logger.Error("api: apply schedule spread: reload failed", slog.String("schedule_id", row.ID), slog.String("error", err.Error()))
		return apiclient.SpreadRefused, "could not read the schedule"
	}
	i := slices.IndexFunc(set.entries, func(e *spreadEntry) bool { return e.row.ID == row.ID })
	if i < 0 {
		return apiclient.SpreadChanged, "the schedule is gone, paused or not visible to you"
	}
	e := set.entries[i]
	switch {
	case e.row.OldCron != row.OldCron || e.row.Timezone != row.Timezone:
		return apiclient.SpreadChanged, "changed since the plan"
	case e.row.Reason != "":
		return apiclient.SpreadRefused, e.row.Reason
	case !schedulespread.SameDay(row.OldCron, row.NewCron, e.loc, time.Now()):
		return apiclient.SpreadRefused, "moving it now would add or skip a run today; try again after the next run"
	case dryRun:
		return apiclient.SpreadWouldApply, ""
	}
	return sp.send(r, e, row.NewCron)
}

func (sp *scheduleSpread) send(r *http.Request, e *spreadEntry, cron string) (status, message string) {
	body, err := json.Marshal(e.body(cron))
	if err != nil {
		return apiclient.SpreadRefused, "could not build the change"
	}
	ctx := r.Context()
	if e.row.Kind == scheduleKindBackup {
		ctx = withStoredRetention(ctx)
	}
	req, err := http.NewRequestWithContext(ctx, e.method, importInprocHost+e.path, bytes.NewReader(body))
	if err != nil {
		return apiclient.SpreadRefused, "could not build the change"
	}
	req.Header.Set("Content-Type", "application/json")
	transport := &importInprocTransport{inner: sp.inner, origin: r,
		maxResponse: envInt64Positive(envMCPHTTPMaxResponse, mcpHTTPDefaultResponse),
		timeout:     time.Duration(envPositiveInt(envMCPHTTPCallTimeout, mcpHTTPDefaultTimeout)) * time.Second}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return apiclient.SpreadRefused, "the change did not finish; preview again to see the current time"
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusOK {
		return apiclient.SpreadApplied, ""
	}
	var out struct {
		Error string `json:"error"`
	}
	if json.NewDecoder(resp.Body).Decode(&out) != nil || strings.TrimSpace(out.Error) == "" {
		out.Error = http.StatusText(resp.StatusCode)
	}
	return apiclient.SpreadRefused, out.Error
}

type storedRetentionKey struct{}

// withStoredRetention tells a backup schedule route to keep "no rule" as it is instead of filling in the
// default, so moving a time never starts pruning backups. Only in-process callers can set it.
func withStoredRetention(ctx context.Context) context.Context {
	return context.WithValue(ctx, storedRetentionKey{}, true)
}

func keepsStoredRetention(ctx context.Context) bool {
	v, _ := ctx.Value(storedRetentionKey{}).(bool)
	return v
}
