package api

import (
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/identity"
)

// cleanNameInput validates a user-supplied display name and answers 400 itself on failure.
func cleanNameInput(w http.ResponseWriter, label, s string) (string, bool) {
	n, err := identity.ValidateName(label, s)
	if err != nil {
		writeError(w, http.StatusBadRequest, identityMessage(err))
		return "", false
	}
	return n, true
}

// cleanEmailInput validates and canonicalizes a user-supplied email or username and answers 400 itself on failure.
func cleanEmailInput(w http.ResponseWriter, s string) (string, bool) {
	n, err := identity.ValidateEmail(s)
	if err != nil {
		writeError(w, http.StatusBadRequest, identityMessage(err))
		return "", false
	}
	return n, true
}

// identityMessage drops the sentinel prefix so clients see only the reason.
func identityMessage(err error) string {
	return strings.TrimPrefix(err.Error(), identity.ErrInvalid.Error()+": ")
}

// bareHostProblem catches a pasted URL, user@host or host:port in a host-only field; "" means fine.
func bareHostProblem(field, host string) string {
	switch {
	case strings.Contains(host, "/"):
		return field + " must be a host name or IP address only: remove the scheme and path"
	case strings.Contains(host, "@"):
		return field + " must not contain a user: remove the user@ part and set the username separately"
	case strings.ContainsAny(host, " \t\r\n"):
		return field + " must not contain spaces"
	case strings.HasPrefix(host, "["), strings.Count(host, ":") == 1:
		return field + " must not contain a port or brackets: remove them and set the port separately"
	}
	return ""
}
