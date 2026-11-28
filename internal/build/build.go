package build

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"time"

	dockerclient "github.com/docker/docker/client"
	bkclient "github.com/moby/buildkit/client"
	"github.com/opencontainers/go-digest"
	"golang.org/x/sync/errgroup"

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

// ProgressEvent is one structured build progress update, deliberately
// decoupled from BuildKit's own SolveStatus wire type so callers, a
// future SSE handler in particular (the build design's build log
// streaming requirement), don't need to import moby/buildkit/client
// just to format a build log line for a browser.
type ProgressEvent struct {
	// Step is the build step's name, e.g. "[2/4] RUN go build".
	Step string
	// Cached is true when this step was skipped because BuildKit's cache
	// (see WithCacheDir) already had the result.
	Cached bool
	// Completed is true once Step finished, successfully or not.
	Completed bool
	// Error is non-empty when Step failed.
	Error string
	// Log is a raw output line from the step (stdout/stderr from the
	// build), empty for step-lifecycle events.
	Log string
	// Stream is "stdout" or "stderr" when Log is non-empty, and empty
	// for a step-lifecycle event (Log == ""), since those never came
	// from either stream. Added for internal/deploylog.Recorder, so a
	// persisted/live-streamed build log line can carry the same
	// stdout/stderr distinction web/src/hooks/useDeployLogStream.ts's
	// contract already expects (its own doc comment: "distinguishing
	// stdout/stderr is useful for highlighting failed build steps").
	// Populated from BuildKit's own VertexLog.Stream (see
	// relayProgress), 1/2 being BuildKit's stdout/stderr convention; the
	// docker-image-load phase (loadImage) has no equivalent stream
	// signal from the Engine API, so it always reports "stdout".
	Stream string
	// CacheWarning is set when the remote build cache was skipped or failed and
	// the build carried on without it. Log carries the same text.
	CacheWarning string
	// Stage is an optional stable stage id (source, detect, install, build,
	// export, push) set by a driver that knows it; empty falls back to
	// classifying Step by name.
	Stage string
	// StageLabel is an optional human label for Stage.
	StageLabel string
	// CacheState is an optional per-step cache verdict (CacheState* values);
	// empty means derive it from Cached, "unknown" means the driver cannot tell.
	CacheState string
}

// Cache states a driver may report on a ProgressEvent.
const (
	CacheStateUnknown = "unknown"
	CacheStateHit     = "hit"
	CacheStateMiss    = "miss"
	CacheStatePartial = "partial"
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
	progress(ProgressEvent{Step: "builder", Log: DockerfileNote(req.ContextDir, req.DockerfilePath), Stream: "stderr"})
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
	if req.Network, nerr = effectiveNetwork(ctx, req.Network); nerr != nil {
		return nil, nerr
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
	solveOpt, err := newSolveOpt(req, cache, nopWriteCloser{out})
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
			return fmt.Errorf("build: solve %q: %w", req.Tag, err)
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
	resp, err := docker.ImageLoad(ctx, r, dockerclient.ImageLoadWithQuiet(false))
	if err != nil {
		return fmt.Errorf("build: load image %q into docker: %w", tag, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if !resp.JSON {
		if _, err := io.Copy(io.Discard, resp.Body); err != nil {
			return fmt.Errorf("build: drain image load response for %q: %w", tag, err)
		}
		return nil
	}

	dec := json.NewDecoder(resp.Body)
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
