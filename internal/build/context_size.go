package build

import (
	"context"

	"github.com/glincker/levelrail/internal/contextsize"
)

var contextWarnMB func(context.Context) int

// SetContextWarnResolver sets the size in MiB above which the build log suggests a .dockerignore; 0 turns it off.
func SetContextWarnResolver(fn func(context.Context) int) { contextWarnMB = fn }

// reportContextSize is advice only: a context that cannot be measured never stops the build.
func reportContextSize(ctx context.Context, req Request, progress func(ProgressEvent)) {
	if progress == nil || req.ContextDir == "" {
		return
	}
	report, err := contextsize.Measure(ctx, req.ContextDir, req.DockerfilePath)
	if err != nil {
		return
	}
	var warn int64
	if contextWarnMB != nil {
		warn = int64(contextWarnMB(ctx)) << 20
	}
	for _, line := range report.Lines(warn) {
		progress(ProgressEvent{Step: "builder", Log: line, Stream: "stdout"})
	}
}
