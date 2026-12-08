package imagelife

import (
	"net/http"
	"time"
)

// newLocalVerifier skips the public-only dial guard so tests can reach httptest servers.
func newLocalVerifier() *Verifier {
	return &Verifier{HTTP: &http.Client{Timeout: 20 * time.Second}}
}
