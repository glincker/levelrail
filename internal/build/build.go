package build

import (
	"archive/tar"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"strings"
	"time"

	"github.com/distribution/reference"
	bkclient "github.com/moby/buildkit/client"
	dockerclient "github.com/moby/moby/client"
	"github.com/opencontainers/go-digest"
	"golang.org/x/sync/errgroup"

	"github.com/glincker/levelrail/internal/buildevent"
	"github.com/glincker/levelrail/internal/secretmask"
)

// Result is what a successful build produced.
type Result struct {
	Tag      string
	Duration time.Duration

	// ExporterResponse is BuildKit's raw exporter metadata (e.g. the
	// resulting image ID), passed through for callers that need it.
	ExporterResponse map[string]string

	// Digest is the pushed manifest digest of a registry-mode build.
	Digest string

	// BuilderNodeID and BuilderTrust name the remote node and tier that built it, empty for local builds.
	BuilderNodeID string
	BuilderTrust  string
	// RecordID is the signed build record minted for a registry-mode remote build.
	RecordID string

	// Attestations holds the SBOM and provenance of a build run with Request.Attest.
	Attestations Attestations
}

// ProgressEvent is one structured build progress update, aliased from the leaf package so readers need not link BuildKit.
type ProgressEvent = buildevent.ProgressEvent

// Cache states a driver may report on a ProgressEvent.
const (
	CacheStateUnknown = buildevent.CacheStateUnknown
	CacheStateHit     = buildevent.CacheStateHit
	CacheStateMiss    = buildevent.CacheStateMiss
	CacheStatePartial = buildevent.CacheStatePartial
)

// SlogProgress adapts a *slog.Logger into a progress func, for callers
// that just want build progress logged rather than consumed some other
// way (an SSE stream, a test assertion). log defaults to slog.Default()
// if nil.
func SlogProgress(log *slog.Logger) func(ProgressEvent) {
	if log == nil {
		log = slog.Default()
	}
	return func(ev ProgressEvent) {
		// Step names carry the RUN command text, which can embed a secret.
		ev.Step = secretmask.Mask(ev.Step)
		switch {
		case ev.Error != "":
			log.Error("build: step failed", "step", ev.Step, "error", secretmask.Mask(ev.Error))
		case ev.Completed:
			log.Debug("build: step completed", "step", ev.Step, "cached", ev.Cached)
		case ev.Log != "":
			log.Debug("build: step output", "step", ev.Step, "data", secretmask.Mask(ev.Log))
		}
	}
}

// Build runs req end to end: solves the Dockerfile with BuildKit, streams
// the resulting image as a tar into the local Docker Engine's
// /images/load endpoint, and waits for both to finish. It never shells
// out to the docker CLI.
//
// progress, if non-nil, receives every build progress update as it
// happens, including the docker-image-load phase after BuildKit's own
// solve finishes (that phase isn't part of BuildKit's SolveStatus
// stream, but is relayed through the same callback for one unified
// progress feed). Pass SlogProgress(logger) to just log them, or nil to
// discard them entirely.
func (c *Client) Build(ctx context.Context, req Request, progress func(ProgressEvent)) (*Result, error) {
	if progress == nil {
		progress = func(ProgressEvent) {}
	}
	if err := c.checkEngine(ctx); err != nil {
		return nil, err
	}
	if err := checkDiskSpace(req.ContextDir, c.cache.Dir); err != nil {
		return nil, err
	}
	progress(ProgressEvent{Step: "builder", Log: DockerfileNote(req.ContextDir, req.DockerfilePath), Stream: "stdout"})
	return c.solveAndLoad(ctx, req.Tag, progress, func(solveCtx context.Context, out io.Writer) (*Result, error) {
		return c.solveDockerfile(solveCtx, req, c.cache, out, progress)
	})
}

// solveDockerfile runs req's dockerfile.v0 solve and writes the resulting
// docker-save tar to out, without loading it anywhere. Split out of Build
// so a build dispatched to this node from a control plane can export the
// same tar onto the wire instead (SolveRemote, remote.go).
func (c *Client) solveDockerfile(ctx context.Context, req Request, cache CacheConfig, out io.Writer, progress func(ProgressEvent)) (*Result, error) {
	cache = cache.ForApp(req.cacheID())
	if req.S3Cache != nil {
		cache.S3 = req.S3Cache
	}
	var nerr error
	if req.Network, nerr = EffectiveNetwork(ctx, req.Network); nerr != nil {
		return nil, nerr
	}
	wn := loadWorkNetwork()
	req = wn.applyDockerfile(req)
	for _, line := range wn.dockerfileNotes() {
		progress(ProgressEvent{Step: "work network", Log: line, Stream: "stdout"})
	}
	return solveFailOpen(ctx, cache, out, progress, func(cache CacheConfig, out io.Writer) (*Result, error) {
		return c.runSolve(ctx, req, cache, out, progress)
	})
}

func (c *Client) runSolve(ctx context.Context, req Request, cache CacheConfig, out io.Writer, progress func(ProgressEvent)) (*Result, error) {
	start := time.Now()

	var sniffer *attestSniffer
	if req.Attest {
		sniffer = newAttestSniffer(0)
		out = io.MultiWriter(out, sniffer)
	}
	solveOpt, err := newSolveOpt(ctx, req, cache, nopWriteCloser{out})
	if err != nil {
		if sniffer != nil {
			sniffer.Finish()
		}
		return nil, err
	}

	statusCh := make(chan *bkclient.SolveStatus)
	eg, egCtx := errgroup.WithContext(ctx)

	var solveResp *bkclient.SolveResponse
	eg.Go(func() error {
		resp, err := c.bk.Solve(egCtx, nil, *solveOpt, statusCh)
		if err != nil {
			return solveError(req.Tag, err)
		}
		solveResp = resp
		return nil
	})
	eg.Go(func() error {
		relayProgress(statusCh, progress)
		return nil
	})

	err = eg.Wait()
	var att Attestations
	if sniffer != nil {
		att = sniffer.Finish()
	}
	if err != nil {
		return nil, err
	}
	res := newResult(req.Tag, start, solveResp)
	res.Attestations = att
	return res, nil
}

// solveError adds the fix for a classic Docker image store, which has no
// docker exporter in the daemon's builder.
func solveError(tag string, err error) error {
	msg := strings.ReplaceAll(err.Error(), `"`, "")
	if strings.Contains(msg, "exporter docker could not be found") {
		return fmt.Errorf("build: solve %q: enable the containerd image store in Docker, then deploy again: %w", tag, err)
	}
	return fmt.Errorf("build: solve %q: %w", tag, err)
}

// solveAndLoad runs solve and streams the docker-save tar it produces into
// this node's own image store.
func (c *Client) solveAndLoad(ctx context.Context, tag string, progress func(ProgressEvent), solve func(context.Context, io.Writer) (*Result, error)) (*Result, error) {
	pipeR, pipeW := io.Pipe()
	eg, egCtx := errgroup.WithContext(ctx)

	var (
		res      *Result
		solveErr error
	)
	eg.Go(func() error {
		res, solveErr = solve(egCtx, pipeW)
		// CloseWithError(nil) is a plain Close: a failed solve has to fail
		// the reader too, not hand it a truncated but cleanly ended tar.
		_ = pipeW.CloseWithError(solveErr)
		return solveErr
	})
	eg.Go(func() error {
		defer func() { _ = pipeR.Close() }()
		return loadImage(egCtx, c.docker, pipeR, tag, progress)
	})

	err := eg.Wait()
	// The solve's own error wins over the load's: a failed solve always
	// breaks the load too, and "solve failed because X" is the one that
	// says why.
	if solveErr != nil {
		return nil, solveErr
	}
	if err != nil {
		return nil, err
	}
	return res, nil
}

func newResult(tag string, start time.Time, solveResp *bkclient.SolveResponse) *Result {
	res := &Result{Tag: tag, Duration: time.Since(start)}
	if solveResp != nil {
		res.ExporterResponse = solveResp.ExporterResponse
		res.Digest = solveResp.ExporterResponse["containerimage.digest"]
	}
	return res
}

// nopWriteCloser hands BuildKit's exporter a WriteCloser whose Close does
// nothing, so whoever owns the underlying writer decides when (and with
// what error) it actually closes.
type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

// relayProgress drains a SolveStatus channel, converting each vertex and
// log line into a ProgressEvent for progress. BuildKit closes ch when the
// solve finishes (success or failure), so this always returns once the
// build is done.
func relayProgress(ch <-chan *bkclient.SolveStatus, progress func(ProgressEvent)) {
	// Log lines carry only a vertex digest; remember names so each line can name its step.
	names := map[digest.Digest]string{}
	for st := range ch {
		for _, v := range st.Vertexes {
			names[v.Digest] = v.Name
			switch {
			case v.Error != "":
				progress(ProgressEvent{Step: v.Name, Error: v.Error, Completed: true})
			case v.Completed != nil:
				progress(ProgressEvent{Step: v.Name, Cached: v.Cached, Completed: true})
			}
		}
		for _, l := range st.Logs {
			progress(ProgressEvent{Step: names[l.Vertex], Log: string(l.Data), Stream: vertexLogStream(l.Stream)})
		}
	}
}

// vertexLogStream converts BuildKit's VertexLog.Stream int (1 = stdout,
// 2 = stderr, the same convention as Unix file descriptor numbers) into
// ProgressEvent.Stream's string form. Anything else (0, or a value
// BuildKit's own protocol doesn't currently define) defaults to
// "stdout": a build log line always came from one of exactly two real
// streams, so there is no meaningful third value to represent, only an
// unset one to default away.
func vertexLogStream(bkStream int) string {
	if bkStream == 2 {
		return "stderr"
	}
	return "stdout"
}

// loadImage reads a `docker save`-style tar from r and loads it into the
// local image store via the Docker Engine API, the same endpoint the
// `docker load` CLI command uses internally. r is exhausted, but not
// closed, by this function; the caller owns closing the pipe.
func loadImage(ctx context.Context, docker *dockerclient.Client, r io.Reader, tag string, progress func(ProgressEvent)) error {
	spool, err := spoolVerifiedTar(r, tag)
	if err != nil {
		return err
	}
	defer func() { _ = spool.Close(); _ = os.Remove(spool.Name()) }()
	resp, err := docker.ImageLoad(ctx, spool, dockerclient.ImageLoadWithQuiet(false))
	if err != nil {
		return fmt.Errorf("build: load image %q into docker: %w", tag, err)
	}
	defer func() { _ = resp.Close() }()

	body := bufio.NewReader(resp)
	if first, err := body.Peek(1); err != nil || first[0] != '{' {
		if _, err := io.Copy(io.Discard, body); err != nil {
			return fmt.Errorf("build: drain image load response for %q: %w", tag, err)
		}
		return nil
	}

	dec := json.NewDecoder(body)
	for {
		var msg struct {
			Stream string `json:"stream"`
			Error  string `json:"error"`
		}
		if err := dec.Decode(&msg); err != nil {
			if err == io.EOF {
				return nil
			}
			return fmt.Errorf("build: read image load response for %q: %w", tag, err)
		}
		if msg.Error != "" {
			return fmt.Errorf("build: docker image load %q: %s", tag, msg.Error)
		}
		if msg.Stream != "" {
			progress(ProgressEvent{Step: "load image", Log: msg.Stream, Stream: "stdout"})
		}
	}
}

// ErrImageTagMismatch means a built image tar names tags other than the requested one.
var ErrImageTagMismatch = errors.New("build: image tar tags do not match the requested tag")

// spoolVerifiedTar copies r to a temp file and checks the tar manifest names exactly tag, so a remote node cannot load an image under another name.
// The caller closes and removes the returned file.
func spoolVerifiedTar(r io.Reader, tag string) (*os.File, error) {
	f, err := os.CreateTemp("", "image-load-*.tar")
	if err != nil {
		return nil, fmt.Errorf("build: spool image tar: %w", err)
	}
	fail := func(err error) (*os.File, error) {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return nil, err
	}
	if _, err := io.Copy(f, r); err != nil {
		return fail(fmt.Errorf("build: spool image tar: %w", err))
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return fail(err)
	}
	// Every entry is read: docker load extracts the whole tar, so a later or "./" spelled manifest would win.
	if err := verifyImageTarNames(tar.NewReader(f), tag); err != nil {
		return fail(err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return fail(err)
	}
	return f, nil
}

// verifyImageTarNames refuses a tar whose manifest.json or index.json name any image but tag, or appear twice.
func verifyImageTarNames(tr *tar.Reader, tag string) error {
	seen := map[string]bool{}
	indexNamesTag := false
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("build: read image tar: %w", err)
		}
		name := path.Clean(strings.TrimPrefix(h.Name, "/"))
		if name != "manifest.json" && name != "index.json" && name != "repositories" {
			continue
		}
		if seen[name] {
			return fmt.Errorf("%w: the tar holds %s twice", ErrImageTagMismatch, name)
		}
		seen[name] = true
		var checkErr error
		switch name {
		case "manifest.json":
			checkErr = checkTarManifest(io.LimitReader(tr, 1<<20), tag)
		case "index.json":
			indexNamesTag, checkErr = checkTarIndex(io.LimitReader(tr, 1<<20), tag)
		default:
			return fmt.Errorf("%w: legacy repositories file is not accepted", ErrImageTagMismatch)
		}
		if checkErr != nil {
			return checkErr
		}
	}
	// The containerd image store saves an OCI layout with only index.json, so it must name the tag itself.
	switch {
	case seen["manifest.json"]:
		return nil
	case seen["index.json"] && indexNamesTag:
		return nil
	case seen["index.json"]:
		return fmt.Errorf("%w: the OCI index in the tar does not name %q", ErrImageTagMismatch, tag)
	}
	return fmt.Errorf("%w: the tar has neither manifest.json nor an OCI index.json, so it is not a docker image archive", ErrImageTagMismatch)
}

func checkTarManifest(r io.Reader, tag string) error {
	var entries []struct {
		RepoTags []string `json:"RepoTags"`
	}
	if err := json.NewDecoder(r).Decode(&entries); err != nil {
		return fmt.Errorf("build: read image tar manifest: %w", err)
	}
	if len(entries) == 0 {
		return fmt.Errorf("%w: the manifest lists no image", ErrImageTagMismatch)
	}
	for _, e := range entries {
		if len(e.RepoTags) != 1 || !sameImageRef(e.RepoTags[0], tag) {
			return fmt.Errorf("%w: want only %q", ErrImageTagMismatch, tag)
		}
	}
	return nil
}

// checkTarIndex holds the OCI index names to tag too, since a containerd image store names images from them.
// It reports whether some entry names tag.
func checkTarIndex(r io.Reader, tag string) (bool, error) {
	var idx struct {
		Manifests []struct {
			Annotations map[string]string `json:"annotations"`
		} `json:"manifests"`
	}
	if err := json.NewDecoder(r).Decode(&idx); err != nil {
		return false, fmt.Errorf("build: read image tar index: %w", err)
	}
	short, full := "", tag
	if named, err := reference.ParseNormalizedNamed(tag); err == nil {
		full = reference.TagNameOnly(named).String()
		if tagged, ok := reference.TagNameOnly(named).(reference.Tagged); ok {
			short = tagged.Tag()
		}
	}
	named := false
	for _, m := range idx.Manifests {
		name, hasName := m.Annotations["io.containerd.image.name"]
		if hasName {
			if !sameImageRef(name, tag) {
				return false, fmt.Errorf("%w: want only %q", ErrImageTagMismatch, tag)
			}
			named = true
		}
		ref, ok := m.Annotations["org.opencontainers.image.ref.name"]
		if !ok {
			continue
		}
		if ref == tag || ref == full {
			named = true
			continue
		}
		// Without a containerd name the daemon imports ref.name verbatim, so a bare tag would name another image.
		if !hasName || (ref != short && !sameImageRef(ref, tag)) {
			return false, fmt.Errorf("%w: want only %q", ErrImageTagMismatch, tag)
		}
	}
	return named, nil
}

// sameImageRef compares two references after normalizing the default registry and tag.
func sameImageRef(a, b string) bool {
	na, errA := reference.ParseNormalizedNamed(a)
	nb, errB := reference.ParseNormalizedNamed(b)
	if errA != nil || errB != nil {
		return false
	}
	return reference.TagNameOnly(na).String() == reference.TagNameOnly(nb).String()
}
