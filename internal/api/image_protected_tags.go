package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/imagelife"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

type imageProtectedTagsResponse struct {
	Rules []imagelife.TagRule `json:"rules"`
}

var errTagRulesUnreadable = errors.New("the saved protected image tags cannot be read; fix or reset the images.protected_tags setting first")

// imageTagRules fails closed: an unreadable list blocks pruning instead of dropping the protection.
func (rt *Router) imageTagRules(ctx context.Context) ([]imagelife.TagRule, error) {
	// ref: 7d3a1b32a31b
	rules, err := imagelife.ParseTagRules(rt.imageSettings().String(ctx, runtimesettings.KeyImagesProtectedTags))
	if err != nil {
		return nil, errTagRulesUnreadable
	}
	return rules, nil
}

// protectImageTags marks protected-tag images as kept in a built plan.
func (rt *Router) protectImageTags(ctx context.Context, entries []imagelife.Entry) error {
	rules, err := rt.imageTagRules(ctx)
	if err != nil {
		return err
	}
	imagelife.ApplyTagRules(entries, rules)
	return nil
}

// ProtectedTag lets the registry prune skip tags an operator protected.
func (s registryTagSource) ProtectedTag(ctx context.Context, repository, tag string) bool {
	rules, err := s.rt.imageTagRules(ctx)
	if err != nil {
		return true
	}
	_, ok := imagelife.MatchTagRule(rules, repository, tag, nil)
	return ok
}

func (rt *Router) saveImageTagRules(ctx context.Context, rules []imagelife.TagRule, actor string) error {
	raw, err := json.Marshal(rules)
	if err != nil {
		return fmt.Errorf("encode protected tags: %w", err)
	}
	val, err := json.Marshal(string(raw))
	if err != nil {
		return fmt.Errorf("encode protected tags: %w", err)
	}
	if _, err := rt.imageSettings().Set(ctx, runtimesettings.KeyImagesProtectedTags, val, actor); err != nil {
		return fmt.Errorf("save protected tags: %w", err)
	}
	return nil
}

func normalizeTagRule(r imagelife.TagRule) imagelife.TagRule {
	r.Scope, r.Pattern = strings.TrimSpace(r.Scope), strings.TrimSpace(r.Pattern)
	if r.Scope == "" {
		r.Scope = imagelife.ScopeGlobal
	}
	return r
}

// handleListImageProtectedTags handles GET /api/v1/images/protected-tags: the tag patterns image retention and prune never remove.
func (rt *Router) handleListImageProtectedTags(w http.ResponseWriter, r *http.Request) {
	rules, err := rt.imageTagRules(r.Context())
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if rules == nil {
		rules = []imagelife.TagRule{}
	}
	writeJSON(w, http.StatusOK, imageProtectedTagsResponse{Rules: rules})
}

// handleAddImageProtectedTag handles POST /api/v1/images/protected-tags: protects a tag pattern, globally or per app or repository. Adding a rule twice is a no-op.
func (rt *Router) handleAddImageProtectedTag(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[imagelife.TagRule](w, r, 4<<10)
	if !ok {
		return
	}
	rule := normalizeTagRule(req)
	if err := imagelife.CheckTagRule(rule); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	imageKeepMu.Lock()
	defer imageKeepMu.Unlock()
	rules, err := rt.imageTagRules(r.Context())
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	for _, ex := range rules {
		if ex == rule {
			writeJSON(w, http.StatusOK, imageProtectedTagsResponse{Rules: rules})
			return
		}
	}
	if len(rules) >= imagelife.TagRulesMax {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("at most %d protected tag rules", imagelife.TagRulesMax))
		return
	}
	rules = append(rules, rule)
	if err := rt.saveImageTagRules(r.Context(), rules, rt.accessActor(r).name); err != nil {
		rt.internalError(w, "api: save protected tags failed", err)
		return
	}
	rt.auditImageRetention(r, "images.protected_tag_added", "", map[string]any{"scope": rule.Scope, "pattern": rule.Pattern})
	writeJSON(w, http.StatusCreated, imageProtectedTagsResponse{Rules: rules})
}

// handleDeleteImageProtectedTag handles DELETE /api/v1/images/protected-tags: stops protecting one tag pattern (scope and pattern query).
func (rt *Router) handleDeleteImageProtectedTag(w http.ResponseWriter, r *http.Request) {
	rule := normalizeTagRule(imagelife.TagRule{Scope: r.URL.Query().Get("scope"), Pattern: r.URL.Query().Get("pattern")})
	if rule.Pattern == "" {
		writeError(w, http.StatusBadRequest, "pattern is required")
		return
	}
	imageKeepMu.Lock()
	defer imageKeepMu.Unlock()
	rules, err := rt.imageTagRules(r.Context())
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	kept := make([]imagelife.TagRule, 0, len(rules))
	for _, ex := range rules {
		if ex != rule {
			kept = append(kept, ex)
		}
	}
	if len(kept) == len(rules) {
		writeError(w, http.StatusNotFound, "no such protected tag rule")
		return
	}
	if err := rt.saveImageTagRules(r.Context(), kept, rt.accessActor(r).name); err != nil {
		rt.internalError(w, "api: save protected tags failed", err)
		return
	}
	rt.auditImageRetention(r, "images.protected_tag_removed", "", map[string]any{"scope": rule.Scope, "pattern": rule.Pattern})
	writeJSON(w, http.StatusOK, imageProtectedTagsResponse{Rules: kept})
}
