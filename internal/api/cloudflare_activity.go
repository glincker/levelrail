package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	cloudflareActivityDefaultLimit = 50
	cloudflareActivityBadReq       = "invalid_request"
	// cloudflareActivityScanFactor bounds how far past a page the filters may dig for matching rows.
	cloudflareActivityScanFactor = 20
	// cloudflareActivityChunk is the keyset chunk an export reads; a list page reads a smaller one.
	cloudflareActivityChunk     = 1000
	cloudflareActivityListChunk = 200
)

const (
	activityAreaDNS        = "dns"
	activityAreaTunnels    = "tunnels"
	activityAreaProtect    = "protect"
	activityAreaSync       = "sync"
	activityAreaCloudflare = "cloudflare"
	activityAreaOther      = "other"
)

// activityAreaPatterns lists the LIKE patterns that select one area's local audit rows.
var activityAreaPatterns = map[string]struct{ action, path string }{
	activityAreaDNS:     {"cloudflare.dns.%", "/api/v1/cloudflare/zones/%/dns%"},
	activityAreaTunnels: {"cloudflare.tunnel%", "/api/v1/cloudflare/tunnels%"},
	activityAreaProtect: {"cloudflare.protect%", "/api/v1/cloudflare/protect%"},
	activityAreaSync:    {"cloudflare.sync%", "/api/v1/cloudflare/sync%"},
}

var activityAreas = []string{activityAreaDNS, activityAreaTunnels, activityAreaProtect, activityAreaSync, activityAreaCloudflare, activityAreaOther}

type cloudflareActivityItem struct {
	ID      string `json:"id"`
	At      string `json:"at"`
	Area    string `json:"area"`
	Action  string `json:"action"`
	By      string `json:"by"`
	Target  string `json:"target"`
	ZoneID  string `json:"zone_id"`
	Result  string `json:"result"`
	Summary string `json:"summary"`
	Source  string `json:"source"`
	when    time.Time
}

type cloudflareActivityList struct {
	Items      []cloudflareActivityItem `json:"items"`
	NextCursor *string                  `json:"next_cursor"`
	Sources    map[string]string        `json:"sources"`
}

type cloudflareActivityDetail struct {
	Item   cloudflareActivityItem `json:"item"`
	Detail map[string]any         `json:"detail"`
}

type cloudflareActivityQuery struct {
	areas        map[string]bool
	by           string
	zone, action string
	result       string
	since, until time.Time
	cursorAt     time.Time
	cursorID     string
	limit        int
	localOnly    bool
	format       string
}

// cloudflareActivityStore is what the local sources need; *store.DB satisfies it.
type cloudflareActivityStore interface {
	ListCloudflareAuditEntries(ctx context.Context, f store.CloudflareActivityFilter) ([]store.AuditEntry, error)
	GetAuditEntry(ctx context.Context, id string) (store.AuditEntry, bool, error)
	ListHubSyncRuns(ctx context.Context, sc store.HubScope, since, until time.Time, limit int) ([]store.HubSyncRun, error)
	GetHubSyncRun(ctx context.Context, sc store.HubScope, id string) (store.HubSyncRun, bool, error)
}

func (rt *Router) cloudflareActivityStore() cloudflareActivityStore {
	// ref: e61634b37957
	if s, ok := rt.auditLog.(cloudflareActivityStore); ok {
		return s
	}
	return nil
}

// parseCloudflareActivityQuery reads the shared list and export filters; pageMax is the runtime page cap.
func parseCloudflareActivityQuery(r *http.Request, pageMax int) (cloudflareActivityQuery, string) {
	v := r.URL.Query()
	by := v.Get("by")
	if by == "" {
		by = v.Get("actor")
	}
	q := cloudflareActivityQuery{areas: map[string]bool{}, by: strings.ToLower(strings.TrimSpace(by)), limit: min(cloudflareActivityDefaultLimit, pageMax),
		zone: strings.TrimSpace(v.Get("zone")), action: strings.ToLower(strings.TrimSpace(v.Get("action"))), result: strings.ToLower(strings.TrimSpace(v.Get("result")))}
	if q.result != "" && q.result != "ok" && q.result != "failed" && q.result != "partial" {
		return q, "result must be ok, failed or partial"
	}
	for _, a := range strings.Split(v.Get("area"), ",") {
		if a = strings.ToLower(strings.TrimSpace(a)); a == "" {
			continue
		}
		known := false
		for _, k := range activityAreas {
			known = known || k == a
		}
		if !known {
			return q, "area must be one of " + strings.Join(activityAreas, ", ")
		}
		q.areas[a] = true
	}
	for name, dst := range map[string]*time.Time{"since": &q.since, "until": &q.until} {
		if s := v.Get(name); s != "" {
			t, err := time.Parse(time.RFC3339, s)
			if err != nil {
				return q, name + " must be an RFC3339 time"
			}
			*dst = t
		}
	}
	if !q.since.IsZero() && !q.until.IsZero() && q.since.After(q.until) {
		return q, "since must not be after until"
	}
	for _, s := range []string{q.zone, q.action, q.by} {
		if strings.ContainsFunc(s, unicode.IsControl) {
			return q, "zone, action and by must not contain control characters"
		}
	}
	if s := v.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			return q, "limit must be a positive number"
		}
		q.limit = min(n, pageMax)
	}
	switch v.Get("source") {
	case "", "all":
	case "local":
		q.localOnly = true
	default:
		return q, "source must be local or all"
	}
	if c := v.Get("cursor"); c != "" {
		at, id, ok := decodeCloudflareActivityCursor(c)
		if !ok {
			return q, "cursor is not valid"
		}
		q.cursorAt, q.cursorID = at, id
	}
	q.format = strings.ToLower(strings.TrimSpace(v.Get("format")))
	return q, ""
}

func encodeCloudflareActivityCursor(it cloudflareActivityItem) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(it.when.UnixNano(), 10) + "|" + it.ID))
}

func decodeCloudflareActivityCursor(c string) (time.Time, string, bool) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return time.Time{}, "", false
	}
	ns, id, ok := strings.Cut(string(b), "|")
	n, perr := strconv.ParseInt(ns, 10, 64)
	if !ok || perr != nil || id == "" {
		return time.Time{}, "", false
	}
	return time.Unix(0, n).UTC(), id, true
}

// wants reports whether the query asks for an area (no areas means all).
func (q cloudflareActivityQuery) wants(areas ...string) bool {
	if len(q.areas) == 0 {
		return true
	}
	for _, a := range areas {
		if q.areas[a] {
			return true
		}
	}
	return false
}

// window is the upper time bound for a source fetch; a cursor tightens it, inclusive of its own instant.
func (q cloudflareActivityQuery) window() (since, until time.Time) {
	until = q.until
	if !q.cursorAt.IsZero() {
		if c := q.cursorAt.Add(time.Nanosecond); until.IsZero() || c.Before(until) {
			until = c
		}
	}
	return q.since, until
}

func (q cloudflareActivityQuery) keep(it cloudflareActivityItem) bool {
	if !q.cursorAt.IsZero() && !it.when.Before(q.cursorAt) && (!it.when.Equal(q.cursorAt) || it.ID >= q.cursorID) {
		return false
	}
	if !q.until.IsZero() && !it.when.Before(q.until) {
		return false
	}
	if len(q.areas) > 0 && !q.areas[it.Area] {
		return false
	}
	return q.by == "" || strings.Contains(strings.ToLower(it.By), q.by)
}

// match applies the filters the stores cannot, so a page never lists a row the caller filtered out.
func (q cloudflareActivityQuery) match(it cloudflareActivityItem) bool {
	return (q.zone == "" || it.ZoneID == q.zone) &&
		(q.result == "" || it.Result == q.result) &&
		(q.action == "" || strings.Contains(strings.ToLower(it.Action), q.action))
}

// activityArea names the hub area of a local audit row from its action, else its path.
func activityArea(action, path string) string {
	for area, p := range activityAreaPatterns {
		if strings.HasPrefix(action, strings.TrimSuffix(strings.TrimSuffix(p.action, "%"), ".")) && action != "" {
			return area
		}
	}
	switch {
	case strings.Contains(path, "/cloudflare/protect"):
		return activityAreaProtect
	case strings.Contains(path, "/cloudflare/tunnels"):
		return activityAreaTunnels
	case strings.Contains(path, "/cloudflare/zones/") && strings.Contains(path, "/dns"):
		return activityAreaDNS
	case strings.Contains(path, "/cloudflare/sync"):
		return activityAreaSync
	}
	return activityAreaOther
}

func writeCloudflareActivityError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"error": code, "message": msg})
}

// activityViewer is what one request may see: which zones are hidden and whether actor names show.
type activityViewer struct {
	hidden func(zone string) bool
	// areaHidden is true for an area the caller is denied account wide.
	areaHidden func(area string) bool
	showBy     bool
}

// cloudflareActivityViewer resolves the caller's zone denials and edge.write standing, the same rule
// the overview and cache history use for showing who did something.
func (rt *Router) cloudflareActivityViewer(w http.ResponseWriter, r *http.Request) (activityViewer, bool) {
	hidden, ok := rt.cloudflareZoneDenied(w, r, AbilityRead, "")
	if !ok {
		return activityViewer{}, false
	}
	c, err := rt.overviewCallerFor(r)
	if err != nil {
		rt.internalError(w, "api: cloudflare activity: resolve caller", err)
		return activityViewer{}, false
	}
	areaHidden := func(string) bool { return false }
	if ptype, pid, _, err := rt.callerPrincipal(r); err == nil {
		if policies, err := rt.cloudflarePoliciesFor(r.Context(), ptype, pid); err == nil {
			areaHidden = func(area string) bool {
				res := store.CloudflareScope{Area: area}
				matched, allowed := evaluatePolicies(policies, AbilityRead, cloudflareIAMResource(res), cloudflareIAMAncestors(res)...)
				return matched && !allowed
			}
		}
	}
	return activityViewer{hidden: hidden, areaHidden: areaHidden, showBy: c.can(store.CloudflareActionEdgeWrite, store.CloudflareScope{Area: "edge"})}, true
}

// visible reports whether a row may reach this caller; a row with no zone is account wide.
func (v activityViewer) visible(it cloudflareActivityItem) bool {
	return (it.ZoneID == "" || !v.hidden(it.ZoneID)) && !v.areaHidden(it.Area)
}

func (v activityViewer) project(it cloudflareActivityItem) cloudflareActivityItem {
	if !v.showBy {
		it.By = ""
	}
	return it
}

// activityScan is the outcome of one keyset scan over the feed.
type activityScan struct {
	// capped is true when the scan stopped at its row cap with sources still holding older rows.
	capped  bool
	last    cloudflareActivityItem
	sources map[string]string
}

// scanActivity walks the feed newest first in keyset chunks, calling emit for each visible matching
// row until emit returns false, the sources run dry or maxScan raw rows have been read.
func (rt *Router) scanActivity(ctx context.Context, q cloudflareActivityQuery, v activityViewer, chunk, maxScan int, emit func(cloudflareActivityItem) bool) (res activityScan, stopped bool) {
	scanned := 0
	for {
		raw, more, sources := rt.collectCloudflareActivity(ctx, q, chunk)
		res.sources = sources
		for _, it := range raw {
			scanned++
			res.last = it
			if q.match(it) && v.visible(it) && !emit(v.project(it)) {
				return res, true
			}
		}
		if len(raw) == 0 || !more {
			return res, false
		}
		if scanned >= maxScan {
			res.capped = true
			return res, false
		}
		q.cursorAt, q.cursorID = res.last.when, res.last.ID
	}
}

// activityRows returns up to need visible, matching rows newest first. more is true when rows may
// follow; next is the cursor row to resume from, which is the last scanned row when the scan cap hit.
func (rt *Router) activityRows(ctx context.Context, q cloudflareActivityQuery, v activityViewer, need, chunk int) (items []cloudflareActivityItem, more bool, next cloudflareActivityItem, sources map[string]string) {
	items = make([]cloudflareActivityItem, 0, need)
	res, stopped := rt.scanActivity(ctx, q, v, max(need+1, chunk), need*cloudflareActivityScanFactor, func(it cloudflareActivityItem) bool {
		items = append(items, it)
		return len(items) <= need
	})
	switch {
	case stopped:
		// The row that overflowed the page only proves more exist.
		items = items[:need]
		return items, true, items[need-1], res.sources
	case res.capped:
		return items, true, res.last, res.sources
	}
	return items, false, cloudflareActivityItem{}, res.sources
}

func (rt *Router) activityPageMax(ctx context.Context) int {
	return rt.settingInt(ctx, runtimesettings.KeyCloudflareActivityPageMax, 100)
}

func (rt *Router) handleListCloudflareActivity(w http.ResponseWriter, r *http.Request) {
	q, bad := parseCloudflareActivityQuery(r, rt.activityPageMax(r.Context()))
	if bad != "" {
		writeCloudflareActivityError(w, http.StatusBadRequest, cloudflareActivityBadReq, bad)
		return
	}
	v, ok := rt.cloudflareActivityViewer(w, r)
	if !ok {
		return
	}
	if !v.showBy {
		q.by = ""
	}
	items, more, last, sources := rt.activityRows(r.Context(), q, v, q.limit, cloudflareActivityListChunk)
	var next *string
	if more {
		c := encodeCloudflareActivityCursor(last)
		next = &c
	}
	writeJSON(w, http.StatusOK, cloudflareActivityList{Items: items, NextCursor: next, Sources: sources})
}

// activityBatch is what one source returned and how many rows it was asked for; a batch that came back
// full may hold older rows that were never fetched.
type activityBatch struct {
	items []cloudflareActivityItem
	asked int
}

func (b activityBatch) full() bool { return b.asked > 0 && len(b.items) >= b.asked }

// collectCloudflareActivity merges every wanted source newest first; a failing source only sets its
// status. The merged list is cut at the newest oldest-row of any full source, so the caller's cursor
// never moves past rows that were not fetched. more is true when any source may hold older rows.
func (rt *Router) collectCloudflareActivity(ctx context.Context, q cloudflareActivityQuery, want int) ([]cloudflareActivityItem, bool, map[string]string) {
	var batches []activityBatch
	sources := map[string]string{"levelrail": "ok", "cloudflare": "ok"}
	if q.wants(activityAreaDNS, activityAreaTunnels, activityAreaProtect, activityAreaSync, activityAreaOther) {
		got, err := rt.localActivity(ctx, q, want)
		if err != nil {
			rt.logger.Warn("api: cloudflare activity local read failed", "error", err.Error())
			sources["levelrail"] = "unavailable"
		}
		batches = append(batches, got...)
	}
	switch {
	case q.localOnly:
		delete(sources, "cloudflare")
	case q.wants(activityAreaCloudflare):
		got, status := rt.cloudflareAuditActivity(ctx, q, want)
		sources["cloudflare"] = status
		batches = append(batches, got)
	}
	var all []cloudflareActivityItem
	var boundary time.Time
	more := false
	for _, b := range batches {
		all = append(all, b.items...)
		if !b.full() {
			continue
		}
		more = true
		oldest := b.items[0].when
		for _, it := range b.items {
			if it.when.Before(oldest) {
				oldest = it.when
			}
		}
		if oldest.After(boundary) {
			boundary = oldest
		}
	}
	kept := all[:0]
	for _, it := range all {
		if (boundary.IsZero() || !it.when.Before(boundary)) && q.keep(it) {
			kept = append(kept, it)
		}
	}
	sort.SliceStable(kept, func(i, j int) bool {
		if !kept[i].when.Equal(kept[j].when) {
			return kept[i].when.After(kept[j].when)
		}
		return kept[i].ID > kept[j].ID
	})
	return kept, more, sources
}

func (rt *Router) localActivity(ctx context.Context, q cloudflareActivityQuery, want int) ([]activityBatch, error) {
	db := rt.cloudflareActivityStore()
	if db == nil {
		return nil, fmt.Errorf("audit store cannot list cloudflare activity")
	}
	since, until := q.window()
	var out []activityBatch
	if q.wants(activityAreaDNS, activityAreaTunnels, activityAreaProtect, activityAreaSync, activityAreaOther) {
		f := store.CloudflareActivityFilter{Since: since, Until: until, Actor: q.by, Action: q.action, Zone: q.zone, Result: q.result, Limit: want}
		if !q.wants(activityAreaOther) {
			for area := range q.areas {
				if p, ok := activityAreaPatterns[area]; ok {
					f.ActionLikes, f.PathLikes = append(f.ActionLikes, p.action), append(f.PathLikes, p.path)
				}
			}
		}
		rows, err := db.ListCloudflareAuditEntries(ctx, f)
		if err != nil {
			return nil, err
		}
		b := activityBatch{asked: want}
		for _, e := range rows {
			b.items = append(b.items, auditActivityItem(e))
		}
		out = append(out, b)
	}
	if q.wants(activityAreaSync) && q.zone == "" {
		runs, err := db.ListHubSyncRuns(ctx, cloudflareScope(), since, until, want)
		if err != nil {
			return out, err
		}
		b := activityBatch{asked: want}
		for _, run := range runs {
			b.items = append(b.items, syncActivityItem(run))
		}
		out = append(out, b)
	}
	return out, nil
}

// activityPathZone pulls the zone id out of /api/v1/cloudflare/zones/<id>/... paths.
func activityPathZone(path string) string {
	_, rest, ok := strings.Cut(path, "/cloudflare/zones/")
	if !ok {
		return ""
	}
	id, _, _ := strings.Cut(rest, "/")
	return id
}

func auditActivityItem(e store.AuditEntry) cloudflareActivityItem {
	when, _ := time.Parse(time.RFC3339Nano, e.CreatedAt)
	fields := auditDetailFields(e.Detail)
	result := "ok"
	if e.StatusCode >= http.StatusBadRequest || fields["result"] == "failed" {
		result = "failed"
	}
	action := e.Action
	if action == "" {
		action = strings.ToLower(e.Method) + " " + e.Path
	}
	target := e.Path
	for _, k := range []string{"hostname", "name", "zone", "tunnel_id"} {
		if s, ok := fields[k].(string); ok && s != "" {
			target = s
			break
		}
	}
	return cloudflareActivityItem{
		ID: "a_" + e.ID, At: when.UTC().Format(time.RFC3339Nano), Area: activityArea(e.Action, e.Path), Action: action,
		By: e.ActorName, Target: target, ZoneID: activityPathZone(e.Path), Result: result,
		Summary: action + " " + target, Source: "levelrail", when: when,
	}
}

func auditDetailFields(detail string) map[string]any {
	out := map[string]any{}
	if detail != "" {
		_ = json.Unmarshal([]byte(detail), &out)
	}
	return out
}

func syncActivityItem(run store.HubSyncRun) cloudflareActivityItem {
	result := "failed"
	switch run.Status {
	case "success":
		result = "ok"
	case "partial", "", "running":
		result = "partial"
	}
	keys := make([]string, 0, len(run.Counts))
	for k := range run.Counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+strconv.Itoa(run.Counts[k]))
	}
	summary := "sync " + run.Kind + ": " + run.Status
	if len(parts) > 0 {
		summary += " (" + strings.Join(parts, ", ") + ")"
	}
	return cloudflareActivityItem{
		ID: "s_" + run.ID, At: run.StartedAt.UTC().Format(time.RFC3339Nano), Area: activityAreaSync, Action: "cloudflare.sync." + run.Kind,
		By: "system", Target: run.Kind, Result: result, Summary: summary, Source: "levelrail", when: run.StartedAt,
	}
}

func (rt *Router) handleGetCloudflareActivity(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	notFound := func() {
		writeCloudflareActivityError(w, http.StatusNotFound, "not_found", "no activity entry with that id")
	}
	prefix, raw, ok := strings.Cut(id, "_")
	if !ok || raw == "" {
		notFound()
		return
	}
	var (
		item   cloudflareActivityItem
		detail map[string]any
		found  bool
	)
	switch prefix {
	case "a", "s":
		db := rt.cloudflareActivityStore()
		if db == nil {
			notFound()
			return
		}
		if prefix == "a" {
			e, ok, err := db.GetAuditEntry(r.Context(), raw)
			if err != nil {
				rt.internalError(w, "api: get cloudflare activity", err)
				return
			}
			item = auditActivityItem(e)
			found = ok && (strings.HasPrefix(e.Action, "cloudflare.") || strings.Contains(e.Path, "/cloudflare/protect"))
			detail = auditActivityDetail(e)
		} else {
			run, ok, err := db.GetHubSyncRun(r.Context(), cloudflareScope(), raw)
			if err != nil {
				rt.internalError(w, "api: get cloudflare activity", err)
				return
			}
			item, found = syncActivityItem(run), ok
			detail = syncActivityDetail(run)
		}
	case "c":
		item, detail, found = rt.cloudflareAuditDetail(r.Context(), raw)
	}
	if !found {
		notFound()
		return
	}
	v, ok := rt.cloudflareActivityViewer(w, r)
	if !ok {
		return
	}
	if !v.visible(item) {
		notFound()
		return
	}
	if !v.showBy {
		// Actor identity lives in the detail too, so it goes with the by field.
		for _, k := range []string{"actor_email", "actor_type", "actor_id", "actor_ip"} {
			delete(detail, k)
		}
	}
	writeJSON(w, http.StatusOK, cloudflareActivityDetail{Item: v.project(item), Detail: detail})
}

func auditActivityDetail(e store.AuditEntry) map[string]any {
	fields := auditDetailFields(e.Detail)
	reqID, _ := fields["request_id"].(string)
	return map[string]any{"method": e.Method, "path": e.Path, "status_code": e.StatusCode, "ability": e.Ability, "request_id": reqID, "fields": fields}
}

func syncActivityDetail(run store.HubSyncRun) map[string]any {
	d := map[string]any{"kind": run.Kind, "batch_id": run.BatchID, "status": run.Status, "counts": run.Counts, "error": run.Error,
		"started_at": run.StartedAt.UTC().Format(time.RFC3339Nano)}
	if !run.FinishedAt.IsZero() {
		d["finished_at"] = run.FinishedAt.UTC().Format(time.RFC3339Nano)
	}
	return d
}
