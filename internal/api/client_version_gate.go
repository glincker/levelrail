package api

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/announcements"
)

const (
	headerClientVersion = "X-Levelrail-Client-Version"
	errCodeClientTooOld = "client_too_old"
)

// clientVersionGate refuses an API call from a client older than the minimum. It only
// judges requests that name a readable version: no header, a dev build or no minimum pass.
func clientVersionGate(next http.Handler) http.Handler {
	// ref: 9070363e8898
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if minimum := minClientVersion(); clientTooOld(r, minimum) {
			msg := fmt.Sprintf("this app is too old for this server: update to version %s or later", minimum)
			writeJSON(w, http.StatusUpgradeRequired, typedError{Error: msg, Code: errCodeClientTooOld, Message: msg,
				Fix: &errorFix{ID: "update_client", Label: "Update the app"}})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func clientTooOld(r *http.Request, minimum string) bool {
	got := r.Header.Get(headerClientVersion)
	// Capabilities stays open so an old client can learn which version it needs.
	if got == "" || minimum == "" || !strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == clientCapabilities {
		return false
	}
	older, err := announcements.ParseRange("<" + strings.TrimPrefix(minimum, "v"))
	return err == nil && older.Match(got)
}
