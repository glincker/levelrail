package web

import (
	"bytes"
	"context"
	"html"
	"net/http"
)

// ShellHook runs before the app shell is sent. It returns content for the
// app-auth meta tag (empty for none), or handled when it already replied.
type ShellHook func(w http.ResponseWriter, r *http.Request) (authMeta string, handled bool)

type shellHookKey struct{}

// WithShellHook attaches h to a request context; only shell responses call it.
func WithShellHook(ctx context.Context, h ShellHook) context.Context {
	// ref: 0c948691328e
	return context.WithValue(ctx, shellHookKey{}, h)
}

func injectAuthMeta(page []byte, content string) []byte {
	tag := `<meta name="app-auth" content="` + html.EscapeString(content) + `" />`
	return bytes.Replace(page, []byte("</head>"), []byte(tag+"</head>"), 1)
}
