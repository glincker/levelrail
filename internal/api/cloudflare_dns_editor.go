package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// cloudflareDNSBodyLimit caps one record body; imports get the larger cap below.
	cloudflareDNSBodyLimit       = 1 << 14
	cloudflareDNSImportBodyLimit = 4 << 20
	cloudflareDNSNotManaged      = "not_managed"
	cloudflareDNSConflict        = "conflict"
	cloudflareDNSStale           = "stale"
	cloudflareDNSInvalidZone     = "invalid_zone_file"
)

// cloudflareDNSStepUp tells a dry run caller that the real write needs step-up.
type cloudflareDNSStepUp struct {
	Required bool   `json:"required"`
	Reason   string `json:"reason"`
}

// writeCloudflareDNSConflict answers 409 with a stable code the dashboard can branch on.
func writeCloudflareDNSConflict(w http.ResponseWriter, code, msg string) {
	writeJSON(w, http.StatusConflict, map[string]string{"error": code, "message": msg})
}

type cloudflareDNSList struct {
	Items []cloudflarehub.DNSRecord `json:"items"`
}

// cloudflareDNSZone resolves the console and the zone of the path, or writes the error answer.
func (rt *Router) cloudflareDNSZone(w http.ResponseWriter, r *http.Request) (*cloudflarehub.Console, cloudflarehub.ZoneRef, bool) {
	// ref: 8b2f35da77be
	c, ok := rt.cloudflareConsole(w, r, cloudflarehub.FeatureDNS)
	if !ok {
		return nil, cloudflarehub.ZoneRef{}, false
	}
	z, err := c.ResolveZoneRef(r.Context(), r.PathValue("zone"))
	if err != nil {
		rt.cloudflareConsoleError(w, "api: resolve cloudflare zone", err)
		return nil, cloudflarehub.ZoneRef{}, false
	}
	return c, z, true
}

// cloudflareDNSError maps a record problem to 400 and anything else to the console mapping.
func (rt *Router) cloudflareDNSError(w http.ResponseWriter, msg string, err error) {
	var apiErr *cloudflarehub.APIError
	switch {
	case errors.Is(err, cloudflarehub.ErrNotManaged):
		writeCloudflareDNSConflict(w, cloudflareDNSNotManaged, cloudflarehub.ErrNotManaged.Error())
		return
	case errors.As(err, &apiErr) && apiErr.Status == http.StatusConflict:
		writeCloudflareDNSConflict(w, cloudflareDNSConflict, apiErr.Message)
		return
	}
	if zf, ok := cloudflarehub.AsZoneFileError(err); ok {
		body := map[string]any{"error": cloudflareDNSInvalidZone, "message": zf.Error()}
		if zf.Line > 0 {
			body["line"] = zf.Line
		}
		writeJSON(w, http.StatusBadRequest, body)
		return
	}
	if errors.Is(err, cloudflarehub.ErrInvalidRecord) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rt.cloudflareConsoleError(w, msg, err)
}

func sortedDNS(recs []cloudflarehub.DNSRecord) []cloudflarehub.DNSRecord {
	if recs == nil {
		recs = []cloudflarehub.DNSRecord{}
	}
	slices.SortFunc(recs, func(a, b cloudflarehub.DNSRecord) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		if c := strings.Compare(a.Type, b.Type); c != 0 {
			return c
		}
		return strings.Compare(a.Content, b.Content)
	})
	return recs
}

func (rt *Router) handleListCloudflareDNS(w http.ResponseWriter, r *http.Request) {
	c, z, ok := rt.cloudflareDNSZone(w, r)
	if !ok {
		return
	}
	recs, err := c.ListDNSRecords(r.Context(), z.ID)
	if err != nil {
		rt.cloudflareConsoleError(w, "api: list cloudflare dns", err)
		return
	}
	writeJSON(w, http.StatusOK, cloudflareDNSList{Items: sortedDNS(recs)})
}

// cloudflareDNSCreate is the create body: a record plus the dry run flag.
type cloudflareDNSCreate struct {
	cloudflarehub.DNSRecord
	DryRun bool `json:"dry_run"`
}

// cloudflareDNSNoClash answers 409 conflict when rec duplicates or shadows another record.
func (rt *Router) cloudflareDNSNoClash(w http.ResponseWriter, r *http.Request, c *cloudflarehub.Console, z cloudflarehub.ZoneRef, rec cloudflarehub.DNSRecord) bool {
	existing, err := c.ListDNSRecords(r.Context(), z.ID)
	if err != nil {
		rt.cloudflareConsoleError(w, "api: list cloudflare dns", err)
		return false
	}
	if cloudflarehub.DNSConflict(existing, rec) {
		writeCloudflareDNSConflict(w, cloudflareDNSConflict, "a record with this name and content already exists, or a CNAME would share its name with another record")
		return false
	}
	return true
}

// writeCloudflareDNSDryRun answers a single record dry run in the import response shape.
func writeCloudflareDNSDryRun(w http.ResponseWriter, plan cloudflarehub.DNSPlan, critical bool, reason string) {
	out := cloudflareDNSImportResponse{Plan: plan, Errors: []cloudflarehub.DNSRecordError{}, Critical: critical}
	if critical {
		out.StepUp = &cloudflareDNSStepUp{Required: true, Reason: reason}
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleCreateCloudflareDNS(w http.ResponseWriter, r *http.Request) {
	c, z, ok := rt.cloudflareDNSZone(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[cloudflareDNSCreate](w, r, cloudflareDNSBodyLimit)
	if !ok {
		return
	}
	rec, err := cloudflarehub.NormalizeDNSRecord(z.Name, req.DNSRecord)
	if err != nil {
		rt.cloudflareDNSError(w, "api: create cloudflare dns", err)
		return
	}
	rec.Comment = cloudflarehub.WithMarker(rec.Comment)
	if !rt.cloudflareDNSNoClash(w, r, c, z, rec) {
		return
	}
	if wantsDryRun(r, req.DryRun) {
		writeCloudflareDNSDryRun(w, cloudflarehub.DNSPlan{Create: []cloudflarehub.DNSRecord{rec}, Update: []cloudflarehub.DNSChange{}, Delete: []cloudflarehub.DNSRecord{}}, false, "")
		return
	}
	out, err := c.CreateDNSRecord(r.Context(), z.ID, rec)
	rt.auditCloudflareDNS(r, "cloudflare.dns.create", z.Name, rec, err)
	if err != nil {
		rt.cloudflareDNSError(w, "api: create cloudflare dns", err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

type cloudflareDNSPatch struct {
	Type     *string `json:"type"`
	Name     *string `json:"name"`
	Content  *string `json:"content"`
	TTL      *int    `json:"ttl"`
	Proxied  *bool   `json:"proxied"`
	Priority *int    `json:"priority"`
	Comment  *string `json:"comment"`
	DryRun   bool    `json:"dry_run"`
	// ModifiedAt, when sent, is the modified_at the editor read; a newer record answers 409 stale.
	ModifiedAt *string `json:"modified_at"`
}

func (p cloudflareDNSPatch) applyTo(cur cloudflarehub.DNSRecord) cloudflarehub.DNSRecord {
	if p.Type != nil {
		cur.Type = *p.Type
	}
	if p.Name != nil {
		cur.Name = *p.Name
	}
	if p.Content != nil {
		cur.Content = *p.Content
	}
	if p.TTL != nil {
		cur.TTL = *p.TTL
	}
	if p.Proxied != nil {
		cur.Proxied = *p.Proxied
	}
	if p.Priority != nil {
		cur.Priority = p.Priority
	}
	if p.Comment != nil {
		cur.Comment = *p.Comment
	}
	return cur
}

// cloudflareDNSOwned lets a record Levelrail created through. Anything else answers 409
// unless ?force=true, and forcing is a critical change that needs step-up.
const cloudflareDNSForceReason = "changes a DNS record Levelrail did not create"

// A dry run skips the step-up gate and reports it instead; critical says the real write needs it.
func (rt *Router) cloudflareDNSOwned(w http.ResponseWriter, r *http.Request, cur cloudflarehub.DNSRecord, dry bool) (ok, critical bool) {
	if cur.ManagedBy != nil {
		return true, false
	}
	if r.URL.Query().Get("force") != "true" {
		writeCloudflareDNSConflict(w, cloudflareDNSNotManaged, cloudflarehub.ErrNotManaged.Error())
		return false, false
	}
	if dry {
		return true, true
	}
	return rt.requireHubStepUp(w, r, hubProviderCloudflare, true, cloudflareDNSForceReason), true
}

func (rt *Router) handlePatchCloudflareDNS(w http.ResponseWriter, r *http.Request) {
	c, z, ok := rt.cloudflareDNSZone(w, r)
	if !ok {
		return
	}
	patch, ok := decodeJSON[cloudflareDNSPatch](w, r, cloudflareDNSBodyLimit)
	if !ok {
		return
	}
	cur, err := c.GetDNSRecord(r.Context(), z.ID, r.PathValue("id"))
	if err != nil {
		rt.cloudflareConsoleError(w, "api: get cloudflare dns", err)
		return
	}
	dry := wantsDryRun(r, patch.DryRun)
	if patch.ModifiedAt != nil && *patch.ModifiedAt != cur.ModifiedAt {
		writeCloudflareDNSConflict(w, cloudflareDNSStale, "this record changed since it was read, reload and try again")
		return
	}
	owned, critical := rt.cloudflareDNSOwned(w, r, cur, dry)
	if !owned {
		return
	}
	rec, err := cloudflarehub.NormalizeDNSRecord(z.Name, patch.applyTo(cur))
	if err != nil {
		rt.cloudflareDNSError(w, "api: patch cloudflare dns", err)
		return
	}
	if cur.ManagedBy != nil {
		rec.Comment = cloudflarehub.WithMarker(rec.Comment)
	}
	if !rt.cloudflareDNSNoClash(w, r, c, z, rec) {
		return
	}
	if dry {
		writeCloudflareDNSDryRun(w, cloudflarehub.DNSPlan{Create: []cloudflarehub.DNSRecord{}, Update: []cloudflarehub.DNSChange{{Before: cur, After: rec}}, Delete: []cloudflarehub.DNSRecord{}}, critical, cloudflareDNSForceReason)
		return
	}
	out, err := c.UpdateDNSRecord(r.Context(), z.ID, cur.ID, rec)
	rt.auditCloudflareDNS(r, "cloudflare.dns.update", z.Name, rec, err)
	if err != nil {
		rt.cloudflareDNSError(w, "api: patch cloudflare dns", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleDeleteCloudflareDNS(w http.ResponseWriter, r *http.Request) {
	c, z, ok := rt.cloudflareDNSZone(w, r)
	if !ok {
		return
	}
	cur, err := c.GetDNSRecord(r.Context(), z.ID, r.PathValue("id"))
	if err != nil {
		rt.cloudflareConsoleError(w, "api: get cloudflare dns", err)
		return
	}
	dry := wantsDryRun(r, false)
	owned, critical := rt.cloudflareDNSOwned(w, r, cur, dry)
	if !owned {
		return
	}
	if dry {
		writeCloudflareDNSDryRun(w, cloudflarehub.DNSPlan{Create: []cloudflarehub.DNSRecord{}, Update: []cloudflarehub.DNSChange{}, Delete: []cloudflarehub.DNSRecord{cur}}, critical, cloudflareDNSForceReason)
		return
	}
	err = c.DeleteDNSRecord(r.Context(), z.ID, cur.ID)
	rt.auditCloudflareDNS(r, "cloudflare.dns.delete", z.Name, cur, err)
	if err != nil {
		rt.cloudflareDNSError(w, "api: delete cloudflare dns", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": cur.ID, "deleted": true})
}

func (rt *Router) handleExportCloudflareDNS(w http.ResponseWriter, r *http.Request) {
	c, z, ok := rt.cloudflareDNSZone(w, r)
	if !ok {
		return
	}
	format := r.URL.Query().Get("format")
	if format == "" {
		format = cloudflarehub.DNSFormatBIND
	}
	if format != cloudflarehub.DNSFormatBIND && format != cloudflarehub.DNSFormatJSON {
		writeError(w, http.StatusBadRequest, "format must be bind or json")
		return
	}
	recs, err := c.ListDNSRecords(r.Context(), z.ID)
	if err != nil {
		rt.cloudflareConsoleError(w, "api: export cloudflare dns", err)
		return
	}
	recs = sortedDNS(recs)
	if format == cloudflarehub.DNSFormatBIND {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(cloudflarehub.ExportDNSBIND(z.Name, recs)))
		return
	}
	body, err := cloudflarehub.ExportDNSJSON(z.Name, recs)
	if err != nil {
		rt.internalError(w, "api: export cloudflare dns json", err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

type cloudflareDNSImportRequest struct {
	Format  string `json:"format"`
	Content string `json:"content"`
	Mode    string `json:"mode"`
	DryRun  bool   `json:"dry_run"`
}

type cloudflareDNSImportResponse struct {
	Plan    cloudflarehub.DNSPlan          `json:"plan"`
	Applied bool                           `json:"applied"`
	Errors  []cloudflarehub.DNSRecordError `json:"errors"`
	// Critical and StepUp tell a dry run caller whether the real write needs step-up.
	Critical bool                 `json:"critical"`
	StepUp   *cloudflareDNSStepUp `json:"step_up,omitempty"`
}

func (rt *Router) handleImportCloudflareDNS(w http.ResponseWriter, r *http.Request) {
	c, z, ok := rt.cloudflareDNSZone(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[cloudflareDNSImportRequest](w, r, cloudflareDNSImportBodyLimit)
	if !ok {
		return
	}
	if req.Mode == "" {
		req.Mode = cloudflarehub.DNSImportMerge
	}
	if req.Mode != cloudflarehub.DNSImportMerge && req.Mode != cloudflarehub.DNSImportReplace {
		writeError(w, http.StatusBadRequest, "mode must be merge or replace")
		return
	}
	want, parseErrs, err := cloudflarehub.ParseDNSImport(req.Format, req.Content, z.Name)
	if err != nil {
		rt.cloudflareDNSError(w, "api: parse cloudflare dns import", err)
		return
	}
	existing, err := c.ListDNSRecords(r.Context(), z.ID)
	if err != nil {
		rt.cloudflareConsoleError(w, "api: list cloudflare dns", err)
		return
	}
	replace := req.Mode == cloudflarehub.DNSImportReplace
	plan := cloudflarehub.PlanDNSImport(z.Name, existing, want, replace, req.Format == cloudflarehub.DNSFormatBIND)
	out := cloudflareDNSImportResponse{Plan: plan, Errors: append([]cloudflarehub.DNSRecordError{}, parseErrs...)}
	critical := plan.Count() > 0 && (replace || rt.hubBulkNeedsStepUp(r.Context(), plan.Count()))
	out.Critical = critical
	if wantsDryRun(r, req.DryRun) {
		if critical {
			out.StepUp = &cloudflareDNSStepUp{Required: true, Reason: "applies a bulk or replacing DNS import"}
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	if plan.Count() > 0 {
		if !rt.requireHubStepUp(w, r, hubProviderCloudflare, critical, "applies a bulk or replacing DNS import") {
			return
		}
	}
	out.Errors = append(out.Errors, rt.applyCloudflareDNSPlan(r, c, z, plan)...)
	out.Applied = true
	writeJSON(w, http.StatusOK, out)
}

// applyCloudflareDNSPlan writes deletes, then updates, then creates, so a replaced name never
// holds two clashing types. A failed record is audited and reported while the rest continue.
func (rt *Router) applyCloudflareDNSPlan(r *http.Request, c *cloudflarehub.Console, z cloudflarehub.ZoneRef, plan cloudflarehub.DNSPlan) []cloudflarehub.DNSRecordError {
	ctx := r.Context()
	var errs []cloudflarehub.DNSRecordError
	note := func(action string, rec cloudflarehub.DNSRecord, err error) {
		rt.auditCloudflareDNS(r, action, z.Name, rec, err)
		if err != nil {
			errs = append(errs, cloudflarehub.DNSRecordError{Name: rec.Name, Type: rec.Type, Error: dnsWriteMessage(err)})
		}
	}
	for _, rec := range plan.Delete {
		note("cloudflare.dns.delete", rec, c.DeleteDNSRecord(ctx, z.ID, rec.ID))
	}
	for _, ch := range plan.Update {
		_, err := c.UpdateDNSRecord(ctx, z.ID, ch.Before.ID, ch.After)
		note("cloudflare.dns.update", ch.After, err)
	}
	for _, rec := range plan.Create {
		_, err := c.CreateDNSRecord(ctx, z.ID, rec)
		note("cloudflare.dns.create", rec, err)
	}
	return errs
}

// dnsWriteMessage keeps a per-record error readable without leaking more than Cloudflare said.
func dnsWriteMessage(err error) string {
	var apiErr *cloudflarehub.APIError
	var forbidden *cloudflarehub.ForbiddenError
	switch {
	case errors.As(err, &apiErr):
		return apiErr.Error()
	case errors.As(err, &forbidden):
		return forbidden.Error()
	}
	return err.Error()
}

// auditCloudflareDNS writes one audit row per record write, next to the row the request itself gets.
func (rt *Router) auditCloudflareDNS(r *http.Request, action, zone string, rec cloudflarehub.DNSRecord, writeErr error) {
	if rt.auditLog == nil {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: cloudflare dns audit id failed", slog.String("error", err.Error()))
		return
	}
	typ, actorID, name, _ := rt.currentActor(r)
	if typ == store.PrincipalTypeUser {
		typ = auditActorSession
	}
	status, result := http.StatusOK, "ok"
	if writeErr != nil {
		status, result = http.StatusBadGateway, "failed"
	}
	detail, _ := json.Marshal(map[string]string{"zone": zone, "record_id": rec.ID, "type": rec.Type, "name": rec.Name, "result": result})
	entry := store.AuditEntry{
		ID: id, ActorType: typ, ActorID: actorID, ActorName: name, Ability: AbilityRoot, Method: r.Method,
		Path: auditRequestPath(r.URL.Path), StatusCode: status, RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")), Action: action, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: cloudflare dns audit failed", slog.String("action", action), slog.String("error", err.Error()))
	}
}
