package api

import (
	"bufio"
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"runtime"

	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/localbuild"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type buildPlanResource struct {
	App string `json:"app"`
	// Platform is what an image built elsewhere must be built for.
	Platform  string `json:"platform"`
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
	MaxBytes  int    `json:"max_bytes"`
}

type localImageResponse struct {
	Image string `json:"image"`
}

var errImageTooLarge = errors.New("image is larger than the limit")

// maxReader fails instead of truncating once more than n bytes were read.
type maxReader struct {
	r io.Reader
	n int64
}

func (m *maxReader) Read(p []byte) (int, error) {
	// ref: a57499f74ab0
	n, err := m.r.Read(p)
	if m.n -= int64(n); m.n < 0 {
		return 0, errImageTooLarge
	}
	return n, err
}

func (rt *Router) localBuildPlan(r *http.Request, svc store.DesiredService) buildPlanResource {
	out := buildPlanResource{
		App: svc.Name, Platform: "linux/" + runtime.GOARCH, Supported: true,
		MaxBytes: rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyLocalImageMaxBytes),
	}
	// The image lands in this server's Docker only, so it cannot reach another node or a cluster.
	_, k8s := rt.appK8sTargetOf(r.Context(), svc.Name)
	switch {
	case svc.NodeID != "":
		out.Supported, out.Reason = false, "this app runs on another node, push the image to a registry instead"
	case k8s:
		out.Supported, out.Reason = false, "this app runs on a cluster, push the image to a registry instead"
	case rt.execRuntime == nil:
		out.Supported, out.Reason = false, "this control plane cannot load images"
	}
	return out
}

// handleGetBuildPlan returns the plan for building this app on another computer.
// handleGetBuildPlan handles GET /api/v1/apps/{name}/build-plan.
func (rt *Router) handleGetBuildPlan(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.repairApp(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, rt.localBuildPlan(r, *svc))
}

// handleLoadLocalImage handles POST /api/v1/apps/{name}/local-image: a gzip or
// plain `docker save` tar, loaded under a name only this app owns.
func (rt *Router) handleLoadLocalImage(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.repairApp(w, r)
	if !ok {
		return
	}
	if refuseBuildOnly(w, *svc) {
		return
	}
	plan := rt.localBuildPlan(r, *svc)
	if !plan.Supported {
		writeError(w, http.StatusConflict, plan.Reason)
		return
	}
	if rt.refuseLowDisk(w, diskguard.OpPull) {
		return
	}
	if st, msg := rt.checkFinalImageRepo(r.Context(), svc.Name, svc.Name, true); st != 0 {
		writeError(w, st, msg)
		return
	}
	node, err := rt.execRuntime("")
	if err != nil {
		rt.internalError(w, "api: local image: reach docker failed", err, slog.String("name", svc.Name))
		return
	}
	loader, ok := node.(docker.ImageLoader)
	if !ok {
		writeError(w, http.StatusNotImplemented, "this control plane cannot load images")
		return
	}
	limit := int64(plan.MaxBytes)
	body := bufio.NewReader(&maxReader{r: r.Body, n: limit})
	var plain io.Reader = body
	if magic, _ := body.Peek(2); len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(body)
		if err != nil {
			writeError(w, http.StatusBadRequest, "could not read the gzip stream")
			return
		}
		defer func() { _ = gz.Close() }()
		plain = &maxReader{r: gz, n: limit}
	}
	suffix := make([]byte, 6)
	_, _ = rand.Read(suffix)
	image := svc.Name + ":local-" + hex.EncodeToString(suffix)
	pr, pw := io.Pipe()
	retagged := make(chan error, 1)
	go func() {
		err := localbuild.Retag(pw, plain, image)
		_ = pw.CloseWithError(err)
		retagged <- err
	}()
	loadErr := loader.LoadImage(r.Context(), pr)
	_ = pr.CloseWithError(errors.New("load finished"))
	tarErr := <-retagged
	switch {
	case errors.Is(tarErr, errImageTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("image is larger than the %d byte limit (%s)", limit, runtimesettings.KeyLocalImageMaxBytes))
	case errors.Is(tarErr, localbuild.ErrUnsafeImage):
		writeError(w, http.StatusBadRequest, tarErr.Error())
	case loadErr != nil:
		rt.internalError(w, "api: local image: load failed", loadErr, slog.String("name", svc.Name))
	default:
		rt.logger.Info("api: local image loaded", slog.String("name", svc.Name), slog.String("image", image))
		writeJSON(w, http.StatusCreated, localImageResponse{Image: image})
	}
}
