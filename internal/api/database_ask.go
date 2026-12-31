package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"

	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/nlquery"
	"github.com/glincker/levelrail/internal/store"
)

type databaseAskDeps struct {
	svc     *nlquery.Service
	limiter *apiRateLimiter
}

// WithDatabaseAsk enables asking a database a question in plain language; nil leaves the routes answering 501.
func WithDatabaseAsk(svc *nlquery.Service) Option {
	return func(rt *Router) {
		if svc == nil {
			return
		}
		l := newAPIRateLimiter(1)
		l.source = func() int { return svc.PerUserPerMinute(context.Background()) }
		rt.databaseAsk = &databaseAskDeps{svc: svc, limiter: l}
	}
}

// databaseAskSends names everything about a database that reaches the AI provider.
var databaseAskSends = []string{"table_names", "column_names", "column_types", "question"}

type databaseAskStatusResponse struct {
	Enabled          bool     `json:"enabled"`
	DatabaseEnabled  bool     `json:"database_enabled"`
	Configured       bool     `json:"configured"`
	Supported        bool     `json:"supported"`
	Provider         string   `json:"provider,omitempty"`
	Model            string   `json:"model,omitempty"`
	Sends            []string `json:"sends"`
	MaxQuestionChars int      `json:"max_question_chars"`
}

type databaseAskSettingsRequest struct {
	Enabled bool `json:"enabled"`
}

type databaseAskRequest struct {
	Question string `json:"question"`
}

type databaseAskResponse struct {
	Reason    string `json:"reason"`
	SQL       string `json:"sql,omitempty"`
	Message   string `json:"message,omitempty"`
	Provider  string `json:"provider,omitempty"`
	Tables    int    `json:"tables"`
	Truncated bool   `json:"truncated"`
}

const databaseAskBodyLimit = 64 << 10

var errDatabaseAskAnswered = errors.New("api: database ask: response already written")

// askDatabase loads the managed database of the path; only managed ones can opt in.
func (rt *Router) askDatabase(w http.ResponseWriter, r *http.Request) (dbviewer.Dialect, bool) {
	if rt.databaseAsk == nil {
		writeError(w, http.StatusNotImplemented, "asking in plain language is not configured on this control plane")
		return "", false
	}
	name := r.PathValue("name")
	desired, err := rt.databases.GetDesiredDatabase(r.Context(), name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return "", false
	}
	if err != nil {
		rt.internalError(w, "api: database ask: load database failed", err, slog.String("name", name))
		return "", false
	}
	dialect, _ := watchDialect(desired.Engine)
	return dialect, true
}

func (rt *Router) handleGetDatabaseAsk(w http.ResponseWriter, r *http.Request) {
	dialect, ok := rt.askDatabase(w, r)
	if !ok {
		return
	}
	rt.writeDatabaseAskStatus(w, r, dialect)
}

func (rt *Router) writeDatabaseAskStatus(w http.ResponseWriter, r *http.Request, dialect dbviewer.Dialect) {
	name := r.PathValue("name")
	st, err := rt.databaseAsk.svc.Status(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: database ask: read status failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, databaseAskStatusResponse{
		Enabled: st.Enabled, DatabaseEnabled: st.DatabaseEnabled, Configured: st.Configured, Supported: dialect != "",
		Provider: st.Provider, Model: st.Model, Sends: databaseAskSends, MaxQuestionChars: st.MaxQuestionChars,
	})
}

func (rt *Router) handlePutDatabaseAsk(w http.ResponseWriter, r *http.Request) {
	dialect, ok := rt.askDatabase(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[databaseAskSettingsRequest](w, r, databaseAskBodyLimit, decodeStrict())
	if !ok {
		return
	}
	if req.Enabled && dialect == "" {
		writeError(w, http.StatusBadRequest, "this database engine has no SQL console")
		return
	}
	name := r.PathValue("name")
	_, by, _, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: database ask: resolve caller failed", err, slog.String("name", name))
		return
	}
	err = rt.databaseAsk.svc.SetDatabase(r.Context(), name, req.Enabled, by)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: database ask: save setting failed", err, slog.String("name", name))
		return
	}
	fingerprint := "ask-disable"
	if req.Enabled {
		fingerprint = "ask-enable"
	}
	noteStatement(r, fingerprint, "database_ask.enabled="+strconv.FormatBool(req.Enabled), 0)
	rt.writeDatabaseAskStatus(w, r, dialect)
}

// handleDatabaseAsk returns a statement for the editor. It never executes one.
func (rt *Router) handleDatabaseAsk(w http.ResponseWriter, r *http.Request) {
	dialect, ok := rt.askDatabase(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[databaseAskRequest](w, r, databaseAskBodyLimit, decodeStrict())
	if !ok {
		return
	}
	name := r.PathValue("name")
	ptype, pid, _, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: database ask: resolve caller failed", err, slog.String("name", name))
		return
	}
	if allowed, retry := rt.databaseAsk.limiter.allow(ptype + ":" + pid); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		writeError(w, http.StatusTooManyRequests, "too many questions, try again shortly")
		return
	}
	ans, err := rt.databaseAsk.svc.Ask(r.Context(), nlquery.Request{
		Database: name, Question: req.Question, Dialect: dialect,
		SchemaRows: rt.databaseViewerLimits(r.Context()).SchemaRows,
		Schema: func(ctx context.Context) ([]dbviewer.SchemaNode, error) {
			target, _, ok := rt.viewerTarget(w, r, false)
			if !ok {
				return nil, errDatabaseAskAnswered
			}
			return target.Schema(ctx)
		},
	})
	if errors.Is(err, errDatabaseAskAnswered) {
		return
	}
	if err != nil {
		rt.writeViewerError(w, "api: database ask failed", name, err)
		return
	}
	provider := ans.Provider
	if provider == "" {
		provider = "none"
	}
	noteStatement(r, "ask:"+provider+":"+ans.Reason,
		fmt.Sprintf("provider=%s tables=%d outcome=%s", provider, ans.Tables, ans.Reason), ans.Tables)
	writeJSON(w, http.StatusOK, databaseAskResponse{
		Reason: ans.Reason, SQL: ans.SQL, Message: ans.Message, Provider: ans.Provider,
		Tables: ans.Tables, Truncated: ans.Truncated,
	})
}
