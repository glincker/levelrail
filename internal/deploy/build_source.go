package deploy

import (
	"fmt"
	"path/filepath"

	"github.com/glincker/levelrail/internal/build"
)

// prepareSource applies the app's source patches and Dockerfile override to the
// checkout and reports their hashes, never their text.
func (p *Pipeline) prepareSource(req Request, buildRoot, dockerfilePath string, progress func(build.ProgressEvent)) (build.SourceReceipt, error) {
	// ref: db41aec212a9
	if req.DockerfileOverride == "" && len(req.SourcePatches) == 0 {
		return build.SourceReceipt{}, nil
	}
	dfAbs := dockerfilePath
	if dfAbs == "" {
		dfAbs = filepath.Join(buildRoot, "Dockerfile")
	}
	rel, err := filepath.Rel(req.SourceDir, dfAbs)
	if err != nil {
		return build.SourceReceipt{}, fmt.Errorf("dockerfile path: %w", err)
	}
	rec, err := build.PrepareSource(req.SourceDir, filepath.ToSlash(rel), req.DockerfileOverride, req.SourcePatches)
	if err != nil {
		return rec, err
	}
	if progress != nil {
		if rec.OverrideSHA256 != "" {
			progress(build.ProgressEvent{Step: stepBuildEnv, Log: "dockerfile override in use, sha256 " + rec.OverrideSHA256, Stream: "stdout"})
		}
		for _, pr := range rec.Patches {
			progress(build.ProgressEvent{Step: stepBuildEnv, Log: "applied patch " + pr.Name + ", sha256 " + pr.SHA256, Stream: "stdout"})
		}
	}
	return rec, nil
}
