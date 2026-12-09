package docker

import "context"

type startFenceKey struct{}

type startFence struct {
	target string
	token  uint64
}

// WithStartFence marks a Start as valid only while token is the newest one seen
// for target. It lives here so reconcilers need not import the agent transport.
func WithStartFence(ctx context.Context, target string, token uint64) context.Context {
	// ref: 52ffa51083e4
	return context.WithValue(ctx, startFenceKey{}, startFence{target: target, token: token})
}

// StartFenceFrom returns the fence set by WithStartFence.
func StartFenceFrom(ctx context.Context) (target string, token uint64, ok bool) {
	f, ok := ctx.Value(startFenceKey{}).(startFence)
	return f.target, f.token, ok && f.target != "" && f.token > 0
}

// StartFencer is implemented by runtimes that may be unable to enforce a start
// fence. A runtime without it is the local daemon, which the caller fences itself.
type StartFencer interface {
	CanFenceStart() bool
}

// CanFenceStart reports whether a fenced start on rt can be enforced.
func CanFenceStart(rt Runtime) bool {
	f, ok := rt.(StartFencer)
	return !ok || f.CanFenceStart()
}
