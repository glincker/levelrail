package api

import (
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	cloudflareActivityDefaultLimit = 50
	// cloudflareActivityMaxLimit keeps one page cheap to merge from three sources.
	cloudflareActivityMaxLimit = 200
	// cloudflareActivityCSVCap bounds an export; spreadsheets and the response buffer choke well past it.
	cloudflareActivityCSVCap = 5000
	cloudflareActivityBadReq = "invalid_request"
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

type cloudflareActivityActor struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type cloudflareActivityItem struct {
	ID      string                  `json:"id"`
	At      string                  `json:"at"`
	Area    string                  `json:"area"`
	Action  string                  `json:"action"`
	Actor   cloudflareActivityActor `json:"actor"`
	Target  string                  `json:"target"`
	Status  string                  `json:"status"`
	Summary string                  `json:"summary"`
	Source  string                  `json:"source"`
	when    time.Time
	// zone is the zone id the entry touched, used to hide rows from a caller denied on it.
	zone string
}

type cloudflareActivityList struct {
	Items      []cloudflareActivityItem `json:"items"`
	NextCursor string                   `json:"next_cursor"`
	Sources    map[string]string        `json:"sources"`
}

type cloudflareActivityDetail struct {
	Item   cloudflareActivityItem `json:"item"`
	Detail map[string]any         `json:"detail"`
}

type cloudflareActivityQuery struct {
	areas        map[string]bool
	actor        string
	since, until time.Time
	cursorAt     time.Time
	cursorID     string
	limit        int
	localOnly    bool
	csv          bool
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

func parseCloudflareActivityQuery(r *http.Request) (cloudflareActivityQuery, string) {
	v := r.URL.Query()
	q := cloudflareActivityQuery{areas: map[string]bool{}, actor: strings.ToLower(strings.TrimSpace(v.Get("actor"))), limit: cloudflareActivityDefaultLimit}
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
	if s := v.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			return q, "limit must be a positive number"
		}
		q.limit = min(n, cloudflareActivityMaxLimit)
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
	q.csv = v.Get("format") == "csv" || strings.Contains(r.Header.Get("Accept"), "text/csv")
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
	if len(q.areas) > 0 && !q.areas[it.Area] {
		return false
	}
	return q.actor == "" || strings.Contains(strings.ToLower(it.Actor.Name), q.actor)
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

func (rt *Router) handleListCloudflareActivity(w http.ResponseWriter, r *http.Request) {
	q, bad := parseCloudflareActivityQuery(r)
	if bad != "" {
		writeCloudflareActivityError(w, http.StatusBadRequest, cloudflareActivityBadReq, bad)
		return
	}
	pageSize := q.limit
	if q.csv {
		pageSize = cloudflareActivityCSVCap
	}
	items, sources := rt.collectCloudflareActivity(r.Context(), q, pageSize+1)
	hidden, ok := rt.cloudflareZoneDenied(w, r, AbilityRead, "")
	if !ok {
		return
	}
	items = slices.DeleteFunc(items, func(it cloudflareActivityItem) bool { return hidden(it.zone) })
	more := len(items) > pageSize
	if more {
		items = items[:pageSize]
	}
	if q.csv {
		writeCloudflareActivityCSV(w, items, more)
		return
	}
	next := ""
	if more {
		next = encodeCloudflareActivityCursor(items[len(items)-1])
	}
	writeJSON(w, http.StatusOK, cloudflareActivityList{Items: items, NextCursor: next, Sources: sources})
}

// collectCloudflareActivity merges every wanted source newest first; a failing source only sets its status.
func (rt *Router) collectCloudflareActivity(ctx context.Context, q cloudflareActivityQuery, want int) ([]cloudflareActivityItem, map[string]string) {
	var all []cloudflareActivityItem
	sources := map[string]string{"levelrail": "ok", "cloudflare": "ok"}
	if q.wants(activityAreaDNS, activityAreaTunnels, activityAreaProtect, activityAreaSync, activityAreaOther) {
		got, err := rt.localActivity(ctx, q, want)
		if err != nil {
			rt.logger.Warn("api: cloudflare activity local read failed", "error", err.Error())
			sources["levelrail"] = "unavailable"
		}
		all = append(all, got...)
	}
	switch {
	case q.localOnly:
		delete(sources, "cloudflare")
	case q.wants(activityAreaCloudflare):
		got, status := rt.cloudflareAuditActivity(ctx, q, want)
		sources["cloudflare"] = status
		all = append(all, got...)
	}
	kept := all[:0]
	for _, it := range all {
		if q.keep(it) {
			kept = append(kept, it)
		}
	}
	sort.SliceStable(kept, func(i, j int) bool {
		if !kept[i].when.Equal(kept[j].when) {
			return kept[i].when.After(kept[j].when)
		}
		return kept[i].ID > kept[j].ID
	})
	return kept, sources
}

func (rt *Router) localActivity(ctx context.Context, q cloudflareActivityQuery, want int) ([]cloudflareActivityItem, error) {
	db := rt.cloudflareActivityStore()
	if db == nil {
		return nil, fmt.Errorf("audit store cannot list cloudflare activity")
	}
	since, until := q.window()
	var out []cloudflareActivityItem
	if q.wants(activityAreaDNS, activityAreaTunnels, activityAreaProtect, activityAreaSync, activityAreaOther) {
		f := store.CloudflareActivityFilter{Since: since, Until: until, Actor: q.actor, Limit: want}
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
		for _, e := range rows {
			out = append(out, auditActivityItem(e))
		}
	}
	if q.wants(activityAreaSync) {
		runs, err := db.ListHubSyncRuns(ctx, cloudflareScope(), since, until, want)
		if err != nil {
			return out, err
		}
		for _, run := range runs {
			out = append(out, syncActivityItem(run))
		}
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
	status := "ok"
	if e.StatusCode >= http.StatusBadRequest || fields["result"] == "failed" {
		status = "failed"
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
	kind := "user"
	switch {
	case e.AgentName != "":
		kind = "agent"
	case e.ActorType == "token":
		kind = "token"
	case e.ActorType == "system":
		kind = "system"
	}
	return cloudflareActivityItem{
		ID: "a_" + e.ID, At: when.UTC().Format(time.RFC3339Nano), Area: activityArea(e.Action, e.Path), Action: action,
		Actor: cloudflareActivityActor{Name: e.ActorName, Kind: kind}, Target: target, Status: status,
		Summary: action + " " + target, Source: "levelrail", when: when, zone: activityPathZone(e.Path),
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
	status := "failed"
	switch run.Status {
	case "success":
		status = "ok"
	case "partial", "", "running":
		status = "partial"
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
		Actor: cloudflareActivityActor{Name: "system", Kind: "system"}, Target: run.Kind, Status: status, Summary: summary, Source: "levelrail", when: run.StartedAt,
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
	writeJSON(w, http.StatusOK, cloudflareActivityDetail{Item: item, Detail: detail})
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

// cloudflareActivityCSVColumns is the export header, in column order.
var cloudflareActivityCSVColumns = []string{"at", "area", "action", "actor", "target", "status", "source", "summary"}

// csvSafeCell neutralizes spreadsheet formulas by prefixing a quote to cells that start like one.
func csvSafeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func writeCloudflareActivityCSV(w http.ResponseWriter, items []cloudflareActivityItem, truncated bool) {
	h := w.Header()
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="cloudflare-activity.csv"`)
	if truncated {
		h.Set("X-Levelrail-Truncated", "true")
	}
	cw := csv.NewWriter(w)
	_ = cw.Write(cloudflareActivityCSVColumns)
	for _, it := range items {
		row := []string{it.At, it.Area, it.Action, it.Actor.Name, it.Target, it.Status, it.Source, it.Summary}
		for i := range row {
			row[i] = csvSafeCell(row[i])
		}
		_ = cw.Write(row)
	}
	cw.Flush()
}
