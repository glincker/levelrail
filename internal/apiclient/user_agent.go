package apiclient

import "net/http"

// userAgentTransport sets a User-Agent on requests that carry none, so a call
// built without one does not go out as Go-http-client, which an ingress bot
// list can refuse.
type userAgentTransport struct {
	base http.RoundTripper
	ua   string
}

// UserAgentTransport wraps base so every request without a User-Agent gets ua.
// A nil base means http.DefaultTransport and an empty ua leaves base unchanged.
func UserAgentTransport(base http.RoundTripper, ua string) http.RoundTripper {
	// ref: bb5632737d93
	if ua == "" {
		return base
	}
	if base == nil {
		base = http.DefaultTransport
	}
	return userAgentTransport{base: base, ua: ua}
}

func (t userAgentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("User-Agent") != "" {
		return t.base.RoundTrip(req)
	}
	clone := req.Clone(req.Context())
	clone.Header.Set("User-Agent", t.ua)
	return t.base.RoundTrip(clone)
}
