package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sort"

	"github.com/glincker/levelrail/internal/store"
)

// previewCompareSide is one side of a comparison. It has no field that could hold a variable's value.
type previewCompareSide struct {
	App       string `json:"app"`
	CommitSHA string `json:"commit_sha,omitempty"`
	Image     string `json:"image"`
	// ImageBytes is 0 when the size is not known, for example an image on a node that cannot be reached.
	ImageBytes int64 `json:"image_bytes"`
	// MemoryBytes and NanoCPUs are the limits, 0 means none is set.
	MemoryBytes int64 `json:"memory_bytes"`
	NanoCPUs    int64 `json:"nano_cpus"`
	Replicas    int   `json:"replicas"`
}

// previewCompareVariable names one variable and the kind each side stores it as, empty when that side lacks it.
type previewCompareVariable struct {
	Name       string                     `json:"name"`
	Production store.DeployAttemptEnvKind `json:"production,omitempty"`
	Preview    store.DeployAttemptEnvKind `json:"preview,omitempty"`
}

type previewCompareResource struct {
	Production previewCompareSide       `json:"production"`
	Preview    previewCompareSide       `json:"preview"`
	Variables  []previewCompareVariable `json:"variables"`
}

// handleComparePreview compares one preview with production by commit, image size, variable names and resources, never values.
func (rt *Router) handleComparePreview(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	p, ok := rt.previewFromPath(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	services := make([]*store.DesiredService, 0, 2)
	for _, name := range []string{p.AppName, p.PreviewAppID} {
		svc, err := rt.apps.GetDesiredService(ctx, name)
		if errors.Is(err, store.ErrServiceNotFound) {
			writeError(w, http.StatusConflict, "there is nothing to compare: "+name+" is not a single running app")
			return
		}
		if err != nil {
			rt.internalError(w, "api: compare preview: load app failed", err, slog.String("name", name))
			return
		}
		services = append(services, svc)
	}
	out := previewCompareResource{
		Production: rt.previewCompareSide(ctx, *services[0]),
		Preview:    rt.previewCompareSide(ctx, *services[1]),
		Variables:  comparePreviewVariables(*services[0], *services[1]),
	}
	if out.Preview.CommitSHA == "" {
		out.Preview.CommitSHA = p.HeadSHA
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) previewCompareSide(ctx context.Context, svc store.DesiredService) previewCompareSide {
	side := previewCompareSide{App: svc.Name, Image: svc.Image, Replicas: svc.Replicas, ImageBytes: rt.appImageBytes(ctx, svc)}
	if svc.Resources != nil {
		side.MemoryBytes, side.NanoCPUs = svc.Resources.MemoryBytes, svc.Resources.NanoCPUs
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, svc.Name)
	if err != nil {
		rt.logger.Warn("api: compare preview: list deploys failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return side
	}
	for _, a := range attempts {
		if a.Status == store.DeployAttemptStatusSucceeded {
			side.CommitSHA = a.CommitSHA
			break
		}
	}
	return side
}

// appImageBytes prefers the size recorded at build time, then asks the node; 0 when neither knows.
func (rt *Router) appImageBytes(ctx context.Context, svc store.DesiredService) int64 {
	if svc.Image == "" {
		return 0
	}
	if rt.buildPerf != nil {
		if runs, err := rt.buildPerf.ListBuildRuns(ctx, svc.Name, buildRunsForSize); err == nil {
			for _, run := range runs {
				if run.Tag == svc.Image && run.ImageBytes > 0 {
					return run.ImageBytes
				}
			}
		}
	}
	if rt.imageInventory == nil {
		return 0
	}
	node := svc.NodeID
	if rt.isLocalNode(node) {
		node = ""
	}
	inv, err := rt.imageInventory(node)
	if err != nil {
		return 0
	}
	images, err := inv.ListAllImages(ctx)
	if err != nil {
		return 0
	}
	for _, img := range images {
		if img.MatchesRef([]string{svc.Image}) {
			return img.SizeBytes
		}
	}
	return 0
}

func comparePreviewVariables(production, preview store.DesiredService) []previewCompareVariable {
	byName := map[string]previewCompareVariable{}
	for _, e := range store.NewDeployAttemptSnapshot(production).Env {
		byName[e.Key] = previewCompareVariable{Name: e.Key, Production: e.Kind}
	}
	for _, e := range store.NewDeployAttemptSnapshot(preview).Env {
		v := byName[e.Key]
		v.Name, v.Preview = e.Key, e.Kind
		byName[e.Key] = v
	}
	out := make([]previewCompareVariable, 0, len(byName))
	for _, v := range byName {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
