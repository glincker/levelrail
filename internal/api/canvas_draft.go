package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	canvasDraftKeyPrefix      = "canvas_draft:"
	canvasDraftEventUpdated   = "preferences.canvas_draft.updated"
	canvasDraftEventDiscarded = "preferences.canvas_draft.discarded"
	canvasDraftDefaultBytes   = 32768
	canvasDraftDefaultCount   = 50
	// canvasDraftNoteMaxRunes keeps the deploy note a short activity line, like a commit subject; the draft byte cap still bounds the whole doc.
	canvasDraftNoteMaxRunes = 280
)

var (
	canvasDraftNameRe     = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	canvasDraftEnvRe      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
	canvasDraftIDRe       = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	canvasDraftImageRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@-]{0,254}$`)
	canvasDraftVersionRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)
	canvasDraftTemplateRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	canvasDraftNodeRe     = regexp.MustCompile(`^(app|database):[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	canvasDraftEngines    = map[string]bool{"postgres": true, "redis": true, "mysql": true}
)

// canvasDraftStore is the slice of the store the draft routes need.
type canvasDraftStore interface {
	userPreferencesStore
	CountUserPreferencesWithPrefix(ctx context.Context, userID, prefix string) (int, error)
}

// canvasDraftOp carries names, images, ports and env var names only. Any other
// field, such as an env value, fails the strict decode.
type canvasDraftOp struct {
	ID       string  `json:"id"`
	Type     string  `json:"type"`
	Name     *string `json:"name,omitempty"`
	Image    *string `json:"image,omitempty"`
	Port     *int    `json:"port,omitempty"`
	Engine   *string `json:"engine,omitempty"`
	Version  *string `json:"version,omitempty"`
	App      *string `json:"app,omitempty"`
	Database *string `json:"database,omitempty"`
	EnvVar   *string `json:"envVar,omitempty"`
	Via      *string `json:"via,omitempty"`
	// TemplateID and Target are catalog and app names; wiring never carries a value.
	TemplateID *string `json:"templateId,omitempty"`
	Target     *string `json:"target,omitempty"`
}

type canvasDraftPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type canvasDraftDoc struct {
	Ops        []canvasDraftOp             `json:"ops"`
	Placements map[string]canvasDraftPoint `json:"placements"`
	Note       string                      `json:"note,omitempty"`
}

type canvasDraftRequest struct {
	Ops        []canvasDraftOp             `json:"ops"`
	Placements map[string]canvasDraftPoint `json:"placements"`
	BaseHash   string                      `json:"base_hash"`
	Note       string                      `json:"note,omitempty"`
}

type canvasDraftResource struct {
	Ops        []canvasDraftOp             `json:"ops"`
	Placements map[string]canvasDraftPoint `json:"placements"`
	Note       string                      `json:"note,omitempty"`
	Hash       string                      `json:"hash"`
}

func emptyCanvasDraft() canvasDraftResource {
	// ref: 249c7096c51b
	return canvasDraftResource{Ops: []canvasDraftOp{}, Placements: map[string]canvasDraftPoint{}}
}

func (rt *Router) canvasDraftDB() canvasDraftStore {
	for _, c := range []any{rt.policies, rt.apps, rt.tokens, rt.auditLog} {
		if s, ok := c.(canvasDraftStore); ok {
			return s
		}
	}
	return nil
}

func (rt *Router) canvasDraftLimits(r *http.Request) (maxBytes, maxProjects int) {
	if rt.runtimeSettings == nil {
		return canvasDraftDefaultBytes, canvasDraftDefaultCount
	}
	ctx := r.Context()
	return rt.runtimeSettings.Limit(ctx, runtimesettings.KeyCanvasDraftMaxBytes),
		rt.runtimeSettings.Limit(ctx, runtimesettings.KeyCanvasDraftMaxProjects)
}

func canvasDraftHash(stored []byte) string {
	sum := sha256.Sum256(stored)
	return hex.EncodeToString(sum[:])
}

func matches(re *regexp.Regexp, s *string) bool { return s != nil && re.MatchString(*s) }

// validCanvasDraftOp accepts the op types the web draft produces and nothing else.
func validCanvasDraftOp(op canvasDraftOp) bool {
	if !canvasDraftIDRe.MatchString(op.ID) {
		return false
	}
	has := map[string]bool{
		"name": op.Name != nil, "image": op.Image != nil, "port": op.Port != nil, "engine": op.Engine != nil,
		"version": op.Version != nil, "app": op.App != nil, "database": op.Database != nil, "envVar": op.EnvVar != nil, "via": op.Via != nil,
		"templateId": op.TemplateID != nil, "target": op.Target != nil,
	}
	only := func(keep ...string) bool {
		allowed := map[string]bool{}
		for _, k := range keep {
			allowed[k] = true
		}
		for k, set := range has {
			if set && !allowed[k] {
				return false
			}
		}
		return true
	}
	switch op.Type {
	case "add-app":
		return only("name", "image", "port") && matches(canvasDraftNameRe, op.Name) && matches(canvasDraftImageRe, op.Image) &&
			op.Port != nil && *op.Port >= 1 && *op.Port <= 65535
	case "add-database":
		return only("name", "engine", "version") && matches(canvasDraftNameRe, op.Name) && op.Engine != nil &&
			canvasDraftEngines[*op.Engine] && (op.Version == nil || *op.Version == "" || matches(canvasDraftVersionRe, op.Version))
	case "connect":
		return only("app", "database", "envVar") && matches(canvasDraftNameRe, op.App) && matches(canvasDraftNameRe, op.Database) &&
			op.EnvVar != nil && (*op.EnvVar == "" || canvasDraftEnvRe.MatchString(*op.EnvVar))
	case "disconnect":
		return only("app", "database", "via") && matches(canvasDraftNameRe, op.App) && matches(canvasDraftNameRe, op.Database) &&
			(op.Via == nil || canvasDraftIDRe.MatchString(*op.Via))
	case "add-template":
		return only("templateId", "name") && matches(canvasDraftTemplateRe, op.TemplateID) && matches(canvasDraftNameRe, op.Name)
	case "add-service-ref":
		return only("app", "target", "envVar") && matches(canvasDraftNameRe, op.App) && matches(canvasDraftNameRe, op.Target) &&
			*op.App != *op.Target && matches(canvasDraftEnvRe, op.EnvVar)
	case "remove-app", "remove-database":
		return only("name") && matches(canvasDraftNameRe, op.Name)
	}
	return false
}

func validCanvasDraftPlacements(p map[string]canvasDraftPoint) bool {
	for k := range p {
		if !canvasDraftNodeRe.MatchString(k) {
			return false
		}
	}
	return true
}

// canvasDraftProject 404s a project that is unknown or closed to the caller and returns the preference key of the caller's draft.
// App and database names inside a draft are never resolved; they only go back to the caller who wrote them.
func (rt *Router) canvasDraftProject(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	ability := AbilityRead
	if r.Method != http.MethodGet {
		ability = AbilityWrite
	}
	if !rt.authorizeRefs(w, r, ability, notFoundAs(http.StatusNotFound, "project not found"), projectRef(id)) {
		return "", false
	}
	if _, err := rt.projects.GetProject(r.Context(), id); errors.Is(err, store.ErrProjectNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return "", false
	} else if err != nil {
		rt.internalError(w, "api: canvas draft: load project failed", err, slog.String("id", id))
		return "", false
	}
	return canvasDraftKeyPrefix + id, true
}

func readCanvasDraft(stored string) canvasDraftResource {
	out := emptyCanvasDraft()
	var doc canvasDraftDoc
	if json.Unmarshal([]byte(stored), &doc) != nil {
		return out
	}
	if doc.Ops != nil {
		out.Ops = doc.Ops
	}
	if doc.Placements != nil {
		out.Placements = doc.Placements
	}
	out.Note = doc.Note
	out.Hash = canvasDraftHash([]byte(stored))
	return out
}

// handleGetCanvasDraft returns the caller's own unapplied canvas changes for the project, empty when there are none.
func (rt *Router) handleGetCanvasDraft(w http.ResponseWriter, r *http.Request) {
	userID, _, ok := rt.accountCaller(w, r, AbilityRead)
	if !ok {
		return
	}
	db := rt.canvasDraftDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "canvas drafts are not available on this server")
		return
	}
	key, ok := rt.canvasDraftProject(w, r)
	if !ok {
		return
	}
	v, found, err := db.GetUserPreference(r.Context(), userID, key)
	if err != nil {
		rt.internalError(w, "api: get canvas draft failed", err)
		return
	}
	out := emptyCanvasDraft()
	if found {
		out = readCanvasDraft(v)
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePutCanvasDraft saves the caller's draft ops and placements, with an optional base_hash to refuse a stale overwrite.
func (rt *Router) handlePutCanvasDraft(w http.ResponseWriter, r *http.Request) {
	userID, viaSession, ok := rt.accountCaller(w, r, AbilityWrite)
	if !ok {
		return
	}
	db := rt.canvasDraftDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "canvas drafts are not available on this server")
		return
	}
	key, ok := rt.canvasDraftProject(w, r)
	if !ok {
		return
	}
	maxBytes, maxProjects := rt.canvasDraftLimits(r)
	raw, err := io.ReadAll(io.LimitReader(r.Body, int64(maxBytes)+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(raw) > maxBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "canvas draft is too large")
		return
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var req canvasDraftRequest
	if err := dec.Decode(&req); err != nil || dec.More() {
		writeError(w, http.StatusBadRequest, "body must be {ops, placements?, note?, base_hash?} with only known op fields (names, images, ports and env var names, never values)")
		return
	}
	for _, op := range req.Ops {
		if !validCanvasDraftOp(op) {
			writeError(w, http.StatusBadRequest, "unknown or invalid draft op")
			return
		}
	}
	if !validCanvasDraftPlacements(req.Placements) {
		writeError(w, http.StatusBadRequest, "placements must be keyed app:<name> or database:<name>")
		return
	}
	if utf8.RuneCountInString(req.Note) > canvasDraftNoteMaxRunes || strings.ContainsAny(req.Note, "\r\n") {
		writeError(w, http.StatusBadRequest, "note must be one line of at most 280 characters")
		return
	}
	doc := canvasDraftDoc{Ops: req.Ops, Placements: req.Placements, Note: req.Note}
	if doc.Ops == nil {
		doc.Ops = []canvasDraftOp{}
	}
	if doc.Placements == nil {
		doc.Placements = map[string]canvasDraftPoint{}
	}
	stored, err := json.Marshal(doc)
	if err != nil {
		rt.internalError(w, "api: encode canvas draft failed", err)
		return
	}
	if len(stored) > maxBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "canvas draft is too large")
		return
	}
	cur, found, err := db.GetUserPreference(r.Context(), userID, key)
	if err != nil {
		rt.internalError(w, "api: load canvas draft failed", err)
		return
	}
	if req.BaseHash != "" && (!found || canvasDraftHash([]byte(cur)) != req.BaseHash) {
		writeError(w, http.StatusConflict, "the draft changed elsewhere, reload it before saving")
		return
	}
	if !found {
		n, err := db.CountUserPreferencesWithPrefix(r.Context(), userID, canvasDraftKeyPrefix)
		if err != nil {
			rt.internalError(w, "api: count canvas drafts failed", err)
			return
		}
		if n >= maxProjects {
			writeError(w, http.StatusConflict, "too many projects have an unapplied canvas draft, apply or discard one first")
			return
		}
	}
	if err := db.SetUserPreference(r.Context(), userID, key, string(stored), maxBytes); err != nil {
		if errors.Is(err, store.ErrUserPreferenceTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "canvas draft is too large")
			return
		}
		rt.internalError(w, "api: save canvas draft failed", err)
		return
	}
	rt.recordAccountAction(r, userID, viaSession, canvasDraftEventUpdated, http.StatusOK)
	writeJSON(w, http.StatusOK, readCanvasDraft(string(stored)))
}

// handleDeleteCanvasDraft discards the caller's draft for the project.
func (rt *Router) handleDeleteCanvasDraft(w http.ResponseWriter, r *http.Request) {
	userID, viaSession, ok := rt.accountCaller(w, r, AbilityWrite)
	if !ok {
		return
	}
	db := rt.canvasDraftDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "canvas drafts are not available on this server")
		return
	}
	key, ok := rt.canvasDraftProject(w, r)
	if !ok {
		return
	}
	if err := db.DeleteUserPreference(r.Context(), userID, key); err != nil {
		rt.internalError(w, "api: discard canvas draft failed", err)
		return
	}
	rt.recordAccountAction(r, userID, viaSession, canvasDraftEventDiscarded, http.StatusOK)
	writeJSON(w, http.StatusOK, emptyCanvasDraft())
}
