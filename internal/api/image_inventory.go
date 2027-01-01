package api

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imagelife"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envImageMinAgeHrs = "APP_IMAGE_MIN_AGE_HOURS"

	defaultImageMinAgeHrs = 24

	// ImageVerifyOff skips signature checks on promotion.
	ImageVerifyOff = "off"
	// ImageVerifyEnforce refuses a promotion whose image is unsigned or signed by another key.
	ImageVerifyEnforce = "enforce"
)

// ImageInventoryResolver returns the image inventory of one node ("" is the
// control plane's own node).
type ImageInventoryResolver func(nodeID string) (docker.ImageInventory, error)

// WithImageInventory enables the /api/v1/images routes.
func WithImageInventory(r ImageInventoryResolver) Option {
	return func(rt *Router) { rt.imageInventory = r }
}

// WithImageVerify sets the public key signatures are checked against and the
// mode promotions run in. A nil key with ImageVerifyEnforce refuses every
// promotion, so callers only pass enforce together with a key.
func WithImageVerify(pub *ecdsa.PublicKey, mode string) Option {
	return func(rt *Router) {
		rt.imageVerifyKey = pub
		rt.imageVerifyMode = mode
		rt.imageVerifier = imagelife.NewVerifier()
	}
}

type imageRetention struct {
	KeepPerApp int `json:"keep_per_app"`
	MinAgeHrs  int `json:"min_age_hours"`
	// requested is an explicit caller count; it can only raise a per-app count.
	requested int
}

type imageTotals struct {
	Count        int   `json:"count"`
	SizeBytes    int64 `json:"size_bytes"`
	ReclaimBytes int64 `json:"reclaimable_bytes"`
	// ReclaimMaxBytes is the most retention could free when removed images share layers; ReclaimExact says the two agree.
	ReclaimMaxBytes int64 `json:"reclaimable_max_bytes"`
	ReclaimExact    bool  `json:"reclaimable_exact"`
	ProtectedCount  int   `json:"protected_count"`
	// UnmanagedUnused* count images no app owns and no container uses, which
	// POST /images/remove can clear on request. Bytes are net of shared layers.
	UnmanagedUnusedCount int   `json:"unmanaged_unused_count"`
	UnmanagedUnusedBytes int64 `json:"unmanaged_unused_bytes"`
	AppImages            int   `json:"app_images"`
	OtherImages          int   `json:"other_images"`
}

type imageListResponse struct {
	Node       string               `json:"node"`
	Images     []imagelife.Entry    `json:"images"`
	Totals     imageTotals          `json:"totals"`
	Retention  imageRetention       `json:"retention"`
	Signatures imageSignatureStatus `json:"signatures"`
}

type imageSignatureStatus struct {
	Mode       string `json:"mode"`
	Configured bool   `json:"configured"`
}

func (rt *Router) imageRetentionDefaults() imageRetention {
	return imageRetention{
		KeepPerApp: rt.imageKeepPerApp(),
		MinAgeHrs:  envIntDefault(envImageMinAgeHrs, defaultImageMinAgeHrs),
	}
}

func queryIntOr(r *http.Request, key string, def int) int {
	if n, err := strconv.Atoi(r.URL.Query().Get(key)); err == nil && n >= 0 {
		return n
	}
	return def
}

func (rt *Router) imageSignatureMode() string {
	// Enforce without a usable key still refuses unproven images, so it reports enforce.
	if rt.imageVerifyMode == ImageVerifyEnforce || rt.imageVerifyRequested == ImageVerifyEnforce {
		return ImageVerifyEnforce
	}
	return ImageVerifyOff
}

// imageAttempts reads all named apps' deploys in one query where the store can.
func (rt *Router) imageAttempts(ctx context.Context, names []string) (map[string][]store.DeployAttempt, error) {
	if batch, ok := rt.deployAttempts.(interface {
		ListDeployAttemptsLightByService(ctx context.Context, names []string) (map[string][]store.DeployAttempt, error)
	}); ok {
		got, err := batch.ListDeployAttemptsLightByService(ctx, names)
		if err != nil {
			return nil, fmt.Errorf("list deploys: %w", err)
		}
		return got, nil
	}
	out := make(map[string][]store.DeployAttempt, len(names))
	for _, name := range names {
		attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, name)
		if err != nil {
			return nil, fmt.Errorf("list deploys of %s: %w", name, err)
		}
		out[name] = attempts
	}
	return out, nil
}

type rollbackPinBatcher interface {
	ListRollbackPinsForServices(ctx context.Context, names []string) (map[string][]store.RollbackPin, error)
}

// imageRollbackPins reads all named apps' rollback pins in one query where the store can.
func (rt *Router) imageRollbackPins(ctx context.Context, names []string) (map[string][]store.RollbackPin, error) {
	if rt.deployGate == nil {
		return nil, nil
	}
	if b, ok := rt.deployGate.(rollbackPinBatcher); ok {
		out, err := b.ListRollbackPinsForServices(ctx, names)
		if err != nil {
			return nil, fmt.Errorf("list rollback pins: %w", err)
		}
		return out, nil
	}
	out := make(map[string][]store.RollbackPin, len(names))
	for _, name := range names {
		pins, err := rt.deployGate.ListRollbackPins(ctx, name)
		if err != nil {
			return nil, fmt.Errorf("list rollback pins of %s: %w", name, err)
		}
		out[name] = pins
	}
	return out, nil
}

type deployPinBatcher interface {
	ListPinnedDeploysForServices(ctx context.Context, names []string) (map[string]map[string]bool, error)
}

// imagePinnedDeploys reads all named apps' pinned deploys in one query where the store can.
func (rt *Router) imagePinnedDeploys(ctx context.Context, names []string) (map[string]map[string]bool, error) {
	if b, ok := rt.deployAttempts.(deployPinBatcher); ok {
		out, err := b.ListPinnedDeploysForServices(ctx, names)
		if err != nil {
			return nil, fmt.Errorf("list pinned deploys: %w", err)
		}
		return out, nil
	}
	out := make(map[string]map[string]bool, len(names))
	for _, name := range names {
		pins, err := rt.readPinnedDeploys(ctx, name)
		if err != nil {
			return nil, err
		}
		out[name] = pins
	}
	return out, nil
}

func (rt *Router) loadImageApps(ctx context.Context, nodeID string) ([]imagelife.AppState, error) {
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	sleeping := map[string]bool{}
	if rt.appSleep != nil {
		rows, err := rt.appSleep.ListAppSleep(ctx)
		if err != nil {
			return nil, fmt.Errorf("list sleeping apps: %w", err)
		}
		for _, r := range rows {
			sleeping[r.ServiceName] = r.Sleeping
		}
	}
	names := make([]string, 0, len(services))
	for _, svc := range services {
		if svc.NodeID == nodeID {
			names = append(names, svc.Name)
		}
	}
	attemptsOf, err := rt.imageAttempts(ctx, names)
	if err != nil {
		return nil, err
	}
	pinsOf, err := rt.imageRollbackPins(ctx, names)
	if err != nil {
		return nil, err
	}
	pinnedOf, err := rt.imagePinnedDeploys(ctx, names)
	if err != nil {
		return nil, err
	}
	out := make([]imagelife.AppState, 0, len(names))
	for _, svc := range services {
		if svc.NodeID != nodeID {
			continue
		}
		attempts := attemptsOf[svc.Name]
		state := imagelife.AppState{Name: svc.Name, LiveImage: svc.Image, LiveImageID: svc.LocalImageID(), Sleeping: sleeping[svc.Name]}
		pinned := pinnedOf[svc.Name]
		for _, a := range attempts {
			state.Attempts = append(state.Attempts, imagelife.Attempt{
				ID: a.ID, Image: a.Image, Digest: a.ImageDigest, Source: a.Source, CommitSHA: a.CommitSHA,
				Branch: a.Branch, Status: a.Status, StartedAt: a.StartedAt, Pinned: pinned[a.ID],
			})
		}
		for _, p := range pinsOf[svc.Name] {
			state.Pins = append(state.Pins, imagelife.Pin{DeployID: p.DeployAttemptID, Image: p.Image, ImageID: p.ImageID, PinRef: p.PinRef})
		}
		out = append(out, state)
	}
	return out, nil
}

func (rt *Router) buildImageEntries(ctx context.Context, inv docker.ImageInventory, nodeID string, ret imageRetention) ([]imagelife.Entry, error) {
	records, err := inv.ListAllImages(ctx)
	if err != nil {
		return nil, fmt.Errorf("list images: %w", err)
	}
	apps, err := rt.loadImageApps(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	if err := rt.applyAppImageKeep(ctx, apps, ret.requested); err != nil {
		return nil, err
	}
	entries := imagelife.Build(records, apps, ret.KeepPerApp, time.Duration(ret.MinAgeHrs)*time.Hour, time.Now())
	if err := rt.protectImageTags(ctx, entries); err != nil {
		return nil, err
	}
	return entries, nil
}

func (rt *Router) imageInventoryFor(w http.ResponseWriter, nodeID string) (docker.ImageInventory, bool) {
	if rt.imageInventory == nil {
		writeError(w, http.StatusNotImplemented, "image inventory is not configured on this control plane")
		return nil, false
	}
	if rt.isLocalNode(nodeID) {
		nodeID = ""
	}
	inv, err := rt.imageInventory(nodeID)
	if err != nil {
		writeError(w, http.StatusBadGateway, "this node cannot be reached: "+err.Error())
		return nil, false
	}
	return inv, true
}

// handleListImageInventory handles GET /api/v1/images: every image on a node with
// its size, owners and retention status.
func (rt *Router) handleListImageInventory(w http.ResponseWriter, r *http.Request) {
	nodeID := r.URL.Query().Get("node")
	inv, ok := rt.imageInventoryFor(w, nodeID)
	if !ok {
		return
	}
	ret := rt.imageRetentionDefaults()
	ret.KeepPerApp = queryIntOr(r, "keep_per_app", ret.KeepPerApp)
	if r.URL.Query().Has("keep_per_app") {
		ret.requested = ret.KeepPerApp
	}
	entries, err := rt.buildImageEntries(r.Context(), inv, nodeID, ret)
	if err != nil {
		rt.internalError(w, "api: list images failed", err)
		return
	}
	plan := imagelife.PlanGC(entries)
	totals := imageTotals{Count: len(entries), ReclaimBytes: plan.ReclaimBytes, ReclaimMaxBytes: plan.ReclaimMaxBytes, ReclaimExact: plan.ReclaimExact, ProtectedCount: plan.KeptCount}
	for _, e := range entries {
		totals.SizeBytes += e.SizeBytes
		if e.Unmanaged {
			totals.OtherImages++
		} else {
			totals.AppImages++
		}
	}
	for _, e := range imagelife.UnmanagedUnused(entries) {
		totals.UnmanagedUnusedCount++
		totals.UnmanagedUnusedBytes += imagelife.Reclaimable(e)
	}
	writeJSON(w, http.StatusOK, imageListResponse{
		Node: nodeID, Images: entries, Totals: totals, Retention: ret,
		Signatures: imageSignatureStatus{Mode: rt.imageSignatureMode(), Configured: rt.imageVerifyKey != nil},
	})
}

type imageLayerResource struct {
	ID        string    `json:"id"`
	CreatedBy string    `json:"created_by"`
	SizeBytes int64     `json:"size_bytes"`
	CreatedAt time.Time `json:"created_at"`
}

type imageLayersResponse struct {
	Layers    []imageLayerResource `json:"layers"`
	SizeBytes int64                `json:"size_bytes"`
}

// handleImageLayerBreakdown handles GET /api/v1/images/layers?id=: the layer size
// breakdown of one image.
func (rt *Router) handleImageLayerBreakdown(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "id is required")
		return
	}
	inv, ok := rt.imageInventoryFor(w, r.URL.Query().Get("node"))
	if !ok {
		return
	}
	layers, err := inv.ImageLayerHistory(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: image layers failed", err, slog.String("image", id))
		return
	}
	if layers == nil {
		writeError(w, http.StatusNotFound, "image not found on this node")
		return
	}
	out := imageLayersResponse{Layers: make([]imageLayerResource, 0, len(layers))}
	for _, l := range layers {
		out.Layers = append(out.Layers, imageLayerResource{ID: l.ID, CreatedBy: l.CreatedBy, SizeBytes: l.SizeBytes, CreatedAt: l.CreatedAt})
		out.SizeBytes += l.SizeBytes
	}
	writeJSON(w, http.StatusOK, out)
}

type imageGCRequest struct {
	Node       string `json:"node"`
	KeepPerApp *int   `json:"keep_per_app"`
	MinAgeHrs  *int   `json:"min_age_hours"`
	DryRun     bool   `json:"dry_run"`
}

type imageGCFailure struct {
	ID    string `json:"id"`
	Error string `json:"error"`
}

type imageGCResponse struct {
	DryRun         bool              `json:"dry_run"`
	Candidates     []imagelife.Entry `json:"candidates"`
	Removed        []string          `json:"removed"`
	Failed         []imageGCFailure  `json:"failed"`
	ReclaimedBytes int64             `json:"reclaimed_bytes"`
	// ReclaimMaxBytes and ReclaimExact describe a dry run's estimate, see imagelife.EstimateReclaim.
	ReclaimMaxBytes int64          `json:"reclaim_max_bytes"`
	ReclaimExact    bool           `json:"reclaim_exact"`
	Retention       imageRetention `json:"retention"`
	// Skipped lists images kept by a protected tag rule, with the reason.
	Skipped []imageGCSkipped `json:"skipped"`
}

type imageGCSkipped struct {
	ID     string   `json:"id"`
	Tags   []string `json:"tags"`
	Reason string   `json:"reason"`
}

// skippedByTagRule picks the images a protected tag rule kept out of the plan.
func skippedByTagRule(entries []imagelife.Entry) []imageGCSkipped {
	out := []imageGCSkipped{}
	for _, e := range entries {
		if strings.HasPrefix(e.ProtectReason, imagelife.TagProtectPrefix) {
			out = append(out, imageGCSkipped{ID: e.ID, Tags: e.Tags, Reason: e.ProtectReason})
		}
	}
	return out
}

// handleImageGC handles POST /api/v1/images/gc: removes images no app can
// still need. Live images, rollback pins, the newest successful deploys of
// every app and images used by a container are never candidates.
func (rt *Router) handleImageGC(w http.ResponseWriter, r *http.Request) {
	var req imageGCRequest
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	inv, ok := rt.imageInventoryFor(w, req.Node)
	if !ok {
		return
	}
	ret := rt.imageRetentionDefaults()
	if req.KeepPerApp != nil && *req.KeepPerApp >= 0 {
		ret.KeepPerApp = *req.KeepPerApp
		ret.requested = *req.KeepPerApp
	}
	if req.MinAgeHrs != nil && *req.MinAgeHrs >= 0 {
		ret.MinAgeHrs = *req.MinAgeHrs
	}
	entries, err := rt.buildImageEntries(r.Context(), inv, req.Node, ret)
	if err != nil {
		rt.internalError(w, "api: image gc plan failed", err)
		return
	}
	plan := imagelife.PlanGC(entries)
	plan.Remove = retentionSafeRemovals(plan.Remove)
	resp := imageGCResponse{DryRun: req.DryRun, Candidates: plan.Remove, Removed: []string{}, Failed: []imageGCFailure{}, ReclaimMaxBytes: plan.ReclaimMaxBytes, ReclaimExact: plan.ReclaimExact, Retention: ret, Skipped: skippedByTagRule(entries)}
	if !req.DryRun {
		var refs []string
		for _, e := range plan.Remove {
			if !rt.removalStillSafe(r.Context(), e) {
				continue
			}
			done, err := removeImageEntry(r.Context(), inv, e)
			refs = append(refs, done...)
			if err != nil {
				resp.Failed = append(resp.Failed, imageGCFailure{ID: e.ID, Error: err.Error()})
				continue
			}
			resp.Removed = append(resp.Removed, e.ID)
			resp.ReclaimedBytes += e.SizeBytes - e.SharedBytes
		}
		rt.logger.Info("api: image gc finished", slog.Int("removed", len(resp.Removed)), slog.Int("failed", len(resp.Failed)))
		if len(refs) > 0 || len(resp.Failed) > 0 {
			rt.auditImageRetention(r, AuditActionImageGCRemoved, "", map[string]any{"removed": resp.Removed, "refs": refs, "failed": resp.Failed, "node": req.Node})
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// removeImageEntry returns the refs it removed, also on a partial failure, for the audit log.
func removeImageEntry(ctx context.Context, inv docker.ImageInventory, e imagelife.Entry) ([]string, error) {
	var done []string
	for _, ref := range imagelife.RemoveRefs(e) {
		if err := inv.RemoveImage(ctx, ref); err != nil {
			return done, fmt.Errorf("remove %s: %w", ref, err)
		}
		done = append(done, ref)
	}
	return done, nil
}

type imageVerifyRequest struct {
	Node string `json:"node"`
	ID   string `json:"id"`
	Ref  string `json:"ref"`
}

type imageVerifyResponse struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

const (
	verifyStatusVerified      = "verified"
	verifyStatusUnsigned      = "unsigned"
	verifyStatusFailed        = "failed"
	verifyStatusNotConfigured = "not_configured"
	verifyStatusNoDigest      = "no_registry_digest"
)

// handleImageVerify handles POST /api/v1/images/verify: checks the cosign
// signature of one image against the configured public key.
func (rt *Router) handleImageVerify(w http.ResponseWriter, r *http.Request) {
	var req imageVerifyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || (req.ID == "" && req.Ref == "") {
		writeError(w, http.StatusBadRequest, "id or ref is required")
		return
	}
	if rt.imageVerifyKey == nil {
		writeJSON(w, http.StatusOK, imageVerifyResponse{Status: verifyStatusNotConfigured, Message: "no signature public key is configured"})
		return
	}
	ref := req.Ref
	if ref == "" {
		inv, ok := rt.imageInventoryFor(w, req.Node)
		if !ok {
			return
		}
		records, err := inv.ListAllImages(r.Context())
		if err != nil {
			rt.internalError(w, "api: image verify: list failed", err)
			return
		}
		for _, rec := range records {
			if rec.ID == req.ID {
				ref = verifyDigestRef(rec)
			}
		}
		if ref == "" {
			writeJSON(w, http.StatusOK, imageVerifyResponse{Status: verifyStatusNoDigest, Message: "this image has no registry digest to verify, it was built locally"})
			return
		}
	}
	writeJSON(w, http.StatusOK, rt.verifyImageRef(r.Context(), ref))
}

// verifyDigestRef picks the registry digest of the image's own repository,
// never that of a local rollback pin. Empty when there is none.
func verifyDigestRef(rec docker.ImageRecord) string {
	local := func(ref string) bool { return strings.Contains(ref, "-rollback/") }
	for _, tag := range rec.Tags {
		if local(tag) {
			continue
		}
		if rd := docker.RepoDigestFor(tag, rec.RepoDigests); rd != "" {
			return rd
		}
	}
	for _, rd := range rec.RepoDigests {
		if !local(rd) {
			return rd
		}
	}
	return ""
}

func (rt *Router) verifyImageRef(ctx context.Context, ref string) imageVerifyResponse {
	return rt.verifyImageRefWith(ctx, ref, rt.imageVerifyKey)
}

func (rt *Router) verifyImageRefWith(ctx context.Context, ref string, key *ecdsa.PublicKey) imageVerifyResponse {
	v := rt.imageVerifier
	if v == nil {
		v = imagelife.NewVerifier()
	}
	err := v.Verify(ctx, ref, key, imagelife.Credentials{})
	switch {
	case err == nil:
		return imageVerifyResponse{Status: verifyStatusVerified, Message: "signature matches the configured public key"}
	case errors.Is(err, imagelife.ErrNoSignature):
		return imageVerifyResponse{Status: verifyStatusUnsigned, Message: err.Error()}
	default:
		return imageVerifyResponse{Status: verifyStatusFailed, Message: err.Error()}
	}
}

// ImageVerifyConfigFromEnv loads the signature public key from the file named
// by keyFile. An empty keyFile disables verification.
func ImageVerifyConfigFromEnv(keyFile string) (*ecdsa.PublicKey, error) {
	if keyFile == "" {
		return nil, nil
	}
	data, err := os.ReadFile(keyFile) //nolint:gosec // operator-supplied path from configuration
	if err != nil {
		return nil, fmt.Errorf("read image verify key: %w", err)
	}
	pub, err := imagelife.ParsePublicKey(data)
	if err != nil {
		return nil, fmt.Errorf("image verify key: %w", err)
	}
	return pub, nil
}
