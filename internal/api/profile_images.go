package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // registers the JPEG decoder for image.Decode
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// A re-encoded PNG can be larger than a compressed JPEG upload; this bounds the growth.
	imageStoredFactor = 8
	imageSniffBytes   = 512
	imageMimePNG      = "image/png"
	imageMimeJPEG     = "image/jpeg"
)

type imageProblem struct {
	status int
	code   string
	msg    string
}

// reencodeImage returns the PNG bytes, or a problem. The header is read with
// DecodeConfig first so a tiny file that declares a huge size is never decoded.
func reencodeImage(raw []byte, declared string, maxDim int, maxStored int64) ([]byte, *imageProblem) {
	if len(raw) == 0 {
		return nil, &imageProblem{http.StatusBadRequest, errCodeImageInvalid, "the image is empty"}
	}
	sniffed := http.DetectContentType(raw[:min(imageSniffBytes, len(raw))])
	if sniffed != imageMimePNG && sniffed != imageMimeJPEG {
		return nil, &imageProblem{http.StatusUnsupportedMediaType, errCodeImageUnsupported, "only PNG and JPEG images are accepted"}
	}
	// A declared PNG or JPEG that the bytes contradict is refused; other declared types are ignored.
	if d := strings.ToLower(strings.TrimSpace(strings.SplitN(declared, ";", 2)[0])); (d == imageMimePNG || d == imageMimeJPEG) && d != sniffed {
		return nil, &imageProblem{http.StatusUnsupportedMediaType, errCodeImageUnsupported, "the content type does not match the image bytes"}
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, &imageProblem{http.StatusBadRequest, errCodeImageInvalid, "the image could not be read"}
	}
	if cfg.Width > maxDim || cfg.Height > maxDim {
		return nil, &imageProblem{http.StatusBadRequest, errCodeImageDimensions, fmt.Sprintf("the image is larger than %d by %d pixels", maxDim, maxDim)}
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, &imageProblem{http.StatusBadRequest, errCodeImageInvalid, "the image could not be read"}
	}
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.DefaultCompression}).Encode(&buf, img); err != nil {
		return nil, &imageProblem{http.StatusBadRequest, errCodeImageInvalid, "the image could not be re-encoded"}
	}
	if int64(buf.Len()) > maxStored {
		return nil, &imageProblem{http.StatusRequestEntityTooLarge, errCodeImageTooLarge, "the image is too detailed; use a smaller one"}
	}
	return buf.Bytes(), nil
}

// readUploadImage reads the raw request body under the runtime size and dimension limits and
// returns the re-encoded PNG with its SHA-256. On failure it has already written the response.
func (rt *Router) readUploadImage(w http.ResponseWriter, r *http.Request, bytesKey, dimKey string) (encoded []byte, sha string, ok bool) {
	maxBytes := int64(rt.runtimeSettings.Int(r.Context(), bytesKey))
	maxDim := rt.runtimeSettings.Int(r.Context(), dimKey)
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBytes))
	if err != nil {
		writeCodedError(w, http.StatusRequestEntityTooLarge, errCodeImageTooLarge, fmt.Sprintf("the image is larger than %d bytes", maxBytes))
		return nil, "", false
	}
	return finishImage(w, raw, r.Header.Get("Content-Type"), maxBytes, maxDim)
}

// finishImage validates and re-encodes raw, writing the problem response on failure.
func finishImage(w http.ResponseWriter, raw []byte, declared string, maxBytes int64, maxDim int) (encoded []byte, sha string, ok bool) {
	encoded, prob := reencodeImage(raw, declared, maxDim, maxBytes*imageStoredFactor)
	if prob != nil {
		writeCodedError(w, prob.status, prob.code, prob.msg)
		return nil, "", false
	}
	sum := sha256.Sum256(encoded)
	return encoded, hex.EncodeToString(sum[:]), true
}

// serveStoredImage writes an image with the headers that keep it inert in a browser.
func serveStoredImage(w http.ResponseWriter, r *http.Request, a store.OrgAvatar) {
	etag := `"` + a.SHA + `"`
	h := w.Header()
	h.Set("Content-Type", a.Mime)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, no-cache")
	h.Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Length", strconv.Itoa(len(a.Bytes)))
	_, _ = w.Write(a.Bytes)
}

// handlePutOrganizationBannerImage handles PUT /api/v1/organizations/{id}/banner-image.
func (rt *Router) handlePutOrganizationBannerImage(w http.ResponseWriter, r *http.Request) {
	rt.putOrganizationBannerImage(w, r, func(string) ([]byte, string, bool) {
		return rt.readUploadImage(w, r, runtimesettings.KeyOrgsBannerMaxBytes, runtimesettings.KeyOrgsBannerMaxDimension)
	}, new(string))
}

// putOrganizationBannerImage checks the caller, then stores what read produces; read gets the org id.
func (rt *Router) putOrganizationBannerImage(w http.ResponseWriter, r *http.Request, read func(string) ([]byte, string, bool), sourceHost *string) {
	id := r.PathValue("id")
	db := rt.orgProfile()
	if db == nil {
		rt.internalError(w, "api: put banner image", errors.New("store lacks organization profiles"))
		return
	}
	caller, err := rt.resolveTeamCaller(r, id)
	if err != nil {
		rt.internalError(w, "api: put banner image: caller", err)
		return
	}
	if !caller.canManage(id) {
		writeError(w, http.StatusForbidden, manageDeniedMessage(id))
		return
	}
	if _, err := rt.organizations.GetOrganization(r.Context(), id); errors.Is(err, store.ErrOrganizationNotFound) {
		writeError(w, http.StatusNotFound, "organization not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: put banner image: load", err, slog.String("id", id))
		return
	}
	encoded, sha, ok := read(id)
	if !ok {
		return
	}
	if err := db.SetOrganizationBannerImage(r.Context(), id, store.OrgAvatar{Mime: imageMimePNG, Bytes: encoded, SHA: sha}); err != nil {
		rt.internalError(w, "api: put banner image", err, slog.String("id", id))
		return
	}
	rt.auditOrgAction(r, AuditActionOrgBannerImageUpdated, id, map[string]any{"org_id": id, "bytes": len(encoded), "source_host": *sourceHost})
	rt.recordTeamEvent(r, id, caller.userID, AuditActionOrgBannerImageUpdated, "", "")
	o, err := rt.organizations.GetOrganization(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: put banner image: reload", err, slog.String("id", id))
		return
	}
	writeJSON(w, http.StatusOK, toOrganizationResource(o))
}

// handleGetOrganizationBannerImage handles GET /api/v1/organizations/{id}/banner-image.
func (rt *Router) handleGetOrganizationBannerImage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	db := rt.orgProfile()
	if db == nil {
		rt.internalError(w, "api: get banner image", errors.New("store lacks organization profiles"))
		return
	}
	a, err := db.GetOrganizationBannerImage(r.Context(), id)
	if errors.Is(err, store.ErrOrgBannerImageNotFound) {
		writeError(w, http.StatusNotFound, "banner image not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get banner image", err, slog.String("id", id))
		return
	}
	serveStoredImage(w, r, a)
}

// handleDeleteOrganizationBannerImage handles DELETE /api/v1/organizations/{id}/banner-image.
func (rt *Router) handleDeleteOrganizationBannerImage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	db := rt.orgProfile()
	if db == nil {
		rt.internalError(w, "api: delete banner image", errors.New("store lacks organization profiles"))
		return
	}
	caller, err := rt.resolveTeamCaller(r, id)
	if err != nil {
		rt.internalError(w, "api: delete banner image: caller", err)
		return
	}
	if !caller.canManage(id) {
		writeError(w, http.StatusForbidden, manageDeniedMessage(id))
		return
	}
	err = db.DeleteOrganizationBannerImage(r.Context(), id)
	if errors.Is(err, store.ErrOrgBannerImageNotFound) {
		writeError(w, http.StatusNotFound, "banner image not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete banner image", err, slog.String("id", id))
		return
	}
	rt.auditOrgAction(r, AuditActionOrgBannerImageRemoved, id, map[string]any{"org_id": id})
	rt.recordTeamEvent(r, id, caller.userID, AuditActionOrgBannerImageRemoved, "", "")
	w.WriteHeader(http.StatusNoContent)
}

// userAvatarStore is the store surface of profile photos; *store.DB satisfies it.
type userAvatarStore interface {
	SetUserAvatar(ctx context.Context, userID string, a store.OrgAvatar) error
	GetUserAvatar(ctx context.Context, userID string) (store.OrgAvatar, error)
	DeleteUserAvatar(ctx context.Context, userID string) error
}

type userAvatarChecker interface {
	HasUserAvatar(ctx context.Context, userID string) (bool, error)
}

// hasOwnAvatar is nil when the store cannot say, so the client still asks.
func (rt *Router) hasOwnAvatar(ctx context.Context, userID string) *bool {
	c, ok := rt.userAvatarDB().(userAvatarChecker)
	if !ok {
		return nil
	}
	has, err := c.HasUserAvatar(ctx, userID)
	if err != nil {
		return nil
	}
	return &has
}

func (rt *Router) userAvatarDB() userAvatarStore {
	for _, c := range []any{rt.policies, rt.apps, rt.tokens, rt.auditLog} {
		if s, ok := c.(userAvatarStore); ok {
			return s
		}
	}
	return nil
}

// handlePutMyAvatar handles PUT /api/v1/account/avatar: the caller's own photo, raw image body.
func (rt *Router) handlePutMyAvatar(w http.ResponseWriter, r *http.Request) {
	rt.putMyAvatar(w, r, func() ([]byte, string, bool) {
		return rt.readUploadImage(w, r, runtimesettings.KeyAccountAvatarMaxBytes, runtimesettings.KeyAccountAvatarMaxDim)
	}, new(string))
}

func (rt *Router) putMyAvatar(w http.ResponseWriter, r *http.Request, read func() ([]byte, string, bool), sourceHost *string) {
	userID, viaSession, ok := rt.accountCaller(w, r, AbilityWrite)
	if !ok {
		return
	}
	db := rt.userAvatarDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "profile photos are not available on this server")
		return
	}
	encoded, sha, ok := read()
	if !ok {
		return
	}
	if err := db.SetUserAvatar(r.Context(), userID, store.OrgAvatar{Mime: imageMimePNG, Bytes: encoded, SHA: sha}); err != nil {
		rt.internalError(w, "api: put account avatar", err)
		return
	}
	detail := ""
	if *sourceHost != "" {
		detail = `{"source_host":"` + *sourceHost + `"}`
	}
	rt.recordAccountActionDetail(r, userID, viaSession, accountEventAvatarUpdated, http.StatusOK, detail)
	writeJSON(w, http.StatusOK, map[string]any{"avatar": true, "url": userAvatarURL(userID, sha)})
}

func userAvatarURL(userID, sha string) string {
	return "/api/v1/users/" + userID + "/avatar?v=" + sha[:min(12, len(sha))]
}

// handleGetMyAvatar handles GET /api/v1/account/avatar: only the uploaded photo, never a Gravatar.
func (rt *Router) handleGetMyAvatar(w http.ResponseWriter, r *http.Request) {
	userID, _, ok := rt.accountCaller(w, r, AbilityRead)
	if !ok {
		return
	}
	db := rt.userAvatarDB()
	if db == nil {
		writeError(w, http.StatusNotFound, "avatar not found")
		return
	}
	a, err := db.GetUserAvatar(r.Context(), userID)
	if errors.Is(err, store.ErrUserAvatarNotFound) {
		writeError(w, http.StatusNotFound, "avatar not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get account avatar", err)
		return
	}
	serveStoredImage(w, r, a)
}

// handleDeleteMyAvatar handles DELETE /api/v1/account/avatar.
func (rt *Router) handleDeleteMyAvatar(w http.ResponseWriter, r *http.Request) {
	userID, viaSession, ok := rt.accountCaller(w, r, AbilityWrite)
	if !ok {
		return
	}
	db := rt.userAvatarDB()
	if db == nil {
		writeError(w, http.StatusNotFound, "avatar not found")
		return
	}
	err := db.DeleteUserAvatar(r.Context(), userID)
	if errors.Is(err, store.ErrUserAvatarNotFound) {
		writeError(w, http.StatusNotFound, "avatar not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete account avatar", err)
		return
	}
	rt.recordAccountAction(r, userID, viaSession, accountEventAvatarRemoved, http.StatusNoContent)
	w.WriteHeader(http.StatusNoContent)
}

// handleGetUserAvatar handles GET /api/v1/users/{id}/avatar for any signed-in caller: the
// uploaded photo, then a server-side Gravatar when allowed, otherwise 404 so the web draws a monogram.
func (rt *Router) handleGetUserAvatar(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if db := rt.userAvatarDB(); db != nil {
		a, err := db.GetUserAvatar(r.Context(), id)
		if err == nil {
			serveStoredImage(w, r, a)
			return
		}
		if !errors.Is(err, store.ErrUserAvatarNotFound) {
			rt.internalError(w, "api: get user avatar", err)
			return
		}
	}
	if a, ok := rt.gravatarFor(r.Context(), id); ok {
		serveStoredImage(w, r, a)
		return
	}
	writeError(w, http.StatusNotFound, "avatar not found")
}
