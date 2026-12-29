package ingress

import (
	"fmt"
	"mime"
	"net/http"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/caddyserver/caddy/v2/modules/caddyhttp/encode"
)

// EnvStaticPrecompressed lists, in order of preference, the precompressed
// files a static site serves (br, zstd, gzip). "off" serves none.
const EnvStaticPrecompressed = "APP_STATIC_PRECOMPRESSED"

var (
	defaultStaticPrecompressed = []string{"br", "zstd", "gzip"}
	// Suffixes match Caddy's http.precompressed modules.
	precompressedSuffixes = map[string]string{"br": ".br", "zstd": ".zst", "gzip": ".gz"}
)

// staticPrecompressedOrder reads the setting. Unknown names are ignored, and a
// value naming no known encoding keeps the default.
func staticPrecompressedOrder() []string {
	// ref: 2084bd218031
	raw := strings.TrimSpace(os.Getenv(EnvStaticPrecompressed))
	if strings.EqualFold(raw, "off") {
		return nil
	}
	var order []string
	for _, name := range strings.Split(raw, ",") {
		name = strings.ToLower(strings.TrimSpace(name))
		if _, ok := precompressedSuffixes[name]; ok && !slices.Contains(order, name) {
			order = append(order, name)
		}
	}
	if len(order) == 0 {
		return slices.Clone(defaultStaticPrecompressed)
	}
	return order
}

// servePrecompressed answers with the sidecar beside file that the client
// accepts. It returns false to let the caller serve the original.
func (m *staticSiteModule) servePrecompressed(w http.ResponseWriter, r *http.Request, file string, userEtag bool) bool {
	h := w.Header()
	if len(m.precompressed) == 0 || h.Get("Content-Encoding") != "" {
		return false
	}
	var available []string
	for _, name := range m.precompressed {
		if fi, err := m.root.Stat(file + precompressedSuffixes[name]); err == nil && fi.Mode().IsRegular() {
			available = append(available, name)
		}
	}
	if len(available) == 0 {
		return false
	}
	// Set even when the original is sent, so shared caches key on the header.
	if !slices.Contains(h.Values("Vary"), "Accept-Encoding") {
		h.Add("Vary", "Accept-Encoding")
	}
	// Ranges and preconditions apply to the original bytes.
	if r.Header.Get("Range") != "" || r.Header.Get("If-Match") != "" || r.Header.Get("If-Unmodified-Since") != "" {
		return false
	}
	contentType := h.Get("Content-Type")
	if contentType == "" {
		// Without a known type, ServeContent would sniff the compressed bytes.
		if contentType = mime.TypeByExtension(path.Ext(file)); contentType == "" {
			return false
		}
	}
	for _, name := range encode.AcceptedEncodings(r, m.precompressed) {
		if !slices.Contains(available, name) {
			continue
		}
		f, err := m.root.Open(file + precompressedSuffixes[name])
		if err != nil {
			continue
		}
		defer f.Close() //nolint:errcheck // read-only handle
		fi, err := f.Stat()
		if err != nil {
			continue
		}
		h.Set("Content-Type", contentType)
		h.Set("Content-Encoding", name)
		// ServeContent leaves the length unset once Content-Encoding is present.
		h.Set("Content-Length", strconv.FormatInt(fi.Size(), 10))
		if !userEtag {
			// A dot, so the encode handler does not strip it from If-None-Match.
			h.Set("Etag", fmt.Sprintf(`"%x-%x.%s"`, fi.ModTime().UnixNano(), fi.Size(), name))
		}
		http.ServeContent(w, r, path.Base(file), fi.ModTime(), f)
		return true
	}
	return false
}
