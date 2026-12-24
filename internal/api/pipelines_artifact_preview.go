package api

import (
	"cmp"
	"errors"
	"io"
	"net/http"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

const (
	defaultArtifactPreviewBytes = 2 << 20
	defaultArtifactPreviewFiles = 2000
)

// artifactPreviewLimits bound the in-browser artifact viewer.
type artifactPreviewLimits struct {
	maxBytes int64
	maxFiles int
}

// SetPipelineArtifactPreviewLimits caps one previewed file and the file list.
// Zero or negative values keep the defaults.
func (rt *Router) SetPipelineArtifactPreviewLimits(maxBytes int64, maxFiles int) {
	// ref: 019aaa751a79
	rt.artifactPreview = artifactPreviewLimits{maxBytes: max(maxBytes, 0), maxFiles: max(maxFiles, 0)}
}

type artifactFileResource struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
}

type artifactFilesResponse struct {
	Files     []artifactFileResource `json:"files"`
	Truncated bool                   `json:"truncated"`
}

// artifactPreviewResponse carries the file inside JSON, so no URL ever serves
// job output as a document the browser could render. Data is base64.
type artifactPreviewResponse struct {
	Path        string `json:"path"`
	SizeBytes   int64  `json:"size_bytes"`
	Kind        string `json:"kind"`
	ContentType string `json:"content_type"`
	Truncated   bool   `json:"truncated"`
	Text        string `json:"text,omitempty"`
	Data        []byte `json:"data,omitempty"`
}

// serveArtifactView answers the download route's ?file= and ?view=files forms
// and reports whether the request was one of them.
func (rt *Router) serveArtifactView(w http.ResponseWriter, r *http.Request, meta store.PipelineArtifact, archive io.Reader) bool {
	q := r.URL.Query()
	file := q.Get("file")
	if file == "" && q.Get("view") != "files" {
		return false
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	if file == "" {
		files, truncated, err := pipeline.ListArtifactFiles(r.Context(), archive, cmp.Or(rt.artifactPreview.maxFiles, defaultArtifactPreviewFiles))
		if err != nil {
			rt.artifactViewError(w, r, meta, err)
			return true
		}
		out := artifactFilesResponse{Files: make([]artifactFileResource, 0, len(files)), Truncated: truncated}
		for _, f := range files {
			out.Files = append(out.Files, artifactFileResource{Path: f.Path, SizeBytes: f.Size})
		}
		writeJSON(w, http.StatusOK, out)
		return true
	}
	p, err := pipeline.PreviewArtifactFile(r.Context(), archive, file, cmp.Or(rt.artifactPreview.maxBytes, defaultArtifactPreviewBytes))
	if err != nil {
		rt.artifactViewError(w, r, meta, err)
		return true
	}
	out := artifactPreviewResponse{Path: p.Path, SizeBytes: p.Size, Kind: p.Kind, ContentType: p.ContentType, Truncated: p.Truncated}
	if p.Kind == pipeline.ArtifactPreviewImage {
		out.Data = p.Data
	} else {
		out.Text = string(p.Data)
	}
	writeJSON(w, http.StatusOK, out)
	return true
}

func (rt *Router) artifactViewError(w http.ResponseWriter, r *http.Request, meta store.PipelineArtifact, err error) {
	switch {
	case r.Context().Err() != nil:
		return
	case errors.Is(err, pipeline.ErrArtifactFileNotFound):
		writeError(w, http.StatusNotFound, "file not found in the artifact")
	case errors.Is(err, pipeline.ErrArtifactNotPreviewable):
		writeError(w, http.StatusUnsupportedMediaType, "only text, PNG, JPEG, GIF and WebP files can be previewed, download the artifact instead")
	case errors.Is(err, pipeline.ErrArtifactPreviewTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "the image is over the preview limit, download the artifact instead")
	default:
		rt.internalError(w, "api: preview pipeline artifact "+meta.ID+" failed", err)
	}
}
