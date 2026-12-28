package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/alerting"
)

const (
	preferencePushKey       = "push_prefs"
	preferenceEventPushPref = "preferences.push.updated"
)

// pushPreferences is what one user wants browser pushes about. The zero value is everything.
type pushPreferences struct {
	MutedProjects []string `json:"muted_projects"`
	// MinSeverity is "", "warning" or "critical"; notices without a severity always pass.
	MinSeverity string `json:"min_severity"`
	// MutedEvents holds alerting.PushCategories the user does not want.
	MutedEvents []string `json:"muted_events"`
}

var pushSeverityRank = map[string]int{
	alerting.SeverityInfo:     1,
	alerting.SeverityWarning:  2,
	alerting.SeverityCritical: 3,
}

func parsePushPreferences(raw []byte) (pushPreferences, error) {
	// ref: 11e58abe6434
	var doc pushPreferences
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return doc, errors.New("body must be a JSON object with muted_projects, min_severity and muted_events")
	}
	switch doc.MinSeverity {
	case "", alerting.SeverityWarning, alerting.SeverityCritical:
	default:
		return doc, errors.New("min_severity must be warning, critical or empty")
	}
	if doc.MutedProjects == nil {
		doc.MutedProjects = []string{}
	}
	for _, e := range doc.MutedEvents {
		if !slices.Contains(alerting.PushCategories, e) {
			return doc, errors.New("muted_events must be any of " + strings.Join(alerting.PushCategories, ", "))
		}
	}
	if doc.MutedEvents == nil {
		doc.MutedEvents = []string{}
	}
	slices.Sort(doc.MutedEvents)
	doc.MutedEvents = slices.Compact(doc.MutedEvents)
	slices.Sort(doc.MutedProjects)
	doc.MutedProjects = slices.Compact(doc.MutedProjects)
	return doc, nil
}

type pushPreferenceReader interface {
	GetUserPreference(ctx context.Context, userID, key string) (string, bool, error)
}

// wanted applies the user's own muting. Approvals and notices addressed to
// one account are never muted, and a read failure delivers.
func (p *PushRecipients) wanted(ctx context.Context, userID string, audience alerting.PushAudience) bool {
	db, ok := p.db.(pushPreferenceReader)
	if !ok || audience.DeployOnly || audience.UserID != "" {
		return true
	}
	raw, found, err := db.GetUserPreference(ctx, userID, preferencePushKey)
	if err != nil || !found {
		return true
	}
	prefs, err := parsePushPreferences([]byte(raw))
	if err != nil {
		return true
	}
	if rank := pushSeverityRank[audience.Severity]; rank > 0 && rank < pushSeverityRank[prefs.MinSeverity] {
		return false
	}
	if slices.Contains(prefs.MutedEvents, alerting.PushCategoryOf(ctx, audience)) {
		return false
	}
	if len(prefs.MutedProjects) == 0 {
		return true
	}
	project := audience.ProjectID
	if audience.AppName != "" {
		lookup := p.db.OwnerOfApp
		if audience.Database {
			lookup = p.db.OwnerOfDatabase
		}
		if owner, err := lookup(ctx, audience.AppName); err == nil && owner != nil {
			project = owner.ProjectID
		}
	}
	return project == "" || !slices.Contains(prefs.MutedProjects, project)
}

// handleGetMePushPreferences answers GET /api/v1/me/preferences/push.
func (rt *Router) handleGetMePushPreferences(w http.ResponseWriter, r *http.Request) {
	userID, _, ok := rt.accountCaller(w, r, AbilityRead)
	if !ok {
		return
	}
	db := rt.userPreferencesDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "preferences are not available on this server")
		return
	}
	v, found, err := db.GetUserPreference(r.Context(), userID, preferencePushKey)
	if err != nil {
		rt.internalError(w, "api: get push preferences failed", err)
		return
	}
	out := pushPreferences{MutedProjects: []string{}, MutedEvents: []string{}}
	if found {
		if doc, err := parsePushPreferences([]byte(v)); err == nil {
			out = doc
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePutMePushPreferences answers PUT /api/v1/me/preferences/push.
func (rt *Router) handlePutMePushPreferences(w http.ResponseWriter, r *http.Request) {
	userID, viaSession, ok := rt.accountCaller(w, r, AbilityRead)
	if !ok {
		return
	}
	db := rt.userPreferencesDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "preferences are not available on this server")
		return
	}
	var raw json.RawMessage
	if err := decodeJSONBody(r, &raw); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	doc, err := parsePushPreferences(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	value, err := json.Marshal(doc)
	if err != nil {
		rt.internalError(w, "api: encode push preferences failed", err)
		return
	}
	if err := db.SetUserPreference(r.Context(), userID, preferencePushKey, string(value), rt.preferencesMaxBytes(r)); err != nil {
		rt.internalError(w, "api: save push preferences failed", err)
		return
	}
	rt.recordAccountAction(r, userID, viaSession, preferenceEventPushPref, http.StatusOK)
	writeJSON(w, http.StatusOK, doc)
}
