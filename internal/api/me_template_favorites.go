package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
)

const (
	preferenceTemplateFavoritesKey   = "template_favorites"
	preferenceEventTemplateFavorites = "preferences.template_favorites.updated"
)

var templateIDPattern = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

type meTemplateFavorites struct {
	Favorites []string `json:"favorites"`
	Recent    []string `json:"recent"`
}

// parseTemplateFavorites rejects unknown fields and malformed template ids.
func parseTemplateFavorites(raw []byte) (meTemplateFavorites, error) {
	// ref: a249cccbd117
	var doc meTemplateFavorites
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return doc, errors.New("body must be a JSON object with favorites and recent lists")
	}
	for _, list := range []*[]string{&doc.Favorites, &doc.Recent} {
		if *list == nil {
			*list = []string{}
		}
		for _, id := range *list {
			if !templateIDPattern.MatchString(id) {
				return doc, errors.New("invalid template id")
			}
		}
	}
	return doc, nil
}

// handleGetMeTemplateFavorites returns your own starred and recently used templates.
func (rt *Router) handleGetMeTemplateFavorites(w http.ResponseWriter, r *http.Request) {
	userID, _, ok := rt.accountCaller(w, r, AbilityRead)
	if !ok {
		return
	}
	db := rt.userPreferencesDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "preferences are not available on this server")
		return
	}
	v, found, err := db.GetUserPreference(r.Context(), userID, preferenceTemplateFavoritesKey)
	if err != nil {
		rt.internalError(w, "api: get template favorites failed", err)
		return
	}
	out := meTemplateFavorites{Favorites: []string{}, Recent: []string{}}
	if found {
		if doc, err := parseTemplateFavorites([]byte(v)); err == nil {
			out = doc
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePutMeTemplateFavorites replaces your starred and recently used templates.
func (rt *Router) handlePutMeTemplateFavorites(w http.ResponseWriter, r *http.Request) {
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
	doc, err := parseTemplateFavorites(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	value, err := json.Marshal(doc)
	if err != nil {
		rt.internalError(w, "api: encode template favorites failed", err)
		return
	}
	if err := db.SetUserPreference(r.Context(), userID, preferenceTemplateFavoritesKey, string(value), rt.preferencesMaxBytes(r)); err != nil {
		if errors.Is(err, store.ErrUserPreferenceTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "template favorites are larger than the preference size limit")
			return
		}
		rt.internalError(w, "api: save template favorites failed", err)
		return
	}
	rt.recordAccountAction(r, userID, viaSession, preferenceEventTemplateFavorites, http.StatusOK)
	writeJSON(w, http.StatusOK, doc)
}
