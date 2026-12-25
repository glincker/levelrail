package api

import "context"

// AppPublicURL is the address name answers on: its first domain, else its automatic
// hostname. "" when it serves no HTTP, has no address or cannot be read.
func (rt *Router) AppPublicURL(ctx context.Context, name string) string {
	// ref: 23db78fd2b6d
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return ""
	}
	if len(svc.Domains) > 0 {
		return rt.publicHTTPSURL(ctx, svc.Domains[0])
	}
	return rt.fallbackURLFor(ctx, *svc)
}
