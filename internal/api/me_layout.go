package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

const (
	preferenceLayoutKey        = "layout"
	preferenceEventLayout      = "preferences.layout.updated"
	preferenceEventLayoutReset = "preferences.layout.reset"
	layoutVersion              = 1
)

// layoutDelta stores only what the person changed against the mode's ranking.
type layoutDelta struct {
	Order   []string `json:"order,omitempty"`
	Primary []string `json:"primary,omitempty"`
	More    []string `json:"more,omitempty"`
	Hidden  []string `json:"hidden,omitempty"`
}

type layoutNav struct {
	Groups layoutDelta         `json:"groups"`
	Items  layoutDelta         `json:"items"`
	Order  map[string][]string `json:"itemOrder,omitempty"`
}

type layoutPage struct {
	Path  string `json:"path"`
	Title string `json:"title"`
}

type layoutDoc struct {
	V            int          `json:"v"`
	Nav          *layoutNav   `json:"nav,omitempty"`
	NavPins      []string     `json:"navPins,omitempty"`
	SettingsPins []string     `json:"settingsPins,omitempty"`
	Pages        []layoutPage `json:"pages,omitempty"`
	Cards        *layoutDelta `json:"cards,omitempty"`
}

type meLayoutResource struct {
	Layout json.RawMessage `json:"layout"`
}

// canonicalLayout rejects unknown fields and versions, and returns the compact stored form.
func canonicalLayout(raw []byte) (string, error) {
	// ref: f88f5dc59b56
	var doc layoutDoc
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return "", errors.New("layout must be a JSON object with the known fields only: " + err.Error())
	}
	if doc.V != layoutVersion {
		return "", errors.New("layout version v must be 1")
	}
	out, err := json.Marshal(doc)
	return string(out), err
}

// handleGetMeLayout returns your own saved layout, or null.
func (rt *Router) handleGetMeLayout(w http.ResponseWriter, r *http.Request) {
	userID, _, ok := rt.accountCaller(w, r, AbilityRead)
	if !ok {
		return
	}
	db := rt.userPreferencesDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "preferences are not available on this server")
		return
	}
	v, found, err := db.GetUserPreference(r.Context(), userID, preferenceLayoutKey)
	if err != nil {
		rt.internalError(w, "api: get layout preference failed", err)
		return
	}
	out := meLayoutResource{}
	if found {
		if c, err := canonicalLayout([]byte(v)); err == nil {
			out.Layout = json.RawMessage(c)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePutMeLayout saves your layout; the body is the layout document.
func (rt *Router) handlePutMeLayout(w http.ResponseWriter, r *http.Request) {
	userID, viaSession, ok := rt.accountCaller(w, r, AbilityWrite)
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
	value, err := canonicalLayout(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := db.SetUserPreference(r.Context(), userID, preferenceLayoutKey, value, rt.preferencesMaxBytes(r)); err != nil {
		if errors.Is(err, store.ErrUserPreferenceTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "layout is larger than the preference size limit")
			return
		}
		rt.internalError(w, "api: save layout preference failed", err)
		return
	}
	rt.recordAccountAction(r, userID, viaSession, preferenceEventLayout, http.StatusOK)
	writeJSON(w, http.StatusOK, meLayoutResource{Layout: json.RawMessage(value)})
}

// handleDeleteMeLayout drops your saved layout so the mode's layout applies.
func (rt *Router) handleDeleteMeLayout(w http.ResponseWriter, r *http.Request) {
	userID, viaSession, ok := rt.accountCaller(w, r, AbilityWrite)
	if !ok {
		return
	}
	db := rt.userPreferencesDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "preferences are not available on this server")
		return
	}
	if err := db.DeleteUserPreference(r.Context(), userID, preferenceLayoutKey); err != nil {
		rt.internalError(w, "api: reset layout preference failed", err)
		return
	}
	rt.recordAccountAction(r, userID, viaSession, preferenceEventLayoutReset, http.StatusOK)
	writeJSON(w, http.StatusOK, meLayoutResource{})
}
