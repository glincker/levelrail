package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	attentionHistoryLimit    = 100
	attentionHistoryMaxLimit = 500
)

type attentionHistoryEntry struct {
	ID              string     `json:"id"`
	Key             string     `json:"key"`
	Kind            string     `json:"kind"`
	Subject         string     `json:"subject"`
	Severity        string     `json:"severity"`
	Title           string     `json:"title"`
	Detail          string     `json:"detail,omitempty"`
	Link            string     `json:"link"`
	OpenedAt        time.Time  `json:"opened_at"`
	ClearedAt       *time.Time `json:"cleared_at,omitempty"`
	DurationSeconds int64      `json:"duration_seconds"`
	NotifiedAt      *time.Time `json:"notified_at,omitempty"`
	SilencedBy      string     `json:"silenced_by,omitempty"`
	Silenced        bool       `json:"silenced,omitempty"`
	SendError       string     `json:"send_error,omitempty"`
}

type attentionHistoryResponse struct {
	Items []attentionHistoryEntry `json:"items"`
}

// handleAttentionHistory handles GET /api/v1/attention/history. An instance admin sees
// every episode; others only those a read only viewer sees, about a resource they can read.
func (rt *Router) handleAttentionHistory(w http.ResponseWriter, r *http.Request) {
	// ref: 2e6f4aa885f7
	db, ok := rt.apps.(attentionEpisodeStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "warning history is not configured")
		return
	}
	limit := attentionHistoryLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > attentionHistoryMaxLimit {
			writeError(w, http.StatusBadRequest, "limit must be from 1 to "+strconv.Itoa(attentionHistoryMaxLimit))
			return
		}
		limit = n
	}
	abilities, err := rt.callerAbilities(r)
	if err != nil {
		rt.internalError(w, "api: attention history: resolve caller abilities", err)
		return
	}
	canSee, err := rt.scopeVisibility(r)
	if err != nil {
		rt.internalError(w, "api: attention history: visibility", err)
		return
	}
	// Filtering happens after the read, so scan the newest rows up to the cap.
	rows, err := db.ListAttentionEpisodes(r.Context(), r.URL.Query().Get("open") == "true", attentionHistoryMaxLimit)
	if err != nil {
		rt.internalError(w, "api: attention history: list", err)
		return
	}
	admin := rt.isInstanceAdmin(r, abilities)
	out := attentionHistoryResponse{Items: []attentionHistoryEntry{}}
	now := time.Now()
	for _, e := range rows {
		if len(out.Items) == limit {
			break
		}
		if !admin && (!e.ReadVisible || !canSee(attentionScope(e.Kind, e.Resource, e.Link))) {
			continue
		}
		out.Items = append(out.Items, attentionHistoryFrom(e, admin, now))
	}
	writeJSON(w, http.StatusOK, out)
}

func attentionHistoryFrom(e store.AttentionEpisode, admin bool, now time.Time) attentionHistoryEntry {
	out := attentionHistoryEntry{
		ID: e.ID, Key: e.Key, Kind: e.Kind, Subject: e.Resource, Severity: e.Severity, Title: e.Title, Detail: e.Detail,
		Link: e.Link, OpenedAt: e.OpenedAt, Silenced: e.Silenced || e.SilencedBy != "", SilencedBy: e.SilencedBy,
	}
	end := now
	if !e.ClearedAt.IsZero() {
		out.ClearedAt, end = &e.ClearedAt, e.ClearedAt
	}
	out.DurationSeconds = int64(end.Sub(e.OpenedAt) / time.Second)
	if !e.NotifiedAt.IsZero() {
		out.NotifiedAt = &e.NotifiedAt
	}
	// Delivery errors name channels and hosts, which only an admin manages.
	if admin {
		out.SendError = e.SendError
	}
	return out
}
