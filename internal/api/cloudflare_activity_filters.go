package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	activityFilterIDPrefix = "caf_"
	activityFilterNameMax  = 80
	activityFilterTextMax  = 200
	activityFilterDaysMax  = 3650
	activityFilterBodyMax  = 8 << 10
)

// activityFilterQuery is the filter a saved entry replays; since_days is relative so it never goes stale.
type activityFilterQuery struct {
	Zone      string `json:"zone"`
	Action    string `json:"action"`
	By        string `json:"by"`
	Result    string `json:"result"`
	SinceDays int    `json:"since_days"`
}

type activityFilterView struct {
	ID    string              `json:"id"`
	Name  string              `json:"name"`
	Query activityFilterQuery `json:"query"`
}

type activityFilterInput struct {
	Name  string              `json:"name"`
	Query activityFilterQuery `json:"query"`
}

// cloudflareActivityFilterStore is what saved filters need; *store.DB satisfies it.
type cloudflareActivityFilterStore interface {
	CreateCloudflareActivityFilter(ctx context.Context, f store.CloudflareActivityFilterRow, limit int) error
	ListCloudflareActivityFilters(ctx context.Context, userID string) ([]store.CloudflareActivityFilterRow, error)
	DeleteCloudflareActivityFilter(ctx context.Context, userID, id string) error
}

func (rt *Router) activityFilterStore() cloudflareActivityFilterStore {
	// ref: f7f8500d3395
	// ref: 3b8e41d07a52
	if s, ok := rt.auditLog.(cloudflareActivityFilterStore); ok {
		return s
	}
	return nil
}

// activityFilterOwner is the user a saved filter belongs to; a token acts as its owner.
func (rt *Router) activityFilterOwner(r *http.Request) (string, error) {
	ptype, pid, _, err := rt.callerPrincipal(r)
	if err != nil {
		return "", err
	}
	if ptype != store.PrincipalTypeToken {
		return pid, nil
	}
	rec, err := rt.tokens.GetAPITokenByID(r.Context(), pid)
	if err != nil {
		return "", err
	}
	if rec.OwnerUserID != "" {
		return rec.OwnerUserID, nil
	}
	return "token:" + pid, nil
}

func validActivityFilter(in activityFilterInput) string {
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > activityFilterNameMax || strings.ContainsFunc(name, unicode.IsControl) {
		return "name must be 1 to 80 characters"
	}
	q := in.Query
	for _, s := range []string{q.Zone, q.Action, q.By} {
		if utf8.RuneCountInString(s) > activityFilterTextMax {
			return "query values are too long"
		}
		if strings.ContainsFunc(s, unicode.IsControl) {
			return "query values must not contain control characters"
		}
	}
	if q.Result != "" && q.Result != "ok" && q.Result != "failed" && q.Result != "partial" {
		return "result must be ok, failed or partial"
	}
	if q.SinceDays < 0 || q.SinceDays > activityFilterDaysMax {
		return "since_days must be between 0 and 3650"
	}
	return ""
}

func (rt *Router) handleListCloudflareActivityFilters(w http.ResponseWriter, r *http.Request) {
	db := rt.activityFilterStore()
	if db == nil {
		writeCloudflareActivityError(w, http.StatusNotImplemented, "not_supported", "saved filters are not available")
		return
	}
	owner, err := rt.activityFilterOwner(r)
	if err != nil {
		rt.internalError(w, "api: cloudflare activity filters: resolve caller", err)
		return
	}
	rows, err := db.ListCloudflareActivityFilters(r.Context(), owner)
	if err != nil {
		rt.internalError(w, "api: list cloudflare activity filters", err)
		return
	}
	items := make([]activityFilterView, 0, len(rows))
	for _, row := range rows {
		v := activityFilterView{ID: row.ID, Name: row.Name}
		_ = json.Unmarshal([]byte(row.Query), &v.Query)
		items = append(items, v)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (rt *Router) handleCreateCloudflareActivityFilter(w http.ResponseWriter, r *http.Request) {
	db := rt.activityFilterStore()
	if db == nil {
		writeCloudflareActivityError(w, http.StatusNotImplemented, "not_supported", "saved filters are not available")
		return
	}
	in, ok := decodeJSON[activityFilterInput](w, r, activityFilterBodyMax)
	if !ok {
		return
	}
	if msg := validActivityFilter(in); msg != "" {
		writeCloudflareActivityError(w, http.StatusBadRequest, cloudflareActivityBadReq, msg)
		return
	}
	owner, err := rt.activityFilterOwner(r)
	if err != nil {
		rt.internalError(w, "api: cloudflare activity filters: resolve caller", err)
		return
	}
	id, err := newCloudID(activityFilterIDPrefix)
	if err != nil {
		rt.internalError(w, "api: create cloudflare activity filter id", err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	raw, _ := json.Marshal(in.Query)
	maxFilters := rt.settingInt(r.Context(), runtimesettings.KeyCloudflareActivitySavedFiltersMax, 20)
	err = db.CreateCloudflareActivityFilter(r.Context(), store.CloudflareActivityFilterRow{ID: id, UserID: owner, Name: in.Name, Query: string(raw)}, maxFilters)
	if errors.Is(err, store.ErrCloudflareActivityFilterLimit) {
		writeCloudflareActivityError(w, http.StatusConflict, "limit_reached", "you already have the most saved filters allowed; delete one first")
		return
	}
	if err != nil {
		rt.internalError(w, "api: create cloudflare activity filter", err)
		return
	}
	writeJSON(w, http.StatusCreated, activityFilterView{ID: id, Name: in.Name, Query: in.Query})
}

func (rt *Router) handleDeleteCloudflareActivityFilter(w http.ResponseWriter, r *http.Request) {
	db := rt.activityFilterStore()
	if db == nil {
		writeCloudflareActivityError(w, http.StatusNotImplemented, "not_supported", "saved filters are not available")
		return
	}
	owner, err := rt.activityFilterOwner(r)
	if err != nil {
		rt.internalError(w, "api: cloudflare activity filters: resolve caller", err)
		return
	}
	err = db.DeleteCloudflareActivityFilter(r.Context(), owner, r.PathValue("id"))
	if errors.Is(err, store.ErrCloudflareActivityFilterNotFound) {
		writeCloudflareActivityError(w, http.StatusNotFound, "not_found", "no saved filter with that id")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete cloudflare activity filter", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
