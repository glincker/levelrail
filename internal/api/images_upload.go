package api

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	imageManifestName = "manifest.json"
	imageManifestMax  = 1 << 20
	imageMaxTags      = 50
)

var errNotImageTar = errors.New("not a docker save archive with tagged images")

type imageUploadResponse struct {
	Refs []string `json:"refs"`
	Node string   `json:"node,omitempty"`
	// Replaced lists the refs that already existed and were overwritten.
	Replaced []string `json:"replaced,omitempty"`
}

type imageUploadConflict struct {
	codedError
	Existing []string `json:"existing"`
}

// readImageTags returns the repo tags named by the archive's manifest, gzipped or not.
func readImageTags(r io.Reader) ([]string, error) {
	br := bufio.NewReader(r)
	var src io.Reader = br
	if magic, err := br.Peek(2); err == nil && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return nil, errNotImageTar
		}
		defer func() { _ = gz.Close() }()
		src = gz
	}
	tr := tar.NewReader(src)
	for {
		h, err := tr.Next()
		if err != nil {
			return nil, errNotImageTar
		}
		if strings.TrimPrefix(h.Name, "./") != imageManifestName {
			continue
		}
		var manifest []struct {
			RepoTags []string `json:"RepoTags"`
		}
		raw, err := io.ReadAll(io.LimitReader(tr, imageManifestMax))
		if err == nil {
			err = json.Unmarshal(raw, &manifest)
		}
		if err != nil {
			return nil, errNotImageTar
		}
		var tags []string
		for _, m := range manifest {
			for _, t := range m.RepoTags {
				if _, err := reference.ParseNormalizedNamed(t); err != nil {
					return nil, errNotImageTar
				}
				if !slices.Contains(tags, t) {
					tags = append(tags, t)
				}
			}
		}
		if len(tags) == 0 || len(tags) > imageMaxTags {
			return nil, errNotImageTar
		}
		return tags, nil
	}
}

// refRepo is the repository part of a tagged ref.
func refRepo(ref string) string {
	if named, err := reference.ParseNormalizedNamed(ref); err == nil {
		return named.Name()
	}
	return ref
}

// handleUploadImage loads a docker save tar into a node. It is spooled first so the tags are
// checked before anything in the image store changes.
func (rt *Router) handleUploadImage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	app := r.URL.Query().Get("app")
	overwrite := r.URL.Query().Get("overwrite") == "true"
	limit := int64(rt.runtimeSettings.Int(ctx, runtimesettings.KeyImageUploadMaxBytes))
	if r.ContentLength > limit {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("image is larger than the %d byte limit (%s)", limit, runtimesettings.KeyImageUploadMaxBytes))
		return
	}
	node := rt.imageNode(ctx, app)
	dst, err := rt.imageRuntime(node)
	if err != nil {
		writeError(w, http.StatusNotImplemented, err.Error())
		return
	}
	// A large upload outlasts the server's default read and write deadlines.
	rc := http.NewResponseController(w)
	deadline := time.Now().Add(rt.runtimeSettings.Duration(ctx, runtimesettings.KeyImageUploadTimeout))
	_ = rc.SetReadDeadline(deadline)
	_ = rc.SetWriteDeadline(deadline)

	spool, err := os.CreateTemp("", "image-upload-*.tar")
	if err != nil {
		rt.internalError(w, "api: image upload: create spool file", err)
		return
	}
	defer func() {
		_ = spool.Close()
		_ = os.Remove(spool.Name())
	}()
	if _, err := io.Copy(spool, http.MaxBytesReader(w, r.Body, limit)); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("image is larger than the %d byte limit (%s)", limit, runtimesettings.KeyImageUploadMaxBytes))
			return
		}
		writeError(w, http.StatusBadRequest, "the upload was interrupted")
		return
	}
	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		rt.internalError(w, "api: image upload: rewind", err)
		return
	}
	tags, err := readImageTags(spool)
	if err != nil {
		writeError(w, http.StatusBadRequest, "send a docker save tar whose images have tags")
		return
	}
	for _, tag := range tags {
		if status, msg := rt.checkFinalImageRepo(ctx, app, refRepo(tag), false); status != 0 {
			writeError(w, status, msg)
			return
		}
	}
	existing, err := existingTags(ctx, dst.InspectImageID, tags)
	if err != nil {
		rt.internalError(w, "api: image upload: inspect", err)
		return
	}
	if len(existing) > 0 && !overwrite {
		writeJSON(w, http.StatusConflict, imageUploadConflict{
			codedError{Error: "these tags already exist, confirm to replace them: " + strings.Join(existing, ", "), Code: "image_exists"}, existing,
		})
		return
	}
	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		rt.internalError(w, "api: image upload: rewind", err)
		return
	}
	if err := dst.LoadImage(ctx, spool); err != nil {
		rt.logger.Warn("api: image upload: load failed", slog.String("error", err.Error()))
		writeError(w, http.StatusBadRequest, "the engine refused the archive: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, imageUploadResponse{Refs: tags, Node: node, Replaced: existing})
}

func existingTags(ctx context.Context, inspect func(context.Context, string) (string, error), tags []string) ([]string, error) {
	var out []string
	for _, t := range tags {
		id, err := inspect(ctx, t)
		if err != nil {
			return nil, err
		}
		if id != "" {
			out = append(out, t)
		}
	}
	return out, nil
}
