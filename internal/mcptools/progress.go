package mcptools

import (
	"context"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type progressKey struct{}

// progressSink sends one notification per call; the counter only rises, as the protocol requires.
type progressSink struct {
	mu    sync.Mutex
	n     float64
	start time.Time
	send  func(context.Context, float64, string)
}

// withProgress arms progress reporting only for calls that asked for it with a progress token.
func withProgress(ctx context.Context, req *mcp.CallToolRequest) context.Context {
	// ref: 569f3be671b1
	if req == nil || req.Session == nil || req.Params == nil {
		return ctx
	}
	token := req.Params.GetProgressToken()
	if token == nil {
		return ctx
	}
	session := req.Session
	return context.WithValue(ctx, progressKey{}, &progressSink{start: time.Now(), send: func(ctx context.Context, n float64, msg string) {
		// A client that stopped listening must not fail the tool.
		_ = session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{ProgressToken: token, Progress: n, Message: msg})
	}})
}

func reportProgress(ctx context.Context, message string) {
	s, ok := ctx.Value(progressKey{}).(*progressSink)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	s.send(ctx, s.n, message+" ("+time.Since(s.start).Round(time.Second).String()+")")
}

// deployProgress reports every poll of a deploy, so a waiting agent sees it is still moving.
func deployProgress(ctx context.Context) func(apiclient.DeployAttemptResource) {
	return func(d apiclient.DeployAttemptResource) {
		msg := "deploy " + d.ID + ": " + d.Status
		if d.Phase != "" && d.Phase != d.Status {
			msg += ", " + d.Phase
		}
		reportProgress(ctx, msg)
	}
}
