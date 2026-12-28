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
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/diskfree"
	"github.com/glincker/levelrail/internal/diskguard"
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

// Files that name images. Engines differ in which one they read and in which copy wins.
const (
	imageIndexName        = "index.json"
	imageRepositoriesName = "repositories"
)

// readImageTags returns the repo tags named by the archive's manifest, gzipped or not. It reads the whole
// archive and refuses one whose naming files repeat or name other images, because the engine may
// use another of them. More than maxUnpacked bytes are refused.
func readImageTags(ctx context.Context, r io.Reader, maxUnpacked int64) ([]string, error) {
	// ref: 44a3e240e9f1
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
	tr := tar.NewReader(&unpackLimit{ctx: ctx, r: src, left: maxUnpacked})
	named := map[string][]byte{}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, imageTarError(ctx, err)
		}
		name := path.Clean("/" + h.Name)[1:]
		switch path.Base(name) {
		case imageManifestName, imageIndexName, imageRepositoriesName:
		default:
			continue
		}
		// A copy in a folder or behind a link could still land on the real name.
		if _, again := named[name]; again || strings.Contains(name, "/") || h.Typeflag != tar.TypeReg || h.Size > imageManifestMax {
			return nil, errNotImageTar
		}
		raw, err := io.ReadAll(tr)
		if err != nil {
			return nil, imageTarError(ctx, err)
		}
		named[name] = raw
	}
	tags, err := manifestTags(named[imageManifestName])
	if err != nil {
		return nil, err
	}
	for _, other := range otherImageNames(named) {
		if !slices.ContainsFunc(tags, func(t string) bool { return fullRef(t) == fullRef(other) }) {
			return nil, errNotImageTar
		}
	}
	return tags, nil
}

func imageTarError(ctx context.Context, err error) error {
	if errors.Is(err, errImageUnpacksTooLarge) || ctx.Err() != nil {
		return err
	}
	return errNotImageTar
}

func manifestTags(raw []byte) ([]string, error) {
	var manifest []struct {
		RepoTags []string `json:"RepoTags"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, errNotImageTar
	}
	var tags []string
	for _, m := range manifest {
		for _, t := range m.RepoTags {
			if fullRef(t) == "" {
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

// otherImageNames are the names index.json and repositories give. One that cannot be read is
// returned as "", which matches no tag.
func otherImageNames(named map[string][]byte) []string {
	var out []string
	if raw, ok := named[imageIndexName]; ok {
		var index struct {
			Manifests []struct {
				Annotations map[string]string `json:"annotations"`
			} `json:"manifests"`
		}
		if json.Unmarshal(raw, &index) != nil {
			return []string{""}
		}
		for _, m := range index.Manifests {
			name, ok := m.Annotations["io.containerd.image.name"]
			if !ok {
				// Alone, this is taken as the image name; docker save writes only the tag here.
				name, ok = m.Annotations["org.opencontainers.image.ref.name"]
			}
			if ok {
				out = append(out, name)
			}
		}
	}
	if raw, ok := named[imageRepositoriesName]; ok {
		var repos map[string]map[string]string
		if json.Unmarshal(raw, &repos) != nil {
			return []string{""}
		}
		for repo, tags := range repos {
			for tag := range tags {
				out = append(out, repo+":"+tag)
			}
		}
	}
	return out
}

// fullRef is ref with its registry and tag written out, or "" when it is not valid.
func fullRef(ref string) string {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return ""
	}
	return reference.TagNameOnly(named).String()
}

var errImageUnpacksTooLarge = errors.New("the image unpacks to more data than this server can hold")

// unpackLimit stops a small archive from unpacking without end.
type unpackLimit struct {
	ctx  context.Context
	r    io.Reader
	left int64
}

func (u *unpackLimit) Read(p []byte) (int, error) {
	if err := u.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := u.r.Read(p)
	if u.left -= int64(n); u.left < 0 {
		return 0, errImageUnpacksTooLarge
	}
	return n, err
}

// imageUploadMu allows one upload at a time, so parallel uploads cannot fill the disk together.
var imageUploadMu sync.Mutex

const imageSpoolPattern = ".image-upload-*.tar"

// openImageSpool creates the spool file in dir. The caller holds imageUploadMu, so any other
// spool file there was left by a crash.
func openImageSpool(dir string) (*os.File, error) {
	old, err := filepath.Glob(filepath.Join(dir, imageSpoolPattern))
	if err != nil {
		return nil, err
	}
	for _, f := range old {
		_ = os.Remove(f)
	}
	return os.CreateTemp(dir, imageSpoolPattern)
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
	// The root gate is instance wide, so a Deny on the named app is checked here.
	if app != "" && !rt.authorizeRefs(w, r, AbilityRoot, refDenial{http.StatusForbidden, "uploading an image for this app needs root access to it"}, appRef(app)) {
		return
	}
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

	if !imageUploadMu.TryLock() {
		writeError(w, http.StatusTooManyRequests, "another image upload is running; wait for it to finish")
		return
	}
	defer imageUploadMu.Unlock()
	if rt.refuseLowDisk(w, diskguard.OpPull) {
		return
	}
	dir := rt.dataDir
	if dir == "" {
		dir = os.TempDir()
	}
	spool, err := openImageSpool(dir)
	if err != nil {
		rt.internalError(w, "api: image upload: create spool file", err)
		return
	}
	defer func() {
		_ = spool.Close()
		_ = os.Remove(spool.Name())
	}()
	need := r.ContentLength
	if need < 0 {
		need = limit
	}
	unpacked := limit
	if info, err := diskfree.Stat(dir); err == nil {
		if info.Free < need {
			writeError(w, http.StatusInsufficientStorage, "there is not enough free disk space for this upload; free up space, or send the size with the upload if it is smaller")
			return
		}
		unpacked = max(limit, info.Free)
	}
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
	scanCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	tags, err := readImageTags(scanCtx, spool, unpacked)
	if errors.Is(err, errImageUnpacksTooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "send a docker save tar whose images have tags and whose files agree on them")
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
