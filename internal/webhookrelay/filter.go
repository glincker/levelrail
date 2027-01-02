package webhookrelay

import (
	"net/http"
	"net/textproto"
	"net/url"
	"slices"
	"strings"
)

// hopHeaders describe one connection or the server's own proxy, so they are not relayed.
var hopHeaders = []string{
	"Connection", "Keep-Alive", "Proxy-Connection", "Transfer-Encoding", "Upgrade", "Te", "Trailer",
	"Content-Length", "Expect", "Forwarded", "Via", "X-Real-Ip",
}

// secretWords mark a header or query parameter name as a credential. Signature
// headers such as X-Hub-Signature-256 and Stripe-Signature match none and pass.
var secretWords = []string{
	"auth", "cookie", "token", "secret", "password", "passwd", "apikey", "api-key", "api_key",
	"access-key", "access_key", "session", "credential", "private-key",
}

func secretName(name string) bool {
	// ref: 02c36b00274c
	n := strings.ToLower(name)
	return slices.ContainsFunc(secretWords, func(w string) bool { return strings.Contains(n, w) })
}

// safeHeader copies the headers that may be stored and names the credential ones it left out.
func safeHeader(in http.Header) (http.Header, []string) {
	hop := map[string]bool{}
	for _, h := range hopHeaders {
		hop[h] = true
	}
	for _, v := range in.Values("Connection") {
		for _, h := range strings.Split(v, ",") {
			hop[textproto.CanonicalMIMEHeaderKey(strings.TrimSpace(h))] = true
		}
	}
	out, withheld := http.Header{}, []string(nil)
	for name, values := range in {
		canon := textproto.CanonicalMIMEHeaderKey(name)
		switch {
		case secretName(canon):
			withheld = append(withheld, canon)
		case hop[canon] || strings.HasPrefix(canon, "X-Forwarded-"):
		default:
			out[canon] = slices.Clone(values)
		}
	}
	slices.Sort(withheld)
	return out, withheld
}

// safeQuery drops credential parameters and keeps the rest byte for byte, in order.
func safeQuery(raw string) (string, []string) {
	if raw == "" {
		return "", nil
	}
	var kept, withheld []string
	for _, part := range strings.Split(raw, "&") {
		key, _, _ := strings.Cut(part, "=")
		name, err := url.QueryUnescape(key)
		if err != nil {
			name = key
		}
		// "key" and "sig" alone are how several providers pass a shared secret in the URL.
		if secretName(name) || strings.EqualFold(name, "key") || strings.EqualFold(name, "sig") {
			withheld = append(withheld, "?"+name)
			continue
		}
		kept = append(kept, part)
	}
	return strings.Join(kept, "&"), withheld
}
